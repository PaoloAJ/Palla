# Palla — Architecture

Status: live since December 2026. This document is the source of truth for how v1 is built. Update it when a decision changes.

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
- Runs on a single self-hosted Debian server at the owner's home, on a subdomain of a domain they own.

**Non-goals (v1)**
- Drive → site sync. Photos added to the Drive folder outside Palla do **not** appear in the gallery. (Decided: one-way for now.)
- Print / digital store, payments, payouts.
- Website builder, invoices, contracts, booking.
- Billing photographers. Anyone with a Google account can sign up; a storage limit per photographer (§9) keeps that affordable.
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

The server is on a **home internet connection**: the home *upload* speed (often far lower than download on cable/DSL; symmetric on fiber) is the ceiling for client downloads, and a power or internet outage takes galleries offline.

### Public HTTPS
Google OAuth requires an HTTPS redirect URL on a real domain. Palla runs on a subdomain of a domain the owner already has (e.g. `gallery.example.com`). Traffic reaches the home server through Cloudflare Tunnel, which also provides TLS (§10).

## 4. Approaches considered

### Hosting

| | A. Own Debian server (**chosen**) | B. Cloudflare Workers + D1 + R2 | C. Next.js on Vercel + Postgres |
|---|---|---|---|
| Web-sized copies | Local disk | R2 | Vercel Blob / S3 |
| Downloads | Streamed through your server | Streamed through Worker, no egress fee | Streamed through functions, paid bandwidth |
| Ops | You run the box (updates, backups, uptime) | Almost none | Almost none |
| Monthly cost | Server you already have | ~$5–10 | Grows with download bandwidth |

**Why A:** decided by the owner: Palla is hosted on their own Debian server. Full control, and no per-GB charges beyond what the server's connection includes. B was the earlier draft; C works against the price goal.

### Backend language

Decided by the owner: Go or Rust, for performance. **Go chosen.**

| | Go (**chosen**) | Rust | Node/TypeScript (earlier draft) |
|---|---|---|---|
| Google libraries | Official (`x/oauth2`, `google.golang.org/api/drive/v3`) | Unofficial, generated crates | Official |
| Streaming / zip | Stdlib (`net/http`, `io`, `archive/zip`) | Excellent, more code (async) | Good |
| Deploy | Single static binary, SPA embedded | Single binary | Runtime + node_modules |
| Speed of building v1 | Fast | Slower (borrow checker, async) | Fastest |
| Runtime performance | Far beyond what this workload needs | Highest | Adequate |

**Why Go:** the server's work is I/O-bound: streaming originals from Drive and serving thumbnails from disk. The bottleneck is network bandwidth, not CPU, so Rust's extra headroom wouldn't show. Go has official Google clients and a stdlib that covers HTTP, streaming zip, crypto and embedding, which keeps dependencies small and v1 fast to build.

The photographer's app stays React + TypeScript (it runs in the browser and does the image resizing). The landing page at `/` and the client gallery are rendered by the Go server with `html/template` and enhanced by a small vanilla TypeScript script: it is the page most people see, often on phones, so it should show photos on the first response without loading a framework. The landing page is public and needs no app code: it offers sign-in, or the way to `/galleries` (where the React app starts) to someone already signed in.

## 5. System overview

```
 Photographer's browser                      Client's browser
 (React dashboard: resizes photos,           (server-rendered gallery)
  uploads originals straight to Drive)             │
        │                 │                        │
        │                 │ HTTPS                  │ HTTPS
        │                 ▼                        ▼
        │        ┌──────────────────────────────────────────┐
        │        │ Cloudflare: DNS, TLS                     │
        │        └────────────────────┬─────────────────────┘
        │                             │ Cloudflare Tunnel
        │                             │ (outbound from home, no open ports)
        │        ┌────────────────────▼─────────────────────┐
        │        │ Debian server at home (systemd)          │
        │        │                                          │
        │        │  cloudflared ──► palla  127.0.0.1:8080   │
        │        │                  /api /img /dl /auth /g  │
        │        │                   │          │           │
        │        │                   ▼          ▼           │
        │        │             Postgres    /var/lib/palla/  │
        │        │             (local)     media (copies)   │
        │        └───────────────────┬──────────────────────┘
        │ resumable upload           │ Drive API, owner's token
        ▼                            ▼
 ┌──────────────────────────────────────────────────────────┐
 │ Google Drive: each photographer's own (drive.file)       │
 └──────────────────────────────────────────────────────────┘
```

