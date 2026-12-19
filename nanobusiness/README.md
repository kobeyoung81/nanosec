# nanobusiness

The business-unit module: definitions, versions, instances and the event ledger.
One `*.bu.json` describes a business domain (parameters, roles, assets, flows);
the engine advances it with a deterministic, replayable event loop.

This module is the ninth first-level service. It owns the `bu_` collection
prefix and serves:

- `/healthz`, `/metrics` — process health and the seven `business_*` families;
- `/api/v1/bu/…` — 65 routes (`Routes()`) plus 2 SSE endpoints (`Streams()`): import, publish,
  start, tasks, task assets, projections, stream, and the unit backlog (todos,
  members, batches);
- `/mcp` — 21 execution tools for agents (`mcp__bu__task_get`, …), plus 14 authoring

- task states: `pending` → `ready` → `assigned` → `in_progress` → `completed`; an
  `assigned` task nobody acknowledges within 5 minutes moves to `awaiting_human`,
  where a person may send it again (up to 5 times) or reassign it.

## Status

| Step | What | State |
|---|---|---|
| S3 | service skeleton: config, metrics, healthz, Dockerfile | done |
| S4 | `internal/spec`: schema, 8-field types + delivery, 17 checks, diff, `check`/`publish` | done |
| S5 | `internal/store`: documents, 23-collection migrations, CAS claim, event ledger | done |
| S6 | engine: event loop, seven decision points, join, leases, evaluators | done |
| S7 | assets, publish persistence, replay | done |
| S8 | API, MCP, SSE, dispatch | done |
| S9 | authoring surface: drafts, field-level edits, bindings, versions, diff | done |

Checks are S-1/S-2 (shape, intent presence), B-1..B-3 (container, references,
instance fields), W-1..W-6 (flow), C-1..C-5 (calls). Evaluators: `asset_exists`,
`asset_version_gt`, `approval_count`, `count_where`, `event_seen`,
`commitment_met`, `human_signoff`, `run_exit_code`.

The plan is `plans/bu-platform-execution-plan.md` in this repository; the
acceptance gate is `workspace/refs/bu/check-all.sh` (24 conditions).

## Run

```sh
go build ./...
go test ./...

nanobusiness serve                                  # :8080
nanobusiness check  --fixture software-team         # 17 checks, exit 4 when blocked
nanobusiness publish --fixture join-all-revise      # refuses: W-3, exit 4
```

Environment: `NANOSEC_BUSINESS_ADDR`, `NANOSEC_BUSINESS_ENABLED`,
`NANOSEC_BUSINESS_TICK` (1s), `NANOSEC_BUSINESS_WORKERS` (8),
`NANOSEC_BUSINESS_ACK_LEASE` (5m), `NANOSEC_BUSINESS_WORK_LEASE` (15m silence
window; the runtime heartbeats at one third of it), `NANOSEC_BUSINESS_URL`
(`http://nanobusiness:8080`, the base in `report_url` for turn reports),
`NANOSEC_BUSINESS_MAX_SPEC` (4 MiB), `NANOSEC_BUSINESS_MONGO_URI`.

## Layout

```
cmd/nanobusiness      serve, check, publish, start, replay, migrate
internal/spec         JSON Schema (embedded), types, 17 checks, diff, fixtures
internal/store        14 collections, migrations, CAS claim, event ledger
internal/engine       (next) loop, decision points, evaluators, projections
internal/api          HTTP surface, authz, SSE
internal/mcp          JSON-RPC tools for agents
```

Design rules worth keeping: events are the only truth (append, then CAS, then
mark applied); `unknown` never counts as met; writes always produce a new
revision; a task with a `revise` inbound must use `join: any`.

### Deliveries are recorded, not judged

The engine records what each task wrote and who submitted it. It does not read a
report to decide whether the work is good: the review tasks do that, and the
graph already says which approvals an instance needs before it can reach `$end`.
A task completes when it submits and every output marked required has a
revision; an optional output may stay empty. The receipt window is
`NANOSEC_BUSINESS_ACK_LEASE` (default `5m`).

A task that was acknowledged but stops showing activity for
`NANOSEC_BUSINESS_WORK_LEASE` (default `15m`) moves to `awaiting_human` with
`awaiting_cause=silence_timeout` and `stalled=true`; the agent runtime keeps it
alive with turn heartbeats and reports turn start/end/failure to the internal
endpoint `POST /internal/v1/bu/turn-reports`. A failure (`awaiting_cause=turn_failed`)
hands the task to a person with the category in `turn_failure_category`.
`/healthz`, MCP `initialize` and `nanobusiness version` print one build id from
`internal/buildinfo`.
