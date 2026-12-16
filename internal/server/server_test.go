package server

import (
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/nominatim"
)

// testHandler is Handler with a throwaway config and the real Mapillary client, for tests that only use /api/events.
func testHandler(events *Events) http.Handler {
	h, _ := Handler(events, config.NewStore("", config.Default()), mapillary.NewClient(), nominatim.NewClient("test"), nil, nil, nil, nil)

	return h
}

func Test_Handler_servesEmbeddedIndex(t *testing.T) {
	srv := httptest.NewServer(testHandler(NewEvents()))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Contains(t, string(body), "<title>pitpat</title>")
	// The setup page: shown by the page's script when /api/settings says no token is set.
	for _, part := range []string{
		`href="https://www.mapillary.com/dashboard/developers"`, `id="token"`, `<button type="submit">Save</button>`,
		`id="settings-open"`, `id="settings-note"`, "/api/settings",
	} {
		require.Contains(t, string(body), part)
	}
}

func Test_Handler_servesStartScreenAssets(t *testing.T) {
	srv := httptest.NewServer(testHandler(NewEvents()))
	t.Cleanup(srv.Close)

	get := func(path string) (string, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { _ = resp.Body.Close() })
		require.Equal(t, http.StatusOK, resp.StatusCode, path)

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		return string(body), resp.Header.Get("Content-Type")
	}

	index, _ := get("/")
	// The start screen replaces the placeholder metrics readout; the banner stays.
	for _, part := range []string{`id="map"`, `id="search-form"`, `id="start-choice"`, `id="banner"`, `src="start.js"`} {
		require.Contains(t, index, part)
	}

	require.NotContains(t, index, `id="metrics"`)

	// A Generated walk draws on the canvas, credits OpenStreetMap and leaves the mini-map in its corner.
	for _, part := range []string{`id="world"`, `id="world-credit"`, "openstreetmap.org/copyright", "Terrain Tiles", "credits.html"} {
		require.Contains(t, index, part)
	}

	require.NotContains(t, index, "#player.generated #minimap")

	// The map and 3D libraries are embedded with their licenses, so the app needs no CDN.
	for path, wantType := range map[string]string{
		"/vendor/maplibre-gl/maplibre-gl.mjs":        "text/javascript",
		"/vendor/maplibre-gl/maplibre-gl-worker.mjs": "text/javascript",
		"/vendor/maplibre-gl/maplibre-gl.css":        "text/css",
		"/vendor/maplibre-gl/LICENSE.txt":            "text/plain",
		"/start.js":                                  "text/javascript",
		"/world.js":                                  "text/javascript",
		"/textures.js":                               "text/javascript",
		"/vendor/three/three.module.min.js":          "text/javascript",
		"/vendor/three/three.core.min.js":            "text/javascript",
		"/vendor/three/LICENSE":                      "text/plain",
	} {
		body, ctype := get(path)

		require.NotEmpty(t, body, path)
		require.Contains(t, ctype, wantType, path)
	}

	start, _ := get("/start.js")
	require.Contains(t, start, "/api/places")
	require.Contains(t, start, "OpenStreetMap")
	require.Contains(t, start, "CC BY-SA")
	require.NotContains(t, start, "nominatim.openstreetmap.org")

	world, _ := get("/world.js")
	require.Contains(t, world, "vendor/three/three.module.min.js")
	require.Contains(t, world, "/api/walk/ways")
	require.Contains(t, world, "/api/walk/cover")
	require.Contains(t, world, "/api/walk/elevation")
	require.Contains(t, world, "/api/walk/buildings")
	require.Contains(t, world, "./textures.js")

	// The data sources and textures are credited, with the elevation sources' required wording.
	credits, _ := get("/credits.html")
	for _, part := range []string{"OpenStreetMap", "courtesy of the U.S. Geological Survey", "Kartverket", "textures"} {
		require.Contains(t, credits, part)
	}

	// The 3D view is imported only when needed, so a Photo walk never loads it.
	player, _ := get("/player.js")
	require.Contains(t, player, "import('./world.js')")
	require.NotRegexp(t, `(from|import)\s*["']\./world\.js`, player)
}

func Test_Handler_pinsScriptType(t *testing.T) {
	// Windows takes its types from the registry, which calls scripts application/javascript.
	for _, ext := range []string{".js", ".mjs"} {
		require.NoError(t, mime.AddExtensionType(ext, "application/javascript"))
		t.Cleanup(func() { _ = mime.AddExtensionType(ext, "text/javascript; charset=utf-8") })
	}

	h := testHandler(NewEvents())

	for _, path := range []string{"/start.js", "/vendor/maplibre-gl/maplibre-gl.mjs"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		require.Equal(t, http.StatusOK, rec.Code, path)
		require.Equal(t, "text/javascript; charset=utf-8", rec.Header().Get("Content-Type"), path)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/missing.js", nil))

	require.Equal(t, http.StatusNotFound, rec.Code)
	require.NotContains(t, rec.Header().Get("Content-Type"), "javascript")
}
