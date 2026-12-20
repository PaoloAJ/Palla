package google

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeDrive(t *testing.T, h http.HandlerFunc) *Drive {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Drive{HTTP: srv.Client(), APIBase: srv.URL + "/drive/v3/", UploadBase: srv.URL + "/upload/drive/v3/"}
}

func TestCreateFolder(t *testing.T) {
	for _, tc := range []struct {
		name, parent string
		wantParents  []string
	}{
		{"with parent", "p1", []string{"p1"}},
		{"my drive root", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/drive/v3/files" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tok" {
					t.Errorf("Authorization = %q", got)
				}
				var body struct {
					Name, MimeType string
					Parents        []string
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body.Name != "Palla" || body.MimeType != "application/vnd.google-apps.folder" {
					t.Errorf("body = %+v", body)
				}
				if len(body.Parents) != len(tc.wantParents) || (len(tc.wantParents) > 0 && body.Parents[0] != tc.wantParents[0]) {
					t.Errorf("parents = %v, want %v", body.Parents, tc.wantParents)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"f1"}`))
			})
			id, err := d.CreateFolder(context.Background(), "tok", "Palla", tc.parent)
			if err != nil || id != "f1" {
				t.Fatalf("CreateFolder = %q, %v", id, err)
			}
		})
	}
}

func TestFolderUsable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"present", 200, `{"id":"f1","trashed":false}`, true},
		{"trashed", 200, `{"id":"f1","trashed":true}`, false},
		{"gone", 404, `{"error":{"code":404,"message":"File not found"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/drive/v3/files/f1" {
					t.Errorf("path = %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			got, err := d.FolderUsable(context.Background(), "tok", "f1")
			if err != nil || got != tc.want {
				t.Fatalf("FolderUsable = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestStartResumableUpload(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
		checks := map[string][2]string{
			"method":                  {r.Method, "POST"},
			"path":                    {r.URL.Path, "/upload/drive/v3/files"},
			"uploadType":              {r.URL.Query().Get("uploadType"), "resumable"},
			"Authorization":           {r.Header.Get("Authorization"), "Bearer tok"},
			"X-Upload-Content-Type":   {r.Header.Get("X-Upload-Content-Type"), "image/jpeg"},
			"X-Upload-Content-Length": {r.Header.Get("X-Upload-Content-Length"), "1234"},
			"Origin":                  {r.Header.Get("Origin"), "http://localhost:5173"},
		}
		for k, v := range checks {
			if v[0] != v[1] {
				t.Errorf("%s = %q, want %q", k, v[0], v[1])
			}
		}
		var body struct {
			Name    string
			Parents []string
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Name != "a.jpg" || len(body.Parents) != 1 || body.Parents[0] != "p1" {
			t.Errorf("body = %+v", body)
		}
		w.Header().Set("Location", "https://upload.example/session/xyz")
		w.WriteHeader(http.StatusOK)
	})
	url, err := d.StartResumableUpload(context.Background(), "tok", UploadRequest{
		Name: "a.jpg", MimeType: "image/jpeg", ParentID: "p1", Origin: "http://localhost:5173", Size: 1234,
	})
	if err != nil || url != "https://upload.example/session/xyz" {
		t.Fatalf("StartResumableUpload = %q, %v", url, err)
	}
}

func TestResumableErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"storage full", 403, `{"error":{"code":403,"errors":[{"reason":"storageQuotaExceeded"}],"message":"The user's Drive storage quota has been exceeded."}}`, ErrStorageFull},
		{"unauthorized", 401, `{"error":{"code":401,"message":"Invalid Credentials"}}`, ErrUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			_, err := d.StartResumableUpload(context.Background(), "tok", UploadRequest{Name: "a.jpg", MimeType: "image/jpeg", ParentID: "p1", Size: 1})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNewDriveUsesGoogleEndpoints(t *testing.T) {
	d := NewDrive()
	if d.APIBase != "https://www.googleapis.com/drive/v3/" || d.UploadBase != "https://www.googleapis.com/upload/drive/v3/" {
		t.Errorf("endpoints = %q, %q", d.APIBase, d.UploadBase)
	}
}

func TestFolderCallErrors(t *testing.T) {
	quota := `{"error":{"code":403,"errors":[{"domain":"usageLimits","reason":"storageQuotaExceeded","message":"quota"}],"message":"quota"}}`
	unauth := `{"error":{"code":401,"errors":[{"reason":"authError","message":"Invalid Credentials"}],"message":"Invalid Credentials"}}`
	reply := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	ctx := context.Background()

	if _, err := fakeDrive(t, reply(403, quota)).CreateFolder(ctx, "tok", "G", "p1"); !errors.Is(err, ErrStorageFull) {
		t.Errorf("CreateFolder quota: err = %v, want ErrStorageFull", err)
	}
	if _, err := fakeDrive(t, reply(401, unauth)).CreateFolder(ctx, "tok", "G", "p1"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("CreateFolder 401: err = %v, want ErrUnauthorized", err)
	}
	if _, err := fakeDrive(t, reply(401, unauth)).FolderUsable(ctx, "tok", "f1"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("FolderUsable 401: err = %v, want ErrUnauthorized", err)
	}
	// A Drive outage must not look like "folder gone", or sign-in would create a duplicate folder.
	ok, err := fakeDrive(t, reply(500, `{"error":{"code":500,"message":"backend"}}`)).FolderUsable(ctx, "tok", "f1")
	if err == nil || ok {
		t.Errorf("FolderUsable 500 = %v, %v; want an error", ok, err)
	}
}

func TestResumableUploadNeedsLocation(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	if _, err := d.StartResumableUpload(context.Background(), "tok", UploadRequest{Name: "a.jpg", MimeType: "image/jpeg", ParentID: "p1", Size: 1}); err == nil {
		t.Error("a 200 without a Location header was accepted")
	}
}

func TestGetFile(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/drive/v3/files/f1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.URL.Query().Get("fields"); got != "id,size,parents,trashed" {
			t.Errorf("fields = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"f1","size":"1234","parents":["p1"],"trashed":false}`))
	})
	got, err := d.GetFile(context.Background(), "tok", "f1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "f1" || got.Size != 1234 || len(got.Parents) != 1 || got.Parents[0] != "p1" || got.Trashed {
		t.Errorf("GetFile = %+v", got)
	}
}

func TestGetFileNotFound(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":404,"message":"File not found"}}`))
	})
	_, err := d.GetFile(context.Background(), "tok", "gone")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestMapStatusNotFound(t *testing.T) {
	err := mapStatus(http.StatusNotFound, []byte(`{"error":{"message":"nope"}}`))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestDownloadStreamsBody(t *testing.T) {
	var metaCalls, mediaCalls int
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/drive/v3/files/f1" {
			t.Errorf("request = %s %s", r.Method, r.URL.String())
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		if r.URL.Query().Get("alt") != "media" {
			metaCalls++
			if got := r.URL.Query().Get("fields"); got != "trashed" {
				t.Errorf("metadata fields = %q, want trashed", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"trashed":false}`))
			return
		}
		mediaCalls++
		_, _ = w.Write([]byte("photo-bytes"))
	})
	body, size, err := d.Download(context.Background(), "tok", "f1")
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	got, _ := io.ReadAll(body)
	if string(got) != "photo-bytes" || size != int64(len("photo-bytes")) {
		t.Fatalf("body = %q, size = %d", got, size)
	}
	if metaCalls != 1 || mediaCalls != 1 {
		t.Fatalf("metadata calls = %d, media calls = %d, want 1 and 1", metaCalls, mediaCalls)
	}
}

func TestDownloadTrashedIsNotFound(t *testing.T) {
	var mediaCalls int
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("alt") == "media" {
			mediaCalls++
			_, _ = w.Write([]byte("photo-bytes"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"trashed":true}`))
	})
	_, _, err := d.Download(context.Background(), "tok", "f1")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if mediaCalls != 0 {
		t.Fatalf("media calls = %d, want 0", mediaCalls)
	}
}

func TestDownloadNotFound(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"error":{"message":"gone"}}`, 404) })
	if _, _, err := d.Download(context.Background(), "tok", "f1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestDownloadUnauthorized(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"error":{"message":"bad"}}`, 401) })
	if _, _, err := d.Download(context.Background(), "tok", "f1"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestDownloadOtherStatusIncludesStatus(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"error":{"message":"boom"}}`, 500) })
	_, _, err := d.Download(context.Background(), "tok", "f1")
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v, want one mentioning 500", err)
	}
}

func TestTrashSetsTrashed(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PATCH" || r.URL.Path != "/drive/v3/files/f1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		var body struct{ Trashed bool }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if !body.Trashed {
			t.Error("trashed = false")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"f1"}`))
	})
	if err := d.Trash(context.Background(), "tok", "f1"); err != nil {
		t.Fatal(err)
	}
}

func TestTrashNotFound(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"error":{"message":"gone"}}`, 404) })
	if err := d.Trash(context.Background(), "tok", "f1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestTrashUnauthorized(t *testing.T) {
	d := fakeDrive(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"error":{"message":"bad"}}`, 401) })
	if err := d.Trash(context.Background(), "tok", "f1"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}
