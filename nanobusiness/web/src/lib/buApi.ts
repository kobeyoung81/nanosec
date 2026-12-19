// The data client for the four faces.
//
// Every panel reads through this module, so there is one place that knows the
// route names, the error codes and the difference between the fixture the visual
// spec was drawn against and the live service. The fixtures answer only when the
// URL carries `?buFixtures=1`; without it every call is a real request, which is
// what keeps a passing visual check from hiding an unwired panel.

import { authorizedFetch } from './fetch'
import { withTaskKeys, type RawInstanceTask } from './instanceTasks'
import {
  verdictField, verdictFor, verdictRows, verdictTargets, type AssetAccess, type Verdict,
} from './assetVerdict'
import { digestFor, digestTargets, type Digest } from './assetDigest'
import {
  ASSET_BODIES,
  BU_ROWS,
  CHECK_ROWS,
  DEFINITION_TASKS,
  DEFINITION_TRANSITIONS,
  INBOX_ROWS,
  RUN_ROWS,
  TASK_DETAIL,
  TIMELINE,
} from './buFixtures'
import type { BuRow, CheckRow, InboxRow, RunRow } from './buFixtures'
import type { ParamDecl } from './buParams'
import { bucketOf, type PanelFilter, type RunCounts } from './panelTasks'
import {
  toBuRows,
  toCheckRows,
  toContent,
  toDefinition,
  toInboxRows,
  toRunRows,
  toTaskView,
  toTimelineRows,
  type ApiBusinessUnit,
  type ApiCheck,
  type ApiEvent,
  type ApiExport,
  type ApiInboxTask,
  type ApiRun,
  type ApiTaskDetail,
  type ApiSpec,
  type BusinessUnitContent,
  type DefinitionTask,
  type DefinitionTransition,
  type Locator,
  type TaskView,
  type TimelineRow,
} from './buData'

export const BU_API_BASE = '/api/v1/bu'

/** BuApiError carries the service's settled code so a panel can say what failed. */
export class BuApiError extends Error {
  code: string
  status: number

  constructor(code: string, status: number, message: string) {
    super(message)
    this.name = 'BuApiError'
    this.code = code
    this.status = status
  }
}

/** emptyRequested is ?buEmpty=1: the list answers empty, everything else real. */
export function emptyRequested(): boolean {
  if (typeof window === 'undefined') {
    return false
  }
  try {
    return new URLSearchParams(window.location.search).get('buEmpty') === '1'
  } catch {
    return false
  }
}

/** fixturesEnabled answers per call: a test may change the URL in place. */
export function fixturesEnabled(): boolean {
  if (typeof window === 'undefined') {
    return false
  }
  try {
    return new URLSearchParams(window.location.search).get('buFixtures') === '1'
  } catch {
    return false
  }
}

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await authorizedFetch(BU_API_BASE + path, init)
  const text = await res.text()
  let body: unknown = null
  if (text) {
    try {
      body = JSON.parse(text)
    } catch {
      body = null
    }
  }
  if (!res.ok) {
    const payload = body as { code?: string; error?: string } | null
    const code = payload?.code || payload?.error || `http_${res.status}`
    throw new BuApiError(String(code), res.status, payload?.error || payload?.code || `HTTP ${res.status}`)
  }
  return body as T
}

/**
 * readTaskAsset is the one read behind both the single call and the loop. In
 * fixture mode it answers a produced revision instead of a network call, the
 * same way task() does: a visual check must not turn an unwired panel green,
 * but it also must not hide the badge behind a 401.
 */
async function readTaskAsset(taskId: string, asset: string): Promise<AssetAccess> {
  if (fixturesEnabled()) {
    const body = ASSET_BODIES[asset]
    if (body) return { asset, ...body }
    return {
      asset, revision: 2, media_type: 'application/json',
      access: { kind: 'text', text: '{"exit_code":0}' },
    }
  }
  return call<AssetAccess>(`/tasks/${encodeURIComponent(taskId)}/assets/${encodeURIComponent(asset)}`)
}

/**
 * readAssetSettled is the read both the summary and the verdict use. It only
 * settles the promise into a value: what a failure means, and under which label
 * it is worth a warning, differs by caller.
 */
async function readAssetSettled(
  taskId: string, asset: string,
): Promise<{ ok: true; body: AssetAccess } | { ok: false; err: unknown }> {
  try {
    return { ok: true, body: await readTaskAsset(taskId, asset) }
  } catch (err) {
    return { ok: false, err }
  }
}

function isNotFound(err: unknown): boolean {
  return err instanceof BuApiError && err.status === 404
}

