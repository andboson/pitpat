// Package server hosts the app's web UI over HTTP.
package server

import (
	"net/http"

	"github.com/andboson/pitpat/web"
)

// Handler serves the embedded web UI and the live event stream at /api/events.
func Handler(events *Events) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/events", events)
	mux.Handle("GET /", http.FileServerFS(web.Static))

	return mux
}
