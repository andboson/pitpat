// Package server hosts the app's web UI over HTTP.
package server

import (
	"net/http"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/nominatim"
	"github.com/andboson/pitpat/web"
)

// Handler serves the embedded web UI, the live event stream at /api/events, the token settings at /api/settings and
// the start screen's place search, coverage tiles and nearest-image lookup.
func Handler(events *Events, store *config.Store, mly *mapillary.Client, geo *nominatim.Client) http.Handler {
	mux := http.NewServeMux()
	s := settings{store: store, mly: mly}
	st := start{store: store, mly: mly, geo: geo}

	mux.Handle("GET /api/events", events)
	mux.HandleFunc("GET /api/settings", localOnly(s.status))
	mux.HandleFunc("PUT /api/settings/token", localOnly(s.saveToken))
	mux.HandleFunc("GET /api/places", localOnly(st.places))
	mux.HandleFunc("GET /api/tiles/{z}/{x}/{y}", localOnly(st.tile))
	mux.HandleFunc("GET /api/images/nearest", localOnly(st.nearest))
	mux.Handle("GET /", http.FileServerFS(web.Static))

	return mux
}
