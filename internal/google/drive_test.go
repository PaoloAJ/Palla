package google

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
