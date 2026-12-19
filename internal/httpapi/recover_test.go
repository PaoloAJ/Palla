package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRecoverJSON(t *testing.T) {
	logs := quietLogs(t)
	h := New(Deps{}).(*gin.Engine)
	h.GET("/boom", func(*gin.Context) { panic("kaboom") })
	h.GET("/half", func(c *gin.Context) {
		c.String(http.StatusOK, "partial")
		panic("late")
	})
	h.GET("/abort", func(*gin.Context) { panic(http.ErrAbortHandler) })

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/boom", nil))
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"error":"internal"}` {
		t.Errorf("panic: %d %s", rec.Code, rec.Body)
	}
	for _, s := range []string{"method=GET", "path=/boom", "kaboom", "stack="} {
		if !strings.Contains(logs.String(), s) {
			t.Errorf("log missing %q: %s", s, logs)
		}
	}

	// Once the response has started, nothing more is written.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/half", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "partial" {
		t.Errorf("late panic: %d %q", rec.Code, rec.Body)
	}

	// ErrAbortHandler goes on up so net/http drops the connection.
	got := func() (v any) {
		defer func() { v = recover() }()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/abort", nil))
		return nil
	}()
	if got != http.ErrAbortHandler {
		t.Errorf("recovered %v, want http.ErrAbortHandler", got)
	}
}
