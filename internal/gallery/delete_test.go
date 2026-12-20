package gallery_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/google"
	"palla/internal/media"
)

// withCopies writes every web-sized copy of p and returns its directory.
func withCopies(t *testing.T, f *fixture, p db.Photo) string {
	t.Helper()
	for _, sz := range media.Sizes {
		if err := f.svc.Media.Write(p.GalleryID, p.ID, sz, bytes.NewReader([]byte{0xFF, 0xD8, 0xFF, 1})); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(f.svc.Media.Dir, p.GalleryID.String(), p.ID.String())
}

func dirExists(t *testing.T, path string) bool {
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

func photoExists(t *testing.T, f *fixture, id uuid.UUID) bool {
	t.Helper()
	var n int
	if err := f.tx.QueryRow(context.Background(), "SELECT count(*) FROM photos WHERE id=$1", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func trashed(f *fixture) []string {
	f.drive.Mu.Lock()
	defer f.drive.Mu.Unlock()
	return append([]string(nil), f.drive.Trashed...)
}

func TestDeletePhotoTrashesThenRemoves(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	p := addPhoto(t, f, g, "a.jpg", true)
	keep := addPhoto(t, f, g, "b.jpg", true)
	dir := withCopies(t, f, p)
	keepDir := withCopies(t, f, keep)

	if err := f.svc.DeletePhoto(context.Background(), f.owner.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if got := trashed(f); len(got) != 1 || got[0] != *p.DriveFileID {
		t.Errorf("trashed = %v, want [%s]", got, *p.DriveFileID)
	}
	if photoExists(t, f, p.ID) {
		t.Error("photo row survived")
	}
	if dirExists(t, dir) {
		t.Error("photo directory survived")
	}
	if !photoExists(t, f, keep.ID) || !dirExists(t, keepDir) {
		t.Error("the other photo was touched")
	}
}

func TestDeletePhotoUploadingSkipsDrive(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	p := addPhoto(t, f, g, "a.jpg", false)
	dir := withCopies(t, f, p)
	// No token is needed for a photo Drive never had.
	f.svc.Tokens = &revokedTokens{}

	if err := f.svc.DeletePhoto(context.Background(), f.owner.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if got := trashed(f); len(got) != 0 {
		t.Errorf("trashed = %v, want none", got)
	}
	if photoExists(t, f, p.ID) || dirExists(t, dir) {
		t.Error("photo row or directory survived")
	}
}

func TestDeletePhotoDriveGoneStillDeletes(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	p := addPhoto(t, f, g, "a.jpg", true)
	dir := withCopies(t, f, p)
	f.drive.TrashErr = fmt.Errorf("trash %s: %w", *p.DriveFileID, google.ErrNotFound)

	if err := f.svc.DeletePhoto(context.Background(), f.owner.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if photoExists(t, f, p.ID) || dirExists(t, dir) {
		t.Error("photo row or directory survived")
	}
}

func TestDeletePhotoRevokedKeepsEverything(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	p := addPhoto(t, f, g, "a.jpg", true)
	dir := withCopies(t, f, p)
	f.svc.Tokens = &revokedTokens{}

	if err := f.svc.DeletePhoto(context.Background(), f.owner.ID, p.ID); !errors.Is(err, google.ErrReconnect) {
		t.Fatalf("err = %v, want ErrReconnect", err)
	}
	if !photoExists(t, f, p.ID) || !dirExists(t, dir) {
		t.Error("photo row or directory removed")
	}
}

func TestDeletePhotoDriveErrorsKeepEverything(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want error
	}{
		"unauthorized": {google.ErrUnauthorized, google.ErrReconnect},
		"drive down":   {errors.New("drive: 500"), nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "root-1", false)
			g := newGallery(t, f)
			p := addPhoto(t, f, g, "a.jpg", true)
			dir := withCopies(t, f, p)
			f.drive.TrashErr = tc.err

			err := f.svc.DeletePhoto(context.Background(), f.owner.ID, p.ID)
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if !photoExists(t, f, p.ID) || !dirExists(t, dir) {
				t.Error("photo row or directory removed")
			}
		})
	}
}

func TestDeletePhotoForeign(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	p := addPhoto(t, f, g, "a.jpg", true)
	dir := withCopies(t, f, p)
	other := otherUser(t, f)

	for _, id := range []uuid.UUID{p.ID, uuid.New()} {
		if err := f.svc.DeletePhoto(context.Background(), other.ID, id); !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("photo %s: err = %v, want ErrNotFound", id, err)
		}
	}
	if got := trashed(f); len(got) != 0 {
		t.Errorf("trashed = %v, want none", got)
	}
	if !photoExists(t, f, p.ID) || !dirExists(t, dir) {
		t.Error("photo row or directory removed")
	}
}

func TestDeleteGalleryTrashesFolder(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	keep := newGallery(t, f)
	p := addPhoto(t, f, g, "a.jpg", true)
	k := addPhoto(t, f, keep, "k.jpg", true)
	withCopies(t, f, p)
	keepDir := withCopies(t, f, k)

	if err := f.svc.DeleteGallery(ctx, f.owner.ID, g.ID); err != nil {
		t.Fatal(err)
	}
	if got := trashed(f); len(got) != 1 || got[0] != g.DriveFolderID {
		t.Errorf("trashed = %v, want [%s]", got, g.DriveFolderID)
	}
	if _, err := f.q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: f.owner.ID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("gallery row: err = %v, want no rows", err)
	}
	if photoExists(t, f, p.ID) {
		t.Error("photo row did not cascade")
	}
	if dirExists(t, filepath.Join(f.svc.Media.Dir, g.ID.String())) {
		t.Error("gallery directory survived")
	}
	if !photoExists(t, f, k.ID) || !dirExists(t, keepDir) {
		t.Error("the other gallery was touched")
	}
}

func TestDeleteGalleryDriveGoneStillDeletes(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	f.drive.TrashErr = fmt.Errorf("trash: %w", google.ErrNotFound)

	if err := f.svc.DeleteGallery(ctx, f.owner.ID, g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: f.owner.ID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("gallery row: err = %v, want no rows", err)
	}
}

func TestDeleteGalleryRevokedKeepsEverything(t *testing.T) {
	for name, setup := range map[string]func(f *fixture){
		"revoked":      func(f *fixture) { f.svc.Tokens = &revokedTokens{} },
		"unauthorized": func(f *fixture) { f.drive.TrashErr = google.ErrUnauthorized },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "root-1", false)
			ctx := context.Background()
			g := newGallery(t, f)
			p := addPhoto(t, f, g, "a.jpg", true)
			dir := withCopies(t, f, p)
			setup(f)

			if err := f.svc.DeleteGallery(ctx, f.owner.ID, g.ID); !errors.Is(err, google.ErrReconnect) {
				t.Fatalf("err = %v, want ErrReconnect", err)
			}
			if _, err := f.q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: f.owner.ID}); err != nil {
				t.Errorf("gallery row: %v", err)
			}
			if !photoExists(t, f, p.ID) || !dirExists(t, dir) {
				t.Error("photo row or directory removed")
			}
		})
	}
}

func TestDeleteGalleryForeign(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	other := otherUser(t, f)

	for _, id := range []uuid.UUID{g.ID, uuid.New()} {
		if err := f.svc.DeleteGallery(ctx, other.ID, id); !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("gallery %s: err = %v, want ErrNotFound", id, err)
		}
	}
	if got := trashed(f); len(got) != 0 {
		t.Errorf("trashed = %v, want none", got)
	}
	if _, err := f.q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: f.owner.ID}); err != nil {
		t.Errorf("gallery row: %v", err)
	}
}
