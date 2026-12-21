package config

import (
	"bufio"
	"os"
	"sort"
	"strings"
	"testing"
)

// configNames returns every variable Load reads, found by running it with a
// getenv that records the names it is asked for.
func configNames() map[string]bool {
	seen := map[string]bool{}
	_, _ = Load(func(name string) string {
		seen[name] = true
		return ""
	})
	return seen
}

// envFileNames returns the variable names assigned in an env example file.
func envFileNames(t *testing.T, path string) map[string]bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	names := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, _, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("%s: line %q is not NAME=value", path, line)
		}
		names[strings.TrimSpace(name)] = true
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// WEB_DEV is dev-only: config refuses it with an https PUBLIC_URL, so it must
// not appear in the production example and is optional in the local one.
func TestEnvExampleCoversConfig(t *testing.T) {
	want := configNames()
	if !want["WEB_DEV"] || !want["PUBLIC_URL"] {
		t.Fatalf("recording getenv missed names: %v", keys(want))
	}
	files := []struct {
		path        string
		webDevAllow bool
	}{
		{"../../deploy/palla.env.example", false},
		{"../../.env.local.example", true},
	}
	for _, f := range files {
		got := envFileNames(t, f.path)
		for name := range want {
			if name == "WEB_DEV" {
				if got[name] && !f.webDevAllow {
					t.Errorf("%s must not set WEB_DEV", f.path)
				}
				continue
			}
			if !got[name] {
				t.Errorf("%s is missing %s", f.path, name)
			}
		}
		for name := range got {
			if !want[name] {
				t.Errorf("%s has unknown variable %s", f.path, name)
			}
		}
	}
}
