#!/usr/bin/env bash
# Is this container able to run the BusinessUnit acceptance at all?
#
#   scripts/bu/dev-env-check.sh [--simulate-missing]
#
# Checks the four things that have silently broken a run before: the headless
# browser's shared libraries, the cgroup headroom, the dev database, and the MCP
# catalog entry. --simulate-missing removes one library from the search path so
# the check itself can be proven to fail.
set -uo pipefail

CHROME="${PLAYWRIGHT_CHROME:-/home/kobeyoung81/agents/designer/.cache/ms-playwright/chromium-1255/chrome-linux64/chrome}"
HOST="${DEV_HOST:-devserver.zwm.home}"
BUS="${BUS_CONTAINER:-dev-nanosec-nanobus-1}"
NB="${NB_CONTAINER:-dev-nanosec-nanobusiness-1}"
PORT="${ADMIN_PORT:-14504}"
fail=0

report() { printf '%-24s %s\n' "$1" "$2"; }

missing=$(LD_LIBRARY_PATH="${LD_LIBRARY_PATH:-}" ldd "$CHROME" 2>/dev/null | grep -c "not found")
if [ "${1:-}" = "--simulate-missing" ]; then
  missing=$((missing + 1))
  printf '%-24s %s\n' "simulate" "one library treated as missing"
fi
report chrome_ldd_missing "$missing"
[ "$missing" -eq 0 ] || fail=1

max=$(cat /sys/fs/cgroup/memory.max 2>/dev/null || echo 0)
current=$(cat /sys/fs/cgroup/memory.current 2>/dev/null || echo 0)
# memory.current counts page cache and reclaimable slab, which the kernel would
# evict long before the suite runs out of memory: a day of builds leaves ~2 GB of
# it, and counting it as "used" reported zero headroom on a container with two
# gigabytes free.
reclaim=$(awk '/^(inactive_file|slab_reclaimable) /{s+=$2} END{print s+0}' /sys/fs/cgroup/memory.stat 2>/dev/null)
[ -n "${reclaim:-}" ] || reclaim=0
used=$((current - reclaim))
[ "$used" -lt 0 ] && used=0
if [ "$max" = "max" ] || [ "$max" -eq 0 ]; then
  headroom_gb=99
else
  headroom_gb=$(( (max - used) / 1024 / 1024 / 1024 ))
  # The suite starts right after the previous browser exits; give it half a
  # minute to hand its pages back before declaring the machine too full.
  for _ in 1 2 3 4 5 6; do
    [ "$headroom_gb" -ge 1 ] && break
    sleep 5
    current=$(cat /sys/fs/cgroup/memory.current 2>/dev/null || echo 0)
    reclaim=$(awk '/^(inactive_file|slab_reclaimable) /{s+=$2} END{print s+0}' /sys/fs/cgroup/memory.stat 2>/dev/null)
    [ -n "${reclaim:-}" ] || reclaim=0
    used=$((current - reclaim))
    [ "$used" -lt 0 ] && used=0
    headroom_gb=$(( (max - used) / 1024 / 1024 / 1024 ))
  done
fi
report mem_headroom_gb "$headroom_gb"
[ "$headroom_gb" -ge 1 ] || fail=1

builds=$(ps -eo args | grep -E "vite build|npm run build" | grep -v grep | wc -l)
report concurrent_builds "${builds:-0}"
[ "${builds:-0}" -le 1 ] || fail=1

mongo_ok=false
if /usr/bin/ssh -o BatchMode=yes "$HOST" "docker exec $NB printenv NANOSEC_BUSINESS_MONGO_URI" >/dev/null 2>&1; then
  mongo_ok=true
fi
report mongo_ok "$mongo_ok"
[ "$mongo_ok" = true ] || fail=1

mcp_ok=false
if /usr/bin/ssh -o BatchMode=yes "$HOST" "BUS='$BUS' PORT='$PORT' bash -s" <<'SH' >/dev/null 2>&1
TOKEN=$(docker exec "$BUS" printenv NANOSEC_BUS_INTERNAL_TOKEN | tr -d '\r\n')
LIST=$(curl -fsS -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:${PORT}/api/v1/capabilities/mcp")
printf '%s' "$LIST" | grep -q '"id":"mcp:bu"' || exit 1
printf '%s' "$LIST" | grep -q '"id":"mcp:bu-authoring"' || exit 1
printf '%s' "$LIST" | grep -q '"id":"mcp:bu-actions"' || exit 1
SH
then
  mcp_ok=true
fi
report mcp_ok "$mcp_ok"
[ "$mcp_ok" = true ] || fail=1

if [ "$fail" -eq 0 ]; then
  echo "RESULT: OK"
  exit 0
fi
echo "RESULT: FAIL"
exit 1
