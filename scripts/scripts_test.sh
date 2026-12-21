#!/usr/bin/env bash
# Tests for the server scripts. Run with: make test-scripts
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fails=0

fail() { echo "FAIL: $*"; fails=$((fails + 1)); }
ok() { echo "ok:   $*"; }

scripts=("$root"/scripts/server-setup.sh "$root"/scripts/deploy.sh "$root"/scripts/backup.sh)

for s in "${scripts[@]}"; do
  if bash -n "$s"; then ok "bash -n $(basename "$s")"; else fail "bash -n $s"; fi
done

if command -v shellcheck >/dev/null 2>&1; then
  if shellcheck "${scripts[@]}" "$root"/scripts/scripts_test.sh; then ok "shellcheck"; else fail "shellcheck"; fi
else
  echo "skip: shellcheck not installed"
fi

# deploy.sh with no arguments prints usage and exits 2.
set +e
out=$("$root"/scripts/deploy.sh 2>&1)
code=$?
set -e
if [ "$code" -eq 2 ] && grep -q '^usage:' <<<"$out"; then ok "deploy.sh usage"; else fail "deploy.sh usage (code $code): $out"; fi

# deploy.sh with an empty host (what `make deploy` passes without HOST) is usage too.
set +e
out=$("$root"/scripts/deploy.sh "" amd64 2>&1)
code=$?
set -e
if [ "$code" -eq 2 ] && grep -q '^usage:' <<<"$out"; then ok "deploy.sh empty host"; else fail "deploy.sh empty host (code $code): $out"; fi

# The Makefile must quote HOST so an empty one stays an argument.
if make -n -C "$root" deploy HOST= 2>/dev/null | grep -q 'deploy.sh "" '; then ok "make deploy quotes HOST"; else fail "make deploy does not quote HOST"; fi

# The drop-in for a custom BACKUP_DIR resets ReadWritePaths before setting it.
dropin=$("$root"/scripts/server-setup.sh --print-dropin /mnt/x/palla)
expected=$'[Service]\nEnvironment=\nEnvironment=BACKUP_DIR=/mnt/x/palla\nReadWritePaths=\nReadWritePaths=/mnt/x/palla'
if [ "$dropin" = "$expected" ]; then ok "backup drop-in resets ReadWritePaths"; else fail "backup drop-in: $dropin"; fi

# backup.sh defaults to /var/backups/palla.
out=$(env -u BACKUP_DIR "$root"/scripts/backup.sh --dry-run)
if [ "$out" = "/var/backups/palla" ]; then ok "backup.sh default target"; else fail "backup.sh default target: $out"; fi

# backup.sh with a fake pg_dump.
bin="$work/bin"
mkdir -p "$bin"
cat >"$bin/pg_dump" <<'FAKE'
#!/usr/bin/env bash
# Fake pg_dump: honours -Fc and writes a stand-in dump to stdout.
if [ "${FAKE_PG_DUMP_FAIL:-}" = 1 ]; then
  echo "pg_dump: error" >&2
  exit 1
fi
echo "fake dump"
FAKE
chmod +x "$bin/pg_dump"

mode() { stat -c %a "$1" 2>/dev/null || stat -f %Lp "$1"; }

target="$work/backups"
PATH="$bin:$PATH" BACKUP_DIR="$target" "$root"/scripts/backup.sh >/dev/null
sleep 1
# Seed old dumps after the directory exists, then run again.
old="$target/palla-2000-01-01.dump"
recent="$target/palla-2000-01-02.dump"
touch "$old" "$recent"
touch -d '15 days ago' "$old" 2>/dev/null || touch -t "$(date -v-15d +%Y%m%d%H%M)" "$old"
touch -d '13 days ago' "$recent" 2>/dev/null || touch -t "$(date -v-13d +%Y%m%d%H%M)" "$recent"
PATH="$bin:$PATH" BACKUP_DIR="$target" "$root"/scripts/backup.sh >/dev/null

# Two backups on the same day must both be kept.
dumps=("$target"/palla-20[0-9][0-9]-*-*-[0-9][0-9][0-9][0-9][0-9][0-9].dump)
dump=${dumps[0]}
if [ "${#dumps[@]}" -eq 2 ] && [ -e "$dump" ]; then ok "two same-day backups kept"; else fail "same-day backups: ${dumps[*]}"; fi
check() { # check <description> <command...>
  local what=$1
  shift
  if "$@"; then ok "$what"; else fail "$what"; fi
}
has_data() { [ -s "$1" ]; }
mode_is() { [ "$(mode "$1")" = "$2" ]; }
gone() { [ ! -e "$1" ]; }
present() { [ -e "$1" ]; }

check "backup.sh wrote dump" has_data "$dump"
check "dump mode 0600" mode_is "$dump" 600
check "dir mode 0700" mode_is "$target" 700
check "15-day-old dump deleted" gone "$old"
check "13-day-old dump kept" present "$recent"
if compgen -G "$target/*.tmp" >/dev/null; then fail "tmp file left behind"; else ok "no tmp file left"; fi

# A failing pg_dump exits non-zero and leaves no .dump.
target2="$work/backups-fail"
set +e
PATH="$bin:$PATH" FAKE_PG_DUMP_FAIL=1 BACKUP_DIR="$target2" "$root"/scripts/backup.sh >/dev/null 2>&1
code=$?
set -e
if [ "$code" -ne 0 ]; then ok "failing pg_dump exits non-zero"; else fail "failing pg_dump exited 0"; fi
if compgen -G "$target2/*.dump*" >/dev/null; then fail "failed backup left files"; else ok "failed backup leaves no dump"; fi

if [ "$fails" -ne 0 ]; then echo "$fails failure(s)"; exit 1; fi
echo "all script tests passed"
