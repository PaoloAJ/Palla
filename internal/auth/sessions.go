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

// Lookup returns the signed-in user for r. It knows nothing about the web
// framework, so any router's middleware can use it.
func (s *Sessions) Lookup(r *http.Request) (uuid.UUID, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return uuid.Nil, false
	}
	uid, err := s.Q.GetSessionUser(r.Context(), hashToken(c.Value))
	if err != nil {
		return uuid.Nil, false
	}
	return uid, true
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
