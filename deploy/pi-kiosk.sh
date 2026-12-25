#!/bin/sh
# AskMirror 树莓派启动脚本：严格隔离 .env（绝不导出给 Chromium），先 --check 核权再拉起服务与镜面窗口。
# 用法：
#   首次授权麦克风（非全屏，手动点一次允许）：sh pi-kiosk.sh --setup --env ./.env --bin ./askmirror
#   日常 Kiosk 全屏运行：                   sh pi-kiosk.sh --env ./.env --bin ./askmirror
set -eu

ENV_FILE="./.env"
BIN_PATH="./askmirror"
PROFILE_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/askmirror-chromium"
SETUP_MODE=0
INCOGNITO=0
SKIP_CHECK=0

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
    --profile)
      PROFILE_DIR="${2:?missing value for --profile}"
      shift 2
      ;;
    --setup)
      SETUP_MODE=1
      shift
      ;;
    --incognito)
      INCOGNITO=1
      shift
      ;;
    --skip-check)
      SKIP_CHECK=1
      shift
      ;;
    -h|--help)
      echo "Usage: sh pi-kiosk.sh [--env ./.env] [--bin ./askmirror] [--profile DIR] [--setup | --incognito] [--skip-check]"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

if [ "$INCOGNITO" -eq 1 ] && [ "$SETUP_MODE" -eq 1 ]; then
  echo "Setup requires a persistent profile. Omit --incognito." >&2
  exit 2
fi

