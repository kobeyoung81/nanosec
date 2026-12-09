// The channel's data layer: fetch, poll, and map the ledger onto the chat's rows.
//
// The view owns the DOM; this module owns when to ask and what the answer means.
// Keeping it out of the component is what makes the two testable without a
// browser: the poll interval, the "keep the old list on failure" rule and the
// row mapping are pure or timer-driven, not React state.

import type { AgentMessage } from '../hooks/useAgent'
import { getThread, type Thread, type ThreadMessage } from './threads'

/** How often an open channel re-reads its ledger. Short enough that a reply feels
 *  live, long enough that a room of readers is not a stream of requests. */
export const THREAD_POLL_MS = 3000

/**
 * Starts the poll. The first read happens immediately; a failure is reported and
 * the previous rows stay on screen (a channel that blinks empty on one bad read
 * is worse than a channel that is one refresh behind).
 *
 * Returns a stop function that is safe to call more than once.
 */
export function pollThread(
  threadId: string,
  handlers: { onData: (thread: Thread) => void; onError: (error: Error) => void },
  intervalMs: number = THREAD_POLL_MS,
): () => void {
  let alive = true
  const read = () => {
    getThread(threadId)
      .then((thread) => {
        if (alive) handlers.onData(thread)
      })
      .catch((error: Error) => {
        if (alive) handlers.onError(error)
      })
  }
  read()
  const timer = setInterval(read, intervalMs)
  return () => {
    alive = false
    clearInterval(timer)
  }
}

/**
 * One ledger row as the chat renderer's row. A thread message is a finished line:
 * it has no run, no tools and no streaming marker.
 */
export function toAgentMessage(message: ThreadMessage): AgentMessage {
  if (message.author_kind === 'user') {
    return { id: message.id, role: 'user', content: message.content, streaming: false }
  }
  return { id: message.id, role: 'assistant', kind: 'content', content: message.content, streaming: false }
}

/** Every ledger row as a chat row, in ledger order. */
export function toAgentMessages(messages: ThreadMessage[] | undefined): AgentMessage[] {
  return (messages ?? []).map(toAgentMessage)
}

/**
 * The name each row is signed with: the agent's own name, the platform's label
 * for a system line, or the reader's.
 */
export function authorNames(
  messages: ThreadMessage[] | undefined,
  nameOf: (id: string) => string,
  labels: { system: string; you: string },
): Map<string, string> {
  const out = new Map<string, string>()
  for (const message of messages ?? []) {
    if (message.author_kind === 'agent') {
      out.set(message.id, nameOf(message.author_id))
    } else if (message.author_kind === 'system') {
      out.set(message.id, labels.system)
    } else {
      out.set(message.id, labels.you)
    }
  }
  return out
}
