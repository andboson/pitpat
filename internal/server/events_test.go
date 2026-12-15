package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/treadmill"
)

// source feeds an Events like a treadmill client does.
type source struct {
	frames chan treadmill.Frame
	states chan treadmill.State
}

func startEvents(t *testing.T) (*Events, source) {
	t.Helper()

	src := source{frames: make(chan treadmill.Frame), states: make(chan treadmill.State)}
	ev := NewEvents()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		ev.Run(ctx, src.frames, src.states)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	return ev, src
}

// stream is one open /api/events request.
type stream struct {
	resp *http.Response
	sc   *bufio.Scanner
}

func connect(t *testing.T, url string) *stream {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/events", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })

	return &stream{resp: resp, sc: bufio.NewScanner(resp.Body)}
}

// next returns the name and data of the next event.
func (s *stream) next(t *testing.T) (string, string) {
	t.Helper()

	var name, data string

	for s.sc.Scan() {
		line := s.sc.Text()

		switch {
		case line == "":
			return name, data
		case len(line) > 7 && line[:7] == "event: ":
			name = line[7:]
		case len(line) > 6 && line[:6] == "data: ":
			data = line[6:]
		}
	}

	require.FailNow(t, "stream ended", "%v", s.sc.Err())

	return "", ""
}

func (s *stream) nextMetrics(t *testing.T) metrics {
	t.Helper()

	name, data := s.next(t)
	require.Equal(t, "metrics", name)

	var m metrics
	require.NoError(t, json.Unmarshal([]byte(data), &m))

	return m
}

func (s *stream) nextState(t *testing.T) string {
	t.Helper()

	name, data := s.next(t)
	require.Equal(t, "state", name)

	var state string
	require.NoError(t, json.Unmarshal([]byte(data), &state))

	return state
}

func Test_Events_streamsFramesAndStates(t *testing.T) {
	ev, src := startEvents(t)
	srv := httptest.NewServer(Handler(ev))
	t.Cleanup(srv.Close)

	s := connect(t, srv.URL)
	require.Equal(t, http.StatusOK, s.resp.StatusCode)
	require.Equal(t, "text/event-stream", s.resp.Header.Get("Content-Type"))
	require.Equal(t, "disconnected", s.nextState(t)) // snapshot before anything is known

	src.states <- treadmill.Connected

	require.Equal(t, "connected", s.nextState(t))

	src.frames <- treadmill.Frame{SpeedKmh: 3.5, DistanceM: 1000, Elapsed: 2 * time.Second}

	src.frames <- treadmill.Frame{SpeedKmh: 4, DistanceM: 1030, Elapsed: 3 * time.Second}

	require.Equal(t, metrics{SpeedKmh: 3.5, DistanceM: 0, ElapsedMs: 2000}, s.nextMetrics(t))
	require.Equal(t, metrics{SpeedKmh: 4, DistanceM: 30, ElapsedMs: 3000}, s.nextMetrics(t))
}

func Test_Events_lateClientGetsLatestAndEveryoneGetsLaterEvents(t *testing.T) {
	ev, src := startEvents(t)
	srv := httptest.NewServer(Handler(ev))
	t.Cleanup(srv.Close)

	src.states <- treadmill.Connected

	src.frames <- treadmill.Frame{SpeedKmh: 3, DistanceM: 500}

	src.frames <- treadmill.Frame{SpeedKmh: 3.2, DistanceM: 520, Elapsed: time.Second}
	// Run takes one value at a time, so once it takes this one it has published the frame before it.
	src.states <- treadmill.Connected

	late := metrics{SpeedKmh: 3.2, DistanceM: 20, ElapsedMs: 1000}
	a := connect(t, srv.URL)
	b := connect(t, srv.URL)

	for _, s := range []*stream{a, b} {
		require.Equal(t, "connected", s.nextState(t))
		require.Equal(t, late, s.nextMetrics(t))
	}

	src.states <- treadmill.Scanning

	src.frames <- treadmill.Frame{DistanceM: 525}

	for _, s := range []*stream{a, b} {
		require.Equal(t, "scanning", s.nextState(t))
		require.Equal(t, metrics{DistanceM: 25}, s.nextMetrics(t))
	}
}

func Test_Events_shutdownCompletesWithOpenStream(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	src := source{frames: make(chan treadmill.Frame), states: make(chan treadmill.State)}
	ev := NewEvents()
	runDone := make(chan struct{})

	go func() {
		defer close(runDone)

		ev.Run(ctx, src.frames, src.states)
	}()

	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srv := &http.Server{Handler: Handler(ev), ReadHeaderTimeout: time.Second}

	go func() { _ = srv.Serve(ln) }()

	s := connect(t, "http://"+ln.Addr().String())
	require.Equal(t, "disconnected", s.nextState(t))

	cancel() // what the signal handler does in main
	<-runDone

	shutdownCtx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	t.Cleanup(stop)

	require.NoError(t, srv.Shutdown(shutdownCtx))
}

func Test_Events_clientGoneReleasesHandler(t *testing.T) {
	ev, _ := startEvents(t)
	srv := httptest.NewServer(Handler(ev))
	t.Cleanup(srv.Close)

	s := connect(t, srv.URL)
	require.Equal(t, "disconnected", s.nextState(t))
	require.Equal(t, 1, ev.subscribers())

	require.NoError(t, s.resp.Body.Close())
	require.Eventually(t, func() bool { return ev.subscribers() == 0 }, 3*time.Second, 10*time.Millisecond)
}
