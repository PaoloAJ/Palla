package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/account"
	"palla/internal/auth"
	"palla/internal/clientpage"
	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/gallery"
	"palla/internal/gallery/gallerytest"
	"palla/internal/google"
	"palla/internal/media"
)

// testPublicURL is the PUBLIC_URL the test server runs with.
var testPublicURL = &url.URL{Scheme: "http", Host: "localhost:5173"}

var jpegBody = []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3}

type env struct {
	h       http.Handler
	svc     *gallery.Service
	ownerID uuid.UUID
	tx      pgx.Tx
	drive   *gallerytest.FakeDrive
	tokens  *gallerytest.FakeTokens
	owner   *http.Cookie
	other   *http.Cookie
	q       *db.Queries
	store   *media.Store
	revoker *fakeRevoker
	login   func(sub string, withRoot bool) *http.Cookie
	// clock drives the rate limiters.
	clock *fakeClock
}

func newEnv(t *testing.T) *env {
	t.Helper()
	q, tx := testdb.New(t)
	ctx := context.Background()
	s := &auth.Sessions{Q: q, TTL: time.Hour}
	drive := &gallerytest.FakeDrive{Folders: map[string]gallerytest.Folder{"root-1": {Name: "Palla"}}}
	tokens := &gallerytest.FakeTokens{Token: "tok"}
	store := &media.Store{Dir: t.TempDir()}

	var ownerID uuid.UUID
	login := func(sub string, withRoot bool) *http.Cookie {
		u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: sub, Email: sub + "@example.com", Name: sub})
		if err != nil {
			t.Fatal(err)
		}
		if sub == "owner" {
			ownerID = u.ID
		}
		if withRoot {
			if err := q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: []byte("x")}); err != nil {
				t.Fatal(err)
			}
			root := "root-1"
			if err := q.SetRootFolder(ctx, db.SetRootFolderParams{UserID: u.ID, RootFolderID: &root}); err != nil {
				t.Fatal(err)
			}
		}
		rec := httptest.NewRecorder()
		if err := s.Start(ctx, rec, u.ID); err != nil {
			t.Fatal(err)
		}
		return rec.Result().Cookies()[0]
	}
	clock := &fakeClock{t: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	e := &env{drive: drive, tokens: tokens, tx: tx, q: q, store: store, revoker: &fakeRevoker{}, login: login, clock: clock}
	e.owner = login("owner", true)
	e.other = login("other", false)
	e.ownerID = ownerID
	svc := &gallery.Service{Q: q, Tokens: tokens, Drive: drive, Media: store, RootName: "Palla"}
	e.svc = svc
	pages, err := clientpage.New(svc, clientpage.Assets{Dev: true}, "https://palla.example", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	pages.Landing = clientpage.DevLanding()
	cookies := &auth.GalleryCookies{Key: []byte("0123456789abcdef0123456789abcdef")}
	accounts := &account.Service{Q: q, Revoker: e.revoker, Media: store}
	signIn := &google.SignIn{OAuth: google.NewOAuthConfig("id", "secret", testPublicURL.String())}
	e.h = New(Deps{Q: q, Sessions: s, SignIn: signIn, Galleries: svc, Client: pages, GalleryCookies: cookies, Accounts: accounts,
		PublicURL: testPublicURL, limitClock: clock.now})
	return e
}

// do sends a request; a request with a body is JSON unless hdr says otherwise.
func (e *env) do(c *http.Cookie, method, path string, body []byte, hdr ...string) *httptest.ResponseRecorder {
	if len(body) > 0 {
		hdr = append([]string{"Content-Type", "application/json"}, hdr...)
	}
	return e.doRaw(c, method, path, body, hdr...)
}

// doRaw sends a request with the headers given, plus the site's Origin on
// writes unless hdr sets its own. The pseudo-header "RemoteAddr" sets the
// address the request comes from.
func (e *env) doRaw(c *http.Cookie, method, path string, body []byte, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if c != nil {
		req.AddCookie(c)
	}
	switch method {
	case "POST", "PUT", "PATCH", "DELETE":
		// A browser sends its own origin; hdr can replace or blank it.
		req.Header.Set("Origin", testPublicURL.String())
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "RemoteAddr" {
			req.RemoteAddr = hdr[i+1]
			continue
		}
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) expect(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body)
	}
	if code != "" && rec.Body.String() != `{"error":"`+code+`"}` {
		t.Fatalf("body = %s, want error %q", rec.Body, code)
	}
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body, err)
	}
}

