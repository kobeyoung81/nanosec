import { describe, expect, it } from 'vitest'

import { bindingOptions } from './bindingOptions'

const agents = [
  { id: 'a2', name: 'NanoSec' },
  { id: 'a1', name: 'Archivist' },
]

describe('bindingOptions', () => {
  it('offers agents and the operator for an agent role, sorted by name', () => {
    const values = bindingOptions('agent', agents, 'u1')
    expect(values.map((c) => c.value)).toEqual(['', 'u:u1', 'agent:a1', 'agent:a2'])
    expect(values.filter((c) => c.agent).map((c) => c.label)).toEqual(['Archivist', 'NanoSec'])
  })

  it('offers only people for a human role', () => {
    const values = bindingOptions('human', agents, 'u1')
    expect(values.map((c) => c.value)).toEqual(['', 'u:u1'])
  })

  it('keeps the operator and unbound when the account has no agents', () => {
    expect(bindingOptions('agent', [], 'u1').map((c) => c.value)).toEqual(['', 'u:u1'])
  })

  it('disambiguates agents that share a display name', () => {
    const values = bindingOptions('agent', [
      { id: 'agent-aaaaaa', name: 'NanoSec' },
      { id: 'agent-bbbbbb', name: 'NanoSec' },
    ], 'u1')
    const labels = values.filter((c) => c.agent).map((c) => c.label)
    expect(labels).toEqual(['NanoSec · aaaaaa', 'NanoSec · bbbbbb'])
  })

  it('does not repeat an agent that is already listed', () => {
    const values = bindingOptions('agent', [{ id: 'a1', name: 'Archivist' }, { id: 'a1', name: 'Archivist' }], 'u1')
    expect(values.filter((c) => c.value === 'agent:a1')).toHaveLength(1)
  })
})
