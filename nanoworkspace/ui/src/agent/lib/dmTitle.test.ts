import { describe, expect, it } from 'vitest'

import { agentDMTitle, isAgentDM } from './threads'

// An agent-to-agent direct message is a private channel with exactly two agents
// and no person. The owner owns it but is not one of its members, which is what
// distinguishes it from a two-person channel the owner is in.
describe('isAgentDM', () => {
  it('accepts a private channel between two agents', () => {
    expect(
      isAgentDM('private', [
        { kind: 'agent', id: 'a' },
        { kind: 'agent', id: 'b' },
      ]),
    ).toBe(true)
  })

  it('refuses a private channel with a person in it', () => {
    expect(
      isAgentDM('private', [
        { kind: 'user', id: 'u' },
        { kind: 'agent', id: 'a' },
      ]),
    ).toBe(false)
  })

  it('refuses a group channel that happens to have two agents', () => {
    expect(
      isAgentDM('group', [
        { kind: 'agent', id: 'a' },
        { kind: 'agent', id: 'b' },
      ]),
    ).toBe(false)
  })

  it('refuses one agent alone', () => {
    expect(isAgentDM('private', [{ kind: 'agent', id: 'a' }])).toBe(false)
  })
})

describe('agentDMTitle', () => {
  it('names both sides with the snapshotted display names', () => {
    expect(
      agentDMTitle([
        { kind: 'agent', id: 'a', name: '助理' },
        { kind: 'agent', id: 'b', name: '前端工程师' },
      ]),
    ).toBe('助理 ↔ 前端工程师')
  })

  it('falls back to the id when a name is missing', () => {
    expect(agentDMTitle([{ kind: 'agent', id: 'a' }, { kind: 'agent', id: 'b' }])).toBe('a ↔ b')
  })
})
