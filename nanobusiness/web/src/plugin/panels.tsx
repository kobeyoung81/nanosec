import { useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import './styles'
import { setBuToken } from '../lib/fetch'
import { setTranslator } from '../i18n'
import { buApi } from '../lib/buApi'
import type { InstanceTask } from '../lib/buApi'
import {
  activeTaskId,
  afterClear,
  afterPage,
  afterPick,
  emptySelection,
  fallbackFilter,
  neverStarted as noInstances,
  pickCurrent,
  type RunSelection,
} from '../lib/panelTasks'
import { clampSplitWidth, readSplitWidth, writeSplitWidth } from '../lib/panelLayout'
import { useBuResource } from '../hooks/useBuResource'
import { useVisiblePoll } from '../hooks/useVisiblePoll'
import type { PanelContext } from '../contract'
import { StartRunDialog } from '../components/StartRunDialog'
import { SplitHandle } from '../components/SplitHandle'
import { TodoDetail } from '../components/todo/TodoDetail'
import { TodoForm } from '../components/todo/TodoForm'
import { PartitionTabs } from '../components/workbench/PartitionTabs'
import { RunCard } from '../components/workbench/RunCard'
import { RunDetail } from '../components/workbench/RunDetail'
import { TodoPartition } from '../components/workbench/TodoPartition'
import { CronPartition } from '../components/workbench/CronPartition'
import { CronTaskDetail } from '../components/workbench/CronTaskDetail'
import { WorkbenchActions } from '../components/workbench/WorkbenchActions'
import { WorkbenchFilters } from '../components/workbench/WorkbenchFilters'
import { cronApi, cronErrorMessage, normalizeAgents, type ApiAgentRef, type CronTask, type CronWrite } from '../lib/cronApi'
import { todoApi, type ApiBatch, type ApiChange, type ApiTodo, type ApiUnit } from '../lib/todoApi'
import { todoErrorMessage } from '../lib/todoData'
import { readSelectedUnit, resolveUnit, writeSelectedUnit } from '../lib/unitSelection'
import {
  clearCurrent,
  defaultWorkbenchState,
  runQuery,
  switchPartition,
  todoQuery,
  type Partition,
  type TodoConditions,
} from '../lib/workbenchFilters'

type Ui = Record<string, any>
const RUN_PAGE_SIZE = 20
const TODO_PAGE_SIZE = 50

function useHost(ctx: PanelContext) {
  setBuToken(ctx.token)
  setTranslator(ctx.t)
  return ctx.ui as Ui
}

function localStore(): Storage | undefined {
  try {
    return typeof window !== 'undefined' ? window.localStorage : undefined
  } catch {
    return undefined
  }
}

/**
 * The workbench's one business panel, now two partitions of the same work view.
 *
 * A todo is something that has not entered a flow yet, a run is something that
 * has; the same person looks at both while deciding what to do next. The unit
 * selector is the panel's global filter, the search box is shared, and the
 * conditions stay apart: a backlog priority never filters the runs (FR-20).
 *
 * Switching a partition only changes `partition`, so the data effects — whose
 * deps never mention it — do not refetch (AC-40/41, NFR-2).
 */
export function TasksPanel({ ctx }: { ctx: PanelContext }) {
  const ui = useHost(ctx)
  const { Skeleton } = ui

  const [state, setState] = useState(defaultWorkbenchState)
  const [units, setUnits] = useState<ApiUnit[]>([])
  const [unit, setUnit] = useState<ApiUnit | undefined>()
  const [queryInput, setQueryInput] = useState('')
  const [todoPage, setTodoPage] = useState(0)
  const [runPage, setRunPage] = useState(0)
  const [detail, setDetail] = useState<{ todo: ApiTodo; changes: ApiChange[] } | null>(null)
  const [batches, setBatches] = useState<ApiBatch[]>([])
  const [selection, setSelection] = useState<RunSelection>(emptySelection)
  const [pickedTask, setPickedTask] = useState('')
  const [starting, setStarting] = useState(false)
  const [todoCreating, setTodoCreating] = useState(false)
  const [fallbackDone, setFallbackDone] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [split, setSplit] = useState(() => readSplitWidth())
  const [containerWidth, setContainerWidth] = useState(0)
  const [gridEl, setGridEl] = useState<HTMLDivElement | null>(null)
  // The cron partition: account-wide, loaded on first entry only, kept after
  // leaving the partition (design L-26).
  const [cronLoaded, setCronLoaded] = useState(false)
  const [cronTasks, setCronTasks] = useState<CronTask[]>([])
  const [cronAgents, setCronAgents] = useState<ApiAgentRef[]>([])
  const [cronSelected, setCronSelected] = useState('')
  const [cronCreating, setCronCreating] = useState(false)
  const [cronBusy, setCronBusy] = useState(false)
  const [cronError, setCronError] = useState('')
  const cronStarted = useRef(false)

  const selectedRun = selection.selected
  const t = ctx.t
  const report = (err: unknown) => {
    // The service's code is the message (NFR-5): a version conflict has to read
    // in zh-CN with the current rev and the actor, not as an English sentence.
    const message = todoErrorMessage(err, ctx.t)
    setError(message)
    ctx.toast.error(message)
  }

  // Units once: the picker is small and does not change while the panel is open.
  useEffect(() => {
    let alive = true
    todoApi
      .units()
      .then((res) => {
        if (!alive) return
        setUnits(res.units ?? [])
      })
      .catch(report)
    return () => {
      alive = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // The remembered unit, resolved against what the account may open today.
  useEffect(() => {
    if (units.length === 0) return
    const next = resolveUnit(units, readSelectedUnit(localStore(), ctx.userId))
    setUnit((current) => {
      if (current && units.some((u) => u.org_id === current.org_id && u.bu_id === current.bu_id)) return current
      return next
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [units, ctx.userId])

  useEffect(() => {
    if (!unit) return
    writeSelectedUnit(localStore(), ctx.userId, { org: unit.org_id, bu: unit.bu_id })
    setTodoPage(0)
    setRunPage(0)
    setDetail(null)
    setError('')
    setFallbackDone(false)
    todoApi
      .batches({ org: unit.org_id, bu: unit.bu_id })
      .then((res) => setBatches(res.batches ?? []))
      .catch(() => setBatches([]))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [unit?.org_id, unit?.bu_id, ctx.userId])

  // 300ms after the last keystroke the keyword joins the state; the box itself
  // stays responsive and both partitions read the same settled value.
  useEffect(() => {
    const id = setTimeout(() => {
      setState((current) => (current.keyword === queryInput ? current : { ...current, keyword: queryInput }))
      setTodoPage(0)
      setRunPage(0)
    }, 300)
    return () => clearTimeout(id)
  }, [queryInput])

  const todoDep = JSON.stringify(todoQuery(state))
  const todos = useBuResource(
    () =>
      unit
        ? todoApi.list({ org: unit.org_id, bu: unit.bu_id }, { ...todoQuery(state), page: todoPage + 1, limit: TODO_PAGE_SIZE })
        : Promise.resolve(null),
    [unit?.org_id, unit?.bu_id, todoDep, todoPage],
  )
  const runs = useBuResource(
    () =>
      unit && unit.home
        ? buApi.runs({
            buId: unit.bu_id,
            state: state.run.state,
            q: runQuery(state).q,
            limit: RUN_PAGE_SIZE,
            skip: runPage * RUN_PAGE_SIZE,
          })
        : Promise.resolve(null),
    [unit?.org_id, unit?.bu_id, unit?.home, state.run.state, state.keyword, runPage],
  )
  const instance = useBuResource(
    () => (selectedRun ? buApi.instance(selectedRun) : Promise.resolve(null)),
    [selectedRun],
  )
  useVisiblePoll(() => {
    todos.reload()
    if (unit?.home) runs.reload()
    if (selectedRun) instance.reload()
  }, 5000)

  // The list's width is layout, not data: it never joins a fetch dep.
  useEffect(() => {
    if (!gridEl) return
    if (typeof ResizeObserver === 'undefined') {
      setContainerWidth(gridEl.getBoundingClientRect().width)
      return
    }
    const observer = new ResizeObserver((entries) => {
      const width = entries[0]?.contentRect.width
      if (typeof width === 'number') setContainerWidth(width)
    })
    observer.observe(gridEl)
    return () => observer.disconnect()
  }, [gridEl])

  useEffect(() => {
    if (containerWidth > 0) setSplit((w) => clampSplitWidth(w, containerWidth))
  }, [containerWidth])

  useEffect(() => {
    writeSplitWidth(split)
  }, [split])

  // First entry into the cron partition loads the account's tasks and agents
  // once: it does not depend on the unit selector and is not prefetched.
  useEffect(() => {
    if (state.partition !== 'cron' || cronStarted.current) return
    cronStarted.current = true
    Promise.all([cronApi.list(), cronApi.agents()])
      .then(([list, agents]) => {
        setCronTasks(list.tasks ?? [])
        setCronAgents(normalizeAgents(agents))
        setCronLoaded(true)
      })
      .catch((err) => {
        setCronError(cronErrorMessage(err, t))
        // Leave the list unloaded and clear the guard so entering the tab again
        // retries instead of sticking on a failed first load (N2).
        cronStarted.current = false
      })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state.partition])

  const runRows = runs.data?.rows ?? []
  useEffect(() => {
    if (runs.loading) return
    setSelection((current) => afterPage(current, runRows.map((r) => r.id)))
  }, [runRows, runs.loading])

  const tasks: InstanceTask[] = instance.data?.tasks ?? []
  const titleByKey = useMemo(() => {
    const spec = instance.data?.version?.spec
    const map = new Map<string, string>()
    for (const task of spec?.tasks ?? []) {
      if (task.id) map.set(task.id, (task.title ?? '').trim())
    }
    return map
  }, [instance.data])
  const current = pickCurrent(tasks)
  const activeTask = activeTaskId(pickedTask, tasks.map((task) => task.id), current?.id)
  useEffect(() => {
    setPickedTask('')
  }, [selectedRun])

  const runCounts = runs.data?.counts ?? { running: 0, completed: 0, cancelled: 0 }
  // No running instance but history exists: show the history instead of an
  // empty tasks partition. Once per unit, so switching back keeps the choice.
  useEffect(() => {
    if (fallbackDone || !unit?.home) return
    const next = fallbackFilter(runCounts, state.run.state)
    if (!next) return
    setFallbackDone(true)
    setState((current) => ({ ...current, run: { state: next } }))
    setRunPage(0)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [runCounts.running, runCounts.completed, runCounts.cancelled, state.run.state, fallbackDone, unit?.home])

  const todoRows = todos.data?.todos ?? []
  const todoTotal = todos.data?.total ?? 0
  const runTotal = unit?.home ? runs.data?.total ?? 0 : 0

  const openTodo = async (todo: ApiTodo) => {
    try {
      const [fresh, history] = await Promise.all([todoApi.get(todo.id), todoApi.history(todo.id)])
      setDetail({ todo: fresh, changes: history.changes ?? [] })
    } catch (err) {
      report(err)
    }
  }

  const summarize = async (todo: ApiTodo) => {
    await openTodo(todo)
    todos.reload()
  }

  const onTodoConditions = (patch: Partial<TodoConditions>) => {
    setState((current) => ({ ...current, todo: { ...current.todo, ...patch } }))
    setTodoPage(0)
  }

  const onSwitch = (partition: Partition) => {
    setState((current) => switchPartition(current, partition))
  }

  const onCreate = async (input: Record<string, unknown>): Promise<boolean> => {
    if (!unit) return false
    setBusy(true)
    try {
      await todoApi.create({ org: unit.org_id, bu: unit.bu_id }, input)
      todos.reload()
      return true
    } catch (err) {
      report(err)
      return false
    } finally {
      setBusy(false)
    }
  }

  const onEdit = async (patch: Record<string, unknown>) => {
    if (!detail) return
    setBusy(true)
    try {
      const next = await todoApi.edit(detail.todo.id, patch as unknown as Parameters<typeof todoApi.edit>[1])
      await summarize(next)
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  const onDelete = async () => {
    if (!detail) return
    setBusy(true)
    try {
      await todoApi.remove(detail.todo.id)
      setDetail(null)
      todos.reload()
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  const onDeliver = async (name: string, memberIds: string[]) => {
    if (!unit || !detail) return
    setBusy(true)
    try {
      await todoApi.createBatch({ org: unit.org_id, bu: unit.bu_id }, name, memberIds)
      const [fresh, history, batchList] = await Promise.all([
        todoApi.get(detail.todo.id),
        todoApi.history(detail.todo.id),
        todoApi.batches({ org: unit.org_id, bu: unit.bu_id }),
      ])
      setDetail({ todo: fresh, changes: history.changes ?? [] })
      setBatches(batchList.batches ?? [])
      todos.reload()
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  const onAct = async (action: string, input: Record<string, unknown>) => {
    if (!detail) return
    setBusy(true)
    try {
      await todoApi.act(detail.todo.id, action, input)
      await summarize(detail.todo)
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  const selected = runRows.find((run) => run.id === selectedRun)
  const changeFilter = (next: string) => {
    setSelection(afterClear())
    setState((currentState) => ({ ...currentState, run: { state: next as typeof currentState.run.state } }))
    setRunPage(0)
    setPickedTask('')
  }
  const clearAll = () => {
    setState((current) => clearCurrent(current, current.partition))
    setQueryInput('')
    setTodoPage(0)
    setRunPage(0)
    setDetail(null)
    setSelection(afterClear())
    setPickedTask('')
  }
  const onNew = () => {
    if (state.partition === 'todo') {
      setTodoCreating(true)
    } else if (state.partition === 'run') {
      setStarting(true)
    } else {
      setCronCreating(true)
      setCronSelected('')
      setCronError('')
    }
  }

  const isNeverStarted = noInstances(runCounts)
  const runList = (
    <div className="flex min-h-0 flex-1 flex-col">
      {!unit?.home ? (
        <p data-run-unavailable="" className="p-4 text-xs text-muted-foreground">
          {t('bu.panel.crossOrg')}
        </p>
      ) : (
        <>
          <div data-bu-run-list="" className="min-h-0 flex-1 overflow-y-auto">
            {runs.loading && runRows.length === 0 && [0, 1, 2, 3].map((i) => <Skeleton key={i} className="m-2 h-14" />)}
            {!runs.loading && isNeverStarted && (
              <div data-bu-panel-empty="" className="flex flex-col items-start gap-2 p-4 text-xs text-muted-foreground">
                <span className="text-sm font-medium text-foreground">{t('bu.panel.empty')}</span>
                <span>{t('bu.panel.neverStarted')}</span>
              </div>
            )}
            {!runs.loading && !isNeverStarted && runTotal === 0 && (
              <div className="flex flex-col items-start gap-2 p-4 text-xs text-muted-foreground">
                <span>{t('bu.panel.noMatch')}</span>
              </div>
            )}
            {runRows.map((run) => (
              <RunCard
                key={run.id}
                ui={ui}
                run={run}
                selected={run.id === selectedRun}
                onPick={() => {
                  setSelection(afterPick(run.id))
                  setPickedTask('')
                }}
                t={t}
              />
            ))}
          </div>
          <div data-bu-run-pager="" className="flex items-center justify-between border-t px-3 py-1.5 text-xs text-muted-foreground">
            <span>
              {t('bu.panel.pageInfo', {
                from: runTotal === 0 ? 0 : runPage * RUN_PAGE_SIZE + 1,
                to: Math.min((runPage + 1) * RUN_PAGE_SIZE, runTotal),
                total: runTotal,
              })}
            </span>
            <span className="flex gap-2">
              <button
                type="button"
                data-run-page="prev"
                disabled={runPage === 0}
                onClick={() => {
                  setRunPage(Math.max(0, runPage - 1))
                  setSelection((s) => ({ ...s, selected: '' }))
                  setPickedTask('')
                }}
              >
                {t('bu.panel.prev')}
              </button>
              <button
                type="button"
                data-run-page="next"
                disabled={(runPage + 1) * RUN_PAGE_SIZE >= runTotal}
                onClick={() => {
                  setRunPage(runPage + 1)
                  setSelection((s) => ({ ...s, selected: '' }))
                  setPickedTask('')
                }}
              >
                {t('bu.panel.next')}
              </button>
            </span>
          </div>
        </>
      )}
    </div>
  )

  const selectedCron = cronTasks.find((task) => task.id === cronSelected) ?? null

  const reloadCron = async (keepId?: string) => {
    const res = await cronApi.list()
    setCronTasks(res.tasks ?? [])
    if (keepId !== undefined) setCronSelected(keepId)
  }

  const onCronSave = async (input: CronWrite): Promise<boolean> => {
    setCronBusy(true)
    setCronError('')
    try {
      if (cronCreating) {
        const res = await cronApi.create(input)
        setCronCreating(false)
        await reloadCron(res.task.id)
      } else if (cronSelected) {
        const res = await cronApi.update(cronSelected, input)
        setCronTasks((list) => list.map((task) => (task.id === res.task.id ? res.task : task)))
      }
      return true
    } catch (err) {
      setCronError(cronErrorMessage(err, t))
      return false
    } finally {
      setCronBusy(false)
    }
  }

  const onCronDelete = async () => {
    if (!cronSelected) return
    if (typeof window !== 'undefined' && !window.confirm(t('bu.cron.deleteConfirm'))) return
    setCronBusy(true)
    setCronError('')
    try {
      await cronApi.remove(cronSelected)
      setCronSelected('')
      await reloadCron('')
    } catch (err) {
      setCronError(cronErrorMessage(err, t))
    } finally {
      setCronBusy(false)
    }
  }

  const onCronToggle = async (enabled: boolean) => {
    if (!cronSelected) return
    setCronBusy(true)
    setCronError('')
    try {
      const res = enabled ? await cronApi.enable(cronSelected) : await cronApi.disable(cronSelected)
      setCronTasks((list) => list.map((task) => (task.id === res.task.id ? res.task : task)))
    } catch (err) {
      setCronError(cronErrorMessage(err, t))
    } finally {
      setCronBusy(false)
    }
  }

  const cronDetail = (
    <CronTaskDetail
      ui={ui}
      task={cronCreating ? null : selectedCron}
      creating={cronCreating}
      agents={cronAgents}
      busy={cronBusy}
      error={cronError}
      onSave={onCronSave}
      onDelete={onCronDelete}
      onToggle={onCronToggle}
      t={t}
    />
  )

  const runDetail = (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {!selected && <div className="p-4 text-xs text-muted-foreground">{t('bu.panel.selectRun')}</div>}
      {selected && (
        <RunDetail
          ctx={ctx}
          ui={ui}
          run={selected}
          instance={instance.data ?? null}
          tasks={tasks}
          titleByKey={titleByKey}
          current={current}
          activeTask={activeTask}
          onPickTask={setPickedTask}
          onChanged={() => {
            instance.reload()
            runs.reload()
          }}
          t={t}
        />
      )}
    </div>
  )

  const todoDetail = (
    <div className="min-h-0 overflow-y-auto p-2">
      {detail ? (
        <TodoDetail
          ui={ui}
          todo={detail.todo}
          changes={detail.changes}
          busy={busy}
          onClose={() => setDetail(null)}
          onAct={onAct}
          onEdit={onEdit}
          onDelete={onDelete}
          batches={batches}
          deliverCandidates={todoRows.filter((row) => row.id !== detail.todo.id && row.status === 'schedulable' && !row.batch_id)}
          onDeliver={onDeliver}
          t={t}
        />
      ) : (
        <p data-panel-hint="" className="p-4 text-xs text-muted-foreground">{t('bu.panel.selectTodo')}</p>
      )}
    </div>
  )

  return (
    <div data-bu-face="task-panel" className="flex h-full min-h-0 flex-col text-sm">
      {/* Header budget (L-2): at 682px (content 666) the worst case — English
          labels with 3-digit counts, backlog filters (284), actions and a 64px
          search floor — is 656.5px; 9.5px is all the slack there is. */}
      <div data-workbench-header="" className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b px-2 py-1.5">
        <PartitionTabs
          partition={state.partition}
          todoCount={todoTotal}
          runCount={runTotal}
          cronCount={cronLoaded ? cronTasks.length : undefined}
          onSwitch={onSwitch}
          t={t}
        />
        <WorkbenchFilters
          ui={ui}
          partition={state.partition}
          role={unit?.role ?? 'member'}
          todo={state.todo}
          runState={state.run.state}
          onTodo={onTodoConditions}
          onRunState={changeFilter}
          onClear={clearAll}
          t={t}
        />
        <WorkbenchActions
          ui={ui}
          partition={state.partition}
          unit={unit}
          query={queryInput}
          onQuery={setQueryInput}
          onEnter={() => setState((current) => ({ ...current, keyword: queryInput }))}
          onNew={onNew}
          onManage={() => {
            if (!unit) return
            ctx.navigate(`/business/todos?org_id=${encodeURIComponent(unit.org_id)}&bu_id=${encodeURIComponent(unit.bu_id)}`)
          }}
          t={t}
        />
      </div>
      {error && <div className="m-2 rounded-md border border-danger/40 p-2 text-xs text-danger">{error}</div>}

      <div
        ref={setGridEl}
        style={{ '--bu-split': `${split}px` } as CSSProperties}
        className="relative grid min-h-0 flex-1 grid-cols-1 md:grid-cols-[var(--bu-split)_minmax(0,1fr)]"
      >
        <div className="flex min-h-0 flex-col md:border-r max-md:max-h-72 max-md:border-b">
          {units.length === 0 && state.partition !== 'cron' && (
            <p data-unit-none="" className="border-b px-2 py-1.5 text-xs text-muted-foreground">
              {t('bu.panel.unit.none')}
            </p>
          )}
          <div
            data-partition-pane="todo"
            className={state.partition === 'todo' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}
          >
            <TodoPartition
              conditions={state.todo}
              todos={todoRows}
              total={todoTotal}
              page={todoPage + 1}
              limit={TODO_PAGE_SIZE}
              onOpen={openTodo}
              onPage={(delta) => setTodoPage((current) => Math.max(0, current + delta))}
              t={t}
            />
          </div>
          <div
            data-partition-pane="run"
            className={state.partition === 'run' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}
          >
            {runList}
          </div>
          <div
            data-partition-pane="cron"
            className={state.partition === 'cron' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}
          >
            <CronPartition
              ui={ui}
              tasks={cronTasks}
              agents={cronAgents}
              selectedId={cronSelected}
              loading={!cronLoaded}
              onPick={(task) => {
                setCronCreating(false)
                setCronSelected(task.id)
                setCronError('')
              }}
              t={t}
            />
          </div>
        </div>
        <div className="flex min-h-0 flex-col overflow-hidden">
          <div
            data-partition-detail="todo"
            className={state.partition === 'todo' ? 'flex min-h-0 flex-1 flex-col overflow-hidden' : 'hidden'}
          >
            {todoDetail}
          </div>
          <div
            data-partition-detail="run"
            className={state.partition === 'run' ? 'flex min-h-0 flex-1 flex-col overflow-hidden' : 'hidden'}
          >
            {runDetail}
          </div>
          <div
            data-partition-detail="cron"
            className={state.partition === 'cron' ? 'flex min-h-0 flex-1 flex-col overflow-hidden' : 'hidden'}
          >
            {cronDetail}
          </div>
        </div>
        <SplitHandle
          width={split}
          containerWidth={containerWidth}
          onChange={setSplit}
          label={t('bu.panel.splitLabel')}
          hint={t('bu.panel.splitHint')}
        />
      </div>

      <ui.Dialog open={todoCreating} onOpenChange={(open: boolean) => setTodoCreating(open)}>
        <ui.DialogContent data-todo-new-dialog="" className="sm:max-w-lg">
          <ui.DialogHeader>
            <ui.DialogTitle>{t('bu.panel.todo.new')}</ui.DialogTitle>
          </ui.DialogHeader>
          <TodoForm
            ui={ui}
            busy={busy}
            onSubmit={async (input) => {
              if (await onCreate(input)) setTodoCreating(false)
            }}
            t={t}
          />
        </ui.DialogContent>
      </ui.Dialog>

      <StartRunDialog
        ctx={ctx}
        open={starting}
        onClose={() => setStarting(false)}
        onStarted={(workflowId) => {
          setStarting(false)
          changeFilter('running')
          if (workflowId) setSelection(afterPick(workflowId))
          runs.reload()
        }}
      />
    </div>
  )
}
