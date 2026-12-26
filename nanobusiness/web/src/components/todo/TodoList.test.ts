// The empty list must be able to say why it is empty: when the default filter
// hides finished rows the caller passes its own key. The pinned layout splits
// the rows from the pager so the footer stays at the bottom of the column.
// The component has no DOM in this package, so the wiring is pinned against
// the source, the way TodoDetail.test.ts does.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoList.tsx', import.meta.url)), 'utf8')
const fallback = source.slice(source.indexOf('  }\n  return ('))

describe('todo list empty state', () => {
  it('renders the emptyKey prop', () => {
    expect(source).toContain('emptyKey?: string')
    expect(source).toContain("t(emptyKey ?? 'bu.todo.empty')")
  })
})

describe('todo list pinned footer', () => {
  it('pinned splits the list from the footer', () => {
    expect(source).toContain('pinned?: boolean')
    expect(source).toContain('data-todo-list')
    expect(source).toContain('data-todo-pager')
    expect(source).toContain('shrink-0')
    expect(source).toContain('flex min-h-0 flex-1 flex-col')
  })

  it('pager sits outside the scroll area', () => {
    expect(source.indexOf('data-todo-pager=""')).toBeGreaterThan(source.indexOf('data-todo-list=""'))
    const pagerLine = source.split('\n').find((line) => line.includes('data-todo-pager=""')) ?? ''
    expect(pagerLine).not.toContain('overflow-y-auto')
    const listLine = source.split('\n').find((line) => line.includes('data-todo-list=""')) ?? ''
    expect(listLine).toContain('overflow-y-auto')
  })

  it('footer content and paging unchanged', () => {
    expect(source).toContain('pageInfo(')
    expect(source).toContain('hasNextPage(')
    expect(source).toContain("t('bu.todo.page.info'")
    expect(source).toContain("t('bu.todo.page.prev')")
    expect(source).toContain("t('bu.todo.page.next')")
    expect(source).toContain('disabled={page <= 1}')
    expect(source).toContain('disabled={!hasNextPage(')
  })
})

describe('todo list default layout', () => {
  it('default list keeps the old structure', () => {
    expect(fallback).not.toContain('data-todo-pager')
    expect(fallback).not.toContain('data-todo-list')
    expect(fallback.trimStart().startsWith('}\n  return (\n    <div>')).toBe(true)
    expect(source).toContain('<TodoRow')
    expect(source).not.toContain('w-12')
  })
})
