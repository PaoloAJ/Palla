# Run Palla on a server

How to set up a server for galleries your clients can open, and how to look after it. [architecture §10](architecture.md#10-deployment-and-operations) explains the choices behind it.

1. [Google](#1-google)
2. [Server](#2-server)
3. [Tunnel](#3-tunnel)
4. [Your own photos](#4-your-own-photos)
5. [Deploy](#5-deploy)
6. [Check it works](#6-check-it-works)

After that: [settings](#settings), [updating](#updating), [backups](#backups), [rebuilding copies](#rebuilding-the-web-sized-copies), and [if something goes wrong](#if-something-goes-wrong).

## What you need

- A computer running Debian 13 that stays on, reachable over SSH. A small one at home is enough. Allow about 1.5 GB of free memory for rebuilding the copies of very large photos; normal use needs far less.
- A domain on Cloudflare: added to your account, with its nameservers pointing there. Palla is reached through a Cloudflare Tunnel, so you don't open any ports.
- Palla's code and tools on your own computer, from steps 1 and 2 of [Try it on your computer](../README.md#try-it-on-your-computer). It builds Palla and copies it to the server.

In the commands below, `<host>` is the server's name in your `~/.ssh/config`, and `<your hostname>` is the address clients will use, such as `gallery.example.com`.

## 1. Google

In your Google Cloud project, with the Google Drive API enabled, create an OAuth client for the server. It's a **Web application** with the redirect URI `https://<your hostname>/auth/google/callback`.

On the Branding page, set:

- **Home page:** `https://<your hostname>/`
- **Privacy policy:** `https://<your hostname>/privacy` (Palla serves it, with the address from `CONTACT_EMAIL`)
- **Authorized domains:** your domain

Google won't publish the app without the first two. Leave the logo out: uploading one means the app has to be verified.

**Then set the publishing status to "In production"** (Audience page, "Publish app"). While it is "Testing", only listed test users can sign in, and Google ends every sign-in after 7 days, which also stops client downloads. Anyone who signed in during Testing should sign in again afterwards.

## 2. Server

### Install Debian

Skip this if the server already runs Debian 13 with SSH and sudo. Installing erases the disk, so copy off anything worth keeping first.

1. Write the Debian 13 `amd64` netinst image from <https://www.debian.org/download> to a USB stick, for example with balenaEtcher.
2. In the server's BIOS, turn on starting by itself after a power cut ("Restore on AC power loss" or similar), then boot from the stick. Use a network cable, not Wi-Fi.
3. In the installer:
   - Hostname: `palla`.
   - **Leave the root password empty.** The user you create then gets `sudo`; with a root password set, it doesn't.
   - Partitioning: guided, entire disk, without encryption. An encrypted disk waits for its passphrase at every boot, so the site wouldn't come back by itself.
   - Software: only "SSH server" and "standard system utilities", no desktop.
4. In the router, reserve the server's address (DHCP reservation) so it doesn't change. `ip -4 addr` on the server shows it.

On your computer, add the server to `~/.ssh/config`, then copy your key over and check that both logins work:

```
Host palla
  HostName 192.168.1.50
  User <your user on the server>
```

```sh
ssh-copy-id palla
ssh -t palla 'sudo true && uname -m && cat /etc/debian_version'
```

### Set it up

The setup script installs PostgreSQL and cloudflared, creates the `palla` user and database, adds a nightly backup, and turns on automatic security updates for the whole machine.

**It also turns on a firewall that allows only SSH, only from `LAN_CIDR`.** That network has to include the address you connect from, or you lock yourself out. To reach the server over Tailscale too, run `sudo ufw allow in on tailscale0` first.

If the server already runs other sites, the script leaves them, their databases and existing firewall rules alone, but it may upgrade and restart Postgres.

From your computer, in the repo:

```sh
ssh <host> mkdir -p palla
scp -r deploy scripts <host>:palla/
ssh -t <host> 'cd palla && sudo LAN_CIDR=192.168.1.0/24 scripts/server-setup.sh'
```

Then fill in `/etc/palla/palla.env` on the server (`sudo nano /etc/palla/palla.env`). These need a value; the rest are under [Settings](#settings):

- `PUBLIC_URL`: `https://<your hostname>`
- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`: from step 1
- `TOKEN_ENCRYPTION_KEY` and `COOKIE_SIGNING_KEY`: a separate `openssl rand -base64 32` for each

Leave `LISTEN_ADDR` as it is, unless something else on the server already uses port 8080 (`sudo ss -tlnp 'sport = :8080'`). Then pick a free port, such as `127.0.0.1:8090`.

Save a copy of this file in a password manager, away from the backups.

## 3. Tunnel

**If the server already runs a tunnel set up in the Cloudflare dashboard** (`systemctl cat cloudflared` shows `--token` or `--token-file`), use that one: open the tunnel in the dashboard, add a public hostname for Palla with the service `http://127.0.0.1:<port>` from `LISTEN_ADDR`, and skip the rest of this section. `cloudflared service install` can't add a second service next to it.

Otherwise, on the server, as your normal user. `login` prints a link; open it on your computer and pick the domain. `create` prints the tunnel ID.

```sh
cloudflared tunnel login
cloudflared tunnel create palla
sudo mkdir -p /etc/cloudflared
sudo cp ~/.cloudflared/<tunnel-id>.json /etc/cloudflared/
sudo cp ~/palla/deploy/cloudflared.yml.example /etc/cloudflared/config.yml
sudo nano /etc/cloudflared/config.yml
```

Fill in the tunnel ID (twice), the hostname, and the port if you changed `LISTEN_ADDR`, then:

```sh
cloudflared tunnel route dns palla <your hostname>
sudo cloudflared --config /etc/cloudflared/config.yml service install
systemctl status cloudflared
```

## 4. Your own photos

The photographs on the landing page are not free to reuse, so put your own there before other people see your copy:

1. List them in `internal/clientpage/landing.go`: the name, a description, and `Wide` for a landscape photo. Each row has one landscape photo (3:2) and two portraits (2:3), and `Phone` is the order on a phone.
2. Save each one in `web/src/landing/photos` as WebP, in every width: `NAME-800.webp`, `-1200`, `-1600` and `-2400` for a landscape photo, `NAME-400.webp`, `-600`, `-800` and `-1200` for a portrait.
3. The closing photo (`DSC08329`, in widths 1200, 1800, 2400 and 3000), its description and the "Photographs by" line are in `internal/clientpage/templates/landing.html`. `preview.jpg` (1200 by 630) is what a shared link shows.

`go test ./internal/clientpage` tells you if a file is missing.

## 5. Deploy

From your computer. Use `ARCH=arm64` if `ssh <host> uname -m` says `aarch64`.

```sh
make deploy HOST=<host> ARCH=amd64
```

It should end with `palla is healthy`. Then open `https://<your hostname>/healthz` from outside your network.

## 6. Check it works

- [ ] Sign in, make a gallery, and upload from a computer and from a phone (a portrait shot).
- [ ] On cellular data, open a client link to a gallery with a password: unlock it, heart a few photos, download one photo and the zip. The zip's files should carry the camera's capture times.
- [ ] Trash an original in Drive and download it as a client: the photo shows as missing. Restore it in Drive and press "Check again": it's back.
- [ ] [Rebuild the copies](#rebuilding-the-web-sized-copies) of one gallery.
- [ ] [Restore a backup](#backups) into a scratch database.
- [ ] Reboot the server. The site should come back by itself.

## Settings

In `/etc/palla/palla.env` on the server, and in `.env.local` on your computer. Restart Palla after a change: `sudo systemctl restart palla`.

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

## Updating

Pull the new version and run `make deploy` again. It backs up the database, swaps the program in, checks that it answers, and puts the old one back if it doesn't. If anything in `deploy/` changed, copy it over and run the setup script again too; it keeps your settings.

## Backups

- The database is dumped every night to `/var/backups/palla`, on the same disk, and kept for two weeks. That covers mistakes, not a dead disk. Set `BACKUP_DIR=<path>` when you run the setup script to put the dumps somewhere else.
- Keep a copy of `/etc/palla/palla.env` away from the backups. Without `TOKEN_ENCRYPTION_KEY`, everyone has to connect Google again.
- The web-sized copies aren't backed up. They can be [made again from Drive](#rebuilding-the-web-sized-copies).

To back up now and try restoring it, in a root shell (`sudo -i`):

```sh
systemctl start palla-backup
dump=$(ls -t /var/backups/palla/*.dump | head -1)
cd /
sudo -u postgres createdb --owner palla palla_restore
sudo -u palla pg_restore --no-owner -d palla_restore "$dump"
sudo -u palla psql -d palla_restore -c 'SELECT title, created_at FROM galleries'
sudo -u postgres dropdb palla_restore
```

## Rebuilding the web-sized copies

This makes the copies again from the originals in Drive, for example after a disk failure. Leave out `--gallery` to do every gallery. It needs the settings file, which only systemd loads, so plain `sudo -u palla` doesn't work:

```sh
sudo systemd-run --uid=palla --gid=palla -p EnvironmentFile=/etc/palla/palla.env --pty --wait /usr/local/bin/palla media rebuild --gallery <id>
```

To test it, first move that gallery's directory out of `/var/lib/palla/media` as root. The grid should be whole again afterwards.

## If something goes wrong

- **Logs:** `journalctl -u palla -n 50`, `journalctl -u palla-backup`, `journalctl -u cloudflared`.
- **A deploy that doesn't come up** puts the previous version back by itself. On the very first deploy there is none, so it stops `palla` instead; the log usually names a missing setting.
- **"backup failed; nothing was changed"** means the deploy stopped before touching the program.
