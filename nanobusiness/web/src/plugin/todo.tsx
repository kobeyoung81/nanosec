import { useCallback, useEffect, useMemo, useState } from 'react'
import './styles'
import { setBuToken } from '../lib/fetch'
import { setTranslator } from '../i18n'
import type { PageContext } from '../contract'
import {
  todoApi,
  type ApiBatch, type ApiChange, type ApiMember, type ApiStats, type ApiTodo, type ApiUnit,
} from '../lib/todoApi'
import { defaultFilter, filterToQuery, listEmptyKey, statsFilter, toggleValue, type TodoFilter } from '../lib/todoFilter'
import { todoErrorMessage } from '../lib/todoData'
import { LIST_STATUS_FILTERS } from '../lib/todoStatus'
import { ALL_VALUE } from '../lib/workbenchFilters'
import { SelectField, type UiKit } from '../components/SelectField'
import { TodoShell, type TodoTab } from '../components/todo/TodoShell'
import { TodoForm } from '../components/todo/TodoForm'
import { TodoList } from '../components/todo/TodoList'
import { TodoDetail } from '../components/todo/TodoDetail'
import { TodoStats } from '../components/todo/TodoStats'
import { TodoMembers } from '../components/todo/TodoMembers'
import { TodoBatches } from '../components/todo/TodoBatches'

const PAGE_SIZE = 50

