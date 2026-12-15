package treadmill

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"tinygo.org/x/bluetooth"

	"github.com/stretchr/testify/require"
)

func Test_untilDone_returnsOnCancelAndDiscardsLateResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		discarded := make(chan int, 1)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := untilDone(ctx,
			func() (int, error) {
				<-release

				return 7, nil
			},
			func(v int) { discarded <- v })
		require.ErrorIs(t, err, context.Canceled)
		require.Equal(t, "connect: context canceled", err.Error())

		close(release) // the blocked call finishes after the caller left
		synctest.Wait()
		require.Equal(t, 7, <-discarded)
	})
}

func Test_untilDone_returnsCallResult(t *testing.T) {
	want := errors.New("boom")

	v, err := untilDone(t.Context(), func() (int, error) { return 3, want },
		func(int) { t.Error("discarded a result the caller received") })
	require.ErrorIs(t, err, want)
	require.Equal(t, 3, v)
}

func Test_untilDone_ignoresLateFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := untilDone(ctx,
			func() (int, error) {
				<-release

				return 0, errors.New("boom")
			},
			func(int) { t.Error("discarded the zero value of a failed call") })
		require.ErrorIs(t, err, context.Canceled)

		close(release) // the blocked call fails after the caller left
		synctest.Wait()
	})
}

func Test_BLE_discard(t *testing.T) {
	live := func() *bleSession { return &bleSession{done: make(chan struct{})} }
	closed := func() *bleSession {
		s := live()
		s.finish()

		return s
	}

	tests := map[string]struct {
		current  *bleSession
		wantDrop bool
	}{
		"no session":           {nil, true},
		"live session at addr": {live(), false},
		"ended session":        {closed(), true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			b := &BLE{}
			b.current.Store(tt.current)

			dropped := false

			b.discard(bluetooth.Address{}, func() error {
				dropped = true

				return nil
			})
			require.Equal(t, tt.wantDrop, dropped)
		})
	}
}
