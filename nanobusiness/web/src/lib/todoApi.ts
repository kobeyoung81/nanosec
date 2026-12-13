// The backlog's data client.
//
// One module knows the eighteen route names and the error envelope
// ({"code","error","params"}), so a component never guesses a status code. The
// token comes from the host page through fetch.ts, exactly like the console.

import { authorizedFetch } from './fetch'

export type TodoApiErrorCode =
  | 'todo_not_found' | 'todo_not_owner' | 'agent_not_allowed' | 'todo_state_changed'
  | 'todo_illegal_transition' | 'todo_field_required' | 'todo_reason_required'
  | 'todo_batch_conflict' | 'todo_transfer_conflict' | 'todo_member_invalid'
  | 'todo_rev_required' | 'todo_field_not_editable' | 'todo_priority_invalid'
  | 'bad_parameter' | 'bindings_missing' | string

export class TodoApiError extends Error {
  code: TodoApiErrorCode
  status: number
  params: Record<string, unknown>

  constructor(code: TodoApiErrorCode, status: number, message: string, params: Record<string, unknown> = {}) {
    super(message)
    this.name = 'TodoApiError'
    this.code = code
    this.status = status
    this.params = params
  }
}

export type UnitKey = { org: string; bu: string }

export type ApiEvidence = { kind?: string; ref: string; note?: string }

export type ApiChange = {
  seq: number
  kind: string
  action?: string
  actor: string
  at: string
  reason?: string
  from?: string
  to?: string
  detail?: Record<string, unknown>
}

export type ApiTodo = {
  id: string
  org_id: string
  bu_id: string
  number: number
  rev: number
  title: string
  problem: string
  type?: string
  source?: string
  assignee?: string
  details?: string
  priority?: string
  status: string
  restricted: boolean
  deferral?: { reason: string; review_condition: string }
  decline?: { reason: string; at: string; by: string }
  reopen?: { reason: string; at: string; by: string }
  triage?: { requested_at?: string; requested_by?: string; open: boolean }
  suggestions?: Array<{ seq: number; by: string; rationale?: string; evidence?: ApiEvidence[]; at: string; adopted: boolean }>
  merge_candidate?: { target_number: number; rationale?: string; by: string; at: string }
  merged_into?: { id: string; number: number }
  merged_from?: Array<{ id: string; number: number; title?: string; source?: string }>
  origin?: { org_id: string; bu_id: string; number: number; accepted_at: string; accepted_by: string }
  transfer?: { state: string; source_org: string; source_bu: string; target_org: string; target_bu: string; before_status: string; reason?: string; returned_reason?: string }
  batch_id?: string
  delivery?: { instance_id: string; workflow_id: string; started_at: string; settled_at?: string }
  deleted_at?: string
  created_by: string
  created_at: string
  updated_at: string
  change_log?: ApiChange[]
  role: string
  allowed_actions: string[]
}

export type ApiUnit = { org_id: string; bu_id: string; name: string; role: string; home: boolean }

export type ApiPage = { todos: ApiTodo[]; total: number; page: number; limit: number; role: string }

export type ApiStats = {
  total: number
  archived: number
  by_status: Record<string, number>
  by_type: Record<string, number>
  by_source: Record<string, number>
  by_assignee: Record<string, number>
}

export type ApiMember = { principal: string; is_owner: boolean; is_triage: boolean; role: string; added_by?: string; added_at?: string }

export type ApiBatch = {
  id: string
  org_id: string
  bu_id: string
  name: string
  state: string
  members?: Array<{ id: string; number: number; title?: string }>
  frozen_at?: string
  started_at?: string
  settled_at?: string
  instance_id?: string
  workflow_id?: string
  end_reason?: string
}

// The edit contract: rev is required, the seven content fields are optional and
// an omitted field means "leave it alone" (FR-3, FR-9).
export type TodoEditBody = {
  rev: number
  title?: string
  problem?: string
  details?: string
  type?: string
  source?: string
  assignee?: string
  priority?: string
}

