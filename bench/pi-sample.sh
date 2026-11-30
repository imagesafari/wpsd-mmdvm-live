#!/usr/bin/env bash
# Prints one line of CPU and memory counters from the hotspot, as key=value.
# bench/run.sh takes one sample before and one after each phase and subtracts.
#
#   cpu_busy / cpu_total   system-wide jiffies from /proc/stat (all cores)
#   web_usec               CPU time of the nginx and php-fpm services, from their
#                          systemd cgroups: this counts every program PHP starts,
#                          including ones that have already exited
#   live_usec              CPU time of the mmdvm-live service
#   web_rss_kb / live_rss_kb  resident memory of those services' processes
set -euo pipefail

read -r _ user nice system idle iowait irq softirq steal _ < /proc/stat
busy=$((user + nice + system + irq + softirq + steal))
total=$((busy + idle + iowait))

usec() { # sum usage_usec over the given cgroup directories
  local sum=0 d v
  for d in "$@"; do
    [[ -r $d/cpu.stat ]] || continue
    v=$(awk '$1 == "usage_usec" {print $2}' "$d/cpu.stat")
    sum=$((sum + v))
  done
  echo "$sum"
}
rss() { # sum VmRSS of every process in the given cgroup directories
  local sum=0 d p v
  for d in "$@"; do
    [[ -r $d/cgroup.procs ]] || continue
    while read -r p; do
      v=$(awk '/^VmRSS:/ {print $2}' "/proc/$p/status" 2>/dev/null || true)
      sum=$((sum + ${v:-0}))
    done < "$d/cgroup.procs"
  done
  echo "$sum"
}

cg=/sys/fs/cgroup/system.slice
shopt -s nullglob
web=("$cg"/nginx.service "$cg"/php*-fpm.service)
live=("$cg"/mmdvm-live.service)
[[ -d ${web[0]:-/nonexistent} ]] || { echo "pi-sample.sh: no nginx/php-fpm cgroups under $cg" >&2; exit 1; }
[[ -d ${live[0]:-/nonexistent} ]] || { echo "pi-sample.sh: no mmdvm-live.service cgroup under $cg; is it installed as a service?" >&2; exit 1; }

read -r load1 _ < /proc/loadavg
echo "time=$(date +%s.%N) cpu_busy=$busy cpu_total=$total web_usec=$(usec "${web[@]}") live_usec=$(usec "${live[@]}") web_rss_kb=$(rss "${web[@]}") live_rss_kb=$(rss "${live[@]}") load1=$load1 cores=$(nproc)"