export function TodoPage({ ctx }: { ctx: PageContext }) {
  setBuToken(ctx.token)
  setTranslator(ctx.t)
  const t = ctx.t
  const ui = ctx.ui as UiKit

  const [units, setUnits] = useState<ApiUnit[]>([])
  const [selected, setSelected] = useState<ApiUnit | undefined>()
  const [tab, setTab] = useState<TodoTab>('default')
  const [filter, setFilter] = useState<TodoFilter>(defaultFilter())
  const [page, setPage] = useState(1)
  const [todos, setTodos] = useState<ApiTodo[]>([])
  const [total, setTotal] = useState(0)
  const [detail, setDetail] = useState<{ todo: ApiTodo; changes: ApiChange[] } | null>(null)
  const [stats, setStats] = useState<ApiStats | null>(null)
  const [members, setMembers] = useState<ApiMember[]>([])
  const [batches, setBatches] = useState<ApiBatch[]>([])
  const [schedulable, setSchedulable] = useState<ApiTodo[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const unit = useMemo(
    () => (selected ? { org: selected.org_id, bu: selected.bu_id } : undefined),
    [selected],
  )
  const canManage = selected?.role === 'owner'

  const report = useCallback(
    (err: unknown) => {
      // One mapping for every code, shared with the workbench panel (NFR-5).
      const message = todoErrorMessage(err, ctx.t)
      setError(message)
      ctx.toast.error(message)
    },
    [ctx.toast],
  )

  useEffect(() => {
    let alive = true
    todoApi
      .units()
      .then((res) => {
        if (!alive) return
        setUnits(res.units)
        if (res.units.length === 0) return
        // The workbench's "manage" link carries the unit it is showing; a unit
        // that is no longer manageable falls back to the page's own first entry
        // (FR-22, AC-45).
        const wanted = ctx.query?.org_id && ctx.query?.bu_id
          ? res.units.find((u) => u.org_id === ctx.query.org_id && u.bu_id === ctx.query.bu_id)
          : undefined
        setSelected(wanted ?? res.units[0])
      })
      .catch(report)
    return () => {
      alive = false
    }
  }, [report, ctx.query])

  const loadList = useCallback(
    async (nextFilter: TodoFilter, nextPage: number) => {
      if (!unit) return
      try {
        const res = await todoApi.list(unit, { ...filterToQuery(nextFilter), page: nextPage, limit: PAGE_SIZE })
        setTodos(res.todos ?? [])
        setTotal(res.total)
      } catch (err) {
        report(err)
      }
    },
    [unit, report],
  )

  const loadSchedulable = useCallback(async () => {
    if (!unit) return
    try {
      const res = await todoApi.list(unit, { view: 'default', state: 'schedulable', limit: 200 })
      setSchedulable(res.todos ?? [])
    } catch (err) {
      report(err)
    }
  }, [unit, report])

  useEffect(() => {
    if (!unit) return
    void loadSchedulable()
  }, [unit, loadSchedulable])

  useEffect(() => {
    if (!unit) return
    setError('')
    setDetail(null)
    if (tab === 'default' || tab === 'triage' || tab === 'transferred') {
      void loadList({ ...filter, view: tab }, page)
    } else if (tab === 'stats') {
      todoApi.stats(unit).then(setStats).catch(report)
    } else if (tab === 'members') {
      todoApi.members(unit).then((res) => setMembers(res.members ?? [])).catch(report)
    } else if (tab === 'batches') {
      todoApi.batches(unit).then((res) => setBatches(res.batches ?? [])).catch(report)
      void loadSchedulable()
    }
  }, [unit, tab, page, filter, loadList, loadSchedulable, report])

  const refresh = useCallback(async () => {
    if (!unit) return
    if (tab === 'default' || tab === 'triage' || tab === 'transferred') await loadList({ ...filter, view: tab }, page)
    if (tab === 'stats') setStats(await todoApi.stats(unit))
    if (tab === 'members') setMembers((await todoApi.members(unit)).members ?? [])
    if (tab === 'batches') {
      setBatches((await todoApi.batches(unit)).batches ?? [])
      await loadSchedulable()
    }
  }, [unit, tab, filter, page, loadList, loadSchedulable])

  const openTodo = useCallback(
    async (todo: ApiTodo) => {
      try {
        const [fresh, history] = await Promise.all([todoApi.get(todo.id), todoApi.history(todo.id)])
        setDetail({ todo: fresh, changes: history.changes ?? [] })
      } catch (err) {
        report(err)
      }
    },
    [report],
  )

  const act = async (action: string, input: Record<string, unknown>) => {
    if (!detail) return
    setBusy(true)
    try {
      await todoApi.act(detail.todo.id, action, input)
      await openTodo(detail.todo)
      await refresh()
      if (action === 'accept' || action === 'return') {
        // The row may have changed unit: reload the picker so the page follows it.
        setUnits((await todoApi.units()).units)
      }
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  const deliver = async (name: string, memberIds: string[]) => {
    if (!unit) return
    setBusy(true)
    try {
      await todoApi.createBatch(unit, name, memberIds)
      await refresh()
      if (detail) await openTodo(detail.todo)
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  const edit = async (patch: Record<string, unknown>) => {
    if (!detail) return
    setBusy(true)
    try {
      // The detail always sends rev with the body (FR-3); the prop stays a loose
      // record because every action shares one callback shape.
      await todoApi.edit(detail.todo.id, patch as unknown as Parameters<typeof todoApi.edit>[1])
      await openTodo(detail.todo)
      await refresh()
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    if (!detail) return
    setBusy(true)
    try {
      await todoApi.remove(detail.todo.id)
      setDetail(null)
      await refresh()
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  const create = async (input: Record<string, unknown>) => {
    if (!unit) return
    setBusy(true)
    try {
      await todoApi.create(unit, input)
      setFilter(defaultFilter(tab))
      setPage(1)
      await refresh()
    } catch (err) {
      report(err)
    } finally {
      setBusy(false)
    }
  }

  return (
    <TodoShell
      units={units}
      selected={unit}
      onSelect={(next) => {
        setSelected(next)
        setPage(1)
        setFilter(defaultFilter())
      }}
      tab={tab}
      onTab={(next) => {
        setTab(next)
        setPage(1)
        setDetail(null)
      }}
      error={error}
      t={t}
    >
      {tab === 'default' ? (
        <div className="space-y-4">
          <TodoForm ui={ui} onSubmit={create} busy={busy} t={t} />
          <div className="flex flex-wrap items-center gap-2">
            <input
              className="min-w-48 flex-1 rounded border border-border bg-background px-2 py-1.5 text-sm"
              placeholder={t('bu.todo.search.placeholder')}
              value={filter.keyword}
              onChange={(event) => {
                setFilter({ ...filter, keyword: event.target.value })
                setPage(1)
              }}
            />
            {(['exclude', 'only'] as const).map((mode) => (
              <button
                key={mode}
                type="button"
                aria-pressed={filter.archived === mode}
                onClick={() => setFilter({ ...filter, archived: mode })}
                className={
                  filter.archived === mode
                    ? 'rounded-md bg-primary px-2 py-1 text-sm text-primary-foreground'
                    : 'rounded-md border border-border px-2 py-1 text-sm'
                }
              >
                {t(`bu.todo.filter.archived.${mode}`)}
              </button>
            ))}
            <button type="button" className="rounded-md border border-border px-2 py-1 text-sm" onClick={() => setFilter(defaultFilter(filter.view))}>
              {t('bu.todo.filter.clear')}
            </button>
          </div>
          {filter.archived === 'include' ? (
            <p className="text-xs text-muted-foreground">{t('bu.todo.filter.fullNotice')}</p>
          ) : null}
          <div className="flex flex-wrap gap-1">
            {LIST_STATUS_FILTERS.map((status) => (
              <button
                key={status}
                type="button"
                aria-pressed={filter.status.includes(status)}
                onClick={() => {
                  setFilter({ ...filter, status: toggleValue(filter.status, status) })
                  setPage(1)
                }}
                className={
                  filter.status.includes(status)
                    ? 'rounded bg-primary px-2 py-0.5 text-xs text-primary-foreground'
                    : 'rounded border border-border px-2 py-0.5 text-xs'
                }
              >
                {t(`bu.todo.status.${status}`)}
              </button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-2 text-sm">
            <label className="flex items-center gap-1">
              <span className="text-xs text-muted-foreground">{t('bu.todo.filter.priority')}</span>
              <SelectField
                ui={ui}
                data-todo-priority=""
                className="w-24"
                ariaLabel={t('bu.todo.filter.priority')}
                value={filter.priority[0] ?? ALL_VALUE}
                options={[
                  { value: ALL_VALUE, label: t('bu.todo.filter.all') },
                  ...['P0', 'P1', 'P2', 'P3'].map((p) => ({ value: p, label: t(`bu.todo.priority.${p}`) })),
                  { value: 'unset', label: t('bu.todo.filter.unset') },
                ]}
                onChange={(value) => {
                  setFilter({ ...filter, priority: value === ALL_VALUE ? [] : [value] })
                  setPage(1)
                }}
              />
            </label>
            <label className="flex items-center gap-1">
              <span className="text-xs text-muted-foreground">{t('bu.todo.sort.label')}</span>
              <SelectField
                ui={ui}
                data-todo-sort=""
                className="w-24"
                ariaLabel={t('bu.todo.sort.label')}
                value={filter.sort}
                options={[
                  { value: 'default', label: t('bu.todo.sort.default') },
                  { value: 'priority', label: t('bu.todo.sort.priority') },
                ]}
                onChange={(value) => {
                  setFilter({ ...filter, sort: value as 'default' | 'priority' })
                  setPage(1)
                }}
              />
            </label>
          </div>
          {detail ? (
            <TodoDetail
              ui={ui}
              todo={detail.todo}
              changes={detail.changes}
              busy={busy}
              onClose={() => setDetail(null)}
              onAct={act}
              onEdit={edit}
              onDelete={remove}
              batches={batches}
              deliverCandidates={schedulable}
              onDeliver={deliver}
              t={t}
            />
          ) : (
            <TodoList
              todos={todos}
              total={total}
              page={page}
              limit={PAGE_SIZE}
              onOpen={openTodo}
              onPage={(delta) => setPage((current) => Math.max(1, current + delta))}
              emptyKey={listEmptyKey('default', filter.status, filter.archived)}
              t={t}
            />
          )}
        </div>
      ) : null}

      {tab === 'triage' || tab === 'transferred' ? (
        <TodoList
          todos={todos}
          total={total}
          page={page}
          limit={PAGE_SIZE}
          onOpen={openTodo}
          onPage={(delta) => setPage((current) => Math.max(1, current + delta))}
          t={t}
        />
      ) : null}

      {tab === 'stats' && stats ? (
        <TodoStats
          stats={stats}
          onOpenList={() => {
            setFilter({ ...statsFilter(), view: 'default' })
            setTab('default')
            setPage(1)
          }}
          t={t}
        />
      ) : null}

      {tab === 'members' ? (
        <TodoMembers
          members={members}
          canManage={Boolean(canManage)}
          busy={busy}
          onAdd={(principal) => {
            if (!unit) return
            todoApi
              .addMember(unit, principal)
              .then(refresh)
              .catch(report)
          }}
          onRemove={(principal) => {
            if (!unit) return
            todoApi
              .removeMember(unit, principal)
              .then(refresh)
              .catch(report)
          }}
          onTriage={(principal, on) => {
            if (!unit) return
            todoApi
              .setTriage(unit, principal, on)
              .then(refresh)
              .catch(report)
          }}
          t={t}
        />
      ) : null}

      {tab === 'batches' ? (
        <TodoBatches
          batches={batches}
          schedulable={schedulable}
          canManage={Boolean(canManage)}
          busy={busy}
          onCreate={(name) => {
            if (!unit) return
            todoApi.createBatch(unit, name).then(refresh).catch(report)
          }}
          onAct={(batch, action, input) => {
            todoApi.batchAct(batch.id, action, input).then(refresh).catch(report)
          }}
          t={t}
        />
      ) : null}

      {detail && tab !== 'default' ? (
        <TodoDetail
          ui={ui}
          todo={detail.todo}
          changes={detail.changes}
          busy={busy}
          onClose={() => setDetail(null)}
          onAct={act}
          onEdit={edit}
          onDelete={remove}
          batches={batches}
          deliverCandidates={schedulable}
          onDeliver={deliver}
          t={t}
        />
      ) : null}
    </TodoShell>
  )
}
