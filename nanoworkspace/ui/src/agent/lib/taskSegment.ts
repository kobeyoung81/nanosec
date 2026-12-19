// One task session's stored row → the chat's LoadedSegment.
//
// The chat page builds this from readAgentSession; the process drawer reads the
// same row and needs the same message ids (a segment id-derived prefix) so a
// re-read cannot rebuild the virtual list and collapse what the reader opened.
import type { AgentSessionDetail } from './api'
import { messagesFromProvider, parseProviderMessages } from './historyMessages'
import { parseSessionMeta } from './sessionMeta'
import { conversationModeOf } from './agentMode'
import type { LoadedSegment } from '../hooks/useAgent'

export function buildTaskSegment(sid: string, detail: AgentSessionDetail): LoadedSegment {
  const meta = parseSessionMeta(detail.meta)
  return {
    sessionId: sid,
    messages: messagesFromProvider(parseProviderMessages(detail.messages), `hist-${sid}`),
    previousSessionId: meta.previousSessionId ?? null,
    turnRunning: detail.turn_running ?? false,
    compacting: meta.compacting,
    mode: conversationModeOf(meta.sessionAgent ?? null),
    todos: meta.todos,
    pendingQuestion: meta.pendingQuestion,
    pendingApproval: meta.pendingApproval,
    queuedMessages: meta.queuedMessages,
  }
}
