package osm_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

func house(id int, tags map[string]string) map[string]any {
	return closedWay(id, box(10, 10, 20), tags)
}

// footway is a walkable way through the points, as the elements of a walk query's answer.
func footway(points ...mapillary.Point) []map[string]any {
	ids := make([]int, len(points))
	out := make([]map[string]any, 0, len(points)+1)

	for i, p := range points {
		ids[i] = 1000 + i
		out = append(out, map[string]any{"type": "node", "id": ids[i], "lat": p.Lat, "lon": p.Lon})
	}

	return append(out, map[string]any{"type": "way", "id": 999, "nodes": ids, "tags": map[string]string{"highway": "footway"}})
}

func buildings(t *testing.T, elements ...map[string]any) []osm.Building {
	t.Helper()

	got, partial, err := osmtest.Client(t, &covering{elements: elements}).Buildings(t.Context(), osmtest.At(0, 0), 250)

	require.NoError(t, err)
	require.False(t, partial)
	require.NotNil(t, got) // an empty list in JSON, not null

	return got
}

// clockwise reports the way round a closed ring goes, seen from above with north up.
func clockwise(ring []mapillary.Point) bool {
	var area float64

	for i := 1; i < len(ring); i++ {
		a, b := ring[i-1], ring[i]
		area += (a.Lon-ring[0].Lon)*(b.Lat-ring[0].Lat) - (b.Lon-ring[0].Lon)*(a.Lat-ring[0].Lat)
	}

	return area < 0
}

func Test_Client_Buildings_footprints(t *testing.T) {
	t.Run("lists a building's outline counterclockwise, whichever way round it was mapped", func(t *testing.T) {
		mapped := box(10, 10, 20)
		slices.Reverse(mapped)

		for _, line := range [][]mapillary.Point{box(10, 10, 20), mapped} {
			got := buildings(t, closedWay(1, line, map[string]string{"building": "yes"}))

			require.Len(t, got, 1)
			require.Len(t, got[0].Rings, 1)
			require.False(t, clockwise(got[0].Rings[0]))
			require.ElementsMatch(t, line[1:], got[0].Rings[0][1:])
		}
	})

	t.Run("keeps a courtyard as a clockwise hole, and lists each outline of a multipolygon apart", func(t *testing.T) {
		got := buildings(t, relation(1, map[string]string{"building": "apartments"},
			box(0, 0, 50), box(10, 10, 20), box(100, 100, 10), box(15, 15, 5))) // the last stands in the courtyard

		require.Len(t, got, 3)

		courtyards := 0

		for _, b := range got {
			require.False(t, clockwise(b.Rings[0]))

			for _, hole := range b.Rings[1:] {
				courtyards++

				require.True(t, clockwise(hole))
			}
		}

		require.Equal(t, 1, courtyards)
	})

	t.Run("gives an island inside a courtyard its own courtyard", func(t *testing.T) {
		got := buildings(t, relation(1, map[string]string{"building": "yes"},
			box(0, 0, 80), box(10, 10, 60), box(20, 20, 40), box(30, 30, 20)))

		require.Len(t, got, 2)

		for i, sizes := range [][2][]mapillary.Point{{box(0, 0, 80), box(10, 10, 60)}, {box(20, 20, 40), box(30, 30, 20)}} {
			require.Len(t, got[i].Rings, 2)
			require.ElementsMatch(t, sizes[0][1:], got[i].Rings[0][1:])
			require.ElementsMatch(t, sizes[1][1:], got[i].Rings[1][1:])
		}
	})

	t.Run("keeps a courtyard that shares a corner with its outline", func(t *testing.T) {
		at := osmtest.At
		yard := []mapillary.Point{at(50, 0), at(30, 10), at(40, 20), at(50, 0)}

		got := buildings(t, relation(1, map[string]string{"building": "yes"}, box(0, 0, 50), yard))

		require.Len(t, got, 1)
		require.Len(t, got[0].Rings, 2)
		require.ElementsMatch(t, yard[1:], got[0].Rings[1][1:])
	})

	t.Run("leaves out underground ones, open roofs and what is no building", func(t *testing.T) {
		for name, tags := range map[string]map[string]string{
			"building=no":            {"building": "no"},
			"building=roof":          {"building": "roof"},
			"location=underground":   {"building": "yes", "location": "underground"},
			"underground parking":    {"building": "yes", "parking": "underground"},
			"a level below ground":   {"building": "yes", "layer": "-1"},
			"not tagged as building": {"landuse": "grass"},
		} {
			require.Empty(t, buildings(t, house(1, tags)), name)
		}
	})
}

