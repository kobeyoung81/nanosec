// The workbench panel is pinned against its source: the package has no DOM,
// so the structure the acceptance checks rely on is asserted as text.
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./panels.tsx', import.meta.url)), 'utf8')
const read = (rel: string) => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8')

const historyStart = source.indexOf('{isHistory(selected.state) ? (')
const historyBranch = source.slice(historyStart, source.indexOf(') : (', historyStart))
const detailStart = source.indexOf('const runDetail = (')
const detailSource = source.slice(detailStart)
const stripAt = detailSource.indexOf('<StageStrip')

describe('workbench partition mounting', () => {
  it('mounts both list panes and both detail panes', () => {
    for (const marker of ['data-partition-pane="todo"', 'data-partition-pane="run"', 'data-partition-detail="todo"', 'data-partition-detail="run"']) {
      expect(source).toContain(marker)
    }
  })

  it('hides the inactive pane instead of unmounting it', () => {
    // `hidden` (display:none) keeps children mounted and out of the tab order.
    expect(source).toMatch(/data-partition-detail="run"\s*\n\s*className=\{[^}]*'hidden'/)
    expect(source).not.toMatch(/\?\s*todoDetail\s*:\s*runDetail/)
  })

  it('selecting a run shows the current stage detail with no hint', () => {
    expect(source).toContain('activeTaskId(pickedTask')
    expect(source).toContain('<TaskDetail')
    expect(source).toContain('variant="workbench"')
    expect(source).not.toContain('data-run-waiting')
    expect(source).not.toContain('bu.panel.pickTask')
    expect(source).not.toContain('onBack=')
    expect(source).toMatch(/useEffect\(\(\) => \{\s*setPickedTask\(''\)\s*\}, \[selectedRun\]\)/)
    expect(source).toContain('setPickedTask(\'\')')
  })

  it('renders each detail pane child unconditionally', () => {
    // A `{state.partition === 'run' ? runDetail : null}` inside the wrapper
    // would keep the hidden class and still unmount the child, which is the
    // defect this batch fixed (review N4).
    for (const [attr, child] of [
      ['data-partition-detail="todo"', '{todoDetail}'],
      ['data-partition-detail="run"', '{runDetail}'],
    ]) {
      const start = source.indexOf(attr)
      const openEnd = source.indexOf('>', source.indexOf('className', start))
      const close = source.indexOf('</div>', openEnd)
      expect(source.slice(openEnd + 1, close).trim()).toBe(child)
    }
  })
})

describe('workbench header and search placement', () => {
  it('header puts unit, manage and tabs in one wrapping row', () => {
    expect((source.match(/data-workbench-header/g) ?? []).length).toBe(1)
    const header = source.slice(source.indexOf('data-workbench-header'), source.indexOf('{error &&'))
    expect(header).toContain('flex-wrap')
    expect(header.indexOf('<UnitSelect')).toBeGreaterThan(-1)
    expect(header.indexOf('<UnitSelect')).toBeLessThan(header.indexOf('<PartitionTabs'))
    expect(read('../components/workbench/PartitionTabs.tsx')).not.toContain('border-b px-2')
  })

  it('search box sits in the left column top, not in either detail pane', () => {
    expect(source).not.toContain('data-workbench-search')
    expect((read('../components/workbench/SearchRow.tsx').match(/data-workbench-search/g) ?? []).length).toBe(1)
    expect(source.indexOf('<SearchRow')).toBeGreaterThan(-1)
    expect(source.indexOf('<SearchRow')).toBeLessThan(source.indexOf('data-partition-pane="todo"'))
    expect(source.indexOf('<SearchRow')).toBeLessThan(source.indexOf('data-partition-detail="todo"'))
    expect(source).not.toContain('bu.panel.searchAction')
  })

  it('one keyword state feeds both partitions', () => {
    expect(source).toContain('todoDep = JSON.stringify(todoQuery(state))')
    expect(source).toContain('state.keyword')
    expect((source.match(/data-workbench-search/g) ?? []).length).toBe(0)
  })

  it('placeholder follows the active partition', () => {
    expect(source).toContain("state.partition === 'todo' ? t('bu.panel.todo.search') : t('bu.panel.search')")
  })

  it('start entry is passed only for the run partition', () => {
    expect(source).toContain("canStart={state.partition === 'run' && Boolean(unit?.home)}")
    expect(read('../components/workbench/TodoPartition.tsx')).not.toContain('data-bu-start')
  })

  it('empty states are text-only with no second start button', () => {
    const at = source.indexOf('data-bu-panel-empty')
    expect(at).toBeGreaterThan(-1)
    const block = source.slice(at, source.indexOf('</div>', at))
    expect(block).toContain("t('bu.panel.empty')")
    expect(block).toContain("t('bu.panel.neverStarted')")
    expect(block).not.toContain('<Button')
    expect(block).not.toContain('data-bu-start')
    expect(block).not.toContain('bu.panel.start')
  })
})

