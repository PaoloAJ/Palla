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
// shared chunks it imports (to modulepreload), and the fonts worth preloading. Dev means the web app isn't built and the Vite dev
// server answers the script requests instead.
type Assets struct {
	Dev     bool
	Script  string
	Modules []string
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
		return Assets{}, errors.New("web build has no manifest; run cd web && npm run build")
	}
	if err != nil {
		return Assets{}, fmt.Errorf("read manifest: %w", err)
	}
	var manifest map[string]struct {
		File    string   `json:"file"`
		CSS     []string `json:"css"`
		Imports []string `json:"imports"`
		Assets  []string `json:"assets"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Assets{}, fmt.Errorf("parse manifest: %w", err)
	}
	entry, ok := manifest[clientEntry]
	if !ok || entry.File == "" {
		return Assets{}, fmt.Errorf("manifest has no %s entry", clientEntry)
	}
	a := Assets{Script: "/" + entry.File}
	seen := map[string]bool{clientEntry: true}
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
		for _, name := range preloadFonts {
			if strings.Contains(f, name) {
				a.Preload = append(a.Preload, "/"+f)
				break
			}
		}
	}
	return a, nil
}
