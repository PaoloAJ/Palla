package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"palla/internal/db"
	"palla/internal/db/testdb"
)

func readyPhoto(t *testing.T, q *db.Queries, galleryID uuid.UUID, name, fileID string) db.Photo {
	t.Helper()
	p := newPhoto(t, q, galleryID, name)
	p, err := q.MarkPhotoReady(context.Background(), db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &fileID})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newVisitor(t *testing.T, q *db.Queries, galleryID uuid.UUID, email string) db.GalleryVisitor {
	t.Helper()
	v, err := q.UpsertVisitor(context.Background(), db.UpsertVisitorParams{GalleryID: galleryID, Email: email})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func count(t *testing.T, tx pgx.Tx, table string) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUpsertVisitorReturnsSameRow(t *testing.T) {
	q, _ := testdb.New(t)
	g := newGallery(t, q, newUser(t, q, "v1").ID, "v1")
	a := newVisitor(t, q, g.ID, "a@example.com")
	b := newVisitor(t, q, g.ID, "a@example.com")
	if a.ID != b.ID {
		t.Errorf("ids differ: %s vs %s", a.ID, b.ID)
	}
}

func TestVisitorEmailUniquePerGallery(t *testing.T) {
	q, _ := testdb.New(t)
	u := newUser(t, q, "v2")
	g1, g2 := newGallery(t, q, u.ID, "v2a"), newGallery(t, q, u.ID, "v2b")
	a := newVisitor(t, q, g1.ID, "a@example.com")
	b := newVisitor(t, q, g2.ID, "a@example.com")
	if a.ID == b.ID {
		t.Error("same email in two galleries shared a row")
	}
}

func TestAddFavoriteTwiceIsOneRow(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	g := newGallery(t, q, newUser(t, q, "f1").ID, "f1")
	p := readyPhoto(t, q, g.ID, "a.jpg", "file-a")
	v := newVisitor(t, q, g.ID, "a@example.com")
	for i := 0; i < 2; i++ {
		if err := q.AddFavorite(ctx, db.AddFavoriteParams{VisitorID: v.ID, PhotoID: p.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, tx, "favorites"); n != 1 {
		t.Errorf("favorites = %d, want 1", n)
	}
}

func TestFavoritesHideNonReadyPhotos(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	g := newGallery(t, q, newUser(t, q, "f2").ID, "f2")
	keep := readyPhoto(t, q, g.ID, "a.jpg", "file-a")
	gone := readyPhoto(t, q, g.ID, "b.jpg", "file-b")
	v := newVisitor(t, q, g.ID, "a@example.com")
	for _, p := range []db.Photo{keep, gone} {
		if err := q.AddFavorite(ctx, db.AddFavoriteParams{VisitorID: v.ID, PhotoID: p.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.MarkPhotoMissing(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	ids, err := q.ListVisitorFavoriteIDs(ctx, v.ID)
	if err != nil || len(ids) != 1 || ids[0] != keep.ID {
		t.Errorf("ids = %v, %v", ids, err)
	}
	rows, err := q.ListGalleryFavorites(ctx, g.ID)
	if err != nil || len(rows) != 1 || rows[0].PhotoID != keep.ID {
		t.Errorf("rows = %+v, %v", rows, err)
	}
}

func TestGalleryFavoritesOrder(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	g := newGallery(t, q, newUser(t, q, "f3").ID, "f3")
	p1 := readyPhoto(t, q, g.ID, "1.jpg", "f-1")
	p2 := readyPhoto(t, q, g.ID, "2.jpg", "f-2")
	p3 := readyPhoto(t, q, g.ID, "3.jpg", "f-3")
	first := newVisitor(t, q, g.ID, "first@example.com")
	second := newVisitor(t, q, g.ID, "second@example.com")
	// now() is fixed inside a transaction, so order the visitors explicitly.
	if _, err := tx.Exec(ctx, "UPDATE gallery_visitors SET created_at = now() + interval '1 minute' WHERE id = $1", second.ID); err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct {
		v db.GalleryVisitor
		p db.Photo
	}{{second, p1}, {first, p3}, {second, p2}, {first, p1}} {
		if err := q.AddFavorite(ctx, db.AddFavoriteParams{VisitorID: f.v.ID, PhotoID: f.p.ID}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := q.ListGalleryFavorites(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		v uuid.UUID
		p uuid.UUID
	}{{first.ID, p1.ID}, {first.ID, p3.ID}, {second.ID, p1.ID}, {second.ID, p2.ID}}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for i, w := range want {
		if rows[i].VisitorID != w.v || rows[i].PhotoID != w.p {
			t.Errorf("row %d = %s/%s, want %s/%s", i, rows[i].VisitorID, rows[i].PhotoID, w.v, w.p)
		}
	}
	if rows[0].Email != "first@example.com" || rows[0].Filename != "1.jpg" || rows[0].Position != p1.Position {
		t.Errorf("row 0 = %+v", rows[0])
	}
}

// Photos can share a position (uploads registered at the same moment); the
// favorites list then breaks the tie the way the grid does.
func TestGalleryFavoritesTiedPositionsFollowGrid(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	g := newGallery(t, q, newUser(t, q, "f4").ID, "f4")
	// Inserted first but created later, so insertion order disagrees with the grid.
	late := readyPhoto(t, q, g.ID, "late.jpg", "f-late")
	early := readyPhoto(t, q, g.ID, "early.jpg", "f-early")
	if _, err := tx.Exec(ctx, "UPDATE photos SET position = 1, created_at = now() + interval '1 minute' WHERE id = $1", late.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "UPDATE photos SET position = 1 WHERE id = $1", early.ID); err != nil {
		t.Fatal(err)
	}
	v := newVisitor(t, q, g.ID, "a@example.com")
	for _, p := range []db.Photo{late, early} {
		if err := q.AddFavorite(ctx, db.AddFavoriteParams{VisitorID: v.ID, PhotoID: p.ID}); err != nil {
			t.Fatal(err)
		}
	}

	grid, err := q.ListReadyPhotos(ctx, g.ID)
	if err != nil || len(grid) != 2 || grid[0].ID != early.ID {
		t.Fatalf("grid = %+v, %v; want early first", grid, err)
	}
	rows, err := q.ListGalleryFavorites(ctx, g.ID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	for i := range grid {
		if rows[i].PhotoID != grid[i].ID {
			t.Errorf("favorite %d = %s, grid has %s", i, rows[i].Filename, grid[i].Filename)
		}
	}
}

func TestDeleteGalleryCascades(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	u := newUser(t, q, "d1")
	g := newGallery(t, q, u.ID, "d1")
	p := readyPhoto(t, q, g.ID, "a.jpg", "file-a")
	v := newVisitor(t, q, g.ID, "a@example.com")
	if err := q.AddFavorite(ctx, db.AddFavoriteParams{VisitorID: v.ID, PhotoID: p.ID}); err != nil {
		t.Fatal(err)
	}
	n, err := q.DeleteGallery(ctx, db.DeleteGalleryParams{ID: g.ID, OwnerID: u.ID})
	if err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	for _, table := range []string{"photos", "gallery_visitors", "favorites"} {
		if c := count(t, tx, table); c != 0 {
			t.Errorf("%s = %d rows, want 0", table, c)
		}
	}
}

func TestDeleteGalleryScopedToOwner(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	u := newUser(t, q, "d2")
	other := newUser(t, q, "d2other")
	g := newGallery(t, q, u.ID, "d2")
	n, err := q.DeleteGallery(ctx, db.DeleteGalleryParams{ID: g.ID, OwnerID: other.ID})
	if err != nil || n != 0 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if _, err := q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: u.ID}); err != nil {
		t.Errorf("gallery gone: %v", err)
	}
}

func TestDeletePhotoClearsCoverAndFavorites(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	u := newUser(t, q, "d3")
	g := newGallery(t, q, u.ID, "d3")
	p := readyPhoto(t, q, g.ID, "a.jpg", "file-a")
	v := newVisitor(t, q, g.ID, "a@example.com")
	if err := q.AddFavorite(ctx, db.AddFavoriteParams{VisitorID: v.ID, PhotoID: p.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.UpdateGallerySettings(ctx, db.UpdateGallerySettingsParams{ID: g.ID, OwnerID: u.ID, Downloads: true, CoverPhotoID: &p.ID}); err != nil {
		t.Fatal(err)
	}
	if err := q.DeletePhoto(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	got, err := q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: u.ID})
	if err != nil || got.CoverPhotoID != nil {
		t.Errorf("cover = %v, %v", got.CoverPhotoID, err)
	}
	if n := count(t, tx, "favorites"); n != 0 {
		t.Errorf("favorites = %d, want 0", n)
	}
}

func TestDeleteUserCascadesEverything(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	u := newUser(t, q, "d4")
	g := newGallery(t, q, u.ID, "d4")
	p := readyPhoto(t, q, g.ID, "a.jpg", "file-a")
	v := newVisitor(t, q, g.ID, "a@example.com")
	if err := q.AddFavorite(ctx, db.AddFavoriteParams{VisitorID: v.ID, PhotoID: p.ID}); err != nil {
		t.Fatal(err)
	}
	ids, err := q.ListGalleryIDsByOwner(ctx, u.ID)
	if err != nil || len(ids) != 1 || ids[0] != g.ID {
		t.Fatalf("ids = %v, %v", ids, err)
	}
	if err := q.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"galleries", "photos", "gallery_visitors", "favorites"} {
		if c := count(t, tx, table); c != 0 {
			t.Errorf("%s = %d rows, want 0", table, c)
		}
	}
}

func TestUpdateGallerySettingsScopedToOwner(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	u := newUser(t, q, "s1")
	other := newUser(t, q, "s1other")
	g := newGallery(t, q, u.ID, "s1")
	hash := "h"
	_, err := q.UpdateGallerySettings(ctx, db.UpdateGallerySettingsParams{ID: g.ID, OwnerID: other.ID, SetPassword: true, PasswordHash: &hash, SetDownloads: true, Downloads: false})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("err = %v, want ErrNoRows", err)
	}
	got, err := q.UpdateGallerySettings(ctx, db.UpdateGallerySettingsParams{ID: g.ID, OwnerID: u.ID, SetPassword: true, PasswordHash: &hash, SetDownloads: true, Downloads: false})
	if err != nil || got.PasswordHash == nil || *got.PasswordHash != "h" || got.Downloads {
		t.Errorf("got = %+v, %v", got, err)
	}
}

func TestListOwnerPhotosIncludesMissing(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	g := newGallery(t, q, newUser(t, q, "o1").ID, "o1")
	ready := readyPhoto(t, q, g.ID, "a.jpg", "file-a")
	missing := readyPhoto(t, q, g.ID, "b.jpg", "file-b")
	newPhoto(t, q, g.ID, "c.jpg") // still uploading
	if err := q.MarkPhotoMissing(ctx, missing.ID); err != nil {
		t.Fatal(err)
	}
	got, err := q.ListOwnerPhotos(ctx, g.ID)
	if err != nil || len(got) != 2 || got[0].ID != ready.ID || got[1].ID != missing.ID {
		t.Errorf("got = %+v, %v", got, err)
	}
}

func TestDriveFileIDUnique(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	g := newGallery(t, q, newUser(t, q, "u1").ID, "u1")
	readyPhoto(t, q, g.ID, "a.jpg", "same")
	b := newPhoto(t, q, g.ID, "b.jpg")
	// A savepoint keeps the test transaction usable after the violation.
	sp, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Rollback(ctx)
	id := "same"
	_, err = db.New(sp).MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: b.ID, DriveFileID: &id})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" || pgErr.ConstraintName != "photos_drive_file_id_key" {
		t.Fatalf("err = %v, want unique violation on photos_drive_file_id_key", err)
	}
}
