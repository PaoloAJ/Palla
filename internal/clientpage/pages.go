// Package clientpage renders the pages the server builds itself: the landing
// page, the privacy policy and what a gallery visitor sees at /g/:slug.
package clientpage

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/media"
)

//go:embed templates/*.html
var templateFiles embed.FS

// Galleries is the part of gallery.Service the pages use.
type Galleries interface {
	PublicGallery(ctx context.Context, slug string, now time.Time, gate gallery.Gate) (gallery.PublicView, error)
	Visitor(ctx context.Context, galleryID, visitorID uuid.UUID) (db.GalleryVisitor, error)
	VisitorFavorites(ctx context.Context, visitorID uuid.UUID) ([]uuid.UUID, error)
}

// Viewer is what the caller knows about who is asking. Gate says whether
// they may enter a password-protected gallery (owner or access cookie).
// VisitorID names the visitor they joined the gallery as, if any; nil means
// none. UserID is the signed-in photographer, uuid.Nil when signed out.
type Viewer struct {
	Gate      gallery.Gate
	VisitorID func(galleryID uuid.UUID) (uuid.UUID, bool)
	UserID    uuid.UUID
}

// Pages renders the client gallery pages.
type Pages struct {
	// Contact is the address the privacy page gives for questions; empty
	// leaves it out.
	Contact string
	// Source is where the landing page sends people who want to run Palla
	// themselves; empty leaves the offer out.
	Source string
	// Landing is what the landing page loads, from LoadLanding.
	Landing   Assets
	g         Galleries
	assets    Assets
	publicURL string
	now       func() time.Time
	tmpl      map[string]*template.Template
}

// New parses the embedded templates. publicURL is the site's base URL, used
// for absolute link-preview image URLs.
func New(g Galleries, assets Assets, publicURL string, now func() time.Time) (*Pages, error) {
	if !assets.Dev && assets.Script == "" {
		return nil, errors.New("clientpage: no client script to serve; run cd web && npm run build")
	}
	p := &Pages{g: g, assets: assets, publicURL: strings.TrimRight(publicURL, "/"), now: now,
		tmpl: map[string]*template.Template{}}
	for _, name := range []string{"gallery", "locked", "notfound", "message", "privacy"} {
		t, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		p.tmpl[name] = t
	}
	t, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/landing.html")
	if err != nil {
		return nil, err
	}
	p.tmpl["landing"] = t
	return p, nil
}

// page is what every template gets. Only the fields a page needs are set;
// the gallery row itself is never passed, so its password hash and Drive
// folder can't reach a template.
type page struct {
	Assets Assets
	Title  string
	Slug   string
	OG     *preview
	Count  string
	Tiles  []tile
	Owner  string
	Error  string
	// Contact is the privacy page's address for questions.
	Contact string
	// Downloads offers the original files: the gallery allows downloads, or
	// the viewer is its owner, who always may.
	Downloads bool
	// View is the layout the visitor chose last time, from the palla_view
	// cookie: "reel", "grid" or "" for no choice.
	View string

	// The visitor's picks; empty when no visitor has joined from this browser.
	VisitorEmail  string
	Favorites     map[string]bool
	FavoriteCount int
}

type preview struct {
	Title string
	Image string
}

type tile struct {
	ID       string
	Index    int
	Alt      string
	Style    template.CSS    // "--r:<ratio>", formatted here from two integers
	Srcset   template.Srcset // built from an id and integers
	Sizes    string          // the img's sizes as served
	Grid     string          // data-sizes: the grid's sizes, which the script swaps back in
	Width    int32
	Height   int32
	Eager    bool
	Priority bool
	Number   int // 1-based, for labels
	Favorite bool
}

// Gallery serves GET and HEAD /g/:slug.
func (p *Pages) Gallery(w http.ResponseWriter, r *http.Request, slug string, v Viewer) {
	view, err := p.g.PublicGallery(r.Context(), slug, p.now(), v.Gate)
	switch {
	case err == nil:
		data, err := p.galleryData(r.Context(), r, view, v)
		if err != nil {
			slog.Error("gallery visitor favorites", "gallery", view.Gallery.ID, "err", err)
			failed(w)
			return
		}
		p.render(w, r, "gallery", http.StatusOK, "private, no-cache", data)
	case errors.Is(err, gallery.ErrLocked):
		p.Locked(w, r, view.Gallery.Slug, view.Gallery.Title, http.StatusOK, "")
	case errors.Is(err, gallery.ErrNotFound):
		p.NotFound(w, r)
	default:
		slog.Error("public gallery", "slug", slug, "err", err)
		failed(w)
	}
}

