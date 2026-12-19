// Package account deletes a photographer's account.
package account

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/media"
)

// Service holds the account operations.
type Service struct {
	Q       *db.Queries
	Revoker interface {
		Revoke(ctx context.Context, userID uuid.UUID) error
	}
	Media *media.Store
}

// Delete removes the user and everything Palla keeps for them. The Google
// refresh token is revoked first; a failed revoke is logged and the delete
// goes on, since the token is useless once its row is gone. The user row
// cascades to sessions, credentials, galleries, photos, visitors and
// favorites. Their Drive is left untouched.
func (s *Service) Delete(ctx context.Context, userID uuid.UUID) error {
	// Listed before the delete: afterwards the cascade has removed them.
	galleryIDs, err := s.Q.ListGalleryIDsByOwner(ctx, userID)
	if err != nil {
		return fmt.Errorf("list galleries: %w", err)
	}
	if err := s.Revoker.Revoke(ctx, userID); err != nil {
		slog.Error("revoke google token on account delete", "user", userID, "err", err)
	}
	if err := s.Q.DeleteUser(ctx, userID); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	for _, id := range galleryIDs {
		if err := s.Media.RemoveGallery(id); err != nil {
			slog.Error("remove gallery copies on account delete", "user", userID, "gallery", id, "err", err)
		}
	}
	return nil
}
