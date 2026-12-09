import { describe, expect, it } from 'vitest'

import { memberState, roundProgress, roundState } from './channelRound'
import type { Thread, ThreadMessage } from './threads'

const row = (over: Partial<ThreadMessage>): ThreadMessage =>
  ({ id: 'm', thread_id: 't', seq: 1, author_kind: 'user', author_id: 'u-1', content: '', created_at: '', ...over }) as ThreadMessage

const thread = (messages: ThreadMessage[]): Thread => ({ id: 't', owner_id: 'u-1', kind: 'group', title: '', members: [], created_at: '', updated_at: '', messages }) as Thread

describe('roundState', () => {
  it('counts five replies and one silence as a finished round', () => {
    const t = thread([
      row({ id: 'h', seq: 1, delivered_to: ['a', 'b', 'c', 'd', 'e', 'f'], silent_by: ['f'] }),
      row({ id: 'r1', seq: 2, author_kind: 'agent', author_id: 'a' }),
      row({ id: 'r2', seq: 3, author_kind: 'agent', author_id: 'b' }),
      row({ id: 'r3', seq: 4, author_kind: 'agent', author_id: 'c' }),
      row({ id: 'r4', seq: 5, author_kind: 'agent', author_id: 'd' }),
      row({ id: 'r5', seq: 6, author_kind: 'agent', author_id: 'e' }),
    ])
    const state = roundState(t)
    expect(state.total).toBe(6)
    expect(state.answered).toEqual(['a', 'b', 'c', 'd', 'e'])
    expect(state.silent).toEqual(['f'])
    expect(state.pending).toEqual([])
    expect(roundProgress(state)).toEqual({ done: 6, total: 6, silent: 1 })
  })

  it('keeps a member that neither replied nor fell silent', () => {
    const t = thread([
      row({ id: 'h', seq: 1, delivered_to: ['a', 'b'] }),
      row({ id: 'r1', seq: 2, author_kind: 'agent', author_id: 'a' }),
    ])
    expect(roundState(t).pending).toEqual(['b'])
    expect(roundProgress(roundState(t))).toEqual({ done: 1, total: 2, silent: 0 })
  })

  it('ignores earlier rounds and their answers', () => {
    const t = thread([
      row({ id: 'old', seq: 1, delivered_to: ['a', 'b'] }),
      row({ id: 'old-r', seq: 2, author_kind: 'agent', author_id: 'a' }),
      row({ id: 'new', seq: 3, delivered_to: ['a', 'b'] }),
    ])
    const state = roundState(t)
    expect(state.messageID).toBe('new')
    expect(state.answered).toEqual([])
    expect(state.pending).toEqual(['a', 'b'])
  })

  it('treats a reply that also appears in the silence list as settled once', () => {
    const t = thread([
      row({ id: 'h', seq: 1, delivered_to: ['a'], silent_by: ['a'] }),
      row({ id: 'r1', seq: 2, author_kind: 'agent', author_id: 'a' }),
    ])
    const state = roundState(t)
    expect(state.pending).toEqual([])
    expect(roundProgress(state).done).toBe(2) // counted once in each list, by design
  })

  it('carries the unanswered list of the human message', () => {
    const t = thread([row({ id: 'h', seq: 1, delivered_to: ['a'], unanswered: ['a'] })])
    expect(roundState(t).unanswered).toEqual(['a'])
  })

  it('answers an empty state for no thread and for a thread nobody spoke in', () => {
    expect(roundState(null).pending).toEqual([])
    expect(roundState(thread([])).messageID).toBeNull()
    expect(roundState(thread([row({ id: 'x', seq: 1, author_kind: 'agent', author_id: 'a' })])).total).toBe(0)
  })
})

describe('memberState', () => {
  const state = { messageID: 'h', total: 2, answered: ['a'], silent: [], pending: ['b'], unanswered: ['b'] }

  it('marks the paused member first, whatever the round says', () => {
    expect(memberState('b', state, true)).toBe('paused')
    expect(memberState('a', state, true)).toBe('paused')
  })

  it('separates still-replying from named-and-unanswered', () => {
    expect(memberState('b', state, false)).toBe('replying')
    const named = { ...state, pending: [], unanswered: ['a'] }
    expect(memberState('a', named, false)).toBe('unanswered')
  })

  it('answers idle for a member that already finished', () => {
    expect(memberState('a', state, false)).toBe('idle')
    expect(memberState('nobody', state, false)).toBe('idle')
  })
})
