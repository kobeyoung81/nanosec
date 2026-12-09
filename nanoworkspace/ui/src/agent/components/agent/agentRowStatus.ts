// The one status line an agent row shows under its name.
//
// The dots on the right used to carry this: three unlabelled colours that a
// reader had to learn. The row now has a second line with a dot and a word, so
// the same rule lives here once and the component only renders the answer.
//
// Priority is the dots' original order: a pending question outranks a running
// turn, and unread only exists when nothing is running.

import type { Attention } from '../../conversations/attention'

export type AgentRowStatus = {
  tone: 'awaiting' | 'running' | 'unread'
  /** Tailwind background class for the dot. */
  dot: string
  /** i18n key; the text already exists for the tab dots. */
  labelKey: string
} | null

export function agentRowStatus(attention: Attention): AgentRowStatus {
  if (attention.awaiting) {
    return { tone: 'awaiting', dot: 'bg-info', labelKey: 'agent.tabs.awaiting' }
  }
  if (attention.running) {
    return { tone: 'running', dot: 'bg-warning', labelKey: 'agent.tabs.busy' }
  }
  if (attention.unread) {
    return { tone: 'unread', dot: 'bg-success', labelKey: 'agent.tabs.unread' }
  }
  return null
}
