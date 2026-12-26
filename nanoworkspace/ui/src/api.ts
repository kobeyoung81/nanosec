// The file operations, over this module's own API.
//
// The browser used to call these helpers from the shell's API module; they live
// here now and take the token and the base from the host the shell installs. The
// endpoints are this module's (`/api/v1/workspace/files/...`), so the paths below
// are relative to that base.
//
// `{agentID}` is a container access id (any agent of the user resolves the same
// container tunnel); `root` picks the path root: 'agent' is the agent home and
// shared space (the default), 'user' is the data root — the user's home.

import { getHost } from './host'

export type FileEntry = {
  name: string
  is_dir: boolean
  size?: number
  modified?: number
  runtime?: boolean
}

export type FileListing = {
  agent_id: string
  path: string
  entries: FileEntry[]
}

/** Which root the file path is relative to. */
export type FileRoot = 'agent' | 'user'

/** The workspace API base, as the shell's page context names it. */
function base(): string {
  return getHost().api.bases.workspace
}

function headers(extra?: Record<string, string>): Record<string, string> {
  return { Authorization: `Bearer ${getHost().token}`, ...extra }
}

/** fileListingPath is the directory listing URL, spelled in one place. */
export function fileListingPath(agentID: string, path: string, root: FileRoot = 'agent'): string {
  const params: string[] = []
  if (path) {
    params.push(`path=${encodeURIComponent(path)}`)
  }
  if (root === 'user') {
    params.push('root=user')
  }
  return `/files/${encodeURIComponent(agentID)}${params.length ? `?${params.join('&')}` : ''}`
}

export function listFiles(agentID: string, path: string, root: FileRoot = 'agent'): Promise<FileListing> {
  return getHost().api.get<FileListing>(fileListingPath(agentID, path, root), base())
}

async function contentResponse(agentID: string, path: string, init?: RequestInit, root: FileRoot = 'agent'): Promise<Response> {
  const query = `?path=${encodeURIComponent(path)}${root === 'user' ? '&root=user' : ''}`
  return fetch(`${base()}/files/${encodeURIComponent(agentID)}/content${query}`, {
    ...init,
    headers: headers(init?.headers as Record<string, string> | undefined),
  })
}

// errorMessage prefers the server's explanation: a size limit or a container
// that needs a restart is actionable, "download failed (502)" is not.
async function errorMessage(response: Response, action: string): Promise<Error> {
  try {
    const payload = (await response.json()) as { error?: unknown }
    if (payload && typeof payload.error === 'string' && payload.error) {
      return new Error(payload.error)
    }
  } catch {
    // Not a JSON answer: fall back to the status.
  }
  return new Error(`${action} (${response.status})`)
}

export async function downloadFile(agentID: string, path: string, root: FileRoot = 'agent'): Promise<Blob> {
  const response = await contentResponse(agentID, path, undefined, root)
  if (!response.ok) {
    throw await errorMessage(response, 'download failed')
  }
  return response.blob()
}

/** readTextFile returns null for a missing file: "never written" is a normal state. */
export async function readTextFile(agentID: string, path: string, root: FileRoot = 'agent'): Promise<string | null> {
  const response = await contentResponse(agentID, path, undefined, root)
  if (response.status === 404) {
    return null
  }
  if (!response.ok) {
    throw await errorMessage(response, 'read failed')
  }
  return response.text()
}

export async function uploadFile(agentID: string, path: string, body: Blob, root: FileRoot = 'agent'): Promise<void> {
  const response = await contentResponse(agentID, path, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/octet-stream' },
    body,
  }, root)
  if (!response.ok) {
    throw await errorMessage(response, 'upload failed')
  }
}

export async function deleteFile(agentID: string, path: string, root: FileRoot = 'agent'): Promise<void> {
  const response = await contentResponse(agentID, path, { method: 'DELETE' }, root)
  if (!response.ok) {
    throw new Error(`delete failed (${response.status})`)
  }
}

function rootQuery(root: FileRoot): string {
  return root === 'user' ? '&root=user' : ''
}

export function createFolder(agentID: string, path: string, root: FileRoot = 'agent'): Promise<unknown> {
  return getHost().api.post(
    `/files/${encodeURIComponent(agentID)}/mkdir?path=${encodeURIComponent(path)}${rootQuery(root)}`,
    {},
    base(),
  )
}

export function renameEntry(agentID: string, from: string, to: string, root: FileRoot = 'agent'): Promise<unknown> {
  return getHost().api.post(
    `/files/${encodeURIComponent(agentID)}/rename?path=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}${rootQuery(root)}`,
    {},
    base(),
  )
}

export function copyEntry(agentID: string, from: string, to: string, root: FileRoot = 'agent'): Promise<unknown> {
  return getHost().api.post(
    `/files/${encodeURIComponent(agentID)}/copy?path=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}${rootQuery(root)}`,
    {},
    base(),
  )
}
