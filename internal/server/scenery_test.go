package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

func get(target string) call { return call{method: http.MethodGet, target: target} }

func coverAt(p mapillary.Point) call {
	return get(fmt.Sprintf("/api/walk/cover?lat=%f&lon=%f", p.Lat, p.Lon))
}

const grid = "/api/walk/elevation?lat=51.505&lon=0.005&dlat=0.00005&dlon=0.00008&rows=2&cols=3"

func Test_Walk_cover(t *testing.T) {
	t.Run("lists the land cover around the point, without a token", func(t *testing.T) {
		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"elements":[{"type":"way","id":1,"tags":{"natural":"water"},"geometry":[` +
				`{"lat":51.505,"lon":0.005},{"lat":51.505,"lon":0.006},{"lat":51.506,"lon":0.006},` +
				`{"lat":51.505,"lon":0.005}]}]}`))
		}))

		rec := e.do(t, coverAt(osmtest.At(0, 0)))

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"partial":false,"areas":[{"kind":"water","rings":[[`+
			`{"lat":51.505,"lon":0.005},{"lat":51.505,"lon":0.006},{"lat":51.506,"lon":0.006},`+
			`{"lat":51.505,"lon":0.005}]]}]}`, rec.Body.String())
	})

	down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })

	for name, tc := range map[string]struct {
		req    call
		code   int
		errKey string
	}{
		"map data unavailable": {coverAt(osmtest.At(0, 0)), http.StatusBadGateway, "map_unavailable"},
		"no point":             {get("/api/walk/cover"), http.StatusBadRequest, "bad_request"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := newEnv(t, false, "", down).do(t, tc.req)

			require.Equal(t, tc.code, rec.Code)
			require.JSONEq(t, `{"error":"`+tc.errKey+`"}`, rec.Body.String())
		})
	}
}

func Test_Walk_buildings(t *testing.T) {
	const target = "/api/walk/buildings?lat=51.505&lon=0.005"

	// its nearest corner is about 200 m north of the point
	const house = `{"elements":[{"type":"way","id":1,"tags":{"building":"yes","height":"8"},` +
		`"geometry":[{"lat":51.5068,"lon":0.005},{"lat":51.5068,"lon":0.006},{"lat":51.5078,"lon":0.006},` +
		`{"lat":51.5068,"lon":0.005}]}]}`

	t.Run("lists the footprints and heights around the point, without a token", func(t *testing.T) {
		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(house))
		}))

		rec := e.do(t, get(target))

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"partial":false,"buildings":[{"heightM":8,"rings":[[`+
			`{"lat":51.5068,"lon":0.005},{"lat":51.5068,"lon":0.006},{"lat":51.5078,"lon":0.006},`+
			`{"lat":51.5068,"lon":0.005}]]}]}`, rec.Body.String())
	})

	t.Run("says partial when part of the map data is missing", func(t *testing.T) {
		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// no walkable ways from the cell north of the point's
			if q := r.FormValue("data"); strings.Contains(q, "highway") && strings.Contains(q, "(51.51,") {
				w.WriteHeader(http.StatusBadGateway)

				return
			}

			_, _ = w.Write([]byte(house))
		}))

		rec := e.do(t, get("/api/walk/buildings?lat=51.5086&lon=0.005"))

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"partial":true`)
		require.Contains(t, rec.Body.String(), `"heightM":8`)
	})

	down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })

	for name, tc := range map[string]struct {
		req    call
		code   int
		errKey string
	}{
		"map data unavailable": {get(target), http.StatusBadGateway, "map_unavailable"},
		"no point":             {get("/api/walk/buildings"), http.StatusBadRequest, "bad_request"},
		"radius too small":     {get(target + "&radius=100"), http.StatusBadRequest, "bad_request"},
		"radius too large":     {get(target + "&radius=5000"), http.StatusBadRequest, "bad_request"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := newEnv(t, false, "", down).do(t, tc.req)

			require.Equal(t, tc.code, rec.Code)
			require.JSONEq(t, `{"error":"`+tc.errKey+`"}`, rec.Body.String())
		})
	}

	t.Run("refuses another site", func(t *testing.T) {
		req := get(target)
		req.mutate = func(r *http.Request) { r.Host = "evil.example" }

		require.Equal(t, http.StatusForbidden, newEnv(t, false, "", down).do(t, req).Code)
	})
}

