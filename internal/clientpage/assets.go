package clientpage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

const clientEntry = "src/client/main.ts"

// preloadFonts are the two font files the gallery header uses above the fold.
var preloadFonts = []string{"instrument-serif-latin-400-italic", "instrument-sans-latin-400-normal"}

// Assets are the URLs of the built client script, its stylesheets and the
// fonts worth preloading. Dev means the web app isn't built and the Vite dev
// server answers the script requests instead.
type Assets struct {
	Dev     bool
	Script  string
	Styles  []string
	Preload []string
}

// LoadAssets finds the client entry's hashed files through Vite's manifest in
// the built web app. An unbuilt app (no index.html) is dev mode; a built app
// without a manifest is an error.
func LoadAssets(web fs.FS) (Assets, error) {
	if web == nil {
		return Assets{Dev: true}, nil
	}
	raw, err := fs.ReadFile(web, ".vite/manifest.json")
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := fs.Stat(web, "index.html"); errors.Is(err, fs.ErrNotExist) {
			return Assets{Dev: true}, nil
		}
		return Assets{}, errors.New("web build has no manifest")
	}
	if err != nil {
		return Assets{}, fmt.Errorf("read manifest: %w", err)
	}
	var manifest map[string]struct {
		File   string   `json:"file"`
		CSS    []string `json:"css"`
		Assets []string `json:"assets"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Assets{}, fmt.Errorf("parse manifest: %w", err)
	}
	entry, ok := manifest[clientEntry]
	if !ok || entry.File == "" {
		return Assets{}, fmt.Errorf("manifest has no %s entry", clientEntry)
	}
	a := Assets{Script: "/" + entry.File}
	for _, css := range entry.CSS {
		a.Styles = append(a.Styles, "/"+css)
	}
	for _, f := range entry.Assets {
		if !strings.HasSuffix(f, ".woff2") {
			continue
		}
		for _, name := range preloadFonts {
			if strings.Contains(f, name) {
				a.Preload = append(a.Preload, "/"+f)
				break
			}
		}
	}
	return a, nil
}
