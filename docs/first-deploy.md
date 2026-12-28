# First deploy checklist

The steps for putting Palla on the home server for the first time, and the checks to do once it's up. [README](../README.md#updating) covers later deploys; [architecture §10](architecture.md#10-deployment-and-operations) explains the choices.

The server half (setup, deploy, rollback, backup and restore, rebuild command, restart after a reboot) was rehearsed on a clean Debian 13 container on 2026-12-24. Google sign-in, the tunnel and real photos were not, so those are the steps to watch.

## 1. Google

In the Google Cloud project (with the Google Drive API enabled, as in the [README](../README.md#try-it-on-your-computer)), create a second OAuth client for production ("Palla", type Web application) with the redirect URI `https://<your hostname>/auth/google/callback`.

On the Branding page, set:

- **Home page:** `https://<your hostname>/`
- **Privacy policy:** `https://<your hostname>/privacy` (Palla serves it; `CONTACT_EMAIL` sets the address it shows)
- **Authorized domains:** your domain

Google won't publish the app without the first two. Leave the logo out: uploading one means the app has to be verified.

**Then set the publishing status to "In production" before real use** (Audience page, "Publish app"). While it is "Testing", only listed test users can sign in, and Google expires every refresh token after 7 days: each photographer would have to reconnect weekly, and client downloads stop until they do. Google lists `drive.file` as a non-sensitive scope. Anyone who signed in while it was in Testing should sign in again afterwards.

## 2. Server

Plan for about 1.5 GB of free memory while `palla media rebuild` runs on very large originals; a 24 MP photo needs about 500 MB. Normal serving needs far less.

### Install Debian

Skip this if the server already runs Debian 13 (its packages include Postgres 17) with SSH and sudo. Installing erases the disk, so copy off anything worth keeping first.

1. Write the Debian 13 `amd64` netinst image from <https://www.debian.org/download> to a USB stick, for example with balenaEtcher.
2. In the server's BIOS, turn on starting by itself after a power cut ("Restore on AC power loss" or similar), then boot from the stick. Use a network cable, not Wi-Fi.
3. In the installer:
   - Hostname: `palla`.
   - **Leave the root password empty.** The user you create then gets `sudo`; with a root password set, it doesn't.
   - Partitioning: guided, entire disk, without encryption. An encrypted disk waits for its passphrase at every boot, so the site wouldn't come back by itself.
   - Software: only "SSH server" and "standard system utilities", no desktop.
4. In the router, reserve the server's address (DHCP reservation) so it doesn't change. `ip -4 addr` on the server shows it.

On the Mac, add the server to `~/.ssh/config`, then copy your key over and check that both logins work:

```
Host palla
  HostName 192.168.1.50
  User <your user on the server>
```

```sh
ssh-copy-id palla
ssh -t palla 'sudo true && uname -m && cat /etc/debian_version'
```

The host name for the commands below is then `palla`.

### Set it up

If the server already runs other sites, the script leaves them, their databases and existing firewall rules alone. It does turn on a firewall that refuses incoming connections other than SSH from `LAN_CIDR`, may upgrade and restart Postgres, and turns on automatic security updates for the whole machine. To reach the server over Tailscale too, run `sudo ufw allow in on tailscale0` before the script.

From the Mac, in the repo:

```sh
ssh <host> mkdir -p palla
scp -r deploy scripts <host>:palla/
ssh -t <host> 'cd palla && sudo LAN_CIDR=192.168.1.0/24 scripts/server-setup.sh'
```

`LAN_CIDR` must contain the address you connect from. The script turns the firewall on and allows SSH only from that network, so a wrong value locks you out.

Then edit `/etc/palla/palla.env` on the server (`sudo nano /etc/palla/palla.env`):

- `PUBLIC_URL`: `https://<your hostname>`, without a trailing slash;
- `LISTEN_ADDR`: leave it, unless something else on the server already uses port 8080 (`sudo ss -tlnp 'sport = :8080'`). Then pick a free one, such as `127.0.0.1:8090`; the deploy's health check follows it;
- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`: from step 1;
- `CONTACT_EMAIL`: optional, shown on the landing and privacy pages;
- `SOURCE_URL`: optional, the address of the source code, linked from the landing page. Leave it empty while the repository is private, or the link leads to a 404;
- `TOKEN_ENCRYPTION_KEY` and `COOKIE_SIGNING_KEY`: a separate `openssl rand -base64 32` for each.

Save a copy of this file in a password manager, away from the backups.

## 3. Tunnel

The domain has to be on Cloudflare first: added to the account, with its nameservers pointing there.

**If the server already runs a tunnel set up in the Cloudflare dashboard** (`systemctl cat cloudflared` shows `--token` or `--token-file`), use that one: open the tunnel in the dashboard, add a public hostname for Palla with the service `http://127.0.0.1:<port>` from `LISTEN_ADDR`, and skip the rest of this section. `cloudflared service install` can't add a second service next to it.

Otherwise, on the server, as your normal user. `login` prints a link; open it on the Mac and pick the domain. `create` prints the tunnel ID.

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

## 4. Deploy

Running your own copy? The photographs on the landing page aren't free to reuse, so [put your own there](../README.md#use-your-own-photos) first.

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

Rebuild. Leave out `--gallery` to do every gallery. It needs the env file, which only systemd loads, so plain `sudo -u palla` doesn't work:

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
