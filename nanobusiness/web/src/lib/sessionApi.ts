// Reading a business-unit task's process record from the portal session store.
//
// A bu task's session is synced to portal_sessions like any other conversation
// (same structured provider messages the workspace chat renders), so the
// read-only process drawer reads it from the portal's session endpoint instead
// of a second per-chunk projection. The endpoint returns the newest page by
// default, pages earlier with `before`, and answers 304 for a conditional GET.

const USER_BASE = '/api/user/v1'

export type TaskSessionDetail = {
  session_id: string
  messages: string
  total?: number
  before?: number
  has_more?: boolean
  message_count?: number
  turn_running?: boolean
  updated_at?: string
}

export type TaskSessionRead =
  | { notModified: true }
  | { notModified: false; detail: TaskSessionDetail; etag?: string }

async function readSession(
  sessionId: string,
  query: string,
  token: string,
  etag?: string,
): Promise<TaskSessionRead> {
  const headers: Record<string, string> = {}
  if (token) headers.Authorization = `Bearer ${token}`
  if (etag) headers['If-None-Match'] = etag
  const res = await fetch(`${USER_BASE}/sessions/${encodeURIComponent(sessionId)}${query}`, { headers })
  if (res.status === 304) {
    return { notModified: true }
  }
  if (!res.ok) throw new Error(`HTTP ${res.status}`)
  const detail = (await res.json()) as TaskSessionDetail
  return { notModified: false, detail, etag: res.headers.get('ETag') ?? undefined }
}

export function readTaskSession(
  sessionId: string,
  opts: { token: string; limit?: number; before?: number; etag?: string },
): Promise<TaskSessionRead> {
  const params = new URLSearchParams()
  if (opts.limit !== undefined) params.set('limit', String(opts.limit))
  if (opts.before !== undefined) params.set('before', String(opts.before))
  const qs = params.toString()
  return readSession(sessionId, qs ? `?${qs}` : '', opts.token, opts.etag)
}

export function readTaskSessionMeta(sessionId: string, opts: { token: string }): Promise<TaskSessionRead> {
  return readSession(sessionId, '?meta=1', opts.token)
}