func Test_Client_Buildings_height(t *testing.T) {
	for name, tc := range map[string]struct {
		tags map[string]string
		want float64
	}{
		"mapped height":                             {map[string]string{"height": "17.5"}, 17.5},
		"mapped height with its unit":               {map[string]string{"height": "12 m", "building:levels": "9"}, 12},
		"floor count":                               {map[string]string{"building:levels": "5"}, 15},
		"floors when height is no use":              {map[string]string{"height": "tall", "building:levels": "2"}, 6},
		"floors when height is too tall to be true": {map[string]string{"height": "5000", "building:levels": "2"}, 6},
	} {
		t.Run(name, func(t *testing.T) {
			tc.tags["building"] = "yes"

			got := buildings(t, house(1, tc.tags))

			require.Len(t, got, 1)
			require.InDelta(t, tc.want, got[0].HeightM, 0.001)
		})
	}

	t.Run("takes a zero height or floor count as unmapped", func(t *testing.T) {
		unmapped := buildings(t, house(1, map[string]string{"building": "yes"}))

		for _, key := range []string{"height", "building:levels"} {
			require.Equal(t, unmapped, buildings(t, house(1, map[string]string{"building": "yes", key: "0"})), key)
		}
	})

	t.Run("ignores a floor count making it too tall to be true", func(t *testing.T) {
		got := buildings(t, house(1, map[string]string{"building": "yes", "building:levels": "400"}))
		unmapped := buildings(t, house(1, map[string]string{"building": "yes"}))

		require.Equal(t, unmapped, got)
	})

	t.Run("gives an unmapped building 1 to 3 storeys, the same on every visit", func(t *testing.T) {
		elements := make([]map[string]any, 30)
		for i := range elements {
			elements[i] = house(i+1, map[string]string{"building": "yes"})
		}

		first := buildings(t, elements...)
		require.Equal(t, first, buildings(t, elements...))

		heights := map[float64]bool{}
		for _, b := range first {
			heights[b.HeightM] = true
		}

		require.Equal(t, map[float64]bool{3: true, 6: true, 9: true}, heights)
	})
}

func Test_Client_Buildings_passages(t *testing.T) {
	// the building is the square from 10 to 30 m north and east; its courtyard, when it has one, from 15 to 25 m
	at := osmtest.At
	plain := house(1, map[string]string{"building": "yes"})
	yard := relation(1, map[string]string{"building": "yes"}, box(10, 10, 20), box(15, 15, 10))

	for name, tc := range map[string]struct {
		building map[string]any
		way      []mapillary.Point
		drawn    int
	}{
		"a passage from wall to wall": {plain, []mapillary.Point{at(20, 0), at(20, 40)}, 0},
		"a corridor wholly inside":    {plain, []mapillary.Point{at(15, 15), at(25, 25)}, 0},
		"a way ending inside":         {plain, []mapillary.Point{at(20, 0), at(20, 20)}, 0},
		"a way through two corners":   {plain, []mapillary.Point{at(0, 0), at(40, 40)}, 0},
		"a way deep inside but by the courtyard's corner halfway": {
			yard, []mapillary.Point{at(12, 18), at(18, 12)}, 0,
		},
		"a passage into the courtyard":          {yard, []mapillary.Point{at(20, 0), at(20, 20)}, 0},
		"a way ending inside, by the courtyard": {yard, []mapillary.Point{at(12, 0), at(12, 14)}, 0},
		"just inside the wall":                  {plain, []mapillary.Point{at(10.2, 0), at(10.2, 40)}, 1},
		"a path up to the door":                 {plain, []mapillary.Point{at(20, 0), at(20, 10)}, 1},
		"a sidewalk along the wall":             {plain, []mapillary.Point{at(10, 0), at(10, 10), at(10, 30), at(10, 40)}, 1},
		"a path inside the courtyard":           {yard, []mapillary.Point{at(20, 16), at(20, 24)}, 1},
		"a way passing by":                      {plain, []mapillary.Point{at(0, 0), at(0, 40)}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			require.Len(t, buildings(t, append(footway(tc.way...), tc.building)...), tc.drawn)
		})
	}
}

