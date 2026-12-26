import { describe, expect, it } from 'vitest'
import source from './useContainerAgent.ts?raw'
import { pickContainerAgent } from './useContainerAgent'

const a = { id: 'a' }
const b = { id: 'b' }

describe('pickContainerAgent', () => {
  it('pins the first id and ignores later selections', () => {
    expect(pickContainerAgent(null, [a, b], 'b')).toBe('b')
    expect(pickContainerAgent('a', [a, b], 'b')).toBe('a')
  })

  it('re-pins only when the pinned agent is gone', () => {
    expect(pickContainerAgent('gone', [a, b], 'b')).toBe('b')
    expect(pickContainerAgent('gone', [a, b], null)).toBe('a')
  })

  it('has no id without agents and without a selection', () => {
    expect(pickContainerAgent(null, [], null)).toBeNull()
  })
})

describe('useContainerAgent source', () => {
  it('pins through state and an effect, not a ref written during render', () => {
    expect(source).not.toContain('useRef')
    expect(source).toContain('useState')
    expect(source).toContain('useEffect')
    expect(source).toContain('pickContainerAgent(pinned, agents, selectedAgent)')
  })
})
