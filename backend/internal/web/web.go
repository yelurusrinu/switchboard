// Package web serves the compiled web application from the Go binary, so a
// production install needs no Node runtime.
package web

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"strings"
)

// dist holds the built assets. The directory is committed with a placeholder so
// the package always compiles; a real build overwrites it.
//
//go:embed all:dist
var dist embed.FS

// ErrNotBuilt means the web application has not been built into this binary.
var ErrNotBuilt = errors.New("web assets are not built; run the web build")

// Handler serves the web application, falling back to index.html so client-side
// routes survive a deep link or refresh.
func Handler() (http.Handler, error) {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil, ErrNotBuilt
	}

	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(r.URL.Path, "/")
		if clean == "" {
			clean = "index.html"
		}

		if _, err := fs.Stat(sub, clean); err != nil {
			// Unknown path: hand it to the SPA rather than 404ing, but never
			// shadow the API, which is routed before this handler.
			r = r.Clone(r.Context())
			r.URL.Path = "/"
			// Hashed asset filenames are immutable; index.html must not be.
			w.Header().Set("Cache-Control", "no-cache")
			fileServer.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(clean, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	}), nil
}
