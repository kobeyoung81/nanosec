import { useState } from 'react'
import type { PanelContext } from '../../contract'
import { buApi } from '../../lib/buApi'
import type { RoleSpec } from '../../lib/buDraft'
import { FormDrawer } from './Shell'
import { SelectRow, TagListInput, TextArea, TextInput } from './fields'

const KINDS = [
  { value: 'human', label: 'human' },
  { value: 'agent', label: 'agent' },
]

/** RoleForm edits one RoleSpec: identity, manual, and the four capability lists.
 *  Renaming the id is a server-side action (it also moves the bindings), so it
 *  is a button here rather than an editable field. */
export function RoleForm({ ctx, open, value, isNew, buId, dirty, onClose, onSave, onDelete, onRenamed }: {
  ctx: PanelContext
  open: boolean
  value: RoleSpec
  isNew: boolean
  buId?: string
  dirty?: boolean
  onClose: () => void
  onSave: (value: RoleSpec) => void
  onDelete?: () => void
  onRenamed?: () => void
}) {
  const [draft, setDraft] = useState<RoleSpec>({ ...value })
  const [error, setError] = useState('')
  const [renameTo, setRenameTo] = useState('')
  const [renaming, setRenaming] = useState(false)
  const patch = (next: Partial<RoleSpec>) => setDraft((prev) => ({ ...prev, ...next }))

  const rename = async () => {
    if (!buId || renameTo.trim() === '' || renameTo === draft.id) return
    setRenaming(true)
    setError('')
    try {
      await buApi.renameRole(buId, draft.id, renameTo.trim())
      setRenameTo('')
      onRenamed?.()
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setRenaming(false)
    }
  }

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
        {!isNew && buId && (
          <div className="flex items-end gap-2" data-role-rename="">
            <TextInput ctx={ctx} label={ctx.t('bu.console.role.rename')} value={renameTo} onChange={setRenameTo} mono />
            <button
              type="button"
              className="h-8 rounded-md border px-2 text-xs disabled:opacity-50"
              disabled={renaming || !!dirty || renameTo.trim() === ''}
              title={ctx.t('bu.console.role.renameHint')}
              onClick={() => void rename()}
            >
              {ctx.t('bu.console.role.rename')}
            </button>
          </div>
        )}
        <TextInput ctx={ctx} label={ctx.t('bu.console.form.name')} value={draft.name ?? ''} onChange={(name) => patch({ name })} />
        <SelectRow ctx={ctx} label={ctx.t('bu.console.form.kind')} value={draft.kind ?? 'human'} options={KINDS} onChange={(kind) => patch({ kind })} />
      </div>
      <TextArea ctx={ctx} label={ctx.t('bu.console.form.description')} value={draft.description ?? ''} onChange={(description) => patch({ description })} rows={2} />
      <TextArea ctx={ctx} label={ctx.t('bu.console.form.prompt')} value={draft.manual ?? draft.default_prompt ?? ''} onChange={(manual) => patch({ manual })} rows={3} />
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.models')} value={draft.models ?? []} onChange={(models) => patch({ models })} />
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.skills')} value={draft.skills ?? []} onChange={(skills) => patch({ skills })} />
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.tools')} value={draft.tools ?? []} onChange={(tools) => patch({ tools })} />
      <TagListInput ctx={ctx} label={ctx.t('bu.console.form.mcp')} value={draft.mcp ?? []} onChange={(mcp) => patch({ mcp })} />
    </FormDrawer>
  )
}
