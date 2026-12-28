package clientpage

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
)

type fakeGalleries struct {
	view gallery.PublicView
	err  error
	slug string
	gate gallery.Gate
	// visitors maps a visitor ID to its email; favorites to its photo IDs.
	visitors  map[uuid.UUID]string
	favorites map[uuid.UUID][]uuid.UUID
	favErr    error
}

func (f *fakeGalleries) PublicGallery(_ context.Context, slug string, _ time.Time, gate gallery.Gate) (gallery.PublicView, error) {
	f.slug = slug
	f.gate = gate
	return f.view, f.err
}

func (f *fakeGalleries) Visitor(_ context.Context, galleryID, visitorID uuid.UUID) (db.GalleryVisitor, error) {
	email, ok := f.visitors[visitorID]
	if !ok {
		return db.GalleryVisitor{}, gallery.ErrNotFound
	}
	return db.GalleryVisitor{ID: visitorID, GalleryID: galleryID, Email: email}, nil
}

func (f *fakeGalleries) VisitorFavorites(_ context.Context, visitorID uuid.UUID) ([]uuid.UUID, error) {
	return f.favorites[visitorID], f.favErr
}

var built = Assets{
	Script:  "/assets/gallery-2.js",
	Styles:  []string{"/assets/gallery-2.css"},
	Preload: []string{"/assets/instrument-serif-latin-400-italic-AAA.woff2"},
}

func photo(n, w, h int) db.Photo {
	return db.Photo{ID: uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", n)), Width: int32(w), Height: int32(h), Status: "ready"}
}

func secretGallery(title string) db.Gallery {
	hash := "secret-hash-value"
	return db.Gallery{Slug: "abcdefghjkmn", Title: title, DriveFolderID: "drive-folder-secret", PasswordHash: &hash}
}

func openView(title string, photos ...db.Photo) gallery.PublicView {
	g := secretGallery(title)
	g.PasswordHash = nil
	v := gallery.PublicView{Gallery: g, OwnerName: "Ana Reyes", Photos: photos}
	if len(photos) > 0 {
		v.CoverID = &photos[0].ID
	}
	return v
}

func newPages(t *testing.T, f *fakeGalleries, assets Assets) *Pages {
	t.Helper()
	p, err := New(f, assets, "https://palla.example", func() time.Time { return time.Unix(0, 0) })
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func serve(t *testing.T, f *fakeGalleries, assets Assets, method string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	newPages(t, f, assets).Gallery(rec, httptest.NewRequest(method, "/g/abcdefghjkmn", nil), "abcdefghjkmn", Viewer{})
	return rec
}

func get(t *testing.T, f *fakeGalleries) (*httptest.ResponseRecorder, string) {
	t.Helper()
	rec := serve(t, f, built, http.MethodGet)
	return rec, rec.Body.String()
}

func checkCommon(t *testing.T, rec *httptest.ResponseRecorder, status int, cache string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d", rec.Code, status)
	}
	for k, want := range map[string]string{
		"Content-Type":    "text/html; charset=utf-8",
		"X-Robots-Tag":    "noindex",
		"Referrer-Policy": "same-origin",
		"Cache-Control":   cache,
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	body := rec.Body.String()
	mustContain(t, body,
		`<html lang="en" data-theme="light">`,
		`<meta name="robots" content="noindex">`,
		`<link rel="preload" href="/assets/instrument-serif-latin-400-italic-AAA.woff2" as="font" type="font/woff2" crossorigin>`,
		`<link rel="stylesheet" href="/assets/gallery-2.css">`,
		`<script type="module" src="/assets/gallery-2.js"></script>`,
	)
	mustNotContain(t, body, "secret-hash-value", "drive-folder-secret", "/@vite/client")
}

func mustContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(body, s) {
			t.Errorf("body missing %q\n%s", s, body)
		}
	}
}

func mustNotContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if strings.Contains(body, s) {
			t.Errorf("body contains %q", s)
		}
	}
}

