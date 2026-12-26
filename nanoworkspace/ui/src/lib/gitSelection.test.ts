import { describe, expect, it } from 'vitest'

import { resolveGitSelection } from './gitSelection'

describe('resolveGitSelection', () => {
  it('portal mount: reads the focused agent and the ready flag from the host', () => {
    expect(resolveGitSelection({ hostAgentId: 'a', hostSelectionReady: true })).toEqual({
      selected: 'a',
      access: 'a',
      ready: true,
    })
    expect(resolveGitSelection({ hostAgentId: 'a' })).toEqual({ selected: 'a', access: 'a', ready: true })
    expect(resolveGitSelection({ hostAgentId: 'a', hostSelectionReady: false })).toEqual({
      selected: 'a',
      access: 'a',
      ready: false,
    })
    expect(resolveGitSelection({})).toEqual({ selected: null, access: null, ready: true })
  })

  it('workbench: props win over the host, including an explicit null selection', () => {
    expect(
      resolveGitSelection({
        propSelectedAgent: 'b',
        propContainerAgentId: 'pinned',
        propSelectionReady: true,
        hostAgentId: 'a',
        hostContainerAgentId: 'old-pinned',
        hostSelectionReady: false,
      }),
    ).toEqual({ selected: 'b', access: 'pinned', ready: true })

    // No selected agent is a real state; it must not fall back to the host.
    expect(resolveGitSelection({ propSelectedAgent: null, hostAgentId: 'a' })).toEqual({
      selected: null,
      access: null,
      ready: true,
    })

    expect(resolveGitSelection({ propSelectedAgent: 'b', propSelectionReady: false })).toEqual({
      selected: 'b',
      access: 'b',
      ready: false,
    })
  })

  it('workbench: falls back to the host access id only when no container id is passed', () => {
    expect(
      resolveGitSelection({ propSelectedAgent: 'b', hostContainerAgentId: 'pinned' }),
    ).toEqual({ selected: 'b', access: 'pinned', ready: true })
  })

  it('a stale host snapshot re-installed by another panel never moves the selection back (AC-6 / DC-1)', () => {
    // The workbench renders the git panel after the file panel; the file panel's
    // re-render re-installs a host snapshot that still names the previous agent.
    // Eight switches: the declared selection must always be the new one.
    const agents = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h']
    let previous: string | null = null
    for (const current of agents) {
      const staleHost = previous // the host snapshot the file panel kept
      const picked = resolveGitSelection({
        propSelectedAgent: current,
        propContainerAgentId: 'pinned',
        propSelectionReady: true,
        hostAgentId: staleHost ?? undefined,
        hostContainerAgentId: 'pinned',
        hostSelectionReady: true,
      })
      expect(picked.selected).toBe(current)
      expect(picked.selected).not.toBe(previous)
      previous = current
    }
  })
})