function fixtureOnly(): never {
  throw new BuApiError('fixtures', 0, 'fixture mode answers reads only')
}

export type LibraryData = { rows: BuRow[]; checks: CheckRow[] }
export type RunsData = {
  rows: RunRow[]
  total: number
  counts: RunCounts
}
export type InstanceTask = {
  id: string
  key: string
  state: string
  stalled?: boolean
  outcome?: string
  assignee?: string
  updated_at: string
  last_activity_at?: string
}
export type InstanceData = {
  workflow: { id: string; bu_id: string; workflow_id: string; state: string; started_at: string; ended_at?: string }
  version?: { id?: string; spec?: { tasks?: { id: string; title?: string }[] } }
  tasks: InstanceTask[]
}
export type InboxData = { rows: InboxRow[] }
export type TaskData = TaskView
export type TaskAssetViews = {
  digests: Record<string, Digest>
  verdicts: Record<string, Verdict>
}
export type Stats = {
  tasks_total: number
  tasks_ready: number
  tasks_in_progress: number
  tasks_pending: number
  tasks_assigned: number
  tasks_awaiting_human: number
  tasks_overdue: number
  tasks_completed_7d: number
  instances_running: number
  instances_blocked: number
  longest_blocked_seconds: number
  /** Rework rounds that started in the last seven days. */
  tasks_reworked_7d: number
  /** Absent means "no sample": the panel prints an em dash, never 0 秒. */
  dispatch_to_ack_avg_seconds?: number
  dispatch_to_ack_samples: number
  ack_to_deliver_avg_seconds?: number
  ack_to_deliver_samples: number
}
export type TaskPage = { rows: ApiTaskRow[]; total: number }
export type TimelineData = { rows: TimelineRow[] }
export type DefinitionData = { tasks: DefinitionTask[]; transitions: DefinitionTransition[]; checks: CheckRow[]; content: BusinessUnitContent; spec?: ApiSpec }

export type ApiDefinitionRow = {
  bu_id: string
  bu_name: string
  workflow_id: string
  name: string
  number: number
  tasks: number
  transitions: number
  published_at: string
  published_by: string
}

export type ApiTaskRow = {
  task_id: string
  key: string
  title?: string
  bu_id: string
  bu_name: string
  workflow_id: string
  workflow_name: string
  role?: string
  state: string
  stalled?: boolean
  assignee?: string
  attempts: number
  updated_at: string
  last_activity_at?: string
  lease_until?: string
  breached_at?: string
}

export type DraftView = {
  draft_id: string
  bu_id: string
  step: string
  parameters?: Record<string, unknown>
  check?: { checks?: ApiCheck[]; summary?: { pass: number; block: number; warn: number } }
  spec?: {
    business_unit?: {
      id?: string
      name?: string
      version?: string
      description?: string
      parameters?: { id: string; type: string; required: boolean; default?: unknown; description?: string; enum?: unknown[] }[]
      roles?: { id: string; name: string; kind: string }[]
      assets?: { id: string; name: string; format?: string; locator?: { type?: string } }[]
      workflows?: { id: string; tasks?: { id: string; title?: string }[] }[]
    }
  }
}

/** AssetBinding is one asset's addresses for one unit. */
export type AssetBinding = {
  asset: string
  read?: Locator
  write?: Locator
  connection?: string
}

export type ImportResult = {
  draft_id: string
  bu_id: string
  unit_id?: string
  spec_id?: string
  spec_number?: number
  report_id: string
  checksum?: string
  duplicated?: boolean
  check?: { checks?: ApiCheck[]; summary?: { pass: number; block: number; warn: number } }
  error?: string
}

/** One definition version, without the bytes. */
export type SpecVersionBrief = {
  id: string
  spec_id: string
  number: number
  version: string
  name: string
  checksum: string
  report_id: string
  created_by?: string
  created_at: string
}

/** One unit created from a definition. */
export type SpecUnit = { id: string; name: string; state: string; spec_number: number }

/** One row of the definition library. */
export type SpecRow = {
  id: string
  name: string
  latest: number
  versions: number
  unit_count: number
  version?: string
  units?: SpecUnit[]
  latest_version?: SpecVersionBrief
  updated_at: string
}

export type TrialRow = { workflow: string; tasks: number; completed: number; ended: boolean; ok: boolean; error?: string }

export type TemplateCard = {
  id: string
  name: string
  pattern: string
  steps: number
  maturity: string
  summary: string
  participants: string[]
}

export type VersionRow = { id: string; number: number; version: string; checksum: string; published_by?: string; created_at?: string }

export type DiffView = {
  from: number
  to: number
  diff: { added: string[]; removed: string[]; changed: { kind: string; id: string; fields: string }[] }
  running_instances: number
  note?: string
}