// Locked renders the password page. message, when set, says why the last
// attempt failed.
func (p *Pages) Locked(w http.ResponseWriter, r *http.Request, slug, title string, status int, message string) {
	p.render(w, r, "locked", status, "no-store", page{Assets: p.assets, Title: title, Slug: slug, Error: message})
}

// NotFound renders the page for a link that matches no gallery.
func (p *Pages) NotFound(w http.ResponseWriter, r *http.Request) {
	p.render(w, r, "notfound", http.StatusNotFound, "no-store", page{Assets: p.assets, Title: "Gallery not found"})
}

// Message renders a page with a heading and one sentence, for refusals that
// have no page of their own. slug, when set, names the gallery the refusal
// belongs to, and the page links back to it.
func (p *Pages) Message(w http.ResponseWriter, r *http.Request, status int, slug, title, sentence string) {
	p.render(w, r, "message", status, "no-store", page{Assets: p.assets, Slug: slug, Title: title, Error: sentence})
}

// Privacy renders the privacy policy, which Google requires a link to.
func (p *Pages) Privacy(w http.ResponseWriter, r *http.Request) {
	p.render(w, r, "privacy", http.StatusOK, "no-cache", page{Assets: p.assets, Title: "Privacy policy", Contact: p.Contact})
}

// landing is what the landing page's template gets.
type landing struct {
	Assets   Assets
	Site     string // the site's address, without a trailing slash
	SignedIn bool
	Source   string
	Contact  string
}

// Photo is the URL of one of the landing page's photos. A name that isn't in
// the build fails the page rather than showing a broken image.
func (l landing) Photo(name string) (string, error) {
	if l.Assets.Dev {
		return "/" + photoDir + name, nil
	}
	url, ok := l.Assets.photos[name]
	if !ok {
		return "", fmt.Errorf("landing photo %s is not in the web build", name)
	}
	return url, nil
}

// Home renders the public landing page. A signed-in photographer gets a way
// to their galleries where everyone else gets the sign-in links.
func (p *Pages) Home(w http.ResponseWriter, r *http.Request, signedIn bool) {
	p.send(w, r, "landing", "landing", http.StatusOK, "private, no-cache",
		landing{Assets: p.Landing, Site: p.publicURL, SignedIn: signedIn, Source: p.Source, Contact: p.Contact})
}

// galleryData builds the open gallery page, with the favorites of the visitor
// v names. A visitor whose row is gone counts as none.
func (p *Pages) galleryData(ctx context.Context, r *http.Request, view gallery.PublicView, v Viewer) (page, error) {
	data := page{Assets: p.assets, Title: view.Gallery.Title, Slug: view.Gallery.Slug,
		Downloads: view.Gallery.Downloads || (v.UserID != uuid.Nil && v.UserID == view.Gallery.OwnerID),
		View:      viewCookie(r)}
	if v.VisitorID != nil {
		if id, ok := v.VisitorID(view.Gallery.ID); ok {
			visitor, err := p.g.Visitor(ctx, view.Gallery.ID, id)
			switch {
			case err == nil:
				ids, err := p.g.VisitorFavorites(ctx, visitor.ID)
				if err != nil {
					return page{}, err
				}
				data.VisitorEmail = visitor.Email
				data.Favorites = make(map[string]bool, len(ids))
				for _, id := range ids {
					data.Favorites[id.String()] = true
				}
				data.FavoriteCount = len(ids)
			case !errors.Is(err, gallery.ErrNotFound):
				return page{}, err
			}
		}
	}
	p.open(&data, view)
	return data, nil
}

