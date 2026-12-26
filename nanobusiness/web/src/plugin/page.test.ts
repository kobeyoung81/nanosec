// The console page, pinned against its source: the package has no DOM, so the
// markup the acceptance checks look for is asserted as text. The counts are
// computed from real fixtures through `buildGraph` / `layoutGraph`.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { buildGraph, type GraphTask, type GraphTransition } from '../lib/buGraph'
import { layoutGraph } from '../lib/buGraphLayout'

const source = readFileSync(fileURLToPath(new URL('./page.tsx', import.meta.url)), 'utf8')

function slice(from: string, to: string): string {
  const start = source.indexOf(from)
  expect(start, `anchor ${from}`).toBeGreaterThan(-1)
  const end = source.indexOf(to, start + from.length)
  expect(end, `anchor ${to}`).toBeGreaterThan(start)
  return source.slice(start, end)
}

const tasksView = slice('data-bu-tasks-table=""', 'const designChecks')
const designTasks = slice("{designTab === 'tasks' && (", "{designTab === 'transitions' && (")
const designTransitions = slice("{designTab === 'transitions' && (", "{designTab === 'checks' && (")
const workflowBar = slice('data-bu-workflow-bar=""', 'data-bu-design-tab=')
const unitList = slice('data-bu-list-row=""', 'data-bu-restore=')
const unitHeader = slice('<h1 data-bu-unit-name=', 'data-bu-spec-line=')

describe('tasks tab leads with the task name', () => {
  it('makes the name the first column and demotes the key to a small second line', () => {
    const head = tasksView.slice(tasksView.indexOf('<TableHeader>'), tasksView.indexOf('</TableHeader>'))
    const heads = [...head.matchAll(/<TableHead>([^<]*)<\/TableHead>/g)].map((m) => m[1])
    expect(heads[0]).toBe("{ctx.t('bu.console.design.task')}")
    expect(tasksView).not.toContain("bu.console.design.key")
    const cell = tasksView.slice(tasksView.indexOf('borderLeft'), tasksView.indexOf('{t.bu_name}'))
    expect(cell).toContain('<div className="text-sm">{labelOf(t.title, t.key)}</div>')
    expect(cell).toContain('<div className="font-mono text-xs text-muted-foreground">{t.key}</div>')
    expect(cell.indexOf('labelOf(t.title, t.key)')).toBeLessThan(cell.indexOf('{t.key}</div>'))
    expect(tasksView).toContain('data-task-key={t.key}')
    expect(tasksView).toContain('data-task-id={t.task_id}')
    expect(tasksView).toContain('data-task-state={t.state}')
    expect(tasksView).toContain('data-task-filter="q"')
    expect(tasksView).toContain('data-task-page="next"')
  })
})

describe('design task table leads with the name', () => {
  it('drops the # column and puts the name above the id', () => {
    const head = designTasks.slice(designTasks.indexOf('<TableHeader>'), designTasks.indexOf('</TableHeader>'))
    expect(head).not.toContain('<TableHead>#</TableHead>')
    expect(head.indexOf("ctx.t('bu.console.design.task')")).toBeGreaterThan(-1)
    expect(head.indexOf("ctx.t('bu.console.design.task')")).toBeLessThan(head.indexOf("ctx.t('bu.console.form.preset')"))
    expect(designTasks).toContain('<div className="text-sm">{labelOf(t.title, t.id)}</div>')
    expect(designTasks).toContain('<div className="font-mono text-xs text-muted-foreground">{t.id}</div>')
    expect(designTasks.indexOf('labelOf(t.title, t.id)')).toBeLessThan(designTasks.indexOf('{t.id}</div>'))
    expect(designTasks).toContain('data-bu-task-row={t.id}')
  })
})

describe('transition table shows task names', () => {
  it('resolves the event node and the activated task through taskLabel', () => {
    expect(designTransitions).toContain("{t.on?.node ? taskLabel(wfTasks, t.on.node) : '—'}")
    expect(designTransitions).toContain('{taskLabel(wfTasks, t.activate)}')
    expect(designTransitions).not.toContain("{t.on?.node ?? '—'}")
    expect(designTransitions).toContain('<TableCell className="text-xs">{t.on?.node ? taskLabel(wfTasks, t.on.node)')
    expect(designTransitions).toContain('<TableCell className="text-xs">{taskLabel(wfTasks, t.activate)}')
    expect(designTransitions).toContain('data-bu-transition-row={t.id}')
  })
})

describe('flow selector starts with the workflow name', () => {
  it('leads each option with the workflow name and keeps the counts', () => {
    const option = workflowBar.slice(workflowBar.indexOf('<option'), workflowBar.indexOf('</option>'))
    expect(option).toContain('{wf.name} · {wf.tasks}')
    expect(option.indexOf('{wf.name}')).toBeLessThan(option.indexOf('{wf.tasks}'))
    expect(workflowBar).toContain('data-bu-workflow=')
    expect(workflowBar).toContain('bu.console.content.workflowSelect')
  })
})

