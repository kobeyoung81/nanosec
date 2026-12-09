// Reading state that belongs to one key.
//
// A conversation pane and its controls are not re-mounted on a tab switch, but the
// conversation they speak for changes one render later. State written by a poll
// therefore carries the key it answered for, and this is the one rule for reading
// it back: a value whose key is not the current one is not a value for this pane.

export type Loaded<T> = { key: string; value: T } | null

/** loadedFor returns the value only when it was written for `key`. */
export function loadedFor<T>(loaded: Loaded<T>, key: string): T | null {
  if (!loaded) return null
  if (loaded.key !== key) return null
  return loaded.value
}
