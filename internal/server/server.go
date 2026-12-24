// Package server hosts the app's web UI over HTTP.
package server

import (
	"net/http"
	"path"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/elevation"
	"github.com/andboson/pitpat/internal/imgcache"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/nominatim"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/walk"
	"github.com/andboson/pitpat/web"
)

// Handler serves the embedded web UI and the API; the returned func ends the live walk and waits for its
// prefetching, so call it after the server has shut down.
//
//nolint:revive // argument-limit: one dependency per feature, wired once in main
func Handler(events *Events, store *config.Store, mly *mapillary.Client, geo *nominatim.Client, images *imgcache.Cache, saved *walk.History, paths *osm.Client, ground *elevation.Client) (http.Handler, func()) {
	mux := http.NewServeMux()
	s := settings{store: store, mly: mly}
	st := start{store: store, mly: mly, geo: geo, images: images}

	k := &walks{start: st, events: events, prefetch: images.Prefetch, history: saved, paths: paths, ground: ground}

	events.OnSpeed(k.speed)

	rm := newRemote(events)
	rm.kindOf = k.kindOf

	mux.Handle("GET /api/events", localOnly(events.ServeHTTP))
	mux.HandleFunc("GET /remote", rm.guard(rm.page))
	mux.HandleFunc("GET /api/remote/events", rm.guard(events.ServeHTTP))
	mux.HandleFunc("GET /api/remote/walks", rm.guard(k.list))
	mux.HandleFunc("GET /api/remote/trails/{name}", rm.guard(rm.picture))
	mux.HandleFunc("POST /api/remote/command", rm.guard(rm.command))
	mux.HandleFunc("GET /api/remote", localOnly(rm.show))
	mux.HandleFunc("GET /api/remote/qr.svg", localOnly(rm.qr))
	mux.HandleFunc("PUT /api/ui", localOnly(rm.ui))
	mux.HandleFunc("POST /api/walk", localOnly(k.begin))
	mux.HandleFunc("GET /api/walk/path", localOnly(k.path))
	mux.HandleFunc("GET /api/walk/ways", localOnly(k.ways))
	mux.HandleFunc("GET /api/walk/cover", localOnly(k.cover))
	mux.HandleFunc("GET /api/walk/buildings", localOnly(k.buildings))
	mux.HandleFunc("GET /api/walk/trees", localOnly(k.trees))
	mux.HandleFunc("GET /api/walk/elevation", localOnly(k.elevation))
	mux.HandleFunc("POST /api/walk/choice", localOnly(k.choose))
	mux.HandleFunc("POST /api/walk/end", localOnly(k.end))
	mux.HandleFunc("GET /api/walks", localOnly(k.list))
	mux.HandleFunc("GET /api/walks/{id}", localOnly(k.download))
	mux.HandleFunc("GET /api/settings", localOnly(s.status))
	mux.HandleFunc("PUT /api/settings/token", localOnly(s.saveToken))
	mux.HandleFunc("PUT /api/settings/units", localOnly(s.saveUnits))
	mux.HandleFunc("GET /api/place", localOnly(st.place))
	mux.HandleFunc("GET /api/places", localOnly(st.places))
	mux.HandleFunc("GET /api/tiles/{z}/{x}/{y}", localOnly(st.tile))
	mux.HandleFunc("GET /api/images/nearest", localOnly(st.nearest))
	mux.HandleFunc("GET /img/{id}", localOnly(st.image))
	mux.Handle("GET /", staticFiles())

	return mux, k.Close
}

// staticFiles serves the embedded UI, pinning the script type: the OS's own type table (the Windows registry)
// may call .js application/javascript, which browsers refuse for ES modules on some setups.
func staticFiles() http.Handler {
	files := http.FileServerFS(web.Static)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The LAN gets the remote page only, which has its own route.
		if !isLocal(r) {
			http.Error(w, "forbidden", http.StatusForbidden)

			return
		}

		if ext := path.Ext(r.URL.Path); ext == ".js" || ext == ".mjs" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}

		files.ServeHTTP(w, r)
	})
}
