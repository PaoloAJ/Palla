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
	if err == nil || !strings.Contains(err.Error(), "web build has no manifest") {
		t.Errorf("err = %v, want web build has no manifest", err)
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
