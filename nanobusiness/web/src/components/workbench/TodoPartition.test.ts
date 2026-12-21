// The workbench partition shares the status list and the empty state key with
// the management page (AC-17). No DOM here, so the wiring is pinned against
// the source.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoPartition.tsx', import.meta.url)), 'utf8')

describe('workbench todo partition', () => {
  it('uses the shared status list and empty key', () => {
    expect(source).toContain("import { LIST_STATUS_OPTIONS } from '../../lib/todoStatus'")
    expect(source).toContain('LIST_STATUS_OPTIONS.map')
    expect(source).toContain("listEmptyKey(conditions.view, conditions.state, 'exclude')")
    expect(source).not.toContain('const STATUSES')
  })

  it('status filter is a single-select shared select', () => {
    expect(source).toContain('SelectField')
    expect(source).toContain('data-todo-state-filter')
    expect(source).toContain('stateFilterValue(conditions.state)')
    expect(source).toContain('onConditions({ state: stateFromFilterValue(value) })')
    expect(source).not.toContain('data-todo-state={')
    expect(source).not.toContain('conditions.state.includes(status)')
  })

  it('workbench todo partition has no sort control', () => {
    expect(source).not.toContain('data-todo-sort')
    expect(source).not.toContain('bu.todo.sort')
    expect(source).not.toContain('conditions.sort')
  })

  it('new todo is a button opening a dialog around TodoForm', () => {
    expect(source).toContain('data-todo-new')
    expect(source).toContain('<ui.Button')
    expect(source).toContain('<ui.Dialog')
    expect(source).toContain('data-todo-new-dialog')
    expect(source).toContain('<ui.DialogTitle>{t(\'bu.panel.todo.new\')}</ui.DialogTitle>')
    expect(source).toContain('<TodoForm')
    expect(source.indexOf('<TodoForm')).toBeGreaterThan(source.indexOf('data-todo-new-dialog'))
    expect(source).not.toContain('<details')
    expect(source).not.toContain('summary')
  })

  it('option order matches the contract', () => {
    expect(source).toContain('LIST_STATUS_OPTIONS.map')
    expect(source).toContain("{ value: ALL_VALUE, label: t('bu.todo.filter.all') }")
    expect(source).toContain("...['P0', 'P1', 'P2', 'P3'].map((p) => ({ value: p, label: t(`bu.todo.priority.${p}`) }))")
    expect(source).toContain("{ value: 'unset', label: t('bu.todo.filter.unset') }")
  })
})
