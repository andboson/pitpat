package treadmill

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var goodFrame = func() []byte {
	b := make([]byte, 53)
	b[0], b[1] = 0x66, 0x35
	b[4] = 0x10

	return b
}()

// link is one fake connection: its notify callback, a channel to drop it and a count of Close calls.
type link struct {
	notify chan func([]byte)
	drop   chan struct{}
	closed atomic.Int32
}

// expectConnect makes radio's next Connect succeed and returns the link it hands out.
func expectConnect(ctrl *gomock.Controller, radio *MockRadio) *link {
	l := &link{notify: make(chan func([]byte), 1), drop: make(chan struct{})}

	sess := NewMockSession(ctrl)
	sess.EXPECT().Done().Return((<-chan struct{})(l.drop)).AnyTimes()
	sess.EXPECT().Close().DoAndReturn(func() error {
		l.closed.Add(1)

		return nil
	}).AnyTimes()

	radio.EXPECT().Connect(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, notify func([]byte)) (Session, error) {
			l.notify <- notify

			return sess, nil
		})

	return l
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
		ctrl := gomock.NewController(t)
		radio := NewMockRadio(ctrl)
		first := expectConnect(ctrl, radio)
		second := expectConnect(ctrl, radio)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		require.Equal(t, Scanning, recvState(t, c))
		require.Equal(t, Connected, recvState(t, c))

		(<-first.notify)(goodFrame)
		synctest.Wait()
		require.InDelta(t, 0.016, (<-c.Frames()).SpeedKmh, 1e-9)

		close(first.drop) // the link drops: straight to scanning, no Disconnected in between
		require.Equal(t, Scanning, recvState(t, c))
		require.EqualValues(t, 1, first.closed.Load(), "a dropped session is closed once")

		time.Sleep(retryEvery)
		require.Equal(t, Connected, recvState(t, c))
		require.Len(t, second.notify, 1, "a second session")
	})
}

func Test_Client_retriesFailedConnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		radio := NewMockRadio(ctrl)
		radio.EXPECT().Connect(gomock.Any(), gomock.Any()).Return(nil, errors.New("no adapter")).Times(2)
		expectConnect(ctrl, radio)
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
		ctrl := gomock.NewController(t)
		radio := NewMockRadio(ctrl)
		expectConnect(ctrl, radio)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		require.Equal(t, Scanning, recvState(t, c))
		require.Equal(t, Connected, recvState(t, c))

		time.Sleep(staleAfter + time.Second)
		require.Equal(t, Scanning, recvState(t, c))
	})
}

func Test_Client_framesKeepLinkAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		radio := NewMockRadio(ctrl)
		l := expectConnect(ctrl, radio)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		require.Equal(t, Scanning, recvState(t, c))
		require.Equal(t, Connected, recvState(t, c))

		notify := <-l.notify

		// Together the sleeps outlast staleAfter, so only the frame in between keeps the link up.
		time.Sleep(staleAfter - time.Second)
		notify(goodFrame)
		time.Sleep(staleAfter - time.Second)
		synctest.Wait()
		require.Empty(t, c.States(), "link dropped despite frames")

		time.Sleep(2 * time.Second)
		require.Equal(t, Scanning, recvState(t, c))
	})
}

func Test_Client_dropsUndecodableFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		radio := NewMockRadio(ctrl)
		l := expectConnect(ctrl, radio)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		synctest.Wait()

		notify := <-l.notify
		notify([]byte{1, 2, 3})
		notify(goodFrame)

		synctest.Wait()

		require.Len(t, c.Frames(), 1)
	})
}

func Test_State_String(t *testing.T) {
	tests := map[string]struct {
		state State
		want  string
	}{
		"disconnected": {Disconnected, "disconnected"},
		"scanning":     {Scanning, "scanning"},
		"connected":    {Connected, "connected"},
		"too high":     {State(7), "State(7)"},
		"negative":     {State(-1), "State(-1)"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tt.want, tt.state.String())
		})
	}
}

func Test_Client_dropsFramesWhenConsumerFallsBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New(NewMockRadio(gomock.NewController(t)))

		for range cap(c.frames) + 4 {
			c.notify(goodFrame) // would block forever if a full channel were not skipped
		}

		require.Len(t, c.Frames(), cap(c.frames))
	})
}

