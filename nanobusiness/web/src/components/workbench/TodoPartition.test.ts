// The workbench backlog partition is only the pinned list: the view, status
// and priority controls moved to the shared header row and the create form to
// the panel. No DOM here, so the wiring is pinned against the source.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoPartition.tsx', import.meta.url)), 'utf8')

describe('workbench todo partition', () => {
  it('left column has no control rows', () => {
    for (const gone of [
      'data-todo-view',
      'data-todo-state-filter',
      'data-todo-priority',
      'data-todo-clear',
      'data-todo-new',
      '<ui.Dialog',
      '<SelectField',
      '<TodoForm',
    ]) {
      expect(source, gone).not.toContain(gone)
    }
    expect(source).not.toContain('LIST_STATUS_OPTIONS')
    expect(source).not.toContain('data-todo-sort')
  })

  it('todo list is pinned and keeps open and page wiring', () => {
    expect(source).toContain('<TodoList')
    expect(source).toMatch(/\n\s+pinned\n\s+todos=/)
    expect(source).toContain('onOpen={onOpen}')
    expect(source).toContain('onPage={onPage}')
    expect(source).toContain('emptyKey={listEmptyKey(conditions.view, conditions.state, \'exclude\')}')
  })

  it('pane is a flex column', () => {
    expect(source).toContain('flex min-h-0 flex-1 flex-col')
  })
})
