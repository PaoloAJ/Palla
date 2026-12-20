// Command palla runs the Palla server and its maintenance tasks.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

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
  serve    run the web server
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
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func serve() error {
	// .env.local is for local development; in production systemd provides the environment.
	if err := godotenv.Load(".env.local"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load .env.local: %w", err)
	}
	cfg, err := config.Load(os.Getenv)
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

	store := &media.Store{Dir: cfg.MediaDir}
	tokens := &google.Tokens{Q: q, Key: cfg.TokenKey, OAuth: signIn.OAuth}
	galleries := &gallery.Service{
		Q:        q,
		Tokens:   tokens,
		Drive:    drive,
		Media:    store,
		RootName: cfg.DriveRootName,
		// At most four Argon2 password checks at once, process-wide.
		PasswordSlots: make(chan struct{}, 4),
	}
	runner := &jobs.Runner{Q: q, Media: store, Galleries: galleries}
	go runner.Run(ctx)

	webFS, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	assets, err := clientAssets(cfg.WebDev, webFS)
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
func clientAssets(webDev bool, webFS fs.FS) (clientpage.Assets, error) {
	if webDev {
		return clientpage.Assets{Dev: true}, nil
	}
	return clientpage.LoadAssets(webFS)
}
