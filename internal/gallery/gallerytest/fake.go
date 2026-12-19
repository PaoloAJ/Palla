// Package gallerytest provides in-memory fakes of the Drive and token
// dependencies of the gallery service.
package gallerytest

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/google/uuid"

	"palla/internal/google"
)

// Folder is a folder held by FakeDrive.
type Folder struct {
	Name    string
	Parent  string
	Trashed bool
}

// FakeDrive is an in-memory Drive, safe for concurrent use. Tests may set its
// exported fields before use; once calls are in flight, hold Mu to read them.
type FakeDrive struct {
	Mu       sync.Mutex
	Folders  map[string]Folder
	Files    map[string]google.FileInfo
	Sessions []google.UploadRequest
	StartErr error
	nextID   int

	// Contents holds file bytes by ID for Download.
	Contents map[string][]byte
	// Downloads lists the IDs passed to Download, in call order.
	Downloads []string
	// DownloadErr makes Download fail for an ID.
	DownloadErr map[string]error
	// Trashed lists the IDs passed to a successful Trash, in call order.
	Trashed []string
	// TrashErr makes every Trash call fail.
	TrashErr error
}

func (f *FakeDrive) Download(ctx context.Context, accessToken, id string) (io.ReadCloser, int64, error) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	f.Downloads = append(f.Downloads, id)
	if err := f.DownloadErr[id]; err != nil {
		return nil, 0, err
	}
	data, ok := f.Contents[id]
	if !ok {
		return nil, 0, fmt.Errorf("file %s: %w", id, google.ErrNotFound)
	}
	return io.NopCloser(bytes.NewReader(data)), int64(len(data)), nil
}

func (f *FakeDrive) Trash(ctx context.Context, accessToken, id string) error {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	if f.TrashErr != nil {
		return f.TrashErr
	}
	f.Trashed = append(f.Trashed, id)
	return nil
}

func (f *FakeDrive) FolderUsable(ctx context.Context, accessToken, id string) (bool, error) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	folder, ok := f.Folders[id]
	return ok && !folder.Trashed, nil
}

func (f *FakeDrive) CreateFolder(ctx context.Context, accessToken, name, parentID string) (string, error) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	f.nextID++
	id := fmt.Sprintf("folder-%d", f.nextID)
	if f.Folders == nil {
		f.Folders = map[string]Folder{}
	}
	f.Folders[id] = Folder{Name: name, Parent: parentID}
	return id, nil
}

func (f *FakeDrive) GetFile(ctx context.Context, accessToken, id string) (google.FileInfo, error) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	info, ok := f.Files[id]
	if !ok {
		return google.FileInfo{}, fmt.Errorf("file %s: %w", id, google.ErrNotFound)
	}
	return info, nil
}

func (f *FakeDrive) StartResumableUpload(ctx context.Context, accessToken string, req google.UploadRequest) (string, error) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	if f.StartErr != nil {
		return "", f.StartErr
	}
	f.Sessions = append(f.Sessions, req)
	return fmt.Sprintf("https://upload.example/%d", len(f.Sessions)), nil
}

// FakeTokens returns a fixed access token, or Err.
type FakeTokens struct {
	Token string
	Err   error
}

func (f *FakeTokens) Access(ctx context.Context, userID uuid.UUID) (string, error) {
	return f.Token, f.Err
}
