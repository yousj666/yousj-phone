#!/bin/sh
# fake-adb.sh — a fake adb binary for the no-device simulated end-to-end run.
# It emulates just enough of adb for YousjPhone P0:
#   devices -l, push, forward, exec-out (uiautomator dump / screencap),
#   shell dumpsys display / input / monkey, and the scrcpy server launch
#   (which "creates" virtual display 1 via a marker file).
#
# Env:
#   FAKE_ADB_STATE  state dir (default /tmp/yousjphone-fake-adb)
#   FAKE_ADB_LOG    file that records shell input/monkey calls
#   FAKE_ADB_COMPANION_PORT  port printed for `forward tcp:0 ...` (default 45678)
set -eu

STATE="${FAKE_ADB_STATE:-/tmp/yousjphone-fake-adb}"
LOG="${FAKE_ADB_LOG:-/tmp/yousjphone-fake-adb.log}"
PORT="${FAKE_ADB_COMPANION_PORT:-45678}"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"

# Strip a leading "-s <serial>".
if [ "${1:-}" = "-s" ]; then shift 2; fi

cmd="${1:-}"
shift || true

# 1x1 transparent PNG (base64).
PNG_B64="iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

case "$cmd" in
  devices)
    printf 'List of devices attached\nemulator-5554\tdevice product:sdk_gphone64 model:Xiaomi_17_Pro device:aurora transport_id:1\n'
    ;;
  push)
    printf '[100%%] %s -> %s\n' "$1" "$2"
    ;;
  forward)
    # tcp:0 localabstract:yousjphone_companion -> print the chosen port.
    printf '%s\n' "$PORT"
    ;;
  exec-out)
    if [ "${1:-}" = "uiautomator" ]; then
      cat "$SCRIPT_DIR/sample-window-dump.xml"
    elif [ "${1:-}" = "shell" ] && [ "${2:-}" = "screencap" ]; then
      printf '%s' "$PNG_B64" | base64 -d
    else
      printf 'ok\n'
    fi
    ;;
  shell)
    joined="$*"
    case "$joined" in
      "dumpsys display")
        printf 'Display 0:\n  mDisplayId=0\n'
        if [ -f "$STATE/new_display" ]; then
          printf 'Display 1:\n  mDisplayId=1\n'
        fi
        ;;
      CLASSPATH=*app_process*)
        # scrcpy server launch: "create" the virtual display.
        mkdir -p "$STATE"
        touch "$STATE/new_display"
        printf 'scrcpy server started (fake)\n'
        ;;
      input*|monkey*|am*)
        printf '%s\n' "adb shell $joined" >> "$LOG"
        printf 'ok\n'
        ;;
      *)
        printf 'ok\n'
        ;;
    esac
    ;;
  *)
    printf 'ok\n'
    ;;
esac
