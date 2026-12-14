// Package auth manages photographer sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
)

const cookieName = "palla_session"

// Sessions issues and checks the photographer session cookie. The cookie holds a
// random token; the database stores only its SHA-256, so a leaked table can't be
// replayed as cookies.
type Sessions struct {
	Q      *db.Queries
	Secure bool
	TTL    time.Duration
}

type ctxKey struct{}

// UserID returns the signed-in user set by Require.
func UserID(ctx context.Context) uuid.UUID {
	id, _ := ctx.Value(ctxKey{}).(uuid.UUID)
	return id
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Start creates a session for userID and sets the cookie.
func (s *Sessions) Start(ctx context.Context, w http.ResponseWriter, userID uuid.UUID) error {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	err := s.Q.CreateSession(ctx, db.CreateSessionParams{
		ID:        hashToken(token),
		UserID:    userID,
		ExpiresAt: time.Now().Add(s.TTL),
	})
	if err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(token, int(s.TTL.Seconds())))
	return nil
}

// Require rejects requests without a valid session with 401.
func (s *Sessions) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil || c.Value == "" {
			unauthenticated(w)
			return
		}
		uid, err := s.Q.GetSessionUser(r.Context(), hashToken(c.Value))
		if err != nil {
			unauthenticated(w)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, uid)))
	})
}

// End deletes the current session (if any) and clears the cookie.
func (s *Sessions) End(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	http.SetCookie(w, s.cookie("", -1))
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	return s.Q.DeleteSession(ctx, hashToken(c.Value))
}

func (s *Sessions) cookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func unauthenticated(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte("{\"error\":\"unauthenticated\"}\n"))
}
