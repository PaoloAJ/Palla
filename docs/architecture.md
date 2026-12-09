# Palla — Architecture

Status: foundation / pre-code. This document is the source of truth for how v1 is built. Update it when a decision changes.

## 1. Intent

Palla is a client-gallery web app for photographers: share a set of photos with a client, let them browse, pick favorites, and download.

The difference from existing gallery products is **where the photos live**. Originals are stored in the photographer's own Google Drive, not on our storage. Storage is the main cost of hosted gallery services, so keeping it in the photographer's Drive lets Palla charge noticeably less.

Rollout: the founder uses it first, then it opens to other photographers who sign in with their Google account.

## 2. Goals, non-goals, anti-goals

**Goals (v1)**
- Multi-tenant from day one: every photographer's data is isolated, even while there is only one user.
- Photographers sign in with Google; Palla gets permission to write into their Drive.
- Create a gallery → Palla creates a matching folder in the photographer's Drive.
- Drag photos into a gallery on the site → originals are saved to that Drive folder.
- Gallery settings: password (optional), expiry date (optional), cover photo, downloads on/off.
- Clients open a link, enter the password if set, browse a fast photo grid, favorite photos (identified by email), download single photos or the whole gallery as a zip.
- Photographer sees favorites per client and can copy the filenames (for filtering in Lightroom).
- Runs on a single self-hosted Debian server.

**Non-goals (v1)**
- Drive → site sync. Photos added to the Drive folder outside Palla do **not** appear in the gallery. (Decided: one-way for now.)
- Print / digital store, payments, payouts.
- Website builder, invoices, contracts, booking.
- Billing photographers. Added together with public sign-ups.
- Video, RAW/HEIC files, custom domains, branding beyond a logo.
- Multiple servers / horizontal scaling.

**Anti-goals** (would make v1 a failure even if it technically works)
- Galleries that load slowly for clients. Speed of the grid is the product.
- Requesting broader Google access than we need, which would trigger Google's restricted-scope security assessment.
- Palla becoming the only copy of anything. Drive is the home of the originals; everything on our server except the database can be rebuilt.

## 3. Key constraints

### Google access scope
Palla requests only `openid email profile` and **`https://www.googleapis.com/auth/drive.file`**.

`drive.file` lets the app see and manage only files it created (or that the user explicitly opens with it). Because sync is one-way (site → Drive), that is all we need. Broader scopes such as `drive` / `drive.readonly` are "restricted" and require a yearly third-party security assessment before public launch; `drive.file` does not. Expect only standard brand verification (homepage, privacy policy, verified domain) before opening sign-ups. Confirm the scope's classification in the Google Cloud console when registering the app.

Consequence: anything the photographer adds to the gallery folder through Drive itself is invisible to Palla. Accepted for v1.

### Google Drive is not a CDN
Drive download links need auth, expire, and are rate-limited. Clients never load images from Drive directly. Palla keeps its own **web-sized copies** on the server's disk for browsing and fetches **originals** from Drive only when a client downloads.

### Server bandwidth
All client traffic goes through the Debian server: browsing (web-sized copies) and full-res downloads (streamed from Drive). The server's **upload bandwidth** caps how fast clients can download. Originals do *not* pass through the server on the way in: the photographer's browser uploads them straight to Drive.

### Public HTTPS
Google OAuth requires an HTTPS redirect URL on a real domain. The server needs a domain pointing at it (or a tunnel, see §10).

## 4. Approaches considered

| | A. Node app + Postgres on own Debian server (**chosen**) | B. Cloudflare Workers + D1 + R2 | C. Next.js on Vercel + Postgres |
|---|---|---|---|
| Hosting | Your Debian server | Cloudflare | Vercel |
| Web-sized copies | Local disk | R2 | Vercel Blob / S3 |
| Downloads | Streamed through your server | Streamed through Worker, no egress fee | Streamed through functions, paid bandwidth |
| Resizing | Browser at upload; `sharp` on server for rebuilds | Browser only | Server |
| Ops | You run the box (updates, backups, uptime) | Almost none | Almost none |
| Monthly cost | Server you already have | ~$5–10 | Grows with download bandwidth |

