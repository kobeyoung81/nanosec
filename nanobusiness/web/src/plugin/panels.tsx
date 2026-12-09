import { useEffect, useMemo, useState } from 'react'
import type { CSSProperties } from 'react'
import './styles'
import { setBuToken } from '../lib/fetch'
import { setTranslator } from '../i18n'
import { buApi } from '../lib/buApi'
import type { InstanceTask } from '../lib/buApi'
import {
  afterClear,
  afterPage,
  afterPick,
  emptySelection,
  isActionable,
  isHistory,
  pickCurrent,
  runBadge,
  fallbackFilter,
  neverStarted as noInstances,
  taskTone,
  type PanelFilter,
  type RunSelection,
} from '../lib/panelTasks'
import {
  clampSplitWidth,
  readSplitWidth,
  writeSplitWidth,
} from '../lib/panelLayout'
import { useBuResource } from '../hooks/useBuResource'
import { useVisiblePoll } from '../hooks/useVisiblePoll'
import type { PanelContext } from '../contract'
import { StartRunDialog } from '../components/StartRunDialog'
import { SplitHandle } from '../components/SplitHandle'
import { TaskDetail } from '../components/TaskDetail'
import { TaskProcess } from '../components/TaskProcess'

type Ui = Record<string, any>
const PAGE_SIZE = 20

function useHost(ctx: PanelContext) {
  setBuToken(ctx.token)
  setTranslator(ctx.t)
  return ctx.ui as Ui
}

/**
 * The workbench's one business panel: the instance list, and what to do inside
 * one instance.
 *
 * The left column is instances (JIRA-style: state filter, search, paging) and can
 * be dragged narrower or wider. The right column shows every task of the selected
 * instance; the current one — ready or in progress — is highlighted and selected
 * by default, while inactive tasks stay visible but cannot be clicked. A finished
 * or cancelled instance shows its task history read-only.
 */
