package gallery_test

import (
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
