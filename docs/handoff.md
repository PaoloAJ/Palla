# Palla handoff

Snapshot of where the project stands on 2026-12-28. It's for whoever picks the work up next.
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
| M5: first deploy | Production Google client, server, tunnel; live at palla.anilov.dev since 2026-12-27. Setup steps, a health check that works on a shared server, a privacy policy | PRs #9, #10, #11, #12 |
| Landing page | A public page at `/`; the app starts at `/galleries` | PR #13 (`defd85b`) |
| Sharper photos | Larger, sharper copies and picks by screen size | PR #14 (`c343cdd`) |
| App screens | Reworked photographer's screens, clearer hearts, picks counted per gallery | PR #15 (`b1e7d6e`) |
| License | AGPL, version 3 | PR #16 (`2300cd3`) |
| New picks | Seen on one device, seen on all of them | PR #17 (`5d6ffa7`) |
| Gallery landing | The landing page is a gallery to try; new README | PR #18 (`0b24a68`) |
| M4 and M5 review | Read against their plans and tested for edge cases; fixes for what it found | PR #19 (`9151185`) |
| Storage limit | Open sign-ups, with 5 GB of web copies per photographer | The PR that adds this line |

**Next:** the checks from [first-deploy.md](first-deploy.md) that need real use (a phone on cellular data, a missing original, a restored backup).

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
- **Replacing a link:** every gallery's Settings tab has a "Replace" button beside the link. The old link stops working at once.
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
- **Open sign-ups:** anyone with a Google account can use Palla, with a storage limit each (`STORAGE_LIMIT_GB`). The server's owner is exempt (`UNLIMITED_EMAILS`).
- **Deleting an account** requires typing the account's email.

**Deploy**
- **Migrations stay additive within a release,** so rolling back to `palla.prev` keeps working.

## Open items

**M5**
- Finish the real-use checks in [first-deploy.md](first-deploy.md).

**Left as is after the M4 and M5 review**
- **Re-check job:** 50 or more missing photos Google won't answer for can hold up other photographers' re-checks.
- **Token race:** a refresh finishing in the same instant as a new sign-in can overwrite the new token; signing in again fixes it.
- **Jobs:** a crash in a background job restarts the server instead of being contained.
- **Headers:** no Content-Security-Policy yet.

**Deferred minors from M4** (full list in PR #7)
- **Favorites:** each toggle makes one extra gallery lookup.
- **Jobs:** they mix Go and database clocks (harmless while both run on one machine), and shutdown doesn't wait for them.
- **Expiry boundary:** a millisecond window; a slug collision on a new link would be a 500.

**Left as is in the client gallery cleanup** (PR #6)
- A phone visitor who picked the grid sees the first tiles at full width on reload.

**Client gallery**
- Two manual browser checks from its plan have no recorded result.

## Documents

- `README.md`: what Palla does, how to run it on a computer or a server, settings.
- `docs/architecture.md`: design, data model, flows, security, deployment.
- `docs/first-deploy.md`: checklist for the first deploy.

Each milestone's plan is kept outside the repository, on the main development machine.
