package osm_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

// box is the closed outline of a square with sides of size meters and its south-west corner at north, east.
func box(north, east, size float64) []mapillary.Point {
	return []mapillary.Point{
		osmtest.At(north, east), osmtest.At(north, east+size), osmtest.At(north+size, east+size),
		osmtest.At(north+size, east), osmtest.At(north, east),
	}
}

func closedWay(id int, line []mapillary.Point, tags map[string]string) map[string]any {
	return map[string]any{"type": "way", "id": id, "geometry": line, "tags": tags}
}

func relation(id int, tags map[string]string, members ...[]mapillary.Point) map[string]any {
	ms := make([]map[string]any, len(members))
	for i, m := range members {
		ms[i] = map[string]any{"type": "way", "geometry": m}
	}

	tags["type"] = "multipolygon"

	return map[string]any{"type": "relation", "id": id, "members": ms, "tags": tags}
}

// covering answers every query with elements and records the queries.
type covering struct {
	elements []map[string]any

	mu      sync.Mutex
	queries []string
}

func (h *covering) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.queries = append(h.queries, r.FormValue("data"))
	h.mu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{"elements": h.elements})
}

func kinds(areas []osm.Area) []string {
	out := make([]string, len(areas))
	for i, a := range areas {
		out[i] = string(a.Kind)
	}

	return out
}

