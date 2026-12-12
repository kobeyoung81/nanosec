import { useState } from 'react'
import type { ApiTodo } from '../../lib/todoApi'

type Props = {
  todo: ApiTodo
  busy?: boolean
  onCancel: () => void
  onSubmit: (action: string, input: Record<string, unknown>) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// Which action needs a second screen. The list is explicit: an action that gets
// no entry here runs on one click, and everything that needs a reason, a target
// or a unit is asked for it instead of guessing a default.
const NEEDS_INPUT = new Set(['defer', 'decline', 'reopen', 'merge', 'transfer', 'return', 'restrict', 'candidate', 'suggest'])

export function needsForm(action: string): boolean {
  return NEEDS_INPUT.has(action)
}

export function TransferDialog({ todo, busy, onCancel, onSubmit, t }: Props) {
  const [reason, setReason] = useState('')
  const [condition, setCondition] = useState('')
  const [target, setTarget] = useState('')
  const [unit, setUnit] = useState('')
  const [restricted, setRestricted] = useState(!todo.restricted)
  const action = todo.allowed_actions.find((candidate) => NEEDS_INPUT.has(candidate)) ?? ''

  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    const input: Record<string, unknown> = {}
    if (['defer'].includes(action)) {
      input.reason = reason
      input.review_condition = condition
    } else if (['decline', 'reopen', 'return'].includes(action)) {
      input.reason = reason
    } else if (['merge', 'candidate'].includes(action)) {
      input.target_number = Number(target)
    } else if (action === 'transfer') {
      input.reason = reason
      input.target_unit = unit
    } else if (action === 'restrict') {
      input.restricted = restricted
    } else if (action === 'suggest') {
      input.rationale = reason
      input.evidence = [{ kind: 'link', ref: target }]
    }
    onSubmit(action, input)
  }

  return (
    <form className="space-y-2 rounded-md border border-border p-3" onSubmit={submit}>
      <h3 className="text-sm font-medium">{t(`bu.todo.action.${action}`)}</h3>
      {action === 'defer' || action === 'decline' || action === 'reopen' || action === 'return' || action === 'transfer' ? (
        <label className="block text-sm">
          <span className="mb-1 block">{t('bu.todo.field.reason')}</span>
          <textarea className="w-full rounded border border-border bg-background px-2 py-1.5" rows={2} value={reason} onChange={(e) => setReason(e.target.value)} required />
        </label>
      ) : null}
      {action === 'defer' ? (
        <label className="block text-sm">
          <span className="mb-1 block">{t('bu.todo.field.reviewCondition')}</span>
          <input className="w-full rounded border border-border bg-background px-2 py-1.5" value={condition} onChange={(e) => setCondition(e.target.value)} required />
        </label>
      ) : null}
      {action === 'merge' || action === 'candidate' || action === 'suggest' ? (
        <label className="block text-sm">
          <span className="mb-1 block">{action === 'suggest' ? t('bu.todo.field.evidence') : t('bu.todo.field.targetNumber')}</span>
          <input
            className="w-full rounded border border-border bg-background px-2 py-1.5"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            inputMode={action === 'suggest' ? 'text' : 'numeric'}
            required
          />
        </label>
      ) : null}
      {action === 'transfer' ? (
        <label className="block text-sm">
          <span className="mb-1 block">{t('bu.todo.field.targetUnit')}</span>
          <input
            className="w-full rounded border border-border bg-background px-2 py-1.5"
            placeholder="org/bu"
            value={unit}
            onChange={(e) => setUnit(e.target.value)}
            required
          />
        </label>
      ) : null}
      {action === 'restrict' ? (
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={restricted} onChange={(e) => setRestricted(e.target.checked)} />
          {t('bu.todo.field.restricted')}
        </label>
      ) : null}
      <div className="flex gap-2">
        <button type="submit" disabled={busy} className="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground disabled:opacity-50">
          {t('bu.todo.form.submit')}
        </button>
        <button type="button" onClick={onCancel} className="rounded-md border border-border px-3 py-1.5 text-sm">
          {t('bu.todo.form.cancel')}
        </button>
      </div>
    </form>
  )
}
