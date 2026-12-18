package walk

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/mapillary/mapillarytest"
)

const (
	testToken = "tok"
	startM    = 1000 // the events stream's total when the walk starts: not zero, to show the walk counts from its own start
)

// rig is a walk on a road going north (seqA, 20 m apart, A0-A15) with, from a point 5 m east of A2, a branch going
// east (seqB).
type rig struct {
	counter  uint32
	prefetch [][]string
	s        *Session
}

func newRig(t *testing.T, branch bool) *rig {
	t.Helper()

	road := mapillarytest.Line(mapillarytest.Road{Seq: "seqA", Lat: 51.5, North: 1, StepM: 20, N: 16})
	net := [][]mapillary.Image{road}

	if branch {
		net = append(net, mapillarytest.Line(mapillarytest.Road{Seq: "seqB", Lat: road[2].Lat, Lon: road[2].Lon + 5/mapillarytest.MetersPerDeg*1.6, East: 1, StepM: 20, N: 5}))
	}

	r := &rig{counter: startM}

	route, err := PhotoRoute(t.Context(), mapillarytest.Client(t, net...).NewWalker(testToken), "A0", nil)
	require.NoError(t, err)

	s := NewSession(t.Context(), Config{
		Route: route, Kind: Photo,
		Distance: func() uint32 { return r.counter },
		Prefetch: func(_ context.Context, ids []string) <-chan struct{} {
			r.prefetch = append(r.prefetch, ids)

			return nil
		},
	})
	t.Cleanup(s.Close)

	r.s = s

	return r
}

func (r *rig) view(t *testing.T, from int) View {
	t.Helper()

	v, err := r.s.View(t.Context(), from)
	require.NoError(t, err)

	return v
}

func ids(v View) []string {
	out := make([]string, len(v.Steps))
	for i, s := range v.Steps {
		out[i] = s.ID
	}

	return out
}

func Test_Session_extendsAndPrefetches(t *testing.T) {
	r := newRig(t, false)

	v := r.view(t, 0)
	require.Equal(t, uint32(startM), v.BaseM)
	require.Equal(t, []string{"A0", "A1", "A2", "A3", "A4", "A5", "A6", "A7", "A8"}, ids(v))  // built to 160 m
	require.Equal(t, []string{"A0", "A1", "A2", "A3", "A4", "A5", "A6", "A7"}, r.prefetch[0]) // those within 150 m

	r.counter += 100 // walked 100 m: the path grows past 250 m
	v = r.view(t, 9)

	require.Equal(t, []string{"A9", "A10", "A11", "A12", "A13"}, ids(v))
	require.Equal(t, 9, v.From)
	require.Equal(t, [][]string{{"A8", "A9", "A10", "A11", "A12"}}, r.prefetch[1:])
}

func Test_Session_stepCoordinates(t *testing.T) {
	r := newRig(t, false)

	got := r.view(t, 0).Steps[1]
	require.InDelta(t, 51.5+20/mapillarytest.MetersPerDeg, got.Lat, 1e-9) // road runs north: lat grows, lon stays
	require.InDelta(t, 0, got.Lon, 1e-9)
}

func Test_Session_junction(t *testing.T) {
	t.Run("is reported with its options and holds the path while the walker is short of it", func(t *testing.T) {
		r := newRig(t, true)

		v := r.view(t, 0)
		require.Equal(t, []string{"A0", "A1", "A2"}, ids(v))
		require.NotNil(t, v.Junction)
		require.Equal(t, 2, v.Junction.Index)
		require.Len(t, v.Junction.Branches, 2)

		left, right := v.Junction.Branches[0], v.Junction.Branches[1]
		require.Equal(t, "seqA", left.Sequence)
		require.True(t, left.Default)
		require.Equal(t, "seqB", right.Sequence)
		require.False(t, right.Default)
		require.Greater(t, right.TurnDeg, 45.0) // east of north is a right turn
	})

	t.Run("a choice made before arrival is taken", func(t *testing.T) {
		r := newRig(t, true)
		r.view(t, 0)

		require.NoError(t, r.s.Choose(2, "seqB"))

		v := r.view(t, 0)
		require.Nil(t, v.Junction)
		require.Contains(t, ids(v), "B1")
		require.NotContains(t, ids(v), "A3")
	})

	t.Run("with no choice the straightest branch is taken on arrival", func(t *testing.T) {
		r := newRig(t, true)
		r.view(t, 0)

		r.counter += 45 // at the junction

		v := r.view(t, 0)
		require.Nil(t, v.Junction)
		require.Contains(t, ids(v), "A3")
		require.NotContains(t, ids(v), "B1")
	})

	t.Run("a choice after arrival has no effect", func(t *testing.T) {
		r := newRig(t, true)
		r.view(t, 0)

		r.counter += 45
		require.ErrorIs(t, r.s.Choose(2, "seqB"), ErrTooLate)

		v := r.view(t, 0)
		require.Contains(t, ids(v), "A3")
		require.ErrorIs(t, r.s.Choose(2, "seqB"), ErrNoJunction)
	})

	t.Run("a choice must name a branch of the junction there", func(t *testing.T) {
		r := newRig(t, true)
		r.view(t, 0)

		require.ErrorIs(t, r.s.Choose(2, "seqZ"), mapillary.ErrNoBranch)
		require.ErrorIs(t, r.s.Choose(1, "seqB"), ErrNoJunction)
	})
}

