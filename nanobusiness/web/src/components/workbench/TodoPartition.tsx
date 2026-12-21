import type { ApiTodo } from '../../lib/todoApi'
import type { TodoConditions, TodoView } from '../../lib/workbenchFilters'
import { visibleViews } from '../../lib/workbenchFilters'
import { listEmptyKey } from '../../lib/todoFilter'
import { LIST_STATUS_FILTERS } from '../../lib/todoStatus'
import { TodoForm } from '../todo/TodoForm'
import { TodoList } from '../todo/TodoList'

type Props = {
  role: string
  conditions: TodoConditions
  todos: ApiTodo[]
  total: number
  page: number
  limit: number
  busy?: boolean
  onConditions: (patch: Partial<TodoConditions>) => void
  onOpen: (todo: ApiTodo) => void
  onPage: (delta: number) => void
  onCreate: (input: { title: string; problem: string; type: string; source: string; assignee: string; details: string; priority: string }) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The backlog partition: three views, its own status/priority/sort controls, a
// quick add into the selected unit and the shared list. The keyword is the one
// control the shell owns, because both partitions read it (FR-20).
export function TodoPartition({
  role, conditions, todos, total, page, limit, busy, onConditions, onOpen, onPage, onCreate, t,
}: Props) {
  const views: TodoView[] = visibleViews(role)
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-1 border-b px-2 py-1.5">
        {views.map((view) => (
          <button
            key={view}
            type="button"
            data-todo-view={view}
            aria-pressed={conditions.view === view}
            onClick={() => onConditions({ view })}
            className={
              conditions.view === view
                ? 'rounded bg-primary px-2 py-0.5 text-xs text-primary-foreground'
                : 'rounded border border-border px-2 py-0.5 text-xs'
            }
          >
            {t(`bu.todo.tab.${view}`)}
          </button>
        ))}
        <span className="mx-1 h-4 w-px bg-border" />
        <label className="flex items-center gap-1 text-xs text-muted-foreground">
          <span>{t('bu.todo.filter.priority')}</span>
          <select
            data-todo-priority=""
            className="h-7 rounded border bg-background px-1 text-xs text-foreground"
            value={conditions.priority[0] ?? ''}
            onChange={(event) => onConditions({ priority: event.target.value ? [event.target.value] : [] })}
          >
            <option value="">{t('bu.todo.filter.all')}</option>
            {['P0', 'P1', 'P2', 'P3'].map((p) => (
              <option key={p} value={p}>{t(`bu.todo.priority.${p}`)}</option>
            ))}
            <option value="unset">{t('bu.todo.filter.unset')}</option>
          </select>
        </label>
        <label className="flex items-center gap-1 text-xs text-muted-foreground">
          <span>{t('bu.todo.sort.label')}</span>
          <select
            data-todo-sort=""
            className="h-7 rounded border bg-background px-1 text-xs text-foreground"
            value={conditions.sort}
            onChange={(event) => onConditions({ sort: event.target.value as TodoConditions['sort'] })}
          >
            <option value="default">{t('bu.todo.sort.default')}</option>
            <option value="priority">{t('bu.todo.sort.priority')}</option>
          </select>
        </label>
      </div>

      <div className="flex flex-wrap gap-1 border-b px-2 py-1">
        {LIST_STATUS_FILTERS.map((status) => (
          <button
            key={status}
            type="button"
            data-todo-state={status}
            aria-pressed={conditions.state.includes(status)}
            onClick={() => {
              const next = conditions.state.includes(status)
                ? conditions.state.filter((s) => s !== status)
                : [...conditions.state, status]
              onConditions({ state: next })
            }}
            className={
              conditions.state.includes(status)
                ? 'rounded bg-primary px-2 py-0.5 text-xs text-primary-foreground'
                : 'rounded border border-border px-2 py-0.5 text-xs'
            }
          >
            {t(`bu.todo.status.${status}`)}
          </button>
        ))}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        <details data-todo-new="" className="mb-2 rounded border border-border p-2">
          <summary className="cursor-pointer text-xs font-medium">{t('bu.panel.todo.new')}</summary>
          <div className="mt-2">
            <TodoForm onSubmit={onCreate} busy={busy} t={t} />
          </div>
        </details>
        <TodoList
          todos={todos}
          total={total}
          page={page}
          limit={limit}
          onOpen={onOpen}
          onPage={onPage}
          emptyKey={listEmptyKey(conditions.view, conditions.state, 'exclude')}
          t={t}
        />
      </div>
    </div>
  )
}
