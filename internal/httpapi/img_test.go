package httpapi

import (
	"context"
	"net/http"
	"testing"

	"palla/internal/google"
)

// readyPhoto registers, uploads and completes one photo in a new gallery.
func (e *env) readyPhoto(t *testing.T) (galleryID, photoID string) {
	t.Helper()
	g := e.createGallery(t)
	photoID = e.register(t, g.ID)
	e.putAll(t, photoID)
	// A Drive file per photo, in the folder of the upload just started, so
	// one env can hold several ready photos.
	fileID := "file-" + photoID
	e.drive.Mu.Lock()
	if e.drive.Files == nil {
		e.drive.Files = map[string]google.FileInfo{}
	}
	e.drive.Files[fileID] = google.FileInfo{ID: fileID, Size: 1000, Parents: []string{e.drive.Sessions[len(e.drive.Sessions)-1].ParentID}}
	e.drive.Mu.Unlock()
	e.expect(t, e.do(e.owner, "POST", "/api/photos/"+photoID+"/complete", []byte(`{"driveFileId":"`+fileID+`"}`)), http.StatusOK, "")
	return g.ID, photoID
}

func (e *env) setGallery(t *testing.T, id, set string) {
	t.Helper()
	if _, err := e.tx.Exec(context.Background(), "UPDATE galleries SET "+set+" WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
}

func TestImgVisitorAccess(t *testing.T) {
	e := newEnv(t)
	gid, photo := e.readyPhoto(t)
	img := "/img/" + photo + "/s"

	rec := e.do(nil, "GET", img, nil)
	e.expect(t, rec, http.StatusOK, "")
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private, max-age=86400" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if rec.Header().Get("ETag") == "" {
		t.Error("ETag missing")
	}

	bad := &http.Cookie{Name: "palla_session", Value: "garbage"}
	e.expect(t, e.do(bad, "GET", img, nil), http.StatusOK, "")
	e.expect(t, e.do(e.other, "GET", img, nil), http.StatusOK, "")

	// Photo still uploading.
	g2 := e.createGallery(t)
	pending := e.register(t, g2.ID)
	e.expect(t, e.do(nil, "GET", "/img/"+pending+"/s", nil), http.StatusNotFound, "not_found")
	// Its copies are on disk, but until the original is confirmed nobody is
	// served them: not visitors, not another photographer, not the owner.
	e.putAll(t, pending)
	for name, who := range map[string]*http.Cookie{"visitor": nil, "other": e.other, "owner": e.owner} {
		rec := e.do(who, "GET", "/img/"+pending+"/s", nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("uploading photo as %s: status = %d, want 404", name, rec.Code)
		}
	}
	e.expect(t, e.do(nil, "GET", "/img/00000000-0000-0000-0000-000000000000/s", nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(nil, "GET", "/img/not-a-uuid/s", nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(nil, "GET", "/img/"+photo+"/x", nil), http.StatusNotFound, "not_found")

	// Expired: visitors and other photographers are refused, the owner is not.
	e.setGallery(t, gid, "expires_at = now() - interval '1 day'")
	e.expect(t, e.do(nil, "GET", img, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.other, "GET", img, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "GET", img, nil), http.StatusOK, "")

	// Locked.
	e.setGallery(t, gid, "expires_at = NULL, password_hash = 'x'")
	e.expect(t, e.do(nil, "GET", img, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(bad, "GET", img, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.other, "GET", img, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "GET", img, nil), http.StatusOK, "")
}