func TestHeadOrder(t *testing.T) {
	_, body := get(t, &fakeGalleries{view: openView("Wedding", photo(1, 3000, 2000))})
	order := []string{
		`<meta charset="utf-8">`,
		`<meta name="viewport"`,
		`<script>try{document.documentElement.dataset.theme=localStorage.getItem('palla.theme')==='dark'?'dark':'light'}catch(e){}</script>`,
		`<script>try{var v=(document.cookie.match(/(?:^|; )palla_view=(reel|grid)/)||[])[1];if(v==='reel'||(!v&&innerWidth<640))document.documentElement.dataset.view='reel'}catch(e){if(innerWidth<640)document.documentElement.dataset.view='reel'}</script>`,
		`<link rel="preload"`,
		`<link rel="stylesheet"`,
		`<script type="module" src=`,
		`</head>`,
	}
	at := 0
	for _, s := range order {
		i := strings.Index(body[at:], s)
		if i < 0 {
			t.Fatalf("%q missing or out of order\n%s", s, body)
		}
		at += i + len(s)
	}
}

func TestOpenGallery(t *testing.T) {
	var photos []db.Photo
	for i := 1; i <= 10; i++ {
		photos = append(photos, photo(i, 3000, 2000))
	}
	f := &fakeGalleries{view: openView("Wedding", photos...)}
	rec, body := get(t, f)
	checkCommon(t, rec, http.StatusOK, "private, no-cache")
	if f.slug != "abcdefghjkmn" {
		t.Errorf("slug = %q", f.slug)
	}
	mustContain(t, body,
		"<title>Wedding</title>",
		"<h1>Wedding</h1>",
		"10 photos",
		`<div id="controls"><button type="button" class="fav-filter" aria-pressed="false" hidden><span>0</span><span class="fav-word"> favorites</span></button></div>`,
		`<ul class="grid" id="photos">`,
		`<li class="grid-end" aria-hidden="true"></li></ul>`,
		`<p class="meta">10 photos by Ana Reyes</p>`,
		`<meta property="og:title" content="Wedding">`,
		`<meta property="og:type" content="website">`,
		`<meta property="og:image" content="https://palla.example/img/00000000-0000-0000-0000-000000000001/m">`,
		`alt="Photo 3 of 10"`,
	)
	mustNotContain(t, body, "No photos yet.")

	id1 := "00000000-0000-0000-0000-000000000001"
	first := `<li style="--r:1.5000"><a href="/img/` + id1 + `/l" data-photo="` + id1 + `" data-index="0">` +
		`<img src="/img/` + id1 + `/s" srcset="/img/` + id1 + `/s 400w, /img/` + id1 + `/t 800w, /img/` + id1 + `/m 1600w" ` +
		`sizes="(min-width: 640px) 450px, 100vw" data-sizes="(min-width: 640px) 450px, 180px" width="3000" height="2000" alt="Photo 1 of 10" decoding="async" ` +
		`loading="eager" fetchpriority="high"></a>` +
		`<button type="button" class="heart" data-photo="` + id1 + `" aria-pressed="false" aria-label="Favorite photo 1" hidden></button></li>`
	mustContain(t, body, first)
	mustNotContain(t, body, `data-visitor`, `aria-pressed="true"`)
	mustContain(t, body, `<main data-slug="abcdefghjkmn">`, "Ana Reyes will see which photos you picked.")

	// Tiles appear in order, priority hints on the first two, eager through the
	// 8th. Eager tiles assume the phone reel below 640px, so the first photos
	// aren't fetched at grid size and then again at full width; lazy tiles
	// start from the grid sizes.
	tiles := strings.Split(body, "<li style=")[1:]
	if len(tiles) != 10 {
		t.Fatalf("tiles = %d, want 10", len(tiles))
	}
	for i, tile := range tiles {
		n := i + 1
		id := fmt.Sprintf("00000000-0000-0000-0000-%012d", n)
		if !strings.Contains(tile, fmt.Sprintf(`data-photo="%s" data-index="%d"`, id, i)) {
			t.Errorf("tile %d: %s", n, tile)
		}
		if got := strings.Contains(tile, `fetchpriority="high"`); got != (n <= 2) {
			t.Errorf("tile %d fetchpriority = %v", n, got)
		}
		wantLoading, wantSizes := `loading="eager"`, `sizes="(min-width: 640px) 450px, 100vw"`
		if n > 8 {
			wantLoading, wantSizes = `loading="lazy"`, `sizes="(min-width: 640px) 450px, 180px"`
		}
		if !strings.Contains(tile, wantSizes+` data-sizes="(min-width: 640px) 450px, 180px"`) {
			t.Errorf("tile %d: want %s in %s", n, wantSizes, tile)
		}
		if !strings.Contains(tile, wantLoading) {
			t.Errorf("tile %d: want %s in %s", n, wantLoading, tile)
		}
	}
}

