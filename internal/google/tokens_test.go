package google

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"

	"palla/internal/account"
	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/media"
	"palla/internal/secret"
)

var testKey = bytes.Repeat([]byte{9}, 32)

type tokenFixture struct {
	tokens *Tokens
	q      *db.Queries
	userID uuid.UUID
	hits   *atomic.Int32
	now    time.Time
}

// newTokenFixture stores a credential for a fresh user and points OAuth at a fake
// token endpoint that answers with status/body.
func newTokenFixture(t *testing.T, status int, body string) *tokenFixture {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if err := r.ParseForm(); err != nil || r.Form.Get("refresh_token") != "refresh-1" {
			t.Errorf("refresh_token = %q", r.Form.Get("refresh_token"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	q, _ := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "tok-" + t.Name(), Email: "t@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := secret.Encrypt(testKey, []byte("refresh-1"))
	if err := q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: enc}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	return &tokenFixture{
		tokens: &Tokens{
			Q:     q,
			Key:   testKey,
			OAuth: &oauth2.Config{ClientID: "c", ClientSecret: "s", Endpoint: oauth2.Endpoint{TokenURL: srv.URL, AuthStyle: oauth2.AuthStyleInParams}},
			Now:   func() time.Time { return now },
		},
		q: q, userID: u.ID, hits: &hits, now: now,
	}
}

func (f *tokenFixture) cache(t *testing.T, token string, expires time.Time) {
	t.Helper()
	enc, _ := secret.Encrypt(testKey, []byte(token))
	if err := f.q.CacheAccessToken(context.Background(), db.CacheAccessTokenParams{UserID: f.userID, AccessToken: enc, AccessExpires: &expires}); err != nil {
		t.Fatal(err)
	}
}

const okRefresh = `{"access_token":"new-access","expires_in":3600,"token_type":"Bearer"}`

func TestAccessUsesCache(t *testing.T) {
	f := newTokenFixture(t, 200, okRefresh)
	f.cache(t, "cached-access", f.now.Add(time.Hour))
	got, err := f.tokens.Access(context.Background(), f.userID)
	if err != nil || got != "cached-access" {
		t.Fatalf("Access = %q, %v", got, err)
	}
	if f.hits.Load() != 0 {
		t.Errorf("token endpoint hit %d times, want 0", f.hits.Load())
	}
}

func TestAccessRefreshesNearExpiry(t *testing.T) {
	f := newTokenFixture(t, 200, okRefresh)
	f.cache(t, "old-access", f.now.Add(4*time.Minute))
	got, err := f.tokens.Access(context.Background(), f.userID)
	if err != nil || got != "new-access" {
		t.Fatalf("Access = %q, %v", got, err)
	}
	if f.hits.Load() != 1 {
		t.Errorf("token endpoint hit %d times, want 1", f.hits.Load())
	}
	cred, _ := f.q.GetCredential(context.Background(), f.userID)
	if bytes.Contains(cred.AccessToken, []byte("new-access")) {
		t.Error("access token cached in plaintext")
	}
	if pt, err := secret.Decrypt(testKey, cred.AccessToken); err != nil || string(pt) != "new-access" {
		t.Errorf("cached token = %q, %v", pt, err)
	}
	if cred.AccessExpires == nil || cred.AccessExpires.Before(f.now.Add(50*time.Minute)) {
		t.Errorf("AccessExpires = %v, want about an hour out", cred.AccessExpires)
	}
}

func TestInvalidGrantRevokes(t *testing.T) {
	f := newTokenFixture(t, 400, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`)
	if _, err := f.tokens.Access(context.Background(), f.userID); !errors.Is(err, ErrReconnect) {
		t.Fatalf("err = %v, want ErrReconnect", err)
	}
	cred, _ := f.q.GetCredential(context.Background(), f.userID)
	if cred.Status != "revoked" {
		t.Errorf("status = %q, want revoked", cred.Status)
	}
}

func TestRevokedShortCircuits(t *testing.T) {
	f := newTokenFixture(t, 200, okRefresh)
	if err := f.q.SetCredentialStatus(context.Background(), db.SetCredentialStatusParams{UserID: f.userID, Status: "revoked"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tokens.Access(context.Background(), f.userID); !errors.Is(err, ErrReconnect) {
		t.Fatalf("err = %v, want ErrReconnect", err)
	}
	if f.hits.Load() != 0 {
		t.Errorf("token endpoint hit for a revoked credential")
	}
}

func TestMissingCredentialNeedsReconnect(t *testing.T) {
	f := newTokenFixture(t, 200, okRefresh)
	if _, err := f.tokens.Access(context.Background(), uuid.New()); !errors.Is(err, ErrReconnect) {
		t.Fatalf("err = %v, want ErrReconnect", err)
	}
}

func TestNetworkErrorDoesNotRevoke(t *testing.T) {
	f := newTokenFixture(t, 500, `{"error":"internal_failure"}`)
	_, err := f.tokens.Access(context.Background(), f.userID)
	if err == nil || errors.Is(err, ErrReconnect) {
		t.Fatalf("err = %v, want a non-reconnect error", err)
	}
	cred, _ := f.q.GetCredential(context.Background(), f.userID)
	if cred.Status != "active" {
		t.Errorf("status = %q, want active", cred.Status)
	}
}

// A cached token that no longer decrypts (e.g. after a key rotation) is refreshed, not an error.
func TestUndecryptableCacheRefreshes(t *testing.T) {
	f := newTokenFixture(t, 200, okRefresh)
	enc, _ := secret.Encrypt(bytes.Repeat([]byte{1}, 32), []byte("other-key-access"))
	exp := f.now.Add(time.Hour)
	if err := f.q.CacheAccessToken(context.Background(), db.CacheAccessTokenParams{UserID: f.userID, AccessToken: enc, AccessExpires: &exp}); err != nil {
		t.Fatal(err)
	}
	got, err := f.tokens.Access(context.Background(), f.userID)
	if err != nil || got != "new-access" {
		t.Fatalf("Access = %q, %v; want new-access", got, err)
	}
	if f.hits.Load() != 1 {
		t.Errorf("token endpoint hit %d times, want 1", f.hits.Load())
	}
}

// After the key is lost the photographer can sign in again to fix it, but
// putting the key back must work too.
func TestUndecryptableRefreshTokenAsksToReconnect(t *testing.T) {
	f := newTokenFixture(t, 200, okRefresh)
	f.tokens.Key = bytes.Repeat([]byte{1}, 32)
	_, err := f.tokens.Access(context.Background(), f.userID)
	if !errors.Is(err, ErrReconnect) {
		t.Fatalf("err = %v, want ErrReconnect", err)
	}
	if f.hits.Load() != 0 {
		t.Error("token endpoint hit with an undecryptable refresh token")
	}
	cred, _ := f.q.GetCredential(context.Background(), f.userID)
	if cred.Status != "active" {
		t.Errorf("status = %q, want active", cred.Status)
	}
}

func TestMissingExpiryCachedForAnHour(t *testing.T) {
	f := newTokenFixture(t, 200, `{"access_token":"new-access","token_type":"Bearer"}`)
	if _, err := f.tokens.Access(context.Background(), f.userID); err != nil {
		t.Fatal(err)
	}
	cred, _ := f.q.GetCredential(context.Background(), f.userID)
	if cred.AccessExpires == nil || cred.AccessExpires.Sub(f.now.Add(time.Hour)).Abs() > time.Second {
		t.Errorf("AccessExpires = %v, want now+1h", cred.AccessExpires)
	}
}

func TestExpiredCacheRefreshes(t *testing.T) {
	f := newTokenFixture(t, 200, okRefresh)
	f.cache(t, "stale", f.now.Add(-time.Minute))
	if got, err := f.tokens.Access(context.Background(), f.userID); err != nil || got != "new-access" {
		t.Fatalf("Access = %q, %v; want new-access", got, err)
	}
}

func (f *tokenFixture) revokeServer(t *testing.T, status int, body string, gotToken *string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("request = %s %s", r.Method, r.Header.Get("Content-Type"))
		}
		_ = r.ParseForm()
		if gotToken != nil {
			*gotToken = r.PostForm.Get("token")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	f.tokens.RevokeURL = srv.URL
}

func TestRevokePostsRefreshToken(t *testing.T) {
	f := newTokenFixture(t, 200, `{}`)
	var got string
	f.revokeServer(t, 200, `{}`, &got)
	if err := f.tokens.Revoke(context.Background(), f.userID); err != nil {
		t.Fatal(err)
	}
	if got != "refresh-1" {
		t.Fatalf("token = %q", got)
	}
}

func TestRevokeAlreadyRevokedIsNil(t *testing.T) {
	f := newTokenFixture(t, 200, `{}`)
	f.revokeServer(t, 400, `{"error":"invalid_token","error_description":"Token expired or revoked"}`, nil)
	if err := f.tokens.Revoke(context.Background(), f.userID); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestRevokeNoCredentialIsNil(t *testing.T) {
	f := newTokenFixture(t, 200, `{}`)
	f.revokeServer(t, 500, `{}`, nil)
	if err := f.tokens.Revoke(context.Background(), uuid.New()); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestRevokeServerErrorReturnsError(t *testing.T) {
	f := newTokenFixture(t, 200, `{}`)
	f.revokeServer(t, 500, `{}`, nil)
	err := f.tokens.Revoke(context.Background(), f.userID)
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v, want one mentioning 500", err)
	}
	f.revokeServer(t, 400, `{"error":"invalid_request"}`, nil)
	if err := f.tokens.Revoke(context.Background(), f.userID); err == nil {
		t.Fatal("other 400 should be an error")
	}
}

func TestRevokeTimesOut(t *testing.T) {
	f := newTokenFixture(t, 200, `{}`)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	f.tokens.RevokeURL = srv.URL
	f.tokens.RevokeTimeout = 50 * time.Millisecond

	start := time.Now()
	err := f.tokens.Revoke(context.Background(), f.userID)
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Errorf("Revoke took %v", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want one wrapping DeadlineExceeded", err)
	}

	// Account delete goes ahead when the revoke call times out.
	svc := &account.Service{Q: f.q, Revoker: f.tokens, Media: &media.Store{Dir: t.TempDir()}}
	if err := svc.Delete(context.Background(), f.userID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := f.q.GetUser(context.Background(), f.userID); err == nil {
		t.Error("user still exists")
	}
}
