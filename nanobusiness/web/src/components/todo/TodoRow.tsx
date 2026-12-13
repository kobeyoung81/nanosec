import type { ApiTodo } from '../../lib/todoApi'
import { statusLabelKey, statusTone } from '../../lib/todoStatus'
import { formatWhen, priorityLabel } from '../../lib/todoData'

type Props = {
  todo: ApiTodo
  onOpen: (todo: ApiTodo) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

const TONE_CLASS: Record<string, string> = {
  success: 'bg-emerald-100 text-emerald-900 dark:bg-emerald-900/40 dark:text-emerald-100',
  warning: 'bg-amber-100 text-amber-900 dark:bg-amber-900/40 dark:text-amber-100',
  danger: 'bg-red-100 text-red-900 dark:bg-red-900/40 dark:text-red-100',
  info: 'bg-sky-100 text-sky-900 dark:bg-sky-900/40 dark:text-sky-100',
  muted: 'bg-muted text-muted-foreground',
}

export function TodoRow({ todo, onOpen, t }: Props) {
  const pendingHere = todo.transfer?.state === 'pending'
  return (
    <li className="border-b border-border last:border-0">
      <button
        type="button"
        onClick={() => onOpen(todo)}
        className="flex w-full items-start gap-3 px-3 py-2 text-left hover:bg-accent focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
      >
        <span className="w-12 shrink-0 text-sm text-muted-foreground">#{todo.number}</span>
        <span className="min-w-0 flex-1">
          <span className="flex flex-wrap items-center gap-2">
            <span className="truncate font-medium">{todo.title}</span>
            <span className={`rounded px-1.5 py-0.5 text-xs ${TONE_CLASS[statusTone(todo.status)]}`}>
              {t(statusLabelKey(todo.status))}
            </span>
            <span
              className="rounded border border-border px-1.5 py-0.5 text-xs"
              aria-label={t('bu.todo.priority.label', { level: priorityLabel(t, todo.priority) })}
            >
              {priorityLabel(t, todo.priority)}
            </span>
            {todo.restricted ? (
              <span className="rounded border border-border px-1.5 py-0.5 text-xs">{t('bu.todo.badge.restricted')}</span>
            ) : null}
            {pendingHere ? (
              <span className="rounded border border-border px-1.5 py-0.5 text-xs">{t('bu.todo.badge.pending')}</span>
            ) : null}
            {todo.batch_id ? (
              <span className="rounded border border-border px-1.5 py-0.5 text-xs">{t('bu.todo.badge.batched')}</span>
            ) : null}
          </span>
          <span className="mt-0.5 block truncate text-sm text-muted-foreground">{todo.problem}</span>
        </span>
        <span className="shrink-0 text-xs text-muted-foreground">{formatWhen(todo.updated_at)}</span>
      </button>
    </li>
  )
}
