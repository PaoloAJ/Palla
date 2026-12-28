// Package google talks to Google OAuth and the Drive API.
package google

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/oauth2"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
)

const folderMime = "application/vnd.google-apps.folder"

var (
	// ErrUnauthorized means Google rejected the access token.
	ErrUnauthorized = errors.New("google: unauthorized")
	// ErrStorageFull means the photographer's Drive has no space left.
	ErrStorageFull = errors.New("google: drive storage quota exceeded")
	// ErrNotFound means Drive has no such file, or the token can't see it.
	ErrNotFound = errors.New("google: not found")
)

// httpClient makes every call to Google.
var httpClient = newHTTPClient(30 * time.Second)

// newHTTPClient returns a client that gives up on a server that stops
// answering. It has no overall timeout, because streaming an original may
// rightly take many minutes: only the wait for a response to start is bounded,
// and a connection that has gone quiet is pinged and dropped if it is dead.
func newHTTPClient(answer time.Duration) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = answer
	t.HTTP2 = &http.HTTP2Config{SendPingTimeout: answer, PingTimeout: 15 * time.Second}
	return &http.Client{Transport: t}
}

// Drive is a minimal Drive client acting on behalf of one access token per call.
type Drive struct {
	HTTP       *http.Client
	APIBase    string // e.g. https://www.googleapis.com/drive/v3/
	UploadBase string // e.g. https://www.googleapis.com/upload/drive/v3/
}

// NewDrive returns a client pointed at Google's production endpoints.
func NewDrive() *Drive {
	return &Drive{
		HTTP:       httpClient,
		APIBase:    "https://www.googleapis.com/drive/v3/",
		UploadBase: "https://www.googleapis.com/upload/drive/v3/",
	}
}

func (d *Drive) service(ctx context.Context, accessToken string) (*drive.Service, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, d.HTTP)
	client := oauth2.NewClient(ctx, oauth2.StaticTokenSource(&oauth2.Token{AccessToken: accessToken}))
	return drive.NewService(ctx, option.WithHTTPClient(client), option.WithEndpoint(d.APIBase))
}

// CreateFolder creates a folder under parentID ("" means the root of My Drive) and returns its ID.
func (d *Drive) CreateFolder(ctx context.Context, accessToken, name, parentID string) (string, error) {
	svc, err := d.service(ctx, accessToken)
	if err != nil {
		return "", err
	}
	f := &drive.File{Name: name, MimeType: folderMime}
	if parentID != "" {
		f.Parents = []string{parentID}
	}
	created, err := svc.Files.Create(f).Fields("id").Context(ctx).Do()
	if err != nil {
		return "", mapAPIError(err)
	}
	return created.Id, nil
}

// FolderUsable reports whether the folder still exists and is not in the trash.
func (d *Drive) FolderUsable(ctx context.Context, accessToken, id string) (bool, error) {
	svc, err := d.service(ctx, accessToken)
	if err != nil {
		return false, err
	}
	f, err := svc.Files.Get(id).Fields("id", "trashed").Context(ctx).Do()
	if err != nil {
		var gerr *googleapi.Error
		if errors.As(err, &gerr) && gerr.Code == http.StatusNotFound {
			return false, nil
		}
		return false, mapAPIError(err)
	}
	return !f.Trashed, nil
}

// FileInfo is the subset of Drive file metadata the app reads.
type FileInfo struct {
	ID      string
	Size    int64
	Parents []string
	Trashed bool
}

// GetFile fetches a file's id, size, parents and trashed flag.
func (d *Drive) GetFile(ctx context.Context, accessToken, id string) (FileInfo, error) {
	svc, err := d.service(ctx, accessToken)
	if err != nil {
		return FileInfo{}, err
	}
	f, err := svc.Files.Get(id).Fields("id", "size", "parents", "trashed").Context(ctx).Do()
	if err != nil {
		return FileInfo{}, mapAPIError(err)
	}
	return FileInfo{ID: f.Id, Size: f.Size, Parents: f.Parents, Trashed: f.Trashed}, nil
}

