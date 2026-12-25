#!/usr/bin/env bash
# Build a palla binary, copy it to the server and swap it in there
# (scripts/deploy-remote.sh), which checks /healthz and rolls back to
# palla.prev if the new binary does not come up.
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

# A private directory on the server, removed again however the deploy ends.
dir=$(ssh "$host" "mktemp -d /tmp/palla-deploy.XXXXXX")
case "$dir" in
  /tmp/palla-deploy.??????) ;;
  *)
    echo "could not make a directory on $host (got '$dir')" >&2
    exit 1
    ;;
esac
# shellcheck disable=SC2029 # $dir is meant to expand here
trap 'ssh "$host" "rm -rf $dir" || true' EXIT

scp "$out" scripts/backup.sh scripts/deploy-remote.sh "$host:$dir/"

# shellcheck disable=SC2029
if ssh -t "$host" "sudo bash $dir/deploy-remote.sh"; then
  echo "deployed to $host"
else
  echo "deploy to $host failed" >&2
  exit 1
fi