func TestJoinDialogWithoutOwner(t *testing.T) {
	f := &fakeGalleries{view: openView("Wedding", photo(1, 3000, 2000))}
	f.view.OwnerName = ""
	_, body := get(t, f)
	mustContain(t, body, "The photographer will see which photos you picked.")
}

func TestOnePhotoAndNoOwner(t *testing.T) {
	v := openView("Wedding", photo(1, 3000, 2000))
	v.OwnerName = ""
	_, body := get(t, &fakeGalleries{view: v})
	mustContain(t, body, "1 photo<")
	mustNotContain(t, body, "1 photos", " by ")
}

func TestExtremeRatios(t *testing.T) {
	_, body := get(t, &fakeGalleries{view: openView("Wide", photo(1, 6000, 600), photo(2, 600, 6000))})
	mustContain(t, body,
		`<li style="--r:10.0000">`, `sizes="(min-width: 640px) 3000px, 100vw" data-sizes="(min-width: 640px) 3000px, 1200px"`,
		`<li style="--r:0.1000">`, `sizes="(min-width: 640px) 30px, 100vw" data-sizes="(min-width: 640px) 30px, 12px"`,
	)
}

// The widths in srcset are the copies' real ones: a portrait's are narrower
// than its long edge, and a small photo's copies are all its own size.
func TestSrcsetUsesRealWidths(t *testing.T) {
	_, body := get(t, &fakeGalleries{view: openView("Mixed", photo(1, 4000, 6000), photo(2, 600, 500), photo(3, 0, 0))})
	id := func(n int) string { return fmt.Sprintf("/img/00000000-0000-0000-0000-%012d", n) }
	mustContain(t, body,
		`srcset="`+id(1)+`/s 267w, `+id(1)+`/t 533w, `+id(1)+`/m 1067w"`,
		`srcset="`+id(2)+`/s 400w, `+id(2)+`/m 600w"`,
		`srcset="`+id(3)+`/s 400w, `+id(3)+`/t 800w, `+id(3)+`/m 1600w"`,
	)
}

func TestEmptyGallery(t *testing.T) {
	rec, body := get(t, &fakeGalleries{view: openView("Just made")})
	checkCommon(t, rec, http.StatusOK, "private, no-cache")
	mustContain(t, body, "<h1>Just made</h1>", "No photos yet.", "0 photos", `<meta property="og:title" content="Just made">`)
	mustNotContain(t, body, "og:image", "<li style=")
}

func TestTitleIsEscaped(t *testing.T) {
	_, body := get(t, &fakeGalleries{view: openView(`<b>Smith</b> & "Q" 🎞`, photo(1, 3000, 2000))})
	esc := `&lt;b&gt;Smith&lt;/b&gt; &amp; &#34;Q&#34; 🎞`
	mustContain(t, body,
		"<title>"+esc+"</title>",
		"<h1>"+esc+"</h1>",
		`<meta property="og:title" content="`+esc+`">`,
	)
	mustNotContain(t, body, "<b>Smith")
}

