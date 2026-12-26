import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { setHost, type Host } from './host'
import {
  copyEntry,
  createFolder,
  deleteFile,
  downloadFile,
  fileListingPath,
  listFiles,
  renameEntry,
  uploadFile,
} from './api'

const get = vi.fn(async () => ({ agent_id: 'a1', path: '', entries: [] }))
const post = vi.fn(async () => ({ status: 'ok' }))

beforeEach(() => {
  get.mockClear()
  post.mockClear()
  setHost({
    userId: 'u1',
    token: 'tok',
    api: { bases: { workspace: '/api/v1/workspace' }, get, post },
  } as unknown as Host)
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('root query parameter', () => {
  it('spells the user root only when asked, and leaves the agent root verbatim', () => {
    expect(fileListingPath('a1', 'agents/x', 'user')).toBe('/files/a1?path=agents%2Fx&root=user')
    expect(fileListingPath('a1', 'agents/x')).toBe('/files/a1?path=agents%2Fx')
    expect(fileListingPath('a1', 'agents/x', 'agent')).toBe('/files/a1?path=agents%2Fx')
    expect(fileListingPath('a1', '', 'user')).toBe('/files/a1?root=user')
    expect(fileListingPath('a1', '')).toBe('/files/a1')
  })

  it('carries root=user on list and folder operations', async () => {
    await listFiles('a1', 'agents/x', 'user')
    expect(get).toHaveBeenCalledWith('/files/a1?path=agents%2Fx&root=user', '/api/v1/workspace')

    await createFolder('a1', 'agents/x/dir', 'user')
    expect(post).toHaveBeenLastCalledWith('/files/a1/mkdir?path=agents%2Fx%2Fdir&root=user', {}, '/api/v1/workspace')

    await renameEntry('a1', 'a.txt', 'b.txt', 'user')
    expect(post).toHaveBeenLastCalledWith('/files/a1/rename?path=a.txt&to=b.txt&root=user', {}, '/api/v1/workspace')

    await copyEntry('a1', 'a.txt', 'b.txt', 'user')
    expect(post).toHaveBeenLastCalledWith('/files/a1/copy?path=a.txt&to=b.txt&root=user', {}, '/api/v1/workspace')
  })

  it('adds no root parameter when the default agent root is used', async () => {
    await createFolder('a1', 'dir')
    expect(post).toHaveBeenLastCalledWith('/files/a1/mkdir?path=dir', {}, '/api/v1/workspace')
    await renameEntry('a1', 'a.txt', 'b.txt')
    expect(post).toHaveBeenLastCalledWith('/files/a1/rename?path=a.txt&to=b.txt', {}, '/api/v1/workspace')
    await copyEntry('a1', 'a.txt', 'b.txt')
    expect(post).toHaveBeenLastCalledWith('/files/a1/copy?path=a.txt&to=b.txt', {}, '/api/v1/workspace')
  })

  it('carries root=user on content calls and keeps the Authorization header', async () => {
    const fetchMock = vi.fn(async () => ({
      ok: true,
      status: 200,
      blob: async () => new Blob(['x']),
    }))
    vi.stubGlobal('fetch', fetchMock)

    await downloadFile('a1', 'agents/x/f.txt', 'user')
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/v1/workspace/files/a1/content?path=agents%2Fx%2Ff.txt&root=user')
    expect((init.headers as Record<string, string>).Authorization).toBe('Bearer tok')

    await uploadFile('a1', 'agents/x/f.txt', new Blob(['x']), 'user')
    const [putUrl] = fetchMock.mock.calls[1] as unknown as [string, RequestInit]
    expect(putUrl).toBe('/api/v1/workspace/files/a1/content?path=agents%2Fx%2Ff.txt&root=user')

    await deleteFile('a1', 'agents/x/f.txt', 'user')
    const [delUrl] = fetchMock.mock.calls[2] as unknown as [string, RequestInit]
    expect(delUrl).toBe('/api/v1/workspace/files/a1/content?path=agents%2Fx%2Ff.txt&root=user')
  })

  it('produces the old URL verbatim when root is omitted', async () => {
    const fetchMock = vi.fn(async () => ({ ok: true, status: 200, blob: async () => new Blob(['x']) }))
    vi.stubGlobal('fetch', fetchMock)

    await downloadFile('a1', 'notes.txt')
    const [url] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/v1/workspace/files/a1/content?path=notes.txt')
  })
})
