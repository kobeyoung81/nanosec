// Pure helpers for the task panel's split width.
//
// The list column can be dragged. Everything numeric lives here so the component
// only binds events: the default width, the lower bound, the keyboard step and
// what a stored value means. Storage is read and written here too, so a private
// window (localStorage throws) degrades to the default width instead of an error
// boundary.

export const SPLIT_STORAGE_KEY = 'nanobusiness.tasksPanel.split'
export const DEFAULT_SPLIT = 280
export const MIN_SPLIT = 220
export const KEY_STEP = 16
// The widest panel is about 3200px, so half of it is 1600. A bigger stored value
// can only come from another key or a hand edit; treat it as junk.
export const MAX_STORED_SPLIT = 1600

/** maxSplit keeps at least the right column's half of the container. */
export function maxSplit(containerWidth: number): number {
  return containerWidth > 0 ? Math.max(MIN_SPLIT, Math.floor(containerWidth / 2)) : MIN_SPLIT
}

export function clampSplitWidth(width: number, containerWidth: number): number {
  const max = maxSplit(containerWidth)
  if (!Number.isFinite(width)) return Math.min(max, DEFAULT_SPLIT)
  return Math.min(max, Math.max(MIN_SPLIT, Math.round(width)))
}

export function splitFromDrag(startWidth: number, startX: number, currentX: number, containerWidth: number): number {
  return clampSplitWidth(startWidth + (currentX - startX), containerWidth)
}

/** splitFromKey returns the current width unchanged for any other key, so focus
 *  and Tab order keep working. */
export function splitFromKey(current: number, key: string, containerWidth: number): number {
  if (key === 'ArrowLeft') return clampSplitWidth(current - KEY_STEP, containerWidth)
  if (key === 'ArrowRight') return clampSplitWidth(current + KEY_STEP, containerWidth)
  if (key === 'Home') return clampSplitWidth(MIN_SPLIT, containerWidth)
  if (key === 'End') return clampSplitWidth(maxSplit(containerWidth), containerWidth)
  return current
}

export function parseSplitWidth(raw: string | null): number {
  if (raw == null || raw.trim() === '') return DEFAULT_SPLIT
  const n = Number(raw)
  if (!Number.isFinite(n)) return DEFAULT_SPLIT
  if (n < MIN_SPLIT) return MIN_SPLIT
  if (n > MAX_STORED_SPLIT) return DEFAULT_SPLIT
  return Math.round(n)
}

function defaultStorage(): Storage | undefined {
  return typeof window === 'undefined' ? undefined : window.localStorage
}

export function readSplitWidth(storage: Pick<Storage, 'getItem'> | undefined = defaultStorage()): number {
  if (!storage) return DEFAULT_SPLIT
  try {
    return parseSplitWidth(storage.getItem(SPLIT_STORAGE_KEY))
  } catch {
    return DEFAULT_SPLIT
  }
}

export function writeSplitWidth(width: number, storage: Pick<Storage, 'setItem'> | undefined = defaultStorage()): void {
  if (!storage) return
  try {
    storage.setItem(SPLIT_STORAGE_KEY, String(width))
  } catch {
    // Private mode or a full quota: the width still applies in memory.
  }
}
