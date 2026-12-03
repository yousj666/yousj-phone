# scrcpy server (pinned, official release)

- Version: **scrcpy 5.0.1** (latest release at 2026-12-03, published 2026-10-08)
- Release: https://github.com/Genymobile/scrcpy/releases/tag/v5.0.1
- Tarball: `scrcpy-linux-x86_64-v5.0.1.tar.gz`
  - SHA-256: `9f969d30cc574816077edecda65719c1c70b0aee1df1ba5fa00779ac07b8fd6e`
- Server file: `scrcpy-server-v5.0.1` (733,930 bytes, extracted from the tarball)
  - SHA-256: `764eb6f79811d5211fe9df341120882ba9994c7a61b897d7bf3fb662e53bc536`

Re-download / verify with `scripts/fetch-scrcpy-server.sh`.
On the phone the jar is pushed to `/data/local/tmp/scrcpy-server.jar` and
started with the `new_display` argument (see `internal/scrcpy`).
