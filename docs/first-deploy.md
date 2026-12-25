# First deploy checklist

The steps for putting Palla on the home server for the first time, and the checks to do once it's up. [README](../README.md#running-in-production) covers day-to-day deploys; [architecture §10](architecture.md#10-deployment-and-operations) explains the choices.

The server half (setup, deploy, rollback, backup and restore, rebuild command, restart after a reboot) was rehearsed on a clean Debian 13 container on 2026-12-24. Google sign-in, the tunnel and real photos were not, so those are the steps to watch.

## 1. Google

In the Google Cloud project, create a second OAuth client for production ("Palla", type Web application) with the redirect URI `https://<your hostname>/auth/google/callback`.

**Set the consent screen's publishing status to "In production" before real use.** While it is "Testing", Google expires every refresh token after 7 days: each photographer would have to reconnect weekly, and client downloads stop until they do. Google doesn't require verification for apps that only use non-sensitive scopes; check in the console that `drive.file` is listed as one. Anyone who signed in while it was in Testing should sign in again afterwards.

## 2. Server

Needs Debian 13 (its packages include Postgres 17) and SSH access with sudo. Plan for about 1.5 GB of free memory while `palla media rebuild` runs on very large originals; a 24 MP photo needs about 500 MB. Normal serving needs far less.

From the Mac, in the repo:

```sh
ssh <host> mkdir -p palla
scp -r deploy scripts <host>:palla/
ssh -t <host> 'cd palla && sudo LAN_CIDR=192.168.1.0/24 scripts/server-setup.sh'
```

`LAN_CIDR` must contain the address you connect from. The script turns the firewall on and allows SSH only from that network, so a wrong value locks you out.

Then edit `/etc/palla/palla.env` on the server (`sudo nano /etc/palla/palla.env`):

- `PUBLIC_URL`: `https://<your hostname>`, without a trailing slash;
- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`: from step 1;
- `TOKEN_ENCRYPTION_KEY` and `COOKIE_SIGNING_KEY`: a separate `openssl rand -base64 32` for each.

Save a copy of this file in a password manager, away from the backups.

## 3. Tunnel

```sh
cloudflared tunnel login
cloudflared tunnel create palla
```

Copy `deploy/cloudflared.yml.example` to `/etc/cloudflared/config.yml`, fill in the tunnel ID and hostname, and move the credentials file `tunnel create` wrote to the path named there. Then:

```sh
cloudflared tunnel route dns palla <your hostname>
sudo cloudflared service install
```

## 4. Deploy

From the Mac (`arm64` if `ssh <host> uname -m` says `aarch64`, otherwise `amd64`):

```sh
make deploy HOST=<host> ARCH=amd64
```

It should end with `palla is healthy`. Then open `https://<your hostname>/healthz` from outside the house.

## 5. Check it works

- [ ] Sign in, make a gallery, and upload from the Mac and from a phone (a portrait shot).
- [ ] On cellular data, open a client link to a gallery with a password: unlock it, heart a few photos, download one photo and the zip. The zip's files should carry the camera's capture times.
- [ ] Trash an original in Drive and download it as a client: the photo shows as missing. Restore it in Drive and press "Check again": it's back.
- [ ] As root, move one gallery's directory out of `/var/lib/palla/media`, then run the rebuild below. The grid should be whole again.
- [ ] Restore a backup into a scratch database (below).
- [ ] Reboot the server. The site should come back by itself.

Rebuild (also run it once, without `--gallery`, if any photos were uploaded before M4):

```sh
sudo systemd-run --uid=palla --gid=palla -p EnvironmentFile=/etc/palla/palla.env --pty --wait /usr/local/bin/palla media rebuild --gallery <id>
```

Backup and trial restore, run in a root shell (`sudo -i`):

```sh
systemctl start palla-backup
dump=$(ls -t /var/backups/palla/*.dump | head -1)
cd /
sudo -u postgres createdb --owner palla palla_restore
sudo -u palla pg_restore --no-owner -d palla_restore "$dump"
sudo -u palla psql -d palla_restore -c 'SELECT title, created_at FROM galleries'
sudo -u postgres dropdb palla_restore
```

## If something goes wrong

- **Logs:** `journalctl -u palla -n 50`, `journalctl -u palla-backup`, `journalctl -u cloudflared`.
- **A deploy that doesn't come up** puts the previous binary back by itself. On the very first deploy there is none, so it stops `palla` instead; the log usually names a missing setting.
- **"backup failed; nothing was changed"** means the deploy stopped before touching the binary.
