package jobs_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/gallery"
	"palla/internal/gallery/gallerytest"
	"palla/internal/google"
	"palla/internal/jobs"
	"palla/internal/media"
)

var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 1}

type fixture struct {
	r     *jobs.Runner
	q     *db.Queries
	tx    pgx.Tx
	store *media.Store
	drive *gallerytest.FakeDrive
	owner db.User
	g     db.Gallery
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	q, tx := testdb.New(t)
	ctx := context.Background()
	owner, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "j-" + t.Name(), Email: "o@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: owner.ID, RefreshToken: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	g, err := q.CreateGallery(ctx, db.CreateGalleryParams{OwnerID: owner.ID, Slug: "abcdefghijkl", Title: "G", DriveFolderID: "folder"})
	if err != nil {
		t.Fatal(err)
	}
	store := &media.Store{Dir: t.TempDir()}
	drive := &gallerytest.FakeDrive{}
	svc := &gallery.Service{Q: q, Tokens: &gallerytest.FakeTokens{Token: "tok"}, Drive: drive, Media: store}
	now := time.Now()
	return &fixture{r: &jobs.Runner{Q: q, Media: store, Galleries: svc, Now: func() time.Time { return now }},
		q: q, tx: tx, store: store, drive: drive, owner: owner, g: g, now: now}
}

// photo adds a photo with a media copy, created age ago.
func (f *fixture) photo(t *testing.T, status string, age time.Duration) db.Photo {
	t.Helper()
	ctx := context.Background()
	p, err := f.q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: f.g.ID, Filename: "a.jpg", Mime: "image/jpeg", Bytes: 1, Width: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if status != "uploading" {
		fid := "file-" + p.ID.String()
		if p, err = f.q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &fid}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.tx.Exec(ctx, "UPDATE photos SET created_at = $2 WHERE id = $1", p.ID, f.now.Add(-age)); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Write(f.g.ID, p.ID, media.Small, bytes.NewReader(jpeg)); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *fixture) photoRow(t *testing.T, id uuid.UUID) bool {
	t.Helper()
	ok, err := f.q.PhotoExists(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	return err == nil
}

func TestCleanupAbandonedUploads(t *testing.T) {
	f := newFixture(t)
	old := f.photo(t, "uploading", 25*time.Hour)
	recent := f.photo(t, "uploading", 23*time.Hour)
	ready := f.photo(t, "ready", 30*24*time.Hour)

	rep := f.r.RunOnce(context.Background())
	if rep.Abandoned != 1 {
		t.Errorf("Abandoned = %d", rep.Abandoned)
	}
	if f.photoRow(t, old.ID) || exists(t, filepath.Dir(f.store.Path(f.g.ID, old.ID, media.Small))) {
		t.Error("abandoned upload or its media survived")
	}
	for _, p := range []db.Photo{recent, ready} {
		if !f.photoRow(t, p.ID) || !exists(t, f.store.Path(f.g.ID, p.ID, media.Small)) {
			t.Errorf("live photo %s was removed", p.ID)
		}
	}
}

func TestPruneSessions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for id, exp := range map[string]time.Time{"dead": time.Now().Add(-time.Minute), "live": time.Now().Add(time.Hour)} {
		if err := f.q.CreateSession(ctx, db.CreateSessionParams{ID: id, UserID: f.owner.ID, ExpiresAt: exp}); err != nil {
			t.Fatal(err)
		}
	}
	if rep := f.r.RunOnce(ctx); rep.Sessions != 1 {
		t.Errorf("Sessions = %d", rep.Sessions)
	}
	if _, err := f.q.GetSessionUser(ctx, "live"); err != nil {
		t.Errorf("live session: %v", err)
	}
	var n int
	if err := f.tx.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE id = 'dead'").Scan(&n); err != nil || n != 0 {
		t.Errorf("dead session count = %d, %v", n, err)
	}
}

