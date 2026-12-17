package osm_test

import (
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
		c := osmtest.Client(t, osmtest.Handler(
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
}
