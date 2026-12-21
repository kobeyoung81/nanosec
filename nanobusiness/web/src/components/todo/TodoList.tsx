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
  t: (key: string, options?: Record<string, unknown>) => string
}

// An empty list says so in words; AC-53 asks for a fixed sentence, not a blank
// panel that looks like a failure. A caller whose list hides finished rows
// passes its own emptyKey so the sentence stays true.
export function TodoList({ todos, total, page, limit, onOpen, onPage, emptyKey, t }: Props) {
  const info = pageInfo({ todos, total, page, limit, role: '' })
  return (
    <div>
      {todos.length === 0 ? (
        <p className="px-3 py-6 text-sm text-muted-foreground">{t(emptyKey ?? 'bu.todo.empty')}</p>
      ) : (
        <ul aria-label={t('bu.todo.list.label')}>
          {todos.map((todo) => (
            <TodoRow key={todo.id} todo={todo} onOpen={onOpen} t={t} />
          ))}
        </ul>
      )}
      <div className="flex items-center justify-between px-3 py-2 text-xs text-muted-foreground">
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
      </div>
    </div>
  )
}
