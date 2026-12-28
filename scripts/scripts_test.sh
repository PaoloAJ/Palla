#!/usr/bin/env bash
# Tests for the server scripts. Run with: make test-scripts
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fails=0

fail() { echo "FAIL: $*"; fails=$((fails + 1)); }
ok() { echo "ok:   $*"; }

scripts=("$root"/scripts/server-setup.sh "$root"/scripts/deploy.sh "$root"/scripts/deploy-remote.sh "$root"/scripts/backup.sh)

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

# deploy.sh copies into a private directory it makes on the server, runs the
# server half from there and removes it, whether or not the deploy worked.
# ssh, scp and the build are fakes; "the server" is this machine.
fake="$work/deploy-bin"
mkdir -p "$fake"
cat >"$fake/ssh" <<'FAKE'
#!/usr/bin/env bash
[ "$1" = -t ] && shift
shift # the host
echo "$*" >>"$FAKE_LOG"
case "$*" in
  sudo\ *)
    ls "$(dirname "$(awk '{print $3}' <<<"$*")")" >>"$FAKE_LOG"
    exit "${FAKE_REMOTE_EXIT:-0}"
    ;;
esac
bash -c "$*"
FAKE
cat >"$fake/scp" <<'FAKE'
#!/usr/bin/env bash
dest=${*: -1}
cp "${@:1:$#-1}" "${dest#*:}"
FAKE
cat >"$fake/go" <<'FAKE'
#!/usr/bin/env bash
while [ $# -gt 0 ]; do
  if [ "$1" = -o ]; then echo "fake binary" >"$2"; fi
  shift
done
FAKE
printf '#!/usr/bin/env bash\nmkdir -p bin\n' >"$fake/make"
chmod +x "$fake"/*
# A copy, so the fake build doesn't overwrite a real one in bin/.
mkdir -p "$work/repo"
cp -R "$root/scripts" "$work/repo/scripts"
for remote_exit in 0 1; do
  log="$work/deploy-$remote_exit.log"
  set +e
  out=$(PATH="$fake:$PATH" FAKE_LOG="$log" FAKE_REMOTE_EXIT=$remote_exit "$work"/repo/scripts/deploy.sh myserver arm64 2>&1)
  code=$?
  set -e
  if [ "$code" -eq "$remote_exit" ]; then ok "deploy.sh exits $remote_exit with the server half"; else fail "deploy.sh exit $code, want $remote_exit: $out"; fi
  dir=$(sed -n 's/^sudo bash \(.*\)\/deploy-remote\.sh$/\1/p' "$log" 2>/dev/null)
  case "$dir" in
    /tmp/palla-deploy.??????) ok "deploy.sh uses its own directory" ;;
    *) fail "deploy.sh directory: '$dir' ($out)" ;;
  esac
  for f in palla-linux-arm64 backup.sh deploy-remote.sh; do
    if grep -qx "$f" "$log"; then ok "deploy.sh copied $f"; else fail "deploy.sh did not copy $f"; fi
  done
  if [ -n "$dir" ] && [ ! -e "$dir" ]; then ok "deploy.sh removed its directory"; else fail "deploy.sh left '$dir'"; fi
done

# The health check follows LISTEN_ADDR and only accepts palla on that port.
health="$work/health-bin"
mkdir -p "$health"
cat >"$health/ss" <<'FAKE'
#!/usr/bin/env bash
case "$*" in
  *":$FAKE_PORT") echo "LISTEN 0 4096 127.0.0.1:$FAKE_PORT 0.0.0.0:* users:((\"$FAKE_OWNER\",pid=1,fd=3))" ;;
esac
FAKE
cat >"$health/curl" <<'FAKE'
#!/usr/bin/env bash
[ "${*: -1}" = "http://127.0.0.1:$FAKE_PORT/healthz" ] && [ "${FAKE_CURL_EXIT:-0}" = 0 ]
FAKE
chmod +x "$health"/*
health_case() { # health_case <description> <want exit> <env line> <port in use> <process there> [curl exit]
  printf '%s\n' "$3" >"$work/palla.env"
  local code=0
  PATH="$health:$PATH" FAKE_PORT=$4 FAKE_OWNER=$5 FAKE_CURL_EXIT=${6:-0} \
    "$root"/scripts/deploy-remote.sh --check "$work/palla.env" || code=$?
  if [ "$code" -eq "$2" ]; then ok "health check: $1"; else fail "health check: $1 (exit $code, want $2)"; fi
}
health_case "custom port" 0 "LISTEN_ADDR=127.0.0.1:8090" 8090 palla
health_case "quoted address" 0 'LISTEN_ADDR="127.0.0.1:8090"' 8090 palla
health_case "last assignment wins" 0 $'LISTEN_ADDR=127.0.0.1:8080\nLISTEN_ADDR=127.0.0.1:8090' 8090 palla
health_case "commented out means the default" 0 "#LISTEN_ADDR=127.0.0.1:8090" 8080 palla
health_case "another site on the port" 1 "LISTEN_ADDR=127.0.0.1:8080" 8080 docker-proxy
health_case "nothing on the port" 1 "LISTEN_ADDR=127.0.0.1:8090" 8080 palla
health_case "palla answers with an error" 1 "LISTEN_ADDR=127.0.0.1:8090" 8090 palla 22

# The Makefile must quote HOST so an empty one stays an argument.
if grep -q 'deploy.sh "" ' <<<"$(make -n -C "$root" deploy HOST= 2>/dev/null)"; then ok "make deploy quotes HOST"; else fail "make deploy does not quote HOST"; fi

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
