package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"palla/internal/auth"
	"palla/internal/clientpage"
	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/gallery"
	"palla/internal/gallery/gallerytest"
	"palla/internal/google"
	"palla/internal/media"
)

var jpegBody = []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3}

type env struct {
	h      http.Handler
	tx     pgx.Tx
	drive  *gallerytest.FakeDrive
	tokens *gallerytest.FakeTokens
	owner  *http.Cookie
	other  *http.Cookie
}

func newEnv(t *testing.T) *env {
	t.Helper()
	q, tx := testdb.New(t)
	ctx := context.Background()
	s := &auth.Sessions{Q: q, TTL: time.Hour}
	drive := &gallerytest.FakeDrive{Folders: map[string]gallerytest.Folder{"root-1": {Name: "Palla"}}}
	tokens := &gallerytest.FakeTokens{Token: "tok"}
	store := &media.Store{Dir: t.TempDir()}

	login := func(sub string, withRoot bool) *http.Cookie {
		u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: sub, Email: sub + "@example.com", Name: sub})
		if err != nil {
			t.Fatal(err)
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
	e := &env{drive: drive, tokens: tokens, tx: tx}
	e.owner = login("owner", true)
	e.other = login("other", false)
	svc := &gallery.Service{Q: q, Tokens: tokens, Drive: drive, Media: store, RootName: "Palla"}
	pages, err := clientpage.New(svc, clientpage.Assets{Dev: true}, "https://palla.example", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	e.h = New(Deps{Q: q, Sessions: s, Galleries: svc, Client: pages})
	return e
}

func (e *env) do(c *http.Cookie, method, path string, body []byte, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if c != nil {
		req.AddCookie(c)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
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
	for _, sz := range []string{"s", "m", "l"} {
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
		[]byte(`{"filename":"a.jpg","mime":"image/jpeg","bytes":1000,"width":400,"height":300,"takenAt":"2024-05-01T10:00:00Z"}`),
		"Origin", "https://palla.example")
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
	if len(e.drive.Sessions) != 1 || e.drive.Sessions[0].Origin != "https://palla.example" {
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
	e.drive.Files["file-1"] = google.FileInfo{ID: "file-1", Size: 1000, Parents: []string{e.drive.Sessions[len(e.drive.Sessions)-1].ParentID}}
	e.drive.Mu.Unlock()
	e.expect(t, e.do(e.owner, "POST", "/api/photos/"+second+"/complete", []byte(`{"driveFileId":"file-1"}`)), http.StatusConflict, "upload_incomplete")
}
