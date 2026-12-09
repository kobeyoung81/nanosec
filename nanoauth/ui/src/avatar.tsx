import { useEffect, useState } from 'react'

// The same rules the portal and the workspace apply: an atlas pick is a style
// plus a two-digit icon, an upload is a content hash, and everything else falls
// back to the account's initial.
export type AvatarRef = {
  kind: 'atlas' | 'upload'
  style?: string
  icon?: string
  hash?: string
}

const STYLES = new Set(['neon', 'paper', 'pixel', 'crest', 'ink'])

export function avatarSrc(avatar?: AvatarRef | null): string | null {
  if (!avatar) return null
  if (avatar.kind === 'upload') {
    return /^[a-f0-9]{64}$/.test(avatar.hash ?? '') ? `/avatars/u/${avatar.hash}.png` : null
  }
  if (avatar.kind === 'atlas' && STYLES.has(avatar.style ?? '') && /^[0-9]{2}$/.test(avatar.icon ?? '')) {
    return `/avatars/${avatar.style}/${avatar.icon}.svg`
  }
  return null
}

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
  disabled,
}: {
  value: AvatarRef | null
  onChange: (next: AvatarRef | null) => void
  disabled?: boolean
}) {
  const zh = typeof navigator !== 'undefined' && navigator.language.startsWith('zh')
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
  return (
    <div data-avatar-picker="" className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        {current ? (
          <img data-account-avatar="" src={current} alt="" className="size-16 rounded-full object-cover" />
        ) : (
          <span data-account-avatar="" className="flex size-16 items-center justify-center rounded-full bg-muted text-sm text-muted-foreground">·</span>
        )}
        <button type="button" className="text-xs text-muted-foreground underline" disabled={disabled} onClick={() => onChange(null)}>
          {zh ? '跟随默认' : 'Use default'}
        </button>
      </div>
      <div className="flex flex-wrap gap-1.5">
        {(data?.styles ?? []).map((s) => (
          <button
            key={s.id}
            type="button"
            data-avatar-style={s.id}
            disabled={disabled}
            onClick={() => setStyle(s.id)}
            className={`rounded border px-2 py-0.5 text-[11px] ${
              s.id === style ? 'border-primary text-foreground' : 'border-border text-muted-foreground'
            }`}
          >
            {zh ? s.label : s.label_en}
          </button>
        ))}
      </div>
      <div data-avatar-grid="" className="grid max-h-56 grid-cols-9 gap-1.5 overflow-y-auto">
        {(data?.items[style] ?? []).map((icon) => {
          const picked = value?.kind === 'atlas' && value.style === style && value.icon === icon.id
          return (
            <button
              key={icon.id}
              type="button"
              data-avatar-icon={`${style}/${icon.id}`}
              title={`${icon.name} · ${icon.role}`}
              disabled={disabled}
              onClick={() => onChange({ kind: 'atlas', style, icon: icon.id })}
              className={`rounded-full ${picked ? 'ring-2 ring-primary' : 'hover:ring-1 hover:ring-border'}`}
            >
              <img src={`/avatars/${style}/${icon.id}.svg`} alt="" className="size-9 rounded-full object-cover" />
            </button>
          )
        })}
      </div>
    </div>
  )
}

/** The same stable colour the other surfaces use for identities without a pick. */
export function avatarHue(id: string): number {
  let hash = 0x811c9dc5
  for (let i = 0; i < id.length; i += 1) {
    hash ^= id.charCodeAt(i)
    hash = Math.imul(hash, 0x01000193) >>> 0
  }
  return hash % 24
}

/** One identity portrait: the picked image, or the initial in its stable colour. */
export function IdentityAvatar({
  avatar,
  id,
  name,
  size = 28,
  className,
}: {
  avatar?: AvatarRef | null
  id: string
  name: string
  size?: number
  className?: string
}) {
  const src = avatarSrc(avatar)
  const style = { width: size, height: size, fontSize: Math.max(9, Math.round(size * 0.42)) }
  if (src) {
    return <img src={src} alt="" aria-hidden className={`shrink-0 rounded-full object-cover ${className ?? ''}`} style={style} />
  }
  return (
    <span
      aria-hidden
      className={`flex shrink-0 items-center justify-center rounded-full font-semibold text-foreground/80 ${className ?? ''}`}
      style={{ ...style, backgroundColor: `hsl(${avatarHue(id)} 70% 86%)` }}
    >
      {name.slice(0, 1)}
    </span>
  )
}
