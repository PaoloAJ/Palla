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
