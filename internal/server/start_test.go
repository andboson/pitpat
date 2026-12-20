package server

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/nominatim"
)

const secretToken = "MLY|secret-token"

// startEnv is a handler wired to fake Nominatim and Mapillary servers.
type startEnv struct {
	h        http.Handler
	geo      *nominatim.Client
	geoCalls *atomic.Int32
	mlyCalls *atomic.Int32
}

func newStartEnv(t *testing.T, token string, geo, mly http.HandlerFunc) startEnv {
	t.Helper()

	var geoCalls, mlyCalls atomic.Int32

	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		geoCalls.Add(1)
		geo(w, r)
	}))
	t.Cleanup(geoSrv.Close)

	mlySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mlyCalls.Add(1)
		mly(w, r)
	}))
	t.Cleanup(mlySrv.Close)

	cfg := config.Default()
	cfg.MapillaryToken = token

	geoClient := &nominatim.Client{HTTP: geoSrv.Client(), BaseURL: geoSrv.URL, UserAgent: "pitpat/test"}
	h, _ := Handler(NewEvents(), config.NewStore("", cfg),
		&mapillary.Client{HTTP: mlySrv.Client(), BaseURL: mlySrv.URL, TileURL: mlySrv.URL}, geoClient, nil, nil, nil, nil)

	return startEnv{h: h, geo: geoClient, geoCalls: &geoCalls, mlyCalls: &mlyCalls}
}

func (e startEnv) get(t *testing.T, target string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	req.Host = localHost
	req.RemoteAddr = "127.0.0.1:50000"

	if mutate != nil {
		mutate(req)
	}

	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)

	return rec
}

// captureLogs routes slog to the returned buffer for the rest of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var logs bytes.Buffer

	old := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	return &logs
}

func unused(t *testing.T) http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) { t.Error("unexpected upstream call") }
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func Test_Places(t *testing.T) {
	t.Run("maps results and identifies the app to Nominatim", func(t *testing.T) {
		var ua, q string

		e := newStartEnv(t, secretToken, func(w http.ResponseWriter, r *http.Request) {
			ua, q = r.Header.Get("User-Agent"), r.URL.Query().Get("q")

			_, _ = w.Write([]byte(`[{"display_name":"Lisbon, Portugal","lat":"38.7","lon":"-9.1","boundingbox":["38.6","38.8","-9.2","-9.0"]}]`))
		}, unused(t))

		rec := e.get(t, "/api/places?q=lisbon", nil)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"places":[{"name":"Lisbon, Portugal","lat":38.7,"lon":-9.1,"bbox":[38.6,38.8,-9.2,-9.0]}]}`,
			rec.Body.String())
		require.Equal(t, "pitpat/test", ua)
		require.Equal(t, "lisbon", q)
	})

	t.Run("no results is an empty list", func(t *testing.T) {
		e := newStartEnv(t, "", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) }, unused(t))

		rec := e.get(t, "/api/places?q=zzzz", nil)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"places":[]}`, rec.Body.String())
	})

	t.Run("unreachable Nominatim is a 502", func(t *testing.T) {
		e := newStartEnv(t, "", status(http.StatusServiceUnavailable), unused(t))

		rec := e.get(t, "/api/places?q=x", nil)

		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.JSONEq(t, `{"error":"unreachable"}`, rec.Body.String())
	})

	t.Run("a search that would queue too long is a 429 with Retry-After", func(t *testing.T) {
		e := newStartEnv(t, "", status(http.StatusOK), unused(t))

		// Abandoned searches still hold their slots, so four of them fill the queue without any waiting.
		gone, cancel := context.WithCancel(t.Context())
		cancel()

		for range 4 {
			_, _ = e.geo.Search(gone, "x")
		}

		before := e.geoCalls.Load()
		rec := e.get(t, "/api/places?q=x", nil)

		require.Equal(t, http.StatusTooManyRequests, rec.Code)
		require.Equal(t, "3", rec.Header().Get("Retry-After"))
		require.JSONEq(t, `{"error":"busy"}`, rec.Body.String())
		require.Equal(t, before, e.geoCalls.Load(), "a refused search is never sent")
	})

	t.Run("an empty query never reaches Nominatim", func(t *testing.T) {
		e := newStartEnv(t, "", unused(t), unused(t))

		require.Equal(t, http.StatusBadRequest, e.get(t, "/api/places?q=%20", nil).Code)
	})
}

