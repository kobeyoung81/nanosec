// The workbench's unit choice, remembered per user in local storage.
//
// A panel has no server-side settings, so the last unit is a browser fact. It
// is keyed by user id because one browser can be used by two accounts, and a
// stored unit that is gone (account switched, unit removed) falls back to the
// first entry instead of showing an empty panel (FR-18, AC-36).

import type { ApiUnit } from './todoApi'

export type UnitKey = { org: string; bu: string }
type StorageLike = Pick<Storage, 'getItem' | 'setItem'>

export function unitStorageKey(userId: string): string {
  return `nanobusiness.workbench.unit.${userId}`
}

export function readSelectedUnit(storage: StorageLike | undefined, userId: string): UnitKey | undefined {
  if (!storage || !userId) return undefined
  try {
    const raw = storage.getItem(unitStorageKey(userId))
    if (!raw) return undefined
    const parsed = JSON.parse(raw) as Partial<UnitKey>
    if (typeof parsed?.org !== 'string' || typeof parsed?.bu !== 'string') return undefined
    if (!parsed.org || !parsed.bu) return undefined
    return { org: parsed.org, bu: parsed.bu }
  } catch {
    // Private mode, a quota error or a hand-edited value: the panel still works.
    return undefined
  }
}

export function writeSelectedUnit(storage: StorageLike | undefined, userId: string, unit: UnitKey): void {
  if (!storage || !userId) return
  try {
    storage.setItem(unitStorageKey(userId), JSON.stringify({ org: unit.org, bu: unit.bu }))
  } catch {
    // Losing the memory is not a failure of the screen.
  }
}

/** resolveUnit keeps a stored choice while it is still offered, and otherwise
 *  falls back to the first unit the picker returned. */
export function resolveUnit(units: ApiUnit[], stored?: UnitKey): ApiUnit | undefined {
  if (units.length === 0) return undefined
  if (stored) {
    const found = units.find((u) => u.org_id === stored.org && u.bu_id === stored.bu)
    if (found) return found
  }
  return units[0]
}
