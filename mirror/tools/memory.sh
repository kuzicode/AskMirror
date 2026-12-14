#!/bin/sh
set -eu
export LC_ALL=C
proc=${PROC_ROOT:-/proc}
if [ ! -r "$proc/meminfo" ] || [ ! -r "$proc/vmstat" ]; then
  echo "Linux procfs is required." >&2
  exit 1
fi

date -u '+time=%Y-%m-%dT%H:%M:%SZ'
awk '
  $1 == "MemTotal:" { total=$2 }
  $1 == "MemAvailable:" { avail=$2 }
  $1 == "SwapTotal:" { swap=$2 }
  $1 == "SwapFree:" { free=$2 }
  END {
    if (!total || avail == "") exit 1
    printf "total_mib=%.1f available_mib=%.1f available_pct=%.1f swap_used_mib=%.1f\n",
      total/1024, avail/1024, 100*avail/total, (swap-free)/1024
  }
' "$proc/meminfo"
awk '$1 == "pswpin" || $1 == "pswpout" {print $1 "_pages=" $2}' "$proc/vmstat"

for pid do
  case "$pid" in
    ""|*[!0-9]*) echo "Expected numeric PID." >&2; exit 2 ;;
  esac
  rollup="$proc/$pid/smaps_rollup"
  pss=""
  if [ -r "$rollup" ]; then
    pss=$(awk '$1 == "Pss:" { print $2; exit }' "$rollup" 2>/dev/null || true)
  fi
  if [ -n "$pss" ]; then
    awk -v pid="$pid" -v pss="$pss" 'BEGIN { printf "pid=%s pss_mib=%.1f\n", pid, pss/1024 }'
  else
    printf 'pid=%s pss_mib=unavailable\n' "$pid"
  fi
done
