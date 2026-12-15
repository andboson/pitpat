// Package web holds the browser UI, embedded into the binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var embedded embed.FS

// Static is the UI's file tree, rooted at web/static.
// fs.Sub only fails on a malformed path, and "static" is well-formed.
var Static, _ = fs.Sub(embedded, "static")
