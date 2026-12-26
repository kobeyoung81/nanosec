// Source-level assertions for the git browser's user-scoped browsing path: the
// panel and its files tab moved from per-agent memory to one remembered path
// per user, and the data calls keep a stable container access id.

import { describe, expect, it } from 'vitest'
import panelSource from './GitBrowserPanel.tsx?raw'
import filesTabSource from './GitFilesTab.tsx?raw'
import agentPageSource from '../../agent/pages/AgentPage.tsx?raw'

describe('git browser follows the user, not the selected agent', () => {
  it('uses user-scoped memory and the shared resolution rules', () => {
    expect(panelSource).not.toContain('readAgentPath')
    expect(panelSource).not.toContain('writeAgentPath')
    expect(panelSource).not.toContain('resolveGitBrowsingPath')
    expect(panelSource).toContain("readUserPath('gitBrowser')")
    expect(panelSource).toContain("writeUserPath('gitBrowser'")
    expect(panelSource).toContain('resolveUserBrowsePath')
    expect(panelSource).toContain('browseResolutionKind')
  })

  it('takes the selection from workbench props, with the host only as the portal fallback', () => {
    expect(panelSource).toContain('resolveGitSelection')
    expect(panelSource).toContain('selectedAgent?: string | null')
    expect(panelSource).toContain('containerAgentId?: string')
    expect(panelSource).toContain('selectionReady?: boolean')
    expect(panelSource).toContain('propSelectedAgent: selectedAgent,')
    expect(panelSource).toContain('propContainerAgentId: containerAgentId,')
    expect(panelSource).toContain('propSelectionReady: selectionReady,')
    expect(panelSource).toContain('hostAgentId: host.agentId')
    expect(agentPageSource).toContain('<GitBrowserPanel')
    expect(agentPageSource).toContain(
      '<GitBrowserPanel\n      selectedAgent={selectedAgent}\n      containerAgentId={containerAgentId ?? undefined}\n      selectionReady={ready}\n    />',
    )
    expect(agentPageSource).toContain('containerAgentId={containerAgentId ?? undefined}')
    expect(agentPageSource).toContain('selectionReady={ready}')
  })

  it('never writes the workbench selection into the host singleton (AC-6 / DC-1)', () => {
    // Another panel's render re-installs its host snapshot; nothing in the
    // workbench may depend on selection state stored in that singleton.
    expect(agentPageSource).not.toContain('setHost(')
    expect(panelSource).not.toContain('setHost(')
  })

  it('separates the selected agent (git facts, favourites) from the access id (data)', () => {
    expect(filesTabSource).toContain('targetAgentId')
    expect(filesTabSource).toContain('fetchGitInfo(targetAgentId)')
    expect(filesTabSource).toContain('fetchShortcuts(targetAgentId)')
    expect(filesTabSource).toContain('fetchRepos(agentId, path)')
    expect(panelSource).toContain('targetAgentId={selected ?? access}')
  })

  it('AgentPage resolves the git panel with the same gate as the file panel', () => {
    expect(agentPageSource).toContain('selectionGate(selectedAgent, agents.length, loading, !!agentsError)')
  })
})
