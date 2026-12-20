package httpapi

import (
	"io"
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

// A panic after the response has started can't become a JSON error, and
// ending the response cleanly would pass a truncated body off as complete:
// the connection is dropped instead.
func TestRecoverAfterWriteDropsConnection(t *testing.T) {
	logs := quietLogs(t)
	h := New(Deps{}).(*gin.Engine)
	h.GET("/half", func(c *gin.Context) {
		c.String(http.StatusOK, "partial")
		c.Writer.Flush()
		panic("late")
	})
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL + "/half")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err == nil {
		t.Fatalf("body %q ended cleanly; want the connection dropped", body)
	}
	srv.Close() // wait for the handler so its log line is in
	for _, s := range []string{"path=/half", "late", "stack="} {
		if !strings.Contains(logs.String(), s) {
			t.Errorf("log missing %q: %s", s, logs)
		}
	}
}
