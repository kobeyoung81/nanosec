import { useState } from 'react'
import type { PanelContext } from '../../contract'
import type { AssetRef, TaskSpec } from '../../lib/buDraft'
import { FormDrawer } from './Shell'
import { KeyValueInput, NumberInput, SelectRow, SwitchRow, TagListInput, TextArea, TextInput } from './fields'

type Ui = Record<string, any>
type IntentObject = { desired?: string; acceptance?: string; evaluator?: string; horizon?: string }

const PRESETS = [
  { value: 'intake', label: 'intake' },
  { value: 'execute', label: 'execute' },
  { value: 'review', label: 'review' },
  { value: 'collect', label: 'collect' },
]
const JOINS = [
  { value: 'all', label: 'all' },
  { value: 'any', label: 'any' },
  { value: 'n_of', label: 'n_of' },
]

function asIntent(value: TaskSpec['intent']): IntentObject {
  if (!value) return {}
  if (typeof value === 'string') return { desired: value }
  return value as IntentObject
}

/** TaskForm edits every field of one task. reads get their own rows because a
 *  read may be optional or pinned; writes are plain asset ids (the spec forbids
 *  revision/required on an output). */
export function TaskForm({ ctx, open, value, isNew, assets, roles, onClose, onSave, onDelete }: {
  ctx: PanelContext
  open: boolean
  value: TaskSpec
  isNew: boolean
  assets: string[]
  roles: string[]
  onClose: () => void
  onSave: (value: TaskSpec) => void
  onDelete?: () => void
}) {
  const { Input, Switch, Button, FormField } = ctx.ui as Ui
  const [draft, setDraft] = useState<TaskSpec>({ ...value })
  const [intent, setIntent] = useState<IntentObject>(asIntent(value.intent))
  const [structured, setStructured] = useState(Boolean(value.intent && typeof value.intent === 'object'))
  const [reads, setReads] = useState<AssetRef[]>(value.reads ?? [])
  const [writes, setWrites] = useState<string[]>((value.writes ?? []).map((w) => w.asset))
  const [join, setJoin] = useState(value.join?.strategy ?? '')
  const [joinK, setJoinK] = useState<number | undefined>(value.join?.k)
  const [hasCall, setHasCall] = useState(Boolean(value.call))
  const [call, setCall] = useState<Record<string, any>>(value.call ?? {})
  const [error, setError] = useState('')

  const patch = (next: Partial<TaskSpec>) => setDraft((prev) => ({ ...prev, ...next }))
  const patchCall = (next: Record<string, any>) => setCall((prev) => ({ ...prev, ...next }))

  const save = () => {
    if (draft.id.trim() === '') { setError(ctx.t('bu.console.form.needId')); return }
    const out: TaskSpec = {
      ...draft,
      intent: structured ? { ...intent } : (intent.desired ?? ''),
      reads: reads.filter((r) => r.asset !== ''),
      writes: writes.filter((w) => w !== '').map((asset) => ({ asset })),
    }
    if (!out.reads?.length) delete out.reads
    if (!out.writes?.length) delete out.writes
    if (join === '') delete out.join
    else out.join = join === 'n_of' ? { strategy: join, k: joinK ?? 1 } : { strategy: join }
    if (hasCall) out.call = { ...call }
    else delete out.call
    onSave(out)
  }

  const roleOptions = roles.map((r) => ({ value: `role:${r}`, label: r }))

  return (
    <FormDrawer
      ctx={ctx}
      open={open}
      kind="task"
      title={isNew ? ctx.t('bu.console.task.add') : ctx.t('bu.console.task.edit')}
      description={draft.id ? `${draft.id} · ${draft.title ?? ''}` : ''}
      onClose={onClose}
      onSave={save}
      onDelete={onDelete}
      error={error}
    >
      <div className="flex flex-col gap-3">
        <div className="grid gap-3 sm:grid-cols-2">
          <TextInput ctx={ctx} label="id" value={draft.id} disabled={!isNew} mono onChange={(id) => patch({ id })} />
          <TextInput ctx={ctx} label={ctx.t('bu.console.form.title')} value={draft.title ?? ''} onChange={(title) => patch({ title })} />
          <SelectRow ctx={ctx} label={ctx.t('bu.console.form.preset')} value={draft.preset ?? 'execute'} options={PRESETS} onChange={(preset) => patch({ preset })} />
          <SelectRow ctx={ctx} label={ctx.t('bu.console.form.grant')} value={draft.grant ?? ''} options={roleOptions} onChange={(grant) => patch({ grant })} />
        </div>
        <TextArea ctx={ctx} label={ctx.t('bu.console.form.description')} value={draft.description ?? ''} onChange={(description) => patch({ description })} rows={2} />
        <TextArea ctx={ctx} label={ctx.t('bu.console.form.prompt')} value={draft.prompt ?? ''} onChange={(prompt) => patch({ prompt })} rows={2} />
        <TextInput
          ctx={ctx}
          label={ctx.t('bu.console.form.reworkLimit')}
          value={draft.rework_limit === undefined ? '' : String(draft.rework_limit)}
          placeholder={ctx.t('bu.console.form.reworkLimitHint')}
          mono
          onChange={(v) => {
            const n = Number.parseInt(v, 10)
            patch({ rework_limit: Number.isFinite(n) && n >= 0 ? n : undefined })
          }}
        />

        <div className="flex items-center gap-2 text-xs font-medium text-muted-foreground">
          {ctx.t('bu.console.form.intent')}
          <Button type="button" size="sm" variant={structured ? 'outline' : 'secondary'} onClick={() => setStructured(false)}>{ctx.t('bu.console.form.intentText')}</Button>
          <Button type="button" size="sm" variant={structured ? 'secondary' : 'outline'} onClick={() => setStructured(true)}>{ctx.t('bu.console.form.intentObject')}</Button>
        </div>
        {structured ? (
          <div className="grid gap-3 sm:grid-cols-2">
            <TextInput ctx={ctx} label={ctx.t('bu.console.form.desired')} value={intent.desired ?? ''} onChange={(desired) => setIntent((p) => ({ ...p, desired }))} />
            <TextInput ctx={ctx} label={ctx.t('bu.console.form.acceptance')} value={intent.acceptance ?? ''} onChange={(acceptance) => setIntent((p) => ({ ...p, acceptance }))} />
            <TextInput ctx={ctx} label={ctx.t('bu.console.form.evaluator')} value={intent.evaluator ?? ''} onChange={(evaluator) => setIntent((p) => ({ ...p, evaluator }))} mono />
            <TextInput ctx={ctx} label={ctx.t('bu.console.form.horizon')} value={intent.horizon ?? ''} onChange={(horizon) => setIntent((p) => ({ ...p, horizon }))} mono />
          </div>
        ) : (
          <TextInput ctx={ctx} label={ctx.t('bu.console.form.acceptance')} value={intent.desired ?? ''} onChange={(desired) => setIntent({ desired })} />
        )}

        <div className="grid gap-3 sm:grid-cols-2">
          <TextInput ctx={ctx} label={ctx.t('bu.console.form.due')} value={(draft.commitment?.due as string) ?? ''} placeholder="PT24H" onChange={(due) => patch({ commitment: { ...(draft.commitment ?? {}), due } })} mono />
          <TextInput ctx={ctx} label={ctx.t('bu.console.form.measure')} value={(draft.commitment?.measure as string) ?? ''} onChange={(measure) => patch({ commitment: { ...(draft.commitment ?? {}), measure } })} />
        </div>
        <TagListInput
          ctx={ctx}
          label={ctx.t('bu.console.form.escalation')}
          value={((draft.commitment?.escalation as string[]) ?? [])}
          onChange={(escalation) => patch({ commitment: { ...(draft.commitment ?? {}), escalation } })}
        />

        <FormField label={ctx.t('bu.console.form.reads')}>
          <div className="flex flex-col gap-1" data-reads-editor="">
            {reads.map((ref, index) => (
              <div key={`${ref.asset}-${index}`} className="flex items-center gap-1">
                <select
                  value={ref.asset}
                  onChange={(e) => setReads(reads.map((r, i) => (i === index ? { ...r, asset: e.target.value } : r)))}
                  className="h-8 min-w-0 flex-1 rounded-md border bg-background px-1 font-mono text-xs"
                  data-read-asset={index}
                >
                  <option value="">—</option>
                  {assets.map((a) => <option key={a} value={a}>{a}</option>)}
                </select>
                <Input
                  type="number"
                  min={1}
                  value={ref.revision ?? ''}
                  onChange={(e: { target: { value: string } }) => setReads(reads.map((r, i) => (i === index ? { ...r, revision: e.target.value === '' ? undefined : Number(e.target.value) } : r)))}
                  className="h-8 w-16 text-xs"
                  title="revision"
                />
                <label className="flex items-center gap-1 text-xs text-muted-foreground">
                  <Switch checked={ref.required !== false} onCheckedChange={(on: boolean) => setReads(reads.map((r, i) => (i === index ? { ...r, required: on } : r)))} />
                  {ctx.t('bu.console.content.required')}
                </label>
                <Button type="button" variant="ghost" size="sm" onClick={() => setReads(reads.filter((_, i) => i !== index))}>×</Button>
              </div>
            ))}
            <Button type="button" variant="outline" size="sm" onClick={() => setReads([...reads, { asset: assets[0] ?? '' }])}>+</Button>
          </div>
        </FormField>

        <TagListInput
          ctx={ctx}
          label={ctx.t('bu.console.form.writes')}
          value={writes}
          onChange={setWrites}
          placeholder={assets.join(' · ')}
        />

        <div className="grid gap-3 sm:grid-cols-2">
          <SelectRow ctx={ctx} label={ctx.t('bu.console.form.join')} value={join || '__none__'} options={[{ value: '__none__', label: '—' }, ...JOINS]} onChange={(next) => setJoin(next === '__none__' ? '' : next)} />
          {join === 'n_of' && <NumberInput ctx={ctx} label="k" value={joinK} min={1} onChange={setJoinK} />}
        </div>

        <SwitchRow ctx={ctx} label={ctx.t('bu.console.call.enable')} checked={hasCall} onChange={setHasCall} />
        {hasCall && (
          <div className="flex flex-col gap-3 rounded-md border p-2" data-call-editor="">
            <TextInput ctx={ctx} label={ctx.t('bu.console.call.workflow')} value={(call.workflow as string) ?? ''} onChange={(workflow) => patchCall({ workflow })} mono />
            <KeyValueInput ctx={ctx} label="with" value={(call.with as Record<string, string>) ?? {}} onChange={(withValue) => patchCall({ with: withValue })} />
            <KeyValueInput ctx={ctx} label="returns" value={(call.returns as Record<string, string>) ?? {}} onChange={(returns) => patchCall({ returns })} />
            <TagListInput ctx={ctx} label="outputs" value={(call.outputs as string[]) ?? []} onChange={(outputs) => patchCall({ outputs })} />
            <div className="grid gap-3 sm:grid-cols-2">
              <TextInput ctx={ctx} label={ctx.t('bu.console.call.pin')} value={(call.pin as string) ?? ''} onChange={(pin) => patchCall({ pin })} mono />
              <TextInput ctx={ctx} label={ctx.t('bu.console.call.onTimeout')} value={(call.on_timeout as string) ?? ''} onChange={(on_timeout) => patchCall({ on_timeout })} mono />
            </div>
            <SwitchRow ctx={ctx} label={ctx.t('bu.console.call.cascade')} checked={Boolean(call.cascade)} onChange={(cascade) => patchCall({ cascade })} />
          </div>
        )}
      </div>
    </FormDrawer>
  )
}
