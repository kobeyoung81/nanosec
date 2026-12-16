import { describe, expect, it } from 'vitest'

import { buildTaskSegment } from './taskSegment'
import { groupMessages } from '../components/chat/MessageList'
import type { AgentSessionDetail } from './api'

const detail = (over: Partial<AgentSessionDetail>): AgentSessionDetail => ({
  session_id: 'bu:wf_1:wf_1:design',
  agent_id: 'architect-1',
  account_id: 'user-1',
  channel: 'bu',
  chat_id: 'wf_1:wf_1:design',
  status: 'active',
  messages: '[]',
  summary: '',
  created_at: '',
  updated_at: '',
  ...over,
})

const messages = JSON.stringify([
  { role: 'user', content: 'do it' },
  { role: 'thought', content: 'first', thought_elapsed_ms: 1500 },
  { role: 'assistant', tool_calls: [{ id: 'c1', name: 'read', arguments: '{"path":"a"}' }] },
  { role: 'tool', tool_call_id: 'c1', content: 'body' },
  { role: 'assistant', content: 'done' },
])

describe('buildTaskSegment', () => {
  it('derives stable ids from the segment id', () => {
    const seg = buildTaskSegment('bu:wf_1:wf_1:design', detail({ messages }))
    const again = buildTaskSegment('bu:wf_1:wf_1:design', detail({ messages }))
    expect(seg.messages.map((m) => m.id)).toEqual(again.messages.map((m) => m.id))
    expect(seg.messages[0].id).toBe('hist-bu:wf_1:wf_1:design-0')
  })

  it('folds the run of thought and tool calls into one group', () => {
    const seg = buildTaskSegment('bu:wf_1:wf_1:design', detail({ messages }))
    const groups = groupMessages(seg.messages.filter((m) => !(m.role === 'assistant' && m.kind === 'content' && !m.content.trim())))
    expect(groups.map((g) => (g.run ? `run(${g.run.length})` : g.message?.role))).toEqual(['user', 'run(2)', 'assistant'])
  })
})
