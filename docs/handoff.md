# Palla handoff

Snapshot of where the project stands on 2026-12-20, `main` at `5bd52ff`. It's for whoever picks the work up next.
- [architecture.md](architecture.md) stays the source of truth for how things are built.
- This file is a dated summary: progress, decisions, open items and how work gets merged.

## Where things stand

| Milestone | What it delivered | Merged |
|---|---|---|
| M1: foundation and sign-in | Go server, Google sign-in with `drive.file`, encrypted tokens, sessions, Drive upload spike | Committed straight to `main` (through `999f5dd`); test audit `c7eb856` |
| M2: galleries and upload | Galleries with a matching Drive folder, direct browser-to-Drive upload, web-sized copies made in the browser | PR #1 (`ab5c6ae`) |
| Proof design and client gallery | Light/dark "Proof" restyle, the server-rendered client gallery at `/g/:slug` (grid, reel, viewer) | PR #2 (`d26d6ba`) |
| M3: client access, favorites, downloads, deletes | Password galleries, client favorites, single and zip downloads streamed from Drive, deleting photos, galleries and accounts | PR #3 (`c821247`) |
| CI | GitHub Actions on every PR and on pushes to `main` | PR #4 (`e3238c5`) |
| Dev fix | `WEB_DEV` so client pages load from Vite in local dev | PR #5 (`f106c68`) |
| Client gallery cleanup | Viewer fixes, Copy link on http, CSS nits, photo-order tiebreak, thin tests | PR #6 (`f205277`) |
| M4: hardening and deploy | Strict JSON, Origin check, security headers, rate limits, background jobs, re-checking missing photos, capture times, `palla media rebuild`, expiring links, deploy files and scripts | PR #7 (`5bd52ff`) |

**In progress:** M5, the first real deploy on the home server. It had no branch yet at this snapshot.

**After M5:** one combined review and test pass over M4 and M5, against their plans, plus edge cases. M4 was merged on green CI without a separate audit.

## How work gets merged

- **Branches and PRs:** branch off `main` and open a pull request; every merge into `main` goes through one, merged with a merge commit. Merged branches are kept, not deleted.
- **Required checks:** `main` requires four green checks before a merge, admins included:
  - "Web tests and build": Vitest, then `npm run build` with `tsc -b`, the Vite build and the client bundle size budget;
  - "Go tests and build": gofmt, `go mod tidy -diff`, `go vet`, `go test -race -shuffle=on ./...` on PostgreSQL 17, and `CGO_ENABLED=0` builds for linux/amd64 and arm64;
  - "Generated queries up to date": `sqlc diff` with sqlc 1.31.1;
  - "Server scripts": `make test-scripts` (bash syntax, shellcheck, the script tests).

  Force-pushes to `main` and deleting it are blocked.
- **Commit messages:** plain, imperative and capitalized, with no trailers.
- **Never committed:** `.env.local` or anything holding secrets.
- **Before opening a PR:**
  - run `go test ./...` and `cd web && npx vitest run`;
  - run `npm run build` if the web app changed;
  - run `make sqlc` after editing `db/queries` or `db/migrations`, and commit the generated code.

## Local development

- Two terminals: `make dev-api` (API on :8080 with `WEB_DEV=1`) and `make web-dev` (Vite on :5173).
- Open the app at `http://localhost:5173`. Writes only work there, because the Origin check refuses other origins.
- Tests use the `palla_test` database (`TEST_DATABASE_URL` overrides it). Each test runs in a transaction that is rolled back.
- **Gotchas:**
  - After pulling dependency changes, run `npm install` in `web/`; an old `node_modules` breaks the build.
  - `TestServeLifecycle` in `cmd/palla` skips unless the web app has been built (`cd web && npm run build`), because the binary embeds `web/dist`.
  - `go run` embeds whatever `web/dist` holds. `WEB_DEV=1` is what keeps a stale build there from breaking the client pages in dev.

## Decisions made along the way

