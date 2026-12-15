package main

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed web
var webFS embed.FS

func newHandler() http.Handler {
	web, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err) // the embed directive guarantees "web" exists
	}

	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web))

	return mux
}
