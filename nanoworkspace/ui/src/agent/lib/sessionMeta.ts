// Session metadata: the `meta` JSON blob and the meta-only read.
//
// The sidebar's turn-end reconciliation only needs the small, mutable part of a
// session — todos, a pending question/approval, whether a turn is running — not
// the transcript. `?meta=1` answers without the messages blob (the server never
// reads it), which is what keeps a finished turn from replacing the whole
// message array and resetting the transcript's measured rows and scroll
// position.

import { readAgentSessionMeta } from './api'
import type { PendingApproval, PendingQuestion, TodoItem } from '../hooks/useAgent'

export type SessionMetaSnapshot = {
  todos?: TodoItem[]
  pendingQuestion: PendingQuestion | null
  pendingApproval: PendingApproval | null
  /** Messages held behind the pending question (`_question_queue` length). */
  queuedMessages: number
  turnRunning: boolean
  /** A compaction is in flight (see `_compacting`): the transcript's own divider
   * is only written to the row when the summary is in, so a reload mid-command
   * needs this to show it again. */
  compacting: boolean
  /** The segment a compaction archived before this one, when the agent linked it. */
  previousSessionId?: string
  /** The session agent the last turn ran (`_session_agent`): the conversation's
   * own build/plan answer, carried across a compaction handoff and dropped by
   * /new (see lib/agentMode). */
  sessionAgent?: string
  /** The plan this conversation last wrote (`last_plan_path`). Empty when none. */
  planPath?: string
  /** The plan `plan_execute` closed. plan_execute clears planPath as it runs, so
   * equality means the plan is already used. */
  planExecuted?: string
}

/** hasUnusedPlan reports whether the conversation has a plan no goal consumed. */
export function hasUnusedPlan(meta: Pick<SessionMetaSnapshot, 'planPath' | 'planExecuted'>): boolean {
  return !!meta.planPath && meta.planPath !== meta.planExecuted
}

/** Parses the `meta` blob; each field is ignored when it is malformed. */
export function parseSessionMeta(meta?: string): Omit<SessionMetaSnapshot, 'turnRunning'> {
  const parsed: Omit<SessionMetaSnapshot, 'turnRunning'> = {
    todos: undefined,
    pendingQuestion: null,
    pendingApproval: null,
    queuedMessages: 0,
    compacting: false,
    previousSessionId: undefined,
  }
  if (!meta) {
    return parsed
  }
  let fields: Record<string, string>
  try {
    fields = JSON.parse(meta) as Record<string, string>
  } catch {
    return parsed
  }
  parsed.compacting = fields._compacting === 'true'
  if (fields._session_agent) {
    parsed.sessionAgent = fields._session_agent
  }
  if (fields.handoff_from) {
    parsed.previousSessionId = fields.handoff_from
  }
  if (fields.last_plan_path) {
    parsed.planPath = fields.last_plan_path
  }
  if (fields.plan_executed) {
    parsed.planExecuted = fields.plan_executed
  }
  if (fields.todos) {
    try {
      parsed.todos = JSON.parse(fields.todos) as TodoItem[]
    } catch {
      // ignore malformed todos
    }
  }
  if (fields._pending_question) {
    try {
      parsed.pendingQuestion = JSON.parse(fields._pending_question) as PendingQuestion
    } catch {
      // ignore malformed question
    }
  }
  if (fields._pending_approval) {
    try {
      parsed.pendingApproval = JSON.parse(fields._pending_approval) as PendingApproval
    } catch {
      // ignore malformed approval
    }
  }
  if (fields._question_queue) {
    try {
      const queue = JSON.parse(fields._question_queue) as unknown
      if (Array.isArray(queue)) {
        parsed.queuedMessages = queue.length
      }
    } catch {
      // ignore malformed queue
    }
  }
  return parsed
}

/** Reads just the metadata of one session. */
/** isStoredSessionID reports whether the id names a segment the server knows. */
export function isStoredSessionID(id: string): boolean {
  // A fresh tab carries a local placeholder (`conv-1-…`); only `<channel>:<chat>`
  // segments (optionally `:vN`) exist on the server.
  return id.includes(':')
}

/** storedSessionID is the id the server knows for a conversation tab.
 *
 * A tab that has been switched to a stored conversation carries that segment's
 * id. A conversation started in this tab carries no id at all — the gateway
 * names it and the shell records only the chat — and its first segment is
 * `web:<chat>`, which is where the meta is. Reading with the tab's own id (the
 * local `conv-…` handle) answered 404 and silently hid the plan card.
 */
export function storedSessionID(conv: {
  sessionId?: string | null
  chatId?: string | null
}): string | null {
  if (conv.sessionId) return conv.sessionId
  if (conv.chatId) return `web:${conv.chatId}`
  return null
}

export async function loadSessionMeta(sessionId: string): Promise<SessionMetaSnapshot> {
  if (!isStoredSessionID(sessionId)) {
    // Asking the server about a local placeholder would 404 on every new tab.
    return { pendingQuestion: null, pendingApproval: null, queuedMessages: 0, turnRunning: false, compacting: false }
  }
  const detail = await readAgentSessionMeta(sessionId)
  return { ...parseSessionMeta(detail.meta), turnRunning: detail.turn_running ?? false }
}
