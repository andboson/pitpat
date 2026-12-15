// Package server hosts the app's web UI over HTTP.
package server

import (
	"net/http"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/web"
)

// Handler serves the embedded web UI, the live event stream at /api/events and the token settings at /api/settings.
func Handler(events *Events, store *config.Store, mly *mapillary.Client) http.Handler {
	mux := http.NewServeMux()
	s := settings{store: store, mly: mly}

	mux.Handle("GET /api/events", events)
	mux.HandleFunc("GET /api/settings", localOnly(s.status))
	mux.HandleFunc("PUT /api/settings/token", localOnly(s.saveToken))
	mux.Handle("GET /", http.FileServerFS(web.Static))

	return mux
}
