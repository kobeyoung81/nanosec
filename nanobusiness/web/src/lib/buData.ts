// The mapping from the service's payloads to the rows the four faces draw.
//
// The panels were first built against fixtures; this module is the one place a
// response becomes a row, so a field rename is a single edit and every mapping
// has a unit test. Nothing here reads the network or the clock: `now` is passed
// in, which is what makes the relative text ("3 天") reproducible in a test.

import type { BuRow, InboxRow, RunRow } from './buFixtures'
import { isBuState } from './buStatus'

export type ApiBusinessUnit = {
  id: string
  name: string
  state: string
  state_reason?: string
  current_version: number
  version_id?: string
  spec_version?: string
  // Lineage: the definition this unit was created from and the version number
  // it follows. Both are absent on units created before the split.
  spec_id?: string
  spec_number?: number
  last_published_by?: string
  last_published_at?: string
  last_version_number?: number
  // Derived by the service for the library table: one row without a request per
  // unit. -1 means "no check report yet".
  check_pass?: number
  check_block?: number
  check_warn?: number
  check_total?: number
  tasks?: number
  transitions?: number
  instances?: number
  created_by?: string
  created_at?: string
  updated_at?: string
  deleted_at?: string
}

/** Locator is where an asset delivery lives; the platform stores no bytes. */
/** Locator is one address. The shape matches the service's: repository and
 *  artifact are nested objects, and media_type is the only representation
 *  field in the language. */
export type Locator = {
  type: 'inline' | 'uri' | 'repo' | 'artifact'
  text?: string
  uri?: string
  repo?: { url: string; ref?: string; path?: string }
  artifact?: { space: string; id?: string; seq?: number }
  media_type?: string
}

/** AssetView is one asset's latest revision on the instance. */
export type AssetBudget = {
  unit: 'bytes' | 'lines'
  limit_bytes?: number
  limit_lines?: number
  actual_bytes?: number
  actual_lines?: number
  over: boolean
  source: string
}

export type AssetView = {
  asset: string
  revision: number
  task?: string
  locator?: Locator
  budget?: AssetBudget
  at?: string
}

export type ApiRun = {
  id: string
  bu_id: string
  bu_name: string
  workflow_id: string
  state: string
  task?: string
  task_title?: string
  task_state?: string
  task_stalled?: boolean
  reason?: string
  reason_params?: Record<string, unknown>
  code: string
  done: number
  total: number
  blocked_since?: string
  last_activity_at?: string
  started_at: string
  ended_at?: string
  workflow_name?: string
}

export type ApiInboxTask = {
  task_id: string
  task_key: string
  title: string
  bu_id: string
  bu_name: string
  workflow_id: string
  state: string
  reason?: string
  reason_params?: Record<string, unknown>
  code: string
  action: string
  assignee?: string
  attempts: number
  lease_until?: string
  updated_at: string
}

export type ApiEvent = {
  id: string
  seq: number
  type: string
  node?: string
  cause?: string
  actor?: string
  at: string
}

export type ApiCheck = { id: string; level: string; ok: boolean; ids?: string[]; hint?: string }

export type ApiParameter = {
  id: string
  type?: string
  required?: boolean
  default?: unknown
  description?: string
  enum?: unknown[]
}

export type ApiAsset = {
  id: string
  name?: string
  scope?: string
  kind?: string
}

export type ApiSpec = {
  business_unit?: {
    id?: string
    name?: string
    version?: string
    description?: string
    parameters?: ApiParameter[]
    roles?: { id: string; name?: string; kind?: string }[]
    assets?: ApiAsset[]
    workflows?: {
      id: string
      name?: string
      parameters?: ApiParameter[]
      assets?: ApiAsset[]
      tasks?: {
        id: string
        title?: string
        grant?: string
        preset?: string
        intent?: string | { desired?: string }
        reads?: { asset: string; revision?: number }[]
        writes?: { asset: string; required?: boolean }[]
      }[]
      transitions?: { id?: string; on?: { type?: string; node?: string; outcome?: string }; activate?: string; from?: string; to?: string; condition?: string }[]
    }[]
  }
}

