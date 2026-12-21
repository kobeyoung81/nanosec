import { describe, expect, it } from 'vitest'
import {
  batchActions, batchName, batchStateLabelKey, deliverBlocked, formatWhen, formatWhenCompact, hasNextPage,
  pageInfo, priorityLabel, quickAddReady, statsExclusions, statsRows, todoErrorMessage, todoRef, triageRows,
} from './todoData'
import type { ApiTodo } from './todoApi'

const todo = (overrides: Partial<ApiTodo>): ApiTodo => ({
  id: 'tn_1', org_id: 'u:a', bu_id: 'bu1', number: 3, rev: 1, title: 't', problem: 'p',
  status: 'triage', restricted: false, created_by: 'u:a', created_at: '', updated_at: '',
  role: 'owner', allowed_actions: [],
  ...overrides,
})

describe('todo data', () => {
  it('formatWhenCompact keeps the updated stamp short', () => {
    const now = new Date(2026, 11, 21, 15, 30)
    expect(formatWhenCompact(new Date(2026, 11, 21, 9, 5).toISOString(), now)).toBe('今天 09:05')
    expect(formatWhenCompact(new Date(2026, 11, 20, 9, 5).toISOString(), now)).toBe('昨天 09:05')
    expect(formatWhenCompact(new Date(2026, 10, 3, 8, 7).toISOString(), now)).toBe('11-03 08:07')
    expect(formatWhenCompact(new Date(2025, 11, 31, 8, 7).toISOString(), now)).toBe('2025-12-31')
    expect(formatWhenCompact('', now)).toBe('')
    expect(formatWhenCompact('not-a-date', now)).toBe('')
  })

  it('prints an item by unit and number', () => {
    expect(todoRef(todo({}))).toBe('u:a/bu1 #3')
  })

  it('keeps a quick add to a title and a problem', () => {
    expect(quickAddReady({ title: 'x', problem: 'y' })).toBe(true)
    expect(quickAddReady({ title: '  ', problem: 'y' })).toBe(false)
    expect(quickAddReady({ title: 'x', problem: '' })).toBe(false)
  })

  it('counts one triage row per request', () => {
    const rows = triageRows([
      todo({ id: 'a', triage: { open: true } }),
      todo({ id: 'a', triage: { open: true } }),
      todo({ id: 'b', triage: { open: false } }),
      todo({ id: 'c' }),
    ])
    expect(rows.map((row) => row.id)).toEqual(['a'])
  })

  it('labels the paging line and the next button together', () => {
    const page = { todos: [], total: 120, page: 2, limit: 50, role: 'owner' }
    expect(pageInfo(page)).toEqual({ from: 51, to: 100, total: 120 })
    expect(hasNextPage(page)).toBe(true)
    expect(hasNextPage({ ...page, page: 3 })).toBe(false)
    expect(pageInfo({ ...page, total: 0 })).toEqual({ from: 0, to: 0, total: 0 })
  })

  it('offers only the batch moves the state permits', () => {
    expect(batchActions({ id: 'b', org_id: 'u:a', bu_id: 'bu1', name: 'x', state: 'open' })).toContain('freeze')
    expect(batchActions({ id: 'b', org_id: 'u:a', bu_id: 'bu1', name: 'x', state: 'frozen' })).toEqual(['cancel', 'start'])
    expect(batchActions({ id: 'b', org_id: 'u:a', bu_id: 'bu1', name: 'x', state: 'running' })).toEqual([])
    expect(batchStateLabelKey('frozen')).toBe('bu.todo.batch.state.frozen')
  })

  it('lists the four dimensions with one row per value', () => {
    const rows = statsRows({
      total: 3, archived: 1,
      by_status: { triage: 2, archived: 1 },
      by_type: { bug: 3 },
      by_source: { support: 3 },
      by_assignee: { 'u:kim': 2, '': 1 },
    })
    expect(rows).toHaveLength(6)
    expect(rows.some((row) => row.key === 'status:archived' && row.count === 1)).toBe(true)
    expect(rows.find((row) => row.key === 'type:bug')?.labelKey).toBe('bu.todo.stat.type')
    // A colon inside the value must survive: splitting the key would cut it.
    expect(rows.find((row) => row.key === 'assignee:u:kim')?.value).toBe('u:kim')
  })

  it('shows an unreadable date as nothing, not NaN', () => {
    expect(formatWhen('')).toBe('')
    expect(formatWhen('not a date')).toBe('')
    expect(formatWhen('2026-12-13T09:00:00Z')).not.toBe('')
  })
})