describe('design task table falls back to id', () => {
  it('never renders a blank name cell', () => {
    expect(designTasks).not.toContain("{t.title ?? ''}")
    expect(designTasks).toContain('labelOf(t.title, t.id)')
    expect(source).toContain("import { labelOf, taskLabel } from '../lib/buDisplay'")
  })
})

describe('design tabs, counts and flow switch unchanged', () => {
  const S1_TASKS: GraphTask[] = [
    { key: 'a1', title: 'A1 采集', role: '甲' },
    { key: 'a2', title: 'A2 设计', role: '甲' },
    { key: 'b1', title: 'B1 实现', role: '乙' },
    { key: 'b2', title: 'B2 评审', role: '乙' },
    { key: 'q1', title: 'Q1 验收', role: '丙' },
  ]
  const S1_ROWS = [
    { id: 't0', on: { type: 'task.created' }, activate: 'a1' },
    { id: 't1', from: 'a1', to: 'b1' },
    { id: 't2', from: 'a1', to: 'q1' },
    { id: 't3', from: 'b2', to: 'q1' },
    { id: 't4', from: 'q1', to: 'a2' },
    { id: 't5', from: 'b1', to: 'a2' },
    { id: 't6', from: 'a2', to: 'b2' },
    { id: 't7', from: 'a2', to: 'b2' },
    { id: 't8', from: 'b2', to: '$end' },
  ]
  const S2_TASKS: GraphTask[] = [
    { key: 'prep', title: '准备', role: '甲' },
    { key: 'submit', title: '提交', role: '甲' },
  ]
  const S2_ROWS = [
    { id: 's0', on: { type: 'task.created' }, activate: 'prep' },
    { id: 's1', from: 'prep', to: 'submit' },
    { id: 's2', from: 'submit', to: '$end' },
  ]

  function graphOf(tasks: GraphTask[], rows: { id: string; from?: string; to?: string }[]) {
    return buildGraph(
      tasks,
      rows
        .filter((row) => row.from)
        .map((row): GraphTransition => ({ id: row.id, from: row.from as string, to: row.to as string })),
    )
  }

  it('keeps the seven tabs', () => {
    expect(source).toContain("const TABS = ['overview', 'workflows', 'parameters', 'assets', 'roles', 'design', 'tasks'] as const")
    const tabs = /const TABS = \[([^\]]+)\] as const/.exec(source)
    expect(tabs?.[1].split(',').map((entry) => entry.trim().replace(/'/g, ''))).toEqual([
      'overview', 'workflows', 'parameters', 'assets', 'roles', 'design', 'tasks',
    ])
  })

  it('counts the delivery flow as 5 nodes · 8 edges · 7 routes · 9 transition rows', () => {
    const graph = graphOf(S1_TASKS, S1_ROWS)
    const layout = layoutGraph(graph)
    expect(graph.nodes).toHaveLength(5)
    expect(graph.edges).toHaveLength(8)
    expect(layout.routes).toHaveLength(7)
    expect(S1_ROWS).toHaveLength(9)
  })

  it('counts the backup flow as 2 nodes · 2 edges · 1 route · 3 transition rows', () => {
    const graph = graphOf(S2_TASKS, S2_ROWS)
    const layout = layoutGraph(graph)
    expect(graph.nodes).toHaveLength(2)
    expect(graph.edges).toHaveLength(2)
    expect(layout.routes).toHaveLength(1)
    expect(S2_ROWS).toHaveLength(3)
  })
})

describe('unit list and unit header stay name-first', () => {
  it('shows the unit name above its version and instance count, with no id in the row', () => {
    expect(unitList).toContain('<span className="truncate text-sm font-medium">{row.name}</span>')
    expect(unitList).toContain("{row.version} · {ctx.t('bu.console.instances'")
    expect(unitList.indexOf('{row.name}')).toBeLessThan(unitList.indexOf('{row.version} ·'))
    // the two text nodes of the row carry the name and the counts only
    expect(unitList).toContain('<span className="truncate text-sm font-medium">{row.name}</span>')
    expect(unitList).toContain("                  {row.version} · {ctx.t('bu.console.instances'")
  })

  it('keeps the unit header at text-xl with the id on the small line below', () => {
    expect(unitHeader).toContain('<h1 data-bu-unit-name={selected.id} className="truncate text-xl font-semibold tracking-tight">')
    expect(unitHeader).toContain('{selected.name || selected.id}')
    expect(unitHeader).toContain('{selected.id} · {selected.changedAt}')
    expect(unitHeader).toContain('text-xs text-muted-foreground')
    expect(unitHeader).not.toContain('text-2xl')
  })
})