case "$BIN_PATH" in
  */*) ;;
  *)
    if [ -x "./$BIN_PATH" ]; then
      BIN_PATH="./$BIN_PATH"
    fi
    ;;
esac

if [ ! -x "$BIN_PATH" ]; then
  echo "AskMirror binary not found or not executable: $BIN_PATH" >&2
  exit 1
fi

# Safely load KEY=VALUE pairs inside an isolated subshell only (no eval, no shell execution,
# never leaked to Chromium environment — satisfies IO2).
# The caller supplies the subshell. Its PID must become the server PID on exec.
run_with_env() {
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
}

if [ ! -f "$ENV_FILE" ]; then
  echo "Note: $ENV_FILE not found; running with current environment (defaults to demo mode)." >&2
fi

probe_ready() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 1 "http://127.0.0.1:8787/api/mode" >/dev/null 2>&1
  elif command -v wget >/dev/null 2>&1; then
    wget -qT 1 -O /dev/null "http://127.0.0.1:8787/api/mode" >/dev/null 2>&1
  else
    return 2
  fi
}

if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
  echo "curl or wget is required for readiness probe." >&2
  exit 1
fi

if probe_ready; then
  echo "Port 127.0.0.1:8787 is already serving AskMirror; stop the existing instance first." >&2
  exit 1
fi

if [ "$SKIP_CHECK" -eq 0 ]; then
  echo "[pi-kiosk] Running preflight check..."
  (run_with_env "$BIN_PATH" --check)
fi

BROWSER=""
for candidate in chromium chromium-browser google-chrome; do
  if command -v "$candidate" >/dev/null 2>&1; then
    BROWSER="$candidate"
    break
  fi
done
if [ -z "$BROWSER" ]; then
  echo "Chromium not found. Install chromium first." >&2
  exit 1
fi

mkdir -p "$PROFILE_DIR"

# Hand off the launch ID via a private, temporary page. Neither Chromium's
# arguments nor the server access log should contain it.
START_PAGE=""
if [ "${ASKMIRROR_HANDSFREE:-0}" = 1 ] && [ "$SETUP_MODE" -eq 0 ]; then
  if [ "$INCOGNITO" -ne 1 ] || [ -z "${XDG_RUNTIME_DIR:-}" ]; then
    echo "Hands-free mode requires an isolated runtime and --incognito." >&2
    exit 2
  fi
  umask 077
  MIRROR_DISPLAY_ID=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  [ "${#MIRROR_DISPLAY_ID}" -eq 64 ] || exit 1
  export MIRROR_DISPLAY_ID
  START_PAGE=$(mktemp -d "$XDG_RUNTIME_DIR/askmirror-start.XXXXXXXX")/index.html
  printf '<meta http-equiv="refresh" content="0;url=http://127.0.0.1:8787/?kiosk=1#display=%s">\n' "$MIRROR_DISPLAY_ID" > "$START_PAGE"
fi

SERVER_PID=""
BROWSER_PID=""
cleanup() {
  if [ -n "$START_PAGE" ]; then
    rm -f "$START_PAGE"
    rmdir "${START_PAGE%/*}" || true
  fi
  if [ -n "$BROWSER_PID" ] && kill -0 "$BROWSER_PID" 2>/dev/null; then
    kill "$BROWSER_PID" 2>/dev/null || true
    wait "$BROWSER_PID" 2>/dev/null || true
  fi
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

run_with_env "$BIN_PATH" &
SERVER_PID=$!
unset MIRROR_DISPLAY_ID

READY=0
i=0
# Allow the server's own 45 s Hermes preflight to finish, including with --skip-check.
while [ "$i" -lt 200 ]; do
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "AskMirror server exited unexpectedly." >&2
    exit 1
  fi
  if probe_ready; then
    READY=1
    break
  fi
  sleep 0.25
  i=$((i + 1))
done

if [ "$READY" -ne 1 ]; then
  echo "Timed out waiting for http://127.0.0.1:8787/api/mode" >&2
  exit 1
fi

# Only forward desktop/session settings, even when credentials were exported by the parent.
set -- "HOME=$HOME" "PATH=$PATH"
for key in USER LOGNAME LANG LANGUAGE LC_ALL LC_CTYPE DISPLAY WAYLAND_DISPLAY XAUTHORITY \
  XDG_RUNTIME_DIR XDG_SESSION_TYPE XDG_CURRENT_DESKTOP XDG_CONFIG_HOME XDG_CACHE_HOME \
  XDG_DATA_HOME XDG_DATA_DIRS DBUS_SESSION_BUS_ADDRESS PULSE_SERVER PIPEWIRE_REMOTE; do
  if value=$(printenv "$key"); then
    set -- "$@" "$key=$value"
  fi
done

set -- "$@" "$BROWSER" "--user-data-dir=$PROFILE_DIR" --no-first-run --ozone-platform-hint=auto
if [ "$INCOGNITO" -eq 1 ]; then
  set -- "$@" --incognito
  # Avoid an unattended keyring prompt only for systemd's disposable kiosk profile.
  if [ -n "$START_PAGE" ] && [ "${RUNTIME_DIRECTORY:-}" = "$XDG_RUNTIME_DIR/askmirror-kiosk" ] &&
      [ "$PROFILE_DIR" = "$RUNTIME_DIRECTORY/chromium" ]; then
    set -- "$@" --password-store=basic
  fi
fi
if [ "$SETUP_MODE" -eq 1 ]; then
  TARGET_URL="http://127.0.0.1:8787/"
  echo "[pi-kiosk] Setup mode: press Space/V once to grant microphone permission to 127.0.0.1:8787, then close browser."
else
  TARGET_URL="http://127.0.0.1:8787/?kiosk=1"
  echo "[pi-kiosk] Launching Kiosk: $TARGET_URL"
  if [ -n "$START_PAGE" ]; then TARGET_URL="file://$START_PAGE"; fi
  set -- "$@" --kiosk --noerrdialogs --disable-infobars --disable-session-crashed-bubble \
    --disable-features=Translate,OptimizationGuideOnDeviceModel,OptimizationHints,MediaRouter \
    --disable-extensions --disable-component-extensions-with-background-pages \
    --disable-background-networking --disable-sync --disable-component-update --disable-default-apps
fi
env -i "$@" "$TARGET_URL" &
BROWSER_PID=$!
wait "$BROWSER_PID"
