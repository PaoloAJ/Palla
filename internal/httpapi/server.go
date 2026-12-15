// Package httpapi wires Palla's HTTP routes.
package httpapi

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"github.com/gin-gonic/gin"

	"palla/internal/auth"
	"palla/internal/db"
	"palla/internal/google"
)

// Deps holds everything the HTTP layer needs.
type Deps struct {
	Q         *db.Queries
	Sessions  *auth.Sessions
	SignIn    *google.SignIn
	Tokens    *google.Tokens
	Drive     *google.Drive
	Web       fs.FS
	DevRoutes bool
}

// New returns the root handler.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	mux.Handle("GET /api/me", d.Sessions.Require(http.HandlerFunc(d.me)))
	mux.HandleFunc("POST /auth/logout", d.logout)
	if d.SignIn != nil {
		mux.HandleFunc("GET /auth/google", d.SignIn.Start)
		mux.HandleFunc("GET /auth/google/callback", d.SignIn.Callback)
	}
	if d.DevRoutes {
		mux.Handle("POST /api/dev/upload-session", d.Sessions.Require(http.HandlerFunc(d.devUploadSession)))
	}
	if d.Web != nil {
		mux.HandleFunc("GET /", spa(d.Web))
	}
	engine.NoRoute(gin.WrapH(mux))
	return engine
}

type meResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

func (d Deps) me(w http.ResponseWriter, r *http.Request) {
	u, err := d.Q.GetUser(r.Context(), auth.UserID(r.Context()))
	if err != nil {
		slog.Error("get user", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, meResponse{ID: u.ID.String(), Email: u.Email, Name: u.Name})
}

func (d Deps) logout(w http.ResponseWriter, r *http.Request) {
	if err := d.Sessions.End(r.Context(), w, r); err != nil {
		slog.Error("end session", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
