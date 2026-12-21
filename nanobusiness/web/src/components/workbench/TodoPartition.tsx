import { useState } from 'react'
import type { ApiTodo } from '../../lib/todoApi'
import type { TodoConditions, TodoView } from '../../lib/workbenchFilters'
import { ALL_VALUE, stateFilterValue, stateFromFilterValue, visibleViews } from '../../lib/workbenchFilters'
import { listEmptyKey } from '../../lib/todoFilter'
import { LIST_STATUS_OPTIONS } from '../../lib/todoStatus'
import { SelectField, type UiKit } from '../SelectField'
import { TodoForm } from '../todo/TodoForm'
import { TodoList } from '../todo/TodoList'

type Props = {
  ui: UiKit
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
  onClear: () => void
  onCreate: (input: { title: string; problem: string; type: string; source: string; assignee: string; details: string; priority: string }) => Promise<boolean>
  t: (key: string, options?: Record<string, unknown>) => string
}

// The backlog partition: three views, single-select status and priority
// controls, a new-todo dialog and the shared list. The keyword is the one
// control the shell owns, because both partitions read it (FR-20).
export function TodoPartition({
  ui, role, conditions, todos, total, page, limit, busy, onConditions, onOpen, onPage, onClear, onCreate, t,
}: Props) {
  const [creating, setCreating] = useState(false)
  const views: TodoView[] = visibleViews(role)
  const statusOptions = LIST_STATUS_OPTIONS.map((value) => ({
    value,
    label: value === ALL_VALUE ? t('bu.todo.filter.all') : t(`bu.todo.status.${value}`),
  }))
  const priorityOptions = [
    { value: ALL_VALUE, label: t('bu.todo.filter.all') },
    ...['P0', 'P1', 'P2', 'P3'].map((p) => ({ value: p, label: t(`bu.todo.priority.${p}`) })),
    { value: 'unset', label: t('bu.todo.filter.unset') },
  ]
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
        <ui.Button
          data-todo-new=""
          size="sm"
          className="ml-auto"
          onClick={() => setCreating(true)}
        >
          {t('bu.panel.todo.new')}
        </ui.Button>
      </div>

      <div className="flex flex-wrap items-center gap-1 border-b px-2 py-1">
        <SelectField
          ui={ui}
          data-todo-state-filter=""
          className="w-24"
          ariaLabel={t('bu.todo.field.status')}
          value={stateFilterValue(conditions.state)}
          options={statusOptions}
          onChange={(value) => onConditions({ state: stateFromFilterValue(value) })}
        />
        <SelectField
          ui={ui}
          data-todo-priority=""
          className="w-20"
          ariaLabel={t('bu.todo.filter.priority')}
          value={conditions.priority[0] ?? ALL_VALUE}
          options={priorityOptions}
          onChange={(value) => onConditions({ priority: value === ALL_VALUE ? [] : [value] })}
        />
        <ui.Button
          data-todo-clear=""
          size="sm"
          variant="ghost"
          onClick={onClear}
        >
          {t('bu.panel.clear')}
        </ui.Button>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-2">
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

      <ui.Dialog open={creating} onOpenChange={(open: boolean) => setCreating(open)}>
        <ui.DialogContent data-todo-new-dialog="" className="sm:max-w-lg">
          <ui.DialogHeader>
            <ui.DialogTitle>{t('bu.panel.todo.new')}</ui.DialogTitle>
          </ui.DialogHeader>
          <TodoForm
            ui={ui}
            busy={busy}
            onSubmit={async (input) => {
              if (await onCreate(input)) setCreating(false)
            }}
            t={t}
          />
        </ui.DialogContent>
      </ui.Dialog>
    </div>
  )
}
