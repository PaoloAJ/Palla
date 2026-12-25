#!/usr/bin/env bash
# The server half of a deploy. scripts/deploy.sh copies it next to the new
# binary and runs it there with sudo; don't run it by hand.
set -u
new=$(cd "$(dirname "$0")" && pwd)

install -d -m 0755 /usr/local/lib/palla
install -m 0755 "$new/backup.sh" /usr/local/lib/palla/backup.sh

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
install -m 0755 "$new"/palla-linux-* /usr/local/bin/palla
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
