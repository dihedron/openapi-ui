package main

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:generate go tool openapi-ui page generate --output ui openapi.yaml

//go:embed ui
var ui embed.FS

// policy lets the page load its own files and call its own server.
const policy = "default-src 'none'; script-src 'self'; " +
	"style-src 'self'; connect-src 'self'; form-action 'none'; " +
	"base-uri 'none'; frame-ancestors 'none'; " +
	"require-trusted-types-for 'script'"

// apiUI serves the page at /api-ui/.
func apiUI() http.Handler {
	files, err := fs.Sub(ui, "ui")
	if err != nil {
		panic(err) // the name above is wrong
	}
	pages := http.StripPrefix("/api-ui/", http.FileServerFS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		pages.ServeHTTP(w, r)
	})
}
