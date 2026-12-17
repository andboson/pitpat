package osm_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

func treeNode(id int, at mapillary.Point, tags map[string]string) map[string]any {
	return map[string]any{"type": "node", "id": id, "lat": at.Lat, "lon": at.Lon, "tags": tags}
}

func Test_Client_Trees(t *testing.T) {
	origin := osmtest.At(0, 0)

	t.Run("lists single trees and tree rows within the radius, with their leaf type, and caches them", func(t *testing.T) {
		row := []mapillary.Point{osmtest.At(20, -300), osmtest.At(20, 300)} // passes by, both ends far off
		h := &covering{elements: []map[string]any{
			treeNode(1, osmtest.At(10, 0), map[string]string{"natural": "tree", "leaf_type": "needleleaved"}),
			treeNode(4, osmtest.At(20, 0), map[string]string{"natural": "tree"}),
			treeNode(2, osmtest.At(0, 500), map[string]string{"natural": "tree"}), // too far
			treeNode(3, origin, map[string]string{"highway": "crossing"}),
			closedWay(1, row, map[string]string{"natural": "tree_row", "leaf_type": "mixed"}),
			closedWay(2, row, map[string]string{"barrier": "hedge"}),
			closedWay(4, []mapillary.Point{osmtest.At(500, -300), osmtest.At(500, 300)}, // too far
				map[string]string{"natural": "tree_row"}),
			closedWay(3, []mapillary.Point{osmtest.At(5, 0)}, map[string]string{"natural": "tree_row"}), // not a line
		}}
		c := osmtest.Client(t, h)

		for range 2 {
			trees, partial, err := c.Trees(t.Context(), origin, 100)

			require.NoError(t, err)
			require.False(t, partial)
			require.Equal(t, []osm.Tree{
				{Points: []mapillary.Point{osmtest.At(10, 0)}, Leaf: "needleleaved"},
				{Points: []mapillary.Point{osmtest.At(20, 0)}},
				{Points: row},
			}, trees)
		}

		require.Len(t, h.queries, 1, "cached")
		require.Contains(t, h.queries[0], `node["natural"="tree"]`)
		require.Contains(t, h.queries[0], `way["natural"="tree_row"]`)
	})

	t.Run("keeps its cache apart from that of the walkable ways", func(t *testing.T) {
		h := &covering{}
		c := osmtest.Client(t, h)

		_, _, err := c.Nearby(t.Context(), origin, 100)
		require.NoError(t, err)

		_, _, err = c.Trees(t.Context(), origin, 100)
		require.NoError(t, err)

		require.Len(t, h.queries, 2, "the trees are asked for, not read from the ways' cache")
	})

	t.Run("fails with no map data", func(t *testing.T) {
		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))

		_, _, err := c.Trees(t.Context(), origin, 100)

		require.ErrorIs(t, err, osm.ErrUnavailable)
	})
}

func Test_Client_Cover_plants(t *testing.T) {
	for name, tc := range map[string]struct {
		tags   map[string]string
		growth osm.Growth
		leaf   string
	}{
		"a wood":             {tags: map[string]string{"natural": "wood"}},
		"a conifer forest":   {tags: map[string]string{"landuse": "forest", "leaf_type": "needleleaved"}, leaf: "needleleaved"},
		"a broadleaf wood":   {tags: map[string]string{"natural": "wood", "leaf_type": "broadleaved"}, leaf: "broadleaved"},
		"a mixed wood":       {tags: map[string]string{"natural": "wood", "leaf_type": "mixed"}},
		"a park":             {tags: map[string]string{"leisure": "park"}, growth: osm.Park},
		"a park over scrub":  {tags: map[string]string{"leisure": "park", "natural": "scrub"}, growth: osm.Park},
		"a garden":           {tags: map[string]string{"leisure": "garden"}, growth: osm.Park},
		"scrub":              {tags: map[string]string{"natural": "scrub"}, growth: osm.Scrub},
		"a sports pitch":     {tags: map[string]string{"leisure": "pitch"}, growth: osm.Pitch},
		"meadow":             {tags: map[string]string{"landuse": "meadow"}},
		"heath":              {tags: map[string]string{"natural": "heath"}},
		"a park of hardwood": {tags: map[string]string{"leisure": "park", "leaf_type": "broadleaved"}, growth: osm.Park, leaf: "broadleaved"},
	} {
		t.Run(name, func(t *testing.T) {
			h := &covering{elements: []map[string]any{closedWay(1, box(0, 0, 50), tc.tags)}}

			areas, _, err := osmtest.Client(t, h).Cover(t.Context(), osmtest.At(0, 0), 100)

			require.NoError(t, err)
			require.Len(t, areas, 1)
			require.Equal(t, tc.growth, areas[0].Growth)
			require.Equal(t, tc.leaf, areas[0].Leaf)
		})
	}
}