Two systemd services run on the server, `cloudflared` and `palla`, plus Postgres from Debian packages. `palla` listens only on `127.0.0.1`; nothing on the server accepts connections from the internet. The React photographer app and the client gallery's and landing page's scripts, styles and photos are embedded in the `palla` binary.

## 6. Stack

| Layer | Choice |
|---|---|
| Backend | Go (latest stable), one binary: `palla` |
| HTTP | Gin (`gin-gonic/gin`): route groups, middleware, `ShouldBindJSON` validation. Only `internal/httpapi` imports Gin; `auth` and `google` stay plain `net/http` (mounted with `gin.WrapF`) |
| DB | PostgreSQL 17 via `pgx/v5`; type-safe queries generated by `sqlc`; migrations with `goose` (embedded, run on start) |
| Google | `golang.org/x/oauth2/google`, `google.golang.org/api/drive/v3`; raw HTTP for opening resumable upload sessions |
| Frontend | Photographer app: React + TypeScript + Vite + React Router. Client gallery (`/g/:slug`): server-rendered `html/template` pages plus a small vanilla TypeScript script (second Vite entry, `web/src/client`). Both built to `web/dist` and embedded in the Go binary with `embed`; the server finds the client's hashed files through Vite's manifest |
| Web-sized copies | Local disk at `/var/lib/palla/media` |
| Auth | Google OAuth 2.0 authorization-code flow, our own session cookies |
| Background | Goroutine with `time.Ticker` for cleanup. No queue in v1. |
| Image resizing | Browser at upload (`createImageBitmap` + `OffscreenCanvas`, EXIF via `exifr`); pure-Go resize (`golang.org/x/image/draw`) for server-side rebuilds |
| Zip | Stdlib `archive/zip`, `Store` method, streamed to the response |
| Crypto | `crypto/aes` + GCM for tokens; Argon2id (`golang.org/x/crypto/argon2`) for gallery passwords: m = 19456 KiB, t = 2, p = 1, 16-byte salt, 32-byte key, stored as a PHC string (`$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>`, raw std base64) and compared in constant time |
| Rate limiting | `golang.org/x/time/rate`, in memory |
| Logging | Stdlib `log/slog` (JSON to stdout) |
| Ingress / TLS | Cloudflare Tunnel (`cloudflared`); no reverse proxy on the server in v1 |
| Deploy | systemd services on Debian; binary cross-compiled on the Mac (`CGO_ENABLED=0`) and copied over |
| Local dev | Homebrew Postgres + Go + Node on macOS; no Docker |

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
  picks_seen_at   timestamptz null   -- latest pick the photographer has seen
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
  copy_bytes      bigint null        -- disk space of the web copies; null until measured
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

