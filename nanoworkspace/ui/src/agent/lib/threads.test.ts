import { describe, expect, it } from 'vitest'

import { isAgentDM, type ThreadMember } from './threads'

const agent = (id: string): ThreadMember => ({ kind: 'agent', id, name: id })
const person = (id: string): ThreadMember => ({ kind: 'user', id, name: id })

// The sidebar folds a conversation into the DM group only when the conversation
// itself says so: a private channel is an agent-to-agent DM when its roster is
// exactly two agents. A private channel with a person in it is still a channel.
describe('isAgentDM', () => {
  it('accepts a private channel between exactly two agents', () => {
    expect(isAgentDM('private', [agent('a'), agent('b')])).toBe(true)
  })

  it('rejects a private channel that has a person among its members', () => {
    expect(isAgentDM('private', [agent('a'), person('u')])).toBe(false)
  })

  it('rejects a private channel with more than two members', () => {
    expect(isAgentDM('private', [agent('a'), agent('b'), agent('c'), agent('d'), agent('e')])).toBe(false)
  })

  it('rejects a group even when exactly two agents are in it', () => {
    expect(isAgentDM('group', [agent('a'), agent('b')])).toBe(false)
  })

  it('rejects a private channel with no members', () => {
    expect(isAgentDM('private', [])).toBe(false)
  })
})
