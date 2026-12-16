package osm_test

import (
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

func node(id int64, north, east float64) osmtest.Node {
	return osmtest.Node{ID: id, At: osmtest.At(north, east)}
}

// road goes north from node 1 to 5, 40 m apart; branch goes east from node 3 (80 m up).
var (
	road   = osmtest.Way{Nodes: []osmtest.Node{node(1, 0, 0), node(2, 40, 0), node(3, 80, 0), node(4, 120, 0), node(5, 160, 0)}}
	branch = osmtest.Way{Nodes: []osmtest.Node{node(3, 80, 0), node(6, 80, 40), node(7, 80, 80)}}
)

// northM is how far north of the origin the walker's n-th point is.
func northM(w *osm.Walker, n int) float64 {
	return (w.Points()[n].Lat - osmtest.Lat0) * osmtest.MetersPerDeg
}

func start(t *testing.T, p mapillary.Point, ways ...osmtest.Way) *osm.Walker {
	t.Helper()

	w, err := osmtest.Client(t, osmtest.Handler(ways...)).Start(t.Context(), p, 25)
	require.NoError(t, err)

	return w
}

// walk takes n default steps and returns how far north each point of the path is, rounded.
func walk(t *testing.T, w *osm.Walker, n int) []int {
	t.Helper()

	for range n {
		require.NoError(t, w.Next(t.Context(), ""))
	}

	out := make([]int, len(w.Points()))
	for i := range out {
		out[i] = int(northM(w, i) + 0.5)
	}

	return out
}

func Test_Start(t *testing.T) {
	t.Run("snaps the click to the way and heads the longer way", func(t *testing.T) {
		w := start(t, osmtest.At(50, 10), road)
		require.Equal(t, []int{50, 80}, walk(t, w, 0))
		require.InDelta(t, osmtest.Lon0, w.Points()[0].Lon, 1e-7)
		require.InDelta(t, 30, w.Points()[1].CumM, 0.5)
	})

	t.Run("the longer way can be backwards along the way", func(t *testing.T) {
		require.Equal(t, []int{110, 80}, walk(t, start(t, osmtest.At(110, 0), road), 0))
	})

	t.Run("no way near the click", func(t *testing.T) {
		_, err := osmtest.Client(t, osmtest.Handler(road)).Start(t.Context(), osmtest.At(50, 100), 25)
		require.ErrorIs(t, err, osm.ErrNoWay)
	})

	t.Run("motorways are never walked", func(t *testing.T) {
		for _, highway := range []string{"motorway", "motorway_link"} {
			m := road
			m.Highway = highway

			_, err := osmtest.Client(t, osmtest.Handler(m)).Start(t.Context(), osmtest.At(50, 0), 25)
			require.ErrorIs(t, err, osm.ErrNoWay, highway)
		}

		motorway := osmtest.Way{Highway: "motorway", Nodes: branch.Nodes}
		w := start(t, osmtest.At(10, 0), road, motorway)
		require.Equal(t, []int{10, 40, 80, 120}, walk(t, w, 2), "a motorway crossing makes no junction")
		require.InDelta(t, osmtest.Lon0, w.Points()[3].Lon, 1e-7)
	})

	t.Run("map data unavailable", func(t *testing.T) {
		down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGatewayTimeout) })

		_, err := osmtest.Client(t, down).Start(t.Context(), osmtest.At(50, 0), 25)
		require.ErrorIs(t, err, osm.ErrUnavailable)
	})

	t.Run("a query cut short is unavailable, not empty", func(t *testing.T) {
		cut := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"elements":[],"remark":"runtime error: Query timed out"}`))
		})

		_, err := osmtest.Client(t, cut).Start(t.Context(), osmtest.At(50, 0), 25)
		require.ErrorIs(t, err, osm.ErrUnavailable)
	})
}

func Test_Walker(t *testing.T) {
	t.Run("a junction offers the branches, straight on by default", func(t *testing.T) {
		w := start(t, osmtest.At(10, 0), road, branch)
		walk(t, w, 1) // to node 3

		bs, err := w.Branches(t.Context())
		require.NoError(t, err)
		require.Len(t, bs, 2)
		require.Equal(t, []string{"4", "6"}, []string{bs[0].Sequence, bs[1].Sequence})
		require.True(t, bs[0].Default)
		require.InDelta(t, 90, bs[1].TurnDeg, 1)

		require.ErrorIs(t, w.Next(t.Context(), "99"), mapillary.ErrNoBranch)
		require.NoError(t, w.Next(t.Context(), bs[1].Sequence))
		require.Greater(t, w.Points()[3].Lon, w.Points()[2].Lon)
	})

	t.Run("no branches between junctions", func(t *testing.T) {
		bs, err := start(t, osmtest.At(10, 0), road, branch).Branches(t.Context())
		require.NoError(t, err)
		require.Empty(t, bs)
	})

	t.Run("a dead end turns around to the last junction, then the other way from the start, then ends", func(t *testing.T) {
		w := start(t, osmtest.At(10, 0), road, branch)

		// up the road to its end, back to the junction, out the branch, then back past the start to node 1
		for w.Next(t.Context(), "") == nil {
			require.Less(t, len(w.Points()), 40, "the walk must end")
		}

		require.ErrorIs(t, w.Next(t.Context(), ""), mapillary.ErrEndOfPath)

		var got []string

		for i, p := range w.Points() {
			east := (p.Lon - osmtest.Lon0) * osmtest.MetersPerDeg * 0.6224
			got = append(got, strconv.Itoa(int(northM(w, i)+0.5))+","+strconv.Itoa(int(east+0.5)))
		}

		require.Equal(t, []string{
			"10,0", "40,0", "80,0", "120,0", "160,0", // to the dead end
			"120,0", "80,0", "80,40", "80,80", // back, out the branch
			"80,40", "80,0", "120,0", "160,0", "120,0", // back, retracing the first dead end too, as a Photo walk does
			"80,0", "40,0", "10,0", "0,0", // to the start and on, the other way
		}, got)
	})
}

func Test_Client(t *testing.T) {
	t.Run("a second walk reads the cache, and requests identify the app", func(t *testing.T) {
		var calls atomic.Int64

		h := osmtest.Handler(road)
		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)

			if r.UserAgent() != "test" || r.URL.Path != "/api/interpreter" {
				w.WriteHeader(http.StatusForbidden)

				return
			}

			h.ServeHTTP(w, r)
		}))

		for range 2 {
			_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
			require.NoError(t, err)
		}

		require.Equal(t, int64(1), calls.Load())
	})

	t.Run("a refusal is not retried at once", func(t *testing.T) {
		var calls atomic.Int64

		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusTooManyRequests)
		}))

		for range 3 {
			_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
			require.ErrorIs(t, err, osm.ErrUnavailable)
		}

		require.Equal(t, int64(1), calls.Load())
	})
}