type gotGallery struct {
	ID           string  `json:"id"`
	Slug         string  `json:"slug"`
	Title        string  `json:"title"`
	CreatedAt    string  `json:"createdAt"`
	PhotoCount   int     `json:"photoCount"`
	CoverPhotoID *string `json:"coverPhotoId"`
}

const registerBody = `{"filename":"a.jpg","mime":"image/jpeg","bytes":1000,"width":400,"height":300}`

func (e *env) createGallery(t *testing.T) gotGallery {
	t.Helper()
	rec := e.do(e.owner, "POST", "/api/galleries", []byte(`{"title":"Wedding"}`))
	e.expect(t, rec, http.StatusCreated, "")
	var g gotGallery
	decode(t, rec, &g)
	return g
}

func (e *env) register(t *testing.T, galleryID string) string {
	t.Helper()
	rec := e.do(e.owner, "POST", "/api/galleries/"+galleryID+"/photos", []byte(registerBody))
	e.expect(t, rec, http.StatusCreated, "")
	var r struct {
		PhotoID   string `json:"photoId"`
		UploadURL string `json:"uploadUrl"`
	}
	decode(t, rec, &r)
	if r.PhotoID == "" || r.UploadURL == "" {
		t.Fatalf("register response = %s", rec.Body)
	}
	return r.PhotoID
}

func (e *env) putAll(t *testing.T, photoID string) {
	t.Helper()
	for _, sz := range []string{"s", "t", "m", "l"} {
		e.expect(t, e.do(e.owner, "PUT", "/api/photos/"+photoID+"/sizes/"+sz, jpegBody), http.StatusNoContent, "")
	}
}

