package google

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"palla/internal/db"
	"palla/internal/secret"
)

// ErrReconnect means the photographer must sign in with Google again: the
// credential is missing, marked revoked, or Google rejected the refresh token.
var ErrReconnect = errors.New("google: reconnect required")

// refreshMargin is how long before expiry a cached access token is replaced.
const refreshMargin = 5 * time.Minute

// Tokens hands out access tokens for photographers, refreshing and caching them.
type Tokens struct {
	Q     *db.Queries
	Key   []byte
	OAuth *oauth2.Config
	Now   func() time.Time
}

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
		return "", fmt.Errorf("decrypt refresh token: %w", err)
	}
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
