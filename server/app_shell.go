package main

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// appShell serves the built web files, and the application page itself for
// browser addresses such as /films or /reglages/metadonnees (see
// docs/architecture/ADDRESSES.md). The web application decides what an
// address shows, including "unknown address". API routes are registered
// separately and keep their own 404; a missing static file stays a 404 so a
// broken asset never turns into an HTML page.
func appShell(ui fs.FS) http.Handler {
	files := http.FileServer(http.FS(ui))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			files.ServeHTTP(w, r)
			return
		}
		if info, err := fs.Stat(ui, name); err == nil && !info.IsDir() {
			files.ServeHTTP(w, r)
			return
		}
		first, _, nested := strings.Cut(name, "/")
		if first == "api" || first == "assets" || !nested && strings.Contains(first, ".") {
			http.NotFound(w, r)
			return
		}
		page, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page))
	})
}
