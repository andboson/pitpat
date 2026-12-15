// Package server hosts the app's web UI over HTTP.
package server

import (
	"net/http"

	"github.com/andboson/pitpat/web"
)

// Handler serves the embedded web UI.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web.Static))

	return mux
}
