package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"
)

// recoverJSON turns a handler panic into a logged 500 {"error":"internal"},
// or, once the response has started, leaves it as written. A panic with
// http.ErrAbortHandler goes on up: net/http then drops the connection, which
// is how a handler tells the client a streamed response is incomplete.
// gin.Recovery would swallow it and end the response cleanly.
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
				c.Abort()
				return
			}
			abortJSON(c, http.StatusInternalServerError, "internal")
		}()
		c.Next()
	}
}
