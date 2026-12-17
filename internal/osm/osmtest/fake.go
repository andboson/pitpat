// Package osmtest is a fake Overpass API over a fixed set of ways, for tests.
package osmtest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
)

// MetersPerDeg is the length of one degree of latitude.
const MetersPerDeg = 111_195.0

// Lat0 and Lon0 are the origin of At: the middle of a download cell.
const (
	Lat0 = 51.505
	Lon0 = 0.005
)

// At is the point north and east meters from the origin.
func At(north, east float64) mapillary.Point {
	return mapillary.Point{Lat: Lat0 + north/MetersPerDeg, Lon: Lon0 + east/(MetersPerDeg*0.6224)}
}

// Node is one node of a fake way.
type Node struct {
	ID int64
	At mapillary.Point
}

// Way is a fake way with a highway tag, "footway" when empty, and any other tags.
type Way struct {
	Highway string
	Tags    map[string]string
	Nodes   []Node
}

// Handler answers every query with all of the ways.
func Handler(ways ...Way) http.Handler {
	var elements []map[string]any

	for i, w := range ways {
		ids := make([]int64, len(w.Nodes))

		for j, n := range w.Nodes {
			ids[j] = n.ID
			elements = append(elements, map[string]any{"type": "node", "id": n.ID, "lat": n.At.Lat, "lon": n.At.Lon})
		}

		highway := w.Highway
		if highway == "" {
			highway = "footway"
		}

		tags := map[string]string{"highway": highway}
		maps.Copy(tags, w.Tags)

		elements = append(elements, map[string]any{"type": "way", "id": i + 1, "nodes": ids, "tags": tags})
	}

	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"elements": elements})
	})
}

// Cells answers like Handler, but with only the ways that have a node in the box asked for, as Overpass does.
func Cells(ways ...Way) http.Handler {
	all := Handler(ways...)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		south, west, north, east := box(r)

		rec := httptest.NewRecorder()
		all.ServeHTTP(rec, r)

		var answer struct {
			Elements []map[string]any `json:"elements"`
		}

		_ = json.Unmarshal(rec.Body.Bytes(), &answer)

		inside := map[float64]bool{}

		for _, e := range answer.Elements {
			if lat, ok := e["lat"].(float64); ok {
				lon, _ := e["lon"].(float64)
				id, _ := e["id"].(float64)
				inside[id] = lat >= south && lat < north && lon >= west && lon < east
			}
		}

		// every node stays, as a kept way needs those outside the box too
		answer.Elements = slices.DeleteFunc(answer.Elements, func(e map[string]any) bool {
			nodes, ok := e["nodes"].([]any)

			return ok && !slices.ContainsFunc(nodes, func(n any) bool {
				id, _ := n.(float64)

				return inside[id]
			})
		})

		_ = json.NewEncoder(w).Encode(answer)
	})
}

// box is the box of the query: south, west, north, east.
func box(r *http.Request) (float64, float64, float64, float64) {
	_, rest, _ := strings.Cut(r.FormValue("data"), "(")
	inside, _, _ := strings.Cut(rest, ")")

	var v [4]float64
	for i, s := range strings.SplitN(inside, ",", len(v)) {
		v[i], _ = strconv.ParseFloat(s, 64)
	}

	return v[0], v[1], v[2], v[3]
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// MemoryClient is a client of one server that runs h in process, with the default spacing between requests, so it
// works in a synctest bubble. A request whose context ends while h runs fails with the context's error.
func MemoryClient(t *testing.T, h http.HandlerFunc) *osm.Client {
	t.Helper()

	c := osm.NewClient("test", t.TempDir())
	c.Servers = c.Servers[:1]
	c.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		h(rec, r)

		if err := r.Context().Err(); err != nil {
			return nil, fmt.Errorf("fake request: %w", err)
		}

		return rec.Result(), nil
	})}

	return c
}

// Client returns a client of a server running h, caching in a temp dir, with no spacing between requests.
func Client(t *testing.T, h http.Handler) *osm.Client {
	t.Helper()

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	c := osm.NewClient("test", t.TempDir())
	c.Servers, c.Interval = []osm.Server{{URL: srv.URL}}, 0

	return c
}
