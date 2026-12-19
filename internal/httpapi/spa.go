package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

// serverPrefixes are paths owned by the Go server; unknown paths there are 404s,
// never the web app.
var serverPrefixes = []string{"/api/", "/auth/", "/img/", "/dl/", "/g/"}

// spa is the NoRoute handler. It serves the built React app: real files as-is,
// every other GET path gets index.html so client-side routes work on reload.
// Gin runs NoRoute with the status preset to 404, so every success path here
// sets its status explicitly.
func spa(web fs.FS) gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			abortJSON(c, http.StatusNotFound, "not_found")
			return
		}
		for _, p := range serverPrefixes {
			if strings.HasPrefix(r.URL.Path, p) {
				abortJSON(c, http.StatusNotFound, "not_found")
				return
			}
		}
		if web == nil {
			abortJSON(c, http.StatusNotFound, "not_found")
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(web, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					// Vite puts a content hash in every file name under assets/.
					c.Header("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					c.Header("Cache-Control", "no-cache")
				}
				http.ServeFileFS(c.Writer, r, web, name) // sets its own status
				return
			}
			// A missing hashed asset (e.g. an old build's, requested by a tab
			// opened before a deploy) must 404: index.html in its place would
			// be refused as a script and leave a blank page.
			if strings.HasPrefix(name, "assets/") {
				abortJSON(c, http.StatusNotFound, "not_found")
				return
			}
		}
		index, err := fs.ReadFile(web, "index.html")
		if err != nil {
			abortJSON(c, http.StatusServiceUnavailable, "web_not_built")
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", index)
	}
}
