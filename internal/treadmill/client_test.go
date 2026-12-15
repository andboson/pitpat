package treadmill

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

var goodFrame = func() []byte {
	b := make([]byte, 53)
	b[0], b[1] = 0x66, 0x35
	b[4] = 0x10

	return b
}()

type fakeSession struct {
	done chan struct{}
	once sync.Once
}

func (s *fakeSession) Done() <-chan struct{} { return s.done }

func (s *fakeSession) Close() error {
	s.once.Do(func() { close(s.done) })

	return nil
}

// fakeRadio fails the first failures connects, then hands out sessions and records them.
type fakeRadio struct {
	failures int
	sessions chan *fakeSession
	notify   chan func([]byte)
}

func newFakeRadio(failures int) *fakeRadio {
	return &fakeRadio{failures: failures, sessions: make(chan *fakeSession, 10), notify: make(chan func([]byte), 10)}
}

func (r *fakeRadio) Connect(_ context.Context, notify func([]byte)) (Session, error) {
	if r.failures > 0 {
		r.failures--

		return nil, errors.New("no adapter")
	}

	s := &fakeSession{done: make(chan struct{})}
	r.sessions <- s

	r.notify <- notify

	return s, nil
}

func recvState(t *testing.T, c *Client) State {
	t.Helper()

	synctest.Wait()

	select {
	case s := <-c.States():
		return s
	default:
		t.Fatal("no state change")

		return 0
	}
}

func Test_Client_reconnectsAfterDrop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		radio := newFakeRadio(0)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		require.Equal(t, Scanning, recvState(t, c))
		require.Equal(t, Connected, recvState(t, c))

		(<-radio.notify)(goodFrame)
		synctest.Wait()
		require.InDelta(t, 0.016, (<-c.Frames()).SpeedKmh, 1e-9)

		require.NoError(t, (<-radio.sessions).Close()) // the link drops
		require.Equal(t, Disconnected, recvState(t, c))

		time.Sleep(retryEvery)
		require.Equal(t, Scanning, recvState(t, c))
		require.Equal(t, Connected, recvState(t, c))
		require.Len(t, radio.sessions, 1, "a second session")
	})
}

func Test_Client_retriesFailedConnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		radio := newFakeRadio(2)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		require.Equal(t, Scanning, recvState(t, c))

		time.Sleep(3 * retryEvery) // two failed attempts, then success
		require.Equal(t, Connected, recvState(t, c))
	})
}

func Test_Client_silentLinkCountsAsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		radio := newFakeRadio(0)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		require.Equal(t, Scanning, recvState(t, c))
		require.Equal(t, Connected, recvState(t, c))

		time.Sleep(staleAfter + time.Second)
		require.Equal(t, Disconnected, recvState(t, c))
	})
}

func Test_Client_dropsUndecodableFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		radio := newFakeRadio(0)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		synctest.Wait()

		notify := <-radio.notify
		notify([]byte{1, 2, 3})
		notify(goodFrame)

		synctest.Wait()

		require.Len(t, c.Frames(), 1)
	})
}
