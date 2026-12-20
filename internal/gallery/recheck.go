package gallery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/google"
)

// recheckAfter is how long a missing photo is left alone before the job looks
// at it again.
const recheckAfter = 24 * time.Hour

// driveHasFile reports whether the original is in the owner's Drive and not
// in the trash. Drive errors other than "not found" are returned as is
// (a rejected token as google.ErrReconnect).
func (s *Service) driveHasFile(ctx context.Context, token, fileID string) (bool, error) {
	info, err := s.Drive.GetFile(ctx, token, fileID)
	if errors.Is(err, google.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, mapDriveErr(fmt.Errorf("get file: %w", err))
	}
	return !info.Trashed, nil
}

func (s *Service) markChecked(ctx context.Context, photoID uuid.UUID, found bool) error {
	status := "missing"
	if found {
		status = "ready"
	}
	return s.Q.MarkPhotoChecked(ctx, db.MarkPhotoCheckedParams{ID: photoID, Status: status})
}

// RecheckMissing looks again at up to limit photos marked missing that have
// not been checked in the last 24 hours. One whose original is in Drive and
// not trashed becomes ready again. An owner whose Google access is revoked is
// skipped, as is any photo Drive could not answer for; those are tried again
// on a later run. It returns how many photos were restored.
func (s *Service) RecheckMissing(ctx context.Context, limit int) (restored int, err error) {
	before := time.Now().Add(-recheckAfter)
	rows, err := s.Q.ListMissingToCheck(ctx, db.ListMissingToCheckParams{Before: before, Limit: int32(limit)})
	if err != nil {
		return 0, err
	}
	tokens := map[uuid.UUID]string{}
	skipped := map[uuid.UUID]bool{}
	for _, r := range rows {
		if ctx.Err() != nil {
			return restored, ctx.Err()
		}
		if skipped[r.OwnerID] || r.DriveFileID == nil {
			continue
		}
		token, ok := tokens[r.OwnerID]
		if !ok {
			token, err = s.Tokens.Access(ctx, r.OwnerID)
			if err != nil {
				skipped[r.OwnerID] = true
				slog.Warn("recheck missing: owner skipped", "owner", r.OwnerID, "err", err)
				continue
			}
			tokens[r.OwnerID] = token
		}
		found, err := s.driveHasFile(ctx, token, *r.DriveFileID)
		if errors.Is(err, google.ErrReconnect) {
			skipped[r.OwnerID] = true
			slog.Warn("recheck missing: owner skipped", "owner", r.OwnerID, "err", err)
			continue
		}
		if err != nil {
			slog.Warn("recheck missing: drive failed", "photo", r.ID, "err", err)
			continue
		}
		if err := s.markChecked(ctx, r.ID, found); err != nil {
			return restored, fmt.Errorf("mark photo checked: %w", err)
		}
		if found {
			restored++
		}
	}
	return restored, nil
}

// RecheckPhoto looks again at one of the owner's photos right away. A missing
// photo whose original is in Drive and not trashed becomes ready; any other
// photo is returned unchanged. Another photographer's photo is ErrNotFound; a
// revoked Google access is google.ErrReconnect.
func (s *Service) RecheckPhoto(ctx context.Context, ownerID, photoID uuid.UUID) (db.Photo, error) {
	row, err := s.ownedPhoto(ctx, ownerID, photoID)
	if err != nil {
		return db.Photo{}, err
	}
	if row.Status != "missing" || row.DriveFileID == nil {
		return photoFromRow(row), nil
	}
	token, err := s.Tokens.Access(ctx, ownerID)
	if err != nil {
		return db.Photo{}, err
	}
	found, err := s.driveHasFile(ctx, token, *row.DriveFileID)
	if err != nil {
		return db.Photo{}, err
	}
	if err := s.markChecked(ctx, row.ID, found); err != nil {
		return db.Photo{}, fmt.Errorf("mark photo checked: %w", err)
	}
	row, err = s.ownedPhoto(ctx, ownerID, photoID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Photo{}, ErrNotFound
	}
	if err != nil {
		return db.Photo{}, err
	}
	return photoFromRow(row), nil
}
