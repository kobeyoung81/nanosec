#!/usr/bin/env bash
# Removes the instances an earlier e2e run left behind, and nothing else.
#
#   scripts/bu/cleanup-legacy.sh              # dry run: print what would go
#   scripts/bu/cleanup-legacy.sh --apply      # delete them
#
# Only instances of one business unit are touched (default product_line_a, the
# unit the product acceptance starts). The unit row, its versions, its bindings
# and its import draft stay: the next acceptance run needs them.
set -uo pipefail

BU="${BU_ID:-product_line_a}"
MODE="--dry-run"
for a in "$@"; do
  case "$a" in
    --apply) MODE="--apply" ;;
    --dry-run) MODE="--dry-run" ;;
    *) echo "usage: $0 [--dry-run|--apply]" >&2; exit 2 ;;
  esac
done

HOST="${DEV_HOST:-devserver.zwm.home}"
NB="${NB_CONTAINER:-dev-nanosec-nanobusiness-1}"
MONGO="${MONGO_CONTAINER:-nanosec-mongo-1}"

read -r -d '' JS <<JS_EOF
const bu = '$BU'
const mode = '$MODE'
const wfs = db.bu_workflows.find({ bu_id: bu }, { _id: 1 }).toArray().map((d) => d._id)
const colls = ['bu_tasks', 'bu_assets', 'bu_asset_revisions', 'bu_events']
const counts = { bu_workflows: wfs.length }
for (const n of colls) counts[n] = db.getCollection(n).countDocuments({ workflow_id: { \$in: wfs } })
print('scope bu=' + bu + ' mode=' + mode)
print('counts ' + JSON.stringify(counts))
if (mode === '--apply') {
  for (const n of colls) {
    const r = db.getCollection(n).deleteMany({ workflow_id: { \$in: wfs } })
    print('deleted ' + n + ' ' + r.deletedCount)
  }
  const r = db.bu_workflows.deleteMany({ _id: { \$in: wfs } })
  print('deleted bu_workflows ' + r.deletedCount)
  print('remaining instances ' + db.bu_workflows.countDocuments({ bu_id: bu }))
}
JS_EOF

/usr/bin/ssh -o BatchMode=yes "$HOST" "URI=\$(docker inspect $NB --format '{{range .Config.Env}}{{println .}}{{end}}' | sed -n 's/^NANOSEC_BUSINESS_MONGO_URI=//p')
docker exec -i -e URI=\"\$URI\" $MONGO sh -c 'mongosh \"\$URI\" --quiet --file /dev/stdin' <<'JS'
$JS
JS"
