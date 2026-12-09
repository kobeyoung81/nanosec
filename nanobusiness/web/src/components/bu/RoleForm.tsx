import { useState } from 'react'
import type { PanelContext } from '../../contract'
import type { RoleSpec } from '../../lib/buDraft'
import { FormDrawer } from './Shell'
import { SelectRow, TagListInput, TextArea, TextInput } from './fields'

const KINDS = [
  { value: 'human', label: 'human' },
  { value: 'agent', label: 'agent' },
]

/** RoleForm edits one RoleSpec: identity, prompt, and the four capability lists. */
export function RoleForm({ ctx, open, value, isNew, onClose, onSave, onDelete }: {
  ctx: PanelContext
  open: boolean
  value: RoleSpec
  isNew: boolean
  onClose: () => void
  onSave: (value: RoleSpec) => void
  onDelete?: () => void
}) {
  const [draft, setDraft] = useState<RoleSpec>({ ...value })
  const [error, setError] = useState('')
  const patch = (next: Partial<RoleSpec>) => setDraft((prev) => ({ ...prev, ...next }))

  const save = () => {
    if (draft.id.trim() === '') { setError(ctx.t('bu.console.form.needId')); return }
    onSave(draft)
  }

  return (
    <FormDrawer
      ctx={ctx}
      open={open}
      kind="role"
      title={isNew ? ctx.t('bu.console.role.add') : ctx.t('bu.console.role.edit')}
      onClose={onClose}
      onSave={save}
      onDelete={onDelete}
      error={error}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <TextInput ctx={ctx} label="id" value={draft.id} disabled={!isNew} mono onChange={(id) => patch({ id })} />
        <TextInput ctx={ctx} label={ctx.t('bu.console.form.name')} value={draft.name ?? ''} onChange={(name) => patch({ name })} />
        <SelectRow ctx={ctx} label={ctx.t('bu.console.form.kind')} value={draft.kind ?? 'human'} options={KINDS} onChange={(kind) => patch({ kind })} />
      </div>
      <TextArea ctx={ctx} label={ctx.t('bu.console.form.description')} value={draft.description ?? ''} onChange={(description) => patch({ description })} rows={2} />
      <TextArea ctx={ctx} label={ctx.t('bu.console.form.prompt')} value={draft.default_prompt ?? ''} onChange={(default_prompt) => patch({ default_prompt })} rows={3} />
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.models')} value={draft.models ?? []} onChange={(models) => patch({ models })} />
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.skills')} value={draft.skills ?? []} onChange={(skills) => patch({ skills })} />
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.tools')} value={draft.tools ?? []} onChange={(tools) => patch({ tools })} />
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.mcp')} value={draft.mcp ?? []} onChange={(mcp) => patch({ mcp })} />
    </FormDrawer>
  )
}
