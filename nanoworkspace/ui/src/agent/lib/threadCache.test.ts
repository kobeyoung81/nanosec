import { beforeEach, describe, expect, it } from 'vitest'

import { THREAD_CACHE_SIZE, cachedThread, rememberThread, resetThreadCache } from './threadCache'
import type { Thread } from './threads'

const thread = (id: string): Thread => ({
  id,
  owner_id: 'u1',
  kind: 'group',
  title: id,
  members: [],
  created_at: '2026-12-07T00:00:00Z',
  updated_at: '2026-12-07T00:00:00Z',
})

describe('threadCache', () => {
  beforeEach(() => resetThreadCache())

  it('returns what was remembered', () => {
    rememberThread(thread('t1'))
    expect(cachedThread('t1')?.title).toBe('t1')
  })

  it('evicts the least recently used beyond the cap', () => {
    for (let i = 0; i < THREAD_CACHE_SIZE + 1; i += 1) {
      rememberThread(thread(`t${i}`))
    }
    expect(cachedThread('t0')).toBeUndefined()
    expect(cachedThread(`t${THREAD_CACHE_SIZE}`)).toBeDefined()
  })

  it('re-remembering refreshes the position', () => {
    for (let i = 0; i < THREAD_CACHE_SIZE; i += 1) {
      rememberThread(thread(`t${i}`))
    }
    rememberThread(thread('t0'))
    rememberThread(thread('new'))
    expect(cachedThread('t0')).toBeDefined()
    expect(cachedThread('t1')).toBeUndefined()
  })
})
