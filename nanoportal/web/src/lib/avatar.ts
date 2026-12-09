// How an identity is drawn: a pick from the shipped atlas (style + two-digit
// icon) or an uploaded image the portal keeps by content hash. The shell keeps
// its own copy of these rules for the identity menu; the plugins keep theirs,
// because a plugin must not import the shell's source tree.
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

export function avatarHue(id: string): number {
  let hash = 0x811c9dc5
  for (let i = 0; i < id.length; i += 1) {
    hash ^= id.charCodeAt(i)
    hash = Math.imul(hash, 0x01000193) >>> 0
  }
  return hash % 24
}
