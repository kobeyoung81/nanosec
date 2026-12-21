// API shape -> the shape a component renders.
//
// Pure functions only: the package has no jsdom, so anything with a click lives
// in the components and the rules that decide what a screen shows live here.

import type { ApiBatch, ApiPage, ApiStats, ApiTodo } from './todoApi'

export function todoRef(todo: ApiTodo): string {
  return `${todo.org_id}/${todo.bu_id} #${todo.number}`
}

export function formatWhen(iso: string | undefined, locale = 'zh-CN'): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleString(locale, { dateStyle: 'short', timeStyle: 'short' })
}

// formatWhenCompact is the card's short stamp: today / yesterday keep the
// time, the rest of the year drops the year, an older date drops the time.
export function formatWhenCompact(iso: string | undefined, now = new Date()): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  const time = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  const sameDate = (a: Date, b: Date) =>
    a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate()
  if (sameDate(date, now)) return `今天 ${time}`
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1)
  if (sameDate(date, yesterday)) return `昨天 ${time}`
  if (date.getFullYear() === now.getFullYear()) {
    return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${time}`
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

export function quickAddReady(input: { title: string; problem: string }): boolean {
  return input.title.trim() !== '' && input.problem.trim() !== ''
}

export function batchStateLabelKey(state: string): string {
  return `bu.todo.batch.state.${state}`
}

export const BATCH_ACTIONS = ['rename', 'add', 'remove', 'freeze', 'cancel', 'start'] as const

export function batchActions(batch: ApiBatch): string[] {
  switch (batch.state) {
    case 'open':
      return ['rename', 'add', 'remove', 'freeze', 'cancel']
    case 'frozen':
      return ['cancel', 'start']
    case 'running':
      return []
    default:
      return []
  }
}

export type StatsRow = { key: string; dimension: string; value: string; labelKey: string; count: number }

export function statsRows(stats: ApiStats): StatsRow[] {
  const dimensions: Array<[string, Record<string, number>]> = [
    ['status', stats.by_status],
    ['type', stats.by_type],
    ['source', stats.by_source],
    ['assignee', stats.by_assignee],
  ]
  const rows: StatsRow[] = []
  for (const [dimension, counts] of dimensions) {
    for (const [value, count] of Object.entries(counts).sort(([a], [b]) => a.localeCompare(b))) {
      // The value is kept apart: an assignee like "u:kim" contains a colon, so
      // splitting the key back apart would cut it in half.
      rows.push({ key: `${dimension}:${value}`, dimension, value, labelKey: `bu.todo.stat.${dimension}`, count })
    }
  }
  return rows
}

export function pageInfo(page: ApiPage): { from: number; to: number; total: number } {
  if (page.total === 0) return { from: 0, to: 0, total: 0 }
  const from = (page.page - 1) * page.limit + 1
  const to = Math.min(page.total, page.page * page.limit)
  return { from, to, total: page.total }
}

export function hasNextPage(page: ApiPage): boolean {
  return page.page * page.limit < page.total
}

export type StatsExclusions = {
  done: number
  reviewed: number
  archived: number
  excluded: number
  defaultList: number
}

// statsExclusions reconciles the statistics total with the default list: the
// default view leaves done, reviewed and archived rows out, so the three
// buckets and the total are enough to show the formula on screen.
export function statsExclusions(stats: ApiStats): StatsExclusions {
  const done = stats.by_status?.done ?? 0
  const reviewed = stats.by_status?.reviewed ?? 0
  const archived = stats.archived ?? 0
  const excluded = done + reviewed + archived
  return { done, reviewed, archived, excluded, defaultList: Math.max(0, stats.total - excluded) }
}

// triageRows is the triage view's promise: one row per request, whatever how
// many times it was asked for.
export function triageRows(todos: ApiTodo[]): ApiTodo[] {
  const seen = new Set<string>()
  const rows: ApiTodo[] = []
  for (const todo of todos) {
    if (todo.triage?.open && !seen.has(todo.id)) {
      seen.add(todo.id)
      rows.push(todo)
    }
  }
  return rows
}

export function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message
  return String(err)
}

// The four steps plus unset. The order is the sort order FR-11 names, so a
// select and the comparison agree.
export const PRIORITIES = ['P0', 'P1', 'P2', 'P3'] as const

export function priorityLabel(
  t: (key: string, options?: Record<string, unknown>) => string,
  priority?: string,
): string {
  if (!priority) return t('bu.todo.priority.unset')
  return t(`bu.todo.priority.${priority}`)
}

// A batch is shown by name; an id we cannot resolve degrades to "batch <id>",
// never to a bare internal id (FR-22).
export function batchName(
  batches: ApiBatch[] | undefined,
  id: string | undefined,
  t: (key: string, options?: Record<string, unknown>) => string,
): string {
  if (!id) return ''
  const found = (batches ?? []).find((b) => b.id === id)
  return found?.name || t('bu.todo.batch.fallback', { id })
}

// Why "initiate delivery" is unavailable, as a key the detail can render. It
// checks the data conditions; the role check stays with the component because
// that is where the caller's standing is known.
export function deliverBlocked(todo: ApiTodo): '' | 'status' | 'batch' | 'transfer' {
  if (todo.transfer?.state === 'pending') return 'transfer'
  if (todo.status !== 'schedulable') return 'status'
  if (todo.batch_id) return 'batch'
  return ''
}

// The service names the submitted key; the locale names the concept (the body
// says bu_id/org_id, the person reads "owning unit").
function fieldToken(field: string): string {
  switch (field) {
    case 'bu_id':
    case 'org_id':
      return 'unit'
    case 'created_by':
      return 'creator'
    case 'batch_id':
      return 'batch'
    case 'number':
      return 'number'
    case 'status':
      return 'status'
    case 'restricted':
      return 'restricted'
  }
  return field
}

// One place maps a service code to a sentence, so the panel and the page say
// the same thing (NFR-5).
export function todoErrorMessage(
  err: unknown,
  t: (key: string, options?: Record<string, unknown>) => string,
): string {
  const code = (err as { code?: string } | undefined)?.code
  const params = ((err as { params?: Record<string, unknown> } | undefined)?.params ?? {}) as Record<string, unknown>
  switch (code) {
    case 'todo_rev_required':
      return t('bu.todo.error.revRequired')
    case 'todo_state_changed':
      return t('bu.todo.error.stateChanged', {
        rev: params.rev ?? '?', by: params.by ?? '?', actor: params.actor ?? '?',
      })
    case 'todo_field_not_editable': {
      if (params.reason === 'restricted') return t('bu.todo.error.notEditable.restricted')
      const token = fieldToken(String(params.field ?? ''))
      return t('bu.todo.error.notEditable.general', {
        field: t(`bu.todo.field.${token}`),
        // The hint explains why the field is outside an edit, so it is not the
        // label repeated: "字段 状态 不可编辑：状态" was review F7.
        hint: t(`bu.todo.error.notEditable.hint.${token}`),
      })
    }
    case 'todo_priority_invalid':
      return t('bu.todo.error.priorityInvalid')
    case 'todo_transfer_conflict':
      return params.reason === 'accepted'
        ? t('bu.todo.error.transfer.accepted')
        : t('bu.todo.error.transfer.pending')
  }
  return errorMessage(err)
}
