# Palla

Client photo galleries for photographers, with the originals stored in **your own Google Drive**.

Share a gallery link with a client. They browse a fast photo grid, pick favorites, and download full-resolution photos. You don't pay for gallery storage, because the originals live in your Drive.

> **Status:** milestone 4 done: hardened and deployable. Next: first real deploy on the home server.
> See [docs/architecture.md](docs/architecture.md) for the design and [docs/handoff.md](docs/handoff.md) for current progress and open items.

## What v1 does

**For photographers**
- Sign in with Google and connect your Drive.
- Create a gallery. Palla creates a matching folder in your Drive.
- Drag photos onto the site. Originals are saved to that Drive folder.
- Set a password, an expiry date, a cover photo, and whether downloads are allowed. When a gallery expires its link stops working for good; make a new link to share it again.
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

## Repository layout

```
docs/architecture.md   design and decisions
docs/handoff.md        current progress, decisions and open items
docs/first-deploy.md   checklist for the first deploy
cmd/palla/             entry point (serve, media rebuild)
internal/              server code: httpapi, clientpage, auth, google, gallery, media,
                       download, account, jobs, secret, config, db (sqlc)
db/                    migrations and SQL queries (sqlc)
web/                   React app (dashboard, uploader), the client gallery script (web/src/client) and the landing page's styles and photos (web/src/landing)
deploy/                systemd units, cloudflared config, env example
scripts/               server setup, deploy, backup, and their tests
.github/workflows/     CI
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

Writes only work through `http://localhost:5173`: the Origin check refuses other origins, so opening the API at `http://localhost:8080` gets 403 on unlock, hearts and so on (unless you set `PUBLIC_URL=http://localhost:8080`).

Google setup for dev: create a separate OAuth client ("Palla dev", type Web application) with the redirect URI `http://localhost:5173/auth/google/callback`. Keep the consent screen in Testing mode and add your Google account as a test user. Dev uploads go to a `Palla (dev)` folder in your Drive.

## Making changes

Branch off `main` and open a pull request. `main` only accepts a merge once all four CI checks pass: web tests and build, Go tests and build (against PostgreSQL 17), generated queries up to date (`sqlc diff`), and the server script tests. After editing `db/queries` or `db/migrations`, run `make sqlc` and commit the generated code. Keep commit messages plain and imperative.

## Running in production

First time? Follow [docs/first-deploy.md](docs/first-deploy.md), which also covers the Google client, the tunnel and what to check afterwards.

- **One-time:** copy the repo's `deploy/` and `scripts/` to the Debian server and run `sudo LAN_CIDR=192.168.1.0/24 scripts/server-setup.sh`. It installs Postgres and cloudflared, creates the `palla` user and database, installs the systemd units and the nightly backup timer, and enables the firewall. Add `BACKUP_DIR=<path>` to keep dumps somewhere other than `/var/backups/palla`. Then fill in `/etc/palla/palla.env` (see `deploy/palla.env.example`) and set up the tunnel (`deploy/cloudflared.yml.example`).
- **Deploy** from the Mac: `scripts/deploy.sh <ssh-host> [amd64|arm64]` (or `make deploy HOST=<ssh-host> ARCH=<arch>`). It builds, takes a database backup, swaps the binary in, checks `/healthz` and rolls back to `palla.prev` if it fails.
- **Backups** run nightly (each dump is named `palla-YYYY-MM-DD-HHMMSS.dump`, so several in one day all stay) into `/var/backups/palla` on the same disk as Postgres, which protects against bad data and mistakes, not a dead disk. Copying them off the machine is optional (see architecture §10). Keep `TOKEN_ENCRYPTION_KEY`, and the rest of `/etc/palla/palla.env`, somewhere other than the backups.
- **After the first M4 deploy,** run `sudo systemd-run --uid=palla --gid=palla -p EnvironmentFile=/etc/palla/palla.env --pty --wait /usr/local/bin/palla media rebuild [--gallery <id>]` once. It refreshes copies, sizes and capture times of photos uploaded earlier. It needs the env file, which only systemd loads, so don't run it with plain `sudo -u palla`; it refuses to run as root, because the copies it wrote would not be readable by `palla serve`.
- **Unit files:** `deploy.sh` doesn't refresh them. Re-run `scripts/server-setup.sh` when anything in `deploy/` changes.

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
| `CONTACT_EMAIL` | optional; shown on the landing and privacy pages |
| `SOURCE_URL` | optional; address of the source code. When set, the landing page offers running Palla yourself |
| `TOKEN_ENCRYPTION_KEY` | encrypts stored Google tokens |
| `COOKIE_SIGNING_KEY` | signs session and gallery-access cookies |
| `WEB_DEV` | dev only: `1` makes client gallery pages load their script and styles from the Vite dev server, even if `web/dist` holds an old build. `make dev-api` sets it; refused with an https `PUBLIC_URL` |

## License

Copyright (C) 2026 Paolo Villanueva.

Palla is free software under the [GNU Affero General Public License, version 3](LICENSE). You can run it, change it and share it. If you share a changed version, or let people use one over the internet, you have to offer them its source code under the same license.

The photographs in `web/src/landing/photos` are not part of that license. All rights to them are reserved, so use your own photos if you publish your own version.
