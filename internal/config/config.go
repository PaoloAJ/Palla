// Package config loads Palla's settings from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
)

type Config struct {
	PublicURL          *url.URL
	ListenAddr         string
	DatabaseURL        string
	MediaDir           string
	GoogleClientID     string
	GoogleClientSecret string
	DriveRootName      string
	TokenKey           []byte
	CookieKey          []byte
	DevRoutes          bool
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
		TokenKey:           key("TOKEN_ENCRYPTION_KEY", 32, 0),
		CookieKey:          key("COOKIE_SIGNING_KEY", 0, 32),
		DevRoutes:          getenv("DEV_ROUTES") == "1",
	}
	if raw := require("PUBLIC_URL"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("PUBLIC_URL must be an absolute http(s) URL, got %q", raw))
		} else {
			c.PublicURL = u
		}
	}
	return c, errors.Join(errs...)
}
