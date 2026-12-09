import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { authorNames, pollThread, toAgentMessage, toAgentMessages } from './threadSource'
import type { Thread, ThreadMessage } from './threads'

vi.mock('./threads', () => ({
  getThread: vi.fn(),
}))

import { getThread } from './threads'

const thread = (id: string): Thread =>
  ({ id, owner_id: 'u-1', title: id, kind: 'group', members: [], created_at: '', updated_at: '' }) as Thread

const row = (over: Partial<ThreadMessage>): ThreadMessage =>
  ({
    id: 'm-1',
    thread_id: 't-1',
    seq: 1,
    author_kind: 'user',
    author_id: 'u-1',
    content: '你好',
    created_at: '',
    ...over,
  }) as ThreadMessage

describe('toAgentMessage', () => {
  it('maps a human line to the reader’s row', () => {
    expect(toAgentMessage(row({}))).toEqual({ id: 'm-1', role: 'user', content: '你好', streaming: false })
  })

  it('maps an agent line to a finished assistant row', () => {
    expect(toAgentMessage(row({ author_kind: 'agent', author_id: 'a-1', content: '收到' }))).toEqual({
      id: 'm-1',
      role: 'assistant',
      kind: 'content',
      content: '收到',
      streaming: false,
    })
  })

  it('keeps ledger order and tolerates no messages', () => {
    const rows = toAgentMessages([row({ id: 'a' }), row({ id: 'b' })])
    expect(rows.map((r) => r.id)).toEqual(['a', 'b'])
    expect(toAgentMessages(undefined)).toEqual([])
  })
})

describe('authorNames', () => {
  it('names agents, the platform and the reader separately', () => {
    const names = authorNames(
      [
        row({ id: 'm-1', author_kind: 'user' }),
        row({ id: 'm-2', author_kind: 'agent', author_id: 'a-1' }),
        row({ id: 'm-3', author_kind: 'system' }),
      ],
      (id) => (id === 'a-1' ? '助理' : id),
      { system: '系统', you: '你' },
    )
    expect(names.get('m-1')).toBe('你')
    expect(names.get('m-2')).toBe('助理')
    expect(names.get('m-3')).toBe('系统')
  })
})

describe('pollThread', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.mocked(getThread).mockReset()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('reads at once, then on the interval, and stops when asked', async () => {
    vi.mocked(getThread).mockResolvedValue(thread('t-1'))
    const onData = vi.fn()
    const onError = vi.fn()
    const stop = pollThread('t-1', { onData, onError }, 3000)

    await vi.advanceTimersByTimeAsync(0)
    expect(getThread).toHaveBeenCalledTimes(1)

    await vi.advanceTimersByTimeAsync(3000)
    expect(getThread).toHaveBeenCalledTimes(2)

    stop()
    stop() // safe to call twice
    await vi.advanceTimersByTimeAsync(9000)
    expect(getThread).toHaveBeenCalledTimes(2)
    expect(onData).toHaveBeenCalled()
    expect(onError).not.toHaveBeenCalled()
  })

  it('reports a failure and keeps polling', async () => {
    vi.mocked(getThread).mockRejectedValueOnce(new Error('502')).mockResolvedValue(thread('t-1'))
    const onData = vi.fn()
    const onError = vi.fn()
    const stop = pollThread('t-1', { onData, onError }, 3000)

    await vi.advanceTimersByTimeAsync(0)
    expect(onError).toHaveBeenCalledTimes(1)
    expect(onData).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(3000)
    expect(onData).toHaveBeenCalledTimes(1)
    stop()
  })
})
