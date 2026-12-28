package clientpage

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

const testManifest = `{
  "index.html": {"file": "assets/app-1.js", "isEntry": true, "css": ["assets/app-1.css"]},
  "src/client/main.ts": {
    "file": "assets/gallery-2.js",
    "isEntry": true,
    "css": ["assets/gallery-2.css"],
    "assets": [
      "assets/instrument-serif-latin-400-italic-AAA.woff2",
      "assets/instrument-serif-latin-400-italic-BBB.woff",
      "assets/instrument-sans-latin-400-normal-CCC.woff2",
      "assets/instrument-sans-latin-400-normal-DDD.woff",
      "assets/instrument-sans-latin-500-normal-EEE.woff2"
    ]
  }
}`

func TestLoadAssetsFromManifest(t *testing.T) {
	web := fstest.MapFS{
		"index.html":          {Data: []byte("<title>Palla</title>")},
		".vite/manifest.json": {Data: []byte(testManifest)},
	}
	got, err := LoadAssets(web)
	if err != nil {
		t.Fatal(err)
	}
	want := Assets{
		Script: "/assets/gallery-2.js",
		Styles: []string{"/assets/gallery-2.css"},
		Preload: []string{
			"/assets/instrument-serif-latin-400-italic-AAA.woff2",
			"/assets/instrument-sans-latin-400-normal-CCC.woff2",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("LoadAssets = %+v, want %+v", got, want)
	}
}

func TestLoadAssetsDevWhenUnbuilt(t *testing.T) {
	if got, err := LoadAssets(fstest.MapFS{".gitkeep": {}}); err != nil || !reflect.DeepEqual(got, Assets{Dev: true}) {
		t.Errorf("unbuilt dist: LoadAssets = %+v, %v; want Dev", got, err)
	}
	if got, err := LoadAssets(nil); err != nil || !reflect.DeepEqual(got, Assets{Dev: true}) {
		t.Errorf("nil fs: LoadAssets = %+v, %v; want Dev", got, err)
	}
}

func TestLoadAssetsIndexWithoutManifest(t *testing.T) {
	_, err := LoadAssets(fstest.MapFS{"index.html": {Data: []byte("<title>Palla</title>")}})
	want := "web build has no manifest; run cd web && npm run build"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %s", err, want)
	}
}

func TestLoadAssetsManifestWithoutEntry(t *testing.T) {
	web := fstest.MapFS{
		"index.html":          {Data: []byte("<title>Palla</title>")},
		".vite/manifest.json": {Data: []byte(`{"index.html": {"file": "assets/app-1.js", "isEntry": true}}`)},
	}
	if _, err := LoadAssets(web); err == nil {
		t.Error("LoadAssets without the client entry: err = nil")
	}
}

func TestLoadAssetsWalksImportedChunks(t *testing.T) {
	web := fstest.MapFS{
		"index.html": {Data: []byte("<title>Palla</title>")},
		".vite/manifest.json": {Data: []byte(`{
  "src/client/main.ts": {"file": "assets/gallery-2.js", "isEntry": true, "css": ["assets/gallery-2.css"], "imports": ["_a.js", "_b.js"]},
  "_a.js": {"file": "assets/a-3.js", "imports": ["_b.js"]},
  "_b.js": {"file": "assets/b-4.js", "css": ["assets/b-4.css", "assets/gallery-2.css"]}
}`)},
	}
	got, err := LoadAssets(web)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/assets/a-3.js", "/assets/b-4.js"}; !reflect.DeepEqual(got.Modules, want) {
		t.Errorf("Modules = %v, want %v", got.Modules, want)
	}
	if want := []string{"/assets/gallery-2.css", "/assets/b-4.css"}; !reflect.DeepEqual(got.Styles, want) {
		t.Errorf("Styles = %v, want %v", got.Styles, want)
	}
}

func TestLoadAssetsMissingImportedChunk(t *testing.T) {
	web := fstest.MapFS{
		"index.html":          {Data: []byte("<title>Palla</title>")},
		".vite/manifest.json": {Data: []byte(`{"src/client/main.ts": {"file": "assets/g.js", "imports": ["_gone.js"]}}`)},
	}
	if _, err := LoadAssets(web); err == nil {
		t.Error("LoadAssets with a dangling import: err = nil")
	}
}

// Chunks that import each other, or the entry, are each listed once and the
// walk ends.
func TestLoadAssetsImportCycle(t *testing.T) {
	const manifest = `{
  "src/client/main.ts": {"file": "assets/gallery-2.js", "isEntry": true, "imports": ["_a.js"]},
  "_a.js": {"file": "assets/a-3.js", "imports": ["_b.js", "src/client/main.ts"]},
  "_b.js": {"file": "assets/b-4.js", "css": ["assets/b-4.css"], "imports": ["_a.js"]}
}`
	web := fstest.MapFS{
		"index.html":          {Data: []byte("<title>Palla</title>")},
		".vite/manifest.json": {Data: []byte(manifest)},
	}
	got, err := LoadAssets(web)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/assets/a-3.js", "/assets/b-4.js"}; !reflect.DeepEqual(got.Modules, want) {
		t.Errorf("Modules = %v, want %v", got.Modules, want)
	}
	if want := []string{"/assets/b-4.css"}; !reflect.DeepEqual(got.Styles, want) {
		t.Errorf("Styles = %v, want %v", got.Styles, want)
	}
}

func TestLoadLanding(t *testing.T) {
	web := fstest.MapFS{
		"index.html": {Data: []byte("<title>Palla</title>")},
		".vite/manifest.json": {Data: []byte(`{
  "src/client/main.ts": {"file": "assets/gallery-2.js", "isEntry": true},
  "src/landing/main.ts": {"file": "assets/landing-5.js", "isEntry": true, "css": ["assets/landing-5.css"]},
  "src/landing/photos/drive-800.webp": {"file": "assets/drive-800-AAA.webp"},
  "src/landing/photos/drive-1200.webp": {"file": "assets/drive-1200-BBB.webp"}
}`)},
	}
	got, err := LoadLanding(web)
	if err != nil {
		t.Fatal(err)
	}
	if got.Script != "/assets/landing-5.js" || !reflect.DeepEqual(got.Styles, []string{"/assets/landing-5.css"}) {
		t.Errorf("LoadLanding = %+v, want the landing entry's files", got)
	}
	if url, err := (landing{Assets: got}).Photo("drive-800.webp"); err != nil || url != "/assets/drive-800-AAA.webp" {
		t.Errorf("Photo = %q, %v", url, err)
	}
	if set, err := (landing{Assets: got}).Srcset("drive", 800, 1200); err != nil || set != "/assets/drive-800-AAA.webp 800w, /assets/drive-1200-BBB.webp 1200w" {
		t.Errorf("Srcset = %q, %v", set, err)
	}
	if _, err := (landing{Assets: got}).Srcset("drive", 800, 1600); err == nil {
		t.Error("Srcset with a file that isn't in the build: err = nil")
	}
	if _, err := (landing{Assets: got}).Photo("gone.webp"); err == nil {
		t.Error("Photo for a file that isn't in the build: err = nil")
	}
	if got, err := LoadLanding(fstest.MapFS{".gitkeep": {}}); err != nil || !reflect.DeepEqual(got, DevLanding()) {
		t.Errorf("unbuilt dist: LoadLanding = %+v, %v; want DevLanding", got, err)
	}
}
