package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"palla/internal/auth"
	"palla/internal/db"
	"palla/internal/db/testdb"
)

func TestMeAndLogout(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "me-1", Email: "me@example.com", Name: "Me"})
	if err != nil {
		t.Fatal(err)
	}
	s := &auth.Sessions{Q: q, TTL: time.Hour}
	h := New(Deps{Q: q, Sessions: s})

	rec := httptest.NewRecorder()
	if err := s.Start(ctx, rec, u.ID); err != nil {
		t.Fatal(err)
	}
	cookie := rec.Result().Cookies()[0]

	do := func(method, path string, withCookie bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if withCookie {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if r := do("GET", "/api/me", false); r.Code != http.StatusUnauthorized {
		t.Errorf("no cookie: status = %d, want 401", r.Code)
	}

	r := do("GET", "/api/me", true)
	if r.Code != http.StatusOK {
		t.Fatalf("with cookie: status = %d, body %s", r.Code, r.Body)
	}
	var me struct{ ID, Email, Name string }
	if err := json.Unmarshal(r.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me.ID != u.ID.String() || me.Email != "me@example.com" || me.Name != "Me" {
		t.Errorf("me = %+v", me)
	}

	if r := do("POST", "/auth/logout", true); r.Code != http.StatusNoContent {
		t.Errorf("logout: status = %d, want 204", r.Code)
	}
	if r := do("GET", "/api/me", true); r.Code != http.StatusUnauthorized {
		t.Errorf("after logout: status = %d, want 401", r.Code)
	}
}

func TestLogoutWithoutSession(t *testing.T) {
	q, _ := testdb.New(t)
	h := New(Deps{Q: q, Sessions: &auth.Sessions{Q: q, TTL: time.Hour}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/auth/logout", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	cs := rec.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != "palla_session" || cs[0].MaxAge >= 0 {
		t.Errorf("cookies = %+v, want palla_session cleared", cs)
	}
}

func TestAPIRejectsBadSessions(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "me-expired", Email: "x@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	expired := &auth.Sessions{Q: q, TTL: -time.Minute}
	rec := httptest.NewRecorder()
	if err := expired.Start(ctx, rec, u.ID); err != nil {
		t.Fatal(err)
	}
	h := New(Deps{Q: q, Sessions: &auth.Sessions{Q: q, TTL: time.Hour}})
	for name, c := range map[string]*http.Cookie{
		"expired": rec.Result().Cookies()[0],
		"forged":  {Name: "palla_session", Value: "forged"},
		"empty":   {Name: "palla_session", Value: ""},
	} {
		req := httptest.NewRequest("GET", "/api/me", nil)
		req.AddCookie(c)
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		if r.Code != http.StatusUnauthorized || r.Body.String() != `{"error":"unauthenticated"}` {
			t.Errorf("%s: got %d %q", name, r.Code, r.Body.String())
		}
	}
}
