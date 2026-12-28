package clientpage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

const (
	clientEntry  = "src/client/main.ts"
	landingEntry = "src/landing/main.ts"
	photoDir     = "src/landing/photos/"
)

// preloadFonts are the two font files the page headers use above the fold.
var preloadFonts = []string{"instrument-serif-latin-400-italic", "instrument-sans-latin-400-normal"}

// Assets are the URLs of the built client script, its stylesheets and the
// shared chunks it imports (to modulepreload), and the fonts worth preloading. Dev means the web app isn't built and the Vite dev
// server answers the script requests instead.
type Assets struct {
	Dev     bool
	Script  string
	Modules []string
	Styles  []string
	Preload []string

	entry  string            // the entry's source path; empty means the gallery's
	photos map[string]string // the landing page's photos: file name to built URL
}

// Entry is the path the Vite dev server answers the script at.
func (a Assets) Entry() string {
	if a.entry == "" {
		return clientEntry
	}
	return a.entry
}

type chunk struct {
	File    string   `json:"file"`
	CSS     []string `json:"css"`
	Imports []string `json:"imports"`
	Assets  []string `json:"assets"`
}

// LoadAssets finds the client entry's hashed files through Vite's manifest in
// the built web app. An unbuilt app (no index.html) is dev mode; a built app
// without a manifest is an error.
func LoadAssets(web fs.FS) (Assets, error) {
	manifest, err := readManifest(web)
	if err != nil {
		return Assets{}, err
	}
	if manifest == nil {
		return Assets{Dev: true}, nil
	}
	return entryAssets(manifest, clientEntry)
}

// DevLanding is the landing page's assets when the Vite dev server has them.
func DevLanding() Assets { return Assets{Dev: true, entry: landingEntry} }

// LoadLanding is LoadAssets for the landing page, with its photos.
func LoadLanding(web fs.FS) (Assets, error) {
	manifest, err := readManifest(web)
	if err != nil {
		return Assets{}, err
	}
	if manifest == nil {
		return DevLanding(), nil
	}
	a, err := entryAssets(manifest, landingEntry)
	if err != nil {
		return Assets{}, err
	}
	a.entry = landingEntry
	a.photos = map[string]string{}
	for key, c := range manifest {
		if name, ok := strings.CutPrefix(key, photoDir); ok {
			a.photos[name] = "/" + c.File
		}
	}
	return a, nil
}

// readManifest returns nil, without an error, when the web app isn't built.
func readManifest(web fs.FS) (map[string]chunk, error) {
	if web == nil {
		return nil, nil
	}
	raw, err := fs.ReadFile(web, ".vite/manifest.json")
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := fs.Stat(web, "index.html"); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, errors.New("web build has no manifest; run cd web && npm run build")
	}
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	manifest := map[string]chunk{}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return manifest, nil
}

// entryAssets collects what the page behind the given entry loads.
func entryAssets(manifest map[string]chunk, name string) (Assets, error) {
	entry, ok := manifest[name]
	if !ok || entry.File == "" {
		return Assets{}, fmt.Errorf("manifest has no %s entry", name)
	}
	a := Assets{Script: "/" + entry.File}
	seen := map[string]bool{name: true}
	styles := map[string]bool{}
	addStyles := func(css []string) {
		for _, c := range css {
			if !styles[c] {
				styles[c] = true
				a.Styles = append(a.Styles, "/"+c)
			}
		}
	}
	addStyles(entry.CSS)
	var walk func(imports []string) error
	walk = func(imports []string) error {
		for _, key := range imports {
			if seen[key] {
				continue
			}
			seen[key] = true
			chunk, ok := manifest[key]
			if !ok || chunk.File == "" {
				return fmt.Errorf("manifest has no chunk %s", key)
			}
			a.Modules = append(a.Modules, "/"+chunk.File)
			addStyles(chunk.CSS)
			if err := walk(chunk.Imports); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(entry.Imports); err != nil {
		return Assets{}, err
	}
	for _, f := range entry.Assets {
		if !strings.HasSuffix(f, ".woff2") {
			continue
		}
		for _, font := range preloadFonts {
			if strings.Contains(f, font) {
				a.Preload = append(a.Preload, "/"+f)
				break
			}
		}
	}
	return a, nil
}