export type TodoQuery = Record<string, string | number | undefined>

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  if (init?.body) headers.set('Content-Type', 'application/json')
  const res = await authorizedFetch(path, { ...init, headers })
  const text = await res.text()
  let body: any = {}
  if (text) {
    try {
      body = JSON.parse(text)
    } catch {
      body = { error: text }
    }
  }
  if (!res.ok) {
    throw new TodoApiError(body.code ?? 'http_error', res.status, body.error ?? res.statusText, body.params ?? {})
  }
  return body as T
}

function unitQuery(unit: UnitKey): string {
  const q = new URLSearchParams({ org_id: unit.org, bu_id: unit.bu })
  return q.toString()
}

export const todoApi = {
  units: () => request<{ units: ApiUnit[] }>('/api/v1/bu/todos/units'),
  list: (unit: UnitKey, q: TodoQuery) => {
    const search = new URLSearchParams(unitQuery(unit))
    for (const [key, value] of Object.entries(q)) {
      if (value !== undefined && value !== '') search.set(key, String(value))
    }
    return request<ApiPage>(`/api/v1/bu/todos?${search.toString()}`)
  },
  create: (unit: UnitKey, input: Record<string, unknown>) =>
    request<ApiTodo>('/api/v1/bu/todos', {
      method: 'POST',
      body: JSON.stringify({ ...input, org_id: unit.org, bu_id: unit.bu }),
    }),
  get: (id: string) => request<ApiTodo>(`/api/v1/bu/todos/${encodeURIComponent(id)}`),
  byNumber: (unit: UnitKey, number: number) =>
    request<ApiTodo>(`/api/v1/bu/todos/by-number/${number}?${unitQuery(unit)}`),
  edit: (id: string, patch: TodoEditBody) =>
    request<ApiTodo>(`/api/v1/bu/todos/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  remove: (id: string) =>
    request<{ deleted: string }>(`/api/v1/bu/todos/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  act: (id: string, action: string, input: Record<string, unknown> = {}) =>
    request<ApiTodo>(`/api/v1/bu/todos/${encodeURIComponent(id)}/${encodeURIComponent(action)}`, {
      method: 'POST',
      body: JSON.stringify(input),
    }),
  history: (id: string, ref?: string) =>
    request<{ changes: ApiChange[] }>(
      `/api/v1/bu/todos/${encodeURIComponent(id)}/history${ref ? `?ref=${encodeURIComponent(ref)}` : ''}`,
    ),
  stats: (unit: UnitKey) => request<ApiStats>(`/api/v1/bu/todos/stats?${unitQuery(unit)}`),
  members: (unit: UnitKey) => request<{ members: ApiMember[] }>(`/api/v1/bu/todo-members?${unitQuery(unit)}`),
  addMember: (unit: UnitKey, principal: string) =>
    request<{ principal: string }>(`/api/v1/bu/todo-members?${unitQuery(unit)}`, {
      method: 'POST',
      body: JSON.stringify({ principal }),
    }),
  removeMember: (unit: UnitKey, principal: string) =>
    request<{ removed: string }>(`/api/v1/bu/todo-members/${encodeURIComponent(principal)}?${unitQuery(unit)}`, {
      method: 'DELETE',
    }),
  setTriage: (unit: UnitKey, principal: string, on: boolean) =>
    request<{ principal: string; triage: boolean }>(
      `/api/v1/bu/todo-members/${encodeURIComponent(principal)}/triage?${unitQuery(unit)}`,
      { method: 'POST', body: JSON.stringify({ on }) },
    ),
  batches: (unit: UnitKey) => request<{ batches: ApiBatch[] }>(`/api/v1/bu/todo-batches?${unitQuery(unit)}`),
  batch: (id: string) => request<ApiBatch>(`/api/v1/bu/todo-batches/${encodeURIComponent(id)}`),
  createBatch: (unit: UnitKey, name: string, memberIds?: string[]) =>
    request<ApiBatch>('/api/v1/bu/todo-batches', {
      method: 'POST',
      body: JSON.stringify({ org_id: unit.org, bu_id: unit.bu, name, member_ids: memberIds ?? [] }),
    }),
  batchAct: (id: string, action: string, input: Record<string, unknown> = {}) =>
    request<ApiBatch>(`/api/v1/bu/todo-batches/${encodeURIComponent(id)}/${encodeURIComponent(action)}`, {
      method: 'POST',
      body: JSON.stringify(input),
    }),
}