func Test_Place(t *testing.T) {
	t.Run("returns the name and identifies the app to Nominatim", func(t *testing.T) {
		var ua, lat, lon string

		e := newStartEnv(t, "", func(w http.ResponseWriter, r *http.Request) {
			ua, lat, lon = r.Header.Get("User-Agent"), r.URL.Query().Get("lat"), r.URL.Query().Get("lon")

			_, _ = w.Write([]byte(`{"display_name":"Rua Augusta, Lisbon"}`))
		}, unused(t))

		rec := e.get(t, "/api/place?lat=38.7&lon=-9.1", nil)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"name":"Rua Augusta, Lisbon"}`, rec.Body.String())
		require.Equal(t, []string{"pitpat/test", "38.7", "-9.1"}, []string{ua, lat, lon})
	})

	t.Run("a bad position never reaches Nominatim", func(t *testing.T) {
		e := newStartEnv(t, "", unused(t), unused(t))

		for _, q := range []string{"", "lat=1", "lat=x&lon=1", "lat=91&lon=1", "lat=1&lon=181"} {
			require.Equal(t, http.StatusBadRequest, e.get(t, "/api/place?"+q, nil).Code, q)
		}
	})

	t.Run("a lookup that would queue too long is a 429", func(t *testing.T) {
		e := newStartEnv(t, "", status(http.StatusOK), unused(t))

		gone, cancel := context.WithCancel(t.Context())
		cancel()

		for range 4 {
			_, _ = e.geo.Reverse(gone, 1, 1)
		}

		rec := e.get(t, "/api/place?lat=1&lon=1", nil)

		require.Equal(t, http.StatusTooManyRequests, rec.Code)
		require.Equal(t, "3", rec.Header().Get("Retry-After"))
		require.JSONEq(t, `{"error":"busy"}`, rec.Body.String())
	})

	t.Run("unreachable Nominatim is a 502", func(t *testing.T) {
		e := newStartEnv(t, "", status(http.StatusServiceUnavailable), unused(t))

		require.Equal(t, http.StatusBadGateway, e.get(t, "/api/place?lat=1&lon=1", nil).Code)
	})
}

func Test_Tiles(t *testing.T) {
	t.Run("proxies the tile with the token added server-side", func(t *testing.T) {
		var gotPath, gotToken string

		e := newStartEnv(t, secretToken, unused(t), func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotToken = r.URL.Path, r.URL.Query().Get("access_token")

			_, _ = w.Write([]byte("pbf"))
		})

		rec := e.get(t, "/api/tiles/14/8186/5448", nil)

		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "pbf", rec.Body.String())
		require.Equal(t, "application/vnd.mapbox-vector-tile", rec.Header().Get("Content-Type"))
		require.Equal(t, "/maps/vtp/mly1_public/2/14/8186/5448", gotPath)
		require.Equal(t, secretToken, gotToken)
		// What the browser sees never holds the token, in the body or any header.
		require.NotContains(t, rec.Body.String(), "secret-token")
		require.NotContains(t, fmt.Sprint(rec.Header()), "secret-token")
	})

	t.Run("no tile there is a 404", func(t *testing.T) {
		e := newStartEnv(t, secretToken, unused(t), status(http.StatusNotFound))

		require.Equal(t, http.StatusNotFound, e.get(t, "/api/tiles/6/1/1", nil).Code)
	})

	t.Run("no saved token is a 409 without calling Mapillary", func(t *testing.T) {
		e := newStartEnv(t, "", unused(t), unused(t))

		rec := e.get(t, "/api/tiles/6/1/1", nil)

		require.Equal(t, http.StatusConflict, rec.Code)
		require.JSONEq(t, `{"error":"no_token"}`, rec.Body.String())
	})

	t.Run("a rejected token is a 401", func(t *testing.T) {
		e := newStartEnv(t, secretToken, unused(t), status(http.StatusForbidden))

		require.Equal(t, http.StatusUnauthorized, e.get(t, "/api/tiles/6/1/1", nil).Code)
	})

	t.Run("out-of-range tiles never reach Mapillary", func(t *testing.T) {
		e := newStartEnv(t, secretToken, unused(t), unused(t))

		for _, p := range []string{"/api/tiles/15/0/0", "/api/tiles/3/8/0", "/api/tiles/3/0/-1", "/api/tiles/a/b/c"} {
			require.Equal(t, http.StatusBadRequest, e.get(t, p, nil).Code, p)
		}
	})

	t.Run("failures are logged without the token or the tile URL", func(t *testing.T) {
		logs := captureLogs(t)

		e := newStartEnv(t, secretToken, unused(t), status(http.StatusInternalServerError))
		rec := e.get(t, "/api/tiles/6/1/1", nil)

		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.NotEmpty(t, logs.String(), "the failure should be logged")
		require.NotContains(t, logs.String(), "secret-token")
		require.NotContains(t, logs.String(), "access_token")
		require.NotContains(t, rec.Body.String(), "secret-token")

		// A transport failure is where a URL error would usually leak the token.
		logs.Reset()

		bad, _ := Handler(NewEvents(), config.NewStore("", config.Config{MapillaryToken: secretToken}),
			&mapillary.Client{HTTP: &http.Client{}, TileURL: "http://127.0.0.1:1"}, nominatim.NewClient("test"), nil, nil, nil, nil)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/tiles/6/1/1", nil)
		req.Host = localHost
		req.RemoteAddr = "127.0.0.1:50000"
		bad.ServeHTTP(httptest.NewRecorder(), req)

		require.NotEmpty(t, logs.String())
		require.NotContains(t, logs.String(), "secret-token")
		require.NotContains(t, logs.String(), "access_token")
	})
}

func Test_NearestImage(t *testing.T) {
	const images = `{"data":[
		{"id":"111","sequence":"seqA","geometry":{"type":"Point","coordinates":[2.3001,48.8588]}},
		{"id":"222","sequence":"seqB","geometry":{"type":"Point","coordinates":[2.30002,48.8588]}}]}`

	serve := func(t *testing.T, response string) startEnv {
		t.Helper()

		return newStartEnv(t, secretToken, unused(t), func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "OAuth "+secretToken {
				w.WriteHeader(http.StatusUnauthorized)

				return
			}

			_, _ = w.Write([]byte(response))
		})
	}

	t.Run("returns the closest image", func(t *testing.T) {
		rec := serve(t, images).get(t, "/api/images/nearest?lat=48.8588&lon=2.3&radius=100", nil)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"id":"222","sequence":"seqB","lat":48.8588,"lon":2.30002}`, rec.Body.String())
	})

	t.Run("prefers the clicked sequence", func(t *testing.T) {
		rec := serve(t, images).get(t, "/api/images/nearest?lat=48.8588&lon=2.3&radius=100&sequence=seqA", nil)

		require.JSONEq(t, `{"id":"111","sequence":"seqA","lat":48.8588,"lon":2.3001}`, rec.Body.String())
	})

	t.Run("no imagery near the click is a 404 no_imagery", func(t *testing.T) {
		rec := serve(t, `{"data":[]}`).get(t, "/api/images/nearest?lat=48.8588&lon=2.3", nil)

		require.Equal(t, http.StatusNotFound, rec.Code)
		require.JSONEq(t, `{"error":"no_imagery"}`, rec.Body.String())
	})

	t.Run("bad coordinates or radius never reach Mapillary", func(t *testing.T) {
		e := newStartEnv(t, secretToken, unused(t), unused(t))

		for _, q := range []string{"", "lat=x&lon=1", "lat=91&lon=0", "lat=0&lon=181", "lat=0&lon=0&radius=0", "lat=0&lon=0&radius=9999", "lat=0&lon=0&radius=x"} {
			require.Equal(t, http.StatusBadRequest, e.get(t, "/api/images/nearest?"+q, nil).Code, q)
		}
	})

	t.Run("no saved token is a 409", func(t *testing.T) {
		e := newStartEnv(t, "", unused(t), unused(t))

		require.Equal(t, http.StatusConflict, e.get(t, "/api/images/nearest?lat=1&lon=1", nil).Code)
	})

	t.Run("an outage is a 502", func(t *testing.T) {
		e := newStartEnv(t, secretToken, unused(t), status(http.StatusBadGateway))

		require.Equal(t, http.StatusBadGateway, e.get(t, "/api/images/nearest?lat=1&lon=1", nil).Code)
	})
}

