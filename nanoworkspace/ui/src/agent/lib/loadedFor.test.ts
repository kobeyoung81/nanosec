import { describe, expect, it } from 'vitest'

import { loadedFor } from './loadedFor'

// The incident: switching tabs rendered the previous conversation's goal for a
// frame, because the poll's answer arrived under the old key but was read as the
// new conversation's.
describe('loadedFor', () => {
  it('returns the value written for this key', () => {
    expect(loadedFor({ key: 'web:a', value: 7 }, 'web:a')).toBe(7)
  })

  it('refuses a value written for another conversation', () => {
    expect(loadedFor({ key: 'web:a', value: 7 }, 'web:b')).toBeNull()
  })

  it('returns nothing before the first answer', () => {
    expect(loadedFor(null, 'web:a')).toBeNull()
  })

  it('distinguishes an empty answer from no answer', () => {
    expect(loadedFor({ key: 'web:a', value: [] as string[] }, 'web:a')).toEqual([])
  })
})
