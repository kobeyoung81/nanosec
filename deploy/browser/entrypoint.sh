#!/usr/bin/env bash
# Runs exactly one process: the Playwright MCP server, which owns Chromium.
#
# There is no display server and no VNC — nobody watches this browser — and no
# reverse proxy — the port is internal and carries no login. What the server
# needs from this image is a Chromium binary, which the Playwright base image
# ships under /ms-playwright.
set -euo pipefail

port=${MCP_PORT:-8931}

# The image keeps one Chromium build under /ms-playwright; pick it up rather than
# hard-coding the revision, which a version bump changes.
chrome=$(find /ms-playwright -maxdepth 3 \
  \( -path '*/chrome-linux/chrome' -o -path '*/chrome-linux64/chrome' \) -type f \
  | sort -V | tail -1)
[ -n "$chrome" ] || { echo "browser: no Chromium under /ms-playwright" >&2; exit 1; }
echo "browser: chromium $chrome"

# --isolated gives every client its own in-memory profile, so two agents cannot
# see each other's page or cookies; a profile on disk would be shared by all of
# them, which is what this replaces.
#
# --allowed-hosts '*' because nothing proxies the port: the Host header is
# whatever the caller sent.
#
# --no-sandbox: the container runs as root, and Chromium refuses to start a
# sandboxed renderer as root. The old entrypoint passed it to the Chromium it
# launched by hand; now the server launches the browser, so it has to be here.
#
# exec: if the server dies the container restarts instead of leaving a shell
# holding a dead port.
exec playwright-mcp \
  --host 0.0.0.0 \
  --port "$port" \
  --isolated \
  --no-sandbox \
  --allowed-hosts '*' \
  --executable-path "$chrome"
