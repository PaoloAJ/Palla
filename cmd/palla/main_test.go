package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"palla/internal/db/testdb"
	"palla/web"
)

// The tests run the real main() in a child process: when PALLA_TEST_MAIN is
// set, this test binary behaves as the palla binary with PALLA_TEST_ARGS.
func TestMain(m *testing.M) {
	if os.Getenv("PALLA_TEST_MAIN") == "1" {
		os.Args = append([]string{"palla"}, strings.Fields(os.Getenv("PALLA_TEST_ARGS"))...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// palla returns a command running main() with args, in dir, with only env set
// (so the developer's own environment can't leak in).
func palla(t *testing.T, dir string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Dir = dir
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"PALLA_TEST_MAIN=1",
		"PALLA_TEST_ARGS=" + strings.Join(args, " "),
	}, env...)
	return cmd
}

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	if err != nil {
		return -1
	}
	return 0
}

func TestUsage(t *testing.T) {
	for name, args := range map[string][]string{"no command": nil, "unknown command": {"bogus"}} {
		var stderr bytes.Buffer
		cmd := palla(t, t.TempDir(), nil, args...)
		cmd.Stderr = &stderr
		if code := exitCode(cmd.Run()); code != 2 {
			t.Errorf("%s: exit code = %d, want 2", name, code)
		}
		if !strings.Contains(stderr.String(), "usage: palla") {
			t.Errorf("%s: stderr = %q, want usage", name, stderr.String())
		}
	}
}

func TestServeMissingConfig(t *testing.T) {
	var stdout bytes.Buffer
	cmd := palla(t, t.TempDir(), nil, "serve")
	cmd.Stdout = &stdout
	if code := exitCode(cmd.Run()); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	for _, name := range []string{"PUBLIC_URL", "DATABASE_URL", "TOKEN_ENCRYPTION_KEY"} {
		if !strings.Contains(stdout.String(), name) {
			t.Errorf("log does not name %s: %s", name, stdout.String())
		}
	}
}

func TestServeUnreachableDatabase(t *testing.T) {
	cmd := palla(t, t.TempDir(), append(validEnv(t),
		"DATABASE_URL=postgres://127.0.0.1:1/nope?sslmode=disable&connect_timeout=2",
		"LISTEN_ADDR="+freeAddr(t)), "serve")
	out, err := cmd.CombinedOutput()
	if code := exitCode(err); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(string(out), "database") {
		t.Errorf("error does not mention the database: %s", out)
	}
}

func validEnv(t *testing.T) []string {
	t.Helper()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	return []string{
		"PUBLIC_URL=http://localhost:5173",
		"DATABASE_URL=" + testdb.URL(),
		"MEDIA_DIR=" + filepath.Join(t.TempDir(), "media"),
		"GOOGLE_CLIENT_ID=id",
		"GOOGLE_CLIENT_SECRET=secret",
		"TOKEN_ENCRYPTION_KEY=" + key,
		"COOKIE_SIGNING_KEY=" + key,
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// palla serve reads .env.local from the working directory, lets the real
// environment win over it (systemd's EnvironmentFile in production), serves
// /healthz, and exits cleanly on SIGTERM.
func TestServeLifecycle(t *testing.T) {
	// serve refuses to start without the embedded web build (the client page
	// needs its manifest), and a fresh checkout only has web/dist/.gitkeep.
	if _, err := fs.Stat(web.Dist, "dist/.vite/manifest.json"); err != nil {
		t.Skip("no embedded web build; run cd web && npm run build first")
	}
	dir := t.TempDir()
	addr := freeAddr(t)
	envFile := strings.Join(validEnv(t), "\n") + "\nLISTEN_ADDR=127.0.0.1:1\n"
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte(envFile), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	cmd := palla(t, dir, []string{"LISTEN_ADDR=" + addr}, "serve")
	cmd.Stdout = &stdout
	cmd.Stderr = &stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	url := fmt.Sprintf("http://%s/healthz", addr)
	deadline := time.Now().Add(20 * time.Second)
	for {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /healthz: %d", resp.StatusCode)
			}
			break
		}
		select {
		case err := <-done:
			t.Fatalf("serve exited early (%v): %s", err, stdout.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve never answered on %s: %s", addr, stdout.String())
		}
		time.Sleep(100 * time.Millisecond)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if code := exitCode(err); code != 0 {
			t.Errorf("exit code after SIGTERM = %d, want 0: %s", code, stdout.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not shut down after SIGTERM")
	}
	if !strings.Contains(stdout.String(), `"msg":"listening"`) {
		t.Errorf("no JSON listening log: %s", stdout.String())
	}
}

// A built web app left in web/dist must not stop dev mode: with WEB_DEV the
// client pages load from the Vite dev server whatever the embed holds.
func TestClientAssetsWebDev(t *testing.T) {
	built := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}

	a, err := clientAssets(true, built)
	if err != nil || !a.Dev {
		t.Errorf("WEB_DEV with a build: assets = %+v, err = %v; want dev assets", a, err)
	}
	// Without WEB_DEV the build is used, so this manifest-less one is refused.
	if _, err := clientAssets(false, built); err == nil {
		t.Error("no WEB_DEV with a broken build: err = nil, want the manifest error")
	}
}
