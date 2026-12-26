import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./WorkbenchFilters.tsx', import.meta.url)), 'utf8')
const todoStart = source.indexOf("if (partition === 'todo')")
const runStart = source.indexOf("  return (\n    <div data-workbench-filters")
const todoBranch = source.slice(todoStart, runStart)
const runBranch = source.slice(runStart)

describe('workbench shared filters', () => {
  it('todo renders status, priority and view selects', () => {
    expect(todoBranch).toContain('data-todo-state-filter')
    expect(todoBranch).toContain("ariaLabel={t('bu.todo.field.status')}")
    expect(todoBranch).toContain('w-20')
    expect(todoBranch).toContain('data-todo-priority')
    expect(todoBranch).toContain("ariaLabel={t('bu.todo.filter.priority')}")
    expect(todoBranch).toContain('w-[68px]')
    expect(todoBranch).toContain('data-todo-view-select')
    expect(todoBranch).toContain("ariaLabel={t('bu.todo.tabs.label')}")
    expect(todoBranch).toContain('w-[92px]')
    expect(todoBranch).not.toContain('data-run-filter')
    expect(todoBranch).toContain('LIST_STATUS_OPTIONS.map')
  })

  it('run renders the four-option state select only', () => {
    expect(runBranch).toContain('data-run-filter="state"')
    expect(runBranch).toContain("ariaLabel={t('bu.panel.filter.label')}")
    expect(runBranch).toContain('w-24')
    expect(runBranch).toContain("{ value: 'running', label: t('bu.panel.filter.running') }")
    expect(runBranch).toContain("{ value: 'completed', label: t('bu.panel.filter.completed') }")
    expect(runBranch).toContain("{ value: 'cancelled', label: t('bu.panel.filter.cancelled') }")
    expect(runBranch).toContain("{ value: 'all', label: t('bu.panel.filter.all') }")
    expect(runBranch).not.toContain('data-todo-state-filter')
    expect(runBranch).not.toContain('data-todo-priority')
  })

  it('cron renders no filter controls', () => {
    expect(source).toContain("if (partition === 'cron') return null")
  })

  it('filter widths fit the budget', () => {
    expect((source.match(/data-workbench-filters/g) ?? []).length).toBe(2)
    expect(source).toContain('flex shrink-0 items-center gap-1 max-sm:order-3 max-sm:basis-full')
    expect(source).toContain('w-20')
    expect(source).toContain('w-[68px]')
    expect(source).toContain('w-[92px]')
    expect(source).toContain('w-24')
  })

  it('clear is an icon button named by bu.panel.clear', () => {
    expect(source).toContain('data-workbench-clear')
    expect(source).toContain("aria-label={t('bu.panel.clear')}")
    expect(source).toContain("title={t('bu.panel.clear')}")
    expect(source).toContain('onClick={onClear}')
    expect(source).toContain('h-8 w-8')
    expect(source).toContain('aria-hidden="true"')
    expect((source.match(/data-workbench-clear/g) ?? []).length).toBe(1)
  })

  it('todo view select lists the visible views', () => {
    expect(todoBranch).toContain('visibleViews(role)')
    expect(todoBranch).toContain('t(`bu.todo.tab.${view}`)')
    expect(todoBranch).toContain('onTodo({ view })')
  })

  it('run state select calls onRunState', () => {
    expect(runBranch).toContain('onChange={(value) => onRunState(value)}')
  })
})
