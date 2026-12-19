package google

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"palla/internal/db"
)

// RootFolders is the part of the Drive client EnsureRootFolder needs.
type RootFolders interface {
	FolderUsable(ctx context.Context, accessToken, id string) (bool, error)
	CreateFolder(ctx context.Context, accessToken, name, parentID string) (string, error)
}

// EnsureRootFolder returns the user's usable root folder ID. If the stored folder
// is unset, missing or trashed, it creates a new one in My Drive and stores it.
func EnsureRootFolder(ctx context.Context, q *db.Queries, d RootFolders, userID uuid.UUID, accessToken, rootName string) (string, error) {
	cred, err := q.GetCredential(ctx, userID)
	if err != nil {
		return "", err
	}
	if cred.RootFolderID != nil {
		ok, err := d.FolderUsable(ctx, accessToken, *cred.RootFolderID)
		if err != nil {
			return "", fmt.Errorf("check root folder: %w", err)
		}
		if ok {
			return *cred.RootFolderID, nil
		}
	}
	id, err := d.CreateFolder(ctx, accessToken, rootName, "")
	if err != nil {
		return "", fmt.Errorf("create root folder: %w", err)
	}
	if err := q.SetRootFolder(ctx, db.SetRootFolderParams{UserID: userID, RootFolderID: &id}); err != nil {
		return "", err
	}
	return id, nil
}
