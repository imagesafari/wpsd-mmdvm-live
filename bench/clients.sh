#!/usr/bin/env bash
# Prints the address of every client that has a dashboard open on the hotspot,
# one per line. Runs on the hotspot.
#
#   clients.sh <wpsd-port> <live-port>
#
# WPSD's page polls every second, so a connection to it counts only if it
# received a request in the last 5 s; an idle keep-alive socket left by a closed
# tab does not. mmdvm-live's page holds one event-stream connection open and
# sends nothing on it, so any connection to it counts.
set -euo pipefail
wport=${1:?wpsd port} lport=${2:?live port}
ss -Htni state established "( sport = :$wport or sport = :$lport )" | awk -v w="$wport" -v l="$lport" '
  /^[^ \t]/ { n = split($3, a, ":"); port = a[n]; peer = $4; sub(/:[0-9]+$/, "", peer); next }
  {
    last = 999999
    if (match($0, /lastrcv:[0-9]+/)) last = substr($0, RSTART + 8, RLENGTH - 8) + 0
    if (port == l || (port == w && last < 5000)) print peer
  }' | sort -u
