#!/usr/bin/env bash
# Build from this checkout and install on a hotspot over ssh, using install.sh.
#
#   scripts/dev-deploy.sh pi-star@pi-star.local
#
# Set SSH / SCP to wrap them, e.g. SSH="sshpass -e ssh" SCP="sshpass -e scp" with SSHPASS.
set -euo pipefail
host=${1:?usage: dev-deploy.sh user@host}
SSH=${SSH:-ssh}
SCP=${SCP:-scp}
here=$(cd "$(dirname "$0")/.." && pwd)

case $($SSH "$host" uname -m) in
  aarch64) env=(GOARCH=arm64) ;;
  armv7l)  env=(GOARCH=arm GOARM=7) ;;
  armv6l)  env=(GOARCH=arm GOARM=6) ;;
  *) echo "dev-deploy.sh: unsupported architecture on $host" >&2; exit 1 ;;
esac
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
ver=$(git -C "$here" describe --tags --always --dirty 2>/dev/null || echo dev)
(cd "$here" && env CGO_ENABLED=0 GOOS=linux "${env[@]}" \
  go build -trimpath -ldflags "-s -w -X main.version=$ver" -o "$out/mmdvm-live" ./cmd/mmdvm-live)
$SCP -q "$out/mmdvm-live" "$here/install.sh" "$host:/tmp/"
$SSH "$host" 'sudo bash /tmp/install.sh --binary /tmp/mmdvm-live; rc=$?; rm -f /tmp/mmdvm-live /tmp/install.sh; exit $rc'
