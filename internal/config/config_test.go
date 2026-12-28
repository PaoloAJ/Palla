package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func validEnv() map[string]string {
	return map[string]string{
		"PUBLIC_URL":           "https://gallery.example.com",
		"DATABASE_URL":         "postgres://localhost/palla_test",
		"MEDIA_DIR":            "/tmp/media",
		"GOOGLE_CLIENT_ID":     "cid",
		"GOOGLE_CLIENT_SECRET": "csecret",
		"TOKEN_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"COOKIE_SIGNING_KEY":   base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
}

func getenv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(getenv(validEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.ListenAddr != "127.0.0.1:8080" {
		t.Errorf("ListenAddr = %q, want 127.0.0.1:8080", c.ListenAddr)
	}
	if c.DriveRootName != "Palla" {
		t.Errorf("DriveRootName = %q, want Palla", c.DriveRootName)
	}
	if len(c.TokenKey) != 32 {
		t.Errorf("TokenKey len = %d, want 32", len(c.TokenKey))
	}
}

func TestLoadMissingRequired(t *testing.T) {
	required := []string{"PUBLIC_URL", "DATABASE_URL", "MEDIA_DIR", "GOOGLE_CLIENT_ID",
		"GOOGLE_CLIENT_SECRET", "TOKEN_ENCRYPTION_KEY", "COOKIE_SIGNING_KEY"}
	for _, name := range required {
		t.Run(name, func(t *testing.T) {
			env := validEnv()
			delete(env, name)
			_, err := Load(getenv(env))
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v, want error mentioning %s", err, name)
			}
		})
	}
}

func TestLoadKeyLengths(t *testing.T) {
	env := validEnv()
	env["TOKEN_ENCRYPTION_KEY"] = base64.StdEncoding.EncodeToString(make([]byte, 31))
	if _, err := Load(getenv(env)); err == nil || !strings.Contains(err.Error(), "TOKEN_ENCRYPTION_KEY") {
		t.Errorf("31-byte token key: err = %v", err)
	}
	env = validEnv()
	env["COOKIE_SIGNING_KEY"] = base64.StdEncoding.EncodeToString(make([]byte, 16))
	if _, err := Load(getenv(env)); err == nil || !strings.Contains(err.Error(), "COOKIE_SIGNING_KEY") {
		t.Errorf("16-byte cookie key: err = %v", err)
	}
}

func TestSecureCookies(t *testing.T) {
	env := validEnv()
	c, _ := Load(getenv(env))
	if !c.SecureCookies() {
		t.Error("https PUBLIC_URL: SecureCookies() = false")
	}
	env["PUBLIC_URL"] = "http://localhost:5173"
	c, _ = Load(getenv(env))
	if c.SecureCookies() {
		t.Error("http PUBLIC_URL: SecureCookies() = true")
	}
}

func TestLoadRejectsBadPublicURL(t *testing.T) {
	for _, raw := range []string{"localhost:5173", "ftp://gallery.example.com", "https://", "gallery.example.com"} {
		env := validEnv()
		env["PUBLIC_URL"] = raw
		_, err := Load(getenv(env))
		if err == nil || !strings.Contains(err.Error(), "PUBLIC_URL") {
			t.Errorf("PUBLIC_URL=%q: err = %v, want a PUBLIC_URL error", raw, err)
		}
	}
}

func TestSourceURL(t *testing.T) {
	env := validEnv()
	if c, err := Load(getenv(env)); err != nil || c.SourceURL != "" {
		t.Errorf("unset: SourceURL = %q, err = %v", c.SourceURL, err)
	}
	env["SOURCE_URL"] = "https://code.example.com/palla"
	if c, err := Load(getenv(env)); err != nil || c.SourceURL != "https://code.example.com/palla" {
		t.Errorf("set: SourceURL = %q, err = %v", c.SourceURL, err)
	}
	env["SOURCE_URL"] = "code.example.com/palla"
	if _, err := Load(getenv(env)); err == nil || !strings.Contains(err.Error(), "SOURCE_URL") {
		t.Errorf("no scheme: err = %v, want a SOURCE_URL error", err)
	}
}

func TestLoadRejectsBadBase64(t *testing.T) {
	for _, name := range []string{"TOKEN_ENCRYPTION_KEY", "COOKIE_SIGNING_KEY"} {
		env := validEnv()
		env[name] = "not base64!"
		_, err := Load(getenv(env))
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "base64") {
			t.Errorf("%s: err = %v, want a base64 error naming it", name, err)
		}
	}
}

// A misconfigured server should list every problem at once, not one per restart.
func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := Load(getenv(map[string]string{}))
	if err == nil {
		t.Fatal("empty environment loaded without error")
	}
	for _, name := range []string{"PUBLIC_URL", "DATABASE_URL", "MEDIA_DIR", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "TOKEN_ENCRYPTION_KEY", "COOKIE_SIGNING_KEY"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not mention %s: %v", name, err)
		}
	}
}

func TestLoadWebDev(t *testing.T) {
	for _, tc := range []struct {
		value, publicURL string
		want, wantErr    bool
	}{
		{"", "https://gallery.example.com", false, false},
		{"1", "http://localhost:5173", true, false},
		{"true", "http://localhost:5173", true, false},
		{"0", "http://localhost:5173", false, false},
		{"yes", "http://localhost:5173", false, true},
		// The Vite dev server only ever runs on the Mac, so an https public
		// URL with WEB_DEV set is a production mistake.
		{"1", "https://gallery.example.com", false, true},
	} {
		env := validEnv()
		env["PUBLIC_URL"] = tc.publicURL
		env["WEB_DEV"] = tc.value
		c, err := Load(getenv(env))
		if (err != nil) != tc.wantErr {
			t.Errorf("WEB_DEV=%q PUBLIC_URL=%s: err = %v, want error %v", tc.value, tc.publicURL, err, tc.wantErr)
			continue
		}
		if err == nil && c.WebDev != tc.want {
			t.Errorf("WEB_DEV=%q: WebDev = %v, want %v", tc.value, c.WebDev, tc.want)
		}
		if err != nil && !strings.Contains(err.Error(), "WEB_DEV") {
			t.Errorf("WEB_DEV=%q: error %q does not name WEB_DEV", tc.value, err)
		}
	}
}
