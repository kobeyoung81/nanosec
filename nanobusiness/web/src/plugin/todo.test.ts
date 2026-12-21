// The management page shares the status list, shows the statistics-total
// notice and passes the default-hidden empty key (AC-12/19). No DOM here, so
// the wiring is pinned against the source.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./todo.tsx', import.meta.url)), 'utf8')
const read = (rel: string) => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8')

describe('todo page wiring', () => {
  it('uses the shared status list, full notice and emptyKey', () => {
    expect(source).toContain('LIST_STATUS_FILTERS.map')
    expect(source).toContain("t('bu.todo.filter.fullNotice')")
    expect(source).toContain("filter.archived === 'include'")
    expect(source).toContain("listEmptyKey('default', filter.status, filter.archived)")
    expect(source).toContain('statsFilter()')
    expect(source).not.toContain("['triaged', 'schedulable', 'deferred', 'declined', 'merged', 'delivering', 'done'].map")
  })

  it('management page keeps the sort dropdown as a shared select', () => {
    expect(source).toContain('data-todo-sort')
    expect(source).toContain('SelectField')
    expect(source).toContain("bu.todo.sort.default")
    expect(source).toContain("bu.todo.sort.priority")
  })

  it('management page reuses the shared list and card', () => {
    expect(source).toContain("import { TodoList } from '../components/todo/TodoList'")
    expect(source).toContain('<TodoList')
    const list = read('../components/todo/TodoList.tsx')
    expect(list).toContain('<TodoRow')
    expect(list).not.toContain('w-12')
  })

  it('management page reuses the shared detail', () => {
    expect(source).toContain("import { TodoDetail } from '../components/todo/TodoDetail'")
    expect((source.match(/<TodoDetail/g) ?? []).length).toBe(2)
    expect(source).toContain('ui={ui}')
  })

  it('management page dropdowns are all shared', () => {
    expect(source).not.toContain('<select')
    expect((source.match(/<SelectField/g) ?? []).length).toBe(2)
    expect(source).toContain('data-todo-priority')
    expect(source).toContain('data-todo-sort')
    expect(source).toContain('<TodoForm ui={ui}')
  })

  it('management priority and sort option keys stay unchanged', () => {
    expect(source).toContain("{ value: ALL_VALUE, label: t('bu.todo.filter.all') }")
    expect(source).toContain("{ value: 'unset', label: t('bu.todo.filter.unset') }")
    expect(source).toContain("{ value: 'default', label: t('bu.todo.sort.default') }")
    expect(source).toContain("{ value: 'priority', label: t('bu.todo.sort.priority') }")
  })
})