func Test_Client_logsEachFailureReasonOnce(t *testing.T) {
	var logs bytes.Buffer

	prev := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		radio := NewMockRadio(ctrl)
		radio.EXPECT().Connect(gomock.Any(), gomock.Any()).Return(nil, errors.New("adapter")).Times(2)
		l := expectConnect(ctrl, radio)
		radio.EXPECT().Connect(gomock.Any(), gomock.Any()).Return(nil, errors.New("adapter")).Times(1)
		radio.EXPECT().Connect(gomock.Any(), gomock.Any()).Return(nil, errors.New("off")).AnyTimes()
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())

		go c.Run(ctx)

		time.Sleep(2 * retryEvery) // adapter fails twice, then the link comes up
		synctest.Wait()
		close(l.drop)
		time.Sleep(3 * retryEvery) // adapter fails again, then off fails repeatedly
		cancel()
		synctest.Wait()
	})

	out := logs.String()
	require.Equal(t, 2, strings.Count(out, "err=adapter"), "once per outage")
	require.Equal(t, 1, strings.Count(out, "err=off"))
}

func Test_Client_reportsDisconnectedAfterUnreachableAndResetsOnConnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		radio := NewMockRadio(ctrl)
		drop := make(chan struct{})
		sess := NewMockSession(ctrl)
		sess.EXPECT().Done().Return((<-chan struct{})(drop)).AnyTimes()
		sess.EXPECT().Close().Return(nil).AnyTimes()

		var up atomic.Bool

		radio.EXPECT().Connect(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, func([]byte)) (Session, error) {
				if up.Load() {
					return sess, nil
				}

				return nil, errors.New("off")
			}).AnyTimes()

		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go c.Run(ctx)

		require.Equal(t, Scanning, recvState(t, c))

		time.Sleep(unreachableAfter - time.Second)
		synctest.Wait()
		require.Empty(t, c.States(), "still scanning before the timeout")

		time.Sleep(2 * time.Second)
		require.Equal(t, Disconnected, recvState(t, c))

		time.Sleep(time.Minute)
		synctest.Wait()
		require.Empty(t, c.States(), "no flapping back to scanning while unreachable")

		up.Store(true)
		time.Sleep(retryEvery)
		require.Equal(t, Connected, recvState(t, c))

		// The timeout counts from the end of this link, not from the start of the run.
		up.Store(false)
		close(drop)
		require.Equal(t, Scanning, recvState(t, c))

		time.Sleep(unreachableAfter - retryEvery)
		synctest.Wait()
		require.Empty(t, c.States(), "still scanning before the timeout")

		time.Sleep(retryEvery)
		require.Equal(t, Disconnected, recvState(t, c))
	})
}

func Test_Client_reportsDisconnectedWhenConnectBlocksUntilCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		radio := NewMockRadio(gomock.NewController(t))
		radio.EXPECT().Connect(gomock.Any(), gomock.Any()).DoAndReturn(
			func(ctx context.Context, _ func([]byte)) (Session, error) {
				<-ctx.Done() // a scan with no treadmill in range blocks like this

				return nil, ctx.Err()
			}).AnyTimes()

		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())

		go c.Run(ctx)

		require.Equal(t, Scanning, recvState(t, c))

		time.Sleep(unreachableAfter + connectTimeout + retryEvery)
		require.Equal(t, Disconnected, recvState(t, c))

		cancel() // Ctrl-C is prompt: Run returns while Connect is blocked
		synctest.Wait()
	})
}

func Test_Client_closesSessionWhenCancelledWhileConnected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		radio := NewMockRadio(ctrl)
		l := expectConnect(ctrl, radio)
		c := New(radio)

		ctx, cancel := context.WithCancel(t.Context())

		done := make(chan struct{})

		go func() {
			c.Run(ctx)
			close(done)
		}()

		require.Equal(t, Scanning, recvState(t, c))
		require.Equal(t, Connected, recvState(t, c))

		cancel()
		synctest.Wait()

		select {
		case <-done:
		default:
			t.Fatal("Run did not return after cancel")
		}

		require.EqualValues(t, 1, l.closed.Load(), "Close runs once, and only a cancel can trigger it here")
	})
}

func Test_Client_staysQuietWhenCancelledDuringFailedConnect(t *testing.T) {
	var logs bytes.Buffer

	prev := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())

		radio := NewMockRadio(gomock.NewController(t))
		radio.EXPECT().Connect(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, func([]byte)) (Session, error) {
				cancel() // Ctrl-C lands while the connect is in flight, which then fails

				return nil, errors.New("scan: " + ctx.Err().Error())
			}).Times(1)

		c := New(radio)

		done := make(chan struct{})

		go func() {
			c.Run(ctx)
			close(done)
		}()

		synctest.Wait()

		select {
		case <-done:
		default:
			t.Fatal("Run did not return after cancel")
		}
	})

	require.NotContains(t, logs.String(), "treadmill unavailable", "shutdown is not an outage")
}