func TestLockedGallery(t *testing.T) {
	rec, body := get(t, &fakeGalleries{view: gallery.PublicView{Gallery: secretGallery("Wedding"), OwnerName: "Ana Reyes"}, err: gallery.ErrLocked})
	checkCommon(t, rec, http.StatusOK, "no-store")
	mustContain(t, body,
		"<title>Wedding</title>",
		"<h1>Wedding</h1>",
		"This gallery is protected.",
		`method="post" action="/g/abcdefghjkmn/unlock"`,
		">Password</label>",
		`type="password" name="password" autocomplete="current-password"`,
		">View gallery</button>",
	)
	mustNotContain(t, body, "og:", "/img/", `role="alert"`)
}

func TestGalleryPassesViewerGate(t *testing.T) {
	f := &fakeGalleries{view: openView("Wedding")}
	var asked bool
	v := Viewer{Gate: func(db.Gallery) bool { asked = true; return true }}
	newPages(t, f, built).Gallery(httptest.NewRecorder(), httptest.NewRequest("GET", "/g/abcdefghjkmn", nil), "abcdefghjkmn", v)
	if f.gate == nil || !f.gate(db.Gallery{}) || !asked {
		t.Error("Gallery did not pass the viewer's gate to PublicGallery")
	}
}

func TestLockedWithMessage(t *testing.T) {
	p := newPages(t, &fakeGalleries{}, built)
	for _, tc := range []struct {
		status  int
		message string
	}{
		{http.StatusUnauthorized, "That password isn't right."},
		{http.StatusTooManyRequests, "Too many attempts. Try again in a minute."},
	} {
		rec := httptest.NewRecorder()
		p.Locked(rec, httptest.NewRequest("POST", "/g/abcdefghjkmn/unlock", nil), "abcdefghjkmn", "<b>Wedding", tc.status, tc.message)
		checkCommon(t, rec, tc.status, "no-store")
		body := rec.Body.String()
		mustContain(t, body,
			"<title>&lt;b&gt;Wedding</title>",
			"<h1>&lt;b&gt;Wedding</h1>",
			"This gallery is protected.",
			`method="post" action="/g/abcdefghjkmn/unlock"`,
			`<p class="error" role="alert">`+template.HTMLEscapeString(tc.message)+`</p>`,
		)
		mustNotContain(t, body, "og:", "/img/")
	}
}

func TestRefusalPages(t *testing.T) {
	p := newPages(t, &fakeGalleries{}, built)
	rec := httptest.NewRecorder()
	p.NotFound(rec, httptest.NewRequest("POST", "/g/abcdefghjkmn/unlock", nil))
	checkCommon(t, rec, http.StatusNotFound, "no-store")
	mustContain(t, rec.Body.String(), "<h1>Gallery not found</h1>")
	mustNotContain(t, rec.Body.String(), "Back to the gallery")
}

func TestMessagePage(t *testing.T) {
	p := newPages(t, &fakeGalleries{}, built)
	rec := httptest.NewRecorder()
	p.Message(rec, httptest.NewRequest("GET", "/dl/photo/x", nil), http.StatusForbidden, "abcdefghjkmn", "Ana & Ben", "Downloads are turned off for this gallery.")
	checkCommon(t, rec, http.StatusForbidden, "no-store")
	mustContain(t, rec.Body.String(), "<title>Ana &amp; Ben</title>", "<h1>Ana &amp; Ben</h1>", "<p>Downloads are turned off for this gallery.</p>",
		`<a href="/g/abcdefghjkmn">Back to the gallery</a>`)

	// A refusal that belongs to no known gallery has nowhere to go back to.
	rec = httptest.NewRecorder()
	p.Message(rec, httptest.NewRequest("GET", "/dl/photo/x", nil), http.StatusNotFound, "", "Photo not found", "This photo is no longer available.")
	checkCommon(t, rec, http.StatusNotFound, "no-store")
	mustNotContain(t, rec.Body.String(), "Back to the gallery", `href="/g/`)
}

