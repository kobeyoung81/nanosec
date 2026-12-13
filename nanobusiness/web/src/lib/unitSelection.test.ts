import { describe, expect, it } from 'vitest'
import type { ApiUnit } from './todoApi'
import { readSelectedUnit, resolveUnit, unitStorageKey, writeSelectedUnit } from './unitSelection'

function memoryStorage() {
  const map = new Map<string, string>()
  return {
    getItem: (key: string) => map.get(key) ?? null,
    setItem: (key: string, value: string) => {
      map.set(key, value)
    },
  }
}

const units: ApiUnit[] = [
  { org_id: 'u:a', bu_id: 'bu1', name: 'One', role: 'owner', home: true },
  { org_id: 'u:b', bu_id: 'bu2', name: 'Two', role: 'member', home: false },
]

describe('unit selection', () => {
  it('stores per user and isolates accounts', () => {
    const store = memoryStorage()
    writeSelectedUnit(store, 'u:a', { org: 'u:a', bu: 'bu1' })
    writeSelectedUnit(store, 'u:b', { org: 'u:b', bu: 'bu2' })
    expect(unitStorageKey('u:a')).not.toBe(unitStorageKey('u:b'))
    expect(readSelectedUnit(store, 'u:a')).toEqual({ org: 'u:a', bu: 'bu1' })
    expect(readSelectedUnit(store, 'u:b')).toEqual({ org: 'u:b', bu: 'bu2' })
    expect(readSelectedUnit(store, 'u:c')).toBeUndefined()
  })

  it('falls back to the first unit when the stored one is gone', () => {
    expect(resolveUnit(units, { org: 'u:gone', bu: 'bu9' })).toEqual(units[0])
    expect(resolveUnit(units, { org: 'u:b', bu: 'bu2' })).toEqual(units[1])
    expect(resolveUnit([], { org: 'u:a', bu: 'bu1' })).toBeUndefined()
  })

  it('survives a storage that throws', () => {
    const broken = {
      getItem: () => {
        throw new Error('denied')
      },
      setItem: () => {
        throw new Error('denied')
      },
    }
    expect(readSelectedUnit(broken, 'u:a')).toBeUndefined()
    expect(() => writeSelectedUnit(broken, 'u:a', { org: 'u:a', bu: 'bu1' })).not.toThrow()
  })

  it('ignores a hand-edited value', () => {
    const store = memoryStorage()
    store.setItem(unitStorageKey('u:a'), '{"org":"u:a"}')
    expect(readSelectedUnit(store, 'u:a')).toBeUndefined()
    store.setItem(unitStorageKey('u:a'), 'not json')
    expect(readSelectedUnit(store, 'u:a')).toBeUndefined()
  })
})
