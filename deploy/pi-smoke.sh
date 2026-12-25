#!/bin/sh
# AskMirror 树莓派上板只读自检脚本：核对硬件/温度/USB 麦/Hermes 核权与内存基线（脱敏输出，.env 严格子 shell 隔离）。
set -eu

ENV_FILE="./.env"
BIN_PATH="./askmirror"
MEMORY_SCRIPT=""

while [ "$#" -gt 0 ]; do
  case "$1" in
    --env)
      ENV_FILE="${2:?missing value for --env}"
      shift 2
      ;;
    --bin)
      BIN_PATH="${2:?missing value for --bin}"
      shift 2
      ;;
    --memory)
      MEMORY_SCRIPT="${2:?missing value for --memory}"
      shift 2
      ;;
    -h|--help)
      echo "Usage: sh pi-smoke.sh [--env ./.env] [--bin ./askmirror] [--memory ./memory.sh]"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

case "$BIN_PATH" in
  */*) ;;
  *)
    if [ -x "./$BIN_PATH" ]; then
      BIN_PATH="./$BIN_PATH"
    fi
    ;;
esac

run_with_env() {
  (
    if [ -f "$ENV_FILE" ]; then
      while IFS= read -r line || [ -n "$line" ]; do
        line=${line%"$(printf '\r')"}
        case "$line" in
          ""|\#*) continue ;;
          export\ *) line=${line#export } ;;
        esac
        case "$line" in
          *=*)
            key=${line%%=*}
            val=${line#*=}
            key=$(printf '%s' "$key" | tr -d ' \t')
            case "$key" in
              ""|[0-9]*|*[!A-Za-z0-9_]*) continue ;;
            esac
            case "$val" in
              \"*\") val=${val#\"}; val=${val%\"} ;;
              \'*\') val=${val#\'}; val=${val%\'} ;;
            esac
            export "$key=$val"
            ;;
        esac
      done < "$ENV_FILE"
    fi
    exec "$@"
  )
}

echo "=== 1. Board & OS ==="
if [ -r /proc/device-tree/model ]; then
  tr -d '\0' < /proc/device-tree/model
  echo ""
fi
uname -m
if command -v getconf >/dev/null 2>&1; then
  echo "long_bit=$(getconf LONG_BIT)"
fi
if command -v vcgencmd >/dev/null 2>&1; then
  vcgencmd measure_temp || true
  vcgencmd get_throttled || true
fi
if command -v free >/dev/null 2>&1; then
  free -h
fi

echo ""
echo "=== 2. USB Audio / Microphone (Read-Only) ==="
if command -v arecord >/dev/null 2>&1; then
  arecord -l || true
else
  echo "arecord not found (install alsa-utils to inspect UAC mics)"
fi
if command -v pactl >/dev/null 2>&1; then
  echo "default_source=$(pactl get-default-source 2>/dev/null || echo unavailable)"
fi

echo ""
echo "=== 3. AskMirror Config & Hermes Preflight ==="
if [ ! -f "$ENV_FILE" ]; then
  echo "Note: $ENV_FILE not found; checking with current environment."
fi
if [ -x "$BIN_PATH" ]; then
  run_with_env "$BIN_PATH" --check
else
  echo "Binary not executable at $BIN_PATH (skipped --check)"
fi

echo ""
echo "=== 4. Memory Baseline (memory.sh) ==="
if [ -z "$MEMORY_SCRIPT" ]; then
  for p in "./memory.sh" "./mirror/tools/memory.sh" "../mirror/tools/memory.sh"; do
    if [ -r "$p" ]; then
      MEMORY_SCRIPT="$p"
      break
    fi
  done
fi
if [ -n "$MEMORY_SCRIPT" ] && [ -r /proc/meminfo ]; then
  set --
  if command -v pgrep >/dev/null 2>&1; then
    for pid in $( (pgrep -x askmirror 2>/dev/null || true; pgrep -f 'hermes.*gateway' 2>/dev/null || true; pgrep -x chromium 2>/dev/null || pgrep -x chromium-browser 2>/dev/null || true) | awk -v self="$$" '$1 != self && !seen[$1]++ { print $1 }' | head -n 12 ); do
      set -- "$@" "$pid"
    done
  fi
  sh "$MEMORY_SCRIPT" "$@"
else
  echo "Linux procfs or memory.sh unavailable (skipping PSS sample)."
fi
