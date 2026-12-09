// Small inputs shared by every structured editor. They read the host kit from
// the panel context, like the rest of the plugin, so one control implementation
// serves the console and the shell.
import { useState } from 'react'
import type { ReactNode } from 'react'
import type { PanelContext } from '../../contract'

type Ui = Record<string, any>

export function Field({ ctx, label, hint, children }: {
  ctx: PanelContext
  label: string
  hint?: string
  children: ReactNode
}) {
  const { FormField } = ctx.ui as Ui
  return <FormField label={label} hint={hint}>{children}</FormField>
}

export function TextInput({ ctx, label, value, onChange, placeholder, disabled, mono }: {
  ctx: PanelContext
  label: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
  disabled?: boolean
  mono?: boolean
}) {
  const { Input, FormField } = ctx.ui as Ui
  return (
    <FormField label={label}>
      <Input
        value={value}
        disabled={disabled}
        placeholder={placeholder}
        onChange={(e: { target: { value: string } }) => onChange(e.target.value)}
        className={`h-8 text-sm${mono ? ' font-mono text-xs' : ''}`}
      />
    </FormField>
  )
}

export function TextArea({ ctx, label, value, onChange, rows = 3, hint, mono }: {
  ctx: PanelContext
  label: string
  value: string
  onChange: (value: string) => void
  rows?: number
  hint?: string
  mono?: boolean
}) {
  const { Textarea, FormField } = ctx.ui as Ui
  return (
    <FormField label={label} hint={hint}>
      <Textarea
        value={value}
        rows={rows}
        onChange={(e: { target: { value: string } }) => onChange(e.target.value)}
        className={mono ? 'font-mono text-xs' : 'text-sm'}
      />
    </FormField>
  )
}

export function NumberInput({ ctx, label, value, onChange, min }: {
  ctx: PanelContext
  label: string
  value: number | undefined
  onChange: (value: number | undefined) => void
  min?: number
}) {
  const { Input, FormField } = ctx.ui as Ui
  return (
    <FormField label={label}>
      <Input
        type="number"
        min={min}
        value={value ?? ''}
        onChange={(e: { target: { value: string } }) => {
          const raw = e.target.value
          onChange(raw === '' ? undefined : Number(raw))
        }}
        className="h-8 text-sm"
      />
    </FormField>
  )
}

export function SwitchRow({ ctx, label, checked, onChange, hint }: {
  ctx: PanelContext
  label: string
  checked: boolean
  onChange: (value: boolean) => void
  hint?: string
}) {
  const { Switch, FormField } = ctx.ui as Ui
  return (
    <FormField label={label} hint={hint}>
      <Switch checked={checked} onCheckedChange={onChange} data-field-switch="" />
    </FormField>
  )
}

export function SelectRow({ ctx, label, value, options, onChange, placeholder }: {
  ctx: PanelContext
  label: string
  value: string
  options: { value: string; label: string }[]
  onChange: (value: string) => void
  placeholder?: string
}) {
  const { Select, SelectTrigger, SelectValue, SelectContent, SelectItem, FormField } = ctx.ui as Ui
  return (
    <FormField label={label}>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger className="h-8 text-sm" data-field-select="">
          <SelectValue placeholder={placeholder ?? ''} />
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}
        </SelectContent>
      </Select>
    </FormField>
  )
}

/** TagListInput edits a string[] as chips: type, press Enter, click × to drop. */
export function TagListInput({ ctx, label, value, onChange, placeholder }: {
  ctx: PanelContext
  label: string
  value: string[]
  onChange: (value: string[]) => void
  placeholder?: string
}) {
  const { Input, Badge, FormField, Button } = ctx.ui as Ui
  const [draft, setDraft] = useState('')
  const add = () => {
    const next = draft.trim()
    if (!next || value.includes(next)) { setDraft(''); return }
    onChange([...value, next])
    setDraft('')
  }
  return (
    <FormField label={label}>
      <div className="flex flex-col gap-1.5" data-tag-list="">
        <div className="flex flex-wrap gap-1">
          {value.map((item) => (
            <Badge key={item} variant="secondary" className="gap-1">
              {item}
              <button
                type="button"
                aria-label={`remove ${item}`}
                data-tag-remove={item}
                className="text-muted-foreground hover:text-danger"
                onClick={() => onChange(value.filter((v) => v !== item))}
              >
                ×
              </button>
            </Badge>
          ))}
          {value.length === 0 && <span className="text-xs text-muted-foreground">—</span>}
        </div>
        <div className="flex gap-1">
          <Input
            value={draft}
            placeholder={placeholder}
            onChange={(e: { target: { value: string } }) => setDraft(e.target.value)}
            onKeyDown={(e: { key: string; preventDefault: () => void }) => {
              if (e.key === 'Enter') { e.preventDefault(); add() }
            }}
            className="h-8 text-xs"
            data-tag-input=""
          />
          <Button type="button" variant="outline" size="sm" onClick={add}>+</Button>
        </div>
      </div>
    </FormField>
  )
}

