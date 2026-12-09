# Palla

Client photo galleries for photographers, with the originals stored in **your own Google Drive**.

Share a gallery link with a client. They browse a fast photo grid, pick favorites, and download full-resolution photos. You don't pay for gallery storage, because the originals live in your Drive.

> **Status:** foundation. Architecture is defined; no application code yet.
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
- Everything runs on one self-hosted Debian server with Docker Compose.

## Stack

TypeScript · React + Vite · Hono on Node.js 22 · PostgreSQL 16 (Drizzle) · Caddy · Docker Compose · Google OAuth + Drive API

## Repository layout (planned)

```
docs/architecture.md   design and decisions
docker-compose.yml     caddy, app, postgres
Caddyfile              TLS and reverse proxy
migrations/            database migrations
scripts/               deploy, backup, media rebuild
src/server/            API, image and download routes, scheduled jobs
src/web/               React app (dashboard, client gallery, uploader)
src/shared/            shared types
```

## Getting started (planned)

Prerequisites:
- A Debian server with Docker and Docker Compose
- A domain pointing at the server (needed for HTTPS and Google sign-in)
- A Google Cloud project with the Drive API enabled and an OAuth client (web application)
- Node.js 22 for local development

Setup steps will be filled in once the project is scaffolded. Configuration goes in `.env` (see `.env.example`):

| Name | Purpose |
|---|---|
| `PUBLIC_URL` | e.g. `https://palla.example` |
| `GOOGLE_CLIENT_ID` | OAuth client |
| `GOOGLE_CLIENT_SECRET` | OAuth client |
| `TOKEN_ENCRYPTION_KEY` | Encrypts stored Google tokens |
| `COOKIE_SIGNING_KEY` | Signs session and gallery-access cookies |
| `DATABASE_URL` | Postgres connection |
| `MEDIA_DIR` | Where web-sized copies live (default `/var/lib/palla/media`) |
