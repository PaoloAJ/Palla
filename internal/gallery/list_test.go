package gallery_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
)

func insertPhoto(t *testing.T, f *fixture, galleryID uuid.UUID, position int, status string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := f.tx.QueryRow(context.Background(),
		`INSERT INTO photos (gallery_id, filename, mime, bytes, width, height, position, status)
		 VALUES ($1, 'a.jpg', 'image/jpeg', 1000, 400, 300, $2, $3) RETURNING id`,
		galleryID, position, status).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestListCover(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)

	cover := func() *uuid.UUID {
		t.Helper()
		rows, err := f.svc.List(ctx, f.owner.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 {
			t.Fatalf("rows = %d", len(rows))
		}
		return rows[0].CoverID
	}
	setCover := func(id uuid.UUID) {
		t.Helper()
		if _, err := f.tx.Exec(ctx, "UPDATE galleries SET cover_photo_id=$1 WHERE id=$2", id, g.ID); err != nil {
			t.Fatal(err)
		}
	}

	if c := cover(); c != nil {
		t.Fatalf("empty gallery cover = %v, want nil", c)
	}
	p1 := insertPhoto(t, f, g.ID, 1, "ready")
	p2 := insertPhoto(t, f, g.ID, 2, "ready")
	if c := cover(); c == nil || *c != p1 {
		t.Fatalf("cover = %v, want first photo %v", c, p1)
	}
	setCover(p2)
	if c := cover(); c == nil || *c != p2 {
		t.Fatalf("cover = %v, want chosen photo %v", c, p2)
	}
	up := insertPhoto(t, f, g.ID, 3, "uploading")
	setCover(up)
	if c := cover(); c == nil || *c != p1 {
		t.Fatalf("cover = %v, want fallback %v", c, p1)
	}
}

// Two photos can share a position (uploads registering at the same moment)
// and, inside one transaction, a created_at. The lower id then comes first,
// so the dashboard cover is the client gallery's first photo.
func TestListCoverTieBreaksOnID(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	a := insertPhoto(t, f, g.ID, 1, "ready")
	b := insertPhoto(t, f, g.ID, 1, "ready")
	first := a
	if bytes.Compare(b[:], a[:]) < 0 {
		first = b
	}

	rows, err := f.svc.List(ctx, f.owner.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	if c := rows[0].CoverID; c == nil || *c != first {
		t.Errorf("cover = %v, want lower id %v", c, first)
	}
	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil)
	if err != nil || len(v.Photos) != 2 {
		t.Fatalf("public = %+v, %v", v, err)
	}
	if v.Photos[0].ID != first {
		t.Errorf("first photo = %v, want lower id %v", v.Photos[0].ID, first)
	}
}
