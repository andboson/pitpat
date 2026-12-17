package osm_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

func tagged(tags map[string]string, nodes ...osmtest.Node) osmtest.Way {
	return osmtest.Way{Tags: tags, Nodes: nodes}
}

// onBridge says which of the path's points end a segment that is on a bridge.
func onBridge(w *osm.Walker) []bool {
	out := make([]bool, len(w.Points()))
	for i, p := range w.Points() {
		out[i] = p.Bridge != 0
	}

	return out
}

func Test_Client_Nearby_bridges(t *testing.T) {
	t.Run("says which ways are bridges, and how wide", func(t *testing.T) {
		c := osmtest.Client(t, osmtest.Handler(
			tagged(map[string]string{"bridge": "yes"}, node(1, 0, 0), node(2, 0, 40)),
			tagged(map[string]string{"bridge": "boardwalk", "width": "3.5 m"}, node(3, 10, 0), node(4, 10, 40)),
			osmtest.Way{Highway: "residential", Tags: map[string]string{"bridge": "viaduct", "width": "wide"}, Nodes: []osmtest.Node{node(5, 20, 0), node(6, 20, 40)}},
			tagged(map[string]string{"bridge": "no", "width": "4"}, node(7, 30, 0), node(8, 30, 40)),
		))

		ways, _, err := c.Nearby(t.Context(), osmtest.At(0, 0), 100)

		require.NoError(t, err)
		require.Len(t, ways, 4)

		got := make([]osm.Line, len(ways))
		for i, w := range ways {
			got[i] = osm.Line{ID: w.ID, Bridge: w.Bridge, WidthM: w.WidthM}
		}

		require.Equal(t, []osm.Line{
			{ID: 1, Bridge: "yes", WidthM: 2},
			{ID: 2, Bridge: "boardwalk", WidthM: 3.5},
			{ID: 3, Bridge: "viaduct", WidthM: 7},
			{},
		}, got)
	})

	t.Run("lists the whole bridge, however far it reaches", func(t *testing.T) {
		bridge := map[string]string{"bridge": "yes"}
		c := osmtest.Client(t, osmtest.Cells(
			tagged(bridge, node(1, 0, 0), node(2, 0, 200)),
			tagged(bridge, node(2, 0, 200), node(3, 0, 400)),
			tagged(bridge, node(4, 0, 600), node(3, 0, 400)),
			tagged(nil, node(4, 0, 600), node(5, 0, 800)), // not the bridge any more
		))

		ways, partial, err := c.Nearby(t.Context(), osmtest.At(0, 0), 100)

		require.NoError(t, err)
		require.False(t, partial)
		require.Len(t, ways, 3)
	})

	t.Run("follows the bridge from a way's first node", func(t *testing.T) {
		bridge := map[string]string{"bridge": "yes"}
		c := osmtest.Client(t, osmtest.Cells(
			tagged(bridge, node(2, 0, 200), node(1, 0, 0)),
			tagged(bridge, node(3, 0, 400), node(2, 0, 200)),
		))

		ways, _, err := c.Nearby(t.Context(), osmtest.At(0, 0), 100)

		require.NoError(t, err)
		require.Len(t, ways, 2)
	})

	// The first cell ends about 346 m east of the origin: the third way is only in the next one.
	long := osmtest.Cells(
		tagged(map[string]string{"bridge": "yes"}, node(1, 0, 0), node(2, 0, 600)),
		tagged(map[string]string{"bridge": "yes"}, node(2, 0, 600), node(3, 0, 900)),
	)
	next := func(r *http.Request) bool { return strings.Contains(r.FormValue("data"), "(51.50,0.01,") }

	t.Run("follows the bridge into another cell", func(t *testing.T) {
		ways, partial, err := osmtest.Client(t, long).Nearby(t.Context(), osmtest.At(0, 0), 100)

		require.NoError(t, err)
		require.False(t, partial)
		require.Len(t, ways, 2)
	})

	t.Run("is partial when the far end's cell can't be loaded", func(t *testing.T) {
		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if next(r) {
				w.WriteHeader(http.StatusInternalServerError)

				return
			}

			long.ServeHTTP(w, r)
		}))

		ways, partial, err := c.Nearby(t.Context(), osmtest.At(0, 0), 100)

		require.NoError(t, err)
		require.True(t, partial)
		require.Len(t, ways, 1)
	})

	t.Run("fails when the caller gives up while the far end loads", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		c := osmtest.MemoryClient(t, func(w http.ResponseWriter, r *http.Request) {
			if next(r) {
				cancel()
			}

			long.ServeHTTP(w, r)
		})
		c.Interval = 0

		_, _, err := c.Nearby(ctx, osmtest.At(0, 0), 100)

		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("leaves a bridge out of reach that only a way on the ground leads to", func(t *testing.T) {
		c := osmtest.Client(t, osmtest.Handler(
			tagged(nil, node(1, 0, 0), node(2, 0, 200)),
			tagged(map[string]string{"bridge": "yes"}, node(2, 0, 200), node(3, 0, 300)),
		))

		ways, _, err := c.Nearby(t.Context(), osmtest.At(0, 0), 100)

		require.NoError(t, err)
		require.Len(t, ways, 1)
	})

	t.Run("keeps a deck's width within limits", func(t *testing.T) {
		c := osmtest.Client(t, osmtest.Handler(
			tagged(map[string]string{"bridge": "yes", "width": "0.5"}, node(1, 0, 0), node(2, 0, 40)),
			tagged(map[string]string{"bridge": "yes", "width": "50"}, node(3, 10, 0), node(4, 10, 40)),
		))

		ways, _, err := c.Nearby(t.Context(), osmtest.At(0, 0), 100)

		require.NoError(t, err)
		require.Len(t, ways, 2)
		require.InDelta(t, 1.5, ways[0].WidthM, 0)
		require.InDelta(t, 30, ways[1].WidthM, 0)
	})
}

func Test_Walker_bridges(t *testing.T) {
	bridge := tagged(map[string]string{"bridge": "yes"}, node(2, 40, 0), node(3, 80, 0))
	before := tagged(nil, node(1, 0, 0), node(2, 40, 0))
	after := tagged(nil, node(3, 80, 0), node(4, 120, 0))

	t.Run("marks the steps over a bridge, and those back after a dead end", func(t *testing.T) {
		w := start(t, osmtest.At(40, 0), before, bridge, after) // the longer way is over the bridge

		walk(t, w, 4) // to the end and back

		require.Equal(t, []bool{false, true, false, false, true, false}, onBridge(w))
		require.Equal(t, int64(2), w.Points()[1].Bridge)
	})

	t.Run("passing under a bridge stays on the ground", func(t *testing.T) {
		under := tagged(nil, node(5, 60, -40), node(6, 60, 40))

		w := start(t, osmtest.At(60, -40), under, bridge)

		require.Equal(t, []bool{false, false}, onBridge(w))
	})

	t.Run("a start mid-bridge is on the deck", func(t *testing.T) {
		w := start(t, osmtest.At(60, 0), before, bridge, after)

		require.Equal(t, []bool{false, true}, onBridge(w))
	})

	t.Run("a start mid-bridge is on the deck heading either way", func(t *testing.T) {
		for _, heading := range []float64{0, 180} {
			w, err := osmtest.Client(t, osmtest.Handler(before, bridge, after)).
				StartToward(t.Context(), osmtest.At(60, 0), 25, heading)

			require.NoError(t, err)
			require.Equal(t, []bool{false, true}, onBridge(w), "heading %v", heading)
		}
	})
}