/** The four things a unit is made of, as the overview's content block shows them. */
export type ContentParameter = {
  id: string
  scope: string
  type: string
  required: boolean
  default?: unknown
  description?: string
}
export type ContentAsset = {
  id: string
  name: string
  scope: string
  kind?: string
  workflow: string
}
export type ContentWorkflow = {
  id: string
  name: string
  tasks: number
  transitions: number
  assets: number
}
export type ContentRole = {
  id: string
  name: string
  kind: 'human' | 'agent'
  referenced: boolean
}
export type BusinessUnitContent = {
  parameters: ContentParameter[]
  assets: ContentAsset[]
  workflows: ContentWorkflow[]
  roles: ContentRole[]
}

export type ApiExport = {
  business_unit: ApiBusinessUnit
  version?: { id: string; number: number; version?: string; spec?: ApiSpec }
  report?: { checks?: ApiCheck[]; summary?: { pass: number; block: number; warn: number } }
}

export type BlockReason = { code: string; text: string; params?: Record<string, unknown> }

export type ApiTaskDetail = {
  task: {
    id: string; workflow_id: string; task_key: string; state: string; attempts: number
    updated_at: string; lease_until?: string; assignee?: string; dispatch_attempts?: number
    stalled?: boolean
    last_activity_at?: string
    // One row per dispatch-to-delivery attempt; absent on tasks created before
    // rounds existed, which is why the panel prints "—" instead of a zero.
    rounds?: {
      round: number; rework?: boolean; started_at: string; caused_by?: string
      dispatched_at?: string; acked_at?: string; delivered_at?: string; outcome?: string
    }[]
    awaiting_cause?: string
    // Who sent a braked task to a person, and when. The brake does not append a
    // round, so the newest round's author is the previous bounce.
    awaiting_by?: string
    awaiting_at?: string
  }
  reason?: BlockReason
  ack_window_seconds?: number
  workflow: { id: string; bu_id: string; workflow_id: string; state: string; started_at: string }
  task_spec?: {
    id: string
    title?: string
    description?: string
    grant?: string
    preset?: string
    intent?: string | { desired?: string }
    reads?: { asset: string; revision?: number }[]
    writes?: { asset: string; required?: boolean }[]
    rework_limit?: number
  }
  asset_views?: AssetView[]
  next?: Record<string, string[]>
}

export type TaskView = {
  key: string
  title: string
  bu: string
  run: string
  round: number
  /** How many times a transition sent this task back, and the declared cap. */
  rework: { count: number; limit?: number; lastBy?: string; lastAt?: string }
  /** The two waits of the newest round; undefined means "no sample". */
  durations: { dispatchToAckSec?: number; ackToDeliverSec?: number }
  state: string
  taskId: string
  assignee?: string
  leaseUntil?: string
  stalled: boolean
  lastActivityAt?: string
  block?: BlockReason
  reads: { asset: string; state: string; note: string; revision?: number; latest?: number; locator?: Locator }[]
  writes: { asset: string; state: string; note: string; revision?: number; locator?: Locator; produced?: boolean; budget?: AssetBudget; required?: boolean }[]
  dispatchAttempts: number
  /** The deployment's receipt window, seconds; the server sends it with the
   *  detail so the hint never hard-codes five minutes again. */
  ackWindowSeconds: number
  description: string
  preset?: string
  agentView: string
}

export type TimelineRow = { actor: string; at: string; text: string; payload: string }
export type DefinitionTask = { key: string; title: string; role: string; output: string; state: string }
export type DefinitionTransition = { id: string; from: string; to: string; condition: string; gate: string }

