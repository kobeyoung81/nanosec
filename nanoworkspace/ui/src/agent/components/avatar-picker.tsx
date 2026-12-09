import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { avatarSrc, type AvatarRef } from '../lib/avatar'
import { cn } from '../lib/utils'

// The catalogue is served as a static file next to the SVGs, so the picker and
// the renderer cannot disagree about which styles and icons exist.
type Catalogue = {
  styles: { id: string; label: string; label_en: string }[]
  items: Record<string, { id: string; name: string; role: string }[]>
}

let catalogue: Promise<Catalogue> | null = null
function loadCatalogue(): Promise<Catalogue> {
  catalogue ??= fetch('/avatars/index.json', { credentials: 'omit' }).then((r) => {
    if (!r.ok) throw new Error(`avatar catalogue ${r.status}`)
    return r.json() as Promise<Catalogue>
  })
  return catalogue
}

export function AvatarPicker({
  value,
  onChange,
  onUpload,
  size = 'md',
}: {
  value: AvatarRef | null
  onChange: (next: AvatarRef | null) => void
  /** Present only when the identity already exists (a new agent has no id yet). */
  onUpload?: (file: File) => Promise<void>
  size?: 'sm' | 'md'
}) {
  const { i18n } = useTranslation()
  const zh = i18n.language.startsWith('zh')
  const [data, setData] = useState<Catalogue | null>(null)
  const [style, setStyle] = useState(value?.kind === 'atlas' ? (value.style ?? 'crest') : 'crest')

  useEffect(() => {
    let alive = true
    loadCatalogue()
      .then((c) => alive && setData(c))
      .catch(() => alive && setData(null))
    return () => {
      alive = false
    }
  }, [])

  const current = avatarSrc(value)
  const items = data?.items[style] ?? []
  const cell = size === 'sm' ? 'size-8' : 'size-9'

  return (
    <div data-avatar-picker="" className="flex flex-col gap-2">
      <div className="flex items-center gap-2">
        {current ? (
          <img src={current} alt="" className={cn('rounded-full object-cover', cell)} />
        ) : (
          <span className={cn('flex items-center justify-center rounded-full bg-[var(--c-surface-2)] text-xs text-[var(--c-text-2)]', cell)}>·</span>
        )}
        <button type="button" className="text-xs text-[var(--c-text-2)] underline" onClick={() => onChange(null)}>
          {zh ? '跟随默认' : 'Use default'}
        </button>
        {onUpload ? (
          <label className="cursor-pointer rounded border border-[var(--c-border)] px-2 py-0.5 text-[11px] text-[var(--c-text-2)]">
            {zh ? '上传图片' : 'Upload'}
            <input
              type="file"
              data-agent-avatar-upload=""
              className="hidden"
              accept="image/png,image/jpeg,image/webp"
              onChange={(event) => {
                const file = event.target.files?.[0]
                event.target.value = ''
                if (file) void onUpload(file)
              }}
            />
          </label>
        ) : null}
      </div>
      <div className="flex flex-wrap gap-1">
        {(data?.styles ?? []).map((s) => (
          <button
            key={s.id}
            type="button"
            data-avatar-style={s.id}
            onClick={() => setStyle(s.id)}
            className={cn(
              'rounded border px-2 py-0.5 text-[11px]',
              s.id === style ? 'border-[var(--c-accent)] text-[var(--c-text)]' : 'border-[var(--c-border)] text-[var(--c-text-2)]',
            )}
          >
            {zh ? s.label : s.label_en}
          </button>
        ))}
      </div>
      <div data-avatar-grid="" className="grid max-h-44 grid-cols-9 gap-1 overflow-y-auto">
        {items.map((icon) => {
          const picked = value?.kind === 'atlas' && value.style === style && value.icon === icon.id
          return (
            <button
              key={icon.id}
              type="button"
              data-avatar-icon={`${style}/${icon.id}`}
              title={`${icon.name} · ${icon.role}`}
              onClick={() => onChange({ kind: 'atlas', style, icon: icon.id })}
              className={cn(
                'rounded-full ring-offset-1',
                picked ? 'ring-2 ring-[var(--c-accent)]' : 'hover:ring-1 hover:ring-[var(--c-border)]',
              )}
            >
              <img src={`/avatars/${style}/${icon.id}.svg`} alt="" className="size-8 rounded-full object-cover" />
            </button>
          )
        })}
      </div>
    </div>
  )
}
