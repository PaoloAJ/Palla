package gallery_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/media"
)

// jpegOf is n bytes that pass for a JPEG.
func jpegOf(n int) *bytes.Reader {
	b := make([]byte, n)
	copy(b, []byte{0xFF, 0xD8, 0xFF})
	return bytes.NewReader(b)
}

func used(t *testing.T, f *fixture, owner uuid.UUID) int64 {
	t.Helper()
	st, err := f.svc.Storage(context.Background(), owner)
	if err != nil {
		t.Fatal(err)
	}
	return st.Used
}

func TestRegisterWithinStorageLimit(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	ctx := context.Background()
	f.svc.StorageLimit = 1000
	in := validInput()
	register := func(copies int64) (db.Photo, error) {
		in.CopyBytes = copies
		p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, in, "https://palla.example")
		return p, err
	}

	p, err := register(600)
	if err != nil {
		t.Fatal(err)
	}
	// What was registered is held before any copy arrives, and a photo that
	// doesn't fit never opens a Drive upload.
	if _, err := register(401); !errors.Is(err, gallery.ErrStorageLimit) {
		t.Fatalf("over the limit: err = %v", err)
	}
	if n := len(sessions(f)); n != 1 {
		t.Errorf("%d Drive uploads opened, want 1", n)
	}
	if _, err := register(400); err != nil {
		t.Fatalf("exactly at the limit: %v", err)
	}
	if n := used(t, f, f.owner.ID); n != 1000 {
		t.Errorf("used = %d, want 1000", n)
	}
	// Full: even a browser that doesn't say its size is refused.
	if _, err := register(0); !errors.Is(err, gallery.ErrStorageLimit) {
		t.Errorf("full: err = %v", err)
	}
	// Deleting gives the space back.
	if err := f.svc.DeletePhoto(ctx, f.owner.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := register(600); err != nil {
		t.Errorf("after a delete: %v", err)
	}
	// No limit.
	f.svc.StorageLimit = 0
	if _, err := register(5000); err != nil {
		t.Errorf("no limit: %v", err)
	}

	for _, n := range []int64{-1, 4*gallery.MaxCopyBytes + 1} {
		if _, err := register(n); !errors.Is(err, gallery.ErrInvalid) {
			t.Errorf("copies of %d bytes: err = %v, want ErrInvalid", n, err)
		}
	}
}

func TestStorageIsPerPhotographer(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	f.svc.StorageLimit = 1000
	in := validInput()
	in.CopyBytes = 1000
	if _, _, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, in, ""); err != nil {
		t.Fatal(err)
	}
	if n := used(t, f, otherUser(t, f).ID); n != 0 {
		t.Errorf("someone else's used = %d, want 0", n)
	}
}

func TestUnlimitedEmails(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	ctx := context.Background()
	f.svc.StorageLimit = 1000
	in := validInput()
	in.CopyBytes = 1001
	register := func() error {
		_, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, in, "")
		return err
	}
	f.svc.UnlimitedEmails = []string{"someone-else@example.com"}
	if err := register(); !errors.Is(err, gallery.ErrStorageLimit) {
		t.Fatalf("not listed: err = %v", err)
	}
	// Google may give the address back in another case.
	u, err := f.q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: f.owner.GoogleSub, Email: "Owner@Example.com"})
	if err != nil || u.ID != f.owner.ID {
		t.Fatal(u, err)
	}
	f.svc.UnlimitedEmails = append(f.svc.UnlimitedEmails, "owner@example.com")
	if err := register(); err != nil {
		t.Errorf("listed: %v", err)
	}
	if st, err := f.svc.Storage(ctx, f.owner.ID); err != nil || st != (gallery.Storage{Used: 1001}) {
		t.Errorf("listed: storage = %+v, %v; want no limit", st, err)
	}
	if st, err := f.svc.Storage(ctx, otherUser(t, f).ID); err != nil || st.Limit != 1000 {
		t.Errorf("someone else: storage = %+v, %v", st, err)
	}
}

