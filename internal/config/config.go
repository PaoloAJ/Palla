// Package config loads Palla's settings from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type Config struct {
	PublicURL          *url.URL
	ListenAddr         string
	DatabaseURL        string
	MediaDir           string
	GoogleClientID     string
	GoogleClientSecret string
	DriveRootName      string
	// ContactEmail is shown on the privacy page; empty leaves it out.
	ContactEmail string
	// SourceURL is the address of the source code, which the landing page links
	// to; empty leaves the links out.
	SourceURL string
	// StorageLimit is how many bytes of web copies each photographer may keep;
	// zero means no limit.
	StorageLimit int64
	// UnlimitedEmails are the Google accounts, in lower case, that StorageLimit
	// doesn't apply to.
	UnlimitedEmails []string
	TokenKey        []byte
	CookieKey       []byte
	// WebDev makes client pages load their script and styles from the Vite
	// dev server instead of the embedded build (make dev-api sets it).
	WebDev bool
}

// SecureCookies reports whether cookies should carry the Secure flag.
func (c Config) SecureCookies() bool {
	return c.PublicURL != nil && c.PublicURL.Scheme == "https"
}

// Load reads the configuration using getenv (usually os.Getenv).
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	require := func(name string) string {
		v := getenv(name)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
		return v
	}
	withDefault := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return def
	}
	key := func(name string, exact, min int) []byte {
		raw := require(name)
		if raw == "" {
			return nil
		}
		b, err := base64.StdEncoding.DecodeString(raw)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s must be base64: %w", name, err))
		case exact > 0 && len(b) != exact:
			errs = append(errs, fmt.Errorf("%s must decode to exactly %d bytes, got %d", name, exact, len(b)))
		case min > 0 && len(b) < min:
			errs = append(errs, fmt.Errorf("%s must decode to at least %d bytes, got %d", name, min, len(b)))
		}
		return b
	}

	c := Config{
		ListenAddr:         withDefault("LISTEN_ADDR", "127.0.0.1:8080"),
		DatabaseURL:        require("DATABASE_URL"),
		MediaDir:           require("MEDIA_DIR"),
		GoogleClientID:     require("GOOGLE_CLIENT_ID"),
		GoogleClientSecret: require("GOOGLE_CLIENT_SECRET"),
		DriveRootName:      withDefault("DRIVE_ROOT_NAME", "Palla"),
		ContactEmail:       getenv("CONTACT_EMAIL"),
		TokenKey:           key("TOKEN_ENCRYPTION_KEY", 32, 0),
		CookieKey:          key("COOKIE_SIGNING_KEY", 0, 32),
	}
	if raw := require("PUBLIC_URL"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("PUBLIC_URL must be an absolute http(s) URL, got %q", raw))
		} else {
			c.PublicURL = u
		}
	}
	if raw := getenv("SOURCE_URL"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("SOURCE_URL must be an absolute http(s) URL, got %q", raw))
		} else {
			c.SourceURL = raw
		}
	}
	// Counted as disks and Google Drive are sold: a GB is a billion bytes.
	raw := withDefault("STORAGE_LIMIT_GB", "5")
	if gb, err := strconv.ParseInt(raw, 10, 64); err != nil || gb < 0 || gb > 1_000_000 {
		errs = append(errs, fmt.Errorf("STORAGE_LIMIT_GB must be a whole number, or 0 for no limit, got %q", raw))
	} else {
		c.StorageLimit = gb * 1_000_000_000
	}
	for email := range strings.SplitSeq(getenv("UNLIMITED_EMAILS"), ",") {
		email = strings.ToLower(strings.TrimSpace(email))
		switch {
		case email == "":
		case !strings.Contains(email, "@") || strings.ContainsAny(email, " ;"):
			errs = append(errs, fmt.Errorf("UNLIMITED_EMAILS must be email addresses separated by commas, got %q", email))
		default:
			c.UnlimitedEmails = append(c.UnlimitedEmails, email)
		}
	}
	if raw := getenv("WEB_DEV"); raw != "" {
		on, err := strconv.ParseBool(raw)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("WEB_DEV must be true or false, got %q", raw))
		case on && c.SecureCookies():
			// The Vite dev server only runs locally, behind an http PUBLIC_URL.
			errs = append(errs, errors.New("WEB_DEV is for local development and can't be set with an https PUBLIC_URL"))
		default:
			c.WebDev = on
		}
	}
	return c, errors.Join(errs...)
}
