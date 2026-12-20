# Palla

Client photo galleries for photographers, with the originals stored in **your own Google Drive**.

Share a gallery link with a client. They browse a fast photo grid, pick favorites, and download full-resolution photos. You don't pay for gallery storage, because the originals live in your Drive.

> **Status:** milestone 3 done: clients can unlock galleries, pick favorites and download; photographers can manage settings and delete. Hardening and deploy are next.
> See [docs/architecture.md](docs/architecture.md).

## What v1 does

**For photographers**
- Sign in with Google and connect your Drive.
- Create a gallery. Palla creates a matching folder in your Drive.
- Drag photos onto the site. Originals are saved to that Drive folder.
- Set a password, an expiry date, a cover photo, and whether downloads are allowed.
- See which photos each client favorited, and copy the filenames into Lightroom.

**For clients**
- Open the gallery link and enter the password if there is one.
- Browse, favorite photos (with your email), and download single photos or the whole gallery as a zip.

**Not in v1:** photos added directly in Drive don't sync back to the gallery (one-way sync), print store, payments, website builder, video, RAW/HEIC.

## How it works (short version)

- **Originals** go straight from the photographer's browser into their Google Drive. Palla only asks for access to files it creates (`drive.file`), never the whole Drive.
- **Web-sized copies** are made in the browser during upload and stored on the server's disk, so galleries load fast.
- **Downloads** stream the original from Drive through the server when a client asks for it.
- The backend is a single Go binary with the web app embedded. It runs under systemd on a Debian server at home, reachable through Cloudflare Tunnel (no open ports).

## Stack

**Backend:** Go (Gin, pgx + sqlc, goose) · **Frontend:** React + TypeScript + Vite, embedded in the Go binary · **Data:** PostgreSQL 17 · **Infra:** systemd on Debian, Cloudflare Tunnel · Google OAuth + Drive API

## Repository layout (planned)

```
docs/architecture.md   design and decisions
cmd/palla/             entry point (serve, media rebuild)
internal/              server code: http api, auth, google, gallery, media, download, jobs
db/                    migrations and SQL queries (sqlc)
web/                   React app (dashboard, client gallery, uploader)
deploy/                systemd units, cloudflared config, env example
scripts/               server setup, deploy, backup
```

## Local development on macOS

No Docker needed.

```sh
# one-time
brew install go node postgresql@17
brew services start postgresql@17
createdb palla_dev
createdb palla_test
cp .env.local.example .env.local     # fill in the dev Google OAuth client

# every day: two terminals
make dev-api                         # API on http://localhost:8080 (WEB_DEV=1 go run ./cmd/palla serve)
cd web && npm install && npm run dev # app on http://localhost:5173 (proxies API calls to :8080)

# tests
go test ./...
cd web && npm test
```

Google setup for dev: create a separate OAuth client ("Palla dev", type Web application) with the redirect URI `http://localhost:5173/auth/google/callback`. Keep the consent screen in Testing mode and add your Google account as a test user. Dev uploads go to a `Palla (dev)` folder in your Drive.

## Production (planned)

- One-time: `scripts/server-setup.sh` on the Debian server installs Postgres and cloudflared, creates the `palla` user and database, installs the systemd units, and enables the firewall.
- Deploy from the Mac: `scripts/deploy.sh` builds the web app, cross-compiles the Go binary for Linux, copies it to the server and restarts the service.
- Config lives in `/etc/palla/palla.env` on the server (see `deploy/palla.env.example`).

## Configuration

| Name | Purpose |
|---|---|
| `PUBLIC_URL` | e.g. `https://gallery.example.com` (dev: `http://localhost:5173`) |
| `LISTEN_ADDR` | default `127.0.0.1:8080` |
| `DATABASE_URL` | Postgres connection |
| `MEDIA_DIR` | where web-sized copies live (prod `/var/lib/palla/media`, dev `./.data/media`) |
| `GOOGLE_CLIENT_ID` | OAuth client |
| `GOOGLE_CLIENT_SECRET` | OAuth client |
| `DRIVE_ROOT_NAME` | Drive folder name, default `Palla` (dev: `Palla (dev)`) |
| `TOKEN_ENCRYPTION_KEY` | encrypts stored Google tokens |
| `COOKIE_SIGNING_KEY` | signs session and gallery-access cookies |
| `WEB_DEV` | dev only: `1` makes client gallery pages load their script and styles from the Vite dev server, even if `web/dist` holds an old build. `make dev-api` sets it; refused with an https `PUBLIC_URL` |