func TestGalleryFlowOverHTTP(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	if g.Title != "Wedding" || g.Slug == "" || g.PhotoCount != 0 {
		t.Fatalf("gallery = %+v", g)
	}
	if _, err := time.Parse(time.RFC3339, g.CreatedAt); err != nil {
		t.Errorf("createdAt %q: %v", g.CreatedAt, err)
	}

	rec := e.do(e.owner, "GET", "/api/galleries", nil)
	e.expect(t, rec, http.StatusOK, "")
	var listRaw map[string]any
	decode(t, rec, &listRaw)
	if _, ok := listRaw["galleries"]; !ok || len(listRaw) != 1 {
		t.Fatalf("list keys = %s", rec.Body)
	}
	var list struct {
		Galleries []gotGallery `json:"galleries"`
	}
	decode(t, rec, &list)
	if len(list.Galleries) != 1 || list.Galleries[0].ID != g.ID || list.Galleries[0].PhotoCount != 0 {
		t.Fatalf("list = %s", rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"coverPhotoId":null`) {
		t.Errorf("list before upload = %s, want coverPhotoId null", rec.Body)
	}

	rec = e.do(e.owner, "POST", "/api/galleries/"+g.ID+"/photos",
		[]byte(`{"filename":"a.jpg","mime":"image/jpeg","bytes":1000,"width":400,"height":300,"takenAt":"2024-05-01T10:00:00Z"}`))
	e.expect(t, rec, http.StatusCreated, "")
	var reg struct {
		PhotoID   string `json:"photoId"`
		UploadURL string `json:"uploadUrl"`
	}
	decode(t, rec, &reg)
	var regRaw map[string]any
	decode(t, rec, &regRaw)
	if _, ok := regRaw["photoId"]; !ok || len(regRaw) != 2 {
		t.Fatalf("register keys = %s", rec.Body)
	}
	if _, ok := regRaw["uploadUrl"]; !ok {
		t.Fatalf("register keys = %s", rec.Body)
	}
	e.drive.Mu.Lock()
	if len(e.drive.Sessions) != 1 || e.drive.Sessions[0].Origin != testPublicURL.String() {
		t.Errorf("sessions = %+v", e.drive.Sessions)
	}
	e.drive.Files = map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{e.drive.Sessions[0].ParentID}}}
	e.drive.Mu.Unlock()

	// Not ready yet: invisible in the gallery and /img.
	e.expect(t, e.do(e.owner, "GET", "/img/"+reg.PhotoID+"/s", nil), http.StatusNotFound, "not_found")

	e.putAll(t, reg.PhotoID)

	rec = e.do(e.owner, "POST", "/api/photos/"+reg.PhotoID+"/complete", []byte(`{"driveFileId":"file-1"}`))
	e.expect(t, rec, http.StatusOK, "")
	var p struct {
		ID       string     `json:"id"`
		Filename string     `json:"filename"`
		Width    int        `json:"width"`
		Height   int        `json:"height"`
		TakenAt  *time.Time `json:"takenAt"`
		Position int        `json:"position"`
	}
	decode(t, rec, &p)
	if p.ID != reg.PhotoID || p.Filename != "a.jpg" || p.Width != 400 || p.Height != 300 || p.TakenAt == nil || !p.TakenAt.Equal(time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("photo = %s", rec.Body)
	}

	rec = e.do(e.owner, "GET", "/api/galleries/"+g.ID, nil)
	e.expect(t, rec, http.StatusOK, "")
	var detailRaw map[string]any
	decode(t, rec, &detailRaw)
	if _, ok := detailRaw["gallery"]; !ok || len(detailRaw) != 2 {
		t.Fatalf("detail keys = %s", rec.Body)
	}
	if _, ok := detailRaw["photos"]; !ok {
		t.Fatalf("detail keys = %s", rec.Body)
	}
	var detail struct {
		Gallery gotGallery `json:"gallery"`
		Photos  []struct {
			ID string `json:"id"`
		} `json:"photos"`
	}
	decode(t, rec, &detail)
	if detail.Gallery.ID != g.ID || len(detail.Photos) != 1 || detail.Photos[0].ID != reg.PhotoID {
		t.Fatalf("detail = %s", rec.Body)
	}

	rec = e.do(e.owner, "GET", "/img/"+reg.PhotoID+"/s", nil)
	e.expect(t, rec, http.StatusOK, "")
	if !bytes.Equal(rec.Body.Bytes(), jpegBody) {
		t.Errorf("body = %v", rec.Body.Bytes())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private, max-age=86400" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("Content-Type = %q", ct)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	e.expect(t, e.do(e.owner, "GET", "/img/"+reg.PhotoID+"/s", nil, "If-None-Match", etag), http.StatusNotModified, "")

	rec = e.do(e.owner, "GET", "/api/galleries", nil)
	decode(t, rec, &list)
	if list.Galleries[0].PhotoCount != 1 {
		t.Errorf("photoCount = %d, want 1", list.Galleries[0].PhotoCount)
	}
	if c := list.Galleries[0].CoverPhotoID; c == nil || *c != reg.PhotoID {
		t.Errorf("coverPhotoId = %v, want %s", c, reg.PhotoID)
	}
}

func TestPhotoWithoutTakenAtHasNullAndFirstPosition(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	photoID := e.register(t, g.ID)
	e.putAll(t, photoID)
	e.drive.Mu.Lock()
	e.drive.Files = map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{e.drive.Sessions[0].ParentID}}}
	e.drive.Mu.Unlock()
	rec := e.do(e.owner, "POST", "/api/photos/"+photoID+"/complete", []byte(`{"driveFileId":"file-1"}`))
	e.expect(t, rec, http.StatusOK, "")
	var p map[string]any
	decode(t, rec, &p)
	if v, ok := p["takenAt"]; !ok || v != nil {
		t.Errorf("takenAt = %v (present %v), want JSON null", v, ok)
	}
	if v, ok := p["position"].(float64); !ok || v != 1 {
		t.Errorf("position = %v, want 1", p["position"])
	}
}

func TestForeignIDsAre404(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	photoID := e.register(t, g.ID)
	e.putAll(t, photoID)
	e.drive.Mu.Lock()
	e.drive.Files = map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{e.drive.Sessions[0].ParentID}}}
	e.drive.Mu.Unlock()
	e.expect(t, e.do(e.owner, "POST", "/api/photos/"+photoID+"/complete", []byte(`{"driveFileId":"file-1"}`)), http.StatusOK, "")

	for _, r := range []struct {
		method, path string
		body         []byte
	}{
		{"GET", "/api/galleries/" + g.ID, nil},
		{"POST", "/api/galleries/" + g.ID + "/photos", []byte(registerBody)},
		{"PUT", "/api/photos/" + photoID + "/sizes/s", jpegBody},
		{"POST", "/api/photos/" + photoID + "/complete", []byte(`{"driveFileId":"file-1"}`)},
		{"GET", "/api/galleries/00000000-0000-0000-0000-000000000000", nil},
	} {
		rec := e.do(e.other, r.method, r.path, r.body)
		if rec.Code != http.StatusNotFound || rec.Body.String() != `{"error":"not_found"}` {
			t.Errorf("%s %s: got %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	rec := e.do(e.other, "GET", "/api/galleries", nil)
	e.expect(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"galleries":[]`) {
		t.Errorf("other's list = %s", rec.Body)
	}
}

func TestErrorCodes(t *testing.T) {
	e := newEnv(t)
	logs := quietLogs(t)
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/galleries"}, {"POST", "/api/galleries"}, {"GET", "/api/galleries/x"},
		{"POST", "/api/galleries/x/photos"}, {"PUT", "/api/photos/x/sizes/s"},
		{"POST", "/api/photos/x/complete"},
	} {
		e.expect(t, e.do(nil, r.method, r.path, nil), http.StatusUnauthorized, "unauthenticated")
	}

	e.expect(t, e.do(e.owner, "POST", "/api/galleries", []byte(`{"title":""}`)), http.StatusBadRequest, "invalid_request")
	e.expect(t, e.do(e.owner, "POST", "/api/galleries", []byte(`not json`)), http.StatusBadRequest, "invalid_request")
	e.expect(t, e.do(e.owner, "GET", "/api/galleries/not-a-uuid", nil), http.StatusBadRequest, "invalid_request")

	g := e.createGallery(t)
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/"+g.ID+"/photos",
		[]byte(`{"filename":"a.heic","mime":"image/heic","bytes":1000,"width":4,"height":3}`)), http.StatusUnsupportedMediaType, "unsupported_type")
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/"+g.ID+"/photos",
		[]byte(`{"filename":"a.jpg","mime":"image/jpeg","bytes":1000,"width":4,"height":3,"takenAt":"yesterday"}`)), http.StatusBadRequest, "invalid_request")
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/"+g.ID+"/photos",
		[]byte(`{"filename":"a.jpg","mime":"image/jpeg","bytes":209715201,"width":4,"height":3}`)), http.StatusRequestEntityTooLarge, "too_large")

	photoID := e.register(t, g.ID)
	base := "/api/photos/" + photoID
	e.expect(t, e.do(e.owner, "PUT", base+"/sizes/x", jpegBody), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "PUT", base+"/sizes/s", []byte("\x89PNG\r\n\x1a\n")), http.StatusUnsupportedMediaType, "unsupported_type")
	e.expect(t, e.do(e.owner, "PUT", base+"/sizes/s", append(append([]byte{}, jpegBody...), make([]byte, 15<<20)...)), http.StatusRequestEntityTooLarge, "too_large")

	e.expect(t, e.do(e.owner, "POST", base+"/complete", []byte(`{"driveFileId":"file-1"}`)), http.StatusConflict, "sizes_missing")
	e.putAll(t, photoID)
	e.expect(t, e.do(e.owner, "POST", base+"/complete", []byte(`{"driveFileId":"file-1"}`)), http.StatusConflict, "upload_incomplete")
	e.expect(t, e.do(e.owner, "POST", base+"/complete", []byte(`{}`)), http.StatusBadRequest, "invalid_request")

	e.expect(t, e.do(e.owner, "GET", "/img/"+photoID+"/s", nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "GET", "/img/"+photoID+"/x", nil), http.StatusNotFound, "not_found")

	e.tokens.Err = google.ErrReconnect
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/"+g.ID+"/photos", []byte(registerBody)), http.StatusConflict, "reconnect_required")
	e.tokens.Err = nil

	e.drive.Mu.Lock()
	e.drive.StartErr = google.ErrStorageFull
	e.drive.Mu.Unlock()
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/"+g.ID+"/photos", []byte(registerBody)), http.StatusInsufficientStorage, "storage_full")
	e.drive.Mu.Lock()
	e.drive.StartErr = http.ErrHandlerTimeout
	e.drive.Mu.Unlock()
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/"+g.ID+"/photos", []byte(registerBody)), http.StatusBadGateway, "google_unavailable")
	if !strings.Contains(logs.String(), "Handler timeout") {
		t.Errorf("an unexpected Drive error was not logged: %q", logs)
	}
}

