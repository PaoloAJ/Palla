package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// maxConfirmBody caps the account delete body; it only carries an email.
const maxConfirmBody = 4 << 10

// deleteAccount deletes the signed-in photographer's account. The body must
// name the account's email, typed by the photographer, so a stray request
// can't delete it.
func (d Deps) deleteAccount(c *gin.Context) {
	ctx := c.Request.Context()
	var req struct {
		Confirm string `json:"confirm"`
	}
	body := http.MaxBytesReader(c.Writer, c.Request.Body, maxConfirmBody)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		abortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	uid := currentUser(c)
	u, err := d.Q.GetUser(ctx, uid)
	if err != nil {
		slog.Error("get user", "err", err)
		abortJSON(c, http.StatusInternalServerError, "internal")
		return
	}
	confirm := strings.TrimSpace(req.Confirm)
	if confirm == "" || !strings.EqualFold(confirm, u.Email) {
		abortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := d.Accounts.Delete(ctx, uid); err != nil {
		slog.Error("delete account", "err", err)
		abortJSON(c, http.StatusInternalServerError, "internal")
		return
	}
	// The session row went with the user; End clears the cookie and its
	// delete of the already-gone row is a no-op.
	if err := d.Sessions.End(ctx, c.Writer, c.Request); err != nil {
		slog.Error("end session after account delete", "err", err)
	}
	c.Status(http.StatusNoContent)
}
