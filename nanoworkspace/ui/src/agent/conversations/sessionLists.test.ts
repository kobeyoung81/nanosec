import { describe, expect, it } from 'vitest'

import type { SessionSummary } from '../lib/api'
import { sameSessionList } from './sessionLists'

function row(patch: Partial<SessionSummary> = {}): SessionSummary {
  return {
    id: 'web:c1',
    agent_id: 'a1',
    account_id: 'u1',
    channel: 'web',
    chat_id: 'c1',
    status: 'active',
    title: 'chat',
    message_count: 1,
    turn_running: false,
    created_at: '2026-11-28T10:00:00Z',
    updated_at: '2026-11-28T10:00:00Z',
    awaiting_answer: false,
    queued_messages: 0,
    ...patch,
  }
}

describe('session list waiting state', () => {
  it('detects a row that starts waiting or queues more messages', () => {
    const idle = [row()]
    expect(sameSessionList(idle, [row({ awaiting_answer: true })])).toBe(false)
    expect(sameSessionList(idle, [row({ queued_messages: 2 })])).toBe(false)
    expect(sameSessionList([row({ awaiting_answer: true, queued_messages: 2 })], [row({ awaiting_answer: true, queued_messages: 2 })])).toBe(true)
  })
})