func TestStorageLimitOverHTTP(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	e.svc.StorageLimit = 1000
	photos := "/api/galleries/" + g.ID + "/photos"
	body := func(copies string) []byte {
		return []byte(`{"filename":"a.jpg","mime":"image/jpeg","bytes":1000,"width":400,"height":300,"copyBytes":` + copies + `}`)
	}
	e.expect(t, e.do(e.owner, "POST", photos, body("1001")), http.StatusForbidden, "storage_limit")
	e.expect(t, e.do(e.owner, "POST", photos, body("-1")), http.StatusBadRequest, "invalid_request")
	e.expect(t, e.do(e.owner, "POST", photos, body("900")), http.StatusCreated, "")
	photoID := e.register(t, g.ID) // didn't say how much it will send
	big := append(append([]byte{}, jpegBody...), make([]byte, 200)...)
	e.expect(t, e.do(e.owner, "PUT", "/api/photos/"+photoID+"/sizes/s", big), http.StatusForbidden, "storage_limit")

	var me struct {
		Storage struct {
			Used, Limit int64
			Galleries   []struct {
				ID, Title string
				Used      int64
			}
		}
	}
	decode(t, e.do(e.owner, "GET", "/api/me", nil), &me)
	if me.Storage.Used != 900 || me.Storage.Limit != 1000 {
		t.Errorf("storage = %+v", me.Storage)
	}
	if gs := me.Storage.Galleries; len(gs) != 1 || gs[0].ID != g.ID || gs[0].Title != g.Title || gs[0].Used != 900 {
		t.Errorf("storage by gallery = %+v", gs)
	}
}