func Test_Client_Cover(t *testing.T) {
	origin := osmtest.At(0, 0)

	t.Run("names the land cover by its tags, larger areas first so smaller ones are drawn over them, water last", func(t *testing.T) {
		tagged := []map[string]string{
			{"natural": "water"},
			{"landuse": "reservoir"},
			{"natural": "wood"},
			{"landuse": "forest"},
			{"leisure": "park"},
			{"landuse": "meadow"},
			{"natural": "heath"},
			{"amenity": "parking"},
			{"place": "square"},
			{"highway": "pedestrian", "area": "yes"},
			{"natural": "beach"},
			{"landuse": "residential"},
		}
		want := []string{"forest", "forest", "grass", "grass", "grass", "paved", "paved", "paved", "sand", "urban", "water", "water"}
		h := &covering{}

		for i, tags := range tagged { // each smaller than the one before, handed over smallest first
			h.elements = append([]map[string]any{closedWay(i+1, box(0, 0, float64(100-i)), tags)}, h.elements...)
		}

		areas, partial, err := osmtest.Client(t, h).Cover(t.Context(), origin, 100)

		require.NoError(t, err)
		require.False(t, partial)
		require.Equal(t, want, kinds(areas))
		require.Len(t, areas[0].Rings, 1)
		require.Equal(t, box(0, 0, 98), areas[0].Rings[0]) // the wood, the largest that isn't water
	})

	t.Run("draws the sea to the right of an open coastline, and none for an island", func(t *testing.T) {
		coast := []mapillary.Point{osmtest.At(0, -100), osmtest.At(0, 0), osmtest.At(0, 100)} // east: land to the north
		h := &covering{elements: []map[string]any{
			closedWay(1, coast, map[string]string{"natural": "coastline"}),
			closedWay(2, box(50, 50, 20), map[string]string{"natural": "coastline"}),
		}}

		areas, _, err := osmtest.Client(t, h).Cover(t.Context(), origin, 100)

		require.NoError(t, err)
		require.Equal(t, []string{"water", "water"}, kinds(areas)) // a quad a segment

		south := osmtest.At(-1000, 0).Lat

		for _, p := range append(areas[0].Rings[0], areas[1].Rings[0]...) {
			require.LessOrEqual(t, p.Lat, osmtest.At(0, 0).Lat+1e-9)
			require.GreaterOrEqual(t, p.Lat, south-1e-6)
		}
	})

	t.Run("draws water over larger areas, so a river isn't lost under the park it crosses", func(t *testing.T) {
		h := &covering{elements: []map[string]any{
			closedWay(1, box(0, 0, 90), map[string]string{"natural": "water"}),
			closedWay(2, box(0, 0, 50), map[string]string{"leisure": "park"}),
		}}

		areas, _, err := osmtest.Client(t, h).Cover(t.Context(), origin, 100)

		require.NoError(t, err)
		require.Equal(t, []osm.Kind{osm.Grass, osm.Water}, []osm.Kind{areas[0].Kind, areas[1].Kind})
	})

	t.Run("paints a hard-surfaced pitch as paved", func(t *testing.T) {
		for surface, want := range map[string]osm.Kind{
			"": osm.Grass, "grass": osm.Grass, "artificial_turf": osm.Grass,
			"asphalt": osm.Paved, "concrete": osm.Paved, "acrylic": osm.Paved,
		} {
			h := &covering{elements: []map[string]any{
				closedWay(1, box(0, 0, 50), map[string]string{"leisure": "pitch", "surface": surface}),
			}}

			areas, _, err := osmtest.Client(t, h).Cover(t.Context(), origin, 100)

			require.NoError(t, err)
			require.Equal(t, []string{string(want)}, kinds(areas), surface)
		}
	})

	t.Run("leaves out what isn't ground cover", func(t *testing.T) {
		h := &covering{elements: []map[string]any{
			closedWay(1, box(0, 0, 50), map[string]string{"building": "yes"}),
			closedWay(2, box(0, 0, 50), map[string]string{"amenity": "parking", "parking": "underground"}),
			closedWay(3, box(0, 0, 50), map[string]string{"landuse": "reservoir", "location": "underground"}),
			closedWay(4, box(0, 0, 50), map[string]string{"highway": "footway"}),
			closedWay(5, box(0, 0, 50)[:3], map[string]string{"natural": "water"}), // not closed
		}}

		areas, _, err := osmtest.Client(t, h).Cover(t.Context(), origin, 100)

		require.NoError(t, err)
		require.Empty(t, areas)
		require.NotNil(t, areas) // an empty list in JSON, not null
	})

	t.Run("joins a multipolygon's member ways into rings", func(t *testing.T) {
		outer, inner := box(0, 0, 80), box(20, 20, 10)
		half := []mapillary.Point{outer[4], outer[3], outer[2]} // the second half, mapped the other way round
		h := &covering{elements: []map[string]any{
			relation(1, map[string]string{"natural": "wood"}, outer[:3], half, inner),
		}}

		areas, _, err := osmtest.Client(t, h).Cover(t.Context(), origin, 100)

		require.NoError(t, err)
		require.Equal(t, []string{"forest"}, kinds(areas))
		require.Equal(t, [][]mapillary.Point{outer, inner}, areas[0].Rings)
	})

	t.Run("lists the areas reaching the radius, each once", func(t *testing.T) {
		h := &covering{elements: []map[string]any{
			closedWay(1, box(-2000, -2000, 4000), map[string]string{"natural": "wood"}), // all around
			closedWay(2, box(0, 700, 50), map[string]string{"leisure": "park"}),         // too far
		}}

		areas, _, err := osmtest.Client(t, h).Cover(t.Context(), osmtest.At(400, 0), 500) // several cells

		require.NoError(t, err)
		require.Equal(t, []string{"forest"}, kinds(areas))
	})

	t.Run("asks for areas around the cell as well, and keeps them apart from the ways", func(t *testing.T) {
		h := &covering{elements: []map[string]any{closedWay(1, box(0, 0, 50), map[string]string{"leisure": "park"})}}
		c := osmtest.Client(t, h)

		for range 2 {
			_, _, err := c.Cover(t.Context(), origin, 100)
			require.NoError(t, err)
		}

		require.Len(t, h.queries, 1, "cached")
		require.Contains(t, h.queries[0], "is_in(51.505,0.005)")
		require.Contains(t, h.queries[0], "(pivot.")

		_, _, err := c.Nearby(t.Context(), origin, 100)
		require.NoError(t, err)
		require.Len(t, h.queries, 2)
	})

	t.Run("fails with no map data", func(t *testing.T) {
		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))

		_, _, err := c.Cover(t.Context(), origin, 100)

		require.ErrorIs(t, err, osm.ErrUnavailable)
	})
}

func Test_Client_Nearby_surface(t *testing.T) {
	for name, tc := range map[string]struct {
		highway, surface string
		paved            bool
	}{
		"a street":           {highway: "residential", paved: true},
		"a footway":          {highway: "footway", paved: true},
		"a path":             {highway: "path"},
		"a track":            {highway: "track"},
		"a surfaced path":    {highway: "path", surface: "asphalt", paved: true},
		"a gravel footway":   {highway: "footway", surface: "gravel"},
		"a cobbled street":   {highway: "residential", surface: "cobblestone", paved: true},
		"an unpaved roadway": {highway: "service", surface: "unpaved"},
	} {
		t.Run(name, func(t *testing.T) {
			way := osmtest.Way{Highway: tc.highway, Nodes: []osmtest.Node{node(1, 0, 0), node(2, 40, 0)}}
			if tc.surface != "" {
				way.Tags = map[string]string{"surface": tc.surface}
			}

			lines, _, err := osmtest.Client(t, osmtest.Handler(way)).Nearby(t.Context(), osmtest.At(0, 0), 100)

			require.NoError(t, err)
			require.Len(t, lines, 1)
			require.Equal(t, tc.paved, lines[0].Paved)
		})
	}
}