func TestDownloadAllLink(t *testing.T) {
	link := `<a class="download-all" href="/dl/gallery/abcdefghjkmn.zip">Download all</a>`
	grid := `<ul class="grid" id="photos" data-downloads="true">`
	owner := uuid.MustParse("00000000-0000-0000-0000-0000000000aa")

	view := openView("Wedding", photo(1, 4, 3))
	view.Gallery.OwnerID = owner
	view.Gallery.Downloads = true
	mustContain(t, serveAs(t, &fakeGalleries{view: view}, Viewer{}).Body.String(), link, grid)

	view.Gallery.Downloads = false
	body := serveAs(t, &fakeGalleries{view: view}, Viewer{}).Body.String()
	mustNotContain(t, body, "Download", "data-downloads")
	mustContain(t, body, `<ul class="grid" id="photos">`)
	mustNotContain(t, serveAs(t, &fakeGalleries{view: view}, Viewer{UserID: uuid.New()}).Body.String(), "Download")

	// The owner may always download, so the owner always gets the link.
	mustContain(t, serveAs(t, &fakeGalleries{view: view}, Viewer{UserID: owner}).Body.String(), link, grid)
}

func TestGalleryNotFound(t *testing.T) {
	rec, body := get(t, &fakeGalleries{err: gallery.ErrNotFound})
	checkCommon(t, rec, http.StatusNotFound, "no-store")
	mustContain(t, body,
		"<title>Gallery not found</title>",
		"<h1>Gallery not found</h1>",
		"This link doesn't match a gallery. Check the address, or ask your photographer for a new link.",
	)
	mustNotContain(t, body, "og:")
}

