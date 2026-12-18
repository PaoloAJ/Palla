package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"palla/internal/google"
)

// Dev-only routes, mounted when DEV_ROUTES=1. They exist to try things out
// locally (the browser→Drive upload spike) and are never enabled in production.

type uploadSessionRequest struct {
	Name     string `json:"name" binding:"required"`
	MimeType string `json:"mimeType" binding:"required"`
	Size     int64  `json:"size" binding:"required,gt=0"`
}

// devUploadSession opens a Drive resumable upload session in the user's Palla folder.
func (d Deps) devUploadSession(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var req uploadSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	ctx := c.Request.Context()
	userID := currentUser(c)

	token, err := d.Tokens.Access(ctx, userID)
	if errors.Is(err, google.ErrReconnect) {
		abortJSON(c, http.StatusConflict, "reconnect_required")
		return
	}
	if err != nil {
		slog.Error("access token", "err", err)
		abortJSON(c, http.StatusBadGateway, "google_unavailable")
		return
	}
	cred, err := d.Q.GetCredential(ctx, userID)
	if err != nil || cred.RootFolderID == nil {
		slog.Error("root folder", "err", err)
		abortJSON(c, http.StatusConflict, "reconnect_required")
		return
	}

	url, err := d.Drive.StartResumableUpload(ctx, token, google.UploadRequest{
		Name:     req.Name,
		MimeType: req.MimeType,
		ParentID: *cred.RootFolderID,
		Origin:   c.GetHeader("Origin"),
		Size:     req.Size,
	})
	switch {
	case errors.Is(err, google.ErrStorageFull):
		abortJSON(c, http.StatusInsufficientStorage, "storage_full")
	case errors.Is(err, google.ErrUnauthorized):
		abortJSON(c, http.StatusConflict, "reconnect_required")
	case err != nil:
		slog.Error("start resumable upload", "err", err)
		abortJSON(c, http.StatusBadGateway, "google_unavailable")
	default:
		c.JSON(http.StatusOK, gin.H{"uploadUrl": url})
	}
}
