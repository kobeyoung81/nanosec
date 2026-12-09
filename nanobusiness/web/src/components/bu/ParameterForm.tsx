import { useState } from 'react'
import type { PanelContext } from '../../contract'
import type { ParameterSpec } from '../../lib/buDraft'
import { FormDrawer } from './Shell'
import { SelectRow, SwitchRow, TagListInput, TextArea, TextInput } from './fields'

type Ui = Record<string, any>

const TYPES = [
  { value: 'string', label: 'string' },
  { value: 'number', label: 'number' },
  { value: 'boolean', label: 'boolean' },
  { value: 'object', label: 'object' },
  { value: 'array', label: 'array' },
]

/** ParameterForm edits one ParameterSpec. `default` follows the declared type:
 *  a switch for boolean, a number box, text for string, JSON for object/array. */
export function ParameterForm({ ctx, open, value, isNew, scopeName, onClose, onSave, onDelete }: {
  ctx: PanelContext
  open: boolean
  value: ParameterSpec
  isNew: boolean
  scopeName: string
  onClose: () => void
  onSave: (value: ParameterSpec) => void
  onDelete?: () => void
}) {
  const { Input, FormField } = ctx.ui as Ui
  const [draft, setDraft] = useState<ParameterSpec>({ ...value })
  const [jsonText, setJsonText] = useState(
    value.default !== undefined && typeof value.default === 'object' ? JSON.stringify(value.default, null, 2) : '',
  )
  const [error, setError] = useState('')
  const type = draft.type ?? 'string'

  const patch = (next: Partial<ParameterSpec>) => setDraft((prev) => ({ ...prev, ...next }))

  const save = () => {
    if (draft.id.trim() === '') { setError(ctx.t('bu.console.form.needId')); return }
    let out: ParameterSpec = { ...draft }
    if (type === 'object' || type === 'array') {
      if (jsonText.trim() !== '') {
        try {
          out.default = JSON.parse(jsonText)
        } catch {
          setError(ctx.t('bu.console.form.badJson'))
          return
        }
      } else {
        delete out.default
      }
    }
    if (type === 'number' && out.default !== undefined && out.default !== '') out.default = Number(out.default)
    onSave(out)
  }

  return (
    <FormDrawer
      ctx={ctx}
      open={open}
      kind="parameter"
      title={isNew ? ctx.t('bu.console.param.add') : ctx.t('bu.console.param.edit')}
      description={scopeName || ctx.t('bu.console.content.unitScope')}
      onClose={onClose}
      onSave={save}
      onDelete={onDelete}
      error={error}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <TextInput ctx={ctx} label="id" value={draft.id} disabled={!isNew} mono onChange={(id) => patch({ id })} />
        <SelectRow ctx={ctx} label={ctx.t('bu.console.form.type')} value={type} options={TYPES} onChange={(next) => patch({ type: next })} />
      </div>
      <SwitchRow ctx={ctx} label={ctx.t('bu.console.content.required')} checked={Boolean(draft.required)} onChange={(required) => patch({ required })} />
      {type === 'string' && (
        <TextInput
          ctx={ctx}
          label={ctx.t('bu.console.form.default')}
          value={typeof draft.default === 'string' ? draft.default : draft.default === undefined ? '' : String(draft.default)}
          onChange={(text) => patch({ default: text === '' ? undefined : text })}
        />
      )}
      {type === 'number' && (
        <FormField label={ctx.t('bu.console.form.default')}>
          <Input
            type="number"
            value={typeof draft.default === 'number' ? draft.default : ''}
            onChange={(e: { target: { value: string } }) => patch({ default: e.target.value === '' ? undefined : Number(e.target.value) })}
            className="h-8 text-sm"
          />
        </FormField>
      )}
      {type === 'boolean' && (
        <SwitchRow ctx={ctx} label={ctx.t('bu.console.form.default')} checked={Boolean(draft.default)} onChange={(v) => patch({ default: v })} />
      )}
      {(type === 'object' || type === 'array') && (
        <FormField label={ctx.t('bu.console.form.default')} hint="JSON">
          <textarea
            value={jsonText}
            spellCheck={false}
            onChange={(e) => setJsonText(e.target.value)}
            className="h-28 w-full rounded-md border bg-background p-2 font-mono text-xs"
            data-param-default-json=""
          />
        </FormField>
      )}
      <TextArea ctx={ctx} label={ctx.t('bu.console.form.description')} value={draft.description ?? ''} onChange={(description) => patch({ description })} rows={2} />
      <TagListInput
        ctx={ctx}
        label={ctx.t('bu.console.form.enum')}
        value={(draft.enum ?? []).map((v) => String(v))}
        onChange={(items) => patch({ enum: items.length === 0 ? undefined : items.map((v) => (type === 'number' ? Number(v) : v)) })}
        placeholder={ctx.t('bu.console.form.enumHint')}
      />
    </FormDrawer>
  )
}