func TestServerFull(t *testing.T) {
	e := newEnv(t)
	logs := quietLogs(t)
	g := e.createGallery(t)
	photoID := e.register(t, g.ID)
	e.store.MinFree = math.MaxUint64
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/"+g.ID+"/photos", []byte(registerBody)), http.StatusInsufficientStorage, "server_full")
	e.expect(t, e.do(e.owner, "PUT", "/api/photos/"+photoID+"/sizes/s", jpegBody), http.StatusInsufficientStorage, "server_full")
	if !strings.Contains(logs.String(), "disk almost full") {
		t.Errorf("not logged for whoever runs the server: %q", logs)
	}
}

func TestPatchPasswordBusy(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	e.svc.PasswordSlots = make(chan struct{}, 1)
	e.svc.PasswordSlots <- struct{}{}
	e.svc.PasswordWait = time.Millisecond
	rec := e.do(e.owner, "PATCH", "/api/galleries/"+g.ID, []byte(`{"password":"secret1"}`))
	e.expect(t, rec, http.StatusTooManyRequests, "rate_limited")
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
}

func TestDevRouteGone(t *testing.T) {
	e := newEnv(t)
	e.expect(t, e.do(e.owner, "POST", "/api/dev/upload-session", nil), http.StatusNotFound, "")
}