export function TasksPanel({ ctx }: { ctx: PanelContext }) {
  const ui = useHost(ctx)
  const { Badge, Button, Skeleton, Table, TableHeader, TableBody, TableRow, TableHead, TableCell } = ui
  const [filter, setFilter] = useState<PanelFilter>('running')
  const [queryInput, setQueryInput] = useState('')
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(0)
  const [selection, setSelection] = useState<RunSelection>(emptySelection)
  const selectedRun = selection.selected
  const [selectedTask, setSelectedTask] = useState('')
  const [starting, setStarting] = useState(false)
  const [split, setSplit] = useState(() => readSplitWidth())
  const [containerWidth, setContainerWidth] = useState(0)
  const [gridEl, setGridEl] = useState<HTMLDivElement | null>(null)
  const [fallbackDone, setFallbackDone] = useState(false)

  const runs = useBuResource(
    () => buApi.runs({ state: filter, q: query || undefined, limit: PAGE_SIZE, skip: page * PAGE_SIZE }),
    [filter, query, page],
  )
  const instance = useBuResource(
    () => (selectedRun ? buApi.instance(selectedRun) : Promise.resolve(null)),
    [selectedRun],
  )
  useVisiblePoll(() => {
    runs.reload()
    if (selectedRun) instance.reload()
  }, 5000)

  const counts = runs.data?.counts ?? { running: 0, completed: 0, cancelled: 0 }
  const rows = runs.data?.rows ?? []
  const total = runs.data?.total ?? 0

  // The list's width is layout, not data: it must never join the fetch deps.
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

  // No running instance but history exists: show the history instead of an empty
  // panel. Only once; a user who switches back keeps their choice.
  useEffect(() => {
    if (fallbackDone) return
    const next = fallbackFilter(counts, filter)
    if (next) {
      setFallbackDone(true)
      setFilter(next)
      setPage(0)
    }
  }, [counts, filter, fallbackDone])

  // A page is in: settle the selection. `afterPage` keeps a cleared list cleared
  // for as long as the reader leaves it alone, so a stale page or a poll cannot
  // put the first row back.
  useEffect(() => {
    if (runs.loading) return
    setSelection((current) => afterPage(current, rows.map((r) => r.id)))
  }, [rows, runs.loading])

  const selected = rows.find((r) => r.id === selectedRun)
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

  useEffect(() => {
    if (!currentActionable) {
      if (selectedTask) setSelectedTask('')
      return
    }
    if (!tasks.some((t) => t.id === selectedTask && isActionable(t.state))) {
      setSelectedTask(current?.id ?? '')
    }
  }, [tasks, current, currentActionable, selectedTask])

  const isNeverStarted = noInstances(counts)
  const filteredEmpty = !isNeverStarted && total === 0

  const changeFilter = (next: PanelFilter) => {
    setSelection(afterClear())
    setFilter(next)
    setPage(0)
    setSelectedTask('')
  }
  const applySearch = () => {
    setSelection(afterClear())
    setQuery(queryInput.trim())
    setPage(0)
  }
  const clearFilters = () => {
    setSelection(afterClear())
    setQueryInput('')
    setQuery('')
    setPage(0)
    setFilter('running')
  }

  const toneClass = (state: string) => {
    const tone = taskTone(state)
    if (tone === 'current') return 'border-primary bg-primary-weak font-semibold'
    if (tone === 'done') return 'opacity-60 line-through decoration-1'
    if (tone === 'waiting') return 'border-dashed opacity-80'
    return 'border-dashed opacity-50'
  }

  const renderBadge = (run: { state?: string; taskState?: string; code?: string }) => {
    const badge = runBadge(run)
    return (
      <Badge variant={badge.variant} className={run.state === 'cancelled' ? 'opacity-70' : undefined}>
        {badge.label.kind === 'i18n' ? ctx.t(badge.label.key) : badge.label.text}
      </Badge>
    )
  }

  const runSubline = (run: { state?: string; age: string; done?: number; total?: number }) => {
    if (run.state === 'completed') {
      return ctx.t('bu.panel.completedAt', { at: run.age, done: run.done ?? 0, total: run.total ?? 0 })
    }
    if (run.state === 'cancelled') {
      return ctx.t('bu.panel.cancelledAt', { at: run.age, done: run.done ?? 0, total: run.total ?? 0 })
    }
    return run.age
  }

  return (
    <div data-bu-face="task-panel" className="flex h-full min-h-0 flex-col text-sm">
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-1.5">
        <span className="font-medium">{ctx.t('bu.panel.tasks')}</span>
        <select
          data-run-filter="state"
          value={filter}
          onChange={(e) => changeFilter(e.target.value as PanelFilter)}
          className="h-8 rounded-md border bg-background px-2 text-xs"
        >
          <option value="running">{ctx.t('bu.panel.filter.running')}</option>
          <option value="completed">{ctx.t('bu.panel.filter.completed')}</option>
          <option value="cancelled">{ctx.t('bu.panel.filter.cancelled')}</option>
          <option value="all">{ctx.t('bu.panel.filter.all')}</option>
        </select>
        <input
          data-run-filter="q"
          value={queryInput}
          onChange={(e) => setQueryInput(e.target.value)}
          onKeyDown={(e) => { if (e.key === 'Enter') applySearch() }}
          placeholder={ctx.t('bu.panel.search')}
          className="h-8 w-56 rounded-md border bg-background px-2 text-xs"
        />
        <Button size="sm" variant="ghost" onClick={applySearch}>{ctx.t('bu.panel.searchAction')}</Button>
        <div className="ml-auto" />
        <Button data-bu-start="" size="sm" onClick={() => setStarting(true)}>
          {ctx.t('bu.panel.start')}
        </Button>
      </div>

      {runs.error && <div className="m-2 rounded-md border border-danger/40 p-2 text-xs text-danger">{runs.error}</div>}

      {runs.loading && !runs.data ? (
        <div className="flex flex-col gap-2 p-3">
          {[0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-14 w-full" />)}
        </div>
      ) : isNeverStarted ? (
        <div data-bu-panel-empty="" className="flex flex-1 flex-col items-center justify-center gap-2 p-6 text-center">
          <div className="text-sm font-medium">{ctx.t('bu.panel.empty')}</div>
          <div className="max-w-sm text-xs text-muted-foreground">{ctx.t('bu.panel.neverStarted')}</div>
          <Button size="sm" onClick={() => setStarting(true)}>{ctx.t('bu.panel.start')}</Button>
        </div>
      ) : (
        <div
          ref={setGridEl}
          style={{ '--bu-split': `${split}px` } as CSSProperties}
          className="relative grid min-h-0 flex-1 grid-cols-1 md:grid-cols-[var(--bu-split)_minmax(0,1fr)]"
        >
          <div className="flex min-h-0 flex-col md:border-r max-md:max-h-72 max-md:border-b">
            <div data-bu-run-list="" className="min-h-0 flex-1 overflow-y-auto">
              {runs.loading && rows.length === 0 && [0, 1, 2, 3].map((i) => <Skeleton key={i} className="m-2 h-14" />)}
              {filteredEmpty && (
                <div className="flex flex-col items-start gap-2 p-4 text-xs text-muted-foreground">
                  <span>{ctx.t('bu.panel.noMatch')}</span>
                  <Button size="sm" variant="outline" onClick={clearFilters}>{ctx.t('bu.panel.clear')}</Button>
                </div>
              )}
              {rows.map((run) => (
                <button
                  key={run.id}
                  type="button"
                  data-run-id={run.id}
                  data-run-state={run.state}
                  data-selected={run.id === selectedRun ? 'true' : 'false'}
                  onClick={() => { setSelection(afterPick(run.id)); setSelectedTask('') }}
                  className={`flex w-full flex-col gap-1 border-b px-3 py-2 text-left ${run.id === selectedRun ? 'bg-primary-weak' : 'hover:bg-accent/40'}`}
                >
                  <span className="flex items-center gap-2">
                    <span className="font-mono text-xs text-muted-foreground">{run.id.slice(-8)}</span>
                    <span className="truncate text-xs text-muted-foreground">{run.workflowName || run.flow}</span>
                    {renderBadge(run)}
                  </span>
                  <span className="truncate text-sm font-medium">{run.task}</span>
                  <span className="truncate text-xs text-muted-foreground">{runSubline(run)}</span>
                </button>
              ))}
            </div>
            <div data-bu-run-pager="" className="flex items-center justify-between border-t px-3 py-1.5 text-xs text-muted-foreground">
              <span>{ctx.t('bu.panel.pageInfo', { from: total === 0 ? 0 : page * PAGE_SIZE + 1, to: Math.min((page + 1) * PAGE_SIZE, total), total })}</span>
              <span className="flex gap-2">
                <button type="button" data-run-page="prev" disabled={page === 0} onClick={() => { setPage(Math.max(0, page - 1)); setSelection((s) => ({ ...s, selected: '' })) }}>
                  {ctx.t('bu.panel.prev')}
                </button>
                <button type="button" data-run-page="next" disabled={(page + 1) * PAGE_SIZE >= total} onClick={() => { setPage(page + 1); setSelection((s) => ({ ...s, selected: '' })) }}>
                  {ctx.t('bu.panel.next')}
                </button>
              </span>
            </div>
          </div>

          <div className="flex min-h-0 flex-col overflow-hidden">
            {!selected && <div className="p-4 text-xs text-muted-foreground">{ctx.t('bu.panel.selectRun')}</div>}
            {selected && (
              <>
                <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
                  <span className="font-mono text-xs">{selected.id}</span>
                  <span className="text-sm font-medium">{selected.workflowName || selected.flow}</span>
                  {renderBadge(selected)}
                  <span className="text-xs text-muted-foreground">{selected.done ?? 0}/{selected.total ?? 0}</span>
                </div>

                {isHistory(selected.state) ? (
                  <div
                    data-run-history=""
                    data-run-cancelled={selected.state === 'cancelled' ? '' : undefined}
                    className="min-h-0 flex-1 overflow-auto p-3"
                  >
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{ctx.t('bu.console.design.key')}</TableHead>
                          <TableHead>{ctx.t('bu.console.design.task')}</TableHead>
                          <TableHead>{ctx.t('bu.console.col.state')}</TableHead>
                          <TableHead>{ctx.t('bu.console.col.assignee')}</TableHead>
                          <TableHead>{ctx.t('bu.console.col.updated')}</TableHead>
                          <TableHead>{ctx.t('bu.task.process.button', { defaultValue: '过程' })}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {tasks.map((task) => (
                          <TableRow key={task.id} data-history-task={task.key} data-task-state={task.state}>
                            <TableCell className="font-mono text-xs">{task.key}</TableCell>
                            <TableCell className="text-xs">{titleByKey.get(task.key) || task.key}</TableCell>
                            <TableCell><Badge variant={task.state === 'completed' ? 'success' : 'secondary'}>{ctx.t(`bu.taskState.${task.state}`)}</Badge></TableCell>
                            <TableCell className="text-xs">{task.assignee ? task.assignee.replace(/^u:/, '').slice(0, 8) : '—'}</TableCell>
                            <TableCell className="text-xs">{task.updated_at?.slice(0, 16).replace('T', ' ') ?? '—'}</TableCell>
                            <TableCell>
                              <TaskProcess ctx={ctx} taskId={task.id} workflowId={instance.data?.workflow.id} />
                            </TableCell>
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
                            disabled={!actionable}
                            onClick={() => { if (actionable) setSelectedTask(task.id) }}
                            className={`rounded-full border px-2 py-0.5 text-xs ${task.id === selectedTask ? 'border-primary' : ''} ${toneClass(task.state)}`}
                          >
                            {task.key} {titleByKey.get(task.key) || ''}
                            <span className="ml-1 text-[10px] opacity-80">{ctx.t(`bu.taskState.${task.state}`)}</span>
                          </button>
                        )
                      })}
                    </div>
                    <div className="min-h-0 flex-1 overflow-y-auto">
                      {selectedTask ? (
                        <TaskDetail ctx={ctx} taskId={selectedTask} onChanged={() => { instance.reload(); runs.reload() }} />
                      ) : (
                        <div data-run-waiting="" className="p-4 text-xs text-muted-foreground">
                          {current
                            ? ctx.t('bu.panel.waiting', { key: current.key, state: ctx.t(`bu.taskState.${current.state}`) })
                            : ctx.t('bu.panel.noTask')}
                        </div>
                      )}
                    </div>
                  </>
                )}
              </>
            )}
          </div>

          <SplitHandle
            width={split}
            containerWidth={containerWidth}
            onChange={setSplit}
            label={ctx.t('bu.panel.splitLabel')}
            hint={ctx.t('bu.panel.splitHint')}
          />
        </div>
      )}

      <StartRunDialog
        ctx={ctx}
        open={starting}
        onClose={() => setStarting(false)}
        onStarted={(workflowId) => {
          setStarting(false)
          setFallbackDone(true)
          changeFilter('running')
          if (workflowId) setSelection(afterPick(workflowId))
          runs.reload()
        }}
      />
    </div>
  )
}
