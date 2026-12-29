// Command palla runs the Palla server and its maintenance tasks.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"

	"palla/internal/account"
	"palla/internal/auth"
	"palla/internal/clientpage"
	"palla/internal/config"
	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/google"
	"palla/internal/httpapi"
	"palla/internal/jobs"
	"palla/internal/media"
	"palla/web"
)

const usage = `usage: palla <command>

commands:
  serve                            run the web server
  media rebuild [--gallery <id>]   regenerate web copies, sizes and capture
                                   times of ready photos from their originals
                                   in Drive (every gallery, or just one)
`

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		if err := serve(); err != nil {
			slog.Error("serve failed", "err", err)
			os.Exit(1)
		}
	case "media":
		if len(os.Args) < 3 || os.Args[2] != "rebuild" {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		os.Exit(mediaRebuild(os.Args[3:]))
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

// loadConfig reads .env.local, if present, and the environment.
func loadConfig() (config.Config, error) {
	// .env.local is for local development; in production systemd provides the environment.
	if err := godotenv.Load(".env.local"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return config.Config{}, fmt.Errorf("load .env.local: %w", err)
	}
	return config.Load(os.Getenv)
}

// minFreeDisk is how much of the disk uploads leave alone, for the database,
// its backups and anything else on the server.
const minFreeDisk = 2 << 30

func serve() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	q := db.New(pool)
	sessions := &auth.Sessions{Q: q, Secure: cfg.SecureCookies(), TTL: 30 * 24 * time.Hour}
	drive := google.NewDrive()
	signIn := &google.SignIn{
		OAuth:       google.NewOAuthConfig(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.PublicURL.String()),
		UserInfoURL: google.DefaultUserInfoURL,
		Q:           q,
		Key:         cfg.TokenKey,
		Drive:       drive,
		Sessions:    sessions,
		RootName:    cfg.DriveRootName,
		Secure:      cfg.SecureCookies(),
	}

	store := &media.Store{Dir: cfg.MediaDir, MinFree: minFreeDisk}
	tokens := &google.Tokens{Q: q, Key: cfg.TokenKey, OAuth: signIn.OAuth}
	galleries := &gallery.Service{
		Q:        q,
		Tokens:   tokens,
		Drive:    drive,
		Media:    store,
		RootName: cfg.DriveRootName,
		// At most four Argon2 password hashes at once, process-wide.
		PasswordSlots:   make(chan struct{}, 4),
		StorageLimit:    cfg.StorageLimit,
		UnlimitedEmails: cfg.UnlimitedEmails,
	}
	runner := &jobs.Runner{Q: q, Media: store, Galleries: galleries}
	go runner.Run(ctx)

	webFS, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	assets, landing, err := clientAssets(cfg.WebDev, webFS)
	if err != nil {
		return err
	}
	switch {
	case cfg.WebDev:
		slog.Info("WEB_DEV is set; client pages load their script and styles from the Vite dev server")
	case assets.Dev:
		slog.Warn("web app is not built; client pages will load their script and styles from the Vite dev server")
	}
	pages, err := clientpage.New(galleries, assets, cfg.PublicURL.String(), time.Now)
	if err != nil {
		return err
	}
	pages.Contact = cfg.ContactEmail
	pages.Source = cfg.SourceURL
	pages.StorageLimit = cfg.StorageLimit
	pages.Landing = landing

	srv := &http.Server{
		Addr: cfg.ListenAddr,
		Handler: httpapi.New(httpapi.Deps{Q: q, Sessions: sessions, SignIn: signIn, Web: webFS,
			Galleries: galleries, Accounts: &account.Service{Q: q, Revoker: tokens, Media: store}, Client: pages, PublicURL: cfg.PublicURL,
			GalleryCookies: &auth.GalleryCookies{Key: cfg.CookieKey, Secure: cfg.SecureCookies()},
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", cfg.ListenAddr, "public_url", cfg.PublicURL.String())
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// clientAssets picks where client pages load their script and styles from:
// the Vite dev server when WEB_DEV is set, otherwise the embedded build. Dev
// mode can't be inferred from the embed alone, because a build left over in
// web/dist would make pages viewed through Vite ask for files only the Go
// server has.
func clientAssets(webDev bool, webFS fs.FS) (gallery, landing clientpage.Assets, err error) {
	if webDev {
		return clientpage.Assets{Dev: true}, clientpage.DevLanding(), nil
	}
	if gallery, err = clientpage.LoadAssets(webFS); err != nil {
		return gallery, landing, err
	}
	landing, err = clientpage.LoadLanding(webFS)
	return gallery, landing, err
}

// geteuid is replaceable so tests can pretend to be root.
var geteuid = os.Geteuid

// mediaRebuild runs `palla media rebuild [--gallery <id>]` and returns the
// exit code: 2 for bad arguments, 1 if anything failed, else 0. It is safe
// to run while serve is running: each copy is replaced atomically.
func mediaRebuild(args []string) int {
	flags := flag.NewFlagSet("media rebuild", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	galleryArg := flags.String("gallery", "", "rebuild only this gallery")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	var galleryID *uuid.UUID
	if *galleryArg != "" {
		id, err := uuid.Parse(*galleryArg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "palla: --gallery %q is not a gallery id\n\n%s", *galleryArg, usage)
			return 2
		}
		galleryID = &id
	}
	if geteuid() == 0 {
		fmt.Fprintln(os.Stderr, "palla: refusing to rebuild media as root: the copies would not be readable by the palla user. Run it as palla (see docs/self-hosting.md).")
		return 1
	}
	rep, err := runRebuild(galleryID)
	if err != nil {
		slog.Error("media rebuild failed", "err", err)
	}
	var setup setupError
	if errors.As(err, &setup) {
		return 1
	}
	fmt.Printf("rebuilt %d, missing %d, skipped %d, failed %d\n", rep.Rebuilt, rep.Missing, rep.Skipped, rep.Failed)
	return rebuildExitCode(rep, err)
}

func rebuildExitCode(rep media.Report, err error) int {
	if err != nil || rep.Failed > 0 {
		return 1
	}
	return 0
}

// setupError marks a failure before any rebuilding started, so no report
// line is printed for it.
type setupError struct{ err error }

func (e setupError) Error() string { return e.err.Error() }
func (e setupError) Unwrap() error { return e.err }

func runRebuild(galleryID *uuid.UUID) (media.Report, error) {
	cfg, err := loadConfig()
	if err != nil {
		return media.Report{}, setupError{err}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return media.Report{}, setupError{err}
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return media.Report{}, setupError{err}
	}
	q := db.New(pool)
	store := &media.Store{Dir: cfg.MediaDir}
	oauth := google.NewOAuthConfig(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.PublicURL.String())
	galleries := &gallery.Service{
		Q:        q,
		Tokens:   &google.Tokens{Q: q, Key: cfg.TokenKey, OAuth: oauth},
		Drive:    google.NewDrive(),
		Media:    store,
		RootName: cfg.DriveRootName,
	}
	r := &media.Rebuilder{Q: q, Store: store, Open: galleries.OpenForRebuild, Log: os.Stderr}
	return r.Run(ctx, galleryID)
}