/** The seventeen checks, in card order; the service sends the ids and outcome. */
export const CHECK_CATALOG: Record<string, { title: string; group: string }> = {
  'S-1': { title: 'schema 结构', group: '结构' },
  'B-1': { title: '流程 / 角色唯一', group: '容器' },
  'B-2': { title: '角色 / 资产解析', group: '容器' },
  'W-1': { title: '引用完整性', group: '流程' },
  'W-2': { title: '可达性', group: '流程' },
  'W-3': { title: 'join 可满足', group: '流程' },
  'W-4': { title: 'outcome 覆盖', group: '流程' },
  'W-5': { title: '读写一致', group: '流程' },
  'W-6': { title: '目标与闸门', group: '流程' },
  'C-1': { title: '调用目标存在', group: '调用' },
  'C-2': { title: '结果闭合', group: '调用' },
  'C-3': { title: '资产可见', group: '调用' },
  'C-4': { title: '递归', group: '调用' },
  'C-5': { title: '动态来源', group: '调用' },
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

function parseTime(iso: string | undefined): number | null {
  if (!iso) return null
  const ms = Date.parse(iso)
  return Number.isNaN(ms) ? null : ms
}

/** ageText is the "how long has this been stuck" cell. */
export function ageText(iso: string | undefined, now: Date): string {
  const ms = parseTime(iso)
  if (ms === null) return '—'
  const diff = now.getTime() - ms
  if (diff < 0) return '刚刚'
  if (diff < HOUR) return `${Math.max(1, Math.floor(diff / MINUTE))} 分`
  if (diff < DAY) return `${Math.floor(diff / HOUR)} 小时`
  return `${Math.floor(diff / DAY)} 天`
}

/** secondsSince is what the runs face sorts on (largest first). */
export function secondsSince(iso: string | undefined, now: Date): number {
  const ms = parseTime(iso)
  if (ms === null) return -1
  return Math.max(0, Math.floor((now.getTime() - ms) / 1000))
}

/** timeText is the absolute stamp: "11-28 16:44". */
export function timeText(iso: string | undefined, now: Date): string {
  const ms = parseTime(iso)
  if (ms === null) return '—'
  const d = new Date(ms)
  const sameDay = d.toDateString() === now.toDateString()
  const hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  if (sameDay) return `今天 ${hm}`
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${hm}`
}

/** toBuRow turns one list entry into a library row. Counts stay blank until a
 *  definition or a report is loaded: the list endpoint does not carry them, and
 *  a made-up "0/14" would read as a failing check. */
export function toBuRow(bu: ApiBusinessUnit, now: Date): BuRow {
  return {
    id: bu.id,
    name: bu.name || bu.id,
    // The definition's own semver is the design's 版本 column; the internal
    // version number is only a fallback for a unit with no published version.
    version: bu.spec_version || (bu.current_version > 0 ? `v${bu.current_version}` : '—'),
    specId: bu.spec_id,
    specNumber: bu.spec_number ?? 0,
    state: isBuState(bu.state) ? bu.state : 'draft',
    pass: bu.check_pass ?? -1,
    total: bu.check_total ?? 0,
    block: bu.check_block ?? 0,
    warn: bu.check_warn ?? 0,
    tasks: bu.tasks ?? -1,
    transitions: bu.transitions ?? -1,
    instances: bu.instances ?? -1,
    changedAt: timeText(bu.last_published_at ?? bu.updated_at, now),
    changedIso: bu.last_published_at ?? bu.updated_at,
    deletedAt: bu.deleted_at,
    changedBy: bu.last_published_by ? bu.last_published_by.replace(/^u:/, '').slice(0, 8) : '',
  }
}

export function toBuRows(list: ApiBusinessUnit[], now: Date): BuRow[] {
  return (list ?? []).map((bu) => toBuRow(bu, now))
}

/** toRunRow maps one instance. The blocked age is measured from blocked_since,
 *  falling back to the start time so a stuck instance never shows "—". */
export function toRunRow(run: ApiRun, now: Date): RunRow {
  const since = run.blocked_since ?? run.started_at
  const history = run.state === 'completed' || run.state === 'cancelled'
  return {
    id: run.id,
    flow: run.workflow_id,
    workflowName: run.workflow_name || '',
    task: run.task_title || run.task || '—',
    taskState: run.task_state,
    reason: run.reason || '',
    reasonParams: run.reason_params,
    code: run.code || run.state,
    state: run.state,
    age: history ? timeText(run.ended_at ?? run.started_at, now) : ageText(since, now),
    blockedSince: history ? -1 : secondsSince(since, now),
    taskStalled: Boolean(run.task_stalled),
    lastActivityAt: run.last_activity_at,
    endedAt: run.ended_at,
    done: run.done,
    total: run.total,
  }
}

export function toRunRows(runs: ApiRun[], now: Date): RunRow[] {
  return (runs ?? []).map((r) => toRunRow(r, now)).sort((a, b) => b.blockedSince - a.blockedSince)
}

/** toInboxRow maps one task. The inbox only carries tasks still open, so a row
 *  that is not `ready` is blocked: actionable or not is the only split a reader
 *  acts on. */
export function toInboxRow(task: ApiInboxTask, now: Date): InboxRow {
  const ready = task.state === 'ready'
  return {
    key: task.task_key,
    title: task.title || task.task_key,
    bu: task.bu_name || task.bu_id,
    run: task.workflow_id,
    state: ready ? 'ready' : 'blocked',
    reason: task.reason || '',
    reasonParams: task.reason_params,
    due: task.lease_until ? `租约至 ${timeText(task.lease_until, now)}` : '—',
    action: ready ? '领取' : task.action === 'continue' ? '继续' : '去补资产',
    taskId: task.task_id,
    runId: task.workflow_id,
    assignee: task.assignee,
    code: task.code,
  }
}

export function toInboxRows(tasks: ApiInboxTask[], now: Date): InboxRow[] {
  return (tasks ?? []).map((t) => toInboxRow(t, now))
}

/** brakeAttribution answers who sent the task back last, and when. A task waiting
 *  for a person because of the rework cap carries its own author; without that
 *  the newest round's author is the previous bounce (a braked bounce appends no
 *  round, so "last round is rework" is true and the fallback never fires). */
function brakeAttribution(
  task: ApiTaskDetail['task'],
  last: { rework?: boolean; caused_by?: string; started_at?: string } | undefined,
): { lastBy?: string; lastAt?: string } {
  if (task.awaiting_cause === 'rework_limit') {
    return { lastBy: task.awaiting_by, lastAt: task.awaiting_at }
  }
  return last?.rework
    ? { lastBy: last?.caused_by, lastAt: last?.started_at }
    : { lastBy: undefined, lastAt: undefined }
}

/** toTaskView maps the task detail. A read counts as satisfied when the engine
 *  already has a revision for it; the detail endpoint does not say which, so the
 *  note says what the task declares instead of claiming a state. */
export function toTaskView(detail: ApiTaskDetail): TaskView {
  const s = detail.task_spec
  const views = new Map((detail.asset_views ?? []).map((v) => [v.asset, v]))
  const reads = (s?.reads ?? []).map((r) => {
    const v = views.get(r.asset)
    const required = r.revision ?? 0
    return {
      asset: r.asset,
      state: v && v.revision >= required ? 'ready' : v ? 'stale' : 'missing',
      note: required > 0 ? `要求 ≥ 第 ${required} 版` : '按声明的 locator 取',
      revision: required,
      latest: v?.revision,
      locator: v?.locator,
    }
  })
  const writes = (s?.writes ?? []).map((w) => {
    const v = views.get(w.asset)
    const required = w.required !== false
    return {
      asset: w.asset,
      state: v ? 'filled' : 'empty',
      note: v ? `第 ${v.revision} 版` : (required ? '必交' : '可选'),
      revision: v?.revision,
      locator: v?.locator,
      budget: v?.budget,
      produced: Boolean(v && v.task === detail.task.id),
      required,
    }
  })
  const rounds = detail.task.rounds ?? []
  const last = rounds[rounds.length - 1]
  const seconds = (from?: string, to?: string): number | undefined => {
    if (!from || !to) return undefined
    const d = (new Date(to).getTime() - new Date(from).getTime()) / 1000
    return Number.isFinite(d) && d >= 0 ? d : undefined
  }
  return {
    key: detail.task.task_key,
    title: s?.title || detail.task.task_key,
    bu: detail.workflow.bu_id,
    run: detail.workflow.id,
    // Round 1 is the first implementation; a task with no rounds (created before
    // the field existed) is round 1 with an unknown rework count.
    round: rounds.length || 1,
    rework: {
      count: Math.max(rounds.length - 1, 0),
      limit: s?.rework_limit,
      // A brake appends no round, so "the newest round is a rework round" stays
      // true when the cap trips and the fallback would never run. The brake's
      // own author wins while the task waits for a person because of it.
      ...brakeAttribution(detail.task, last),
    },
    durations: {
      dispatchToAckSec: seconds(last?.dispatched_at, last?.acked_at),
      ackToDeliverSec: seconds(last?.acked_at, last?.delivered_at),
    },
    state: detail.task.state,
    taskId: detail.task.id,
    dispatchAttempts: detail.task.dispatch_attempts ?? 0,
    ackWindowSeconds: detail.ack_window_seconds ?? 300,
    assignee: detail.task.assignee,
    leaseUntil: detail.task.lease_until,
    stalled: Boolean(detail.task.stalled),
    lastActivityAt: detail.task.last_activity_at,
    block: detail.reason,
    reads,
    writes,
    description: s?.description || '',
    preset: s?.preset || '',
    agentView: [
      `Agent 视角：可读 ${reads.map((r) => r.asset).join(' / ') || '—'}`,
      `可写 ${writes.map((w) => w.asset).join(' / ') || '—'}`,
      s?.grant ? `执行者 ${s.grant}` : '',
    ]
      .filter(Boolean)
      .join('；'),
  }
}

/** toTimelineRows maps the ledger. `actor` is the engine or the principal that
 *  caused the event; the payload is the cause plus the node it touched. */
export function toTimelineRows(events: ApiEvent[], now: Date): TimelineRow[] {
  return (events ?? []).map((e) => ({
    actor: e.actor === 'engine' || !e.actor ? '引擎' : e.actor,
    at: timeText(e.at, now),
    text: e.node ? `${e.type} ${e.node}` : e.type,
    payload: e.cause ? `cause: ${e.cause}` : `#${e.seq}`,
  }))
}

