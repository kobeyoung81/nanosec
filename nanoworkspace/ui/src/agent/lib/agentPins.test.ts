import { describe, expect, it } from 'vitest'

import type { Agent } from './agentApi'
import {
  channelsWithoutPinned,
  INLINE_SESSION_ROWS,
  inlineSessions,
  isPinned,
  pinKeyOf,
  pinnedAgents,
  pinnedChannels,
  togglePin,
  withoutPinned,
  type Pin,
} from './agentPins'

function agent(id: string): Agent {
  return { id, display_name: id, status: 'running', type_id: 'build' } as Agent
}
function channel(id: string) {
  return { id, title: id, members: [] as Array<{ kind: string; id: string }> }
}

const agents = [agent('a'), agent('b'), agent('c')]
const channels = [channel('t1'), channel('t2')]
const pin = (kind: 'agent' | 'channel', id: string): Pin => ({ kind, id })

// The sidebar renders each object once. Pins move an object to the top section;
// leaving it in its section as well would show the same row twice and make the
// count disagree with the number of objects.
describe('pinnedAgents / withoutPinned', () => {
  it('answers pins in pin order and drops ids the list no longer knows', () => {
    expect(pinnedAgents(agents, [pin('agent', 'c'), pin('agent', 'gone'), pin('agent', 'a')]).map((a) => a.id)).toEqual([
      'c',
      'a',
    ])
  })

  it('ignores channel pins when answering agents', () => {
    expect(pinnedAgents(agents, [pin('channel', 'a'), pin('agent', 'b')]).map((a) => a.id)).toEqual(['b'])
  })

  it('removes pinned agents from the work-items section', () => {
    expect(withoutPinned(agents, [pin('agent', 'b')]).map((a) => a.id)).toEqual(['a', 'c'])
  })

  it('leaves the list untouched when nothing is pinned', () => {
    expect(withoutPinned(agents, [])).toBe(agents)
  })

  it('never loses an agent: pinned + rest is the whole list', () => {
    const pins = [pin('agent', 'c'), pin('agent', 'a')]
    const total = [...pinnedAgents(agents, pins), ...withoutPinned(agents, pins)]
    expect(total.map((a) => a.id).sort()).toEqual(['a', 'b', 'c'])
  })
})

describe('pinnedChannels / channelsWithoutPinned', () => {
  it('answers channel pins in pin order and skips agent pins', () => {
    expect(pinnedChannels(channels, [pin('agent', 't1'), pin('channel', 't2')]).map((t) => t.id)).toEqual(['t2'])
  })

  it('removes a pinned channel from its own section', () => {
    expect(channelsWithoutPinned(channels, [pin('channel', 't1')]).map((t) => t.id)).toEqual(['t2'])
  })

  it('leaves the list untouched when nothing is pinned', () => {
    expect(channelsWithoutPinned(channels, [])).toBe(channels)
  })
})

describe('togglePin / isPinned / pinKeyOf', () => {
  it('adds, then removes, one object without touching the rest', () => {
    const first = togglePin([], 'channel', 't1')
    expect(first).toEqual([pin('channel', 't1')])
    const withAgent = togglePin(first, 'agent', 'a')
    expect(withAgent).toEqual([pin('channel', 't1'), pin('agent', 'a')])
    expect(togglePin(withAgent, 'channel', 't1')).toEqual([pin('agent', 'a')])
  })

  it('treats the same id in the two kinds as two objects', () => {
    const pins = [pin('agent', 'x')]
    expect(isPinned(pins, 'channel', 'x')).toBe(false)
    expect(togglePin(pins, 'channel', 'x')).toEqual([pin('agent', 'x'), pin('channel', 'x')])
  })

  it('keys a pin by kind and id', () => {
    expect(pinKeyOf(pin('channel', 't1'))).toBe('channel:t1')
  })
})

describe('inlineSessions', () => {
  it('shows at most the documented number of rows', () => {
    expect(inlineSessions([1, 2, 3, 4]).length).toBe(INLINE_SESSION_ROWS)
  })
})