/** KeyValueInput edits the string→string maps call.with / call.returns use. */
export function KeyValueInput({ ctx, label, value, onChange }: {
  ctx: PanelContext
  label: string
  value: Record<string, string>
  onChange: (value: Record<string, string>) => void
}) {
  const { Input, Button, FormField } = ctx.ui as Ui
  const rows = Object.entries(value ?? {})
  const write = (index: number, key: string, val: string) => {
    const next = rows.map((row, i) => (i === index ? [key, val] as [string, string] : row))
    onChange(Object.fromEntries(next.filter(([k]) => k !== '')))
  }
  return (
    <FormField label={label}>
      <div className="flex flex-col gap-1" data-kv-list="">
        {rows.map(([key, val], index) => (
          <div key={`${key}-${index}`} className="flex gap-1">
            <Input value={key} onChange={(e: { target: { value: string } }) => write(index, e.target.value, val)} className="h-8 font-mono text-xs" placeholder="key" />
            <Input value={val} onChange={(e: { target: { value: string } }) => write(index, key, e.target.value)} className="h-8 font-mono text-xs" placeholder="value" />
            <Button type="button" variant="ghost" size="sm" onClick={() => onChange(Object.fromEntries(rows.filter((_, i) => i !== index)))}>×</Button>
          </div>
        ))}
        <Button type="button" variant="outline" size="sm" onClick={() => onChange({ ...value, [`key${rows.length + 1}`]: '' })}>+</Button>
      </div>
    </FormField>
  )
}

const LOCATOR_TYPES = ['inline', 'uri', 'repo', 'artifact'] as const

export type LocatorValue = {
  type: string
  uri?: string
  repo?: { url?: string; ref?: string; path?: string }
  artifact?: { space?: string; id?: string; seq?: number }
  media_type?: string
  [key: string]: unknown
}

/** LocatorFields keeps exactly one locator shape populated: switching the type
 *  drops the other kinds so the document never carries two locators at once. */
export function LocatorFields({ ctx, value, onChange, labels }: {
  ctx: PanelContext
  value: LocatorValue | undefined
  onChange: (value: LocatorValue | undefined) => void
  labels: { type: string; uri: string; repo: string; artifact: string; none: string; url: string; ref: string; path: string; space: string; id: string; seq: string }
}) {
  const { Select, SelectTrigger, SelectValue, SelectContent, SelectItem, FormField } = ctx.ui as Ui
  const kind = value?.type ?? ''
  const set = (patch: Partial<LocatorValue>) => onChange({ type: kind || 'inline', ...(value ?? {}), ...patch })
  return (
    <FormField label={labels.type}>
      <div className="flex flex-col gap-2" data-locator="">
        <Select
          value={kind || 'none'}
          onValueChange={(next: string) => {
            if (next === 'none') { onChange(undefined); return }
            const base: LocatorValue = { type: next }
            if (next === 'uri') base.uri = value?.uri ?? ''
            if (next === 'repo') base.repo = value?.repo ?? { url: '', ref: '', path: '' }
            if (next === 'artifact') base.artifact = value?.artifact ?? { space: '', id: '', seq: 1 }
            onChange(base)
          }}
        >
          <SelectTrigger className="h-8 text-sm" data-locator-type="">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="none">{labels.none}</SelectItem>
            {LOCATOR_TYPES.map((t) => <SelectItem key={t} value={t}>{t}</SelectItem>)}
          </SelectContent>
        </Select>
        {kind === 'uri' && (
          <TextInput ctx={ctx} label={labels.uri} value={value?.uri ?? ''} onChange={(uri) => set({ uri })} mono />
        )}
        {kind === 'repo' && (
          <div className="grid gap-2 sm:grid-cols-2">
            <TextInput ctx={ctx} label={labels.url} value={value?.repo?.url ?? ''} onChange={(url) => set({ repo: { ...(value?.repo ?? {}), url } })} mono />
            <TextInput ctx={ctx} label={labels.ref} value={value?.repo?.ref ?? ''} onChange={(ref) => set({ repo: { ...(value?.repo ?? {}), ref } })} mono />
            <TextInput ctx={ctx} label={labels.path} value={value?.repo?.path ?? ''} onChange={(path) => set({ repo: { ...(value?.repo ?? {}), path } })} mono />
          </div>
        )}
        {kind === 'artifact' && (
          <div className="grid gap-2 sm:grid-cols-3">
            <TextInput ctx={ctx} label={labels.space} value={value?.artifact?.space ?? ''} onChange={(space) => set({ artifact: { ...(value?.artifact ?? {}), space } })} mono />
            <TextInput ctx={ctx} label={labels.id} value={value?.artifact?.id ?? ''} onChange={(id) => set({ artifact: { ...(value?.artifact ?? {}), id } })} mono />
            <NumberInput ctx={ctx} label={labels.seq} value={value?.artifact?.seq} onChange={(seq) => set({ artifact: { ...(value?.artifact ?? {}), seq } })} min={1} />
          </div>
        )}
      </div>
    </FormField>
  )
}
