package treadmill

import (
	"context"
	"errors"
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

// link is one fake connection: its notify callback and a channel to drop it.
type link struct {
	notify chan func([]byte)
	drop   chan struct{}
}

// expectConnect makes radio's next Connect succeed and returns the link it hands out.
func expectConnect(ctrl *gomock.Controller, radio *MockRadio) *link {
	l := &link{notify: make(chan func([]byte), 1), drop: make(chan struct{})}

	sess := NewMockSession(ctrl)
	sess.EXPECT().Done().Return((<-chan struct{})(l.drop)).AnyTimes()
	sess.EXPECT().Close().Return(nil).AnyTimes()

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

		close(first.drop) // the link drops
		require.Equal(t, Disconnected, recvState(t, c))

		time.Sleep(retryEvery)
		require.Equal(t, Scanning, recvState(t, c))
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
		require.Equal(t, Disconnected, recvState(t, c))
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
		require.Equal(t, Disconnected, recvState(t, c))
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
	require.Equal(t, "scanning", Scanning.String())
	require.Equal(t, "State(7)", State(7).String())
	require.Equal(t, "State(-1)", State(-1).String())
}