**Capture time:** `photos.taken_at` holds the camera's wall-clock time (EXIF `DateTimeOriginal`) stored as if it were UTC, with any offset ignored, so it never shifts with the time zone of the uploader's browser or the server. A photo shot at 14:03 shows 14:03 everywhere. Zip entries carry only that wall clock as a DOS date and time (or `created_at` in the server's local zone when there is no `taken_at`), with no extended timestamp, so unzip tools and Lightroom show the camera's time as it is.

**Media paths:** `/var/lib/palla/media/{galleryId}/{photoId}/{size}.jpg` with sizes `s` (400px long edge, grid), `t` (800px, grid on sharper screens), `m` (1600px, viewer on phones, wide tiles), `l` (2560px, viewer). JPEG quality 0.82, and 0.9 for `l`, where compression is what softens the photo. Usually 0.7 to 1.3 MB per photo in total, so 100,000 photos ≈ 100 GB of disk. A photo uploaded before `t` existed has none until a rebuild; `/img/:id/t` serves its `m` meanwhile.

**Drive layout:** `My Drive/Palla/{Gallery title}/` with originals under their original filenames. Folder IDs are stored, so renames in Drive don't break anything.

## 8. Key flows

### 8.1 Photographer sign-in
1. `/auth/google` → Google consent with `openid email profile drive.file`, `access_type=offline`, `prompt=consent` on first link.
2. Callback exchanges the code, upserts `users`, stores the encrypted refresh token, and creates the `Palla` root folder in Drive if missing.
3. Sets an `HttpOnly; Secure; SameSite=Lax` session cookie and redirects to `/galleries`. A sign-in that fails lands there too, with `?auth_error=` saying why.

Access tokens are refreshed on demand and cached (encrypted) until ~5 min before expiry. If a refresh fails with `invalid_grant`, mark credentials `revoked` and prompt the photographer to reconnect; galleries stay viewable (copies are on our disk) but downloads pause. A refresh token that can't be decrypted (a lost `TOKEN_ENCRYPTION_KEY`) prompts a reconnect too, but isn't marked `revoked`, so putting the key back also works. A call to Google fails if no answer starts within 30 seconds.

### 8.2 Create gallery
`POST /api/galleries` → create Drive folder under the root → insert row with a random slug (10+ chars base62).

### 8.3 Upload (site → Drive)
For each dropped file, the browser runs up to 3 files in parallel:
1. **Resize locally:** decode with `createImageBitmap` (respects EXIF orientation), render `s/t/m/l` on `OffscreenCanvas` with high-quality smoothing, read dimensions and capture date.
2. **Register:** `POST /api/galleries/:id/photos` with filename, size, mime, dimensions. The server inserts a `photos` row (`uploading`) and opens a **Drive resumable upload session** (parent = gallery folder) with the photographer's token, sending the browser's `Origin` so the session URL can be used cross-origin. This is a direct `POST https://www.googleapis.com/upload/drive/v3/files?uploadType=resumable` (the Go Drive client handles uploads internally and doesn't expose the session URL); the `Location` header is the session URL. Returns `{ photoId, uploadUrl }`.
3. **Upload original:** the browser PUTs the file straight to `uploadUrl` in chunks (e.g. 8 MB), resuming on failure. Originals never pass through our server.
4. **Upload copies:** `PUT /api/photos/:id/sizes/:size` → written to the media directory.
5. **Complete:** `POST /api/photos/:id/complete` with the Drive file ID; the server confirms it with `files.get` and marks the photo `ready`.

**Scheduled jobs.** `palla serve` runs `internal/jobs` once an hour, the first run 1 minute after start. Each job logs a count and never stops the server:
1. delete `uploading` photos older than 24 h, with their media;
2. delete expired sessions;
3. remove media directories with no matching row (UUID-named, older than 1 h; other names and files at the media root are left alone);
4. re-check up to 50 `missing` photos not checked in the last 24 h (see 8.6).

*Verified 2026-12-18 (Chrome, Safari):* the browser uploads straight to a Drive resumable session URL with no CORS errors, and an interrupted upload resumes from the last acknowledged byte. The fallback (originals streamed through the server and resized there) is not needed.

Errors to surface clearly: Drive storage full (`storageQuotaExceeded`), revoked access, unsupported file type.

### 8.4 Client viewing
1. The server renders `/g/:slug` from `gallery.Service.PublicGallery` (`internal/clientpage`); there is no SPA or API call. Open galleries get the photo grid; password-protected ones a password form; unknown and expired links the same 404 "Gallery not found" page.
2. If the gallery has a password, the client posts it; on success the server sets a signed, gallery-scoped cookie `palla_ga_<galleryID>` = `<expiresUnix>.<mac>` (HMAC-SHA256 with `COOKIE_SIGNING_KEY` over the gallery ID, expiry and a fingerprint of the password hash; `Path=/`, 30 days, `HttpOnly`, `SameSite=Lax`, `Secure` on https). Changing or removing the password invalidates every earlier cookie. Wrong attempts are rate-limited per client IP + gallery: a burst of 5, then 1 every 12 s (`rate.NewLimiter(rate.Every(12*time.Second), 5)`); limiters idle for 10 minutes are dropped. A client with no attempt left is refused before the password is checked, even the right one; a right password costs nothing. Argon2 checks are also capped process-wide at 4 at once; a request waits up to 5 s for a slot, then gets 429 with the "Too many attempts" page and `Retry-After: 5`, and no attempt is charged. **Client IP:** `CF-Connecting-IP` is trusted only when the request's `RemoteAddr` is a loopback address (`cloudflared` and the Vite proxy both connect from localhost); otherwise it is the host part of `RemoteAddr`. Rate-limit keys use the full address for IPv4 and the /64 prefix for IPv6. The owner is never asked for the password.
3. Images load from `/img/:photoId/:size`. A signed-in owner gets their own photos; anyone else gets a ready photo only when its gallery is not expired and either has no password or the visitor holds a valid access cookie for it (step 2), and every other request is the same 404. The app then serves the file from disk with `http.ServeContent` (handles `ETag`, `If-None-Match` and range requests) and `Cache-Control: private, max-age=…`.
4. **Expired means not found.** Once `expires_at` has passed, the gallery is indistinguishable from an unknown link, for everyone at `/g`: `/g/:slug` and `/g/:slug/unlock` show the 404 "Gallery not found" page, the `/g/:slug/...` JSON routes answer 404 `not_found`, and a visitor's `/dl/gallery/:slug.zip` and `/dl/photo/:photoId` get the HTML 404. The owner gets the same at `/g/:slug`: there is no owner preview. The owner keeps the dashboard and their own downloads.
5. **An expired link never serves again.** Moving the expiry into the future, or clearing it, on a gallery that had expired gives the gallery a new slug in the same statement as the date change (`UpdateGallerySettings` tests the old `expires_at`), so the old slug stays a 404. Re-sharing an expired gallery means a new date, which gives a new link. A photographer can also make a new link at any time (`POST /api/galleries/:id/link`, see 8.6); the old slug answers 404 at once. Favorites and visitors are keyed by gallery ID, so they carry over to the new link, and so do visitors' cookies.
6. **Known limit.** A new link does not revoke what a visitor already holds on an open gallery: `/img/:photoId/...` and `/dl/photo/:photoId` URLs they have keep working, because those routes check the photo's gallery, not the slug. Access cookies (`palla_ga_<galleryID>`) survive a new link for the same reason. Only the `/g/<slug>` entry points die. This is deliberate and not fixed.

### 8.5 Favorites
Client enters an email once per gallery (trimmed, lowercased, not verified in v1) → `gallery_visitors` row + visitor cookie `palla_v_<galleryID>` = `<visitorID>.<mac>` (HMAC-SHA256 over the gallery and visitor IDs; `Path=/`, 365 days, same flags as the access cookie). The cookie counts only while its visitor row still exists in that gallery. Toggling a heart writes to `favorites`. The gallery's Favorites tab shows each visitor's favorites, notes the photos someone else picked too, and has a "Copy filenames" button for each visitor and one for everyone's picks together: the favorites in gallery order, each filename without its extension, joined with `", "` (pastes into Lightroom's "Filename contains" filter). Opening it also records the latest pick shown in `galleries.picks_seen_at`, so the gallery list says "New picks" on every device until then.

### 8.6 Downloads
- **Single photo:** `GET /dl/photo/:photoId` → access + `downloads` check → server calls Drive `files.get?alt=media` with the owner's token and pipes the stream to the client with `Content-Disposition: attachment` (UTF-8 filename via `mime.FormatMediaType`, the original filename kept). Nothing is written to disk.
- **Whole gallery:** `GET /dl/gallery/:slug.zip` (Gin's param is `:file`, which must end in `.zip`) → server fetches originals one at a time and streams them into a zip (`archive/zip`, `Store` method, since JPEGs don't compress). Nothing is written to disk.
- These are pages a browser navigates to, so refusals are HTML pages from `internal/clientpage`, never JSON. The owner can always download their own galleries, even with downloads off or the gallery expired. If Google access is revoked, downloads pause with a page saying so.
- An original that is trashed or gone in Drive (the photographer deleted it there) makes the photo `missing`. Drive still serves a trashed file by ID, so each download first reads the file's `trashed` flag and treats a trashed file like a 404. A missing photo leaves the client grid, is skipped in zips, and the photographer's gallery page flags it "Missing from Drive" (its Delete still works).
- **Re-checking.** Only `missing` photos are re-checked: the hourly job takes up to 50 not checked in the last 24 h (`photos.missing_checked_at`), and a photographer can press "Check again" (`POST /api/photos/:id/recheck`). A file that exists in Drive and isn't trashed becomes `ready` again. Only owners with active Google access are re-checked. A `ready` photo trashed in Drive stays visible until someone downloads it (which flags it) or `palla media rebuild` runs.

**New link.** `POST /api/galleries/:id/link` (signed-in owner, Origin-checked like every write, no body) replaces the gallery's slug with a fresh random one and returns the gallery JSON with the new `slug`. Another photographer's or an unknown gallery is 404 `not_found`. The old slug stops working at once. The Settings tab offers it as "Replace", beside the link.

### 8.7 Deleting
- Photo deleted on the site → move the Drive file to trash (recoverable), delete the row, remove `{MEDIA_DIR}/{galleryId}/{photoId}`.
- Gallery deleted → trash the Drive folder, delete the row (cascades), remove `{MEDIA_DIR}/{galleryId}`.
- If Drive says a file or folder is not found, it counts as already gone. If Google access is revoked, a photo or gallery delete fails with 409 `reconnect_required` and nothing is deleted. Media removal errors are logged, not returned.
- Photographer deletes their account (typing their email to confirm) → revoke the Google token (a failure is logged and the delete continues), delete all their rows (cascades) and media, end the session; leave their Drive untouched.

### 8.8 Rebuilding copies
`palla media rebuild [--gallery <id>]` (a subcommand of the same binary) downloads originals from Drive and regenerates the web-sized copies. Used after a disk loss or when sizes/quality change. This is why the media directory doesn't need backing up. It also refreshes each photo's width, height and `taken_at` from the original (EXIF `DateTimeOriginal` as wall clock, see §7), so run it once after the first M4 deploy to fix older photos. Run it as `sudo systemd-run --uid=palla --gid=palla -p EnvironmentFile=/etc/palla/palla.env --pty --wait /usr/local/bin/palla media rebuild [--gallery <id>]`: the env file is loaded only by systemd, so a plain `sudo -u palla palla media rebuild` has no configuration, and the command refuses to run as root (the copies would be unreadable by `palla serve`). A config or database setup failure prints only the error and exits 1, with no report line. Copies match the browser's: sizes `s` 400, `t` 800, `m` 1600, `l` 2560 on the long edge, never upscaled, JPEG quality 82 (90 for `l`), EXIF orientation applied, transparent pixels painted white. An RGB color profile in the original (Adobe RGB, Display P3) is carried into the copies, because Go's encoder drops it and the colors would shift; the browser converts to sRGB instead. An original over 200 MB is refused. A trashed original marks the photo `missing` and the run continues; photographers whose Google access is revoked are skipped; the command exits non-zero if anything failed. Peak memory is about 500 MB on 24 MP originals, 650 MB on 45 MP and 1.2 GB at the 150 MP cap: only the large copy is scaled from the original, the smaller ones come from it, and memory is returned between photos.

## 9. Security

- Secrets (Google client secret, token-encryption key, cookie-signing key, DB password) live in `/etc/palla/palla.env` (`root:palla`, `0640`), loaded by systemd, never in the repo.
- Refresh/access tokens encrypted at rest with AES-256-GCM.
- Gallery passwords hashed with Argon2id. At most four are hashed at once, checking and setting together.
- Cookies: `HttpOnly`, `Secure`, `SameSite=Lax`.
- **Origin check:** `POST`, `PUT`, `PATCH` and `DELETE` on every route must carry an `Origin` equal to the origin of `PUBLIC_URL` (scheme, host and port, case-insensitive, default ports normalised). With no `Origin`, the request passes only when `Sec-Fetch-Site` is absent, `same-origin` or `none`. Otherwise 403: JSON routes answer `{"error":"bad_origin"}`, `/g/:slug/unlock` an HTML page.
- **Security headers** on every response: `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: same-origin`, and `Cache-Control: no-store` unless the handler sets its own, because Cloudflare otherwise keeps even a 404. With an https `PUBLIC_URL`, also `Strict-Transport-Security` for a year.
- **https only:** with an https `PUBLIC_URL`, a page load the proxy marks `X-Forwarded-Proto: http` is redirected to the same path over https. The header counts only from a loopback address, like `CF-Connecting-IP`.
- **Storage limit:** each photographer's web copies may take `STORAGE_LIMIT_GB` (default 5, about 4,000 photos; 0 for no limit), except the accounts in `UNLIMITED_EMAILS`. Originals are in their Drive and don't count. The browser says how big a photo's copies are when it registers it, and that space is held from then on, so a photo that won't fit is refused (403 `storage_limit`) before its original goes to Drive. Copies that turn out bigger count at their real size. Deleting a photo gives its space back, and an abandoned upload's is freed when the hourly job removes it. The Account page shows the total and what each gallery takes. The limit is per Google account, so the disk space check below is the backstop.
- **Disk space:** new photos and copies are refused (507 `server_full`) while less than 2 GB is free, so uploads can't fill the disk Postgres is on.
- **JSON bodies:** every JSON endpoint decodes strictly (unknown keys, trailing data and a `null` body give 400 `invalid_request`) behind a 16 KiB cap (`DELETE /api/me` 4 KiB); over the cap is 413 `request_too_large`, and a body that isn't `application/json` is 415 `unsupported_media_type`.
- Gallery slugs and photo IDs are unguessable; every `/img` and `/dl` request is access-checked anyway.
- Never hand a photographer's Google token to a client browser.
- In-memory rate limiting (fine for a single process), keyed per client IP unless noted; limiters idle for 10 minutes are dropped. A refusal is 429 with `Retry-After` in seconds: `{"error":"rate_limited"}` on JSON routes, an HTML page ("Too many requests. Try again in a minute.") on `/dl` and `/auth`. `/img` and `/api` are not limited: grid speed is the product, and `/api` needs a signed-in photographer.

  | Route | Limit |
  |---|---|
  | `GET /auth/google`, `GET /auth/google/callback` | burst 10, then 1 every 6 s |
  | `GET /dl/photo/:photoId` | burst 60, then 1 per second |
  | `GET /dl/gallery/:file` | burst 5, then 1 per minute; at most 2 zips streaming at once per key |
  | `POST /g/:slug/visitor` | burst 30, then 1 per second |
  | `PUT`/`DELETE /g/:slug/favorites/:photoId` | burst 60, then 1 per second per visitor (`v|<visitorID>` with a valid visitor cookie, else the IP), and also burst 600, 10 per second per IP |
  | password attempts | see 8.4 |

  Favorites are keyed by visitor so many guests behind one venue NAT don't share a bucket.
- Server: no inbound ports open to the internet (Cloudflare Tunnel dials out); `ufw` denies inbound except SSH from the LAN; `palla` and Postgres listen on localhost only; `palla` runs as an unprivileged user with systemd hardening; `unattended-upgrades` keeps Debian packages patched.

## 10. Deployment and operations

Decided: the `palla` binary runs under **systemd** on the home Debian server, Postgres comes from Debian packages, and traffic arrives through **Cloudflare Tunnel** (the domain's DNS is already on Cloudflare). No Docker in production.

### Server layout

| What | Where |
|---|---|
| Binary | `/usr/local/bin/palla` (previous version kept as `palla.prev`) |
| Config + secrets | `/etc/palla/palla.env` (`root:palla`, `0640`) |
| Web-sized copies | `/var/lib/palla/media` (systemd `StateDirectory=palla`) |
| Service user | `palla` (system user, no login shell) |
| Database | Postgres 17, database + role `palla`, localhost only |
| Tunnel | `cloudflared` service; public hostname `gallery.<domain>` → `http://127.0.0.1:8080` |

**One-time setup:** copy `deploy/` and `scripts/` to the server and run `sudo LAN_CIDR=<lan>/<bits> scripts/server-setup.sh` (`LAN_CIDR` is the network SSH is allowed from, e.g. `192.168.1.0/24`). It installs `postgresql` and `cloudflared`, creates the `palla` user, database and role, creates `/etc/palla` with a starting env file, installs the unit files, enables `palla-backup.timer`, `ufw` (deny all inbound, allow SSH from the LAN only) and `unattended-upgrades`. Optional `BACKUP_DIR=<path>` moves backups off the default. It is safe to run again; `deploy.sh` doesn't refresh unit files, so re-run it whenever the units change. [first-deploy.md](first-deploy.md) is the step-by-step checklist.

**Google consent screen:** production needs its publishing status set to "In production". In "Testing", Google expires refresh tokens after 7 days, which would disconnect every photographer weekly.

**`palla.service` essentials:** `User=palla`, `EnvironmentFile=/etc/palla/palla.env`, `ExecStart=/usr/local/bin/palla serve`, `Restart=on-failure`, `StateDirectory=palla`, plus hardening (`NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`).

**Deploys** (`scripts/deploy.sh`, run from the Mac): build the web app → `CGO_ENABLED=0 GOOS=linux GOARCH=<server arch> go build` → `scp` the binary, `backup.sh` and `deploy-remote.sh` into a private temporary directory on the server (removed afterwards) → run `deploy-remote.sh` there with sudo: move the current one to `palla.prev`, swap the new one in → `systemctl restart palla`. It first installs `backup.sh` to `/usr/local/lib/palla/` and takes a backup (`systemctl start palla-backup`); if that fails, the deploy stops before touching the binary. After the restart it polls `/healthz` on the port from `LISTEN_ADDR` for up to 20 s, counting it only while the `palla` process holds that port (another site on a shared server could answer too); if that fails, it swaps `palla.prev` back, restarts and exits 1. Usage: `scripts/deploy.sh <ssh-host> [amd64|arm64]` or `make deploy HOST=<ssh-host> ARCH=<arch>`. Migrations run on start. Rollback = swap `palla.prev` back and restart.

**Migrations stay additive within a release:** no drops or renames until a release whose code no longer uses the column. goose lets an older binary start against a newer schema, so `palla.prev` rollback keeps working. M4's `00004` only adds `photos.missing_checked_at` and an index. All dependencies are pure Go, so cross-compiling from the Mac needs no C toolchain.

### Networking
- `palla` listens on `127.0.0.1:8080` only. No router port forwarding.
- Client IP (for rate limiting) comes from the `CF-Connecting-IP` header, trusted only when the request arrives from a loopback address, which only `cloudflared` can do (8.4).
- Cloudflare caveats: their terms discourage proxying mainly large files/images, which is fine at v1 scale. The free plan caps request bodies at 100 MB; that doesn't affect us because originals go straight to Drive and copies are small.
- Home connection is 1 Gb fiber. Client load isn't planned for in v1.
- If download volume grows, revisit ingress: move to a small VPS relay (Caddy + WireGuard to home).

### Backups, monitoring, logs
- **Backups:** `palla-backup.timer` runs `palla-backup.service` nightly at 03:30 (`Persistent=true`), which runs `/usr/local/lib/palla/backup.sh` as `palla` (peer auth): `pg_dump -Fc palla` to `palla-YYYY-MM-DD-HHMMSS.dump.tmp` (the time keeps same-day dumps, such as a pre-deploy one and the nightly one, from replacing each other), renamed to `.dump` on success, and dumps older than 14 days are deleted. A failed dump leaves no `.dump` and the unit fails. Media is rebuildable from Drive (§8.8); originals are in photographers' Drives.
  - **Same disk by default:** dumps go to `/var/backups/palla` on the same disk as Postgres. That guards against bad data and mistakes (a wrong delete, a bad migration), not against a dead disk.
  - **Another location:** run `BACKUP_DIR=<path> scripts/server-setup.sh` (with `LAN_CIDR`) to point the unit at another mounted disk; it writes the drop-in `palla-backup.service.d/target.conf` with the literal path, because systemd can't expand variables in `ReadWritePaths`. To copy dumps off the machine, add your own `rsync` or `rclone` of that directory (for example a second timer).
  - **Permissions:** the directory is `0700` and dumps `0600`, owned by `palla`, because they hold client emails and encrypted refresh tokens.
  - **Keys:** `TOKEN_ENCRYPTION_KEY` lives only in `/etc/palla/palla.env`, never next to the dumps (don't copy that file into the backup location). Restoring without it works, but every photographer has to reconnect Google.
- **Monitoring:** `/healthz`; an external uptime check pings the public URL, which also catches tunnel or home-internet outages.
- **Logs:** `slog` JSON to stdout → journald (`journalctl -u palla`).

### Local development (Mac, no Docker)
- **Tools:** `brew install go node postgresql@17`, `brew services start postgresql@17`, then `createdb palla_dev` and `createdb palla_test`.
- **Google:** a separate OAuth client ("Palla dev") in the same Cloud project, redirect URI `http://localhost:5173/auth/google/callback` (Google allows plain http for localhost). The consent screen stays in Testing mode with the owner's account as a test user. Dev uses its own Drive root folder (`DRIVE_ROOT_NAME="Palla (dev)"`) so test galleries don't mix with real ones.
- **Run:** terminal 1: `make dev-api` (`WEB_DEV=1 go run ./cmd/palla serve`, so client gallery pages load their script and styles from Vite even when `web/dist` holds an old build) with `.env.local` (`PUBLIC_URL=http://localhost:5173`, `MEDIA_DIR=./.data/media`). Terminal 2: `cd web && npm run dev`; Vite proxies `/api`, `/auth`, `/img`, `/dl` and `/g/` to `:8080`, so the browser sees one origin and cookies just work. Writes only work through `http://localhost:5173` (the `PUBLIC_URL` origin): the Origin check refuses other origins, so the API at `:8080` answers 403 to unlocks, hearts and so on. Optional: `air` to reload Go on save.
- **Cookies:** the `Secure` flag is set only when `PUBLIC_URL` is https, so local http works in every browser.
- **Production-like run:** `make build && ./bin/palla serve` serves the embedded web app on `:8080`. Writes there need `PUBLIC_URL=http://localhost:8080`, because of the Origin check.
- **Testing on a phone / real domain (optional):** a second named tunnel maps `dev-gallery.<domain>` → `localhost:8080` on the Mac; add that redirect URI to the dev OAuth client.
- **Tests:** `go test ./...` against `palla_test` (each test in a rolled-back transaction); Drive calls sit behind an interface with an in-memory fake. Frontend: `npm test` (Vitest).

## 11. Repository layout

```
palla/
  README.md
  docs/architecture.md
  docs/handoff.md          dated snapshot: progress, decisions, open items
  docs/first-deploy.md     checklist for the first deploy
  go.mod
  Makefile                 dev, build, test, deploy shortcuts
  cmd/palla/               main: `palla serve`, `palla media rebuild`
  internal/
    httpapi/               routes, handlers, middleware (auth, origin check, rate limit)
    clientpage/            client gallery pages (html/template), client asset lookup
    auth/                  sessions, gallery-access cookies
    google/                OAuth, token refresh + encryption, Drive client, resumable sessions
    gallery/               galleries, photos, favorites (business logic)
    media/                 disk layout, serving copies, rebuild
    download/              streaming zip writer only (download routes live in httpapi, access rules in gallery)
    account/               account deletion (revoke Google token, delete rows and media)
    secret/                AES-GCM token encryption, Argon2id gallery passwords
    jobs/                  scheduled cleanup
    config/                env loading
    db/                    sqlc-generated queries
  db/
    migrations/            goose SQL migrations (embedded)
    queries/               SQL for sqlc
  sqlc.yaml
  web/                     React + Vite app (dashboard, uploader)
    src/client/            client gallery script and styles (second Vite entry)
    dist/                  build output, embedded into the binary
  deploy/
    palla.service
    palla-backup.service
    palla-backup.timer
    cloudflared.yml.example
    palla.env.example
  scripts/                 server-setup.sh, deploy.sh, deploy-remote.sh, backup.sh, scripts_test.sh
  .github/workflows/ci.yml CI: web, Go (Postgres 17), sqlc diff and script tests on every PR
  .env.local.example       local dev config
```

The API contract between `web/` and the Go server is plain JSON; request/response types are written once in Go and mirrored in `web/src/api/types.ts` (generation via an OpenAPI spec can come later if it drifts).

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
