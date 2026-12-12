import { describe, expect, it } from 'vitest'
import {
  batchActions, batchStateLabelKey, formatWhen, hasNextPage, pageInfo, quickAddReady,
  statsRows, todoRef, triageRows,
} from './todoData'
import type { ApiTodo } from './todoApi'

const todo = (overrides: Partial<ApiTodo>): ApiTodo => ({
  id: 'tn_1', org_id: 'u:a', bu_id: 'bu1', number: 3, rev: 1, title: 't', problem: 'p',
  status: 'triage', restricted: false, created_by: 'u:a', created_at: '', updated_at: '',
  role: 'owner', allowed_actions: [],
  ...overrides,
})

describe('todo data', () => {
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
