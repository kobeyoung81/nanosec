// The route query, as a context the plugin's own tree can subscribe to.
//
// The page lives in another React tree: the shell hands the query over as a prop
// and this module keeps it in a module-level host. Reading that host during render
// works once, but nothing schedules a re-render when it changes — the channel
// panel stayed on its empty state for seconds until an unrelated poll re-rendered
// the tree (CPU idle the whole time). A context turns the change into a render,
// like any other state.
import { createContext, useContext } from 'react'

import { getHost } from '../host'

export const HostQueryContext = createContext<Record<string, string> | null>(null)

/** useHostQuery returns the current route query, preferring the provided value. */
export function useHostQuery(): Record<string, string> {
  const provided = useContext(HostQueryContext)
  if (provided) {
    return provided
  }
  return getHost().query ?? {}
}
