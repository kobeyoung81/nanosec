import { useState } from 'react'
import type { PanelContext } from '../../contract'
import type { TransitionSpec } from '../../lib/buDraft'
import { FormDrawer } from './Shell'
import { NumberInput, SelectRow, TagListInput, TextInput } from './fields'

const OUTCOMES = ['done', 'approved', 'revise', 'rejected', 'expired', 'cancelled']

/** TransitionForm edits one transition: the event pattern, the activation
 *  target, and the facts/priority that ride along. */
export function TransitionForm({ ctx, open, value, isNew, tasks, onClose, onSave, onDelete }: {
  ctx: PanelContext
  open: boolean
  value: TransitionSpec
  isNew: boolean
  tasks: string[]
  onClose: () => void
  onSave: (value: TransitionSpec) => void
  onDelete?: () => void
}) {
  const [draft, setDraft] = useState<TransitionSpec>({ ...value, on: { ...(value.on ?? { type: 'task.completed' }) } })
  const [error, setError] = useState('')
  const patch = (next: Partial<TransitionSpec>) => setDraft((prev) => ({ ...prev, ...next }))
  const patchOn = (next: Partial<TransitionSpec['on']>) => setDraft((prev) => ({ ...prev, on: { ...prev.on, ...next } }))

  const save = () => {
    if (draft.id.trim() === '') { setError(ctx.t('bu.console.form.needId')); return }
    if (!draft.activate) { setError(ctx.t('bu.console.form.needActivate')); return }
    const on = { ...draft.on }
    if (!on.node) delete on.node
    if (!on.outcome) delete on.outcome
    onSave({ ...draft, on })
  }

  const nodeOptions = [{ value: '__none__', label: '—' }, ...tasks.map((t) => ({ value: t, label: t }))]
  const activateOptions = [...tasks.map((t) => ({ value: t, label: t })), { value: '$end', label: '$end' }]

  return (
    <FormDrawer
      ctx={ctx}
      open={open}
      kind="transition"
      title={isNew ? ctx.t('bu.console.transition.add') : ctx.t('bu.console.transition.edit')}
      onClose={onClose}
      onSave={save}
      onDelete={onDelete}
      error={error}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <TextInput ctx={ctx} label="id" value={draft.id} disabled={!isNew} mono onChange={(id) => patch({ id })} />
        <TextInput ctx={ctx} label={ctx.t('bu.console.form.eventType')} value={draft.on.type ?? ''} onChange={(type) => patchOn({ type })} mono />
        <SelectRow ctx={ctx} label={ctx.t('bu.console.form.eventNode')} value={draft.on.node ?? '__none__'} options={nodeOptions} onChange={(node) => patchOn({ node: node === '__none__' ? '' : node })} />
        <SelectRow
          ctx={ctx}
          label={ctx.t('bu.console.form.eventOutcome')}
          value={draft.on.outcome ?? '__none__'}
          options={[{ value: '__none__', label: '—' }, ...OUTCOMES.map((o) => ({ value: o, label: o }))]}
          onChange={(outcome) => patchOn({ outcome: outcome === '__none__' ? '' : outcome })}
        />
        <SelectRow ctx={ctx} label={ctx.t('bu.console.form.activate')} value={draft.activate ?? ''} options={activateOptions} onChange={(activate) => patch({ activate })} />
        <NumberInput ctx={ctx} label={ctx.t('bu.console.form.priority')} value={draft.priority} onChange={(priority) => patch({ priority })} />
      </div>
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.when')} value={draft.when ?? []} onChange={(when) => patch({ when })} />
    </FormDrawer>
  )
}
