import { describe, expect, it } from 'vitest'

import { isStoredSessionID, parseSessionMeta, storedSessionID } from './sessionMeta'

describe('storedSessionID', () => {
  it('prefers the segment id the tab was opened on', () => {
    expect(storedSessionID({ sessionId: 'web:a:v2', chatId: 'a' })).toBe('web:a:v2')
  })

  it('builds the first segment of a conversation started in this tab', () => {
    // The gateway names the chat; the first stored segment is `web:<chat>`.
    expect(storedSessionID({ sessionId: null, chatId: 'fa010c9a' })).toBe('web:fa010c9a')
  })

  it('has nothing to read before the first turn', () => {
    expect(storedSessionID({ sessionId: null, chatId: null })).toBeNull()
  })

  it('only produces an id the server would recognise', () => {
    expect(isStoredSessionID(storedSessionID({ sessionId: null, chatId: 'c1' }) ?? '')).toBe(true)
    expect(isStoredSessionID('conv-1-abc')).toBe(false)
  })
})

describe('parseSessionMeta queued messages', () => {
  it('counts the _question_queue array and keeps a bad value at zero', () => {
    const meta = JSON.stringify({
      _pending_question: JSON.stringify({ id: 'q1', questions: [{ question: 'which?' }] }),
      _question_queue: JSON.stringify([{ content: 'a' }, { content: 'b' }]),
    })
    const parsed = parseSessionMeta(meta)
    expect(parsed.pendingQuestion?.id).toBe('q1')
    expect(parsed.queuedMessages).toBe(2)
    expect(parseSessionMeta(JSON.stringify({ _question_queue: 'not json' })).queuedMessages).toBe(0)
    expect(parseSessionMeta(undefined).queuedMessages).toBe(0)
  })
})