describe('workbench todo and run controls', () => {
  it('clear calls clearAll from both filter rows', () => {
    expect(source).toContain('data-run-clear')
    expect(source).toContain('onClick={clearAll}')
    expect(source).toContain('onClear={clearAll}')
    expect(read('../components/workbench/TodoPartition.tsx')).toContain('data-todo-clear')
    expect(read('../components/workbench/TodoPartition.tsx')).toContain('onClear')
  })

  it('onCreate resolves true on success so the dialog closes only then', () => {
    expect(source).toContain('const onCreate = async (input: Record<string, unknown>): Promise<boolean>')
    expect(source).toContain('return true')
    expect(source).toContain('return false')
    expect(read('../components/workbench/TodoPartition.tsx')).toContain('if (await onCreate(input)) setCreating(false)')
  })

  it('run list renders RunCard and keeps click selection', () => {
    expect(source).toContain('<RunCard')
    expect(source).toContain('setSelection(afterPick(run.id))')
  })

  it('run state filter uses the shared select with four unchanged options', () => {
    expect(source).toContain('data-run-filter="state"')
    expect(source).toContain('ariaLabel={t(\'bu.panel.filter.label\')}')
    expect(source).toContain("{ value: 'running', label: t('bu.panel.filter.running') }")
    expect(source).toContain("{ value: 'completed', label: t('bu.panel.filter.completed') }")
    expect(source).toContain("{ value: 'cancelled', label: t('bu.panel.filter.cancelled') }")
    expect(source).toContain("{ value: 'all', label: t('bu.panel.filter.all') }")
    expect(source).not.toContain('<select')
  })

  it('titleByKey stores trimmed titles only', () => {
    expect(source).toContain("(task.title ?? '').trim()")
    expect(source).not.toContain('task.title || task.id')
  })

  it('stage strip sits below the scrollable task detail', () => {
    expect(detailSource).toContain('flex min-h-0 flex-1 flex-col overflow-hidden')
    expect(stripAt).toBeGreaterThan(-1)
    expect(detailSource.slice(0, stripAt)).toContain('overflow-y-auto')
    expect(detailSource).toContain('<StageStrip')
    expect(detailSource).toContain('onPick={setPickedTask}')
  })

  it('history runs keep the task table and have no stage strip', () => {
    expect(historyBranch).toContain('data-run-history')
    expect(historyBranch).toContain("t('bu.console.design.task')")
    expect(historyBranch).not.toContain("t('bu.console.design.key')")
    expect(historyBranch).toContain("t('bu.console.col.state')")
    expect(historyBranch).toContain('data-history-task')
    expect(historyBranch).not.toContain('StageStrip')
    expect(historyBranch).not.toContain('TaskDetail')
    expect(historyBranch).not.toContain('data-task-strip')
  })

  it('workbench passes variant workbench', () => {
    expect(source).toContain('variant="workbench"')
    const page = read('./page.tsx')
    const call = page.slice(page.indexOf('<TaskDetail'))
    expect(call.slice(0, call.indexOf('/>'))).not.toContain('variant')
  })

  it('workbench files contain no native select', () => {
    for (const rel of [
      '../plugin/panels.tsx',
      '../components/workbench/UnitSelect.tsx',
      '../components/workbench/SearchRow.tsx',
      '../components/workbench/TodoPartition.tsx',
      '../components/todo/TodoForm.tsx',
      '../components/todo/TodoDetail.tsx',
      '../components/StartRunDialog.tsx',
    ]) {
      expect(read(rel), rel).not.toContain('<select')
    }
  })
})

