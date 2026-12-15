package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/treadmill"
)

// source feeds an Events like a treadmill client does.
type source struct {
	frames chan treadmill.Frame
	states chan treadmill.State
}

func startEvents(t *testing.T) (*Events, source, context.CancelFunc) {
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

	return ev, src, cancel
}

func (e *Events) subscribers() int {
	e.mu.Lock()
	defer e.mu.Unlock()

	return len(e.subs)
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

		if line == "" {
			return name, data
		}

		if v, ok := strings.CutPrefix(line, "event: "); ok {
			name = v
		} else if v, ok := strings.CutPrefix(line, "data: "); ok {
			data = v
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
	ev, src, _ := startEvents(t)
	srv := httptest.NewServer(testHandler(ev))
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
	ev, src, _ := startEvents(t)
	srv := httptest.NewServer(testHandler(ev))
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
	ev, _, stopRun := startEvents(t)

	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srv := &http.Server{Handler: testHandler(ev), ReadHeaderTimeout: time.Second}

	go func() { _ = srv.Serve(ln) }()

	s := connect(t, "http://"+ln.Addr().String())
	require.Equal(t, "disconnected", s.nextState(t))

	stopRun() // what the signal handler does in main

	shutdownCtx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	t.Cleanup(stop)

	require.NoError(t, srv.Shutdown(shutdownCtx))
}

func Test_Events_dropsSubscriberThatFallsBehind(t *testing.T) {
	ev := NewEvents()
	ch, _ := ev.subscribe() // never read while events arrive, like a browser that stopped reading

	for range subscriberBuffer {
		ev.setMetrics([]byte("m"))
	}

	require.Equal(t, 1, ev.subscribers(), "a full buffer is still fine")

	ev.setMetrics([]byte("one too many"))

	require.Zero(t, ev.subscribers())

	var got int
	for range ch { // the buffered events are still delivered, then the stream ends
		got++
	}

	require.Equal(t, subscriberBuffer, got)
}

// stuckWriter is a browser whose connection never drains: a write blocks until the write deadline.
type stuckWriter struct {
	httptest.ResponseRecorder

	deadline time.Time
}

func (w *stuckWriter) SetWriteDeadline(d time.Time) error {
	w.deadline = d

	return nil
}

func (w *stuckWriter) Write([]byte) (int, error) {
	time.Sleep(time.Until(w.deadline))

	return 0, os.ErrDeadlineExceeded
}

func Test_Events_sendGivesUpOnStuckBrowser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &stuckWriter{}
		start := time.Now()

		require.False(t, send(w, http.NewResponseController(w), []byte("x")))
		require.Equal(t, writeTimeout, time.Since(start))
	})
}

// failingFlushWriter accepts every write but cannot flush it to the browser.
type failingFlushWriter struct {
	httptest.ResponseRecorder
}

func (*failingFlushWriter) FlushError() error { return os.ErrClosed }

func Test_send_reportsFlushFailure(t *testing.T) {
	w := &failingFlushWriter{}

	require.False(t, send(w, http.NewResponseController(w), []byte("x")))
}

// gatedWriter is a browser that accepts nothing until gate is closed, then everything.
type gatedWriter struct {
	httptest.ResponseRecorder

	gate   chan struct{}
	writes int
}

func (w *gatedWriter) Write([]byte) (int, error) {
	<-w.gate

	w.writes++
	if w.writes > 100 { // a handler spinning on a closed channel keeps writing; end it so the test can fail
		return 0, os.ErrClosed
	}

	return 0, nil
}

func Test_Events_endsStreamOfBrowserDroppedAsTooSlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ev := NewEvents()
		w := &gatedWriter{gate: make(chan struct{})}
		done := make(chan struct{})

		go func() {
			defer close(done)

			ev.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/events", nil))
		}()

		synctest.Wait() // subscribed, stuck writing the snapshot

		for range subscriberBuffer + 1 {
			ev.setMetrics([]byte("m"))
		}

		close(w.gate)
		synctest.Wait()

		select {
		case <-done:
		default:
			require.FailNow(t, "stream still open after the browser was dropped")
		}

		require.Equal(t, 1+subscriberBuffer, w.writes, "snapshot, then the buffered events, nothing after the drop")
	})
}

func Test_Events_clientGoneReleasesHandler(t *testing.T) {
	ev, _, _ := startEvents(t)
	srv := httptest.NewServer(testHandler(ev))
	t.Cleanup(srv.Close)

	s := connect(t, srv.URL)
	require.Equal(t, "disconnected", s.nextState(t))
	require.Equal(t, 1, ev.subscribers())

	require.NoError(t, s.resp.Body.Close())
	require.Eventually(t, func() bool { return ev.subscribers() == 0 }, 3*time.Second, 10*time.Millisecond)
}