**Expiry and links**
- **Expired means "not found":** an expired gallery's link shows the same "Gallery not found" page as an unknown link, to everyone, including the owner at `/g/:slug`. The owner still has the gallery in the dashboard and can download it.
- **An old link never comes back:** reopening an expired gallery (a later expiry, or none) gives it a new link.
- **"Make a new link":** every gallery's settings page has this button. The old link stops working at once.
- **Favorites carry over:** they and the visitor cookie are keyed by gallery, so a client opening the new link in the same browser keeps their picks.
- **Known limit, accepted:** a new link does not cut off someone who already has a photo's `/img` or `/dl/photo` address, or an access cookie from unlocking the gallery. Only the old link stops working.

**Drive**
- **Scope:** only `drive.file`. Palla sees only the files it created.
- **Missing originals:** an original deleted or trashed in Drive marks the photo missing. It's skipped in zips, hidden from clients and flagged for the photographer. A daily job re-checks missing photos, and a "Check again" button does it on demand.
- **Account delete:** revokes the Google token and leaves the photographer's Drive untouched.

**Backups**
- **Schedule:** a nightly `pg_dump` into `/var/backups/palla`, on the same disk as Postgres, kept about two weeks.
- **Coverage:** this guards against bad data and mistakes, not a dead disk. Copying dumps off the machine is optional.
- **Keys:** keep `TOKEN_ENCRYPTION_KEY` (and the rest of `/etc/palla/palla.env`) outside the backups.
- **Media:** not backed up. `palla media rebuild` regenerates it from Drive.

**Client gallery**
- **Controls bar:** the favorites filter lives in it, in the order Favorites, Grid/Reel, theme.
- **View choice:** grid or reel is remembered in a `palla_view` cookie, so the server serves full-width images to reel visitors from the start.
- **Gallery passwords:** 4–128 characters and not trimmed. The owner is never asked for the password.

**Accounts**
- **Deleting an account** requires typing the account's email.

**Deploy**
- **Migrations stay additive within a release,** so rolling back to `palla.prev` keeps working.

## Open items

**Before or during M5**
- The manual check on the home server from PR #7:
  - set up the server and deploy;
  - sign in and upload from a phone and the Mac;
  - test a client link on cellular data (unlock, hearts, single download, zip and its capture times);
  - trash and restore an original, then "Check again";
  - delete media, then rebuild;
  - run a backup and restore it into a scratch database;
  - deploy a broken binary and confirm the rollback.
- After the first deploy, run `palla media rebuild` once (the command is in the README), to fix capture times and sizes of photos uploaded before M4.
- Architecture §10 has two "One-time setup" paragraphs to merge.

**Deferred minors from M4** (full list in PR #7)
- **Rebuild:** peak memory reaches about 1.4 GB at the 150 MP cap, and originals aren't byte-capped.
- **Unlock:** `Retry-After` reports the fixed 12 s interval, not the exact wait.
- **Viewer counter:** it can read "0 / n" after un-hearting the open photo while filtering.
- **HTML pages:** unknown `/g/` subpaths and non-GET `/dl` requests still answer JSON instead of an HTML page.
- **Jobs:** they mix Go and database clocks, and shutdown doesn't wait for them.
- **Expiry boundary:** a millisecond window; a slug collision on a new link would be a 500.
- **`deploy.sh`:** fixed `/tmp` paths.
- **Expiry confirm:** its wording when today is picked.
- **"New link" notice:** stays visible until reload.

**Left as is in the client gallery cleanup** (PR #6)
- A phone visitor who picked the grid sees the first tiles at full width on reload.

**Plans with open steps**
- The client gallery plan's two manual browser checks have no recorded result.

## Documents

**Tracked in the repo**
- `README.md`: what Palla does, local development, running in production, configuration.
- `docs/architecture.md`: design, data model, flows, security, deployment.

**Local only** (git-ignored, on the main development machine)
- Specs in `docs/superpowers/specs/`: `2026-12-18-client-gallery-and-proof-design.md` (approved and built).
- Plans in `docs/superpowers/plans/`, each with a status line at the top:

| Plan | Status |
|---|---|
| `2026-12-14-m1-foundation-and-sign-in.md` | done |
| `2026-12-18-m2-galleries-and-upload.md` | done |
| `2026-12-19-proof-and-client-gallery.md` | done; two manual checks unrecorded |
| `2026-12-19-m3-client-access-favorites-downloads-deletes.md` | done |
| `2026-12-20-m4-hardening-and-deploy.md` | done; the server check is part of M5 |