describe('workbench cron partition wiring', () => {
  it('mounts the cron list pane and detail pane unconditionally', () => {
    for (const marker of ['data-partition-pane="cron"', 'data-partition-detail="cron"']) {
      expect(source).toContain(marker)
    }
    const start = source.indexOf('data-partition-detail="cron"')
    const openEnd = source.indexOf('>', source.indexOf('className', start))
    const close = source.indexOf('</div>', openEnd)
    expect(source.slice(openEnd + 1, close).trim()).toBe('{cronDetail}')
    const paneStart = source.indexOf('data-partition-pane="cron"')
    const paneOpenEnd = source.indexOf('>', source.indexOf('className', paneStart))
    expect(source.slice(paneOpenEnd + 1, paneOpenEnd + 40)).toContain('<CronPartition')
  })

  it('the cron list is fetched on first entry only and never depends on the unit', () => {
    expect(source).toContain("if (state.partition !== 'cron' || cronStarted.current) return")
    expect(source).toContain('cronStarted.current = true')
    expect(source).toContain('cronApi.list()')
    expect(source).toContain('cronApi.agents()')
    expect(source).toContain('cronLoaded ? cronTasks.length : undefined')
    expect(source).not.toContain('Promise.all([cronApi.list(), cronApi.agents(), todoApi')
    // A failed first load clears the guard so the next entry retries (N2).
    expect(source).toContain('cronStarted.current = false')
  })

  it('the unit selector is disabled on the cron partition', () => {
    expect(source).toContain("disabled={state.partition === 'cron'}")
    const unit = read('../components/workbench/UnitSelect.tsx')
    expect(unit).toContain('disabled?: boolean')
    expect(unit).toContain('disabled={disabled}')
    expect(unit).toContain('selected && !disabled')
  })

  it('create/update/delete/toggle go through the cron client and keep the server error message', () => {
    expect(source).toContain('cronApi.create(input)')
    expect(source).toContain('cronApi.update(cronSelected, input)')
    expect(source).toContain('cronApi.remove(cronSelected)')
    expect(source).toContain('cronApi.enable(cronSelected)')
    expect(source).toContain('cronApi.disable(cronSelected)')
    expect(source).toContain('setCronError(cronErrorMessage(err, t))')
    expect(source).toContain("t('bu.cron.deleteConfirm')")
  })
})

describe('run detail header leads with the workflow name', () => {
  it('shows the name first and the instance id as a small second line', () => {
    const header = detailSource.slice(0, detailSource.indexOf('data-run-history'))
    expect(header).toContain('runFlowLabel(selected)')
    expect(header).toContain('<span className="text-sm font-medium">{runFlowLabel(selected)}</span>')
    expect(header).toContain('<span className="font-mono text-xs text-muted-foreground">{selected.id}</span>')
    expect(header.indexOf('runFlowLabel(selected)')).toBeLessThan(header.indexOf('{selected.id}'))
    expect(header).toContain('data-run-last-activity')
    expect(header).toContain('{selected.done ?? 0}/{selected.total ?? 0}')
  })
})

describe('history task table leads with the task name', () => {
  it('shows the task name on top and its key below, with no key header', () => {
    expect(historyBranch).not.toContain("t('bu.console.design.key')")
    expect(historyBranch).toContain("t('bu.console.design.task')")
    expect(historyBranch).toContain('<div className="text-sm">{titleByKey.get(task.key) || task.key}</div>')
    expect(historyBranch).toContain('<div className="font-mono text-xs text-muted-foreground">{task.key}</div>')
    expect(historyBranch.indexOf('titleByKey.get(task.key)')).toBeLessThan(historyBranch.indexOf('{task.key}</div>'))
    expect(historyBranch).toContain('data-history-task={task.key}')
  })
})

describe('stalled badge and last activity wiring', () => {
  it('labels stalled task chips/rows with the stalled state key and shows last activity when present', () => {
    expect(source).toContain('taskStateLabel(task.state, task.stalled)')
    expect(source).toContain('data-run-last-activity')
    expect(source).toContain("t('bu.task.lastActivity')")
    expect(source).not.toContain('bu.taskState.${task.state}')
  })
})
