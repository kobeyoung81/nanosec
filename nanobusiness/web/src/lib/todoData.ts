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
