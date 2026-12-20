package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"
)

// recoverJSON turns a handler panic into a logged 500 {"error":"internal"}.
// Once the response has started, it logs the panic and re-panics with
// http.ErrAbortHandler instead, so net/http drops the connection and the
// client sees the body is incomplete rather than a clean, truncated end. A
// panic with http.ErrAbortHandler itself goes on up unlogged; that is how a
// handler aborts a streamed response. gin.Recovery would swallow both and end
// the response cleanly.
func recoverJSON() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v)
			}
			slog.Error("handler panic", "method", c.Request.Method, "path", c.Request.URL.Path,
				"panic", v, "stack", string(debug.Stack()))
			if c.Writer.Written() {
				panic(http.ErrAbortHandler)
			}
			abortJSON(c, http.StatusInternalServerError, "internal")
		}()
		c.Next()
	}
}
