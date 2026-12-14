package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"palla/internal/auth"
	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/google"
	"palla/internal/secret"
)

var devKey = bytes.Repeat([]byte{3}, 32)

type devFixture struct {
	h          http.Handler
	q          *db.Queries
	user       db.User
	cookie     *http.Cookie
	sawOrigin  string
	driveReply func(w http.ResponseWriter)
}

func newDevFixture(t *testing.T, devRoutes bool) *devFixture {
	t.Helper()
	f := &devFixture{driveReply: func(w http.ResponseWriter) {
		w.Header().Set("Location", "https://upload.example/session/1")
		w.WriteHeader(http.StatusOK)
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.sawOrigin = r.Header.Get("Origin")
		f.driveReply(w)
	}))
	t.Cleanup(srv.Close)

	q, _ := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "dev-" + t.Name(), Email: "d@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	rt, _ := secret.Encrypt(devKey, []byte("refresh"))
	at, _ := secret.Encrypt(devKey, []byte("access"))
	exp := time.Now().Add(time.Hour)
	root := "root-1"
	for _, err := range []error{
		q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: rt}),
		q.CacheAccessToken(ctx, db.CacheAccessTokenParams{UserID: u.ID, AccessToken: at, AccessExpires: &exp}),
		q.SetRootFolder(ctx, db.SetRootFolderParams{UserID: u.ID, RootFolderID: &root}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	sessions := &auth.Sessions{Q: q, TTL: time.Hour}
	rec := httptest.NewRecorder()
	if err := sessions.Start(ctx, rec, u.ID); err != nil {
		t.Fatal(err)
	}
	f.q, f.user, f.cookie = q, u, rec.Result().Cookies()[0]
	f.h = New(Deps{
		Q:         q,
		Sessions:  sessions,
		Tokens:    &google.Tokens{Q: q, Key: devKey, OAuth: &oauth2.Config{}},
		Drive:     &google.Drive{HTTP: srv.Client(), APIBase: srv.URL + "/drive/v3/", UploadBase: srv.URL + "/upload/drive/v3/"},
		DevRoutes: devRoutes,
	})
	return f
}

func (f *devFixture) post(body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/dev/upload-session", strings.NewReader(body))
	req.Header.Set("Origin", "http://localhost:5173")
	req.AddCookie(f.cookie)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

const devBody = `{"name":"a.jpg","mimeType":"image/jpeg","size":1234}`

func TestDevRouteAbsentWhenDisabled(t *testing.T) {
	f := newDevFixture(t, false)
	if r := f.post(devBody); r.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", r.Code)
	}
}

func TestDevUploadSession(t *testing.T) {
	f := newDevFixture(t, true)
	r := f.post(devBody)
	if r.Code != http.StatusOK || strings.TrimSpace(r.Body.String()) != `{"uploadUrl":"https://upload.example/session/1"}` {
		t.Fatalf("got %d %s", r.Code, r.Body)
	}
	if f.sawOrigin != "http://localhost:5173" {
		t.Errorf("Drive saw Origin %q", f.sawOrigin)
	}
}

func TestDevUploadSessionReconnect(t *testing.T) {
	f := newDevFixture(t, true)
	if err := f.q.SetCredentialStatus(context.Background(), db.SetCredentialStatusParams{UserID: f.user.ID, Status: "revoked"}); err != nil {
		t.Fatal(err)
	}
	r := f.post(devBody)
	if r.Code != http.StatusConflict || strings.TrimSpace(r.Body.String()) != `{"error":"reconnect_required"}` {
		t.Errorf("got %d %s", r.Code, r.Body)
	}
}

func TestDevUploadSessionStorageFull(t *testing.T) {
	f := newDevFixture(t, true)
	f.driveReply = func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":403,"errors":[{"reason":"storageQuotaExceeded"}]}}`))
	}
	r := f.post(devBody)
	if r.Code != http.StatusInsufficientStorage || strings.TrimSpace(r.Body.String()) != `{"error":"storage_full"}` {
		t.Errorf("got %d %s", r.Code, r.Body)
	}
}

func TestDevUploadSessionBadRequest(t *testing.T) {
	f := newDevFixture(t, true)
	for _, body := range []string{`{`, `{"name":"","mimeType":"image/jpeg","size":1}`, `{"name":"a.jpg","mimeType":"image/jpeg","size":0}`} {
		if r := f.post(body); r.Code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, r.Code)
		}
	}
}
