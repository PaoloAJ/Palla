package auth_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/auth"
	"palla/internal/db"
	"palla/internal/db/testdb"
)

func setup(t *testing.T, secure bool) (*auth.Sessions, *db.Queries, uuid.UUID) {
	t.Helper()
	q, _ := testdb.New(t)
	u, err := q.UpsertUser(context.Background(), db.UpsertUserParams{GoogleSub: "sess-" + t.Name(), Email: "p@example.com", Name: "P"})
	if err != nil {
		t.Fatal(err)
	}
	return &auth.Sessions{Q: q, Secure: secure, TTL: 30 * 24 * time.Hour}, q, u.ID
}

func startCookie(t *testing.T, s *auth.Sessions, userID uuid.UUID) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := s.Start(context.Background(), rec, userID); err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "palla_session" {
			return c
		}
	}
	t.Fatal("no palla_session cookie set")
	return nil
}

func hash(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

func TestStartSetsCookie(t *testing.T) {
	for _, secure := range []bool{true, false} {
		t.Run(map[bool]string{true: "secure", false: "insecure"}[secure], func(t *testing.T) {
			s, q, uid := setup(t, secure)
			c := startCookie(t, s, uid)
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
				t.Errorf("cookie attrs: HttpOnly=%v SameSite=%v Path=%q", c.HttpOnly, c.SameSite, c.Path)
			}
			if c.Secure != secure {
				t.Errorf("Secure = %v, want %v", c.Secure, secure)
			}
			if c.MaxAge != 30*24*60*60 {
				t.Errorf("MaxAge = %d, want 30 days", c.MaxAge)
			}
			ctx := context.Background()
			if _, err := q.GetSessionUser(ctx, c.Value); !errors.Is(err, pgx.ErrNoRows) {
				t.Error("raw cookie value is stored as the session id")
			}
			if got, err := q.GetSessionUser(ctx, hash(c.Value)); err != nil || got != uid {
				t.Errorf("hashed lookup = %v, %v; want %v", got, err, uid)
			}
		})
	}
}

func lookupWith(s *auth.Sessions, c *http.Cookie) (uuid.UUID, bool) {
	req := httptest.NewRequest("GET", "/api/me", nil)
	if c != nil {
		req.AddCookie(c)
	}
	return s.Lookup(req)
}

func TestLookupMissingCookie(t *testing.T) {
	s, _, _ := setup(t, false)
	if _, ok := lookupWith(s, nil); ok {
		t.Error("Lookup without a cookie returned ok")
	}
}

func TestLookupUnknownToken(t *testing.T) {
	s, _, _ := setup(t, false)
	if _, ok := lookupWith(s, &http.Cookie{Name: "palla_session", Value: "not-a-real-session"}); ok {
		t.Error("Lookup with an unknown token returned ok")
	}
}

func TestLookupValid(t *testing.T) {
	s, _, uid := setup(t, false)
	got, ok := lookupWith(s, startCookie(t, s, uid))
	if !ok || got != uid {
		t.Errorf("Lookup = %v, %v; want %v, true", got, ok, uid)
	}
}

func TestEndDeletesRow(t *testing.T) {
	s, q, uid := setup(t, false)
	c := startCookie(t, s, uid)
	req := httptest.NewRequest("POST", "/auth/logout", nil)
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	if err := s.End(context.Background(), rec, req); err != nil {
		t.Fatal(err)
	}
	if _, err := q.GetSessionUser(context.Background(), hash(c.Value)); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("session row still present: %v", err)
	}
	var cleared bool
	for _, rc := range rec.Result().Cookies() {
		if rc.Name == "palla_session" && rc.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Error("End did not clear the cookie")
	}
}

func TestLookupExpired(t *testing.T) {
	s, _, uid := setup(t, false)
	s.TTL = -time.Minute
	if _, ok := lookupWith(s, startCookie(t, s, uid)); ok {
		t.Error("Lookup accepted an expired session")
	}
}

// Signing out on one device must not sign the photographer out everywhere.
func TestEndOnlyEndsThatSession(t *testing.T) {
	s, _, uid := setup(t, false)
	laptop, phone := startCookie(t, s, uid), startCookie(t, s, uid)
	if laptop.Value == phone.Value {
		t.Fatal("two sessions got the same token")
	}
	req := httptest.NewRequest("POST", "/auth/logout", nil)
	req.AddCookie(laptop)
	if err := s.End(context.Background(), httptest.NewRecorder(), req); err != nil {
		t.Fatal(err)
	}
	if _, ok := lookupWith(s, laptop); ok {
		t.Error("ended session still valid")
	}
	if got, ok := lookupWith(s, phone); !ok || got != uid {
		t.Error("ending one session ended the other")
	}
}

func TestEndWithoutCookie(t *testing.T) {
	s, _, _ := setup(t, false)
	rec := httptest.NewRecorder()
	if err := s.End(context.Background(), rec, httptest.NewRequest("POST", "/auth/logout", nil)); err != nil {
		t.Fatalf("End without a cookie: %v", err)
	}
	cs := rec.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != "palla_session" || cs[0].MaxAge >= 0 {
		t.Errorf("cookies = %+v, want palla_session cleared", cs)
	}
}
