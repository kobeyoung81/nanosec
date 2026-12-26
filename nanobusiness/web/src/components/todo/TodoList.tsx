import type { ApiTodo } from '../../lib/todoApi'
import { pageInfo, hasNextPage } from '../../lib/todoData'
import { TodoRow } from './TodoRow'

type Props = {
  todos: ApiTodo[]
  total: number
  page: number
  limit: number
  onOpen: (todo: ApiTodo) => void
  onPage: (delta: number) => void
  emptyKey?: string
  // pinned splits the list from its footer: the rows scroll inside
  // data-todo-list and the pager stays outside the scroll area at the bottom
  // of the column. The management page passes nothing and keeps the old box.
  pinned?: boolean
  t: (key: string, options?: Record<string, unknown>) => string
}

// An empty list says so in words; AC-53 asks for a fixed sentence, not a blank
// panel that looks like a failure. A caller whose list hides finished rows
// passes its own emptyKey so the sentence stays true.
export function TodoList({ todos, total, page, limit, onOpen, onPage, emptyKey, pinned = false, t }: Props) {
  const info = pageInfo({ todos, total, page, limit, role: '' })
  const body =
    todos.length === 0 ? (
      <p className="px-3 py-6 text-sm text-muted-foreground">{t(emptyKey ?? 'bu.todo.empty')}</p>
    ) : (
      <ul aria-label={t('bu.todo.list.label')}>
        {todos.map((todo) => (
          <TodoRow key={todo.id} todo={todo} onOpen={onOpen} t={t} />
        ))}
      </ul>
    )
  const controls = (
    <>
      <span>{t('bu.todo.page.info', { from: info.from, to: info.to, total: info.total })}</span>
      <span className="flex gap-2">
        <button
          type="button"
          className="rounded border border-border px-2 py-1 disabled:opacity-40"
          disabled={page <= 1}
          onClick={() => onPage(-1)}
        >
          {t('bu.todo.page.prev')}
        </button>
        <button
          type="button"
          className="rounded border border-border px-2 py-1 disabled:opacity-40"
          disabled={!hasNextPage({ todos, total, page, limit, role: '' })}
          onClick={() => onPage(1)}
        >
          {t('bu.todo.page.next')}
        </button>
      </span>
    </>
  )
  if (pinned) {
    return (
      <div className="flex min-h-0 flex-1 flex-col">
        <div data-todo-list="" className="min-h-0 flex-1 overflow-y-auto p-2">
          {body}
        </div>
        <div
          data-todo-pager=""
          className="flex shrink-0 items-center justify-between border-t px-3 py-2 text-xs text-muted-foreground"
        >
          {controls}
        </div>
      </div>
    )
  }
  return (
    <div>
      {body}
      <div className="flex items-center justify-between px-3 py-2 text-xs text-muted-foreground">{controls}</div>
    </div>
  )
}
