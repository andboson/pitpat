package walk

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func Test_Session_Record(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("samples sit on the path, between its images", func(t *testing.T) {
		r := newRig(t, false)
		r.view(t, 0) // builds the path ahead of the walker

		r.s.Tick(t0, 1.5, 0)

		r.counter = startM + 30 // the road's images are 20 m apart: 10 m past the second one
		r.s.Tick(t0.Add(time.Second), 1.5, time.Second)

		rec := r.s.Record()
		require.Equal(t, t0, rec.Start)
		require.Len(t, rec.Points, 2)
		require.InDelta(t, 51.5, rec.Points[0].Lat, 1e-9)

		a, b := r.view(t, 1).Steps[0], r.view(t, 2).Steps[0]
		require.InDelta(t, (a.Lat+b.Lat)/2, rec.Points[1].Lat, 1e-7)
		require.InDelta(t, 30, rec.DistanceM, 0)
	})

	t.Run("moving time sums the elapsed increases, not start to end, and survives a counter reset", func(t *testing.T) {
		r := newRig(t, false)
		r.view(t, 0)

		for i, elapsed := range []time.Duration{0, 1, 2, 3, 3, 3, 4, 1} { // paused after 3 s, the counter reset to 1 s at the end
			r.s.Tick(t0.Add(time.Duration(i)*time.Minute), 1.5, elapsed*time.Second)
		}

		require.Equal(t, 5*time.Second, r.s.Record().Moved)
	})

	t.Run("a belt that never moved leaves no track", func(t *testing.T) {
		r := newRig(t, false)
		r.s.Tick(t0, 0, 0)

		rec := r.s.Record()
		require.Empty(t, rec.Points)
		require.True(t, rec.Start.IsZero())
	})
}

func Test_NewSummary(t *testing.T) {
	r := newRig(t, false)
	r.view(t, 0)

	t0 := time.Date(2026, 12, 15, 10, 30, 5, 0, time.UTC)
	r.s.Tick(t0, 3.6, 0)
	r.counter = startM + 1000
	r.s.Tick(t0.Add(time.Second), 3.6, 600*time.Second)

	s := NewSummary(r.s.Record(), "Hyde Park")
	require.Equal(t, t0.Format(idLayout), s.ID)
	require.Equal(t, "Hyde Park", s.Place)
	require.InDelta(t, 1000, s.DistanceM, 0)
	require.InDelta(t, 600, s.MovingS, 0)
	require.InDelta(t, 6, s.AvgKmh, 1e-9)
	require.InDelta(t, 51.5, s.Lat, 1e-9)
}
