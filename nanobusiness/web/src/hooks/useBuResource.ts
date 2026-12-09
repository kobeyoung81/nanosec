// A panel's one read: the data, the loading flag, and the error the service
// named. Every face uses the same three states so a slow collection and a broken
// route never look alike (an empty table would say both were empty).

import { useCallback, useEffect, useState } from 'react'

export type BuResource<T> = {
  data: T | null
  error: string | null
  loading: boolean
  reload: () => void
}

export function useBuResource<T>(load: () => Promise<T>, deps: unknown[]): BuResource<T> {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [tick, setTick] = useState(0)

  // The loader is rebuilt every render by the caller, so the effect keys off the
  // caller's deps plus the reload counter rather than the function identity.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const run = useCallback(load, deps)

  useEffect(() => {
    let live = true
    setLoading(true)
    run()
      .then((next) => {
        if (!live) return
        setData(next)
        setError(null)
      })
      .catch((err: unknown) => {
        if (!live) return
        setData(null)
        setError(err instanceof Error ? err.message : String(err))
      })
      .finally(() => {
        if (live) setLoading(false)
      })
    return () => {
      live = false
    }
  }, [run, tick])

  const reload = useCallback(() => setTick((n) => n + 1), [])
  return { data, error, loading, reload }
}
