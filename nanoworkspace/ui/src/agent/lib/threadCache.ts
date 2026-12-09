// The channels this tab has already opened.
//
// A conversation is read repeatedly (switch to an agent, come back), and a
// channel is no different: Discord and Telegram clients keep the last messages
// of a channel in memory for exactly this reason. The cache is deliberately
// small and in-process: it makes a revisit paint immediately, while the fresh
// read still runs and corrects it.
import type { Thread } from './threads'

/** How many topics stay warm. Ten is enough for the working set on one screen. */
export const THREAD_CACHE_SIZE = 10

const cache = new Map<string, Thread>()

/** rememberThread stores a snapshot, newest last (Map keeps insertion order). */
export function rememberThread(thread: Thread): void {
  if (!thread.id) {
    return
  }
  cache.delete(thread.id)
  cache.set(thread.id, thread)
  while (cache.size > THREAD_CACHE_SIZE) {
    const oldest = cache.keys().next().value
    if (!oldest) {
      break
    }
    cache.delete(oldest)
  }
}

export function cachedThread(id: string): Thread | undefined {
  return cache.get(id)
}

export function forgetThread(id: string): void {
  cache.delete(id)
}

/** resetThreadCache exists for tests; the product never clears it wholesale. */
export function resetThreadCache(): void {
  cache.clear()
}
