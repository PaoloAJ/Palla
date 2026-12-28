package clientpage

import (
	"fmt"
	"net/http"
	"strings"
)

// landing is what the landing page's template gets.
type landing struct {
	Assets   Assets
	Site     string // the site's address, without a trailing slash
	SignedIn bool
	Source   string
	Contact  string
}

// sample is a photo in the landing page's sample gallery. Each is in
// web/src/landing/photos in the widths srcset names.
type sample struct {
	Name   string
	Alt    string
	Wide   bool
	Phone  int // where it goes on a phone, which shows two tall photos to a row
	Picked bool
}

var samples = []sample{
	{Name: "DSC07740", Alt: "An orange supercar at speed", Wide: true, Phone: 1, Picked: true},
	{Name: "DSC07546", Alt: "The rear quarter of an orange supercar", Phone: 2},
	{Name: "DSC09898", Alt: "A classic sports car at speed, in black and white", Phone: 3},
	{Name: "DSC08253", Alt: "The Manhattan Bridge between brick buildings", Phone: 5, Picked: true},
	{Name: "DSC05040", Alt: "Three sports cars on a parking deck at sunset", Wide: true, Phone: 4},
	{Name: "DSC06887", Alt: "A blue supercar with its doors up", Phone: 6},
	{Name: "DSC08799", Alt: "A skyline seen through snow-covered trees", Wide: true, Phone: 7},
	{Name: "DSC08786", Alt: "Two people walking past a lamp in a snowy park", Phone: 8, Picked: true},
	{Name: "DSC03280", Alt: "A creek in morning light", Phone: 9},
}

func (landing) Samples() []sample { return samples }

// Picked is how many of the samples start out as favorites.
func (landing) Picked() int {
	n := 0
	for _, s := range samples {
		if s.Picked {
			n++
		}
	}
	return n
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

// Srcset lists a photo's files at the given widths.
func (l landing) Srcset(name string, widths ...int) (string, error) {
	out := make([]string, len(widths))
	for i, w := range widths {
		url, err := l.Photo(fmt.Sprintf("%s-%d.webp", name, w))
		if err != nil {
			return "", err
		}
		out[i] = fmt.Sprintf("%s %dw", url, w)
	}
	return strings.Join(out, ", "), nil
}

// Home renders the public landing page. A signed-in photographer gets a way
// to their galleries where everyone else gets the sign-in links.
func (p *Pages) Home(w http.ResponseWriter, r *http.Request, signedIn bool) {
	p.send(w, r, "landing", "landing", http.StatusOK, "private, no-cache",
		landing{Assets: p.Landing, Site: p.publicURL, SignedIn: signedIn, Source: p.Source, Contact: p.Contact})
}