func TestLookupFailure(t *testing.T) {
	rec, body := get(t, &fakeGalleries{err: fmt.Errorf("db down")})
	if rec.Code != http.StatusInternalServerError || body != "Something went wrong." {
		t.Errorf("got %d %q, want 500 Something went wrong.", rec.Code, body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func TestHead(t *testing.T) {
	for _, tc := range []struct {
		f      *fakeGalleries
		status int
	}{
		{&fakeGalleries{view: openView("Wedding", photo(1, 3000, 2000))}, http.StatusOK},
		{&fakeGalleries{err: gallery.ErrNotFound}, http.StatusNotFound},
	} {
		rec := serve(t, tc.f, built, http.MethodHead)
		if rec.Code != tc.status || rec.Body.Len() != 0 {
			t.Errorf("HEAD: %d with %d body bytes, want %d and none", rec.Code, rec.Body.Len(), tc.status)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("HEAD Content-Type = %q", ct)
		}
	}
}

func TestDevAssets(t *testing.T) {
	rec := serve(t, &fakeGalleries{view: openView("Wedding")}, Assets{Dev: true}, http.MethodGet)
	body := rec.Body.String()
	mustContain(t, body,
		`<script type="module" src="/@vite/client"></script>`,
		`<script type="module" src="/src/client/main.ts"></script>`,
	)
	mustNotContain(t, body, `rel="preload"`, `rel="stylesheet"`)
}

var visitorID = uuid.MustParse("11111111-1111-1111-1111-111111111111")

// visitorViewer reports id as the visitor for any gallery, as httpapi does
// once the cookie and the row have checked out.
func visitorViewer(id uuid.UUID, asked *uuid.UUID) Viewer {
	return Viewer{VisitorID: func(galleryID uuid.UUID) (uuid.UUID, bool) {
		if asked != nil {
			*asked = galleryID
		}
		return id, true
	}}
}

func serveAs(t *testing.T, f *fakeGalleries, v Viewer) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	newPages(t, f, built).Gallery(rec, httptest.NewRequest("GET", "/g/abcdefghjkmn", nil), "abcdefghjkmn", v)
	return rec
}

func TestGalleryVisitorFavorites(t *testing.T) {
	view := openView("Wedding", photo(1, 3000, 2000), photo(2, 3000, 2000), photo(3, 3000, 2000))
	view.Gallery.ID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	f := &fakeGalleries{
		view:      view,
		visitors:  map[uuid.UUID]string{visitorID: "ana@example.com"},
		favorites: map[uuid.UUID][]uuid.UUID{visitorID: {photo(1, 0, 0).ID, photo(3, 0, 0).ID}},
	}
	var asked uuid.UUID
	rec := serveAs(t, f, visitorViewer(visitorID, &asked))
	checkCommon(t, rec, http.StatusOK, "private, no-cache")
	if asked != view.Gallery.ID {
		t.Errorf("VisitorID asked for gallery %v, want %v", asked, view.Gallery.ID)
	}
	heart := func(n int, pressed bool) string {
		return fmt.Sprintf(`<button type="button" class="heart" data-photo="00000000-0000-0000-0000-%012d" aria-pressed="%v" aria-label="Favorite photo %d" hidden></button>`, n, pressed, n)
	}
	body := rec.Body.String()
	mustContain(t, body, heart(1, true), heart(2, false), heart(3, true),
		`<main data-slug="abcdefghjkmn" data-visitor="true">`,
		`<div id="controls"><button type="button" class="fav-filter" aria-pressed="false" hidden><span>2</span><span class="fav-word"> favorites</span></button></div>`,
		`<dialog class="join" aria-labelledby="join-title" aria-describedby="join-note">`,
		`<h2 id="join-title" class="visually-hidden">Save favorites</h2>`,
		`<p id="join-note">Enter your email to save favorites.`, `Your email`,
		`Enter your email to save favorites. Ana Reyes will see which photos you picked.`,
		`Enter a valid email address.`, `>Save</button>`, `>Cancel</button>`)
}

func TestGalleryPageData(t *testing.T) {
	view := openView("Wedding", photo(1, 3000, 2000), photo(2, 3000, 2000))
	f := &fakeGalleries{
		view:      view,
		visitors:  map[uuid.UUID]string{visitorID: "ana@example.com"},
		favorites: map[uuid.UUID][]uuid.UUID{visitorID: {photo(2, 0, 0).ID}},
	}
	p := newPages(t, f, built)
	data, err := p.galleryData(context.Background(), httptest.NewRequest("GET", "/g/x", nil), view, visitorViewer(visitorID, nil))
	if err != nil {
		t.Fatal(err)
	}
	if data.VisitorEmail != "ana@example.com" || data.FavoriteCount != 1 || len(data.Favorites) != 1 ||
		!data.Favorites["00000000-0000-0000-0000-000000000002"] {
		t.Errorf("visitor data = %q %d %v", data.VisitorEmail, data.FavoriteCount, data.Favorites)
	}

	data, err = p.galleryData(context.Background(), httptest.NewRequest("GET", "/g/x", nil), view, Viewer{})
	if err != nil {
		t.Fatal(err)
	}
	if data.VisitorEmail != "" || data.FavoriteCount != 0 || len(data.Favorites) != 0 {
		t.Errorf("no visitor data = %q %d %v", data.VisitorEmail, data.FavoriteCount, data.Favorites)
	}
}

func TestGalleryVisitorGone(t *testing.T) {
	// The row vanished between the cookie check and the page load.
	f := &fakeGalleries{view: openView("Wedding", photo(1, 3000, 2000))}
	rec := serveAs(t, f, visitorViewer(visitorID, nil))
	checkCommon(t, rec, http.StatusOK, "private, no-cache")
	mustNotContain(t, rec.Body.String(), `data-visitor`, `aria-pressed="true"`)
}

func TestGalleryNoVisitor(t *testing.T) {
	f := &fakeGalleries{
		view:      openView("Wedding", photo(1, 3000, 2000)),
		visitors:  map[uuid.UUID]string{visitorID: "ana@example.com"},
		favorites: map[uuid.UUID][]uuid.UUID{visitorID: {photo(1, 0, 0).ID}},
	}
	v := Viewer{VisitorID: func(uuid.UUID) (uuid.UUID, bool) { return uuid.Nil, false }}
	body := serveAs(t, f, v).Body.String()
	mustContain(t, body, `aria-pressed="false" aria-label="Favorite photo 1" hidden></button>`, "1 photo by Ana Reyes</p>")
	mustNotContain(t, body, `data-visitor`, `aria-pressed="true"`)
}

func TestGalleryFavoritesError(t *testing.T) {
	f := &fakeGalleries{
		view:     openView("Wedding", photo(1, 3000, 2000)),
		visitors: map[uuid.UUID]string{visitorID: "ana@example.com"},
		favErr:   fmt.Errorf("db down"),
	}
	rec := serveAs(t, f, visitorViewer(visitorID, nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

// A page with no script and no styles would look broken to every visitor, so
// a missing build must fail at startup rather than render silently.
func TestNewRefusesEmptyAssets(t *testing.T) {
	if _, err := New(&fakeGalleries{}, Assets{}, "https://palla.example", time.Now); err == nil {
		t.Error("New with empty Assets: err = nil, want an error")
	}
}

// A template that fails part way must not send half a page.
func TestTemplateErrorIsA500(t *testing.T) {
	p := newPages(t, &fakeGalleries{view: openView("Wedding", photo(1, 3000, 2000))}, built)
	p.tmpl["gallery"] = template.Must(template.New("broken").Parse(`{{define "layout"}}<html>{{.NoSuchField}}{{end}}`))
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := httptest.NewRecorder()
		p.Gallery(rec, httptest.NewRequest(method, "/g/abcdefghjkmn", nil), "abcdefghjkmn", Viewer{})
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s: status = %d, want 500", method, rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", method, cc)
		}
		if strings.Contains(rec.Body.String(), "<html>") {
			t.Errorf("%s: partial page sent: %q", method, rec.Body)
		}
	}
}

func TestFavFilterIsInControlsNotHeading(t *testing.T) {
	_, body := get(t, &fakeGalleries{view: openView("Wedding", photo(1, 3000, 2000))})
	heading := body[strings.Index(body, `<div class="heading">`):]
	heading = heading[:strings.Index(heading, "</div>")]
	mustNotContain(t, heading, "fav-filter")
	controls := body[strings.Index(body, `<div id="controls">`):]
	controls = controls[:strings.Index(controls, "</div>")]
	mustContain(t, controls, `class="fav-filter"`)
}

func TestEagerSizesFollowViewCookie(t *testing.T) {
	var photos []db.Photo
	for i := 1; i <= 10; i++ {
		photos = append(photos, photo(i, 3000, 2000))
	}
	render := func(cookie string) string {
		f := &fakeGalleries{view: openView("Wedding", photos...)}
		req := httptest.NewRequest("GET", "/g/abcdefghjkmn", nil)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		rec := httptest.NewRecorder()
		newPages(t, f, built).Gallery(rec, req, "abcdefghjkmn", Viewer{})
		return rec.Body.String()
	}
	const grid = `(min-width: 640px) 450px, 180px`
	const today = `(min-width: 640px) 450px, 100vw`
	sizesOf := func(body string) []string {
		var out []string
		for _, part := range strings.Split(body, "<img ")[1:] {
			i := strings.Index(part, ` sizes="`) + len(` sizes="`)
			out = append(out, part[i:i+strings.Index(part[i:], `"`)])
		}
		return out
	}
	check := func(name, cookie string, eager string, dataView bool) {
		t.Run(name, func(t *testing.T) {
			body := render(cookie)
			if got := strings.Contains(body, `<html lang="en" data-theme="light" data-view="reel">`); got != dataView {
				t.Errorf("data-view on html = %v, want %v", got, dataView)
			}
			sizes := sizesOf(body)
			if len(sizes) != 10 {
				t.Fatalf("%d tiles", len(sizes))
			}
			for i, s := range sizes {
				want := grid
				if i < eagerTiles {
					want = eager
				}
				if s != want {
					t.Errorf("tile %d sizes = %q, want %q", i, s, want)
				}
			}
			if n := strings.Count(body, `data-sizes="`+grid+`"`); n != 10 {
				t.Errorf("data-sizes grid on %d tiles, want 10", n)
			}
		})
	}
	check("reel", "palla_view=reel", "100vw", true)
	check("grid", "palla_view=grid", grid, false)
	check("none", "", today, false)
	check("bogus", "palla_view=bogus", today, false)
	check("other cookies", "a=b; palla_view=reel; c=d", "100vw", true)
}

func TestPrivacyPage(t *testing.T) {
	p, err := New(&fakeGalleries{}, built, "https://palla.example", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	get := func() string {
		w := httptest.NewRecorder()
		p.Privacy(w, httptest.NewRequest("GET", "/privacy", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		return w.Body.String()
	}
	if body := get(); strings.Contains(body, "mailto:") || strings.Contains(body, "address below") {
		t.Error("a contact is mentioned though none is set")
	}
	p.Contact = "hello@palla.example"
	body := get()
	for _, want := range []string{"Limited Use requirements", "<strong>Palla can only see and manage the files and folders it creates there.</strong>", `<a class="wordmark" href="/">Palla</a>`, `href="mailto:hello@palla.example"`, "address below"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func landingBody(t *testing.T, p *Pages, signedIn bool) string {
	t.Helper()
	w := httptest.NewRecorder()
	p.Home(w, httptest.NewRequest("GET", "/", nil), signedIn)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	return w.Body.String()
}

func TestLandingOptionalParts(t *testing.T) {
	p := newPages(t, &fakeGalleries{}, built)
	p.Landing = DevLanding()
	body := landingBody(t, p, false)
	mustNotContain(t, body, "open source", "GitHub", "mailto:", "noindex", "/src/client/main.ts")
	mustContain(t, body, `src="/src/landing/main.ts"`, `src="/src/landing/photos/DSC07740-1200.webp"`,
		`<link rel="canonical" href="https://palla.example/">`, `href="/privacy"`)

	p.Source, p.Contact = "https://code.example/palla", "hello@palla.example"
	mustContain(t, landingBody(t, p, false), "Palla is open source", `<a href="https://code.example/palla">GitHub</a>`,
		`href="mailto:hello@palla.example"`)

	mustNotContain(t, body, "GB limit")
	p.StorageLimit = 5_000_000_000
	mustContain(t, landingBody(t, p, false), "about 4,000 photos", "The 5 GB limit")
}

func TestLimitPhotos(t *testing.T) {
	for gb, want := range map[int64]string{1: "800", 5: "4,000", 100: "80,000", 2000: "1,600,000"} {
		if got := (landing{StorageLimit: gb * 1_000_000_000}).LimitPhotos(); got != want {
			t.Errorf("%d GB: %s, want %s", gb, got, want)
		}
	}
}

// The page starts with a few photos picked, and the hearts, the count and the
// filenames have to agree before its script runs.
func TestLandingSample(t *testing.T) {
	p := newPages(t, &fakeGalleries{}, built)
	p.Landing = DevLanding()
	body := landingBody(t, p, false)
	n := (landing{}).Picked()
	if n == 0 || n == len(samples) {
		t.Fatalf("%d of %d photos start out picked", n, len(samples))
	}
	mustContain(t, body, fmt.Sprintf("Favorites (%d)", n), fmt.Sprintf("%d photos</span>", n))
	for _, s := range samples {
		hidden := " hidden"
		if s.Picked {
			hidden = ""
		}
		mustContain(t, body, fmt.Sprintf(`data-name="%s.jpg" aria-pressed="%t"`, s.Name, s.Picked),
			fmt.Sprintf("<li%s>%s.jpg</li>", hidden, s.Name))
	}
}

// Every photo the template names has to be in the source tree, or a built
// page would fail.
func TestLandingPhotosExist(t *testing.T) {
	p := newPages(t, &fakeGalleries{}, built)
	p.Landing = DevLanding()
	names := regexp.MustCompile(`/src/landing/photos/[\w.-]+`).FindAllString(landingBody(t, p, false), -1)
	if len(names) == 0 {
		t.Fatal("no photos on the page")
	}
	for _, name := range names {
		if _, err := os.Stat("../../web" + name); err != nil {
			t.Error(err)
		}
	}
}

func TestLandingPhotoMissingFromBuildIsA500(t *testing.T) {
	p := newPages(t, &fakeGalleries{}, built)
	w := httptest.NewRecorder()
	p.Home(w, httptest.NewRequest("GET", "/", nil), false)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", w.Code)
	}
}