func Test_StartRoutes_rejectForeignRequests(t *testing.T) {
	routes := []string{"/api/places?q=x", "/api/place?lat=1&lon=1", "/api/tiles/6/1/1", "/api/images/nearest?lat=1&lon=1"}
	foreign := map[string]func(*http.Request){
		"foreign Origin": func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"foreign Host (DNS rebinding)": func(r *http.Request) {
			r.Host = "evil.example:8080"
			r.Header.Set("Origin", "http://evil.example:8080")
		},
		"private IPv4 Host": func(r *http.Request) {
			r.Host = "192.168.1.5:8080"
			r.Header.Set("Origin", "http://192.168.1.5:8080")
		},
	}

	for _, route := range routes {
		for name, mutate := range foreign {
			t.Run(strings.SplitN(route, "?", 2)[0]+" "+name, func(t *testing.T) {
				e := newStartEnv(t, secretToken, unused(t), unused(t))

				require.Equal(t, http.StatusForbidden, e.get(t, route, mutate).Code)
				require.Zero(t, e.geoCalls.Load()+e.mlyCalls.Load())
			})
		}
	}
}

func Test_Routes_abandonedRequestIsQuiet(t *testing.T) {
	for _, route := range []string{"/api/places?q=x", "/api/place?lat=1&lon=1", "/api/tiles/6/1/1", "/api/images/nearest?lat=1&lon=1"} {
		t.Run(strings.SplitN(route, "?", 2)[0], func(t *testing.T) {
			logs := captureLogs(t)
			e := newStartEnv(t, secretToken, status(http.StatusOK), status(http.StatusOK))

			gone, cancel := context.WithCancel(t.Context())
			cancel()

			rec := e.get(t, route, func(r *http.Request) { *r = *r.WithContext(gone) })

			require.Equal(t, 499, rec.Code)
			require.Empty(t, logs.String())
		})
	}
}