export type InstallResult = { bu_id: string; draft_id: string; agent_id?: string; check?: { summary?: { pass: number; block: number; warn: number } } }

/** TaskAction is what an ack or a submit answers: the task and its reason. */
export type StartRunResult = {
  workflow?: { id: string; state: string; retry_of?: string }
  tasks?: unknown[]
  reused?: boolean
}

export type RunWorkflow = {
  id: string
  name: string
  tasks: number
  published: boolean
  number?: number
  /** Inputs this workflow needs from the run itself (it reads them, no task writes them). */
  run_inputs?: string[]
}

export type RunOptions = {
  parameters: ParamDecl[]
  workflows: RunWorkflow[]
}

export type PublishedRow = { id: string; tasks: number; published: boolean; number?: number; checksum?: string; run_inputs?: string[] }

export type ApprovalRow = { id: string; task_key?: string; approver: string; comment?: string; at: string }

/** TaskAction is what an ack or a submit answers: the task and its reason. */
export type TaskAction = {
  task?: { id: string; state: string; assignee?: string; lease_until?: string }
  reason?: { code: string; text: string; params?: Record<string, unknown> }
  next?: Record<string, string[]>
}

export const buApi = {
  async library(options: { scope?: 'live' | 'deleted' | 'all' } = {}): Promise<LibraryData> {
    if (fixturesEnabled()) {
      return { rows: BU_ROWS, checks: CHECK_ROWS }
    }
    // A test seam for the empty state: the account used for acceptance already
    // owns a unit, so the "no units yet" screen would otherwise never render.
    // Only the list is emptied; templates and install stay real, which is what
    // the empty-state acceptance has to exercise.
    if (emptyRequested()) {
      return { rows: [], checks: [] }
    }
    const scope = options.scope && options.scope !== 'live' ? `?scope=${options.scope}` : ''
    const body = await call<{ business_units?: ApiBusinessUnit[] }>(`/business-units${scope}`)
    return { rows: toBuRows(body?.business_units ?? [], new Date()), checks: [] }
  },

  async runs(options: { buId?: string; state?: PanelFilter; q?: string; limit?: number; skip?: number } = {}): Promise<RunsData> {
    if (fixturesEnabled()) {
      const rows = [...RUN_ROWS].sort((a, b) => b.blockedSince - a.blockedSince)
        .filter((r) => options.state == null || options.state === 'all' || bucketOf(r.state) === options.state)
      const counts: RunCounts = { running: 0, completed: 0, cancelled: 0 }
      for (const r of RUN_ROWS) counts[bucketOf(r.state)]++
      return { rows, total: rows.length, counts }
    }
    const query = new URLSearchParams()
    if (options.buId) query.set('bu_id', options.buId)
    if (options.state && options.state !== 'all') query.set('state', options.state)
    if (options.q) query.set('q', options.q)
    if (options.limit) query.set('limit', String(options.limit))
    if (options.skip) query.set('skip', String(options.skip))
    const suffix = query.toString() ? `?${query.toString()}` : ''
    const body = await call<{ runs?: ApiRun[]; total?: number; counts?: Partial<RunCounts> }>(`/runs${suffix}`)
    const rows = toRunRows(body?.runs ?? [], new Date())
    return {
      rows,
      total: body?.total ?? rows.length,
      counts: {
        running: body?.counts?.running ?? 0,
        completed: body?.counts?.completed ?? 0,
        cancelled: body?.counts?.cancelled ?? 0,
      },
    }
  },

  async runsFor(buId: string): Promise<RunsData> {
    return this.runs({ buId, state: 'all' })
  },

  async roles(buId: string): Promise<{ id: string; name: string; kind: string }[]> {
    if (fixturesEnabled()) return []
    const bundle = (await this.exportBundle(buId)) as {
      version?: { spec?: { business_unit?: { roles?: { id?: string; name?: string; kind?: string }[] } } }
    }
    return (bundle?.version?.spec?.business_unit?.roles ?? []).map((r) => ({
      id: r.id ?? '', name: r.name ?? r.id ?? '', kind: r.kind ?? 'human',
    }))
  },

  async definitions(): Promise<ApiDefinitionRow[]> {
    if (fixturesEnabled()) return []
    const body = await call<{ workflows?: ApiDefinitionRow[] }>('/workflows')
    return body?.workflows ?? []
  },

  async tasks(filter: {
    buId?: string; state?: string[]; assignee?: string; overdue?: boolean
    q?: string; limit?: number; skip?: number
  } = {}): Promise<TaskPage> {
    if (fixturesEnabled()) return { rows: [], total: 0 }
    const query = new URLSearchParams()
    if (filter.buId) query.set('bu_id', filter.buId)
    if (filter.state && filter.state.length > 0) query.set('state', filter.state.join(','))
    if (filter.assignee) query.set('assignee', filter.assignee)
    if (filter.overdue) query.set('overdue', '1')
    if (filter.q) query.set('q', filter.q)
    query.set('limit', String(filter.limit ?? 50))
    if (filter.skip) query.set('skip', String(filter.skip))
    const body = await call<{ tasks?: ApiTaskRow[]; total?: number }>(`/tasks?${query.toString()}`)
    return { rows: body?.tasks ?? [], total: body?.total ?? 0 }
  },

  async stats(buId?: string): Promise<Stats> {
    if (fixturesEnabled()) {
      return {
        tasks_total: 128, tasks_ready: 18, tasks_in_progress: 31, tasks_pending: 12,
        tasks_assigned: 4, tasks_awaiting_human: 2,
        tasks_overdue: 5, tasks_completed_7d: 41, instances_running: 3,
        instances_blocked: 2, longest_blocked_seconds: 4 * 3600,
        tasks_reworked_7d: 3, dispatch_to_ack_avg_seconds: 96, dispatch_to_ack_samples: 12,
        ack_to_deliver_avg_seconds: 5400, ack_to_deliver_samples: 10,
      }
    }
    return call<Stats>(`/stats${buId ? `?bu_id=${encodeURIComponent(buId)}` : ''}`)
  },

  async inbox(): Promise<InboxData> {
    if (fixturesEnabled()) {
      return { rows: INBOX_ROWS }
    }
    const body = await call<{ tasks?: ApiInboxTask[] }>('/inbox')
    return { rows: toInboxRows(body?.tasks ?? [], new Date()) }
  },

  async task(taskId: string): Promise<TaskData> {
    if (fixturesEnabled()) {
      return { ...TASK_DETAIL, taskId: taskId, description: TASK_DETAIL.reason }
    }
    const detail = await call<ApiTaskDetail>(`/tasks/${encodeURIComponent(taskId)}/get`, { method: 'POST' })
    return toTaskView(detail)
  },

  // getTaskAsset reads one asset of a task: the revision, the media type and
  // the address a caller can act on. The route never judges the content.
  async getTaskAsset(taskId: string, asset: string): Promise<AssetAccess> {
    return readTaskAsset(taskId, asset)
  },

  // taskVerdicts reads each verdict asset once and judges it here, so a panel
  // never decides what a verdict looks like. Only assets the table names are
  // read at all; a 404 (not part of this task) draws nothing, and a failed read
  // costs that one row its label instead of the page.
  async taskVerdicts(taskId: string, rows: { asset: string; revision: number }[]): Promise<Record<string, Verdict>> {
    const out: Record<string, Verdict> = {}
    for (const asset of verdictTargets(rows)) {
      // verdictTargets only lists assets the table names, so the field is there.
      const field = verdictField(asset)!
      const r = await readAssetSettled(taskId, asset)
      if (!r.ok) {
        if (isNotFound(r.err)) continue
        console.warn('bu.task.assetVerdict', {
          taskId, asset, error: r.err instanceof Error ? r.err.message : String(r.err),
        })
        out[asset] = { state: 'unknown' }
        continue
      }
      // Revision 0 is the binding's starting point, not something this task
      // produced, so the row stays absent instead of turning unknown.
      if ((r.body?.revision ?? 0) < 1) continue
      out[asset] = verdictFor(r.body?.access, field)
    }
    return out
  },

  // taskAsset reads one asset the way the task sees it: an address, a revision
  // and, for an inline delivery, the body itself. The verdict path reads the
  // same route, so a panel that shows a body and one that judges it cannot
  // disagree about which revision they looked at.
  async taskAsset(taskId: string, asset: string): Promise<AssetAccess> {
    return readTaskAsset(taskId, asset)  },

  // taskAssetViews answers both readings of a task with one pass over the
  // assets they share: the summary each read row shows, and the verdict each
  // judged row carries. An asset that is both (the gate report) is read once;
  // the response is then split by purpose, each with its own failure label.
  async taskAssetViews(
    taskId: string,
    reads: { asset: string; latest?: number }[],
    writes: { asset: string; revision?: number }[],
  ): Promise<TaskAssetViews> {
    const digests: Record<string, Digest> = {}
    const verdicts: Record<string, Verdict> = {}

    // A read row with no produced revision has nothing to fetch: saying so now
    // keeps the row from waiting for a body that will never change.
    for (const row of reads) {
      if ((row.latest ?? 0) < 1) digests[row.asset] = { state: 'absent' }
    }

    const digestAssets = digestTargets(reads).map((t) => t.asset)
    const order: string[] = [...digestAssets]
    for (const asset of verdictTargets(verdictRows(reads, writes))) {
      if (!order.includes(asset)) order.push(asset)
    }

    for (const asset of order) {
      const wantsDigest = digestAssets.includes(asset)
      const field = verdictField(asset)
      const r = await readAssetSettled(taskId, asset)
      if (!r.ok) {
        if (isNotFound(r.err)) {
          if (wantsDigest) digests[asset] = { state: 'absent' }
          continue
        }
        const message = r.err instanceof Error ? r.err.message : String(r.err)
        if (wantsDigest) {
          digests[asset] = { state: 'absent' }
          console.warn('bu.task.assetDigest', { taskId, asset, error: message })
        }
        if (field !== null) {
          console.warn('bu.task.assetVerdict', { taskId, asset, error: message })
          verdicts[asset] = { state: 'unknown' }
        }
        continue
      }
      const body = r.body
      if ((body?.revision ?? 0) < 1) {
        if (wantsDigest) digests[asset] = { state: 'absent' }
        continue
      }
      if (wantsDigest) digests[asset] = digestFor(body?.access)
      if (field !== null) verdicts[asset] = verdictFor(body?.access, field)
    }

    return { digests, verdicts }
  },

  // evidence is the same projection the timeline reads, with the asset ledger
  // that the instance page lists beside it.
  async evidence(workflowId: string): Promise<{
    events?: ApiEvent[]
    assets?: { asset: string; revision: number; task: string; at: string }[]
  }> {
    if (fixturesEnabled()) return { events: [], assets: [] }
    return call(`/workflows/${encodeURIComponent(workflowId)}/projections/evidence`)
  },

  async projection(workflowId: string, kind: 'control' | 'data' | 'evidence'): Promise<unknown> {
    if (fixturesEnabled()) return {}
    return call(`/workflows/${encodeURIComponent(workflowId)}/projections/${kind}`)
  },

  async timeline(workflowId: string): Promise<TimelineData> {
    if (fixturesEnabled()) {
      return { rows: TIMELINE }
    }
    const body = await call<{ events?: ApiEvent[] }>(`/workflows/${encodeURIComponent(workflowId)}/projections/evidence`)
    return { rows: toTimelineRows(body?.events ?? [], new Date()) }
  },

  async definition(buId: string): Promise<DefinitionData> {
    if (fixturesEnabled()) {
      return { tasks: DEFINITION_TASKS, transitions: DEFINITION_TRANSITIONS, checks: CHECK_ROWS, content: { parameters: [], assets: [], workflows: [], roles: [] } }
    }
    const bundle = await call<ApiExport>(`/business-units/${encodeURIComponent(buId)}/export`)
    const def = toDefinition(bundle?.version?.spec)
    return {
      ...def,
      checks: toCheckRows(bundle?.report?.checks).rows,
      content: toContent(bundle?.version?.spec),
      spec: bundle?.version?.spec,
    }
  },

  // --- the actions a reader takes -----------------------------------------

  async ack(taskId: string): Promise<TaskAction> {
    if (fixturesEnabled()) return {}
    return call<TaskAction>(`/tasks/${encodeURIComponent(taskId)}/ack`, { method: 'POST' })
  },

  // Sending a task again is a person's action on a handoff; the server decides
  // whether the budget is spent.
  async redispatch(taskId: string): Promise<TaskAction> {
    if (fixturesEnabled()) return {}
    return call<TaskAction>(`/tasks/${encodeURIComponent(taskId)}/redispatch`, { method: 'POST' })
  },

  // A stalled in-progress task gets a continue note in its own session; the
  // state stays in_progress and the server decides whether the budget is spent.
  async resume(taskId: string): Promise<TaskAction> {
    if (fixturesEnabled()) return {}
    return call<TaskAction>(`/tasks/${encodeURIComponent(taskId)}/resume`, { method: 'POST' })
  },

  // The asset route records one revision; its `hash` field is whatever the caller
  // wants fingerprinted, so the panel sends the text the reader typed.
  async assetBindings(buId: string): Promise<AssetBinding[]> {
    if (fixturesEnabled()) return []
    const body = await call<{ bindings?: AssetBinding[] }>(`/business-units/${encodeURIComponent(buId)}/asset-bindings`)
    return body?.bindings ?? []
  },

  async setAssetBindings(buId: string, rows: AssetBinding[]): Promise<{ stored: number }> {
    if (fixturesEnabled()) fixtureOnly()
    return call<{ stored: number }>(`/business-units/${encodeURIComponent(buId)}/asset-bindings`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ bindings: rows }),
    })
  },

  // Removing a binding is idempotent on the server: a row that is already gone
  // still answers 200.
  async deleteAssetBinding(buId: string, asset: string): Promise<{ removed: number; bindings: AssetBinding[] }> {
    if (fixturesEnabled()) fixtureOnly()
    return call<{ removed: number; bindings: AssetBinding[] }>(
      `/business-units/${encodeURIComponent(buId)}/asset-bindings/${encodeURIComponent(asset)}`,
      { method: 'DELETE' },
    )
  },

  // A role rename is a server-side action: it rewrites the definition and moves
  // the bindings, which a local document edit cannot do.
  async renameRole(buId: string, role: string, to: string, checksum?: string): Promise<unknown> {
    if (fixturesEnabled()) fixtureOnly()
    return call<unknown>(`/business-units/${encodeURIComponent(buId)}/roles/${encodeURIComponent(role)}/rename`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ to, expected_checksum: checksum }),
    })
  },

  async putAsset(taskId: string, asset: string, locator: Locator): Promise<{ revision?: number }> {
    if (fixturesEnabled()) return {}
    // Inline content travels as text; everything else as an address. The
    // service rejects a delivery that has neither.
    const body = locator.type === 'inline'
      ? { task_id: taskId, text: locator.text ?? '', media_type: locator.media_type }
      : { task_id: taskId, locator, media_type: locator.media_type }
    return call<{ revision?: number }>(`/assets/${encodeURIComponent(asset)}/revisions`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
  },

  async submit(
    taskId: string,
    body: { outcome: string; assets: string[]; comment?: string },
  ): Promise<TaskAction> {
    if (fixturesEnabled()) return {}
    return call<TaskAction>(`/tasks/${encodeURIComponent(taskId)}/submit`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ...body, idempotency_key: `${taskId}:${body.outcome}:${Date.now()}` }),
    })
  },

  async bindings(buId: string): Promise<{ role: string; principal: string }[]> {
    if (fixturesEnabled()) return []
    const body = await call<{ bindings?: { role: string; principal: string }[] }>(
      `/business-units/${encodeURIComponent(buId)}/bindings`,
    )
    return body?.bindings ?? []
  },

  async deleteBinding(buId: string, role: string, principal: string): Promise<number> {
    if (fixturesEnabled()) return 0
    const body = await call<{ deleted?: number }>(
      `/business-units/${encodeURIComponent(buId)}/bindings?role=${encodeURIComponent(role)}&principal=${encodeURIComponent(principal)}`,
      { method: 'DELETE' },
    )
    return body?.deleted ?? 0
  },

  async setBindings(buId: string, rows: { role: string; principal: string }[]): Promise<number> {
    if (fixturesEnabled()) return 0
    const body = await call<{ bound?: number }>(`/business-units/${encodeURIComponent(buId)}/bindings`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ bindings: rows }),
    })
    return body?.bound ?? 0
  },

  async versions(buId: string): Promise<VersionRow[]> {
    if (fixturesEnabled()) return []
    const body = await call<{ versions?: VersionRow[] }>(`/business-units/${encodeURIComponent(buId)}/versions`)
    return body?.versions ?? []
  },

  async diff(buId: string, a?: number, b?: number): Promise<DiffView | null> {
    if (fixturesEnabled()) return null
    const qs = a && b ? `?a=${a}&b=${b}` : ''
    try {
      return await call<DiffView>(`/business-units/${encodeURIComponent(buId)}/diff${qs}`)
    } catch {
      // Fewer than two versions is not an error the page shows.
      return null
    }
  },

  async action(buId: string, action: 'pause' | 'resume' | 'activate' | 'disable' | 'close' | 'archive' | 'delete' | 'restore'): Promise<unknown> {
    if (fixturesEnabled()) return {}
    return call<unknown>(`/business-units/${encodeURIComponent(buId)}/${action}`, { method: 'POST' })
  },

  async businessDraft(buId: string): Promise<{ draft: DraftView | null }> {
    if (fixturesEnabled()) return { draft: null }
    return call<{ draft: DraftView | null }>(`/business-units/${encodeURIComponent(buId)}/draft`)
  },

  async saveDraft(buId: string, spec: unknown): Promise<{ draft: DraftView | null }> {
    if (fixturesEnabled()) fixtureOnly()
    return call<{ draft: DraftView | null }>(`/business-units/${encodeURIComponent(buId)}/draft`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ spec }),
    })
  },

  async validateSpec(spec: unknown): Promise<{ checks: CheckRow[]; summary?: { pass: number; block: number; warn: number } }> {
    if (fixturesEnabled()) return { checks: CHECK_ROWS }
    const form = new FormData()
    form.set('file', new Blob([JSON.stringify(spec)], { type: 'application/json' }), 'spec.bu.json')
    const body = await call<{ checks?: ApiCheck[]; summary?: { pass: number; block: number; warn: number } }>(
      '/business-units/validate', { method: 'POST', body: form },
    )
    return { checks: toCheckRows(body?.checks).rows, summary: body?.summary }
  },

  async exportBundle(buId: string): Promise<unknown> {
    if (fixturesEnabled()) return {}
    return call<unknown>(`/business-units/${encodeURIComponent(buId)}/export`)
  },

  // --- the shipped templates ----------------------------------------------

  async templates(): Promise<TemplateCard[]> {
    if (fixturesEnabled()) return []
    const body = await call<{ templates?: TemplateCard[] }>('/templates')
    return body?.templates ?? []
  },

  async installTemplate(id: string, agentId?: string): Promise<InstallResult> {
    if (fixturesEnabled()) fixtureOnly()
    return call<InstallResult>(`/templates/${encodeURIComponent(id)}/install`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(agentId ? { agent_id: agentId } : {}),
    })
  },

  // --- the import wizard ---------------------------------------------------

  async importFile(
    file: File,
    opts?: { createUnit?: boolean; unitId?: string; unitName?: string },
  ): Promise<ImportResult> {
    if (fixturesEnabled()) fixtureOnly()
    const form = new FormData()
    form.set('file', file, file.name)
    if (opts?.createUnit === false) form.set('create_unit', 'false')
    if (opts?.unitId) form.set('unit_id', opts.unitId)
    if (opts?.unitName) form.set('unit_name', opts.unitName)
    return call<ImportResult>('/import', { method: 'POST', body: form })
  },

  // Definitions are their own object: a definition is imported once and any
  // number of units are created from it.
  async specs(): Promise<SpecRow[]> {
    if (fixturesEnabled()) return []
    const body = await call<{ specs?: SpecRow[] }>('/specs')
    return body?.specs ?? []
  },

  async spec(id: string): Promise<SpecRow> {
    if (fixturesEnabled()) fixtureOnly()
    return call<SpecRow>(`/specs/${encodeURIComponent(id)}`)
  },

  async putSpecVersion(id: string, file: File): Promise<ImportResult> {
    if (fixturesEnabled()) fixtureOnly()
    const form = new FormData()
    form.set('file', file, file.name)
    return call<ImportResult>(`/specs/${encodeURIComponent(id)}/versions`, { method: 'POST', body: form })
  },

  async renameUnit(id: string, name: string): Promise<{ business_unit?: { id: string; name?: string } }> {
    if (fixturesEnabled()) fixtureOnly()
    return call<{ business_unit?: { id: string; name?: string } }>(`/business-units/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name }),
    })
  },

  async createUnit(body: {
    spec_id: string
    spec_version?: number
    unit_id?: string
    name?: string
  }): Promise<{ business_unit?: { id: string } }> {
    if (fixturesEnabled()) fixtureOnly()
    return call<{ business_unit?: { id: string } }>('/business-units', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
  },

  async upgradeUnit(id: string, specVersion: number): Promise<{ changed: boolean }> {
    if (fixturesEnabled()) fixtureOnly()
    return call<{ changed: boolean }>(`/business-units/${encodeURIComponent(id)}/upgrade`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ spec_version: specVersion }),
    })
  },

  async draft(draftId: string): Promise<DraftView> {
    if (fixturesEnabled()) fixtureOnly()
    return call<DraftView>(`/import/drafts/${encodeURIComponent(draftId)}`)
  },

  async patchDraft(draftId: string, patch: Record<string, unknown>): Promise<DraftView> {
    if (fixturesEnabled()) fixtureOnly()
    return call<DraftView>(`/import/drafts/${encodeURIComponent(draftId)}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(patch),
    })
  },

  async bind(draftId: string, bindings: { role: string; principal: string }[]): Promise<{ bound: number }> {
    if (fixturesEnabled()) fixtureOnly()
    return call<{ bound: number }>(`/import/drafts/${encodeURIComponent(draftId)}/bindings`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ bindings }),
    })
  },

  // The route answers {workflows, ok}; the panel calls the rows trials.
  async trial(draftId: string): Promise<{ trials?: TrialRow[]; ok?: boolean }> {
    if (fixturesEnabled()) fixtureOnly()
    const body = await call<{ workflows?: TrialRow[]; ok?: boolean }>(
      `/import/drafts/${encodeURIComponent(draftId)}/trial`,
      { method: 'POST' },
    )
    return { trials: body?.workflows ?? [], ok: body?.ok }
  },

  // --- starting and controlling a run --------------------------------------

  async unit(buId: string): Promise<ApiExport> {
    if (fixturesEnabled()) fixtureOnly()
    return call<ApiExport>(`/business-units/${encodeURIComponent(buId)}/export`)
  },

  async runOptions(buId: string): Promise<RunOptions> {
    if (fixturesEnabled()) return { parameters: [], workflows: [] }
    const bundle = (await this.exportBundle(buId)) as {
      version?: {
        spec?: {
          business_unit?: {
            parameters?: { id: string; type: string; required?: boolean; default?: unknown; description?: string; enum?: unknown[] }[]
            workflows?: { id: string; name?: string; tasks?: unknown[] }[]
          }
        }
      }
    }
    const unit = bundle?.version?.spec?.business_unit
    const params = (unit?.parameters ?? []).map((p) => ({
      id: p.id, type: p.type, required: Boolean(p.required),
      default: p.default, description: p.description, enum: p.enum,
    }))
    const published = await this.publishedWorkflows(buId)
    const byID = new Map(published.map((row) => [row.id, row]))
    const workflows = (unit?.workflows ?? []).map((wf) => {
      const row = byID.get(wf.id)
      return {
        id: wf.id,
        name: wf.name || wf.id,
        tasks: wf.tasks?.length ?? row?.tasks ?? 0,
        published: Boolean(row?.published),
        number: row?.number,
        run_inputs: row?.run_inputs ?? [],
      }
    })
    return { parameters: params, workflows }
  },

  async start(
    buId: string,
    workflowId: string,
    parameters: Record<string, unknown>,
    idempotencyKey?: string,
    bindings?: Record<string, AssetBinding>,
  ): Promise<StartRunResult> {
    if (fixturesEnabled()) fixtureOnly()
    return call<StartRunResult>('/workflows', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        bu_id: buId, workflow_id: workflowId, parameters,
        ...(bindings && Object.keys(bindings).length > 0 ? { bindings } : {}),
        ...(idempotencyKey ? { idempotency_key: idempotencyKey } : {}),
      }),
    })
  },

  async publish(buId: string, workflowId: string): Promise<{ id?: string; number?: number }> {
    if (fixturesEnabled()) fixtureOnly()
    return call(`/business-units/${encodeURIComponent(buId)}/workflows/${encodeURIComponent(workflowId)}/publish`,
      { method: 'POST' })
  },

  async publishedWorkflows(buId: string): Promise<PublishedRow[]> {
    if (fixturesEnabled()) return []
    const body = await call<{ workflows?: PublishedRow[] }>(`/business-units/${encodeURIComponent(buId)}/published`)
    return body?.workflows ?? []
  },

  async cancelRun(id: string): Promise<StartRunResult> {
    if (fixturesEnabled()) fixtureOnly()
    return call<StartRunResult>(`/workflows/${encodeURIComponent(id)}/cancel`, { method: 'POST' })
  },

  async retryRun(id: string): Promise<StartRunResult> {
    if (fixturesEnabled()) fixtureOnly()
    return call<StartRunResult>(`/workflows/${encodeURIComponent(id)}/retry`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}',
    })
  },

  async evaluateRun(id: string): Promise<StartRunResult> {
    if (fixturesEnabled()) fixtureOnly()
    return call<StartRunResult>(`/workflows/${encodeURIComponent(id)}/evaluate`, { method: 'POST' })
  },

  async instance(id: string): Promise<InstanceData> {
    if (fixturesEnabled()) fixtureOnly()
    // The API calls the key `task_key`; the panel reads `key`. Normalising here
    // keeps every consumer (chips, title lookup, history table) on one shape
    // (AC-44).
    const data = await call<InstanceData & { tasks?: RawInstanceTask[] }>(`/workflows/${encodeURIComponent(id)}`)
    return { ...data, tasks: withTaskKeys(data?.tasks) }
  },

  async approvals(id: string): Promise<ApprovalRow[]> {
    if (fixturesEnabled()) return []
    const body = await call<{ approvals?: ApprovalRow[] }>(`/workflows/${encodeURIComponent(id)}/approvals`)
    return body?.approvals ?? []
  },

  async activate(buId: string): Promise<{ state?: string; current_version?: number }> {
    if (fixturesEnabled()) fixtureOnly()
    return call<{ state?: string; current_version?: number }>(
      `/business-units/${encodeURIComponent(buId)}/activate`,
      { method: 'POST' },
    )
  },
}