func Test_Walk_elevation(t *testing.T) {
	t.Run("answers the heights of a grid from the south, without a token", func(t *testing.T) {
		e := newEnv(t, false, "", osmtest.Handler(park))

		rec := e.do(t, get(grid))

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"heights":[304.5,304.5,304.5,313.8,313.8,313.8]}`, rec.Body.String())
	})

	t.Run("says when there is no elevation data", func(t *testing.T) {
		e := newEnv(t, false, "", osmtest.Handler(park))
		e.groundDown.Store(true)

		rec := e.do(t, get(grid))

		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.JSONEq(t, `{"error":"elevation_unavailable"}`, rec.Body.String())

		// the walk itself doesn't need it
		rec = e.do(t, call{method: http.MethodPost, target: "/api/walk", body: `{"lat":51.505,"lon":0.005}`})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})

	for name, query := range map[string]string{
		"no point":             "dlat=0.00005&dlon=0.00008&rows=2&cols=3",
		"beyond mercator":      "lat=86&lon=0&dlat=0.00005&dlon=0.00008&rows=2&cols=3",
		"south of mercator":    "lat=-86&lon=0&dlat=0.00005&dlon=0.00008&rows=2&cols=3",
		"rows reach beyond it": "lat=85&lon=0&dlat=0.001&dlon=0.00008&rows=256&cols=3",
		"no spacing":           "lat=51&lon=0&dlat=0&dlon=0.00008&rows=2&cols=3",
		"spacing too wide":     "lat=51&lon=0&dlat=0.00005&dlon=1&rows=2&cols=3",
		"spacing not a number": "lat=51&lon=0&dlat=NaN&dlon=0.00008&rows=2&cols=3",
		"no rows":              "lat=51&lon=0&dlat=0.00005&dlon=0.00008&rows=0&cols=3",
		"too many columns":     "lat=51&lon=0&dlat=0.00005&dlon=0.00008&rows=2&cols=1000",
	} {
		t.Run(name, func(t *testing.T) {
			rec := newEnv(t, false, "", osmtest.Handler(park)).do(t, get("/api/walk/elevation?"+query))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}

	t.Run("refuses another site", func(t *testing.T) {
		e := newEnv(t, false, "", osmtest.Handler(park))

		for _, target := range []string{grid, coverAt(osmtest.At(0, 0)).target} {
			req := get(target)
			req.mutate = func(r *http.Request) { r.Host = "evil.example" }

			require.Equal(t, http.StatusForbidden, e.do(t, req).Code, target)
		}
	})
}

func Test_Walk_trees(t *testing.T) {
	const target = "/api/walk/trees?lat=51.505&lon=0.005"

	t.Run("lists the mapped trees around the point, without a token", func(t *testing.T) {
		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"elements":[{"type":"node","id":1,"lat":51.505,"lon":0.005,` +
				`"tags":{"natural":"tree","leaf_type":"broadleaved"}}]}`))
		}))

		rec := e.do(t, get(target))

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"partial":false,"trees":[{"leaf":"broadleaved","points":[{"lat":51.505,"lon":0.005}]}]}`,
			rec.Body.String())
	})

	t.Run("says partial when part of the map data is missing", func(t *testing.T) {
		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.FormValue("data"), "(51.51,") { // nothing from the cell north of the point's
				w.WriteHeader(http.StatusBadGateway)

				return
			}

			_, _ = w.Write([]byte(`{"elements":[]}`))
		}))

		rec := e.do(t, get("/api/walk/trees?lat=51.5086&lon=0.005"))

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"partial":true`)
	})

	down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })

	for name, tc := range map[string]struct {
		target string
		code   int
		errKey string
	}{
		"map data unavailable": {target, http.StatusBadGateway, "map_unavailable"},
		"no point":             {"/api/walk/trees", http.StatusBadRequest, "bad_request"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := newEnv(t, false, "", down).do(t, get(tc.target))

			require.Equal(t, tc.code, rec.Code)
			require.JSONEq(t, `{"error":"`+tc.errKey+`"}`, rec.Body.String())
		})
	}
}