func Test_parseNearest(t *testing.T) {
	for query, wantOK := range map[string]bool{
		"lat=0&lon=0":                       true,
		"lat=90&lon=180":                    true,
		"lat=-90&lon=-180":                  true,
		"lat=91&lon=0":                      false,
		"lat=-91&lon=0":                     false,
		"lat=0&lon=181":                     false,
		"lat=0&lon=-181":                    false,
		"lat=NaN&lon=0":                     false,
		"lat=0&lon=NaN":                     false,
		"lat=Inf&lon=0":                     false,
		"lat=x&lon=0":                       false,
		"lat=0":                             false,
		"lat=0&lon=0&radius=1":              true,
		"lat=0&lon=0&radius=300":            true,
		"lat=0&lon=0&radius=0":              false,
		"lat=0&lon=0&radius=301":            false,
		"lat=0&lon=0&radius=x":              false,
		"lat=0&lon=0&sequence=abc&radius=5": true,
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/images/nearest?"+query, nil)
		_, ok := parseNearest(r)

		require.Equal(t, wantOK, ok, query)
	}

	q, _ := parseNearest(httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/api/images/nearest?lat=1.5&lon=-2.5&sequence=abc", nil))

	require.InDelta(t, 1.5, q.Lat, 0)
	require.InDelta(t, -2.5, q.Lon, 0)
	require.InDelta(t, defaultRadiusM, q.RadiusM, 0)
	require.Equal(t, "abc", q.Sequence)
}

func Test_parseTile(t *testing.T) {
	for _, tc := range []struct {
		z, x, y string
		ok      bool
	}{
		{"0", "0", "0", true},
		{"0", "1", "0", false},
		{"0", "0", "1", false},
		{"14", "16383", "16383", true},
		{"14", "16384", "0", false},
		{"14", "0", "16384", false},
		{"15", "0", "0", false},
		{"-1", "0", "0", false},
		{"3", "-1", "0", false},
		{"3", "0", "-1", false},
		{"3", "7", "7", true},
		{"3", "8", "7", false},
		{"3", "7", "8", false},
		{"z", "0", "0", false},
		{"3", "x", "0", false},
		{"3", "0", "y", false},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.SetPathValue("z", tc.z)
		r.SetPathValue("x", tc.x)
		r.SetPathValue("y", tc.y)

		_, ok := parseTile(r)

		require.Equal(t, tc.ok, ok, "%s/%s/%s", tc.z, tc.x, tc.y)
	}
}
