#!/usr/bin/env python3
"""fake-companion.py — minimal stand-in for the companion App.

Listens on 127.0.0.1:PORT, speaks the JSON-lines protocol from
internal/companion: ping/gesture/set_text -> ok, tree -> not implemented.
Every request line is appended to LOG (one JSON object per line).
"""
import json
import socketserver
import sys

PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 45678
LOG = sys.argv[2] if len(sys.argv) > 2 else "/tmp/yousjphone-fake-companion.log"


class Handler(socketserver.StreamRequestHandler):
    def handle(self):
        for raw in self.rfile:
            line = raw.decode("utf-8", "replace").strip()
            if not line:
                continue
            with open(LOG, "a", encoding="utf-8") as f:
                f.write(line + "\n")
            try:
                req = json.loads(line)
            except json.JSONDecodeError:
                continue
            if req.get("cmd") == "tree":
                resp = {"id": req.get("id"), "ok": False, "error": "not implemented"}
            else:
                resp = {"id": req.get("id"), "ok": True}
            self.wfile.write((json.dumps(resp) + "\n").encode("utf-8"))
            self.wfile.flush()


class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


if __name__ == "__main__":
    with Server(("127.0.0.1", PORT), Handler) as srv:
        print(f"fake companion listening on 127.0.0.1:{PORT}, logging to {LOG}", flush=True)
        srv.serve_forever()
