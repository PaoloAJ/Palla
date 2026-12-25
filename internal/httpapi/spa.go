package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"

	"palla/internal/clientpage"
)

// serverPrefixes are paths owned by the Go server; unknown paths there are 404s,
// never the web app.
var serverPrefixes = []string{"/api/", "/auth/", "/img/", "/dl/", "/g/"}

// spa is the NoRoute handler. It serves the built React app: real files as-is,
// every other GET path gets index.html so client-side routes work on reload.
// Gin runs NoRoute with the status preset to 404, so every success path here
// sets its status explicitly.
// pages, when set, answers paths a person may have mistyped with the HTML
// not-found page: anything unknown under /dl, and page loads under /g.
func spa(web fs.FS, pages *clientpage.Pages) gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		load := r.Method == http.MethodGet || r.Method == http.MethodHead
		if pages != nil && (underPrefix(r.URL.Path, "/dl/") || load && underPrefix(r.URL.Path, "/g/")) {
			pages.NotFound(c.Writer, r)
			// A HEAD writes no body, and Gin would fill an unwritten 404 with
			// its own plain-text one.
			c.Writer.WriteHeaderNow()
			c.Abort()
			return
		}
		if !load {
			abortJSON(c, http.StatusNotFound, "not_found")
			return
		}
		for _, p := range serverPrefixes {
			if underPrefix(r.URL.Path, p) {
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
			// A missing file must 404. index.html in place of an old build's
			// hashed asset (asked for by a tab opened before a deploy) would be
			// refused as a script and leave a blank page; in place of
			// favicon.ico or robots.txt it is simply wrong. App routes never
			// end in a file extension, so those still get index.html.
			if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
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

// underPrefix reports whether path is under prefix ("/dl/"), or is the prefix
// without its trailing slash.
func underPrefix(path, prefix string) bool {
	return strings.HasPrefix(path, prefix) || path == strings.TrimSuffix(prefix, "/")
}