func Test_Client_Buildings_separateOutlines(t *testing.T) {
	// two outlines of one mapped building, with a way through the first only
	at := osmtest.At
	got := buildings(t, append(footway(at(20, 0), at(20, 40)),
		relation(1, map[string]string{"building": "yes"}, box(10, 10, 20), box(100, 100, 20)))...)

	require.Len(t, got, 1)
	require.ElementsMatch(t, box(100, 100, 20)[1:], got[0].Rings[0][1:])
}

func Test_Client_Buildings_cornerPassage(t *testing.T) {
	// in steps of 2^-13 degrees, so that the way meets the corner exactly and not just beside it
	p := func(north, east float64) mapillary.Point {
		return mapillary.Point{Lat: 51.5048828125 + north/8192, Lon: 0.0048828125 + east/8192}
	}
	square := []mapillary.Point{p(1, 1), p(1, 3), p(3, 3), p(3, 1), p(1, 1)}

	// in at the south-west corner and out through the north wall
	got := buildings(t, append(footway(p(-5, -2), p(5, 3)), closedWay(1, square, map[string]string{"building": "yes"}))...)

	require.Empty(t, got)
}

// north is how the box of the cell north of the walker's starts in a query.
const north = "(51.51,0.00,"

func Test_Client_Buildings_reach(t *testing.T) {
	at := osmtest.At
	yes := map[string]string{"building": "yes"}

	t.Run("leaves out a building beyond the radius", func(t *testing.T) {
		require.Empty(t, buildings(t, closedWay(1, box(300, 300, 20), yes)))
	})

	t.Run("leaves out a building run through beyond the radius", func(t *testing.T) {
		long := closedWay(1, box(100, 10, 300), yes)

		require.Empty(t, buildings(t, append(footway(at(350, 0), at(350, 400)), long)...))
	})

	// a building from the walker's cell into the next one north, and a passage through it there
	long := closedWay(1, box(200, 10, 500), yes)
	passage := footway(at(650, 0), at(650, 600))

	t.Run("leaves out a building run through in a cell the walker isn't in", func(t *testing.T) {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			elements := []map[string]any{long}

			if q := r.FormValue("data"); strings.Contains(q, "highway") {
				elements = nil
				if strings.Contains(q, north) {
					elements = passage
				}
			}

			(&covering{elements: elements}).ServeHTTP(w, r)
		})

		got, partial, err := osmtest.Client(t, h).Buildings(t.Context(), at(0, 0), 250)

		require.NoError(t, err)
		require.False(t, partial)
		require.Empty(t, got)
	})

	t.Run("says partial when the ways there can't be loaded", func(t *testing.T) {
		h := &covering{elements: []map[string]any{long}}
		refusing := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if q := r.FormValue("data"); strings.Contains(q, "highway") && strings.Contains(q, north) {
				w.WriteHeader(http.StatusBadGateway)

				return
			}

			h.ServeHTTP(w, r)
		})

		got, partial, err := osmtest.Client(t, refusing).Buildings(t.Context(), at(0, 0), 250)

		require.NoError(t, err)
		require.True(t, partial)
		require.Len(t, got, 1)
	})

	t.Run("doesn't ask far and wide for an impossibly large building", func(t *testing.T) {
		h := &covering{elements: []map[string]any{closedWay(1, box(-10000, -10000, 20000), yes)}}

		_, _, err := osmtest.Client(t, h).Buildings(t.Context(), at(0, 0), 250)

		require.NoError(t, err)
		require.Len(t, h.queries, 4+3*5) // the buildings of 4 half cells, and the ways of the cells within 1.25 km
	})
}

