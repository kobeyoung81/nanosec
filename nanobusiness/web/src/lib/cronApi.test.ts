import { afterEach, describe, expect, it } from 'vitest'
import {
  CronApiError,
  cronApi,
  cronErrorMessage,
  formatRun,
  mergeServerEnabled,
  normalizeAgents,
  parseAtInput,
  scheduleLabel,
  toAtInput,
} from './cronApi'

const t = (key: string) => key

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

function mockFetch(body: unknown, status = 200) {
  const calls: Array<{ url: string; method: string; body?: string }> = []
  globalThis.fetch = (async (input: any, init?: RequestInit) => {
    calls.push({
      url: String(input),
      method: (init?.method ?? 'GET').toUpperCase(),
      body: init?.body ? String(init.body) : undefined,
    })
    return {
      ok: status >= 200 && status < 300,
      status,
      statusText: 'OK',
      text: async () => (body === undefined ? '' : JSON.stringify(body)),
    } as any
  }) as any
  return calls
}

describe('cronApi formatting helpers', () => {
  it('formatRun falls back to the never placeholder', () => {
    expect(formatRun(undefined, t)).toBe('bu.cron.never')
    expect(formatRun(null as unknown as number, t)).toBe('bu.cron.never')
  })

  it('formatRun renders local YYYY-MM-DD HH:mm', () => {
    const ms = new Date(2026, 11, 22, 9, 5).getTime()
    expect(formatRun(ms, t)).toBe('2026-12-22 09:05')
  })

  it('parseAtInput accepts datetime-local and rejects empty or garbage', () => {
    expect(parseAtInput('')).toBeNull()
    expect(parseAtInput('not a time')).toBeNull()
    expect(parseAtInput('2026-12-22T09:00')).toBe(new Date('2026-12-22T09:00').getTime())
  })

  it('toAtInput round-trips a timestamp for the form', () => {
    const ms = new Date(2026, 11, 22, 9, 5).getTime()
    expect(toAtInput(ms)).toBe('2026-12-22T09:05')
    expect(parseAtInput(toAtInput(ms))).toBe(ms)
    expect(toAtInput(undefined)).toBe('')
  })

  it('scheduleLabel names all three kinds', () => {
    expect(scheduleLabel({ kind: 'every', every_ms: 60000 }, t)).toContain('bu.cron.schedule.every')
    expect(scheduleLabel({ kind: 'every', every_ms: 60000 }, t)).toContain('60s')
    expect(scheduleLabel({ kind: 'cron', expr: '0 9 * * *' }, t)).toContain('0 9 * * *')
    expect(scheduleLabel({ kind: 'at', at_ms: new Date(2026, 11, 22, 9, 5).getTime() }, t)).toContain('2026-12-22 09:05')
  })

  it('normalizeAgents accepts the bare array and the wrapped envelope', () => {
    expect(normalizeAgents([{ id: 'a' }])).toEqual([{ id: 'a' }])
    expect(normalizeAgents({ agents: [{ id: 'b' }] })).toEqual([{ id: 'b' }])
    expect(normalizeAgents(undefined)).toEqual([])
  })

  it('cronErrorMessage shows the server message first', () => {
    expect(cronErrorMessage(new CronApiError('cron_name_required', 400, 'name is required'), t)).toBe('name is required')
    expect(cronErrorMessage(new Error('network down'), t)).toBe('network down')
    expect(cronErrorMessage(new CronApiError('cron_at_past', 400, ''), t)).toBe('bu.cron.err.atPast')
  })

  it('mergeServerEnabled syncs only the checkbox and keeps the other inputs', () => {
    const draft = { name: 'typed', enabled: true }
    expect(mergeServerEnabled(draft, { enabled: false })).toEqual({ name: 'typed', enabled: false })
    // Nothing changed: the same object comes back.
    expect(mergeServerEnabled(draft, { enabled: true })).toBe(draft)
    expect(mergeServerEnabled(draft, null)).toBe(draft)
  })
})

describe('cronApi routes', () => {
  it('list/get/create/update/remove/enable/disable use the workspace cron surface', async () => {
    const listCalls = mockFetch({ tasks: [] })
    await cronApi.list()
    expect(listCalls[0].url).toBe('/api/v1/workspace/cron/tasks')
    expect(listCalls[0].method).toBe('GET')

    const createCalls = mockFetch({ task: { id: 'cron-1' } }, 201)
    await cronApi.create({
      name: 'n', message: 'm', agent_id: 'a',
      schedule: { kind: 'every', every_ms: 60000 }, mode: '', enabled: true,
    })
    expect(createCalls[0].method).toBe('POST')
    expect(createCalls[0].url).toBe('/api/v1/workspace/cron/tasks')
    expect(JSON.parse(createCalls[0].body ?? '{}')).toMatchObject({ name: 'n', mode: '', enabled: true })

    const c: Array<{ url: string; method: string; body?: string }> = []
    globalThis.fetch = (async (input: any, init?: RequestInit) => {
      c.push({ url: String(input), method: (init?.method ?? 'GET').toUpperCase(), body: init?.body ? String(init.body) : undefined })
      return { ok: true, status: 200, statusText: 'OK', text: async () => JSON.stringify({ task: { id: 'cron-1' } }) } as any
    }) as any
    await cronApi.get('cron-1')
    expect(c[c.length - 1].url).toBe('/api/v1/workspace/cron/tasks/cron-1')
    await cronApi.update('cron-1', { name: 'new' })
    expect(c[c.length - 1].method).toBe('PUT')
    expect(c[c.length - 1].url).toBe('/api/v1/workspace/cron/tasks/cron-1')
    expect(JSON.parse(c[c.length - 1].body ?? '{}')).toEqual({ name: 'new' })

    await cronApi.enable('cron-1')
    expect(c[c.length - 1].url).toBe('/api/v1/workspace/cron/tasks/cron-1/enable')
    expect(c[c.length - 1].method).toBe('POST')

    await cronApi.disable('cron-1')
    expect(c[c.length - 1].url).toBe('/api/v1/workspace/cron/tasks/cron-1/disable')

    mockFetch(undefined, 204)
    await cronApi.remove('cron-1')
  })

  it('an error envelope becomes a CronApiError with its code and message', async () => {
    mockFetch({ code: 'cron_name_required', error: 'name is required', params: {} }, 400)
    await expect(cronApi.create({
      name: '', message: 'm', agent_id: 'a', schedule: { kind: 'every', every_ms: 60000 }, mode: '', enabled: true,
    })).rejects.toMatchObject({ code: 'cron_name_required', status: 400, message: 'name is required' })
  })

  it('agents reads the portal self view', async () => {
    const calls = mockFetch([{ id: 'a', display_name: 'A' }])
    const agents = normalizeAgents(await cronApi.agents())
    expect(calls[0].url).toBe('/api/user/v1/me/agents')
    expect(agents[0].id).toBe('a')
  })
})