// What the browser said is not trusted: bigger copies count at their real size.
func TestPutSizeCountsRealBytes(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	ctx := context.Background()
	f.svc.StorageLimit = 1000
	in := validInput()
	in.CopyBytes = 100
	p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, in, "")
	if err != nil {
		t.Fatal(err)
	}
	put := func(size media.Size, n int) error {
		return f.svc.PutSize(ctx, f.owner.ID, p.ID, size, jpegOf(n))
	}
	for _, tc := range []struct {
		size  media.Size
		n     int
		full  bool
		total int64
	}{
		{media.Small, 60, false, 100}, // within what was registered
		{media.Tile, 60, false, 120},
		{media.Large, 881, true, 120},
		{media.Large, 880, false, 1000},
		{media.Large, 881, true, 1000},  // the old copy is not counted twice,
		{media.Large, 880, false, 1000}, // and sending it again is fine
	} {
		err := put(tc.size, tc.n)
		if tc.full != errors.Is(err, gallery.ErrStorageLimit) || !tc.full && err != nil {
			t.Errorf("%s of %d: err = %v, want refused = %v", tc.size, tc.n, err, tc.full)
		}
		if n := used(t, f, f.owner.ID); n != tc.total {
			t.Errorf("after %s of %d: used = %d, want %d", tc.size, tc.n, n, tc.total)
		}
	}
	// A refused copy leaves the one before it.
	if n, err := f.svc.Media.PhotoBytes(g.ID, p.ID); err != nil || n != 1000 {
		t.Errorf("on disk: %d, %v", n, err)
	}
}

// heldReader says when its upload is under way, then waits to be let go.
type heldReader struct {
	*bytes.Reader
	once    sync.Once
	started chan<- struct{}
	release <-chan struct{}
}

func (r *heldReader) Read(p []byte) (int, error) {
	r.once.Do(func() { r.started <- struct{}{}; <-r.release })
	return r.Reader.Read(p)
}

// Uploads finishing together must not each see the same free space.
func TestConcurrentCopiesShareTheLimit(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	ctx := context.Background()
	f.svc.StorageLimit = 1000
	started, release := make(chan struct{}), make(chan struct{})
	results := make(chan error)
	const photos = 5
	for range photos {
		p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			results <- f.svc.PutSize(ctx, f.owner.ID, p.ID, media.Small, &heldReader{Reader: jpegOf(400), started: started, release: release})
		}()
		<-started
	}
	close(release)
	stored := 0
	for range photos {
		switch err := <-results; {
		case err == nil:
			stored++
		case !errors.Is(err, gallery.ErrStorageLimit):
			t.Error(err)
		}
	}
	if n := used(t, f, f.owner.ID); stored != 2 || n != 800 {
		t.Errorf("%d copies of 400 stored, %d used; want 2 and 800", stored, n)
	}
}

func TestStorageByGallery(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	add := func(owner uuid.UUID, title string, copies ...int64) uuid.UUID {
		t.Helper()
		g, err := f.svc.Create(ctx, owner, title)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range copies {
			in := validInput()
			in.CopyBytes = n
			if _, _, err := f.svc.RegisterPhoto(ctx, owner, g.ID, in, ""); err != nil {
				t.Fatal(err)
			}
		}
		return g.ID
	}
	small := add(f.owner.ID, "Small", 300)
	add(f.owner.ID, "Empty")
	big := add(f.owner.ID, "Big", 200, 700)
	other := otherUser(t, f)
	if err := f.q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: other.ID, RefreshToken: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	add(other.ID, "Someone else's", 5000)

	got, err := f.svc.StorageByGallery(ctx, f.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []db.StorageByGalleryRow{{ID: big, Title: "Big", Used: 900}, {ID: small, Title: "Small", Used: 300}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
