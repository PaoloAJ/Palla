#!/usr/bin/env bash
# Nightly pg_dump of the palla database, kept for 14 days.
# BACKUP_DIR defaults to /var/backups/palla. --dry-run prints the target and exits.
set -euo pipefail

dir=${BACKUP_DIR:-/var/backups/palla}

if [ "${1:-}" = "--dry-run" ]; then
  echo "$dir"
  exit 0
fi

# Dumps hold client emails and encrypted tokens: owner-only.
umask 077
mkdir -p -m 0700 "$dir"
chmod 0700 "$dir"

stamp=$(date +%F)
final="$dir/palla-$stamp.dump"
tmp="$final.tmp"

cleanup() { rm -f "$tmp"; }
trap cleanup EXIT

pg_dump -Fc palla >"$tmp"
chmod 0600 "$tmp"
mv -f "$tmp" "$final"

find "$dir" -maxdepth 1 -type f -name 'palla-*.dump' -mtime +14 -delete
echo "backup written: $final"