func TestSweepOrphans(t *testing.T) {
	f := newFixture(t)
	live := f.photo(t, "ready", time.Hour)
	old := f.now.Add(-3 * time.Hour)
	mk := func(parts ...string) string {
		p := filepath.Join(append([]string{f.store.Dir}, parts...)...)
		if err := os.MkdirAll(p, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "s.jpg"), jpeg, 0o640); err != nil {
			t.Fatal(err)
		}
		return p
	}
	age := func(p string, when time.Time) {
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	orphanGallery := mk(uuid.NewString(), uuid.NewString())
	orphanGalleryTop := filepath.Dir(orphanGallery)
	orphanPhoto := mk(f.g.ID.String(), uuid.NewString())
	recentOrphan := mk(f.g.ID.String(), uuid.NewString())
	nonUUID := mk("not-a-uuid", uuid.NewString())
	nonUUIDInLive := mk(f.g.ID.String(), "scratch")
	rootFile := filepath.Join(f.store.Dir, "notes.txt")
	if err := os.WriteFile(rootFile, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	victim := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(victim, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	// The target and its UUID-named subdirectories are old and look like
	// orphans, so only not following the link keeps them.
	outsideSub := filepath.Join(outside, uuid.NewString(), uuid.NewString())
	if err := os.MkdirAll(outsideSub, 0o750); err != nil {
		t.Fatal(err)
	}
	linkName := filepath.Join(f.store.Dir, uuid.NewString())
	if err := os.Symlink(outside, linkName); err != nil {
		t.Fatal(err)
	}
	linkInLive := filepath.Join(f.store.Dir, f.g.ID.String(), uuid.NewString())
	if err := os.Symlink(outside, linkInLive); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{orphanGallery, orphanGalleryTop, orphanPhoto, nonUUID, nonUUIDInLive,
		filepath.Dir(nonUUID)} {
		age(p, old)
	}
	// Live directories are old too: only the row check protects them.
	age(filepath.Join(f.store.Dir, f.g.ID.String()), old)
	age(filepath.Dir(f.store.Path(f.g.ID, live.ID, media.Small)), old)
	age(outsideSub, old)
	age(filepath.Dir(outsideSub), old)
	age(outside, old)
	age(recentOrphan, f.now.Add(-10*time.Minute))

	rep := f.r.RunOnce(context.Background())
	if rep.Orphans != 2 {
		t.Errorf("Orphans = %d, want 2", rep.Orphans)
	}
	for _, p := range []string{orphanGalleryTop, orphanPhoto} {
		if exists(t, p) {
			t.Errorf("%s survived", p)
		}
	}
	for _, p := range []string{recentOrphan, nonUUID, outsideSub, nonUUIDInLive, rootFile, linkName, linkInLive, victim,
		f.store.Path(f.g.ID, live.ID, media.Small)} {
		if !exists(t, p) {
			t.Errorf("%s was removed", p)
		}
	}
}

func TestRunnerSurvivesErrors(t *testing.T) {
	f := newFixture(t)
	old := f.photo(t, "uploading", 25*time.Hour)
	// A media root that can't be read fails the sweep only.
	f.r.Media = &media.Store{Dir: filepath.Join(f.store.Dir, "gone")}
	ctx := context.Background()
	if err := f.q.CreateSession(ctx, db.CreateSessionParams{ID: "dead", UserID: f.owner.ID, ExpiresAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	missing := f.photo(t, "ready", time.Hour)
	if err := f.q.MarkPhotoMissing(ctx, missing.ID); err != nil {
		t.Fatal(err)
	}
	f.drive.Files = map[string]google.FileInfo{*missing.DriveFileID: {ID: *missing.DriveFileID}}

	rep := f.r.RunOnce(ctx)
	if rep.Abandoned != 1 || rep.Sessions != 1 || rep.Orphans != 0 || rep.Restored != 1 {
		t.Errorf("report = %+v", rep)
	}
	if f.photoRow(t, old.ID) {
		t.Error("abandoned upload survived")
	}
}

func TestRunStopsWithContext(t *testing.T) {
	f := newFixture(t)
	f.r.FirstDelay = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.r.Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestRunnerSurvivesQueryFailure(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	old := f.photo(t, "uploading", 25*time.Hour)
	// A closed pool makes every query fail; the sweep and rechecks then
	// error, and the run still completes and reports.
	pool, err := db.Open(ctx, testdb.URL())
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
	f.r.Q = db.New(pool)
	f.r.Galleries = &gallery.Service{Q: f.r.Q, Tokens: &gallerytest.FakeTokens{Token: "tok"}, Drive: f.drive, Media: f.store}
	rep := f.r.RunOnce(ctx)
	if rep != (jobs.Report{}) {
		t.Errorf("report = %+v", rep)
	}
	if !f.photoRow(t, old.ID) {
		t.Error("photo removed despite failed query")
	}
	// The filesystem still works: with a healthy query handle the same run
	// does its work.
	f.r.Q = f.q
	f.r.Galleries.Q = f.q
	if rep := f.r.RunOnce(ctx); rep.Abandoned != 1 {
		t.Errorf("recovered report = %+v", rep)
	}
}

// Photos from before Palla kept track are measured once.
func TestMeasuresOldPhotos(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	old, recent := f.photo(t, "ready", 0), f.photo(t, "ready", 0)
	if err := f.store.Write(f.g.ID, old.ID, media.Large, bytes.NewReader(append(jpeg, 1, 2, 3))); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tx.Exec(ctx, "UPDATE photos SET copy_bytes = CASE WHEN id = $1 THEN NULL ELSE 40 END", old.ID); err != nil {
		t.Fatal(err)
	}
	if rep := f.r.RunOnce(ctx); rep.Measured != 1 {
		t.Errorf("measured = %d, want 1", rep.Measured)
	}
	for _, tc := range []struct {
		id   uuid.UUID
		want int64
	}{{old.ID, 13}, {recent.ID, 40}} {
		var got int64
		if err := f.tx.QueryRow(ctx, "SELECT copy_bytes FROM photos WHERE id = $1", tc.id).Scan(&got); err != nil || got != tc.want {
			t.Errorf("copy_bytes = %d, %v; want %d", got, err, tc.want)
		}
	}
	if rep := f.r.RunOnce(ctx); rep.Measured != 0 {
		t.Errorf("measured again: %d", rep.Measured)
	}
}
