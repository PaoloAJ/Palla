package google

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"palla/internal/db"
	"palla/internal/secret"
)

// ErrReconnect means the photographer must sign in with Google again: the
// credential is missing, marked revoked or unreadable, or Google rejected the
// refresh token.
var ErrReconnect = errors.New("google: reconnect required")

// refreshMargin is how long before expiry a cached access token is replaced.
const refreshMargin = 5 * time.Minute

// Tokens hands out access tokens for photographers, refreshing and caching them.
type Tokens struct {
	Q     *db.Queries
	Key   []byte
	OAuth *oauth2.Config
	Now   func() time.Time
	// RevokeURL is Google's token revocation endpoint; empty means production.
	RevokeURL string
	// RevokeTimeout bounds the revoke call; zero means defaultRevokeTimeout.
	RevokeTimeout time.Duration
}

const defaultRevokeTimeout = 10 * time.Second

const defaultRevokeURL = "https://oauth2.googleapis.com/revoke"

func (t *Tokens) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

// Access returns a valid access token for userID.
func (t *Tokens) Access(ctx context.Context, userID uuid.UUID) (string, error) {
	cred, err := t.Q.GetCredential(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrReconnect
	}
	if err != nil {
		return "", err
	}
	if cred.Status == "revoked" {
		return "", ErrReconnect
	}
	if cred.AccessToken != nil && cred.AccessExpires != nil && cred.AccessExpires.After(t.now().Add(refreshMargin)) {
		if pt, err := secret.Decrypt(t.Key, cred.AccessToken); err == nil {
			return string(pt), nil
		}
		// An undecryptable cache entry (e.g. after a key rotation) just triggers a refresh.
	}

	refresh, err := secret.Decrypt(t.Key, cred.RefreshToken)
	if err != nil {
		// The key changed, or a backup was restored without it. Signing in
		// again stores a token this key can read. The credential isn't marked
		// revoked, so putting the old key back also fixes it.
		slog.Error("stored google token can't be decrypted; is TOKEN_ENCRYPTION_KEY the one it was saved with?", "user", userID)
		return "", fmt.Errorf("%w: decrypt refresh token: %w", ErrReconnect, err)
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, httpClient)
	tok, err := t.OAuth.TokenSource(ctx, &oauth2.Token{RefreshToken: string(refresh)}).Token()
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
			if serr := t.Q.SetCredentialStatus(ctx, db.SetCredentialStatusParams{UserID: userID, Status: "revoked"}); serr != nil {
				return "", serr
			}
			return "", ErrReconnect
		}
		return "", fmt.Errorf("refresh google token: %w", err)
	}

	enc, err := secret.Encrypt(t.Key, []byte(tok.AccessToken))
	if err != nil {
		return "", err
	}
	expires := tok.Expiry
	if expires.IsZero() {
		expires = t.now().Add(time.Hour)
	}
	if err := t.Q.CacheAccessToken(ctx, db.CacheAccessTokenParams{UserID: userID, AccessToken: enc, AccessExpires: &expires}); err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

// Revoke asks Google to revoke the user's refresh token. A missing credential or
// a token Google already considers invalid counts as success.
func (t *Tokens) Revoke(ctx context.Context, userID uuid.UUID) error {
	cred, err := t.Q.GetCredential(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	refresh, err := secret.Decrypt(t.Key, cred.RefreshToken)
	if err != nil {
		return fmt.Errorf("decrypt refresh token: %w", err)
	}
	timeout := t.RevokeTimeout
	if timeout == 0 {
		timeout = defaultRevokeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	endpoint := t.RevokeURL
	if endpoint == "" {
		endpoint = defaultRevokeURL
	}
	form := url.Values{"token": {string(refresh)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		// The request error can embed the URL but not the form body.
		return fmt.Errorf("revoke google token: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	if resp.StatusCode == http.StatusBadRequest {
		var parsed struct{ Error string }
		if json.Unmarshal(body, &parsed) == nil && parsed.Error == "invalid_token" {
			return nil
		}
	}
	return fmt.Errorf("revoke google token: google returned %d", resp.StatusCode)
}