func Test_Session_endOfRoad(t *testing.T) {
	r := newRig(t, false)

	r.counter += 1000

	v := r.view(t, 0)
	require.True(t, v.End)
	require.Equal(t, "A15", v.Steps[len(v.Steps)-1].ID)

	require.True(t, r.view(t, 15).End, "stays at the end")
}

func Test_Session_counterResetIsNoProgress(t *testing.T) {
	r := newRig(t, false)
	r.counter = 5 // the treadmill restarted

	require.Len(t, r.view(t, 0).Steps, 9)
}

func Test_Session_lookaheadBoundary(t *testing.T) {
	r := newRig(t, false)
	r.view(t, 0) // prefetched A0-A7

	r.counter += 9 // lookahead ends at 159 m, just short of A8 (160 m)
	r.view(t, 0)
	require.Len(t, r.prefetch, 1, "nothing new")

	r.counter += 2 // 161 m: A8 is in, A9 (180 m) is not
	r.view(t, 0)
	require.Equal(t, []string{"A8"}, r.prefetch[1])
}

func Test_Session_fromPastTheEnd(t *testing.T) {
	r := newRig(t, false)

	v := r.view(t, 1000)
	require.Equal(t, 9, v.From, "clamped to the path length")
	require.Empty(t, v.Steps)
}

func Test_Session_viewClampsNegativeFrom(t *testing.T) {
	r := newRig(t, false)

	v := r.view(t, -1)
	require.Equal(t, 0, v.From)
	require.Equal(t, "A0", v.Steps[0].ID)
}

// atJunction is a rig whose junction image sits at a whole 40 m, so the walker can stand exactly on it (the road's
// own distances are floats, a hair over 40).
func atJunction(t *testing.T) *rig {
	t.Helper()

	r := newRig(t, true)
	v := r.view(t, 0)
	require.NotNil(t, v.Junction)
	require.Equal(t, 2, v.Junction.Index)

	r.s.route.Steps()[2].CumM = 40

	return r
}

func Test_Session_junctionBoundary(t *testing.T) {
	t.Run("standing exactly on it is too late to choose", func(t *testing.T) {
		r := atJunction(t)
		r.counter += 40

		require.ErrorIs(t, r.s.Choose(2, "seqB"), ErrTooLate)
	})

	t.Run("one meter short, the choice still counts", func(t *testing.T) {
		r := atJunction(t)
		r.counter += 39

		require.NoError(t, r.s.Choose(2, "seqB"))
	})

	t.Run("standing exactly on it, the walker has reached it", func(t *testing.T) {
		r := atJunction(t)
		r.counter += 40

		v := r.view(t, 0)
		require.Nil(t, v.Junction)
		require.Contains(t, ids(v), "A3")
	})
}

func Test_Session_pickSurvivesFailedExtend(t *testing.T) {
	r := atJunction(t)
	r.s.choices[2] = "seqZ" // Next rejects it, standing in for any failure of Next
	r.counter += 45

	_, err := r.s.View(t.Context(), 0)
	require.ErrorIs(t, err, mapillary.ErrNoBranch)
	require.Equal(t, "seqZ", r.s.choices[2], "the pick is kept for the retry")
}

func Test_Session_failedExtendKeepsJunction(t *testing.T) {
	r := atJunction(t)
	r.s.choices[2] = "seqZ" // Next rejects it
	r.counter += 45

	_, err := r.s.View(t.Context(), 0)
	require.ErrorIs(t, err, mapillary.ErrNoBranch)
	require.NotNil(t, r.s.waiting, "the junction the client was shown stays")
}

func Test_Session_noPrefetchAfterClose(t *testing.T) {
	r := newRig(t, false)
	r.s.Close()

	r.view(t, 0)
	require.Empty(t, r.prefetch)
}

func Test_Session_speedUp(t *testing.T) {
	// the path is built as far ahead of the sped-up walker as of one walking at the belt's speed
	steps := func(speedUp float64) int {
		r := newRig(t, false)
		r.s.SetSpeedUp(speedUp)
		r.counter += 40

		return len(r.view(t, 0).Steps)
	}

	require.Greater(t, steps(4), steps(1))
}
