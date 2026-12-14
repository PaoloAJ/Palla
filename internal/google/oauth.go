package google

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
	googleoauth "golang.org/x/oauth2/google"

	"palla/internal/auth"
	"palla/internal/db"
	"palla/internal/secret"
)

const (
	stateCookie        = "palla_oauth_state"
	stateMaxAge        = 600
	DefaultUserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"
	scopeDriveFile     = "https://www.googleapis.com/auth/drive.file"
)

// NewOAuthConfig returns the OAuth client config. Palla only ever asks for drive.file.
func NewOAuthConfig(clientID, clientSecret, publicURL string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Endpoint:     googleoauth.Endpoint,
		RedirectURL:  strings.TrimRight(publicURL, "/") + "/auth/google/callback",
		Scopes:       []string{"openid", "email", "profile", scopeDriveFile},
	}
}

// SignIn handles "Sign in with Google" for photographers.
type SignIn struct {
	OAuth       *oauth2.Config
	UserInfoURL string
	Q           *db.Queries
	Key         []byte
	Drive       *Drive
	Sessions    *auth.Sessions
	RootName    string
	Secure      bool
}

// Start redirects to Google's consent screen (GET /auth/google).
func (s *SignIn) Start(w http.ResponseWriter, r *http.Request) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	state := base64.RawURLEncoding.EncodeToString(raw)
	http.SetCookie(w, s.stateCookie(state, stateMaxAge))
	url := s.OAuth.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"))
	http.Redirect(w, r, url, http.StatusFound)
}

// Callback finishes sign-in (GET /auth/google/callback).
func (s *SignIn) Callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		code := "google_error"
		if e == "access_denied" {
			code = "access_denied"
		}
		http.SetCookie(w, s.stateCookie("", -1))
		http.Redirect(w, r, "/?auth_error="+code, http.StatusFound)
		return
	}

	c, err := r.Cookie(stateCookie)
	if err != nil || c.Value == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(q.Get("state"))) != 1 {
		writeJSONError(w, http.StatusBadRequest, "invalid_state")
		return
	}
	http.SetCookie(w, s.stateCookie("", -1))

	userID, err := s.complete(r.Context(), q.Get("code"))
	if errors.Is(err, errNoRefreshToken) {
		http.Redirect(w, r, "/?auth_error=no_refresh_token", http.StatusFound)
		return
	}
	if errors.Is(err, errNoDriveAccess) {
		http.Redirect(w, r, "/?auth_error=drive_access_required", http.StatusFound)
		return
	}
	if err == nil {
		err = s.Sessions.Start(r.Context(), w, userID)
	}
	if err != nil {
		slog.Error("google sign-in failed", "err", err)
		http.Redirect(w, r, "/?auth_error=sign_in_failed", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

var (
	errNoRefreshToken = errors.New("google: no refresh token granted")
	// errNoDriveAccess means the user unticked Drive access on the consent screen.
	errNoDriveAccess = errors.New("google: drive access not granted")
)

// grantedDrive reports whether the token response includes the drive.file scope.
func grantedDrive(tok *oauth2.Token) bool {
	scope, _ := tok.Extra("scope").(string)
	for _, s := range strings.Fields(scope) {
		if s == scopeDriveFile {
			return true
		}
	}
	return false
}

// complete exchanges the code, records the user and credential, and makes sure
// the Palla root folder exists in their Drive.
func (s *SignIn) complete(ctx context.Context, code string) (uuid.UUID, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.Drive.HTTP)
	tok, err := s.OAuth.Exchange(ctx, code)
	if err != nil {
		return uuid.Nil, fmt.Errorf("exchange code: %w", err)
	}
	// Check before writing anything: a token without Drive access must never
	// replace a returning user's working one.
	if !grantedDrive(tok) {
		return uuid.Nil, errNoDriveAccess
	}
	info, err := s.userInfo(ctx, tok.AccessToken)
	if err != nil {
		return uuid.Nil, err
	}
	user, err := s.Q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: info.Sub, Email: info.Email, Name: info.Name})
	if err != nil {
		return uuid.Nil, err
	}

	if tok.RefreshToken != "" {
		enc, err := secret.Encrypt(s.Key, []byte(tok.RefreshToken))
		if err != nil {
			return uuid.Nil, err
		}
		if err := s.Q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: user.ID, RefreshToken: enc}); err != nil {
			return uuid.Nil, err
		}
	} else if cred, err := s.Q.GetCredential(ctx, user.ID); errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, errNoRefreshToken
	} else if err != nil {
		return uuid.Nil, err
	} else if cred.Status == "revoked" {
		// The stored token no longer works and Google gave no new one.
		return uuid.Nil, errNoRefreshToken
	}

	// Cache the access token we just received so the next Drive call needn't refresh.
	if enc, err := secret.Encrypt(s.Key, []byte(tok.AccessToken)); err == nil && !tok.Expiry.IsZero() {
		expires := tok.Expiry
		if err := s.Q.CacheAccessToken(ctx, db.CacheAccessTokenParams{UserID: user.ID, AccessToken: enc, AccessExpires: &expires}); err != nil {
			return uuid.Nil, err
		}
	}

	if err := s.ensureRootFolder(ctx, user.ID, tok.AccessToken); err != nil {
		return uuid.Nil, err
	}
	return user.ID, nil
}

func (s *SignIn) ensureRootFolder(ctx context.Context, userID uuid.UUID, accessToken string) error {
	cred, err := s.Q.GetCredential(ctx, userID)
	if err != nil {
		return err
	}
	if cred.RootFolderID != nil {
		ok, err := s.Drive.FolderUsable(ctx, accessToken, *cred.RootFolderID)
		if err != nil {
			return fmt.Errorf("check root folder: %w", err)
		}
		if ok {
			return nil
		}
	}
	id, err := s.Drive.CreateFolder(ctx, accessToken, s.RootName, "")
	if err != nil {
		return fmt.Errorf("create root folder: %w", err)
	}
	return s.Q.SetRootFolder(ctx, db.SetRootFolderParams{UserID: userID, RootFolderID: &id})
}

type userInfo struct {
	Sub   string `json:"sub"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

func (s *SignIn) userInfo(ctx context.Context, accessToken string) (userInfo, error) {
	var info userInfo
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.UserInfoURL, nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.Drive.HTTP.Do(req)
	if err != nil {
		return info, fmt.Errorf("userinfo: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return info, fmt.Errorf("userinfo: status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return info, fmt.Errorf("userinfo: %w", err)
	}
	if info.Sub == "" || info.Email == "" {
		return info, errors.New("userinfo: missing sub or email")
	}
	return info, nil
}

func (s *SignIn) stateCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     stateCookie,
		Value:    value,
		Path:     "/auth/google",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func writeJSONError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}
