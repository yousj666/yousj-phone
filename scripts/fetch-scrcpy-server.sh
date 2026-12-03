#!/bin/sh
# Download the pinned scrcpy server jar and verify its SHA-256.
# Re-runnable: skips the download when the jar already exists and verifies.
# Requires: curl, tar, sha256sum.
set -eu

VERSION="5.0.1"
TARBALL="scrcpy-linux-x86_64-v${VERSION}.tar.gz"
TARBALL_URL="https://github.com/Genymobile/scrcpy/releases/download/v${VERSION}/${TARBALL}"
TARBALL_SHA256="9f969d30cc574816077edecda65719c1c70b0aee1df1ba5fa00779ac07b8fd6e"
SERVER_FILE="scrcpy-server-v${VERSION}"
SERVER_SHA256="764eb6f79811d5211fe9df341120882ba9994c7a61b897d7bf3fb662e53bc536"

DIR="$(cd "$(dirname "$0")/../third_party/scrcpy-server" && pwd)"
cd "$DIR"

if [ -f "$SERVER_FILE" ]; then
  echo "found existing $SERVER_FILE, verifying…"
  echo "$SERVER_SHA256  $SERVER_FILE" | sha256sum -c -
  echo "OK: $SERVER_FILE already present and verified."
  exit 0
fi

echo "downloading $TARBALL_URL …"
curl -sSL -o "$TARBALL" "$TARBALL_URL"
echo "$TARBALL_SHA256  $TARBALL" | sha256sum -c -
tar xzf "$TARBALL" "scrcpy-linux-x86_64-v${VERSION}/scrcpy-server"
mv "scrcpy-linux-x86_64-v${VERSION}/scrcpy-server" "$SERVER_FILE"
rm -rf "scrcpy-linux-x86_64-v${VERSION}"
echo "$SERVER_SHA256  $SERVER_FILE" | sha256sum -c -
ls -l "$SERVER_FILE" "$TARBALL"
echo "OK: scrcpy server $VERSION ready."