/** toContent is the unit's four categories, read from the published spec. */
export function toContent(spec: ApiSpec | undefined): BusinessUnitContent {
  const unit = spec?.business_unit
  const workflows = unit?.workflows ?? []
  const referenced = new Set<string>()
  for (const wf of workflows) {
    for (const task of wf.tasks ?? []) {
      const role = (task.grant ?? '').replace(/^role:/, '')
      if (role) referenced.add(role)
    }
  }

  const parameters: ContentParameter[] = []
  for (const p of unit?.parameters ?? []) {
    parameters.push({ ...p, scope: 'unit', type: p.type ?? 'string', required: Boolean(p.required) })
  }
  for (const wf of workflows) {
    for (const p of wf.parameters ?? []) {
      parameters.push({ ...p, scope: wf.name || wf.id, type: p.type ?? 'string', required: Boolean(p.required) })
    }
  }

  // An asset can be declared once and used by several workflows; the list shows
  // the first declaration, while each workflow's count is its own declaration.
  const assets: ContentAsset[] = []
  const seen = new Set<string>()
  const pushAsset = (a: ApiAsset, scope: string, workflow: string) => {
    if (seen.has(a.id)) return
    seen.add(a.id)
    assets.push({
      id: a.id,
      name: a.name || a.id,
      scope,
        kind: a.kind,
      workflow,
    })
  }
  for (const a of unit?.assets ?? []) pushAsset(a, 'unit', '')
  for (const wf of workflows) {
    for (const a of wf.assets ?? []) pushAsset(a, wf.name || wf.id, wf.id)
  }

  const roles: ContentRole[] = (unit?.roles ?? []).map((r) => ({
    id: r.id,
    name: r.name || r.id,
    kind: r.kind === 'agent' ? 'agent' : 'human',
    referenced: referenced.has(r.id),
  }))

  return {
    parameters,
    assets,
    roles,
    workflows: workflows.map((wf) => ({
      id: wf.id,
      name: wf.name || wf.id,
      tasks: (wf.tasks ?? []).length,
      transitions: (wf.transitions ?? []).length,
      assets: (wf.assets ?? []).length,
    })),
  }
}

