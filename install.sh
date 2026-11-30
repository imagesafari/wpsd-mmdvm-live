#!/usr/bin/env bash
# mmdvm-live installer. Run it ON the hotspot, as root.
#
#   curl -fsSL https://raw.githubusercontent.com/imagesafari/wpsd-mmdvm-live/master/install.sh | sudo bash
#   sudo ./install.sh                      # same, from a downloaded copy
#   sudo ./install.sh --binary ./mmdvm-live-linux-arm64   # use a file you already have
#   sudo ./install.sh --port 8081          # listen on another port (default 8080)
#   sudo ./install.sh uninstall            # stop it and remove everything it added
#
# It adds only /opt/mmdvm-live/ and /etc/systemd/system/mmdvm-live.service.
# It does not change WPSD, its config, its web server or its firewall.
set -euo pipefail

REPO="imagesafari/wpsd-mmdvm-live"
PREFIX="/opt/mmdvm-live"
UNIT="/etc/systemd/system/mmdvm-live.service"
PORT=8080
BINARY=""
ACTION="install"

die() { echo "mmdvm-live: $*" >&2; exit 1; }
usage() {
  cat <<'USAGE'
usage: install.sh [--binary FILE] [--port N]   install or update (default port 8080)
       install.sh uninstall                     remove everything it added
USAGE
}
say() { echo "mmdvm-live: $*"; }

while [[ $# -gt 0 ]]; do
  case $1 in
    --binary) BINARY=${2:?--binary needs a file}; shift 2 ;;
    --port) PORT=${2:?--port needs a number}; shift 2 ;;
    uninstall) ACTION=uninstall; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown argument: $1 (try --help)" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "run me as root: sudo $0 $*"
command -v systemctl >/dev/null || die "systemd is required"
[[ $PORT =~ ^[0-9]+$ ]] && (( PORT > 0 && PORT < 65536 )) || die "bad port: $PORT"

# Pi-Star keeps / read-only; open it for the install and close it again after.
remount_ro=false
if findmnt -no OPTIONS / | grep -qw ro; then
  if command -v rpi-rw >/dev/null; then
    rpi-rw
    remount_ro=true
    trap 'rpi-ro || true' EXIT
  else
    die "/ is mounted read-only; remount it read-write first"
  fi
fi

if [[ $ACTION == uninstall ]]; then
  systemctl disable --now mmdvm-live.service 2>/dev/null || true
  rm -f "$UNIT"
  rm -rf "$UNIT.d" "$PREFIX"   # .d holds overrides made with systemctl edit
  systemctl daemon-reload
  say "removed"
  exit 0
fi

[[ -r /etc/mmdvmhost ]] || die "/etc/mmdvmhost not found: is this a WPSD or Pi-Star hotspot?"
id mmdvm >/dev/null 2>&1 || die "user 'mmdvm' not found: is this a WPSD or Pi-Star hotspot?"

# Refuse a port someone else already listens on (our own old copy is fine).
if ss -Hltn "sport = :$PORT" | grep -q . && ! systemctl is-active --quiet mmdvm-live.service; then
  die "port $PORT is already in use; pick another with --port"
fi

work=$(mktemp -d)
cleanup() { rm -rf "$work"; if $remount_ro; then rpi-ro || true; fi; }
trap cleanup EXIT

if [[ -z $BINARY ]]; then
  case $(uname -m) in
    aarch64) asset=mmdvm-live-linux-arm64 ;;
    armv7l)  asset=mmdvm-live-linux-armv7 ;;
    armv6l)  asset=mmdvm-live-linux-armv6 ;;
    *) die "no prebuilt binary for $(uname -m); build one (see README) and use --binary" ;;
  esac
  base="https://github.com/$REPO/releases/latest/download"
  say "downloading $asset"
  curl -fsSL -o "$work/$asset" "$base/$asset" || die "download failed: $base/$asset"
  curl -fsSL -o "$work/SHA256SUMS" "$base/SHA256SUMS" || die "download failed: $base/SHA256SUMS"
  (cd "$work" && grep " $asset\$" SHA256SUMS | sha256sum -c --quiet -) || die "checksum mismatch for $asset"
  chmod 0755 "$work/$asset"
  BINARY="$work/$asset"
fi
[[ -f $BINARY ]] || die "no such file: $BINARY"
[[ -x $BINARY ]] || chmod 0755 "$BINARY" 2>/dev/null || true
"$BINARY" -version >/dev/null || die "$BINARY does not run on this machine ($(uname -m))"

install -d -m 0755 "$PREFIX"
install -m 0755 "$BINARY" "$PREFIX/mmdvm-live"

cat > "$UNIT" <<EOF
[Unit]
Description=mmdvm-live: read-only live view of the MMDVM hotspot (port $PORT)
Documentation=https://github.com/$REPO
After=network.target

[Service]
User=mmdvm
ExecStart=$PREFIX/mmdvm-live -listen :$PORT
Restart=on-failure
RestartSec=5
Nice=10
# Keep the Go heap small on a 512 MB Pi; the hard cap is a backstop.
Environment=GOMEMLIMIT=20MiB
MemoryMax=48M
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable mmdvm-live.service >/dev/null
systemctl restart mmdvm-live.service

ok=false
for _ in $(seq 1 30); do
  if curl -fs -o /dev/null "http://127.0.0.1:$PORT/api/status"; then ok=true; break; fi  # failure path prints the journal below
  sleep 1
done
$ok || { journalctl -u mmdvm-live.service -n 20 --no-pager >&2; die "the service did not answer on port $PORT within 30 s (log above)"; }

ip=$(hostname -I 2>/dev/null | awk '{print $1}')
say "$("$PREFIX/mmdvm-live" -version) is running"
say "open http://${ip:-$(hostname)}:$PORT/"
