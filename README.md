# Palla

[![CI](https://github.com/PaoloAJ/Palla/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/PaoloAJ/Palla/actions/workflows/ci.yml)
[![License: AGPL v3](https://img.shields.io/badge/license-AGPL_v3-blue)](LICENSE)

Client photo galleries for photographers, with the originals in your own Google Drive.

You send a client a private link. They look through the photos on whatever is in their hand and heart the ones they want. You get the filenames, ready to paste into Lightroom.

![Palla's landing page, with a sample gallery to try](docs/images/landing.jpg)

**[See it live](https://palla.anilov.dev)** · [Try it on your computer](#try-it-on-your-computer) · [Run it on a server](docs/self-hosting.md) · [Contribute](CONTRIBUTING.md)

## What it does

**For photographers**

- Sign in with Google. Each gallery you make gets a matching folder in your Drive.
- Drag photos in. The originals go to that folder, and the lighter copies your client sees are made in your browser.
- Set a password, an end date, a cover, and whether downloads are allowed.
- See what each client picked and copy the filenames.

**For clients**

- Open the link, and enter the password if there is one. There is no account to make.
- Heart photos, and download one or the whole gallery as a zip.

**What it doesn't do:** photos you add straight to Drive don't show up in the gallery, and there are no prints, payments, video, RAW or HEIC. It takes JPEG and PNG.

## How it works

- **Originals** go straight from your browser to your Google Drive. Palla can only reach the files it creates there (`drive.file`), never the rest of your Drive.
- **Web-sized copies** are stored on the server's disk, so galleries open fast.
- **Downloads** stream the original from Drive through the server.
- **The server** is one Go program with the React web app inside it, and a PostgreSQL database.

[docs/architecture.md](docs/architecture.md) has the full design and the reasons behind it.

## Try it on your computer

About 15 minutes, most of it in Google's console. These commands are for macOS with [Homebrew](https://brew.sh); on Linux, install the same tools from your package manager. You don't need Docker.

**1. Install the tools:** Go 1.27, Node.js and PostgreSQL 17.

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

**4. Fill in `.env.local`.** The rest already works as it is.

- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, from the client you just made
- `TOKEN_ENCRYPTION_KEY` and `COOKIE_SIGNING_KEY`: run `openssl rand -base64 32` once for each

**5. Start it,** in two terminals:

```sh
make dev-api                          # the server, on port 8080
```

```sh
cd web && npm install && npm run dev  # the web app, on port 5173
```

Open <http://localhost:5173> and sign in. Your uploads go to a `Palla (dev)` folder in your Drive.

**If something doesn't work**

- **403 when you save, unlock or heart something:** you're on port 8080. Use `http://localhost:5173`.
- **`redirect_uri_mismatch` from Google:** the redirect URI in the Google client has to match step 3 exactly.
- **You have to sign in again after a week:** Google ends sign-ins after 7 days while the consent screen is in Testing.

## Run it on a server

You need a Debian computer that stays on, and a domain on Cloudflare. [docs/self-hosting.md](docs/self-hosting.md) goes through the setup step by step, along with settings, updates and backups.

## License

Copyright (C) 2026 Anilov Villanueva.

Palla is free software under the [GNU Affero General Public License, version 3](LICENSE). You can run it, change it and share it. If you share a changed version, or let people use one over the internet, you have to offer them its source code under the same license.

The photographs in `web/src/landing/photos` and `docs/images` are not part of that license, and all rights to them are reserved. A copy of Palla you run for other people needs [your own photos](docs/self-hosting.md#4-your-own-photos) in their place.
