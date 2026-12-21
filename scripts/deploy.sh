#!/usr/bin/env bash
# Build, copy and swap in a new palla binary on the server, then check /healthz.
# Rolls back to palla.prev if the new binary does not come up.
set -euo pipefail

if [ $# -lt 1 ] || [ -z "${1:-}" ]; then
  echo "usage: scripts/deploy.sh <ssh-host> [amd64|arm64]" >&2
  exit 2
fi
host=$1
arch=${2:-amd64}
case "$arch" in
  amd64 | arm64) ;;
  *)
    echo "usage: scripts/deploy.sh <ssh-host> [amd64|arm64]" >&2
    exit 2
    ;;
esac

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

make build
out="bin/palla-linux-$arch"
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -o "$out" ./cmd/palla

scp "$out" "$host:/tmp/palla.new"
scp scripts/backup.sh "$host:/tmp/palla-backup.sh.new"

remote=$(
  cat <<'REMOTE'
set -u
install -d -m 0755 /usr/local/lib/palla
install -m 0755 /tmp/palla-backup.sh.new /usr/local/lib/palla/backup.sh

echo "backing up the database"
if ! systemctl start palla-backup; then
  echo "backup failed; nothing was changed" >&2
  exit 1
fi

# Only a palla.prev made by this run may be restored; an older one is stale.
had_prev=0
if [ -f /usr/local/bin/palla ]; then
  mv -f /usr/local/bin/palla /usr/local/bin/palla.prev
  had_prev=1
else
  rm -f /usr/local/bin/palla.prev
fi
install -m 0755 /tmp/palla.new /usr/local/bin/palla
rm -f /tmp/palla.new /tmp/palla-backup.sh.new
systemctl restart palla

for _ in $(seq 20); do
  if curl -fsS http://127.0.0.1:8080/healthz >/dev/null 2>&1; then
    echo "palla is healthy"
    exit 0
  fi
  sleep 1
done

echo "palla did not become healthy within 20 s" >&2
if [ "$had_prev" = 1 ]; then
  mv -f /usr/local/bin/palla.prev /usr/local/bin/palla
  systemctl restart palla
  echo "rolled back to the previous binary" >&2
else
  systemctl stop palla
  echo "no previous binary to roll back to; palla is stopped" >&2
fi
exit 1
REMOTE
)

if ssh -t "$host" "sudo bash -c $(printf '%q' "$remote")"; then
  echo "deployed to $host"
else
  echo "deploy to $host failed" >&2
  exit 1
fi
