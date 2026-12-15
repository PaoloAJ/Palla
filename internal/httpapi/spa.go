package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// serverPrefixes are paths owned by the Go server; unknown paths there are 404s,
// never the web app.
var serverPrefixes = []string{"/api/", "/auth/", "/img/", "/dl/"}

// spa serves the built React app: real files as-is, every other path gets
// index.html so client-side routes work on reload.
func spa(web fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for _, p := range serverPrefixes {
			if strings.HasPrefix(r.URL.Path, p) {
				writeError(w, http.StatusNotFound, "not_found")
				return
			}
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(web, name); err == nil && !info.IsDir() {
				http.ServeFileFS(w, r, web, name)
				return
			}
		}
		index, err := fs.ReadFile(web, "index.html")
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "web_not_built")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(index)
	}
}
