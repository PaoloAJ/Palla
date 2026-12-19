// Package gallerytest provides in-memory fakes of the Drive and token
// dependencies of the gallery service.
package gallerytest

import (
	"context"
	"fmt"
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
