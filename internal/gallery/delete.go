package gallery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/google"
)

// DeletePhoto removes one of the owner's photos: its original goes to the
// Drive trash, then the row and the web-sized copies are deleted. Another
// photographer's photo is ErrNotFound. If Drive can't be reached with the
// owner's access, nothing is deleted.
func (s *Service) DeletePhoto(ctx context.Context, ownerID, photoID uuid.UUID) error {
	p, err := s.Q.GetOwnedPhoto(ctx, db.GetOwnedPhotoParams{ID: photoID, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	// A photo still uploading has no Drive file to trash.
	if p.DriveFileID != nil && *p.DriveFileID != "" {
		if err := s.trash(ctx, ownerID, *p.DriveFileID); err != nil {
			return err
		}
	}
	if err := s.Q.DeletePhoto(ctx, p.ID); err != nil {
		return fmt.Errorf("delete photo row: %w", err)
	}
	if err := s.Media.RemovePhoto(p.GalleryID, p.ID); err != nil {
		slog.Error("remove photo copies", "gallery", p.GalleryID, "photo", p.ID, "err", err)
	}
	return nil
}

// DeleteGallery removes one of the owner's galleries: its Drive folder goes
// to the trash, then the row (photos, visitors and favorites cascade) and the
// gallery's web-sized copies are deleted. Another photographer's gallery is
// ErrNotFound. If Drive can't be reached with the owner's access, nothing is
// deleted.
func (s *Service) DeleteGallery(ctx context.Context, ownerID, galleryID uuid.UUID) error {
	g, err := s.Q.GetGallery(ctx, db.GetGalleryParams{ID: galleryID, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if g.DriveFolderID != "" {
		if err := s.trash(ctx, ownerID, g.DriveFolderID); err != nil {
			return err
		}
	}
	n, err := s.Q.DeleteGallery(ctx, db.DeleteGalleryParams{ID: g.ID, OwnerID: ownerID})
	if err != nil {
		return fmt.Errorf("delete gallery row: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if err := s.Media.RemoveGallery(g.ID); err != nil {
		slog.Error("remove gallery copies", "gallery", g.ID, "err", err)
	}
	return nil
}

// trash moves a file or folder in the owner's Drive to the trash. One Drive
// no longer has counts as done; a revoked credential or rejected token is
// google.ErrReconnect.
func (s *Service) trash(ctx context.Context, ownerID uuid.UUID, fileID string) error {
	token, err := s.Tokens.Access(ctx, ownerID)
	if err != nil {
		return err
	}
	err = s.Drive.Trash(ctx, token, fileID)
	if errors.Is(err, google.ErrNotFound) {
		return nil
	}
	if err != nil {
		return mapDriveErr(fmt.Errorf("trash in drive: %w", err))
	}
	return nil
}