/** toDefinition flattens the published spec into the two tables the tab shows.
 *  Tasks of every workflow are kept; the key column carries the workflow when
 *  the container has more than one. */
export function toDefinition(spec: ApiSpec | undefined): {
  tasks: DefinitionTask[]
  transitions: DefinitionTransition[]
} {
  const roleNames: Record<string, string> = {}
  for (const r of spec?.business_unit?.roles ?? []) {
    if (r.id) roleNames[r.id] = r.name || r.id
  }
  const workflows = spec?.business_unit?.workflows ?? []
  const many = workflows.length > 1
  const tasks: DefinitionTask[] = []
  const transitions: DefinitionTransition[] = []
  for (const wf of workflows) {
    for (const t of wf.tasks ?? []) {
      tasks.push({
        key: many ? `${wf.id}/${t.id}` : t.id,
        title: t.title || t.id,
        role: roleNames[(t.grant ?? '').replace(/^role:/, '')] || (t.grant ?? '').replace(/^role:/, '') || '—',
        output: (t.writes ?? []).map((w) => w.asset).join(', ') || '—',
        state: t.preset || '—',
      })
    }
    for (const [i, tr] of (wf.transitions ?? []).entries()) {
      const to = tr.activate ?? tr.to ?? '$end'
      const prefixed = (key: string) => (many ? `${wf.id}/${key}` : key)
      transitions.push({
        id: `${wf.id}-t${i + 1}`,
        from: prefixed((tr as { from?: string }).from ?? tr.on?.node ?? '—'),
        to: to === '$end' ? '$end' : prefixed(to),
        condition: tr.on?.outcome ? `outcome = ${tr.on.outcome}` : '提交即触发',
        gate: '',
      })
    }
  }
  return { tasks, transitions }
}

