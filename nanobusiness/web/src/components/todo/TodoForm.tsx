import { useState } from 'react'
import { quickAddReady } from '../../lib/todoData'
import { SelectField, NONE_VALUE, type UiKit } from '../SelectField'

type Props = {
  ui: UiKit
  onSubmit: (input: { title: string; problem: string; type: string; source: string; assignee: string; details: string; priority: string }) => void
  busy?: boolean
  t: (key: string, options?: Record<string, unknown>) => string
}

// Quick add asks for a title and a problem; the full form is the same control
// with three more boxes, which is what keeps one route behind both.
export function TodoForm({ ui, onSubmit, busy, t }: Props) {
  const [title, setTitle] = useState('')
  const [problem, setProblem] = useState('')
  const [type, setType] = useState('')
  const [source, setSource] = useState('')
  const [assignee, setAssignee] = useState('')
  const [details, setDetails] = useState('')
  const [priority, setPriority] = useState('')
  const [expanded, setExpanded] = useState(false)
  const ready = quickAddReady({ title, problem })
  const priorityOptions = [
    { value: NONE_VALUE, label: t('bu.todo.priority.unset') },
    ...['P0', 'P1', 'P2', 'P3'].map((p) => ({ value: p, label: t(`bu.todo.priority.${p}`) })),
  ]

  return (
    <form
      className="space-y-2 rounded-md border border-border p-3"
      onSubmit={(event) => {
        event.preventDefault()
        if (!ready) return
        onSubmit({ title, problem, type, source, assignee, details, priority })
        setTitle('')
        setProblem('')
        setDetails('')
      }}
    >
      <div className="grid gap-2 sm:grid-cols-2">
        <label className="text-sm">
          <span className="mb-1 block font-medium">{t('bu.todo.field.title')}</span>
          <input
            className="w-full rounded border border-border bg-background px-2 py-1.5"
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            required
          />
        </label>
        <label className="text-sm">
          <span className="mb-1 block font-medium">{t('bu.todo.field.problem')}</span>
          <input
            className="w-full rounded border border-border bg-background px-2 py-1.5"
            value={problem}
            onChange={(event) => setProblem(event.target.value)}
            required
          />
        </label>
      </div>
      <button type="button" className="text-sm text-primary underline" onClick={() => setExpanded(!expanded)}>
        {expanded ? t('bu.todo.form.hide') : t('bu.todo.form.more')}
      </button>
      {expanded ? (
        <div className="grid gap-2 sm:grid-cols-3">
          <label className="text-sm">
            <span className="mb-1 block">{t('bu.todo.field.type')}</span>
            <input className="w-full rounded border border-border bg-background px-2 py-1.5" value={type} onChange={(e) => setType(e.target.value)} />
          </label>
          <label className="text-sm">
            <span className="mb-1 block">{t('bu.todo.field.source')}</span>
            <input className="w-full rounded border border-border bg-background px-2 py-1.5" value={source} onChange={(e) => setSource(e.target.value)} />
          </label>
          <label className="text-sm">
            <span className="mb-1 block">{t('bu.todo.field.assignee')}</span>
            <input className="w-full rounded border border-border bg-background px-2 py-1.5" value={assignee} onChange={(e) => setAssignee(e.target.value)} />
          </label>
          <label className="text-sm">
            <span className="mb-1 block">{t('bu.todo.field.priority')}</span>
            <SelectField
              ui={ui}
              className="w-full"
              ariaLabel={t('bu.todo.field.priority')}
              value={priority ? priority : NONE_VALUE}
              options={priorityOptions}
              onChange={(value) => setPriority(value === NONE_VALUE ? '' : value)}
            />
          </label>
          <label className="text-sm sm:col-span-3">
            <span className="mb-1 block">{t('bu.todo.field.details')}</span>
            <textarea className="w-full rounded border border-border bg-background px-2 py-1.5" rows={3} value={details} onChange={(e) => setDetails(e.target.value)} />
          </label>
        </div>
      ) : null}
      <button
        type="submit"
        disabled={!ready || busy}
        className="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground disabled:opacity-50"
      >
        {t('bu.todo.form.add')}
      </button>
    </form>
  )
}
