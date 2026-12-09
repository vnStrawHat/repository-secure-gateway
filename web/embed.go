// Package web holds the built UI (web/dist, produced by scripts/build-ui.sh)
// and serves it as a single-page app (spec 013 "Serving").
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"rsg/internal/platform/httpjson"
)

//go:embed all:dist
var dist embed.FS

const csp = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// Handler serves the embedded UI.
func Handler() http.Handler {
	root, _ := fs.Sub(dist, "dist")
	return handler(root)
}

// handler serves root: files as they are, every other path as index.html.
func handler(root fs.FS) http.Handler {
	index, _ := fs.ReadFile(root, "index.html")
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/repo/") {
			httpjson.Error(w, http.StatusNotFound, "not found", nil)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if index == nil {
			http.Error(w, "UI not built: run scripts/build-ui.sh", http.StatusServiceUnavailable)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if st, err := fs.Stat(root, name); err == nil && !st.IsDir() && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				h.Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		h.Set("Cache-Control", "no-cache")
		h.Set("Content-Type", "text/html; charset=utf-8")
		w.Write(index)
	})
}