/** toCheckRows turns the service's report into the seventeen rows. A check the
 *  report does not mention is left out rather than invented. */
export function toCheckRows(checks: ApiCheck[] | undefined): {
  rows: { id: string; title: string; group: string; level: 'pass' | 'block' | 'warn'; detail: string; hint?: string }[]
} {
  const rows = (checks ?? []).map((c) => {
    const label = CHECK_CATALOG[c.id] ?? { title: c.id, group: '其它' }
    const level: 'pass' | 'block' | 'warn' = c.ok ? 'pass' : c.level === 'warn' ? 'warn' : 'block'
    return {
      id: c.id,
      title: label.title,
      group: label.group,
      level,
      detail: c.ok ? '通过' : (c.ids ?? []).join('、') || c.hint || '未通过',
      ...(c.ok ? {} : { hint: c.hint }),
    }
  })
  return { rows }
}

/** CheckTally is the import wizard's read of a report: counts by RESULT, not by
 *  the check's configured level. A block-level check that passed is not a
 *  blocker, and only a failing one may disable publishing. */
export type CheckTally = {
  passed: number
  blocked: number
  warned: number
  total: number
  blockers: { id: string; text: string }[]
}

export function checkTally(checks: ApiCheck[] | undefined): CheckTally {
  const { rows } = toCheckRows(checks)
  const blockers = rows
    .filter((r) => r.level === 'block')
    .map((r) => ({
      id: r.id,
      // The ids a check names are what the operator has to fix; the hint is the
      // rule behind it. Keep both, the concrete one first.
      text: r.hint && r.hint !== r.detail ? `${r.detail}（${r.hint}）` : r.detail,
    }))
  return {
    passed: rows.filter((r) => r.level === 'pass').length,
    blocked: blockers.length,
    warned: rows.filter((r) => r.level === 'warn').length,
    total: rows.length,
    blockers,
  }
}
