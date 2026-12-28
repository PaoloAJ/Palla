# Palla

Client photo galleries for photographers, with the originals in your own Google Drive.

You send a client a private link. They look through the photos on whatever is in their hand and heart the ones they want. You get the filenames, ready to paste into Lightroom. The originals never leave your Drive, so there is no gallery storage to pay for.

![Palla's landing page, with a sample gallery to try](docs/images/landing.jpg)

Try it at [palla.anilov.dev](https://palla.anilov.dev), or run your own:

- [Try it on your computer](#try-it-on-your-computer), about 15 minutes, most of it in Google's console
- [Run it on a server](#run-it-on-a-server), for galleries your clients can open

## What it does

**For photographers**

- Sign in with Google. Each gallery you make gets a matching folder in your Drive.
- Drag photos in. The originals go to that folder, and the lighter copies your client sees are made in your browser.
- Set a password, an end date, a cover, and whether downloads are allowed. Once a gallery ends, its link is gone for good; reopening it makes a new one.
- See what each client picked and copy the filenames.

**For clients**

- Open the link, and enter the password if there is one. There is no account to make.
- Heart photos (with an email address, so you know whose picks they are), and download one photo or the whole gallery as a zip.

**What it doesn't do:** photos you add straight to Drive don't show up in the gallery, and there are no prints, payments, video, RAW or HEIC. It takes JPEG and PNG.

## How it works

- **Originals** go straight from your browser to your Google Drive. Palla asks only for access to the files it creates (`drive.file`), never the rest of your Drive.
- **Web-sized copies** are stored on the server's disk, so galleries open fast.
- **Downloads** stream the original from Drive through the server.
- **The server** is one Go program with the web app inside it, and a PostgreSQL database.

[docs/architecture.md](docs/architecture.md) has the full design and the reasons behind it.

## Try it on your computer

These commands are for macOS with [Homebrew](https://brew.sh). On Linux, install the same tools from your package manager. You don't need Docker.

**1. Install the tools.** Palla needs Go 1.27, Node.js and PostgreSQL 17.

```sh
brew install go node postgresql@17
brew services start postgresql@17
export PATH="$(brew --prefix postgresql@17)/bin:$PATH"   # Homebrew leaves it off your PATH
```

**2. Get the code and make the databases.** `palla_test` is only for the tests. Palla creates its tables when it starts.

```sh
git clone https://github.com/PaoloAJ/Palla.git
cd Palla
createdb palla_dev
createdb palla_test
cp .env.local.example .env.local
```

**3. Make a Google sign-in for it** in the [Google Cloud console](https://console.cloud.google.com/):

1. Create a project, and enable the **Google Drive API** in it (APIs & Services, Library).
2. Set up the consent screen (Google Auth Platform) for **External** users. Leave it in Testing, and add your own Google account as a test user.
3. Create an OAuth client of the type **Web application**, with the redirect URI `http://localhost:5173/auth/google/callback`.

**4. Fill in `.env.local`:**

- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, from the client you just made;
- `TOKEN_ENCRYPTION_KEY` and `COOKIE_SIGNING_KEY`: run `openssl rand -base64 32` once for each.

The rest already works as it is.

**5. Start it,** in two terminals:

```sh
make dev-api                          # the server, on port 8080
```

```sh
cd web && npm install && npm run dev  # the web app, on port 5173
```

Open <http://localhost:5173> and sign in. Your uploads go to a `Palla (dev)` folder in your Drive.

**If something doesn't work**

- **403 when you save, unlock or heart something:** you're on port 8080. Use `http://localhost:5173`; the server refuses changes from any other address.
- **`redirect_uri_mismatch` from Google:** the redirect URI in the Google client has to match step 3 exactly.
- **You have to sign in again after a week:** Google ends sign-ins after 7 days while the consent screen is in Testing.

## Run it on a server

You need:

- a computer running Debian 13 that stays on, reachable over SSH. A small one at home is enough. Allow 1.5 GB of free memory for rebuilding the copies of very large photos;
- a domain on Cloudflare. Palla is reached through a Cloudflare Tunnel, so you don't open any ports;
- the tools from step 1 above on your own computer, which builds Palla and copies it over.

**[docs/first-deploy.md](docs/first-deploy.md) goes through all of it, step by step.** In short:

1. **Google:** make a second OAuth client with the redirect URI `https://<your hostname>/auth/google/callback`, and publish the consent screen.
2. **Server:** copy `deploy/` and `scripts/` over and run the setup script. It installs PostgreSQL and cloudflared, creates the `palla` user and database, adds a nightly backup, and turns on a firewall that allows only SSH, only from `LAN_CIDR`. That network has to include the address you connect from, or you lock yourself out.

   ```sh
   ssh <host> mkdir -p palla
   scp -r deploy scripts <host>:palla/
   ssh -t <host> 'cd palla && sudo LAN_CIDR=192.168.1.0/24 scripts/server-setup.sh'
   ```

3. **Settings:** fill in `/etc/palla/palla.env` on the server.
4. **Tunnel:** point your hostname at Palla with cloudflared.
5. **Photos:** put [your own](#use-your-own-photos) on the landing page.
6. **Deploy** from your computer. Use `ARCH=arm64` if `ssh <host> uname -m` says `aarch64`.

   ```sh
   make deploy HOST=<host> ARCH=amd64
   ```

### Use your own photos

The photographs on the landing page are not free to reuse, so put your own there before other people see your copy:

1. List them in `internal/clientpage/landing.go`: the name, a description, and `Wide` for a landscape photo. Each row has one landscape photo (3:2) and two portraits (2:3), and `Phone` is the order on a phone.
2. Save each one in `web/src/landing/photos` as WebP, in every width: `NAME-800.webp`, `-1200`, `-1600` and `-2400` for a landscape photo, `NAME-400.webp`, `-600`, `-800` and `-1200` for a portrait.
3. The closing photo (`DSC08329`, in widths 1200, 1800, 2400 and 3000), its description and the "Photographs by" line are in `internal/clientpage/templates/landing.html`. `preview.jpg` (1200 by 630) is what a shared link shows.

`go test ./internal/clientpage` tells you if a file is missing.

### Updating

Pull the new version and run `make deploy` again. It backs up the database, swaps the program in, checks that it answers, and puts the old one back if it doesn't. If anything in `deploy/` changed, copy it over and run the setup script again too; it keeps your settings.

### Backups

- The database is dumped every night to `/var/backups/palla`, on the same disk. That covers mistakes, not a dead disk. Set `BACKUP_DIR=<path>` when you run the setup script to put the dumps somewhere else.
- Keep a copy of `/etc/palla/palla.env` away from the backups. Without `TOKEN_ENCRYPTION_KEY`, everyone has to connect Google again.
- The web-sized copies aren't backed up. [One command](docs/first-deploy.md#5-check-it-works) makes them again from Drive.

## Settings

Set these in `.env.local` on your computer and in `/etc/palla/palla.env` on a server.

| Name | What it is |
|---|---|
| `PUBLIC_URL` | the address people use, such as `https://gallery.example.com`, without a trailing slash |
| `LISTEN_ADDR` | where the server listens. Default `127.0.0.1:8080` |
| `DATABASE_URL` | the PostgreSQL connection |
| `MEDIA_DIR` | where the web-sized copies are kept |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | your Google OAuth client |
| `DRIVE_ROOT_NAME` | the Drive folder that holds the galleries. Default `Palla` |
| `CONTACT_EMAIL` | optional. Shown on the landing and privacy pages |
| `SOURCE_URL` | optional. The address of the source code, linked from the landing page. If you run a changed version for other people, link your own code here |
| `STORAGE_LIMIT_GB` | how much space each photographer's web-sized copies may take, about 800 photos per GB. Default 5; 0 means no limit |
| `UNLIMITED_EMAILS` | optional. Google accounts the storage limit doesn't apply to, such as your own, separated by commas |
| `TOKEN_ENCRYPTION_KEY` | encrypts the stored Google tokens: 32 bytes, base64 |
| `COOKIE_SIGNING_KEY` | signs the cookies: 32 bytes or more, base64 |
| `WEB_DEV` | development only, set by `make dev-api`. Client pages load their script and styles from the Vite dev server |

## Working on the code

**Built with:** Go (Gin, pgx, sqlc, goose), React, TypeScript and Vite, PostgreSQL 17.

```
cmd/palla/     the program: serve, media rebuild
internal/      server code; the landing page and client galleries are in clientpage
db/            migrations and SQL queries
web/src/       the photographer's app, with the client gallery's script in client/
               and the landing page's styles, script and photos in landing/
deploy/        systemd units and example settings for a server
scripts/       server setup, deploy, backup, and their tests
docs/          design, first deploy, current progress
```

Run the tests with `make test`. Go tests that need a database use `palla_test`.

Branch off `main` and open a pull request. It can be merged once four checks pass: the web tests and build, the Go tests and build, the generated queries, and the server scripts. After changing anything in `db/queries` or `db/migrations`, run `make sqlc` (it needs [sqlc](https://sqlc.dev) 1.31.1) and commit what it generates. [docs/handoff.md](docs/handoff.md) has the current progress and open items.

## License

Copyright (C) 2026 Anilov Villanueva.

Palla is free software under the [GNU Affero General Public License, version 3](LICENSE). You can run it, change it and share it. If you share a changed version, or let people use one over the internet, you have to offer them its source code under the same license.

The photographs in `web/src/landing/photos` and `docs/images` are not part of that license, and all rights to them are reserved. A copy of Palla you run for other people needs [your own photos](#use-your-own-photos) in their place.
