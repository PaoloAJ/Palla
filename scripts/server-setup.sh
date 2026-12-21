#!/usr/bin/env bash
# One-time (and re-runnable) setup of the Debian server. Run with sudo from a
# checkout or copy of the repo that has deploy/ and scripts/.
#   sudo LAN_CIDR=192.168.1.0/24 [BACKUP_DIR=/mnt/other/palla] scripts/server-setup.sh
set -euo pipefail

# The backup unit's drop-in for a non-default directory. systemd can't expand
# variables in ReadWritePaths, and the list adds to the base unit's, so the
# empty assignment first resets it.
print_dropin() {
  cat <<DROPIN
[Service]
Environment=
Environment=BACKUP_DIR=$1
ReadWritePaths=
ReadWritePaths=$1
DROPIN
}

if [ "${1:-}" = "--print-dropin" ]; then
  print_dropin "${2:?usage: server-setup.sh --print-dropin <dir>}"
  exit 0
fi

: "${LAN_CIDR:?set LAN_CIDR to the network SSH is allowed from, e.g. 192.168.1.0/24}"
backup_dir=${BACKUP_DIR:-/var/backups/palla}
default_backup_dir=/var/backups/palla

if [ "$(id -u)" -ne 0 ]; then
  echo "run with sudo" >&2
  exit 1
fi

root=$(cd "$(dirname "$0")/.." && pwd)
export DEBIAN_FRONTEND=noninteractive

# Packages. cloudflared comes from Cloudflare's apt repository.
apt-get update
apt-get install -y postgresql curl gnupg ufw unattended-upgrades

if ! command -v cloudflared >/dev/null 2>&1; then
  install -d -m 0755 /usr/share/keyrings
  curl -fsSL https://pkg.cloudflare.com/cloudflare-main.gpg -o /usr/share/keyrings/cloudflare-main.gpg
  echo "deb [signed-by=/usr/share/keyrings/cloudflare-main.gpg] https://pkg.cloudflare.com/cloudflared any main" \
    >/etc/apt/sources.list.d/cloudflared.list
  apt-get update
  apt-get install -y cloudflared
fi

# Service user.
if ! id palla >/dev/null 2>&1; then
  adduser --system --group --no-create-home --shell /usr/sbin/nologin palla
fi

# Database and role (peer authentication over the local socket).
if ! sudo -u postgres psql -tAc "SELECT 1 FROM pg_roles WHERE rolname = 'palla'" | grep -q 1; then
  sudo -u postgres createuser palla
fi
if ! sudo -u postgres psql -tAc "SELECT 1 FROM pg_database WHERE datname = 'palla'" | grep -q 1; then
  sudo -u postgres createdb --owner palla palla
fi

# Config directory and a starting env file (never overwritten).
install -d -o root -g palla -m 0750 /etc/palla
if [ ! -e /etc/palla/palla.env ]; then
  install -o root -g palla -m 0640 "$root/deploy/palla.env.example" /etc/palla/palla.env
  echo "wrote /etc/palla/palla.env: fill in the keys and Google client"
fi

# Backups: owner-only directory, script and units.
install -d -o palla -g palla -m 0700 "$backup_dir"
install -d -m 0755 /usr/local/lib/palla
install -m 0755 "$root/scripts/backup.sh" /usr/local/lib/palla/backup.sh

install -m 0644 "$root/deploy/palla.service" /etc/systemd/system/palla.service
install -m 0644 "$root/deploy/palla-backup.service" /etc/systemd/system/palla-backup.service
install -m 0644 "$root/deploy/palla-backup.timer" /etc/systemd/system/palla-backup.timer

dropin=/etc/systemd/system/palla-backup.service.d/target.conf
if [ "$backup_dir" != "$default_backup_dir" ]; then
  # systemd does not expand variables in ReadWritePaths, so the path is literal.
  install -d -m 0755 "$(dirname "$dropin")"
  print_dropin "$backup_dir" >"$dropin"
else
  rm -f "$dropin"
  rmdir --ignore-fail-on-non-empty "$(dirname "$dropin")" 2>/dev/null || true
fi

systemctl daemon-reload
systemctl enable palla.service
systemctl enable --now palla-backup.timer

# Firewall: nothing inbound except SSH from the LAN. The tunnel dials out.
ufw default deny incoming
ufw default allow outgoing
ufw allow from "$LAN_CIDR" to any port 22 proto tcp
ufw --force enable

# Security updates.
echo 'APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";' >/etc/apt/apt.conf.d/20auto-upgrades
systemctl enable --now unattended-upgrades

cat <<NEXT
Server is ready. Next:
  1. Edit /etc/palla/palla.env.
  2. Set up the tunnel: see deploy/cloudflared.yml.example.
  3. From your Mac: scripts/deploy.sh <ssh-host>
NEXT
