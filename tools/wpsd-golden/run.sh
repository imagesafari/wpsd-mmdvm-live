#!/usr/bin/env bash
# Runs WPSD's own last-heard parser on a log and prints its rows as JSON, so
# internal/state can be compared against it (testdata/wpsd-lastheard.json).
#
# WPSD's code is GPL-3.0 and is not copied into this repo: pass the path of a
# functions.php and tools.php taken from a WPSD dashboard (mmdvmhost/).
#
#   tools/wpsd-golden/run.sh <dir with functions.php+tools.php> testdata/MMDVM-2026-11-30.log \
#     > testdata/wpsd-lastheard.json
set -euo pipefail
src=$(cd "$1" && pwd)
log=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

{
  echo '<?php'
  for f in startsWith encode; do sed -n "/^function $f(/,/^}/p" "$src/tools.php"; done
  for f in decodeAlias getHeardList getLastHeard; do sed -n "/^function $f(/,/^}/p" "$src/functions.php"; done
} > "$work/wpsd.php"
for f in startsWith encode decodeAlias getHeardList getLastHeard; do
  grep -q "^function $f(" "$work/wpsd.php" || { echo "run.sh: $f not found in $src" >&2; exit 1; }
done
cp "$here/harness.php" "$work/"
cp "$log" "$work/MMDVM.log"

docker run --rm --network none -v "$work:/w:ro" -w /w php:8.4-cli php harness.php /w/MMDVM.log
