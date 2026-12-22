// The scheduled-task data client.
//
// Tasks live in the workspace module (workspace_cron_tasks) and the browser
// calls its /api/v1/workspace/cron/tasks surface directly (T-10). The error
// envelope is the platform's {"code","error","params"} — the same one todoApi
// parses — so the UI can show the server's message and map the contract codes.

import { authorizedFetch } from './fetch'

export type CronApiErrorCode =
  | 'cron_name_required'
  | 'cron_message_required'
  | 'cron_agent_required'
  | 'cron_agent_invalid'
  | 'cron_schedule_invalid'
  | 'cron_at_past'
  | 'cron_mode_invalid'
  | 'cron_not_found'
  | 'cron_forbidden'
  | 'bad_parameter'
  | string

export class CronApiError extends Error {
  code: CronApiErrorCode
  status: number
  params: Record<string, unknown>

  constructor(code: CronApiErrorCode, status: number, message: string, params: Record<string, unknown> = {}) {
    super(message)
    this.name = 'CronApiError'
    this.code = code
    this.status = status
    this.params = params
  }
}

export type CronSchedule = {
  kind: 'every' | 'cron' | 'at' | string
  every_ms?: number
  expr?: string
  at_ms?: number
}

export type CronState = {
  next_run_at_ms?: number
  last_run_at_ms?: number
  last_status?: string
  last_error?: string
}

export type CronTask = {
  id: string
  name: string
  message: string
  agent_id: string
  schedule: CronSchedule
  mode: string
  enabled: boolean
  state: CronState
  channel: string
  chat_id: string
  created_at: string
  updated_at: string
}

export type CronWrite = {
  name: string
  message: string
  agent_id: string
  schedule: CronSchedule
  mode: string
  enabled: boolean
}

export type ApiAgentRef = { id: string; display_name?: string; name?: string }

const BASE = '/api/v1/workspace/cron/tasks'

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
    throw new CronApiError(body.code ?? 'http_error', res.status, body.error ?? res.statusText, body.params ?? {})
  }
  return body as T
}

export const cronApi = {
  list: () => request<{ tasks: CronTask[] }>(BASE),
  get: (id: string) => request<{ task: CronTask }>(`${BASE}/${encodeURIComponent(id)}`),
  create: (input: CronWrite) =>
    request<{ task: CronTask }>(BASE, { method: 'POST', body: JSON.stringify(input) }),
  update: (id: string, patch: Partial<CronWrite>) =>
    request<{ task: CronTask }>(`${BASE}/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(patch),
    }),
  remove: (id: string) => request<Record<string, never>>(`${BASE}/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  enable: (id: string) => request<{ task: CronTask }>(`${BASE}/${encodeURIComponent(id)}/enable`, { method: 'POST' }),
  disable: (id: string) => request<{ task: CronTask }>(`${BASE}/${encodeURIComponent(id)}/disable`, { method: 'POST' }),
  agents: () => request<ApiAgentRef[] | { agents: ApiAgentRef[] }>('/api/user/v1/me/agents'),
}

/** normalizeAgents accepts both the bare array the portal returns and a wrapped
 *  {agents:[…]} shape, so the picker does not depend on the envelope. */
export function normalizeAgents(input: ApiAgentRef[] | { agents?: ApiAgentRef[] } | undefined): ApiAgentRef[] {
  if (!input) return []
  if (Array.isArray(input)) return input
  return input.agents ?? []
}

export function agentLabel(agent: ApiAgentRef | undefined, fallbackId?: string): string {
  if (agent) return agent.display_name || agent.name || agent.id
  return fallbackId ?? ''
}

export function formatRun(ms: number | undefined | null, t: (key: string, options?: Record<string, unknown>) => string): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) return t('bu.cron.never')
  const d = new Date(ms)
  if (Number.isNaN(d.getTime())) return t('bu.cron.never')
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function scheduleLabel(
  schedule: CronSchedule,
  t: (key: string, options?: Record<string, unknown>) => string,
): string {
  switch (schedule.kind) {
    case 'every': {
      const seconds = Math.round((schedule.every_ms ?? 0) / 1000)
      return `${t('bu.cron.schedule.every')} · ${seconds}s`
    }
    case 'cron':
      return `${t('bu.cron.schedule.cron')} · ${schedule.expr ?? ''}`
    case 'at':
      return `${t('bu.cron.schedule.at')} · ${formatRun(schedule.at_ms, t)}`
    default:
      return schedule.kind ?? ''
  }
}

/** parseAtInput turns the datetime-local input into epoch milliseconds; an
 *  empty or unparseable value returns null (the parent shows the schedule error). */
export function parseAtInput(value: string): number | null {
  const raw = value.trim()
  if (!raw) return null
  const parsed = new Date(raw)
  const ms = parsed.getTime()
  if (Number.isNaN(ms)) return null
  return ms
}

/** toAtInput is the inverse for the form: epoch ms → datetime-local value. */
export function toAtInput(ms: number | undefined | null): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) return ''
  const d = new Date(ms)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** mergeServerEnabled syncs the form's enable checkbox with the latest server
 *  value after the top enable/disable button. It never touches the other
 *  fields, so unsaved text survives; the draft object is returned unchanged
 *  when the values already agree. */
export function mergeServerEnabled<T extends { enabled: boolean }>(
  draft: T,
  task: { enabled: boolean } | null,
): T {
  if (!task || draft.enabled === task.enabled) return draft
  return { ...draft, enabled: task.enabled }
}

export function cronErrorMessage(
  err: unknown,
  t: (key: string, options?: Record<string, unknown>) => string,
): string {
  // The server's message is what the contract (T-13) says the form displays;
  // a message the server sent wins over the local mapping.
  const message = (err as { message?: string } | undefined)?.message
  if (message) return message
  const code = (err as { code?: string } | undefined)?.code
  switch (code) {
    case 'cron_name_required':
      return t('bu.cron.err.name')
    case 'cron_message_required':
      return t('bu.cron.err.message')
    case 'cron_agent_required':
      return t('bu.cron.err.agent')
    case 'cron_agent_invalid':
      return t('bu.cron.err.agentInvalid')
    case 'cron_schedule_invalid':
      return t('bu.cron.err.schedule')
    case 'cron_at_past':
      return t('bu.cron.err.atPast')
    case 'cron_mode_invalid':
      return t('bu.cron.err.mode')
  }
  if (err instanceof Error && err.message) return err.message
  return String(err)
}
