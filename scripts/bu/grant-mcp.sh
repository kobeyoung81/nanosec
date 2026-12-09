#!/usr/bin/env bash
# Lets every agent type call the BusinessUnit execution tools.
#
#   scripts/bu/grant-mcp.sh            # apply
#   scripts/bu/grant-mcp.sh --dry-run  # print what would change
#
# The rule is matched against the name the model sees, and that name carries the
# catalogue id, not its short name: mcp:bu becomes mcp__mcp_bu__, so the pattern is
# mcp__mcp_bu__*. (The old mcp__bu__* never matched anything and is removed by this
# script.) Only an allow rule is written; the business rules — binding, seat kind,
# human review — still decide each call.
set -uo pipefail

HOST="${DEV_HOST:-devserver.zwm.home}"
PORT="${ADMIN_PORT:-14504}"
BUS="${BUS_CONTAINER:-dev-nanosec-nanobus-1}"
MODE="apply"
[ "${1:-}" = "--dry-run" ] && MODE="dry-run"

/usr/bin/ssh -o BatchMode=yes "$HOST" "BUS='$BUS' PORT='$PORT' MODE='$MODE' bash -s" <<'SH'
set -uo pipefail
TOKEN=$(docker exec "$BUS" printenv NANOSEC_BUS_INTERNAL_TOKEN | tr -d '\r\n')
[ -n "$TOKEN" ] || { echo "grant-mcp: no internal token" >&2; exit 1; }
API="http://127.0.0.1:${PORT}/api/v1/agent-types"
AUTH="Authorization: Bearer ${TOKEN}"
NEW="mcp__mcp_bu__*"
OLD="mcp__bu__*"

changed=0
skipped=0
while IFS= read -r row; do
  id=$(printf '%s' "$row" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
  state=$(printf '%s' "$row" | python3 -c "
import json,sys
d=json.load(sys.stdin)
rules=d.get('permissions') or []
new=sum(1 for p in rules if p.get('pattern')=='$NEW')
old=sum(1 for p in rules if p.get('pattern')=='$OLD')
print('ok' if new and not old else 'todo')")
  if [ "$state" = "ok" ]; then
    echo "grant-mcp: $id already allows $NEW"
    continue
  fi
  changed=$((changed + 1))
  if [ "$MODE" = "dry-run" ]; then
    echo "grant-mcp: would add $NEW to $id and drop $OLD"
    continue
  fi
  body=$(printf '%s' "$row" | python3 -c "
import json,sys
d=json.load(sys.stdin)
rules=[p for p in (d.get('permissions') or []) if p.get('pattern')!='$OLD']
if not any(p.get('pattern')=='$NEW' for p in rules):
    rules.append({'pattern':'$NEW','action':'allow'})
d['permissions']=rules
print(json.dumps(d))")
  # A type whose stored rules fail the read-only validation (plan has agent_list:
  # deny today) refuses the save. That is a pre-existing quirk of the whole-object
  # endpoint, not something this script can fix; report it and keep going.
  if out=$(curl -sS -X PUT -H "$AUTH" -H 'Content-Type: application/json' -d "$body" "$API/$id"); then
    echo "grant-mcp: added $NEW to $id"
  else
    echo "grant-mcp: SKIP $id (save refused: $(printf '%s' "$out" | head -c 160))"
    skipped=$((skipped + 1))
  fi
done < <(curl -fsS -H "$AUTH" "$API" | python3 -c 'import json,sys; [print(json.dumps(t)) for t in json.load(sys.stdin).get("types") or []]')

echo "grant-mcp: $changed type(s) $([ "$MODE" = dry-run ] && echo 'to change' || echo 'changed'), $skipped skipped"
SH