func TestCompleteRejectsFileOfAnotherPhoto(t *testing.T) {
	e := newEnv(t)
	_, first := e.readyPhoto(t)
	if first == "" {
		t.Fatal("no photo")
	}
	g := e.createGallery(t)
	second := e.register(t, g.ID)
	e.putAll(t, second)
	e.drive.Mu.Lock()
	used := "file-" + first // the Drive file readyPhoto completed the first photo with
	e.drive.Files[used] = google.FileInfo{ID: used, Size: 1000, Parents: []string{e.drive.Sessions[len(e.drive.Sessions)-1].ParentID}}
	e.drive.Mu.Unlock()
	e.expect(t, e.do(e.owner, "POST", "/api/photos/"+second+"/complete", []byte(`{"driveFileId":"`+used+`"}`)), http.StatusConflict, "upload_incomplete")
}

func (e *env) dbPhoto(t *testing.T, galleryID string, status string) string {
	t.Helper()
	ctx := context.Background()
	q := db.New(e.tx)
	gid, err := uuid.Parse(galleryID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: gid, Filename: "p.jpg", Mime: "image/jpeg", Bytes: 1, Width: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if status != "uploading" {
		fid := "f" + p.ID.String()
		if _, err := q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &fid}); err != nil {
			t.Fatal(err)
		}
	}
	if status == "missing" {
		if err := q.MarkPhotoMissing(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	return p.ID.String()
}

func TestPatchGallerySettings(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	photoID := e.dbPhoto(t, g.ID, "ready")
	path := "/api/galleries/" + g.ID

	rec := e.do(e.owner, "PATCH", path, []byte(`{"password":"secret1","downloads":false,"expiresAt":"2030-01-02T03:04:05Z","coverPhotoId":"`+photoID+`"}`))
	e.expect(t, rec, http.StatusOK, "")
	var raw map[string]any
	decode(t, rec, &raw)
	if _, ok := raw["passwordHash"]; ok || strings.Contains(rec.Body.String(), "argon2") {
		t.Fatalf("hash leaked: %s", rec.Body)
	}
	if raw["hasPassword"] != true || raw["downloads"] != false || raw["expiresAt"] != "2030-01-02T03:04:05Z" || raw["coverPhotoId"] != photoID {
		t.Fatalf("response = %s", rec.Body)
	}

	// Only downloads: the rest stays; null clears.
	rec = e.do(e.owner, "PATCH", path, []byte(`{"downloads":true,"password":null,"expiresAt":null,"coverPhotoId":null}`))
	e.expect(t, rec, http.StatusOK, "")
	for _, want := range []string{`"hasPassword":false`, `"downloads":true`, `"expiresAt":null`, `"coverPhotoId":null`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("body %s lacks %s", rec.Body, want)
		}
	}

	// The detail response carries the stored settings too.
	e.expect(t, e.do(e.owner, "PATCH", path, []byte(`{"coverPhotoId":"`+photoID+`"}`)), http.StatusOK, "")
	rec = e.do(e.owner, "GET", path, nil)
	e.expect(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"coverPhotoId":"`+photoID+`"`) || !strings.Contains(rec.Body.String(), `"hasPassword":false`) {
		t.Errorf("detail = %s", rec.Body)
	}

	for name, body := range map[string]string{
		"not json":       `{`,
		"wrong type":     `{"downloads":"yes"}`,
		"null downloads": `{"downloads":null}`,
		"bad date":       `{"expiresAt":"tomorrow"}`,
		"short password": `{"password":"abc"}`,
		"bad cover":      `{"coverPhotoId":"` + uuid.NewString() + `"}`,
		"cover not uuid": `{"coverPhotoId":"x"}`,
		"unknown key":    `{"pasword":"x"}`,
		"trailing data":  `{"password":"secret1"} x`,
		"second object":  `{"password":"secret1"}{"downloads":false}`,
		"null body":      `null`,
		"array body":     `[]`,
	} {
		rec := e.do(e.owner, "PATCH", path, []byte(body))
		if rec.Code != http.StatusBadRequest || rec.Body.String() != `{"error":"invalid_request"}` {
			t.Errorf("%s: got %d %s, want 400 invalid_request", name, rec.Code, rec.Body)
		}
	}
	// A refused body changes nothing.
	rec = e.do(e.owner, "GET", path, nil)
	e.expect(t, rec, http.StatusOK, "")
	for _, want := range []string{`"hasPassword":false`, `"downloads":true`, `"coverPhotoId":"` + photoID + `"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("after refused patches, detail %s lacks %s", rec.Body, want)
		}
	}
	e.expect(t, e.do(e.other, "PATCH", path, []byte(`{"downloads":false}`)), http.StatusNotFound, "not_found")
}

