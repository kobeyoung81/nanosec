import type { ApiTodo } from '../../lib/todoApi'
import { statusLabelKey, statusTone } from '../../lib/todoStatus'
import { formatWhen, formatWhenCompact, priorityLabel } from '../../lib/todoData'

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
    <li data-todo-row="" className="border-b border-border last:border-0">
      <button
        type="button"
        onClick={() => onOpen(todo)}
        className="flex w-full flex-col gap-1 px-3 py-2 text-left hover:bg-accent focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
      >
        <span data-todo-short="" className="flex flex-wrap items-center gap-1.5 text-xs">
          <span className="font-mono text-muted-foreground">#{todo.number}</span>
          <span className={'rounded px-1.5 py-0.5 text-[11px] ' + TONE_CLASS[statusTone(todo.status)]}>
            {t(statusLabelKey(todo.status))}
          </span>
          <span
            className="rounded border border-border px-1.5 py-0.5 text-[11px]"
            aria-label={t('bu.todo.priority.label', { level: priorityLabel(t, todo.priority) })}
          >
            {priorityLabel(t, todo.priority)}
          </span>
          {todo.restricted ? (
            <span className="rounded border border-border px-1.5 py-0.5 text-[11px]">{t('bu.todo.badge.restricted')}</span>
          ) : null}
          {pendingHere ? (
            <span className="rounded border border-border px-1.5 py-0.5 text-[11px]">{t('bu.todo.badge.pending')}</span>
          ) : null}
          {todo.batch_id ? (
            <span className="rounded border border-border px-1.5 py-0.5 text-[11px]">{t('bu.todo.badge.batched')}</span>
          ) : null}
          <span
            data-todo-updated=""
            className="ml-auto shrink-0 whitespace-nowrap text-[11px] leading-none tabular-nums text-muted-foreground"
            title={formatWhen(todo.updated_at)}
          >
            {formatWhenCompact(todo.updated_at, new Date())}
          </span>
        </span>
        <span data-todo-title="" className="block w-full truncate font-medium">{todo.title}</span>
        <span data-todo-problem="" className="block w-full truncate text-xs text-muted-foreground">{todo.problem}</span>
      </button>
    </li>
  )
}
