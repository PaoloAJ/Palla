package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/db/testdb"
)

func newUser(t *testing.T, q *db.Queries, sub string) db.User {
	t.Helper()
	u, err := q.UpsertUser(context.Background(), db.UpsertUserParams{GoogleSub: sub, Email: sub + "@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func newGallery(t *testing.T, q *db.Queries, owner uuid.UUID, slug string) db.Gallery {
	t.Helper()
	g, err := q.CreateGallery(context.Background(), db.CreateGalleryParams{OwnerID: owner, Slug: slug, Title: slug, DriveFolderID: "folder-" + slug})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func newPhoto(t *testing.T, q *db.Queries, galleryID uuid.UUID, name string) db.Photo {
	t.Helper()
	p, err := q.CreatePhoto(context.Background(), db.CreatePhotoParams{GalleryID: galleryID, Filename: name, Mime: "image/jpeg", Bytes: 100, Width: 10, Height: 20})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPhotoPositionIncrements(t *testing.T) {
	q, _ := testdb.New(t)
	u := newUser(t, q, "pos")
	g1 := newGallery(t, q, u.ID, "g1")
	g2 := newGallery(t, q, u.ID, "g2")
	for i, want := range []int32{1, 2, 3} {
		p := newPhoto(t, q, g1.ID, "a.jpg")
		if p.Position != want {
			t.Errorf("photo %d position = %d, want %d", i, p.Position, want)
		}
		if p.Status != "uploading" {
			t.Errorf("status = %q, want uploading", p.Status)
		}
	}
	if p := newPhoto(t, q, g2.ID, "b.jpg"); p.Position != 1 {
		t.Errorf("second gallery position = %d, want 1", p.Position)
	}
}

func TestGalleryScopedByOwner(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	owner := newUser(t, q, "owner")
	other := newUser(t, q, "other")
	g := newGallery(t, q, owner.ID, "scoped")
	p := newPhoto(t, q, g.ID, "a.jpg")

	if _, err := q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: other.ID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetGallery other owner err = %v, want pgx.ErrNoRows", err)
	}
	if _, err := q.GetOwnedPhoto(ctx, db.GetOwnedPhotoParams{ID: p.ID, OwnerID: other.ID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetOwnedPhoto other owner err = %v, want pgx.ErrNoRows", err)
	}
	got, err := q.GetOwnedPhoto(ctx, db.GetOwnedPhotoParams{ID: p.ID, OwnerID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.GalleryFolderID != "folder-scoped" {
		t.Errorf("GalleryFolderID = %q, want folder-scoped", got.GalleryFolderID)
	}
}

func TestListGalleriesCountsReadyOnly(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	u := newUser(t, q, "count")
	g := newGallery(t, q, u.ID, "count")
	p1 := newPhoto(t, q, g.ID, "1.jpg")
	newPhoto(t, q, g.ID, "2.jpg") // stays uploading
	p3 := newPhoto(t, q, g.ID, "3.jpg")
	for _, p := range []db.Photo{p3, p1} {
		id := "drive-" + p.Filename
		if _, err := q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &id}); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := q.ListGalleries(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].PhotoCount != 2 {
		t.Fatalf("rows = %+v, want one gallery with PhotoCount 2", rows)
	}

	ready, err := q.ListReadyPhotos(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ready) != 2 || ready[0].ID != p1.ID || ready[1].ID != p3.ID {
		t.Fatalf("ready = %+v, want [p1 p3] in position order", ready)
	}
	if ready[0].Status != "ready" || ready[0].DriveFileID == nil || *ready[0].DriveFileID != "drive-1.jpg" {
		t.Errorf("ready[0] = %+v, want status ready with drive file id", ready[0])
	}
}

func TestGalleryCascade(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	u := newUser(t, q, "cascade")
	g := newGallery(t, q, u.ID, "cascade")
	newPhoto(t, q, g.ID, "a.jpg")

	if _, err := tx.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"galleries", "photos"} {
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s rows after user delete = %d, want 0", table, n)
		}
	}
}