func TestGetGalleryIncludesMissingWithStatus(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	ready := e.dbPhoto(t, g.ID, "ready")
	missing := e.dbPhoto(t, g.ID, "missing")
	e.dbPhoto(t, g.ID, "uploading")

	rec := e.do(e.owner, "GET", "/api/galleries/"+g.ID, nil)
	e.expect(t, rec, http.StatusOK, "")
	var got struct {
		Gallery gotGallery `json:"gallery"`
		Photos  []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"photos"`
	}
	decode(t, rec, &got)
	if len(got.Photos) != 2 || got.Gallery.PhotoCount != 1 {
		t.Fatalf("detail = %s", rec.Body)
	}
	status := map[string]string{}
	for _, p := range got.Photos {
		status[p.ID] = p.Status
	}
	if status[ready] != "ready" || status[missing] != "missing" {
		t.Errorf("statuses = %v", status)
	}
}

func TestRecheckPhotoRoute(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	id := e.dbPhoto(t, g.ID, "missing")
	path := "/api/photos/" + id + "/recheck"

	e.expect(t, e.do(e.other, "POST", path, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "POST", "/api/photos/nope/recheck", nil), http.StatusBadRequest, "invalid_request")

	// Drive has no such file: still missing.
	rec := e.do(e.owner, "POST", path, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"missing"`) {
		t.Fatalf("absent: %d %s", rec.Code, rec.Body)
	}
	// Check again once it is back (a second photo, since the first was just checked).
	id2 := e.dbPhoto(t, g.ID, "missing")
	e.drive.Mu.Lock()
	e.drive.Files = map[string]google.FileInfo{e.drivePhotoFile(t, id2): {ID: "x"}}
	e.drive.Mu.Unlock()
	rec = e.do(e.owner, "POST", "/api/photos/"+id2+"/recheck", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ready"`) {
		t.Fatalf("present: %d %s", rec.Code, rec.Body)
	}

	e.tokens.Err = google.ErrReconnect
	e.expect(t, e.do(e.owner, "POST", path, nil), http.StatusConflict, "reconnect_required")
}