func Test_Client_Buildings_failures(t *testing.T) {
	at := osmtest.At
	yes := map[string]string{"building": "yes"}

	// refuses the queries that have all the parts, and passes on the others
	refusing := func(h http.Handler, parts ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			q := r.FormValue("data")

			if !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(q, p) }) {
				w.WriteHeader(http.StatusBadGateway)

				return
			}

			h.ServeHTTP(w, r)
		}
	}

	t.Run("tries the ways cell that failed there after the others", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			// from the cell south of the walker's into the one north, with a passage through it in the north one
			tall := closedWay(1, []mapillary.Point{at(-700, 10), at(-700, 30), at(700, 30), at(700, 10), at(-700, 10)}, yes)
			passage := footway(at(650, 0), at(650, 60))

			h := refusing(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var elements []map[string]any

				switch q := r.FormValue("data"); {
				case !strings.Contains(q, "highway"):
					elements = []map[string]any{tall}
				case strings.Contains(q, north):
					elements = passage
				}

				(&covering{elements: elements}).ServeHTTP(w, r)
			}), "highway", "(51.49,0.00,") // the south cell stays broken
			c := osmtest.MemoryClient(t, h)

			// the south cell fails, which pauses downloads before the north one is asked for
			got, partial, err := c.Buildings(t.Context(), at(0, 0), 250)

			require.NoError(t, err)
			require.True(t, partial)
			require.Len(t, got, 1)

			time.Sleep(time.Minute)

			got, partial, err = c.Buildings(t.Context(), at(0, 0), 250)

			require.NoError(t, err)
			require.True(t, partial)
			require.Empty(t, got)
		})
	})

	t.Run("fails when the request is cancelled while loading the ways there", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		h := &covering{elements: []map[string]any{closedWay(1, box(200, 10, 500), yes)}}
		c := osmtest.MemoryClient(t, func(w http.ResponseWriter, r *http.Request) {
			if q := r.FormValue("data"); strings.Contains(q, "highway") && strings.Contains(q, north) {
				cancel()
			}

			h.ServeHTTP(w, r)
		})
		c.Interval = 0

		_, _, err := c.Buildings(ctx, at(0, 0), 250)

		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("says partial when the buildings of one cell can't be loaded", func(t *testing.T) {
		h := &covering{elements: []map[string]any{house(1, yes)}}
		c := osmtest.Client(t, refusing(h, `way["building"]`, "(51.5050,"))

		// the ways first, as the browser asks: after a failure downloads pause
		_, _, err := c.Nearby(t.Context(), at(400, 0), 500)
		require.NoError(t, err)

		got, partial, err := c.Buildings(t.Context(), at(400, 0), 500)

		require.NoError(t, err)
		require.True(t, partial)
		require.Len(t, got, 1)
	})
}

func Test_Client_Buildings_download(t *testing.T) {
	t.Run("asks once, then answers from the disk cache", func(t *testing.T) {
		h := &covering{elements: []map[string]any{house(1, map[string]string{"building": "yes"})}}
		c := osmtest.Client(t, h)

		var asked []string

		for range 2 {
			got, _, err := c.Buildings(t.Context(), osmtest.At(0, 0), 250)

			require.NoError(t, err)
			require.Len(t, got, 1)

			asked = asked[:0]

			for _, q := range h.queries {
				if strings.Contains(q, `way["building"]`) {
					asked = append(asked, q)
				}
			}
		}

		require.Len(t, asked, 4) // the half cells around, each once: the second pass asked for none
		require.Contains(t, asked[0], `rel["building"]["type"="multipolygon"](`)
		require.Len(t, h.queries, 4+1) // and once for the walkable ways
	})

	t.Run("says when there is no building data", func(t *testing.T) {
		down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })

		_, _, err := osmtest.Client(t, down).Buildings(t.Context(), osmtest.At(0, 0), 250)

		require.ErrorIs(t, err, osm.ErrUnavailable)
	})

	// answers building queries, and refuses those for the walkable ways that contain refused
	refusingWays := func(refused string) http.HandlerFunc {
		h := &covering{elements: []map[string]any{house(1, map[string]string{"building": "yes"})}}

		return func(w http.ResponseWriter, r *http.Request) {
			if q := r.FormValue("data"); strings.Contains(q, "highway") && strings.Contains(q, refused) {
				w.WriteHeader(http.StatusBadGateway)

				return
			}

			h.ServeHTTP(w, r)
		}
	}

	t.Run("fails rather than list buildings unchecked against the walkable ways", func(t *testing.T) {
		_, _, err := osmtest.Client(t, refusingWays("")).Buildings(t.Context(), osmtest.At(0, 0), 250)

		require.ErrorIs(t, err, osm.ErrUnavailable)
	})

	t.Run("says partial when the ways of one cell can't be loaded", func(t *testing.T) {
		c := osmtest.Client(t, refusingWays("(51.51,")) // of the two cells, the north one

		got, partial, err := c.Buildings(t.Context(), osmtest.At(400, 0), 500)

		require.NoError(t, err)
		require.True(t, partial)
		require.Len(t, got, 1)
	})
}
