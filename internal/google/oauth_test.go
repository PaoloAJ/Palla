package google

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"palla/internal/auth"
	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/secret"
)

type signInFixture struct {
	s              *SignIn
	q              *db.Queries
	tokenHits      atomic.Int32
	creates        atomic.Int32
	usable         atomic.Bool
	folderGone     atomic.Bool  // the stored root folder was deleted for good (Drive 404)
	tokenStatus    atomic.Int32 // non-zero: the token endpoint fails with this status
	createStatus   atomic.Int32 // non-zero: folder creation fails with this status
	userinfoStatus atomic.Int32 // non-zero: userinfo fails with this status
	userinfoBody   string       // overrides the userinfo body when set
	mu             sync.Mutex
	refreshToken   string // what the fake token endpoint returns ("" = omitted)
	grantedScope   string // the "scope" field of the token response
	createdName    string
	createdParents []string
}

func newSignInFixture(t *testing.T) *signInFixture {
	t.Helper()
	f := &signInFixture{refreshToken: "refresh-xyz", grantedScope: fullScope}
	f.usable.Store(true)

	google := http.NewServeMux()
	google.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		f.tokenHits.Add(1)
		if st := f.tokenStatus.Load(); st != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(int(st))
			_, _ = w.Write([]byte(`{"error":"invalid_request"}`))
			return
		}
		f.mu.Lock()
		rt, scope := f.refreshToken, f.grantedScope
		f.mu.Unlock()
		body := map[string]any{"access_token": "acc", "expires_in": 3600, "token_type": "Bearer", "scope": scope}
		if rt != "" {
			body["refresh_token"] = rt
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	})
	google.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer acc" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if st := f.userinfoStatus.Load(); st != 0 {
			w.WriteHeader(int(st))
			return
		}
		f.mu.Lock()
		body := f.userinfoBody
		f.mu.Unlock()
		if body == "" {
			body = `{"sub":"google-sub-1","email":"photo@example.com","name":"Photo Grapher"}`
		}
		_, _ = w.Write([]byte(body))
	})
	google.HandleFunc("POST /drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		n := f.creates.Add(1)
		if st := f.createStatus.Load(); st != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(int(st))
			fmt.Fprintf(w, `{"error":{"code":%d,"message":"fail"}}`, st)
			return
		}
		var body struct {
			Name    string
			Parents []string
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.createdName, f.createdParents = body.Name, body.Parents
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"folder-%d"}`, n)
	})
	google.HandleFunc("GET /drive/v3/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if f.folderGone.Load() {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":404,"message":"File not found","errors":[{"reason":"notFound"}]}}`))
			return
		}
		fmt.Fprintf(w, `{"id":%q,"trashed":%v}`, r.PathValue("id"), !f.usable.Load())
	})
	srv := httptest.NewServer(google)
	t.Cleanup(srv.Close)

	q, _ := testdb.New(t)
	f.q = q
	oauthCfg := NewOAuthConfig("client-id", "client-secret", "http://localhost:5173")
	oauthCfg.Endpoint.AuthURL = srv.URL + "/auth"
	oauthCfg.Endpoint.TokenURL = srv.URL + "/token"
	f.s = &SignIn{
		OAuth:       oauthCfg,
		UserInfoURL: srv.URL + "/userinfo",
		Q:           q,
		Key:         testKey,
		Drive:       &Drive{HTTP: srv.Client(), APIBase: srv.URL + "/drive/v3/", UploadBase: srv.URL + "/upload/drive/v3/"},
		Sessions:    &auth.Sessions{Q: q, TTL: time.Hour},
		RootName:    "Palla (dev)",
	}
	return f
}

const fullScope = "openid https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile https://www.googleapis.com/auth/drive.file"

func (f *signInFixture) setScope(scope string) {
	f.mu.Lock()
	f.grantedScope = scope
	f.mu.Unlock()
}

func (f *signInFixture) setRefreshToken(rt string) {
	f.mu.Lock()
	f.refreshToken = rt
	f.mu.Unlock()
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// start runs /auth/google and returns the state cookie.
func (f *signInFixture) start(t *testing.T) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	f.s.Start(rec, httptest.NewRequest("GET", "/auth/google", nil))
	c := cookieNamed(rec, "palla_oauth_state")
	if c == nil {
		t.Fatal("no state cookie")
	}
	return c
}

func (f *signInFixture) callback(query string, state *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/auth/google/callback?"+query, nil)
	if state != nil {
		req.AddCookie(state)
	}
	rec := httptest.NewRecorder()
	f.s.Callback(rec, req)
	return rec
}

// signIn performs a full successful round trip and returns the callback response.
func (f *signInFixture) signIn(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	state := f.start(t)
	return f.callback("code=abc&state="+url.QueryEscape(state.Value), state)
}