describe('priority and batch display', () => {
  const t = (key: string, options?: Record<string, unknown>) =>
    options ? `${key}:${JSON.stringify(options)}` : key

  it('priorityLabel falls back to unset', () => {
    expect(priorityLabel(t)).toBe('bu.todo.priority.unset')
    expect(priorityLabel(t, 'P1')).toBe('bu.todo.priority.P1')
  })

  it('batchName falls back to the id, never a bare id', () => {
    expect(batchName(undefined, 'tb_1', t)).toContain('bu.todo.batch.fallback')
    expect(batchName([{ id: 'tb_1', name: '示例批次' } as never], 'tb_1', t)).toBe('示例批次')
    expect(batchName([], '', t)).toBe('')
  })

  it('deliverBlocked names the first condition in the settled order', () => {
    const base = { status: 'schedulable' }
    expect(deliverBlocked({ ...base, transfer: { state: 'pending' } } as unknown as ApiTodo)).toBe('transfer')
    expect(deliverBlocked({ ...base, status: 'triaged' } as unknown as ApiTodo)).toBe('status')
    expect(deliverBlocked({ ...base, batch_id: 'tb_1' } as unknown as ApiTodo)).toBe('batch')
    expect(deliverBlocked(base as unknown as ApiTodo)).toBe('')
  })

  it('todoErrorMessage maps the settled codes', () => {
    const rev = Object.assign(new Error('x'), { code: 'todo_rev_required', params: {} })
    expect(todoErrorMessage(rev, t)).toBe('bu.todo.error.revRequired')
    const stale = Object.assign(new Error('x'), {
      code: 'todo_state_changed', params: { rev: 5, by: 'u:a', actor: 'agent:a' },
    })
    expect(todoErrorMessage(stale, t)).toContain('"rev":5')
    const restricted = Object.assign(new Error('x'), {
      code: 'todo_field_not_editable', params: { field: 'restricted', reason: 'restricted', fields: ['restricted'] },
    })
    expect(todoErrorMessage(restricted, t)).toBe('bu.todo.error.notEditable.restricted')
    const pending = Object.assign(new Error('x'), {
      code: 'todo_transfer_conflict', params: { reason: 'pending' },
    })
    expect(todoErrorMessage(pending, t)).toBe('bu.todo.error.transfer.pending')
  })
})

describe('field refusals read as concepts', () => {
  const t = (key: string, options?: Record<string, unknown>) =>
    options ? `${key}:${JSON.stringify(options)}` : key

  it('names the unit for bu_id/org_id and hints with a sentence', () => {
    const err = Object.assign(new Error('x'), {
      code: 'todo_field_not_editable',
      params: { field: 'bu_id', fields: ['bu_id', 'org_id'] },
    })
    const text = todoErrorMessage(err, t)
    expect(text).toContain('bu.todo.field.unit')
    expect(text).toContain('bu.todo.error.notEditable.hint.unit')
    // The hint must not be the label again (review F7).
    expect(text).not.toMatch(/"hint":"bu.todo.field.unit"/)
  })
})

describe('stats exclusions', () => {
  it('statsExclusions reconciles the total with the default list', () => {
    const stats = {
      total: 11, archived: 1,
      by_status: { done: 2, reviewed: 2, schedulable: 6, archived: 1 },
      by_type: {}, by_source: {}, by_assignee: {},
    }
    expect(statsExclusions(stats)).toEqual({
      done: 2, reviewed: 2, archived: 1, excluded: 5, defaultList: 6,
    })
  })

  it('treats a missing bucket as zero and never goes negative', () => {
    expect(statsExclusions({ total: 1, archived: 2, by_status: {}, by_type: {}, by_source: {}, by_assignee: {} }))
      .toEqual({ done: 0, reviewed: 0, archived: 2, excluded: 2, defaultList: 0 })
  })
})
