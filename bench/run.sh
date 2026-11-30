#!/usr/bin/env bash
# Measures WPSD's dashboard against mmdvm-live on one hotspot.
#
#   bench/run.sh user@hotspot [hold_seconds] [load_runs]
#
# Phases, one after another, so they do not disturb each other:
#   base1  no dashboard open                      (what the Pi does anyway)
#   wpsd   one browser tab on the WPSD dashboard
#   base2  no dashboard open again                (checks that the baseline held)
#   live   one browser tab on mmdvm-live
# then cold page loads of each, and server-side timings taken on the Pi itself.
#
# Needs: ssh access with sudo-free reads of /proc (any user works), curl on the
# hotspot, and on this machine node with the playwright package and python3.
# Env: SSH (default ssh), WPSD_URL, LIVE_URL, NODE_PATH / PW_CHANNEL for browser.cjs.
set -euo pipefail
host=${1:?usage: run.sh user@hotspot [hold_seconds] [load_runs]}
hold=${2:-180}
runs=${3:-5}
SSH=${SSH:-ssh}
ip=${host#*@}
WPSD_URL=${WPSD_URL:-http://$ip/}
LIVE_URL=${LIVE_URL:-http://$ip:8080/}
here=$(cd "$(dirname "$0")" && pwd)
out=${OUT:-$here/results/latest.json}
mkdir -p "$(dirname "$out")"

sample() { $SSH "$host" 'bash -s' < "$here/pi-sample.sh"; }
log() { echo "[$(date +%T)] $*" >&2; }

declare -A before after
phase() { # name, command...
  local name=$1; shift
  log "phase $name ($hold s)"
  before[$name]=$(sample)
  "$@"
  after[$name]=$(sample)
}
idle() { sleep "$hold"; }
tab() { node "$here/browser.cjs" hold "$1" "$hold" > "$work/hold-$2.json"; }

lport=${LIVE_URL#http://*:}; lport=${lport%%/*}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

curl -fsS -m 10 -o /dev/null "${LIVE_URL}api/status" || { echo "run.sh: mmdvm-live does not answer at $LIVE_URL" >&2; exit 1; }
curl -fsS -m 30 -o /dev/null "$WPSD_URL" || { echo "run.sh: WPSD does not answer at $WPSD_URL" >&2; exit 1; }

# Another open dashboard tab anywhere skews every number, so stop whenever a
# client has a dashboard open (bench/clients.sh): before the run, before the
# second baseline, and after the last phase (when our own browser is closed).
# FORCE=1 overrides.
wport=${WPSD_URL#http://*:}; [[ $wport == "$WPSD_URL" ]] && wport=80 || wport=${wport%%/*}
guard() {
  local others
  others=$($SSH "$host" "bash -s -- $wport $lport" < "$here/clients.sh") || { echo "run.sh: could not list clients" >&2; exit 1; }
  if [[ -n $others && ${FORCE:-0} != 1 ]]; then
    echo "run.sh: a dashboard is open ($1) from: $(echo $others | tr '\n' ' ')" >&2
    echo "run.sh: close every dashboard tab on every device and run again, or set FORCE=1" >&2
    exit 1
  fi
  log "no other dashboards open ($1)"
}

guard "before the run"
phase base1 idle
phase wpsd tab "$WPSD_URL" wpsd
guard "before the second baseline"
phase base2 idle
phase live tab "$LIVE_URL" live
guard "after the last phase"

log "cold loads ($runs each)"
node "$here/browser.cjs" load "$WPSD_URL" wpsd "$runs" > "$work/load-wpsd.json"
node "$here/browser.cjs" load "$LIVE_URL" live "$runs" > "$work/load-live.json"

log "server-side timings on the hotspot"
$SSH "$host" "for i in \$(seq 1 $runs); do curl -s -o /dev/null -w 'wpsd %{time_total}\n' http://127.0.0.1/; curl -s -o /dev/null -w 'live %{time_total}\n' http://127.0.0.1:$lport/api/status; done" > "$work/server.txt"
info=$($SSH "$host" 'tr -d "\0" < /proc/device-tree/model; echo; . /etc/os-release; echo "$PRETTY_NAME"; uname -m')

for p in base1 wpsd base2 live; do
  printf '%s\t%s\t%s\n' "$p" "${before[$p]}" "${after[$p]}"
done > "$work/samples.tsv"
printf '%s\n' "$info" > "$work/info.txt"

python3 "$here/report.py" "$work" "$hold" > "$out"
log "wrote $out"
python3 "$here/report.py" --markdown "$out"
