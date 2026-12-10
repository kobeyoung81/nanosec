#!/usr/bin/env bash
# Starts the pieces every session needs, in the order that makes each one usable
# when the next comes up: screen -> browser -> VNC -> token proxy -> MCP.
set -euo pipefail

: "${BROWSER_MCP_TOKEN:?BROWSER_MCP_TOKEN is empty - refusing to start an open MCP port}"
: "${BROWSER_VNC_PASSWORD:?BROWSER_VNC_PASSWORD is empty - the VNC view would be open}"
mcp_port=${MCP_PORT:-8932}
display=${DISPLAY:-:99}

log() { printf 'browser: %s\n' "$*"; }

# The profile is the reason this container outlives an agent: cookies and logins
# live in the volume, not in the image.
mkdir -p /data/profile /data/output /data/vnc
x11vnc -storepasswd "$BROWSER_VNC_PASSWORD" /data/vnc/passwd >/dev/null
chmod 0600 /data/vnc/passwd

# The profile and /tmp outlive a single run inside the same container, and a stop
# Chromium did not see (a kill past the grace period) leaves its singleton files
# naming the previous container as the holder. The next start then refuses to
# open the profile at all - "profile in use by another computer" - and the
# container restart-loops before nginx ever comes up. Nothing else can be using
# either lock here: this is the only container that mounts the volume, and a
# restart begins with an empty process table.
rm -f /data/profile/SingletonLock /data/profile/SingletonCookie /data/profile/SingletonSocket
rm -f "/tmp/.X${display#:}-lock"

# Snapshots and screenshots never leave the volume by themselves, and every
# browser_take_screenshot writes another one: keep the volume bounded.
pruned=$(find /data/output -type f -mtime +7 | wc -l || true)
find /data/output -type f -mtime +7 -delete || true
log "pruned ${pruned:-0} files older than 7 days from /data/output"

envsubst '${BROWSER_MCP_TOKEN}' \
  < /etc/nginx/browser.conf.template > /etc/nginx/conf.d/browser.conf

Xvfb "$display" -screen 0 1600x1000x24 -nolisten tcp &
for _ in $(seq 1 40); do
  [ -e "/tmp/.X11-unix/X${display#:}" ] && break
  sleep 0.5
done

# The image keeps one Chromium build under /ms-playwright; pick it up rather
# than hard-coding the revision that a version bump changes.
chrome=$(find /ms-playwright -maxdepth 3 \
  \( -path '*/chrome-linux/chrome' -o -path '*/chrome-linux64/chrome' \) -type f \
  | sort -V | tail -1)
[ -n "$chrome" ] || { log "no Chromium under /ms-playwright"; exit 1; }
log "chromium $chrome"

"$chrome" \
  --no-sandbox --disable-dev-shm-usage --disable-gpu \
  --remote-debugging-port=9222 --remote-allow-origins='*' \
  --user-data-dir=/data/profile --no-first-run --no-default-browser-check \
  --window-size=1600,1000 about:blank &
chrome_pid=$!

for _ in $(seq 1 60); do
  curl -fsS http://127.0.0.1:9222/json/version >/dev/null 2>&1 && break
  kill -0 "$chrome_pid" 2>/dev/null || { log "chromium exited"; exit 1; }
  sleep 0.5
done
curl -fsS http://127.0.0.1:9222/json/version >/dev/null \
  || { log "chromium did not open the debug port"; exit 1; }
log "cdp on 127.0.0.1:9222"

x11vnc -display "$display" -rfbport 5900 -rfbauth /data/vnc/passwd \
  -forever -shared -noxdamage -quiet &
websockify --web=/usr/share/novnc 6080 127.0.0.1:5900 &
log "novnc on 6080"

nginx -g 'daemon off;' &
log "mcp proxy on 8931"

# A stop has to reach Chromium first: it writes its cookie database on a clean
# shutdown, and a container killed under it loses everything the last 30 seconds
# added - which for a login would mean logging in again.
shutdown() {
  kill -TERM "$mcp_pid" 2>/dev/null || true
  kill -TERM "$chrome_pid" 2>/dev/null || true
  for _ in $(seq 1 40); do
    kill -0 "$chrome_pid" 2>/dev/null || break
    sleep 0.25
  done
  log "stopped"
  exit 0
}
trap shutdown TERM INT

playwright-mcp \
  --port "$mcp_port" --host 127.0.0.1 \
  --cdp-endpoint http://127.0.0.1:9222 \
  --browser chromium --no-sandbox \
  --output-dir /data/output &
mcp_pid=$!

# Foreground by waiting: if the MCP server dies the container restarts instead of
# leaving a screen nobody can drive.
wait "$mcp_pid"