func (p *Pages) open(data *page, view gallery.PublicView) {
	n := len(view.Photos)
	data.Owner = view.OwnerName
	data.Count = strconv.Itoa(n) + " photos"
	if n == 1 {
		data.Count = "1 photo"
	}
	data.OG = &preview{Title: view.Gallery.Title}
	if view.CoverID != nil {
		data.OG.Image = p.publicURL + "/img/" + view.CoverID.String() + "/m"
	}
	data.Tiles = make([]tile, n)
	for i, ph := range view.Photos {
		ratio := 1.0
		if ph.Width > 0 && ph.Height > 0 {
			ratio = float64(ph.Width) / float64(ph.Height)
		}
		data.Tiles[i] = tile{
			ID:       ph.ID.String(),
			Index:    i,
			Alt:      "Photo " + strconv.Itoa(i+1) + " of " + strconv.Itoa(n),
			Style:    template.CSS("--r:" + strconv.FormatFloat(ratio, 'f', 4, 64)),
			Srcset:   gridSrcset(ph.ID.String(), int(ph.Width), int(ph.Height)),
			Sizes:    servedSizes(ratio, i < eagerTiles, data.View),
			Grid:     gridSizes(ratio),
			Width:    ph.Width,
			Height:   ph.Height,
			Eager:    i < eagerTiles,
			Priority: i < 2,
			Number:   i + 1,
			Favorite: data.Favorites[ph.ID.String()],
		}
	}
}

// eagerTiles is how many tiles load without waiting to scroll into view.
const eagerTiles = 8

// The grid's row heights from 640px up and below it, as set by gallery.css and
// grid.css.
const (
	wideRow  = 300
	phoneRow = 120
)

// gridSizes is the image width a grid tile shows at. The reel swaps in 100vw
// from script and restores this from data-sizes.
func gridSizes(ratio float64) string {
	return "(min-width: 640px) " + rowPx(ratio, wideRow) + ", " + rowPx(ratio, phoneRow)
}

// gridSrcset offers a tile's copies at their real widths, like photoSrcset in
// web/src/shared/photoSizes.ts: of copies that come out the same width, only
// the largest is kept. A photo with no known shape is taken as a landscape.
func gridSrcset(id string, w, h int) template.Srcset {
	if w <= 0 || h <= 0 {
		w, h = 6000, 4000
	}
	sizes := []media.Size{media.Small, media.Tile, media.Medium}
	var parts []string
	for i, size := range sizes {
		width, _ := media.Fit(w, h, media.LongEdge(size))
		if i+1 < len(sizes) {
			if next, _ := media.Fit(w, h, media.LongEdge(sizes[i+1])); next == width {
				continue
			}
		}
		parts = append(parts, "/img/"+id+"/"+string(size)+" "+strconv.Itoa(width)+"w")
	}
	return template.Srcset(strings.Join(parts, ", "))
}

// viewCookie is the layout the visitor chose, "reel" or "grid"; anything else
// reads as no choice.
func viewCookie(r *http.Request) string {
	c, err := r.Cookie("palla_view")
	if err != nil || (c.Value != "reel" && c.Value != "grid") {
		return ""
	}
	return c.Value
}

// servedSizes is what the img starts with. Eager tiles are fetched before the
// script runs, so they have to ask for the right size already. A visitor who
// chose the reel gets the reel's full width, one who chose the grid gets the
// grid's. With no choice, below 640px the page opens as a reel, so they ask
// for full width there. Otherwise a phone would fetch each one at grid size
// and again at full width. Lazy tiles sit further down, so the script has set
// their sizes before they load.
func servedSizes(ratio float64, eager bool, view string) string {
	if !eager || view == "grid" {
		return gridSizes(ratio)
	}
	if view == "reel" {
		return "100vw"
	}
	return "(min-width: 640px) " + rowPx(ratio, wideRow) + ", 100vw"
}

func rowPx(ratio, row float64) string { return strconv.Itoa(int(math.Round(ratio*row))) + "px" }

// render sends a page that search engines should leave alone, which is all of
// them but the landing page.
func (p *Pages) render(w http.ResponseWriter, r *http.Request, name string, status int, cache string, data page) {
	w.Header().Set("X-Robots-Tag", "noindex")
	p.send(w, r, name, "layout", status, cache, data)
}

// send executes the page into a buffer first so a template error becomes a
// clean 500 instead of a half-written page.
func (p *Pages) send(w http.ResponseWriter, r *http.Request, name, root string, status int, cache string, data any) {
	var buf bytes.Buffer
	if err := p.tmpl[name].ExecuteTemplate(&buf, root, data); err != nil {
		slog.Error("render client page", "page", name, "err", err)
		failed(w)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", cache)
	h.Set("Referrer-Policy", "same-origin")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		w.Write(buf.Bytes())
	}
}

// Failed answers a request the server couldn't handle.
func (p *Pages) Failed(w http.ResponseWriter) { failed(w) }

func failed(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusInternalServerError)
	w.Write([]byte("Something went wrong."))
}