**Why A:** decided by the owner: Palla is hosted on their own Debian server. It also gives full control and no per-GB charges beyond what the server's connection includes. B was the earlier draft; C works against the price goal.

## 5. System overview

```
 Photographer's browser                           Client's browser
 ┌────────────────────────┐                       ┌───────────────────┐
 │ React app (dashboard)  │                       │ React app (gallery)│
 │  - resizes images      │                       └─────────┬─────────┘
 │  - uploads originals ──┼───────────┐                     │
 └───────────┬────────────┘           │ direct resumable    │
             │ HTTPS                  │ upload to Drive     │ HTTPS
             ▼                        │                     ▼
 ┌────────────────────────────────────┼──────────────────────────────┐
 │ Debian server                      │                              │
 │  ┌─────────────┐                   │                              │
 │  │ Caddy       │ TLS, static SPA, reverse proxy                   │
 │  └──────┬──────┘                   │                              │
 │         ▼                          │                              │
 │  ┌──────────────────────────┐      │                              │
 │  │ Node app (Hono)          │      │                              │
 │  │  /api  /img  /dl         │──────┼──────► Google Drive API      │
 │  │  scheduled cleanup       │      │       (per photographer,     │
 │  └───┬──────────────┬───────┘      │        drive.file)           │
 │      ▼              ▼              │                              │
 │  ┌──────────┐  ┌───────────────┐   │                              │
 │  │ Postgres │  │ /var/lib/palla│   │                              │
 │  │          │  │  media (copies)│  │                              │
 │  └──────────┘  └───────────────┘   │                              │
 └────────────────────────────────────┴──────────────────────────────┘
```

Everything runs under Docker Compose: `caddy`, `app`, `postgres`. One repo, one `docker compose up -d`.

## 6. Stack

