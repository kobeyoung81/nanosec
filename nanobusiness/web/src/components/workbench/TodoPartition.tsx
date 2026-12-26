import type { ApiTodo } from '../../lib/todoApi'
import type { TodoConditions } from '../../lib/workbenchFilters'
import { listEmptyKey } from '../../lib/todoFilter'
import { TodoList } from '../todo/TodoList'

type Props = {
  conditions: TodoConditions
  todos: ApiTodo[]
  total: number
  page: number
  limit: number
  onOpen: (todo: ApiTodo) => void
  onPage: (delta: number) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The backlog partition is just the list: the view, status and priority
// controls live in the shared header row, and the pager is pinned to the
// bottom of the column by TodoList's pinned layout (G-4).
export function TodoPartition({ conditions, todos, total, page, limit, onOpen, onPage, t }: Props) {
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <TodoList
        pinned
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
  )
}
