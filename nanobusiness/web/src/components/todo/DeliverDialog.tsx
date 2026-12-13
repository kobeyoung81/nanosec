import { useMemo, useState } from 'react'
import type { ApiTodo } from '../../lib/todoApi'
import { todoRef } from '../../lib/todoData'

type Props = {
  todo: ApiTodo
  candidates: ApiTodo[]
  busy?: boolean
  onSubmit: (name: string, memberIds: string[]) => void
  onCancel: () => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// "Initiate delivery" stops at organising the batch: the todo itself is already
// a member, the person names the batch and adds or drops the other scheduled
// todos (FR-23, U-6). Starting the run stays the batch's own button.
export function DeliverDialog({ todo, candidates, busy, onSubmit, onCancel, t }: Props) {
  const [name, setName] = useState('')
  const [members, setMembers] = useState<string[]>([todo.id])
  const [error, setError] = useState('')

  const others = useMemo(() => candidates.filter((c) => c.id !== todo.id), [candidates, todo.id])

  const toggle = (id: string) => {
    setMembers((current) => (current.includes(id) ? current.filter((m) => m !== id) : [...current, id]))
  }

  return (
    <form
      data-deliver-dialog=""
      className="space-y-2 rounded-md border border-border p-3"
      onSubmit={(event) => {
        event.preventDefault()
        if (!name.trim()) {
          setError(t('bu.todo.deliver.nameRequired'))
          return
        }
        setError('')
        onSubmit(name.trim(), members)
      }}
    >
      <p className="text-sm font-medium">{t('bu.todo.deliver.title')}</p>
      <p className="text-xs text-muted-foreground">{t('bu.todo.deliver.hint')}</p>
      <label className="block text-sm">
        <span className="mb-1 block">{t('bu.todo.deliver.name')}</span>
        <input
          className="w-full rounded border border-border bg-background px-2 py-1.5"
          value={name}
          onChange={(event) => setName(event.target.value)}
          required
        />
      </label>
      <div>
        <p className="mb-1 text-sm">{t('bu.todo.deliver.members')}</p>
        <ul className="space-y-1 text-sm">
          <li className="flex items-center gap-2">
            <span>{todoRef(todo)}</span>
            <span className="text-xs text-muted-foreground">{t('bu.todo.deliver.current')}</span>
          </li>
          {others.map((candidate) => (
            <li key={candidate.id} className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={members.includes(candidate.id)}
                onChange={() => toggle(candidate.id)}
                aria-label={t('bu.todo.deliver.toggle', { title: candidate.title })}
              />
              <span>
                {todoRef(candidate)} {candidate.title}
              </span>
            </li>
          ))}
        </ul>
      </div>
      {error ? <p role="alert" className="text-xs text-danger">{error}</p> : null}
      <div className="flex gap-2">
        <button type="submit" disabled={busy} className="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground disabled:opacity-50">
          {t('bu.todo.deliver.submit')}
        </button>
        <button type="button" className="rounded border border-border px-3 py-1.5 text-sm" onClick={onCancel}>
          {t('bu.todo.form.cancel')}
        </button>
      </div>
    </form>
  )
}
