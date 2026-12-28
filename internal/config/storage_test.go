package config

import (
	"strings"
	"testing"
)

func TestStorageLimit(t *testing.T) {
	for raw, want := range map[string]int64{"": 5_000_000_000, "0": 0, "20": 20_000_000_000} {
		env := validEnv()
		env["STORAGE_LIMIT_GB"] = raw
		c, err := Load(getenv(env))
		if err != nil || c.StorageLimit != want {
			t.Errorf("%q: %d, %v; want %d", raw, c.StorageLimit, err, want)
		}
	}
	for _, raw := range []string{"-1", "1.5", "5GB", "1000001", "99999999999999999999"} {
		env := validEnv()
		env["STORAGE_LIMIT_GB"] = raw
		if _, err := Load(getenv(env)); err == nil || !strings.Contains(err.Error(), "STORAGE_LIMIT_GB") {
			t.Errorf("%q: err = %v", raw, err)
		}
	}
}
