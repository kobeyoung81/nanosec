// The workspace package has no DOM in its test run, so the user-scoped file
// browser's wiring is pinned against the source: the pure rules are covered in
// lib/userFilePath.test.ts and api.test.ts, this file proves the component
// actually calls them and passes the root through.

import { describe, expect, it } from 'vitest'
import filePanelSource from './FilePanel.tsx?raw'
import dialogSource from './FileDialog.tsx?raw'
import useFileContentSource from '../hooks/useFileContent.ts?raw'
import agentPageSource from '../agent/pages/AgentPage.tsx?raw'

function count(haystack: string, needle: string): number {
  return haystack.split(needle).length - 1
}

describe('user-scoped file browser wiring', () => {
  it('resolves through the shared pure rules and keeps per-agent memory to the agent scope', () => {
    expect(filePanelSource).toContain('resolveUserBrowsePath')
    expect(filePanelSource).toContain('browseResolutionKind')
    expect(filePanelSource).toContain('isProtectedEntry')
    expect(filePanelSource).toContain("readUserPath('fileBrowser')")
    expect(filePanelSource).toContain("writeUserPath('fileBrowser'")
    expect(count(filePanelSource, "readAgentPath('fileBrowser'")).toBe(1)
    expect(filePanelSource).toContain('selectionReady')
    expect(agentPageSource).toContain('selectionGate(')
    expect(agentPageSource).toContain('scope="user"')
    expect(agentPageSource).toContain('selectedAgentId={selectedAgent}')
    expect(agentPageSource).toContain('selectionReady={ready}')
  })

  it('keeps the agent-home shortcut in the shrink-0 group next to the full-page button', () => {
    expect(filePanelSource).toContain("label={t('files.agentHome')}")
    expect(filePanelSource).toContain("tooltip={t('files.agentHomeHint')}")
    expect(filePanelSource).toContain('disabled={!agentHomePath}')
    expect(filePanelSource).toContain('onClick={() => agentHomePath && navigateTo(agentHomePath)}')
    expect(filePanelSource).toContain('ml-auto flex shrink-0 items-center gap-0.5')
    const shortcut = filePanelSource.indexOf("label={t('files.agentHome')}")
    const fullPage = filePanelSource.indexOf("label={t('files.openFullPage')}")
    expect(shortcut).toBeGreaterThan(-1)
    expect(fullPage).toBeGreaterThan(shortcut)
  })

  it('shows the user home root in the breadcrumbs', () => {
    expect(filePanelSource).toContain("t('files.userHome')")
    expect(filePanelSource).toContain("onClick={() => navigateTo('')}")
  })

  it('stores the viewer path at open time instead of joining the current directory', () => {
    expect(filePanelSource).toContain('setViewer({ path: joinPath(dir, entry.name), name: entry.name })')
    expect(filePanelSource).toContain('path={viewer.path}')
    expect(filePanelSource).not.toContain('viewerPath')
  })

  it('passes the root on every file call', () => {
    expect(filePanelSource).toContain("const fileRoot: FileRoot = scope === 'user' ? 'user' : 'agent'")
    expect(filePanelSource).toContain("fileListingPath(agentId, path, 'user')")
    expect(filePanelSource).toContain("listFiles(agentId, candidate, 'user')")
    expect(filePanelSource).toContain('downloadFile(agentId, joinPath(dir, entry.name), fileRoot)')
    expect(filePanelSource).toContain('deleteFile(agentId, joinPath(dir, deleteTarget.name), fileRoot)')
    expect(filePanelSource).toContain('renameEntry(agentId, joinPath(dir, renameTarget.name), joinPath(dir, next), fileRoot)')
    expect(filePanelSource).toContain('copyEntry(agentId, clipboard.path, to, fileRoot)')
    expect(filePanelSource).toContain('createFolder(agentId, joinPath(dir, trimmed), root)')
    expect(filePanelSource).toContain('uploadFile(agentId, joinPath(target, filename), file, root)')
    expect(filePanelSource).toContain('root={fileRoot}')
    expect(count(filePanelSource, 'fileRoot')).toBeGreaterThanOrEqual(8)
    expect(count(filePanelSource, "isProtectedEntry(scope, path ?? '', selected)")).toBeGreaterThanOrEqual(6)
  })

  it('recomputes the agent-home shortcut target on both the initial and the switch branch', () => {
    // AC-13 / B-1: memory winning the path (or the same home) must not leave the
    // shortcut disabled — the target is assigned in both branches, not only when
    // the path itself moved.
    expect(filePanelSource).toContain('setAgentHomePath(defaultPath)')
    expect(filePanelSource).toContain('setAgentHomePath(home)')
    expect(count(filePanelSource, 'setAgentHomePath(')).toBeGreaterThanOrEqual(3)
  })

  it('threads the root through the dialog and the content hook', () => {
    expect(dialogSource).toContain('root?: FileRoot')
    expect(dialogSource).toContain('useFileContent(agentId, path, fileType, reloadKey, root)')
    expect(dialogSource).toContain('uploadFile(agentId, path, new Blob([text], { type: \'text/plain\' }), root)')
    expect(useFileContentSource).toContain('downloadFile(agentId, path, root)')
    expect(useFileContentSource).toContain("[agentId, path, kind ?? '', reloadKey, root]")
  })
})