// Download opens a file's content. The caller closes the returned body. The size
// is the response's Content-Length, or -1 when Drive didn't send one. A trashed
// file is ErrNotFound: Drive still serves its bytes by ID, but the photographer
// deleted it.
func (d *Drive) Download(ctx context.Context, accessToken, id string) (io.ReadCloser, int64, error) {
	svc, err := d.service(ctx, accessToken)
	if err != nil {
		return nil, 0, err
	}
	meta, err := svc.Files.Get(id).Fields("trashed").Context(ctx).Do()
	if err != nil {
		return nil, 0, mapAPIError(err)
	}
	if meta.Trashed {
		return nil, 0, fmt.Errorf("%w: file %s is in the trash", ErrNotFound, id)
	}
	resp, err := svc.Files.Get(id).Context(ctx).Download()
	if err != nil {
		return nil, 0, mapAPIError(err)
	}
	return resp.Body, resp.ContentLength, nil
}

// Trash moves a file or folder to the Drive trash.
func (d *Drive) Trash(ctx context.Context, accessToken, id string) error {
	svc, err := d.service(ctx, accessToken)
	if err != nil {
		return err
	}
	if _, err := svc.Files.Update(id, &drive.File{Trashed: true}).Fields("id").Context(ctx).Do(); err != nil {
		return mapAPIError(err)
	}
	return nil
}

// UploadRequest describes a file the browser is about to upload.
type UploadRequest struct {
	Name, MimeType, ParentID string
	// Origin is the browser's origin; Drive needs it to allow the cross-origin upload.
	Origin string
	Size   int64
}

// StartResumableUpload opens a Drive resumable upload session and returns its URL.
// The Go Drive client handles uploads internally and doesn't expose this URL, so
// the session is opened with a plain HTTP request.
func (d *Drive) StartResumableUpload(ctx context.Context, accessToken string, req UploadRequest) (string, error) {
	meta, err := json.Marshal(map[string]any{"name": req.Name, "parents": []string{req.ParentID}})
	if err != nil {
		return "", err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost,
		d.UploadBase+"files?uploadType=resumable&fields=id,name,size", bytes.NewReader(meta))
	if err != nil {
		return "", err
	}
	r.Header.Set("Authorization", "Bearer "+accessToken)
	r.Header.Set("Content-Type", "application/json; charset=UTF-8")
	r.Header.Set("X-Upload-Content-Type", req.MimeType)
	r.Header.Set("X-Upload-Content-Length", strconv.FormatInt(req.Size, 10))
	if req.Origin != "" {
		r.Header.Set("Origin", req.Origin)
	}
	resp, err := d.HTTP.Do(r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return "", mapStatus(resp.StatusCode, body)
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", errors.New("google: resumable session response had no Location header")
	}
	return loc, nil
}

func mapAPIError(err error) error {
	var gerr *googleapi.Error
	if !errors.As(err, &gerr) {
		return err
	}
	if gerr.Code == http.StatusUnauthorized {
		return fmt.Errorf("%w: %v", ErrUnauthorized, err)
	}
	if gerr.Code == http.StatusNotFound {
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	for _, item := range gerr.Errors {
		if item.Reason == "storageQuotaExceeded" {
			return fmt.Errorf("%w: %v", ErrStorageFull, err)
		}
	}
	return err
}

func mapStatus(status int, body []byte) error {
	var parsed struct {
		Error struct {
			Message string
			Errors  []struct{ Reason string }
		}
	}
	_ = json.Unmarshal(body, &parsed)
	if status == http.StatusUnauthorized {
		return fmt.Errorf("%w: %s", ErrUnauthorized, parsed.Error.Message)
	}
	if status == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrNotFound, parsed.Error.Message)
	}
	for _, e := range parsed.Error.Errors {
		if e.Reason == "storageQuotaExceeded" {
			return fmt.Errorf("%w: %s", ErrStorageFull, parsed.Error.Message)
		}
	}
	return fmt.Errorf("google: drive returned %d: %s", status, parsed.Error.Message)
}
