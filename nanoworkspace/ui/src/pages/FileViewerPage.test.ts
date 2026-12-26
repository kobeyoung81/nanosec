import { describe, expect, it } from 'vitest'
import viewerSource from './FileViewerPage.tsx?raw'
import { viewerHref } from '../lib/fileViewerUrl'

// The standalone viewer is this module's page; the shell only routes to it. Its
// reload wiring has to stay in step with the shared button, and none of it is
// observable without a DOM — so the source is pinned, the way the shell pinned it
// before the page moved here with the /files/view route.

describe('preview reload in the standalone viewer', () => {
  it('mounts the shared button and passes its own counter to the loader', () => {
    expect(viewerSource).toContain('<PreviewReloadButton')
    expect(viewerSource).toContain('useFileContent(agentId, path, fileType, reloadKey, root)')
  })

  it('reads the root from the query string and passes it to the download', () => {
    expect(viewerSource).toContain("params.get('root')")
    expect(viewerSource).toContain('downloadToDisk(agentId, path, name, root)')
  })
})

describe('viewerHref root parameter', () => {
  it('keeps the agent-root address verbatim and appends root=user for the user root', () => {
    expect(viewerHref('a1', 'agents/x/f.txt', 'preview')).toBe('/files/view?agent=a1&path=agents%2Fx%2Ff.txt&mode=preview')
    expect(viewerHref('a1', 'agents/x/f.txt', 'preview', 'user')).toBe(
      '/files/view?agent=a1&path=agents%2Fx%2Ff.txt&mode=preview&root=user',
    )
  })
})
