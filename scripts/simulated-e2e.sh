#!/bin/sh
# simulated-e2e.sh — no-device end-to-end simulation (SIMULATED, no real phone).
#
# Flow (all against testdata/fake-adb.sh + testdata/fake-companion.py):
#   1. yousjphone devices            (fake adb lists a Xiaomi 17 Pro)
#   2. fake companion on 127.0.0.1:45678
#   3. yousjphone mcp (stdio)       creates virtual display 1 (fake),
#      serves the approval gateway on 127.0.0.1:18778 in-process
#   4. MCP client: observe -> tap(540,1850) on "付款 ¥99.00"
#      -> approval_pending + approval id (nothing executed yet)
#   5. curl POST /approve/<id>      -> verify passes, tap executes via companion
#   6. checks: companion log has the tap gesture; run dir has steps.jsonl
#      (approval_pending + approve) and a screenshot PNG; /status is clean
#   7. daemon boot + /status        (same fake adb, separate process)
#
# Usage: scripts/simulated-e2e.sh   (run from the repo root)
# Requires: python3, curl.
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN="$ROOT/yousjphone"
export PATH="$HOME/workspace/toolchain/go-1.27.4/bin:$PATH"

STATE=/tmp/yousjphone-fake-adb
COMP_LOG=/tmp/yousjphone-fake-companion.log
ADB_LOG=/tmp/yousjphone-fake-adb.log
ID_FILE=/tmp/yousjphone-approval-id.txt
DONE_FILE=/tmp/yousjphone-approve-done.txt
GATEWAY=http://127.0.0.1:18778

rm -rf "$STATE" "$COMP_LOG" "$ADB_LOG" "$ID_FILE" "$DONE_FILE"
mkdir -p "$STATE"

echo "== build =="
cd "$ROOT" && go build -o "$BIN" ./cmd/yousjphone

echo "== 1. devices (fake adb) =="
export YOUSJPHONE_ADB="$ROOT/testdata/fake-adb.sh"
export FAKE_ADB_STATE="$STATE" FAKE_ADB_LOG="$ADB_LOG" FAKE_ADB_COMPANION_PORT=45678
"$BIN" devices

echo "== 2. fake companion on 127.0.0.1:45678 =="
python3 "$ROOT/testdata/fake-companion.py" 45678 "$COMP_LOG" > /tmp/yousjphone-fake-companion.out 2>&1 &
COMP_PID=$!
trap 'kill $COMP_PID 2>/dev/null || true' EXIT
sleep 1

echo "== 3-4. MCP session (background): observe + tap 付款 button =="
export YOUSJPHONE_COMPANION="127.0.0.1:45678"
python3 "$ROOT/scripts/mcp-smoke.py" "$BIN" "$ID_FILE" "$DONE_FILE" > /tmp/yousjphone-smoke.json 2>/tmp/yousjphone-smoke.err &
SMOKE_PID=$!

for i in $(seq 1 40); do
  [ -f "$ID_FILE" ] && break
  sleep 0.5
done
APPROVAL_ID="$(cat "$ID_FILE" 2>/dev/null || true)"
if [ -z "$APPROVAL_ID" ]; then
  echo "FAIL: no approval id produced"; cat /tmp/yousjphone-smoke.err; exit 1
fi
echo "approval id: $APPROVAL_ID"

echo "== 5. approve via gateway (same process as the MCP server) =="
curl -s -X POST "$GATEWAY/approve/$APPROVAL_ID"; echo
echo "--- status after approve ---"
curl -s "$GATEWAY/status"; echo

touch "$DONE_FILE"
wait $SMOKE_PID
echo "--- MCP smoke summary ---"
cat /tmp/yousjphone-smoke.json

echo "== 6. checks =="
RUN_DIR="$(ls -td "$HOME/.local/share/yousjphone/runs/"*/ | head -1)"
echo "run dir: $RUN_DIR"
ls -l "$RUN_DIR"
FAIL=0
if grep -q '"type":"tap","x":540,"y":1850,"displayId":1' "$COMP_LOG"; then
  echo "PASS: companion received tap gesture (540,1850) on display 1"
else
  echo "FAIL: companion log has no tap gesture"; cat "$COMP_LOG"; FAIL=1
fi
if grep -q "approval_pending" "$RUN_DIR/steps.jsonl" && grep -q '"tool":"approve"' "$RUN_DIR/steps.jsonl"; then
  echo "PASS: steps.jsonl records the hold and the approval"
else
  echo "FAIL: steps.jsonl missing hold/approve records"; cat "$RUN_DIR/steps.jsonl"; FAIL=1
fi
if ls "$RUN_DIR"/*.png >/dev/null 2>&1; then
  echo "PASS: screenshot PNG saved in run dir"
else
  echo "FAIL: no screenshot PNG in run dir"; FAIL=1
fi
if grep -q "approval_pending" /tmp/yousjphone-smoke.json; then
  echo "PASS: MCP tap returned approval_pending (nothing executed before approval)"
else
  echo "FAIL: MCP tap did not return approval_pending"; FAIL=1
fi

echo "== 7. daemon boot + /status (fake adb, separate process) =="
# Reset the fake-adb state first: the MCP session's marker (virtual display 1)
# is still there, and CreateVirtual diffs displays before/after — with the
# marker already present no *new* display would ever appear and the daemon
# would sit in its 15s poll while the health check times out. A real phone
# does not have this problem: the MCP process's exit kills its scrcpy server
# and its virtual display goes away with it.
rm -rf "$STATE"; mkdir -p "$STATE"
"$BIN" daemon --port 18778 > /tmp/yousjphone-daemon.out 2>&1 &
DAEMON_PID=$!
trap 'kill $COMP_PID $DAEMON_PID 2>/dev/null || true' EXIT
for i in $(seq 1 40); do
  if curl -sf "$GATEWAY/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.5
done
curl -s "$GATEWAY/status"; echo
kill $DAEMON_PID 2>/dev/null || true

if [ "$FAIL" = 0 ]; then echo "SIMULATED E2E: ALL CHECKS PASSED"; else echo "SIMULATED E2E: FAILURES (see above)"; exit 1; fi
