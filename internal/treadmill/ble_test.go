package treadmill

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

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
