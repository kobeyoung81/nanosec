// The live updates behind the run and inbox panels.
//
// The deployment sits behind a proxy that buffers a streaming response: the
// server opens the stream and the browser never sees a header. So the client
// long-polls instead — the same "read after this id" semantics, but every answer
// is a complete request/response that no proxy can hold back.

import { authorizedFetch } from './fetch'

export type StreamMode = 'live' | 'polling'
export type StreamEvent = { type: string; data: Record<string, unknown> }

export const STREAM_TYPES = [
  'task.ready',
  'task.assigned',
  'task.awaiting_human',
  'task.redispatched',
  'task.resumed',
  'task.blocked',
  'task.completed',
  'commitment.breached',
  'workflow.started',
  'workflow.completed',
  'workflow.cancelled',
  'intent.met',
  'intent.not_met',
  'intent.unknown',
] as const

export type StreamHandle = { close: () => void }

export type OpenOptions = {
  scope?: string
  onEvent: (ev: StreamEvent) => void
  onReset?: () => void
  onMode: (mode: StreamMode) => void
  retryMs?: number
}

type Frame = { id?: string; event?: string; data?: string }

/** parseFrames splits an SSE buffer into complete frames plus the remainder. */
export function parseFrames(input: string): { frames: Frame[]; rest: string } {
  const frames: Frame[] = []
  let buf = input
  let i = buf.indexOf('\n\n')
  while (i >= 0) {
    const block = buf.slice(0, i)
    buf = buf.slice(i + 2)
    const frame: Frame = {}
    for (const line of block.split('\n')) {
      if (line.startsWith('id:')) frame.id = line.slice(3).trim()
      else if (line.startsWith('event:')) frame.event = line.slice(6).trim()
      else if (line.startsWith('data:')) frame.data = (frame.data ?? '') + line.slice(5).trim()
    }
    if (frame.event) frames.push(frame)
    i = buf.indexOf('\n\n')
  }
  return { frames, rest: buf }
}

export function openBuStream(opts: OpenOptions): StreamHandle {
  const scope = opts.scope ?? 'org'
  const retryMs = opts.retryMs ?? 5000
  let closed = false
  let cursor = ''
  let ctrl: AbortController | null = null
  let timer: number | null = null

  const later = (ms: number) => {
    if (closed) return
    timer = window.setTimeout(() => {
      timer = null
      void loop()
    }, ms)
  }

  const loop = async () => {
    if (closed) return
    try {
      ctrl = new AbortController()
      const qs = new URLSearchParams({ scope, timeout: '10' })
      if (cursor) qs.set('after', cursor)
      const res = await authorizedFetch(`/api/v1/bu/events/wait?${qs.toString()}`, { signal: ctrl.signal })
      if (!res.ok) {
        // A cursor the ledger no longer knows (or any refusal) means reload.
        cursor = ''
        opts.onReset?.()
        throw new Error(`wait ${res.status}`)
      }
      const body = (await res.json()) as { events?: Record<string, unknown>[]; cursor?: string }
      opts.onMode('live')
      if (body.cursor) cursor = body.cursor
      for (const ev of body.events ?? []) {
        const id = typeof ev.id === 'string' ? ev.id : ''
        const type = typeof ev.type === 'string' ? ev.type : ''
        if (id) cursor = id
        if (!(STREAM_TYPES as readonly string[]).includes(type)) continue
        opts.onEvent({ type, data: ev })
      }
      later(0)
    } catch {
      if (closed) return
      opts.onMode('polling')
      later(retryMs)
    }
  }

  void loop()

  return {
    close: () => {
      closed = true
      ctrl?.abort()
      ctrl = null
      if (timer !== null) window.clearTimeout(timer)
      timer = null
    },
  }
}
