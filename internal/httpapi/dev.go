package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"palla/internal/auth"
	"palla/internal/google"
)

// Dev-only routes, mounted when DEV_ROUTES=1. They exist to try things out
// locally (the browser→Drive upload spike) and are never enabled in production.

type uploadSessionRequest struct {
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
}

// devUploadSession opens a Drive resumable upload session in the user's Palla folder.
func (d Deps) devUploadSession(w http.ResponseWriter, r *http.Request) {
	var req uploadSessionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil ||
		req.Name == "" || req.MimeType == "" || req.Size <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	ctx := r.Context()
	userID := auth.UserID(ctx)

	token, err := d.Tokens.Access(ctx, userID)
	if errors.Is(err, google.ErrReconnect) {
		writeError(w, http.StatusConflict, "reconnect_required")
		return
	}
	if err != nil {
		slog.Error("access token", "err", err)
		writeError(w, http.StatusBadGateway, "google_unavailable")
		return
	}
	cred, err := d.Q.GetCredential(ctx, userID)
	if err != nil || cred.RootFolderID == nil {
		slog.Error("root folder", "err", err)
		writeError(w, http.StatusConflict, "reconnect_required")
		return
	}

	url, err := d.Drive.StartResumableUpload(ctx, token, google.UploadRequest{
		Name:     req.Name,
		MimeType: req.MimeType,
		ParentID: *cred.RootFolderID,
		Origin:   r.Header.Get("Origin"),
		Size:     req.Size,
	})
	switch {
	case errors.Is(err, google.ErrStorageFull):
		writeError(w, http.StatusInsufficientStorage, "storage_full")
	case errors.Is(err, google.ErrUnauthorized):
		writeError(w, http.StatusConflict, "reconnect_required")
	case err != nil:
		slog.Error("start resumable upload", "err", err)
		writeError(w, http.StatusBadGateway, "google_unavailable")
	default:
		writeJSON(w, http.StatusOK, map[string]string{"uploadUrl": url})
	}
}
