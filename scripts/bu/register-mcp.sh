#!/usr/bin/env bash
# Registers (or refreshes) all three BusinessUnit MCP servers in the platform catalog.
#
#   scripts/bu/register-mcp.sh
#
# mcp:bu is the execution surface and stays on by default. mcp:bu-authoring is the
# editing surface, and mcp:bu-actions is the human-action surface; both stay OFF
# until an agent type is granted them (scripts/bu/grant-mcp-authoring.sh,
# scripts/bu/grant-mcp-actions.sh). Safe to re-run: an existing entry is updated
# in place, a missing one created, and every entry is probed at the end.
set -uo pipefail

HOST="${DEV_HOST:-devserver.zwm.home}"
PORT="${ADMIN_PORT:-14504}"
BUS="${BUS_CONTAINER:-dev-nanosec-nanobus-1}"

/usr/bin/ssh -o BatchMode=yes "$HOST" "BUS='$BUS' PORT='$PORT' bash -s" <<'SH'
set -uo pipefail
TOKEN=$(docker exec "$BUS" printenv NANOSEC_BUS_INTERNAL_TOKEN | tr -d '\r\n')
[ -n "$TOKEN" ] || { echo "register-mcp: no internal token in $BUS" >&2; exit 1; }
API="http://127.0.0.1:${PORT}/api/v1/capabilities/mcp"
AUTH="Authorization: Bearer ${TOKEN}"

# id | name | description | url | default_enabled
ENTRIES=(
  "mcp:bu|bu|BusinessUnit 执行面：业务单元、流程实例、任务与资产|http://nanobusiness:8080/mcp|True"
  "mcp:bu-authoring|bu-authoring|BusinessUnit 编辑面：读定义、改草稿、校验、激活、绑定与发布|http://nanobusiness:8080/mcp/authoring|False"
  "mcp:bu-actions|bu-actions|BusinessUnit 人的动作面：待办关闭/重开/分诊/决定/建批启动、任务重派/改派/放宽/解锁/叫停、实例升级|http://nanobusiness:8080/mcp/actions|False"
)

register() {
  local id=$1 name=$2 desc=$3 url=$4 def=$5
  local body
  body=$(python3 - "$TOKEN" "$id" "$name" "$desc" "$url" "$def" <<'PY'
import json, sys
token, ident, name, desc, url, default = sys.argv[1:7]
print(json.dumps({
    "id": ident, "name": name, "description": desc,
    "transport": "http", "url": url,
    "default_enabled": default == "True",
    "headers": {"Authorization": "Bearer " + token},
}, ensure_ascii=False))
PY
)
  if curl -fsS -H "$AUTH" "$API" | python3 -c 'import json,sys; d=json.load(sys.stdin); sys.exit(0 if any(s.get("id")=="'"$id"'" for s in d.get("servers") or []) else 1)'; then
    echo "register-mcp: updating $id"
    curl -fsS -X PUT -H "$AUTH" -H 'Content-Type: application/json' -d "$body" "$API/$id" || return 1
  else
    echo "register-mcp: creating $id"
    curl -fsS -X POST -H "$AUTH" -H 'Content-Type: application/json' -d "$body" "$API" || return 1
  fi
  echo
  echo "register-mcp: probing $id"
  curl -fsS -X POST -H "$AUTH" -H 'Content-Type: application/json' -d "{\"id\":\"$id\"}" "$API/test" || return 1
  echo
}

for entry in "${ENTRIES[@]}"; do
  IFS='|' read -r id name desc url def <<< "$entry"
  register "$id" "$name" "$desc" "$url" "$def" || { echo "register-mcp: $id failed" >&2; exit 1; }
done
SH
