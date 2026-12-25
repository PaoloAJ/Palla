package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// rowCounts reads everything a JSON route could change, so a refused request
// can be shown to have changed nothing.
func (e *env) rowCounts(t *testing.T) [4]int {
	t.Helper()
	var n [4]int
	for i, table := range []string{"galleries", "photos", "gallery_visitors", "users"} {
		if err := e.tx.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n[i]); err != nil {
			t.Fatal(err)
		}
	}
	return n
}

func TestJSONBodiesAreStrict(t *testing.T) {
	e := newEnv(t)
	g := e.createGallery(t)
	photo := e.register(t, g.ID)
	_, slug, _ := e.openGallery(t)

	routes := []struct {
		name, method, path, valid string
	}{
		{"create gallery", "POST", "/api/galleries", `{"title":"x"}`},
		{"patch gallery", "PATCH", "/api/galleries/" + g.ID, `{"title":"x"}`},
		{"register photo", "POST", "/api/galleries/" + g.ID + "/photos", registerBody},
		{"complete photo", "POST", "/api/photos/" + photo + "/complete", `{"driveFileId":"f"}`},
		{"join gallery", "POST", "/g/" + slug + "/visitor", `{"email":"a@example.com"}`},
		{"delete account", "DELETE", "/api/me", `{"confirm":"owner@example.com"}`},
	}
	json := "application/json"
	for _, rt := range routes {
		for _, tc := range []struct {
			name, body, ctype string
			status            int
			code              string
		}{
			{"unknown key", strings.TrimSuffix(rt.valid, "}") + `,"zzz":1}`, json, 400, "invalid_request"},
			{"trailing data", rt.valid + ` {}`, json, 400, "invalid_request"},
			{"null", `null`, json, 400, "invalid_request"},
			{"too large", `{"x":"` + strings.Repeat("a", 17<<10) + `"}`, json, 413, "request_too_large"},
			{"text/plain", rt.valid, "text/plain", 415, "unsupported_media_type"},
			{"no content type", rt.valid, "", 415, "unsupported_media_type"},
		} {
			t.Run(rt.name+"/"+tc.name, func(t *testing.T) {
				before := e.rowCounts(t)
				hdr := []string{}
				if tc.ctype != "" {
					hdr = append(hdr, "Content-Type", tc.ctype)
				}
				rec := e.doRaw(e.owner, rt.method, rt.path, []byte(tc.body), hdr...)
				e.expect(t, rec, tc.status, tc.code)
				if after := e.rowCounts(t); after != before {
					t.Errorf("rows changed: %v -> %v", before, after)
				}
			})
		}
	}

	// A charset parameter is fine.
	rec := e.do(e.owner, "POST", "/api/galleries", []byte(`{"title":"y"}`), "Content-Type", "application/json; charset=utf-8")
	e.expect(t, rec, http.StatusCreated, "")

	// Gallery settings are untouched by the refused patches.
	var got struct {
		Gallery gotGallery `json:"gallery"`
	}
	decode(t, e.do(e.owner, "GET", "/api/galleries/"+g.ID, nil), &got)
	if got.Gallery.Title != "Wedding" {
		t.Errorf("title = %q, want Wedding", got.Gallery.Title)
	}
}

func TestDlHeadIsHTML405(t *testing.T) {
	e := newEnv(t)
	_, slug, photos := e.stockedGallery(t)
	e.drive.Mu.Lock()
	before := len(e.drive.Downloads)
	e.drive.Mu.Unlock()
	for _, path := range []string{"/dl/photo/" + photos[0], "/dl/gallery/" + slug + ".zip", "/dl/gallery/x.zip"} {
		rec := e.do(e.owner, "HEAD", path, nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("HEAD %s = %d, want 405", path, rec.Code)
		}
		if a := rec.Header().Get("Allow"); a != "GET" {
			t.Errorf("HEAD %s Allow = %q, want GET", path, a)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("HEAD %s Content-Type = %q", path, ct)
		}
	}
	e.drive.Mu.Lock()
	after := len(e.drive.Downloads)
	e.drive.Mu.Unlock()
	if after != before {
		t.Errorf("HEAD made %d Drive calls", after-before)
	}
}

func TestDlUnknownPathsAreHTML404(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/dl", "/dl/", "/dl/photo/", "/dl/gallery/", "/dl/x"} {
		rec := e.do(nil, "GET", path, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s Content-Type = %q", path, ct)
		}
		if !strings.Contains(rec.Body.String(), "Gallery not found") {
			t.Errorf("GET %s body = %q, want the not-found page", path, rec.Body)
		}
	}
}

// People follow /dl links in a browser, so every answer there is a page,
// whatever the method.
func TestDlOtherMethodsAreHTML(t *testing.T) {
	e := newEnv(t)
	for _, tc := range []struct {
		method, path string
		status       int
		text         string
	}{
		{"POST", "/dl/photo/x", http.StatusMethodNotAllowed, "Method not allowed"},
		{"PUT", "/dl/gallery/x.zip", http.StatusMethodNotAllowed, "Method not allowed"},
		{"POST", "/dl/x", http.StatusNotFound, "Gallery not found"},
	} {
		rec := e.do(nil, tc.method, tc.path, nil)
		expectPage(t, rec, tc.status, tc.text)
		if a := rec.Header().Get("Allow"); tc.status == http.StatusMethodNotAllowed && a != "GET" {
			t.Errorf("%s %s Allow = %q, want GET", tc.method, tc.path, a)
		}
	}
}