func (f *signInFixture) credential(t *testing.T) db.GoogleCredential {
	t.Helper()
	u, err := f.q.UpsertUser(context.Background(), db.UpsertUserParams{GoogleSub: "google-sub-1", Email: "photo@example.com", Name: "Photo Grapher"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.q.GetCredential(context.Background(), u.ID)
	if err != nil {
		t.Fatalf("GetCredential: %v", err)
	}
	return c
}

func TestStartRedirect(t *testing.T) {
	f := newSignInFixture(t)
	rec := httptest.NewRecorder()
	f.s.Start(rec, httptest.NewRequest("GET", "/auth/google", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	q := loc.Query()
	if got := q.Get("scope"); got != "openid email profile https://www.googleapis.com/auth/drive.file" {
		t.Errorf("scope = %q", got)
	}
	if q.Get("access_type") != "offline" || q.Get("prompt") != "consent" {
		t.Errorf("access_type = %q, prompt = %q", q.Get("access_type"), q.Get("prompt"))
	}
	if q.Get("redirect_uri") != "http://localhost:5173/auth/google/callback" {
		t.Errorf("redirect_uri = %q", q.Get("redirect_uri"))
	}
	c := cookieNamed(rec, "palla_oauth_state")
	if c == nil || c.Value == "" || c.Value != q.Get("state") {
		t.Fatalf("state cookie %v does not match state param %q", c, q.Get("state"))
	}
	if !c.HttpOnly || c.MaxAge != 600 || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("state cookie attrs: %+v", c)
	}
}

func TestCallbackHappyPath(t *testing.T) {
	f := newSignInFixture(t)
	rec := f.signIn(t)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries" {
		t.Fatalf("got %d → %q, body %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if cookieNamed(rec, "palla_session") == nil {
		t.Error("no session cookie")
	}
	cred := f.credential(t)
	if strings.Contains(string(cred.RefreshToken), "refresh-xyz") {
		t.Error("refresh token stored in plaintext")
	}
	if pt, err := secret.Decrypt(testKey, cred.RefreshToken); err != nil || string(pt) != "refresh-xyz" {
		t.Errorf("stored refresh token = %q, %v", pt, err)
	}
	if f.creates.Load() != 1 || f.createdName != "Palla (dev)" || len(f.createdParents) != 0 {
		t.Errorf("CreateFolder calls=%d name=%q parents=%v", f.creates.Load(), f.createdName, f.createdParents)
	}
	if cred.RootFolderID == nil || *cred.RootFolderID != "folder-1" {
		t.Errorf("RootFolderID = %v, want folder-1", cred.RootFolderID)
	}
}

func TestCallbackSecondSignIn(t *testing.T) {
	f := newSignInFixture(t)
	f.signIn(t)
	rec := f.signIn(t)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries" {
		t.Fatalf("second sign-in: %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if f.creates.Load() != 1 {
		t.Errorf("CreateFolder called %d times, want 1", f.creates.Load())
	}
}

func TestCallbackRootFolderTrashed(t *testing.T) {
	f := newSignInFixture(t)
	f.signIn(t)
	f.usable.Store(false)
	f.signIn(t)
	if f.creates.Load() != 2 {
		t.Errorf("CreateFolder called %d times, want 2", f.creates.Load())
	}
	if id := f.credential(t).RootFolderID; id == nil || *id != "folder-2" {
		t.Errorf("RootFolderID = %v, want folder-2", id)
	}
}

func TestCallbackStateMismatch(t *testing.T) {
	f := newSignInFixture(t)
	state := f.start(t)
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"wrong state":    f.callback("code=abc&state=forged", state),
		"missing cookie": f.callback("code=abc&state="+url.QueryEscape(state.Value), nil),
	} {
		if rec.Code != http.StatusBadRequest || rec.Body.String() != "{\"error\":\"invalid_state\"}\n" {
			t.Errorf("%s: got %d %q", name, rec.Code, rec.Body.String())
		}
	}
	if f.tokenHits.Load() != 0 {
		t.Error("code was exchanged despite a bad state")
	}
}

func TestCallbackAccessDenied(t *testing.T) {
	f := newSignInFixture(t)
	state := f.start(t)
	rec := f.callback("error=access_denied&state="+url.QueryEscape(state.Value), state)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries?auth_error=access_denied" {
		t.Errorf("got %d → %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestCallbackNoRefreshTokenNew(t *testing.T) {
	f := newSignInFixture(t)
	f.setRefreshToken("")
	rec := f.signIn(t)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries?auth_error=no_refresh_token" {
		t.Errorf("got %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if cookieNamed(rec, "palla_session") != nil {
		t.Error("session started without a refresh token")
	}
}

func TestCallbackNoRefreshTokenExisting(t *testing.T) {
	f := newSignInFixture(t)
	f.signIn(t)
	f.setRefreshToken("")
	rec := f.signIn(t)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries" {
		t.Fatalf("got %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if pt, _ := secret.Decrypt(testKey, f.credential(t).RefreshToken); string(pt) != "refresh-xyz" {
		t.Errorf("refresh token = %q, want the original kept", pt)
	}
}

func TestCallbackNoRefreshTokenRevoked(t *testing.T) {
	f := newSignInFixture(t)
	f.signIn(t)
	cred := f.credential(t)
	if err := f.q.SetCredentialStatus(context.Background(), db.SetCredentialStatusParams{UserID: cred.UserID, Status: "revoked"}); err != nil {
		t.Fatal(err)
	}
	f.setRefreshToken("")
	rec := f.signIn(t)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries?auth_error=no_refresh_token" {
		t.Errorf("got %d → %q, want /galleries?auth_error=no_refresh_token", rec.Code, rec.Header().Get("Location"))
	}
	if cookieNamed(rec, "palla_session") != nil {
		t.Error("session started for a revoked credential")
	}
}

func TestCallbackRevokedReactivatedByNewRefreshToken(t *testing.T) {
	f := newSignInFixture(t)
	f.signIn(t)
	if err := f.q.SetCredentialStatus(context.Background(), db.SetCredentialStatusParams{UserID: f.credential(t).UserID, Status: "revoked"}); err != nil {
		t.Fatal(err)
	}
	f.setRefreshToken("refresh-new")
	if rec := f.signIn(t); rec.Header().Get("Location") != "/galleries" {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	if got := f.credential(t).Status; got != "active" {
		t.Errorf("status = %q, want active", got)
	}
}

func TestCallbackDriveScopeMissingNewUser(t *testing.T) {
	f := newSignInFixture(t)
	f.setScope("openid https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile")
	rec := f.signIn(t)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries?auth_error=drive_access_required" {
		t.Errorf("got %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if cookieNamed(rec, "palla_session") != nil {
		t.Error("session started without Drive access")
	}
	if f.creates.Load() != 0 {
		t.Error("tried to create a Drive folder without Drive access")
	}
}

func TestCallbackDriveScopeMissingKeepsWorkingToken(t *testing.T) {
	f := newSignInFixture(t)
	f.signIn(t)
	f.setScope("openid https://www.googleapis.com/auth/userinfo.email")
	f.setRefreshToken("refresh-without-drive")
	rec := f.signIn(t)
	if rec.Header().Get("Location") != "/galleries?auth_error=drive_access_required" {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	if pt, _ := secret.Decrypt(testKey, f.credential(t).RefreshToken); string(pt) != "refresh-xyz" {
		t.Errorf("refresh token = %q, want the working one kept", pt)
	}
}

func TestCallbackOtherGoogleError(t *testing.T) {
	f := newSignInFixture(t)
	state := f.start(t)
	rec := f.callback("error=server_error&state="+url.QueryEscape(state.Value), state)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries?auth_error=google_error" {
		t.Errorf("got %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if c := cookieNamed(rec, "palla_oauth_state"); c == nil || c.MaxAge >= 0 {
		t.Error("state cookie not cleared")
	}
	if f.tokenHits.Load() != 0 {
		t.Error("code exchanged after Google reported an error")
	}
}

// Any failure after the state check sends the photographer back with a message
// and never signs them in.
func TestCallbackFailuresNeverStartSession(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(f *signInFixture)
	}{
		{"code exchange rejected", func(f *signInFixture) { f.tokenStatus.Store(400) }},
		{"userinfo unavailable", func(f *signInFixture) { f.userinfoStatus.Store(500) }},
		{"userinfo without email", func(f *signInFixture) { f.userinfoBody = `{"sub":"google-sub-1","name":"No Email"}` }},
		{"userinfo not json", func(f *signInFixture) { f.userinfoBody = `<html>` }},
		{"drive folder creation fails", func(f *signInFixture) { f.createStatus.Store(500) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSignInFixture(t)
			tc.setup(f)
			rec := f.signIn(t)
			if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries?auth_error=sign_in_failed" {
				t.Errorf("got %d → %q, want /galleries?auth_error=sign_in_failed", rec.Code, rec.Header().Get("Location"))
			}
			if cookieNamed(rec, "palla_session") != nil {
				t.Error("session started despite the failure")
			}
		})
	}
}

// The state cookie is single-use: the callback clears it.
func TestCallbackStateClearedAfterUse(t *testing.T) {
	f := newSignInFixture(t)
	rec := f.signIn(t)
	if c := cookieNamed(rec, "palla_oauth_state"); c == nil || c.MaxAge >= 0 || c.Path != "/auth/google" {
		t.Errorf("state cookie after callback = %+v, want cleared on /auth/google", c)
	}
}

func TestCallbackCachesAccessToken(t *testing.T) {
	f := newSignInFixture(t)
	before := time.Now()
	f.signIn(t)
	cred := f.credential(t)
	if pt, err := secret.Decrypt(testKey, cred.AccessToken); err != nil || string(pt) != "acc" {
		t.Errorf("cached access token = %q, %v; want acc", pt, err)
	}
	if cred.AccessExpires == nil || cred.AccessExpires.Before(before.Add(55*time.Minute)) {
		t.Errorf("AccessExpires = %v, want about an hour out", cred.AccessExpires)
	}
	if cred.Status != "active" {
		t.Errorf("status = %q, want active", cred.Status)
	}
}

// A user who changes their Google email keeps the same Palla account.
func TestCallbackEmailChangeKeepsAccount(t *testing.T) {
	f := newSignInFixture(t)
	f.signIn(t)
	first := f.credential(t).UserID
	f.mu.Lock()
	f.userinfoBody = `{"sub":"google-sub-1","email":"new@example.com","name":"Photo Grapher"}`
	f.mu.Unlock()
	if rec := f.signIn(t); rec.Header().Get("Location") != "/galleries" {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	u, err := f.q.GetUser(context.Background(), first)
	if err != nil || u.Email != "new@example.com" {
		t.Errorf("user = %+v, %v; want same id with new email", u, err)
	}
	if f.creates.Load() != 1 {
		t.Errorf("CreateFolder called %d times, want 1", f.creates.Load())
	}
}

// Review Focus 5, "gone" half: the photographer emptied the trash, so Drive
// answers 404 for the stored folder. Sign-in creates and stores a new one.
func TestCallbackRootFolderDeleted(t *testing.T) {
	f := newSignInFixture(t)
	f.signIn(t)
	f.folderGone.Store(true)
	rec := f.signIn(t)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/galleries" {
		t.Fatalf("got %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if f.creates.Load() != 2 {
		t.Errorf("CreateFolder called %d times, want 2", f.creates.Load())
	}
	if id := f.credential(t).RootFolderID; id == nil || *id != "folder-2" {
		t.Errorf("RootFolderID = %v, want folder-2", id)
	}
}

// An empty state cookie must never match an empty state parameter.
func TestCallbackEmptyStateRejected(t *testing.T) {
	f := newSignInFixture(t)
	for name, tc := range map[string]struct {
		query  string
		cookie *http.Cookie
	}{
		"empty cookie, empty param":  {"code=abc&state=", &http.Cookie{Name: "palla_oauth_state", Value: ""}},
		"empty cookie, no param":     {"code=abc", &http.Cookie{Name: "palla_oauth_state", Value: ""}},
		"real cookie, missing param": {"code=abc", f.start(t)},
	} {
		rec := f.callback(tc.query, tc.cookie)
		if rec.Code != http.StatusBadRequest || rec.Body.String() != "{\"error\":\"invalid_state\"}\n" {
			t.Errorf("%s: got %d %q", name, rec.Code, rec.Body.String())
		}
	}
	if f.tokenHits.Load() != 0 {
		t.Error("code was exchanged despite a bad state")
	}
}

// Over https the state cookie must carry Secure, like the session cookie.
func TestStateCookieSecure(t *testing.T) {
	f := newSignInFixture(t)
	for _, secure := range []bool{true, false} {
		f.s.Secure = secure
		if c := f.start(t); c.Secure != secure {
			t.Errorf("Secure=%v: state cookie Secure = %v", secure, c.Secure)
		}
	}
}

// PUBLIC_URL is often written with a trailing slash; the redirect URI must
// still match the one registered with Google exactly.
func TestNewOAuthConfigRedirect(t *testing.T) {
	for in, want := range map[string]string{
		"https://gallery.example.com":  "https://gallery.example.com/auth/google/callback",
		"https://gallery.example.com/": "https://gallery.example.com/auth/google/callback",
		"http://localhost:5173":        "http://localhost:5173/auth/google/callback",
	} {
		c := NewOAuthConfig("id", "secret", in)
		if c.RedirectURL != want {
			t.Errorf("NewOAuthConfig(%q).RedirectURL = %q, want %q", in, c.RedirectURL, want)
		}
		if got := strings.Join(c.Scopes, " "); got != "openid email profile https://www.googleapis.com/auth/drive.file" {
			t.Errorf("scopes = %q", got)
		}
	}
}
