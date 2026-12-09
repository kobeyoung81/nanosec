import { useState } from 'react'
import type { PanelContext } from '../../contract'
import type { AssetSpec } from '../../lib/buDraft'
import { FormDrawer } from './Shell'
import { SelectRow, TextArea, TextInput } from './fields'

const KINDS = [
  { value: '__none__', label: '—' },
  { value: 'document', label: 'document' },
  { value: 'code', label: 'code' },
  { value: 'dataset', label: 'dataset' },
  { value: 'design', label: 'design' },
  { value: 'media', label: 'media' },
  { value: 'other', label: 'other' },
]

/** AssetForm edits one AssetSpec. `scope` is fixed by where the asset is
 *  declared (unit / workflow / task) and only shown, never changed here.
 *
 *  A definition carries no address and no representation: both are per project
 *  and live in the asset binding (see the unit's binding drawer). */
export function AssetForm({ ctx, open, value, isNew, scope, scopeName, onClose, onSave, onDelete }: {
  ctx: PanelContext
  open: boolean
  value: AssetSpec
  isNew: boolean
  scope: string
  scopeName: string
  onClose: () => void
  onSave: (value: AssetSpec) => void
  onDelete?: () => void
}) {
  const [draft, setDraft] = useState<AssetSpec>({ ...value, scope: value.scope ?? scope })
  const [error, setError] = useState('')
  const patch = (next: Partial<AssetSpec>) => setDraft((prev) => ({ ...prev, ...next }))

  const save = () => {
    if (draft.id.trim() === '') { setError(ctx.t('bu.console.form.needId')); return }
    const out: AssetSpec = { ...draft, scope }
    delete out.locator
    delete out.format
    onSave(out)
  }

  return (
    <FormDrawer
      ctx={ctx}
      open={open}
      kind="asset"
      title={isNew ? ctx.t('bu.console.asset.add') : ctx.t('bu.console.asset.edit')}
      description={scopeName || ctx.t('bu.console.content.unitScope')}
      onClose={onClose}
      onSave={save}
      onDelete={onDelete}
      error={error}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <TextInput ctx={ctx} label="id" value={draft.id} disabled={!isNew} mono onChange={(id) => patch({ id })} />
        <TextInput ctx={ctx} label={ctx.t('bu.console.form.name')} value={draft.name ?? ''} onChange={(name) => patch({ name })} />
        <TextInput ctx={ctx} label={ctx.t('bu.console.form.scope')} value={scopeName || scope} disabled onChange={() => undefined} />
        <SelectRow ctx={ctx} label={ctx.t('bu.console.form.kind')} value={draft.kind ?? '__none__'} options={KINDS} onChange={(kind) => patch({ kind: kind === '__none__' ? undefined : kind })} />
        <TextInput ctx={ctx} label={ctx.t('bu.console.form.schemaHint')} value={draft.schema_hint ?? ''} onChange={(schema_hint) => patch({ schema_hint })} />
      </div>
      <TextArea ctx={ctx} label={ctx.t('bu.console.form.description')} value={draft.description ?? ''} onChange={(description) => patch({ description })} rows={3} />
      <div className="text-xs text-muted-foreground" data-asset-binding-hint="">
        {ctx.t('bu.asset.descriptionHint')}
      </div>
    </FormDrawer>
  )
}
