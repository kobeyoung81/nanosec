#!/usr/bin/env bash
# Runs every BusinessUnit acceptance script in order, one at a time.
#
#   scripts/bu/verify-all.sh
#
# Serial on purpose: two browser scripts at once fight over the same account's
# data, and two front-end builds at once fight over the container's memory. Each
# script prints PASS/FAIL with the first failing assertion; the last line is the
# verdict.
set -uo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
WS="$(cd "$HERE/../../../.." && pwd)"
PW="$WS/playwright"
CHECK="$WS/refs/bu/check-all.sh"
BU="$HERE"

passed=0
failed=0
declare -a FAILED

run() { # name, command...
  local name="$1"; shift
  printf '== %s\n' "$name"
  if "$@" >"/tmp/bu-verify-$name.log" 2>&1; then
    echo "PASS $name"
    passed=$((passed + 1))
    return 0
  fi
  echo "FAIL $name"
  tail -6 "/tmp/bu-verify-$name.log" | sed 's/^/    /'
  failed=$((failed + 1))
  FAILED+=("$name")
  return 1
}

# A deploy that just finished can still answer HTML for a few seconds; every
# script would then die parsing the login response. Wait for the API to speak
# JSON before starting the queue.
wait_api() {
  local base="${BU_BASE:-https://devnanosec.kobeyoung81.cn}" i ct auth biz
  for i in $(seq 1 40); do
    auth=$(curl -s -o /dev/null -w '%{content_type}' -X POST -H 'Content-Type: application/json' \
      -d '{}' "$base/api/v1/auth/token" 2>/dev/null)
    # The BU routes are proxied to nanobusiness, which restarts on its own clock;
    # a JSON 401 from them is the only proof the whole path is up.
    biz=$(curl -s -o /dev/null -w '%{content_type}' "$base/api/v1/bu/business-units" 2>/dev/null)
    # The browser checks open /login through nanoportal, so that container has to
    # be up as well; its healthz is the cheapest proof.
    portal=$(curl -s -o /dev/null -w '%{http_code}' "$base/healthz" 2>/dev/null)
    ct="$auth $biz"
    case "$ct" in
      application/json*" "application/json*)
        if [ "$portal" = "200" ]; then echo "api ready ($i)"; return 0; fi ;;
    esac
    sleep 3
  done
  echo "api did not answer JSON within 120s"
  return 1
}

# The runner's own red check: two synthetic steps, one that passes and one that
# fails, so the verdict logic can be proven without breaking a real script.
#   VERIFY_ALL_SELFTEST=1 bash scripts/bu/verify-all.sh   # must exit non-zero
if [ "${VERIFY_ALL_SELFTEST:-}" = "1" ]; then
  run selftest-ok true
  run selftest-fail bash -c 'exit 1'
  echo
  echo "passed=$passed failed=$failed"
  echo "SELFTEST: expected failure path exercised"
  exit 1
fi

# The API gate runs first: during a deploy nanobusiness is briefly down, and the
# environment check would then report mongo/mcp unreachable for the wrong reason.
wait_api || exit 1
run env "$BU/dev-env-check.sh"
run lab node "$PW/verify-bu-lab.mjs"
run approval node "$PW/verify-bu-approval.mjs"
run run-controls node "$PW/verify-bu-run-controls.mjs"
run online node "$PW/verify-bu-online.mjs"
run api node "$PW/verify-bu-api.mjs"
run content node "$PW/verify-bu-content.mjs"
run lifecycle node "$PW/verify-bu-lifecycle.mjs"
run i18n node "$PW/verify-bu-i18n.mjs"
run software node "$PW/verify-bu-software.mjs"
run import-bindings node "$PW/verify-bu-import-bindings.mjs"
run draft-publish node "$PW/verify-bu-draft-publish.mjs"
run css node "$PW/verify-bu-css-shipped.mjs"
run console-layout node "$PW/verify-bu-console-layout.mjs"
run task-panel node "$PW/verify-bu-task-panel.mjs"
run spec-unit node "$PW/verify-bu-spec-unit.mjs"
run spec-ui node "$PW/verify-bu-spec-ui.mjs"
run asset-binding node "$PW/verify-bu-asset-binding.mjs"
run unit-naming node "$PW/verify-bu-unit-naming.mjs"
run flow-split node "$PW/verify-bu-flow-split.mjs"
run mcp-authoring node "$PW/verify-bu-mcp-authoring.mjs"
run full bash "$CHECK" --full
run product bash "$CHECK" --product

echo
echo "passed=$passed failed=$failed"
if [ "$failed" -eq 0 ]; then
  echo "ALL PASS"
  exit 0
fi
echo "FAILED: ${FAILED[*]}"
exit 1
