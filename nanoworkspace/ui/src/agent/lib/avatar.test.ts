import { describe, expect, it } from 'vitest'
import { avatarHue, avatarSrc } from './avatar'

describe('avatarSrc', () => {
  it('builds the atlas path', () => {
    expect(avatarSrc({ kind: 'atlas', style: 'crest', icon: '07' })).toBe('/avatars/crest/07.svg')
  })
  it('builds the upload path from the hash', () => {
    const hash = 'a'.repeat(64)
    expect(avatarSrc({ kind: 'upload', hash })).toBe(`/avatars/u/${hash}.png`)
  })
  it('refuses anything the renderer cannot draw', () => {
    expect(avatarSrc(undefined)).toBeNull()
    expect(avatarSrc(null)).toBeNull()
    expect(avatarSrc({ kind: 'atlas', style: 'vaporwave', icon: '07' })).toBeNull()
    expect(avatarSrc({ kind: 'atlas', style: 'crest', icon: '7' })).toBeNull()
    expect(avatarSrc({ kind: 'upload', hash: 'short' })).toBeNull()
  })
})

describe('avatarHue', () => {
  it('is stable per id and spreads different ids', () => {
    expect(avatarHue('agent-1')).toBe(avatarHue('agent-1'))
    expect(avatarHue('agent-1')).not.toBe(avatarHue('agent-2'))
    expect(avatarHue('agent-1')).toBeGreaterThanOrEqual(0)
    expect(avatarHue('agent-1')).toBeLessThan(24)
  })
})
