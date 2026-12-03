#!/usr/bin/env python3
"""mcp-smoke.py — drive `yousjphone mcp` over stdio as an MCP client.

Flow: initialize -> tools/list -> observe -> tap(540,1850) on the fake
"付款 ¥99.00" button -> expect approval_pending + approval_id.
The approval id is written to ID_FILE; the script then WAITS for DONE_FILE
(the caller approves via the gateway HTTP in the meantime), does a final
observe, and exits. Prints a JSON summary to stdout.
"""
import json
import os
import subprocess
import sys
import threading
import time

BIN = sys.argv[1]
ID_FILE = sys.argv[2]
DONE_FILE = sys.argv[3] if len(sys.argv) > 3 else "/tmp/yousjphone-approve-done.txt"

proc = subprocess.Popen(
    [BIN, "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
    stderr=subprocess.PIPE, text=True, bufsize=1,
)
err_lines = []


def drain_stderr():
    for line in proc.stderr:
        err_lines.append(line.rstrip())


threading.Thread(target=drain_stderr, daemon=True).start()

next_id = [0]


def send(method, params=None):
    next_id[0] += 1
    rid = next_id[0]
    msg = {"jsonrpc": "2.0", "id": rid, "method": method}
    if params is not None:
        msg["params"] = params
    proc.stdin.write(json.dumps(msg) + "\n")
    proc.stdin.flush()
    return rid


def recv(rid, timeout=20):
    deadline = time.time() + timeout
    while time.time() < deadline:
        line = proc.stdout.readline()
        if not line:
            raise RuntimeError("mcp stdout closed; stderr:\n" + "\n".join(err_lines))
        msg = json.loads(line)
        if msg.get("id") == rid:
            return msg
    raise RuntimeError(f"timeout waiting for reply to {rid}")


def notify(method):
    proc.stdin.write(json.dumps({"jsonrpc": "2.0", "method": method}) + "\n")
    proc.stdin.flush()


summary = {}
try:
    r = recv(send("initialize", {
        "protocolVersion": "2025-06-18", "capabilities": {},
        "clientInfo": {"name": "smoke", "version": "0.1.0"},
    }))
    summary["server"] = r.get("result", {}).get("serverInfo")
    notify("notifications/initialized")

    r = recv(send("tools/list"))
    summary["tools"] = [t["name"] for t in r["result"]["tools"]]

    r = recv(send("tools/call", {"name": "observe", "arguments": {}}))
    content = r["result"].get("structuredContent", {})
    summary["observe_nodes"] = content.get("nodes")
    summary["observe_has_pay"] = "付款" in (content.get("text") or "")

    r = recv(send("tools/call", {"name": "tap", "arguments": {"x": 540, "y": 1850}}))
    tap = r["result"].get("structuredContent", {})
    summary["tap_status"] = tap.get("status")
    summary["tap_approval_id"] = tap.get("approval_id")
    summary["tap_reason"] = tap.get("reason")
    if tap.get("approval_id"):
        with open(ID_FILE, "w", encoding="utf-8") as f:
            f.write(tap["approval_id"])

    # Wait for the caller to approve via the gateway, then re-observe.
    deadline = time.time() + 60
    while time.time() < deadline and not os.path.exists(DONE_FILE):
        time.sleep(0.5)
    r = recv(send("tools/call", {"name": "observe", "arguments": {}}))
    post = r["result"].get("structuredContent", {})
    summary["post_approve_observe_nodes"] = post.get("nodes")
finally:
    try:
        proc.stdin.close()
    except BrokenPipeError:
        pass
    proc.wait(timeout=10)

print(json.dumps(summary, ensure_ascii=False, indent=2))