| Layer | Choice |
|---|---|
| Language | TypeScript everywhere |
| Runtime | Node.js 22 LTS |
| Frontend | React + Vite + React Router, built to static files served by Caddy |
| API | Hono (`@hono/node-server`) |
| DB | PostgreSQL 16, Drizzle ORM + migrations |
| Web-sized copies | Local disk, Docker volume at `/var/lib/palla/media` |
| Auth | Google OAuth 2.0 authorization-code flow, our own session cookies |
| Background | In-process scheduler (`croner`) for cleanup. No queue in v1. |
| Image resizing | Browser at upload (`createImageBitmap` + `OffscreenCanvas`, EXIF via `exifr`); `sharp` on the server for rebuilds |
| Zip | Streaming zip (`archiver`, store mode) |
| Password hashing | Argon2id (`@node-rs/argon2`) |
| Reverse proxy / TLS | Caddy (automatic Let's Encrypt) |
| Deploy | Docker Compose on Debian |

## 7. Data model (Postgres)

```
users
  id              uuid pk
  google_sub      text unique
  email           text
  name            text
  created_at      timestamptz

google_credentials
  user_id         uuid pk → users.id
  refresh_token   bytea   -- AES-256-GCM encrypted
  access_token    bytea   -- AES-256-GCM encrypted, cached
  access_expires  timestamptz
  root_folder_id  text    -- "Palla" folder in their Drive
  status          text    -- active | revoked
  updated_at      timestamptz

sessions
  id              text pk (random 256-bit)
  user_id         uuid → users.id
  expires_at      timestamptz

galleries
  id              uuid pk
  owner_id        uuid → users.id
  slug            text unique        -- public URL, unguessable
  title           text
  drive_folder_id text
  cover_photo_id  uuid null → photos.id
  password_hash   text null          -- Argon2id
  downloads       boolean
  expires_at      timestamptz null
  created_at      timestamptz

photos
  id              uuid pk
  gallery_id      uuid → galleries.id
  drive_file_id   text null          -- set when the upload completes
  filename        text
  mime            text
  bytes           bigint
  width, height   int
  taken_at        timestamptz null   -- from EXIF
  position        int                -- display order
  status          text               -- uploading | ready | missing
  created_at      timestamptz

gallery_visitors
  id              uuid pk
  gallery_id      uuid → galleries.id
  email           text               -- unverified in v1
  created_at      timestamptz
  unique(gallery_id, email)

favorites
  visitor_id      uuid → gallery_visitors.id
  photo_id        uuid → photos.id
  created_at      timestamptz
  pk(visitor_id, photo_id)
```

Every query on photographer data is scoped by `owner_id`; every client query is scoped by the gallery the visitor has access to.

**Media paths:** `/var/lib/palla/media/{galleryId}/{photoId}/{size}.jpg` with sizes `s` (400px long edge, grid), `m` (1600px, lightbox), `l` (2560px, large screens). JPEG at ~0.82 quality. About 1.1 MB per photo in total, so 100,000 photos ≈ 110 GB of disk.

**Drive layout:** `My Drive/Palla/{Gallery title}/` with originals under their original filenames. Folder IDs are stored, so renames in Drive don't break anything.

## 8. Key flows

### 8.1 Photographer sign-in
1. `/auth/google` → Google consent with `openid email profile drive.file`, `access_type=offline`, `prompt=consent` on first link.
2. Callback exchanges the code, upserts `users`, stores the encrypted refresh token, and creates the `Palla` root folder in Drive if missing.
3. Sets an `HttpOnly; Secure; SameSite=Lax` session cookie.

Access tokens are refreshed on demand and cached (encrypted) until ~5 min before expiry. If a refresh fails with `invalid_grant`, mark credentials `revoked` and prompt the photographer to reconnect; galleries stay viewable (copies are on our disk) but downloads pause.

### 8.2 Create gallery
`POST /api/galleries` → create Drive folder under the root → insert row with a random slug (10+ chars base62).

### 8.3 Upload (site → Drive)
For each dropped file, the browser runs up to 3 files in parallel:
1. **Resize locally:** decode with `createImageBitmap` (respects EXIF orientation), render `s/m/l` on `OffscreenCanvas`, read dimensions and capture date.
2. **Register:** `POST /api/galleries/:id/photos` with filename, size, mime, dimensions. The server inserts a `photos` row (`uploading`) and opens a **Drive resumable upload session** (parent = gallery folder) with the photographer's token, sending the browser's `Origin` so the session URL can be used cross-origin. Returns `{ photoId, uploadUrl }`.
3. **Upload original:** the browser PUTs the file straight to `uploadUrl` in chunks (e.g. 8 MB), resuming on failure. Originals never pass through our server.
4. **Upload copies:** `PUT /api/photos/:id/sizes/:size` → written to the media directory.
5. **Complete:** `POST /api/photos/:id/complete` with the Drive file ID; the server confirms it with `files.get` and marks the photo `ready`.

A scheduled job deletes `uploading` rows older than 24 h along with their media files.

*To verify in the first spike:* direct browser upload to a Drive resumable session URL (CORS behaviour). Fallback: send originals through the server (browser → server → Drive, streamed, not buffered) and resize them there with `sharp`. That costs server bandwidth in both directions but removes the browser-side dependency.

Errors to surface clearly: Drive storage full (`storageQuotaExceeded`), revoked access, unsupported file type.

### 8.4 Client viewing
1. `/g/:slug` loads the SPA; it calls `GET /api/public/galleries/:slug`.
2. If the gallery has a password, the client posts it; on success the server sets a signed, gallery-scoped cookie. Attempts are rate-limited per IP + gallery.
3. Expired galleries return a "gallery expired" page.
4. Images load from `/img/:photoId/:size`; the app checks access, then streams the file from disk with `Cache-Control: private, max-age=…` and an `ETag`. (Optimization later: let Caddy serve the file after the app approves it.)

### 8.5 Favorites
Client enters an email once per gallery → `gallery_visitors` row + cookie. Toggling a heart writes to `favorites`. The photographer's dashboard lists favorites per visitor with a "copy filenames" button (comma-separated, Lightroom-friendly).

### 8.6 Downloads
- **Single photo:** `GET /dl/photo/:id` → access + `downloads` check → server calls Drive `files.get?alt=media` with the owner's token and pipes the stream to the client with `Content-Disposition: attachment`. Nothing is written to disk.
- **Whole gallery:** `GET /dl/gallery/:slug.zip` → server fetches originals one at a time and streams them into a zip (store mode, since JPEGs don't compress).
- If Drive returns 404/403 for a file (the photographer deleted it in Drive), mark the photo `missing`, skip it in zips, and flag it in the dashboard.

### 8.7 Deleting
- Photo deleted on the site → move the Drive file to trash (recoverable), delete the media files, delete the row.
- Gallery deleted → trash the Drive folder, delete its media directory and rows.
- Photographer deletes their account → revoke the Google token, delete all their rows and media; leave their Drive untouched.

### 8.8 Rebuilding copies
`npm run media:rebuild [--gallery <id>]` downloads originals from Drive and regenerates the web-sized copies with `sharp`. Used after a disk loss or when sizes/quality change. This is why the media directory doesn't need backing up.

## 9. Security

- Secrets (Google client secret, token-encryption key, cookie-signing key, DB password) live in a `.env` file on the server (`chmod 600`), never in the repo.
- Refresh/access tokens encrypted at rest with AES-256-GCM (Node `crypto`).
- Gallery passwords hashed with Argon2id.
- Cookies: `HttpOnly`, `Secure`, `SameSite=Lax`; mutating requests also check `Origin`.
- Gallery slugs and photo IDs are unguessable; every `/img` and `/dl` request is access-checked anyway.
- Never hand a photographer's Google token to a client browser.
- In-memory rate limiting on auth, password and download endpoints (fine for a single process).
- Server: only ports 80/443 open (or none, with a tunnel); Postgres not exposed outside Docker; unattended security upgrades on Debian.

## 10. Deployment and operations

- **Domain + TLS:** a domain (e.g. `palla.example`) pointing at the server; Caddy obtains certificates automatically. If the server sits behind a home router or you'd rather not open ports, use Cloudflare Tunnel instead. Note that Cloudflare's terms restrict serving large volumes of images/downloads through the free tunnel, so check this before relying on it for downloads.
- **Processes:** `docker compose up -d` runs `caddy`, `app`, `postgres` with restart policies.
- **Deploys:** `git pull && docker compose build app && docker compose up -d app` (a script, `scripts/deploy.sh`). Migrations run on app start.
- **Backups:** nightly `pg_dump` to a second location (another disk or off-site). Media is rebuildable from Drive (§8.8); originals are in photographers' Drives.
- **Monitoring:** `/healthz` endpoint; an external uptime check pings it.
- **Logs:** app logs to stdout, captured by Docker (`docker compose logs`), size-limited.

## 11. Repository layout

```
palla/
  README.md
  docs/architecture.md
  package.json
  docker-compose.yml       caddy, app, postgres
  Caddyfile
  Dockerfile               app image (builds web + server)
  .env.example
  migrations/              Drizzle SQL migrations
  scripts/                 deploy.sh, backup.sh, media-rebuild
  src/
    server/                Hono app: auth, api, img, dl, scheduled jobs
      google/              OAuth, token refresh, Drive client
      db/                  Drizzle schema and queries
    web/                   React SPA
      dashboard/           photographer screens
      gallery/             client screens
      upload/              resize + resumable upload logic
    shared/                types and validation shared by both
```

## 12. Later (not v1)

- Drive → site sync: switch to broader read scope, watch the Drive changes feed, pass Google's security assessment.
- Photographer billing (Stripe subscriptions) at public launch.
- Print/digital store, custom domains, branding, video.
- HEIC/RAW support via server-side processing.
- A CDN in front of the server if client traffic outgrows its connection.

## 13. Left to the builder

- Exact UI layout and visual design.
- Thumbnail sizes/quality tuning, upload concurrency, chunk size.
- Rate-limit thresholds and session lengths.
- Whether visitor email for favorites gets verified later.
