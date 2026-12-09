#!/usr/bin/env bash
# Grants the BusinessUnit editing surface to one agent type.
#
#   scripts/bu/grant-mcp-authoring.sh <agent-type-id> [--dry-run|--revoke]
#
# Two writes: the type-level capability baseline turns mcp:bu-authoring on for this
# type, and the permission rule lets the tools through (a type whose belt is a
# deny-all, like plan, needs the explicit allow). The broadcast that follows is what
# makes a running agent re-pull its catalogue; no container restart is involved.
# --revoke undoes both, so the acceptance script can assert the "before" state.
set -uo pipefail

TYPE="${1:-}"
MODE="apply"
case "${2:-}" in
  --dry-run) MODE="dry-run" ;;
  --revoke) MODE="revoke" ;;
esac
[ -n "$TYPE" ] || { echo "usage: grant-mcp-authoring.sh <agent-type-id> [--dry-run]" >&2; exit 2; }

HOST="${DEV_HOST:-devserver.zwm.home}"
PORT="${ADMIN_PORT:-14504}"
BUS="${BUS_CONTAINER:-dev-nanosec-nanobus-1}"

/usr/bin/ssh -o BatchMode=yes "$HOST" "BUS='$BUS' PORT='$PORT' TYPE='$TYPE' MODE='$MODE' bash -s" <<'SH'
set -uo pipefail
TOKEN=$(docker exec "$BUS" printenv NANOSEC_BUS_INTERNAL_TOKEN | tr -d '\r\n')
[ -n "$TOKEN" ] || { echo "grant-mcp-authoring: no internal token" >&2; exit 1; }
API="http://127.0.0.1:${PORT}/api/v1/agent-types"
AUTH="Authorization: Bearer ${TOKEN}"
SERVER="mcp:bu-authoring"
RULE="mcp__mcp_bu-authoring__*"

# The type must exist; the document is re-read after the capability write, because
# the whole-object PUT below replaces the capability array with whatever it was
# given.
curl -fsS -H "$AUTH" "$API/$TYPE" > /dev/null || { echo "grant-mcp-authoring: no such agent type: $TYPE" >&2; exit 1; }

if [ "$MODE" = "dry-run" ]; then
  echo "grant-mcp-authoring: would set capability $SERVER on $TYPE"
  echo "grant-mcp-authoring: would ensure permission $RULE: allow"
  exit 0
fi

if [ "$MODE" = "revoke" ]; then
  curl -sS -o /dev/null -X DELETE -H "$AUTH" "$API/$TYPE/capabilities?kind=mcp&ref=$SERVER"
  body=$(curl -fsS -H "$AUTH" "$API/$TYPE" | TYPE="$TYPE" RULE="$RULE" python3 -c "
import json, os
d = json.load(__import__('sys').stdin)
d['permissions'] = [p for p in (d.get('permissions') or []) if p.get('pattern') != os.environ['RULE']]
d['id'] = os.environ['TYPE']
print(json.dumps(d))")
  curl -sS -o /dev/null -X PUT -H "$AUTH" -H 'Content-Type: application/json' -d "$body" "$API/$TYPE"
  echo "grant-mcp-authoring: $TYPE no longer has $SERVER"
  exit 0
fi

cap=$(curl -sS -o /tmp/grant-authoring-cap.json -w '%{http_code}' -X PUT -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"kind\":\"mcp\",\"ref\":\"$SERVER\",\"default_enabled\":true,\"locked\":\"\"}" \
  "$API/$TYPE/capabilities")
if [ "$cap" != "200" ]; then
  echo "grant-mcp-authoring: capability write answered $cap: $(head -c 200 /tmp/grant-authoring-cap.json)" >&2
  exit 1
fi
echo "grant-mcp-authoring: $TYPE now enables $SERVER"

body=$(curl -fsS -H "$AUTH" "$API/$TYPE" | TYPE="$TYPE" RULE="$RULE" python3 -c "
import json, os
d = json.load(__import__('sys').stdin)
rules = d.get('permissions') or []
if not any(p.get('pattern') == os.environ['RULE'] for p in rules):
    rules.append({'pattern': os.environ['RULE'], 'action': 'allow'})
d['permissions'] = rules
d['id'] = os.environ['TYPE']
print(json.dumps(d))")

code=$(curl -sS -o /tmp/grant-authoring-type.json -w '%{http_code}' -X PUT -H "$AUTH" -H 'Content-Type: application/json' -d "$body" "$API/$TYPE")
if [ "$code" != "200" ]; then
  echo "grant-mcp-authoring: permission save answered $code: $(head -c 240 /tmp/grant-authoring-type.json)" >&2
  exit 1
fi
echo "grant-mcp-authoring: $TYPE now allows $RULE"
SH
