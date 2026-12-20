package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/google"
	"palla/internal/media"
)

type fakeRevoker struct {
	calls []uuid.UUID
	err   error
}

func (r *fakeRevoker) Revoke(ctx context.Context, userID uuid.UUID) error {
	r.calls = append(r.calls, userID)
	return r.err
}

// photoWithCopies adds a ready photo with its web-sized copies to a gallery.
func (e *env) photoWithCopies(t *testing.T, galleryID string) db.Photo {
	t.Helper()
	ctx := context.Background()
	gid := uuid.MustParse(galleryID)
	p, err := e.q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: gid, Filename: "a.jpg", Mime: "image/jpeg", Bytes: 1, Width: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	fid := "f-" + p.ID.String()
	if p, err = e.q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &fid}); err != nil {
		t.Fatal(err)
	}
	for _, sz := range media.Sizes {
		if err := e.store.Write(gid, p.ID, sz, bytes.NewReader(jpegBody)); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func pathExists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

func TestDeleteRoutes(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	p := e.photoWithCopies(t, g.ID)
	photoDir := filepath.Join(e.store.Dir, g.ID, p.ID.String())

	// Another photographer's photo and gallery look like nothing.
	e.expect(t, e.do(e.other, "DELETE", "/api/photos/"+p.ID.String(), nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.other, "DELETE", "/api/galleries/"+g.ID, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "DELETE", "/api/photos/not-a-uuid", nil), http.StatusBadRequest, "invalid_request")
	e.expect(t, e.do(e.owner, "DELETE", "/api/galleries/not-a-uuid", nil), http.StatusBadRequest, "invalid_request")
	if !pathExists(t, photoDir) {
		t.Fatal("refused delete removed the photo's copies")
	}

	e.expect(t, e.do(e.owner, "DELETE", "/api/photos/"+p.ID.String(), nil), http.StatusNoContent, "")
	if pathExists(t, photoDir) {
		t.Error("photo directory survived")
	}
	e.expect(t, e.do(e.owner, "DELETE", "/api/photos/"+p.ID.String(), nil), http.StatusNotFound, "not_found")

	e.photoWithCopies(t, g.ID)
	e.expect(t, e.do(e.owner, "DELETE", "/api/galleries/"+g.ID, nil), http.StatusNoContent, "")
	if pathExists(t, filepath.Join(e.store.Dir, g.ID)) {
		t.Error("gallery directory survived")
	}
	e.expect(t, e.do(e.owner, "GET", "/api/galleries/"+g.ID, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "DELETE", "/api/galleries/"+g.ID, nil), http.StatusNotFound, "not_found")

	e.expect(t, e.do(e.owner, "DELETE", "/api/me", []byte(`{"confirm":"owner@example.com"}`)), http.StatusNoContent, "")
	e.expect(t, e.do(e.owner, "GET", "/api/me", nil), http.StatusUnauthorized, "unauthenticated")
}

func TestDeleteRoutesDriveErrors(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	p := e.photoWithCopies(t, g.ID)

	e.tokens.Err = google.ErrReconnect
	e.expect(t, e.do(e.owner, "DELETE", "/api/photos/"+p.ID.String(), nil), http.StatusConflict, "reconnect_required")
	e.expect(t, e.do(e.owner, "DELETE", "/api/galleries/"+g.ID, nil), http.StatusConflict, "reconnect_required")
	e.tokens.Err = nil

	quietLogs(t)
	e.drive.TrashErr = errors.New("drive: 500")
	e.expect(t, e.do(e.owner, "DELETE", "/api/photos/"+p.ID.String(), nil), http.StatusBadGateway, "google_unavailable")
	e.expect(t, e.do(e.owner, "DELETE", "/api/galleries/"+g.ID, nil), http.StatusBadGateway, "google_unavailable")

	e.expect(t, e.do(e.owner, "GET", "/api/galleries/"+g.ID, nil), http.StatusOK, "")
	if !pathExists(t, filepath.Join(e.store.Dir, g.ID, p.ID.String())) {
		t.Error("failed delete removed the photo's copies")
	}
}

func TestDeleteAccountClearsCookie(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	e.photoWithCopies(t, g.ID)

	rec := e.do(e.owner, "DELETE", "/api/me", []byte(`{"confirm":"owner@example.com"}`))
	e.expect(t, rec, http.StatusNoContent, "")
	cs := rec.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != "palla_session" || cs[0].MaxAge >= 0 {
		t.Errorf("cookies = %+v, want palla_session cleared", cs)
	}
	if len(e.revoker.calls) != 1 || e.revoker.calls[0] != e.ownerID {
		t.Errorf("revoke calls = %v, want [%s]", e.revoker.calls, e.ownerID)
	}
	if _, err := e.q.GetUser(context.Background(), e.ownerID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("user row: err = %v, want no rows", err)
	}
	if pathExists(t, filepath.Join(e.store.Dir, g.ID)) {
		t.Error("gallery directory survived")
	}
	// Drive is left alone on account delete.
	e.drive.Mu.Lock()
	defer e.drive.Mu.Unlock()
	if len(e.drive.Trashed) != 0 {
		t.Errorf("trashed = %v, want none", e.drive.Trashed)
	}
}

func TestDeleteAccountNeedsConfirm(t *testing.T) {
	e := newEnv(t)
	for name, body := range map[string]string{
		"no body":       "",
		"empty object":  `{}`,
		"empty confirm": `{"confirm":""}`,
		"blank confirm": `{"confirm":"   "}`,
		"other email":   `{"confirm":"other@example.com"}`,
		"not a string":  `{"confirm":1}`,
		"not JSON":      `confirm=owner@example.com`,
		"unknown key":   `{"confirm":"owner@example.com","everything":true}`,
		"trailing data": `{"confirm":"owner@example.com"} x`,
		"null body":     `null`,
	} {
		rec := e.do(e.owner, "DELETE", "/api/me", []byte(body))
		if rec.Code != http.StatusBadRequest || rec.Body.String() != `{"error":"invalid_request"}` {
			t.Errorf("%s: got %d %s, want 400 invalid_request", name, rec.Code, rec.Body)
		}
	}
	if len(e.revoker.calls) != 0 {
		t.Errorf("revoke calls = %v, want none", e.revoker.calls)
	}
	if _, err := e.q.GetUser(context.Background(), e.ownerID); err != nil {
		t.Fatalf("user deleted without confirmation: %v", err)
	}
	e.expect(t, e.do(e.owner, "GET", "/api/me", nil), http.StatusOK, "")

	// The email is compared trimmed and case-insensitively.
	ana := e.login("ana", false)
	e.expect(t, e.do(ana, "DELETE", "/api/me", []byte(`{"confirm":" ANA@example.com "}`)), http.StatusNoContent, "")
	e.expect(t, e.do(ana, "GET", "/api/me", nil), http.StatusUnauthorized, "unauthenticated")
	e.expect(t, e.do(e.owner, "GET", "/api/me", nil), http.StatusOK, "")
}
