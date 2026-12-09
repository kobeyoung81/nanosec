// One round of a channel: who was asked, who answered, who chose silence, and
// who is still owing an answer.
//
// A round is "the last human message and everything after it". Three outcomes end
// a member's turn — a reply, a silence (`no_reply`), or the thread being muted —
// and only the remainder is still pending. Without the silence list a member that
// chose not to answer looks like one that is still thinking, which is how a
// channel ended up with permanent "replying" rows (27 messages, 3 spinning).

import type { Thread, ThreadMessage } from './threads'

export type RoundState = {
  /** The human message this round belongs to; null when nobody has spoken. */
  messageID: string | null
  /** Members the message was queued for. */
  total: number
  answered: string[]
  silent: string[]
  /** Members still owing an answer — the placeholders. */
  pending: string[]
  /** Members the message named that have not replied (the "已记未应答" row). */
  unanswered: string[]
}

export function roundState(thread: Thread | null): RoundState {
  const empty: RoundState = { messageID: null, total: 0, answered: [], silent: [], pending: [], unanswered: [] }
  if (!thread) return empty
  const messages = thread.messages ?? []
  if (messages.length === 0) return empty

  // The round is the last message a person wrote. Agent rows after it are the
  // answers; anything before it belongs to an earlier round.
  let last: ThreadMessage | null = null
  for (const message of messages) {
    if (message.author_kind === 'user' && (!last || message.seq > last.seq)) last = message
  }
  if (!last) return empty

  const delivered = last.delivered_to ?? []
  const silent = last.silent_by ?? []
  const answered: string[] = []
  for (const message of messages) {
    if (message.author_kind !== 'agent') continue
    if (message.seq <= last.seq) continue
    if (!answered.includes(message.author_id)) answered.push(message.author_id)
  }
  // A member that answered is not pending even if it also fell silent earlier.
  const settled = new Set([...answered, ...silent])
  const pending = delivered.filter((id) => !settled.has(id))

  return {
    messageID: last.id,
    total: delivered.length,
    answered,
    silent,
    pending,
    unanswered: last.unanswered ?? [],
  }
}

/** The progress capsule: done counts replies and silences alike. */
export function roundProgress(state: RoundState): { done: number; total: number; silent: number } {
  return {
    done: state.answered.length + state.silent.length,
    total: state.total,
    silent: state.silent.length,
  }
}

/** One member's state as the roster shows it (界面 §5 图 5-5). Silence reads as
 *  idle here: the design does not display who chose not to answer. */
export type MemberState = 'paused' | 'replying' | 'unanswered' | 'idle'

export function memberState(
  memberID: string,
  state: RoundState,
  paused: boolean,
): MemberState {
  if (paused) return 'paused'
  if (state.pending.includes(memberID)) return 'replying'
  if (state.unanswered.includes(memberID)) return 'unanswered'
  return 'idle'
}
