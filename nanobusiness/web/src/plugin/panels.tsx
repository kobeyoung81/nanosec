import { useEffect, useMemo, useState } from 'react'
import type { CSSProperties } from 'react'
import './styles'
import { setBuToken } from '../lib/fetch'
import { setTranslator } from '../i18n'
import { buApi } from '../lib/buApi'
import type { InstanceTask } from '../lib/buApi'
import { timeText } from '../lib/buData'
import { taskStateLabel } from '../lib/buStatus'
import {
  afterClear,
  afterPage,
  afterPick,
  emptySelection,
  fallbackFilter,
  isActionable,
  isHistory,
  neverStarted as noInstances,
  pickCurrent,
  runBadge,
  taskTone,
  type RunSelection,
} from '../lib/panelTasks'
import { clampSplitWidth, readSplitWidth, writeSplitWidth } from '../lib/panelLayout'
import { useBuResource } from '../hooks/useBuResource'
import { useVisiblePoll } from '../hooks/useVisiblePoll'
import type { PanelContext } from '../contract'
import { StartRunDialog } from '../components/StartRunDialog'
import { SplitHandle } from '../components/SplitHandle'
import { TaskDetail } from '../components/TaskDetail'
import { TaskProcess } from '../components/TaskProcess'
import { TodoDetail } from '../components/todo/TodoDetail'
import { PartitionTabs } from '../components/workbench/PartitionTabs'
import { UnitSelect } from '../components/workbench/UnitSelect'
import { TodoPartition } from '../components/workbench/TodoPartition'
import { todoApi, type ApiBatch, type ApiChange, type ApiTodo, type ApiUnit } from '../lib/todoApi'
import { todoErrorMessage } from '../lib/todoData'
import { readSelectedUnit, resolveUnit, writeSelectedUnit } from '../lib/unitSelection'
import {
  clearConditions,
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
  const { Badge, Button, Skeleton, Table, TableHeader, TableBody, TableRow, TableHead, TableCell } = ui

  const [state, setState] = useState(defaultWorkbenchState)
  const [units, setUnits] = useState<ApiUnit[]>([])
  const [unit, setUnit] = useState<ApiUnit | undefined>()
  const [queryInput, setQueryInput] = useState('')
  const [todoPage, setTodoPage] = useState(0)
  const [runPage, setRunPage] = useState(0)
  const [detail, setDetail] = useState<{ todo: ApiTodo; changes: ApiChange[] } | null>(null)
  const [batches, setBatches] = useState<ApiBatch[]>([])
  const [selection, setSelection] = useState<RunSelection>(emptySelection)
  const [selectedTask, setSelectedTask] = useState('')
  const [starting, setStarting] = useState(false)
  const [fallbackDone, setFallbackDone] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [split, setSplit] = useState(() => readSplitWidth())
  const [containerWidth, setContainerWidth] = useState(0)
  const [gridEl, setGridEl] = useState<HTMLDivElement | null>(null)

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
      if (task.id) map.set(task.id, task.title || task.id)
    }
    return map
  }, [instance.data])
  const current = pickCurrent(tasks)
  const currentActionable = Boolean(current && isActionable(current.state))
  // Opening an instance shows the task list, not a task: the AC's "先显示该实例
  // 的 N 个任务" comes before any detail. Only a task that disappears (an action
  // moved the instance on) clears the selection.
  useEffect(() => {
    if (!selectedTask) return
    if (!tasks.some((task) => task.id === selectedTask)) setSelectedTask('')
  }, [tasks, selectedTask])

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

  const onCreate = async (input: Record<string, unknown>) => {
    if (!unit) return
    setBusy(true)
    try {
      await todoApi.create({ org: unit.org_id, bu: unit.bu_id }, input)
      todos.reload()
    } catch (err) {
      report(err)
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

  const toneClass = (taskState: string) => {
    const tone = taskTone(taskState)
    if (tone === 'current') return 'border-primary bg-primary-weak font-semibold'
    if (tone === 'done') return 'opacity-60 line-through decoration-1'
    if (tone === 'waiting') return 'border-dashed opacity-80'
    return 'border-dashed opacity-50'
  }

  const renderBadge = (run: { state?: string; taskState?: string; taskStalled?: boolean; code?: string }) => {
    const badge = runBadge(run)
    return (
      <Badge variant={badge.variant} className={run.state === 'cancelled' ? 'opacity-70' : undefined}>
        {badge.label.kind === 'i18n' ? t(badge.label.key) : badge.label.text}
      </Badge>
    )
  }

  const selected = runRows.find((run) => run.id === selectedRun)
  const changeFilter = (next: string) => {
    setSelection(afterClear())
    setState((currentState) => ({ ...currentState, run: { state: next as typeof currentState.run.state } }))
    setRunPage(0)
    setSelectedTask('')
  }
  const clearAll = () => {
    setState((current) => clearConditions(current))
    setQueryInput('')
    setTodoPage(0)
    setRunPage(0)
    setDetail(null)
    setSelection(afterClear())
    setSelectedTask('')
  }

  const isNeverStarted = noInstances(runCounts)
  const runList = (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-2 border-b px-2 py-1.5">
        <select
          data-run-filter="state"
          value={state.run.state}
          onChange={(event) => changeFilter(event.target.value)}
          className="h-8 rounded-md border bg-background px-2 text-xs"
        >
          <option value="running">{t('bu.panel.filter.running')}</option>
          <option value="completed">{t('bu.panel.filter.completed')}</option>
          <option value="cancelled">{t('bu.panel.filter.cancelled')}</option>
          <option value="all">{t('bu.panel.filter.all')}</option>
        </select>
      </div>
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
                <Button size="sm" onClick={() => setStarting(true)}>{t('bu.panel.start')}</Button>
              </div>
            )}
            {!runs.loading && !isNeverStarted && runTotal === 0 && (
              <div className="flex flex-col items-start gap-2 p-4 text-xs text-muted-foreground">
                <span>{t('bu.panel.noMatch')}</span>
              </div>
            )}
            {runRows.map((run) => (
              <button
                key={run.id}
                type="button"
                data-run-id={run.id}
                data-run-state={run.state}
                data-selected={run.id === selectedRun ? 'true' : 'false'}
                onClick={() => {
                  setSelection(afterPick(run.id))
                  setSelectedTask('')
                }}
                className={`flex w-full flex-col gap-1 border-b px-3 py-2 text-left ${run.id === selectedRun ? 'bg-primary-weak' : 'hover:bg-accent/40'}`}
              >
                <span className="flex items-center gap-2">
                  <span className="font-mono text-xs text-muted-foreground">{run.id.slice(-8)}</span>
                  <span className="truncate text-xs text-muted-foreground">{run.workflowName || run.flow}</span>
                  {renderBadge(run)}
                </span>
                <span className="truncate text-sm font-medium">{run.task}</span>
                <span className="truncate text-xs text-muted-foreground">{run.age}</span>
                {run.lastActivityAt ? (
                  <span data-run-last-activity="" className="truncate text-xs text-muted-foreground">
                    {t('bu.task.lastActivity')} {timeText(run.lastActivityAt, new Date())}
                  </span>
                ) : null}
              </button>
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

  const runDetail = (
    <div className="flex min-h-0 flex-col overflow-hidden">
      {!selected && <div className="p-4 text-xs text-muted-foreground">{t('bu.panel.selectRun')}</div>}
      {selected && (
        <>
          <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
            <span className="font-mono text-xs">{selected.id}</span>
            <span className="text-sm font-medium">{selected.workflowName || selected.flow}</span>
            {renderBadge(selected)}
            <span className="text-xs text-muted-foreground">{selected.done ?? 0}/{selected.total ?? 0}</span>
            {selected.lastActivityAt ? (
              <span data-run-last-activity="" className="text-xs text-muted-foreground">
                {t('bu.task.lastActivity')} {timeText(selected.lastActivityAt, new Date())}
              </span>
            ) : null}
          </div>
          {isHistory(selected.state) ? (
            <div data-run-history="" className="min-h-0 flex-1 overflow-auto p-3">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('bu.console.design.key')}</TableHead>
                    <TableHead>{t('bu.console.design.task')}</TableHead>
                    <TableHead>{t('bu.console.col.state')}</TableHead>
                    <TableHead>{t('bu.console.col.assignee')}</TableHead>
                    <TableHead>{t('bu.console.col.updated')}</TableHead>
                    <TableHead>{t('bu.task.process.button', { defaultValue: '过程' })}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {tasks.map((task) => (
                    <TableRow key={task.id} data-history-task={task.key} data-task-state={task.state}>
                      <TableCell className="font-mono text-xs">{task.key}</TableCell>
                      <TableCell className="text-xs">{titleByKey.get(task.key) || task.key}</TableCell>
                      <TableCell><Badge variant={task.stalled ? 'danger' : task.state === 'completed' ? 'success' : 'secondary'}>{t(taskStateLabel(task.state, task.stalled))}</Badge></TableCell>
                      <TableCell className="text-xs">{task.assignee ? task.assignee.replace(/^u:/, '').slice(0, 8) : '—'}</TableCell>
                      <TableCell className="text-xs">{task.updated_at?.slice(0, 16).replace('T', ' ') ?? '—'}</TableCell>
                      <TableCell><TaskProcess ctx={ctx} taskId={task.id} workflowId={instance.data?.workflow.id} agentId={task.assignee?.startsWith('agent:') ? task.assignee.slice(6) : undefined} /></TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          ) : (
            <>
              <div data-task-strip="" className="flex flex-wrap gap-1 border-b px-3 py-2">
                {tasks.map((task) => {
                  const actionable = isActionable(task.state)
                  const isCurrent = currentActionable && current?.id === task.id
                  return (
                    <button
                      key={task.id}
                      type="button"
                      data-task-chip={task.key}
                      data-task-current={isCurrent ? 'true' : undefined}
                      data-task-actionable={actionable ? 'true' : 'false'}
                      onClick={() => setSelectedTask(task.id)}
                      className={`rounded-full border px-2 py-0.5 text-xs ${task.id === selectedTask ? 'border-primary' : ''} ${toneClass(task.state)}`}
                    >
                      {task.key} {titleByKey.get(task.key) || ''}
                      <span className="ml-1 text-[10px] opacity-80">{t(taskStateLabel(task.state, task.stalled))}</span>
                    </button>
                  )
                })}
              </div>
              <div className="min-h-0 flex-1 overflow-y-auto">
                {selectedTask ? (
                  <TaskDetail
                    ctx={ctx}
                    taskId={selectedTask}
                    onBack={() => setSelectedTask('')}
                    onChanged={() => { instance.reload(); runs.reload() }}
                  />
                ) : (
                  <div data-run-waiting="" className="p-4 text-xs text-muted-foreground">
                    {current
                      ? t('bu.panel.pickTask', { key: current.key, state: t(`bu.taskState.${current.state}`) })
                      : t('bu.panel.noTask')}
                  </div>
                )}
              </div>
            </>
          )}
        </>
      )}
    </div>
  )

  const todoDetail = (
    <div className="min-h-0 overflow-y-auto p-2">
      {detail ? (
        <TodoDetail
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
      <UnitSelect
        units={units}
        selected={unit}
        onSelect={(next) => setUnit(next)}
        onManage={(next) => ctx.navigate(`/business/todos?org_id=${encodeURIComponent(next.org_id)}&bu_id=${encodeURIComponent(next.bu_id)}`)}
        t={t}
      />
      <PartitionTabs partition={state.partition} todoCount={todoTotal} runCount={runTotal} onSwitch={onSwitch} t={t} />
      <div className="flex flex-wrap items-center gap-2 border-b px-2 py-1.5">
        <input
          data-workbench-search=""
          value={queryInput}
          onChange={(event) => setQueryInput(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') setState((current) => ({ ...current, keyword: queryInput }))
          }}
          placeholder={t('bu.panel.search')}
          className="h-8 w-56 rounded-md border bg-background px-2 text-xs"
        />
        <Button size="sm" variant="ghost" onClick={() => setState((current) => ({ ...current, keyword: queryInput }))}>
          {t('bu.panel.searchAction')}
        </Button>
        <Button size="sm" variant="ghost" onClick={clearAll}>{t('bu.panel.clear')}</Button>
        <div className="ml-auto" />
        {unit?.home ? (
          <Button data-bu-start="" size="sm" onClick={() => setStarting(true)}>
            {t('bu.panel.start')}
          </Button>
        ) : null}
      </div>

      {error && <div className="m-2 rounded-md border border-danger/40 p-2 text-xs text-danger">{error}</div>}

      <div
        ref={setGridEl}
        style={{ '--bu-split': `${split}px` } as CSSProperties}
        className="relative grid min-h-0 flex-1 grid-cols-1 md:grid-cols-[var(--bu-split)_minmax(0,1fr)]"
      >
        <div className="flex min-h-0 flex-col md:border-r max-md:max-h-72 max-md:border-b">
          <div
            data-partition-pane="todo"
            className={state.partition === 'todo' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}
          >
            <TodoPartition
              role={unit?.role ?? 'member'}
              conditions={state.todo}
              todos={todoRows}
              total={todoTotal}
              page={todoPage + 1}
              limit={TODO_PAGE_SIZE}
              busy={busy}
              onConditions={onTodoConditions}
              onOpen={openTodo}
              onPage={(delta) => setTodoPage((current) => Math.max(0, current + delta))}
              onCreate={onCreate}
              t={t}
            />
          </div>
          <div
            data-partition-pane="run"
            className={state.partition === 'run' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}
          >
            {runList}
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
        </div>
        <SplitHandle
          width={split}
          containerWidth={containerWidth}
          onChange={setSplit}
          label={t('bu.panel.splitLabel')}
          hint={t('bu.panel.splitHint')}
        />
      </div>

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
