import { useState } from 'react'
import type { PanelContext } from '../../contract'
import type { WorkflowSpec } from '../../lib/buDraft'
import { FormDrawer } from './Shell'
import { TextArea, TextInput } from './fields'

/** WorkflowForm edits the container fields of one workflow. Tasks and
 *  transitions live on the design page, not here. */
export function WorkflowForm({ ctx, open, value, isNew, onClose, onSave, onDelete }: {
  ctx: PanelContext
  open: boolean
  value: WorkflowSpec
  isNew: boolean
  onClose: () => void
  onSave: (value: WorkflowSpec) => void
  onDelete?: () => void
}) {
  const [draft, setDraft] = useState<WorkflowSpec>({ ...value })
  const [error, setError] = useState('')
  const patch = (next: Partial<WorkflowSpec>) => setDraft((prev) => ({ ...prev, ...next }))

  const save = () => {
    if (draft.id.trim() === '') { setError(ctx.t('bu.console.form.needId')); return }
    const out: WorkflowSpec = { ...draft }
    if (!out.tasks) out.tasks = []
    if (!out.transitions) out.transitions = []
    onSave(out)
  }

  return (
    <FormDrawer
      ctx={ctx}
      open={open}
      kind="workflow"
      title={isNew ? ctx.t('bu.console.workflow.add') : ctx.t('bu.console.workflow.edit')}
      onClose={onClose}
      onSave={save}
      onDelete={onDelete}
      error={error}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <TextInput ctx={ctx} label="id" value={draft.id} disabled={!isNew} mono onChange={(id) => patch({ id })} />
        <TextInput ctx={ctx} label={ctx.t('bu.console.form.name')} value={draft.name ?? ''} onChange={(name) => patch({ name })} />
      </div>
      <TextArea ctx={ctx} label={ctx.t('bu.console.form.description')} value={draft.description ?? ''} onChange={(description) => patch({ description })} rows={2} />
    </FormDrawer>
  )
}
