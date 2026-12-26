// The workbench panel is pinned against its source: the package has no DOM,
// so the structure the acceptance checks rely on is asserted as text.
import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./panels.tsx', import.meta.url)), 'utf8')
const read = (rel: string) => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8')
const exists = (rel: string) => existsSync(fileURLToPath(new URL(rel, import.meta.url)))

const runListStart = source.indexOf('const runList = (')
const runListSource = source.slice(runListStart, source.indexOf('const selectedCron', runListStart))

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

  it('selecting a run shows the shared detail with no hint', () => {
    expect(source).toContain('activeTaskId(pickedTask')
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

describe('workbench header and shared controls', () => {
  it('header drops the unit selector', () => {
    expect(source).not.toContain('<UnitSelect')
    expect(source).not.toContain('data-unit-select')
    expect(source).not.toContain('bu.panel.unit.label')
    expect(exists('../components/workbench/UnitSelect.tsx')).toBe(false)
    expect(exists('../components/workbench/UnitSelect.test.ts')).toBe(false)
    // The remembered-unit resolution (D-1) stays: only the picker is gone.
    expect(source).toContain('resolveUnit(')
    expect(source).toContain('readSelectedUnit(')
    expect(read('../components/workbench/WorkbenchActions.tsx')).toContain('data-manage')
  })

  it('header order is tabs, filters, actions', () => {
    expect((source.match(/data-workbench-header/g) ?? []).length).toBe(1)
    const header = source.slice(source.indexOf('data-workbench-header'), source.indexOf('{error &&'))
    expect(header).toContain('flex-wrap')
    expect(header.indexOf('<PartitionTabs')).toBeGreaterThan(-1)
    expect(header.indexOf('<PartitionTabs')).toBeLessThan(header.indexOf('<WorkbenchFilters'))
    expect(header.indexOf('<WorkbenchFilters')).toBeLessThan(header.indexOf('<WorkbenchActions'))
    expect(read('../components/workbench/PartitionTabs.tsx')).not.toContain('border-b px-2')
  })

  it('header is one wrapping row of three segments', () => {
    const header = source.slice(source.indexOf('data-workbench-header'), source.indexOf('{error &&'))
    expect(header).toContain('flex-wrap')
    expect(header).toContain('<WorkbenchFilters')
    expect(header).toContain('<WorkbenchActions')
    const filters = read('../components/workbench/WorkbenchFilters.tsx')
    const actions = read('../components/workbench/WorkbenchActions.tsx')
    expect(filters).toContain('max-sm:order-3')
    expect(filters).toContain('max-sm:basis-full')
    expect(actions).toContain('min-w-[136px]')
    expect(actions).toContain('min-w-[64px] max-w-[240px] flex-1')
  })

  it('one search box in the header only', () => {
    expect((source.match(/data-workbench-search/g) ?? []).length).toBe(0)
    expect((read('../components/workbench/WorkbenchActions.tsx').match(/data-workbench-search/g) ?? []).length).toBe(1)
    expect(exists('../components/workbench/SearchRow.tsx')).toBe(false)
    expect(exists('../components/workbench/SearchRow.test.ts')).toBe(false)
    expect(source).not.toContain('<SearchRow')
    const todo = read('../components/workbench/TodoPartition.tsx')
    for (const gone of ['data-todo-state-filter', 'data-todo-priority', 'data-todo-view', 'data-todo-new', '<ui.Dialog']) {
      expect(todo, gone).not.toContain(gone)
    }
  })

  it('narrow header wraps the filter row', () => {
    const header = source.slice(source.indexOf('data-workbench-header'), source.indexOf('{error &&'))
    expect(header).toContain('flex-wrap')
    const filters = read('../components/workbench/WorkbenchFilters.tsx')
    expect(filters).toContain('max-sm:order-3')
    expect(filters).toContain('max-sm:basis-full')
    expect(read('../components/workbench/WorkbenchActions.tsx')).toContain('min-w-[136px]')
  })

  it('one keyword state feeds both partitions', () => {
    expect(source).toContain('todoDep = JSON.stringify(todoQuery(state))')
    expect(source).toContain('state.keyword')
    expect((source.match(/data-workbench-search/g) ?? []).length).toBe(0)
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

  it('the unit-less notice sits at the top of the left column', () => {
    expect(source).toContain('data-unit-none=""')
    expect(source).toContain("t('bu.panel.unit.none')")
    expect(source).toContain("units.length === 0 && state.partition !== 'cron'")
  })
})

describe('workbench todo and run controls', () => {
  it('clear calls the header clear from the shared filter area only', () => {
    expect(source).not.toContain('data-run-clear')
    expect(source).not.toContain('data-todo-clear')
    expect(source).toContain('onClear={clearAll}')
    expect(source).toContain('clearCurrent(current, current.partition)')
    const filters = read('../components/workbench/WorkbenchFilters.tsx')
    expect(filters).toContain('data-workbench-clear')
    expect(filters).toContain('onClick={onClear}')
  })

  it('onCreate resolves true on success so the dialog closes only then', () => {
    expect(source).toContain('const onCreate = async (input: Record<string, unknown>): Promise<boolean>')
    expect(source).toContain('return true')
    expect(source).toContain('return false')
    expect(source).toContain('if (await onCreate(input)) setTodoCreating(false)')
  })

  it('run list has no filter row', () => {
    expect(runListSource).not.toContain('data-run-filter')
    expect(runListSource).not.toContain('data-run-clear')
    expect(runListSource).toContain('<RunCard')
    expect(runListSource).toContain('setSelection(afterPick(run.id))')
  })

  it('onNew dispatches per partition', () => {
    expect(source).toContain('setTodoCreating(true)')
    expect(source).toContain('setStarting(true)')
    expect(source).toContain('setCronCreating(true)')
    expect(source).not.toContain('data-todo-new=""')
    expect(source).not.toContain('data-cron-new')
    expect(source).not.toContain('data-bu-start')
    expect(source).toContain('data-todo-new-dialog=""')
  })

  it('titleByKey stores trimmed titles only', () => {
    expect(source).toContain("(task.title ?? '').trim()")
    expect(source).not.toContain('task.title || task.id')
  })

  it('run detail hands the stage and the task to the shared RunDetail', () => {
    expect(source).toContain('<RunDetail')
    expect(source).toContain('onPickTask={setPickedTask}')
    expect(source).toContain('activeTask={activeTask}')
    expect(source).toContain('current={current}')
    const detail = read('../components/workbench/RunDetail.tsx')
    expect(detail).toContain('<StageStrip')
    expect(detail).toContain('onPick={onPickTask}')
  })

  it('workbench passes variant workbench from the detail', () => {
    expect(read('../components/workbench/RunDetail.tsx')).toContain('variant="workbench"')
    const page = read('./page.tsx')
    const call = page.slice(page.indexOf('<TaskDetail'))
    expect(call.slice(0, call.indexOf('/>'))).not.toContain('variant')
  })

  it('workbench files contain no native select', () => {
    for (const rel of [
      '../plugin/panels.tsx',
      '../components/workbench/WorkbenchFilters.tsx',
      '../components/workbench/WorkbenchActions.tsx',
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

  it('cron detail gets the selected task', () => {
    expect(source).toContain('const selectedCron = cronTasks.find((task) => task.id === cronSelected) ?? null')
    expect(source).toContain('task={cronCreating ? null : selectedCron}')
    const cron = read('../components/workbench/CronPartition.tsx')
    expect(cron).not.toContain('onCreateNew')
    expect(cron).not.toContain('data-cron-new')
  })

  it('create/update/delete/toggle go through the cron client and keep the server error message', () => {
    expect(source).toContain('cronApi.create(input)')
    expect(source).toContain('cronApi.update(cronSelected, input)')
    expect(source).toContain('cronApi.remove(cronSelected)')
    expect(source).toContain('cronApi.enable(cronSelected)')
    expect(source).toContain('cronApi.disable(cronSelected)')
    expect(source).toContain('setCronError(cronErrorMessage(err, t))')
    expect(source).toContain("t('bu.cron.deleteConfirm')")
    expect(source).toContain('reloadCron(res.task.id)')
  })

  it('manage still opens the backlog page', () => {
    expect(source).toContain('/business/todos?org_id=')
    const actions = read('../components/workbench/WorkbenchActions.tsx')
    expect(actions).toContain('data-manage')
    expect(actions).toContain("aria-label={t('bu.panel.manage')}")
  })

  it('start dialog and todo create action still wired', () => {
    expect(source).toContain('<StartRunDialog')
    expect(source).toContain('onStarted')
    expect(source).toContain('todoApi.create(')
    const filters = read('../components/workbench/WorkbenchFilters.tsx')
    expect(filters).toContain('onTodo({ state:')
    expect(filters).toContain('onTodo({ priority:')
  })
})

describe('stalled badge and last activity wiring', () => {
  it('labels stalled task chips/rows with the stalled state key and shows last activity when present', () => {
    const detail = read('../components/workbench/RunDetail.tsx')
    const list = read('../components/workbench/RunTaskList.tsx')
    expect(list).toContain('taskStateLabel(task.state, task.stalled)')
    expect(detail).toContain('data-run-last-activity')
    expect(detail).toContain("t('bu.task.lastActivity')")
    expect(source).not.toContain('bu.taskState.${task.state}')
  })
})
