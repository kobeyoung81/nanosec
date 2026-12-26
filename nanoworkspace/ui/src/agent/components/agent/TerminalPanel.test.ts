// Terminal sessions belong to the container, so the panel addresses them
// through the pinned container access id rather than the selected agent. No DOM
// here, so the wiring is pinned against the source.

import { describe, expect, it } from 'vitest'
import terminalSource from './TerminalPanel.tsx?raw'

describe('terminal panel does not reconnect on agent switch', () => {
  it('uses the container access agent id instead of the selected agent', () => {
    expect(terminalSource).toContain('useContainerAgent')
    expect(terminalSource).not.toContain('selectedAgent: agentId')
    expect(terminalSource).not.toContain('selectedAgent')
    expect(terminalSource).toContain('const agentId = useContainerAgent()')
  })

  it('keeps the stable id in the socket, attach and view dependencies', () => {
    expect(terminalSource).toContain('agentTerminalWsUrl(agentId, token)')
    expect(terminalSource).toContain('attachTerminal(agentId, {')
    expect(terminalSource).toContain('[sessionId, agentId]')
  })

  it('header actions follow the container access id too', () => {
    const header = terminalSource.slice(terminalSource.indexOf('export function TerminalHeaderActions'))
    expect(header).toContain('useContainerAgent()')
    expect(header).not.toContain('useWorkbench()')
  })
})
