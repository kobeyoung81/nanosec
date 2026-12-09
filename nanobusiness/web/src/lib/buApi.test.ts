import { afterEach, describe, expect, it, vi } from 'vitest'
import { buApi, BuApiError } from './buApi'

// The verdict read is the only call these tests make, so the stub counts the
// requests: an asset nobody judges must cost nothing.
function stubFetch(body: unknown, status = 200) {
  const calls: string[] = []
  const fetch = vi.fn(async (input: RequestInfo | URL) => {
    calls.push(String(input))
    return new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    })
  })
  vi.stubGlobal('fetch', fetch)
  return calls
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('buApi.taskVerdicts', () => {
  it('reads nothing when no asset carries a verdict', async () => {
    const calls = stubFetch({ asset: 'detailed-design', revision: 3, access: { kind: 'text', text: '' } })
    const verdicts = await buApi.taskVerdicts('t-1', [{ asset: 'detailed-design', revision: 3 }])
    expect(verdicts).toEqual({})
    expect(calls).toEqual([])
  })

  it('reads a verdict asset once and judges it', async () => {
    const calls = stubFetch({
      asset: 'gate-report', revision: 2, media_type: 'application/json',
      access: { kind: 'text', text: '{"exit_code":0}' },
    })
    const verdicts = await buApi.taskVerdicts('t-1', [{ asset: 'gate-report', revision: 2 }])
    expect(calls).toEqual(['/api/v1/bu/tasks/t-1/assets/gate-report'])
    expect(verdicts).toEqual({ 'gate-report': { state: 'pass' } })
  })

  it('draws nothing for a 404 instead of failing the page', async () => {
    stubFetch({ code: 'not_found' }, 404)
    const verdicts = await buApi.taskVerdicts('t-1', [{ asset: 'gate-report', revision: 2 }])
    expect(verdicts).toEqual({})
  })

  it('marks an asset unknown when the read fails for another reason', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    stubFetch({ code: 'internal' }, 500)
    const verdicts = await buApi.taskVerdicts('t-1', [{ asset: 'gate-report', revision: 2 }])
    expect(verdicts).toEqual({ 'gate-report': { state: 'unknown' } })
    expect(warn).toHaveBeenCalled()
  })

  it('leaves the row absent when the service answers revision 0', async () => {
    const calls = stubFetch({
      asset: 'gate-report', revision: 0,
      access: { kind: 'text', text: '' },
    })
    const verdicts = await buApi.taskVerdicts('t-1', [{ asset: 'gate-report', revision: 2 }])
    expect(calls).toEqual(['/api/v1/bu/tasks/t-1/assets/gate-report'])
    expect(verdicts).toEqual({})
  })

  it('does not read a binding start', async () => {
    const calls = stubFetch({ asset: 'gate-report', revision: 0, access: { kind: 'text', text: '' } })
    const verdicts = await buApi.taskVerdicts('t-1', [{ asset: 'gate-report', revision: 0 }])
    expect(calls).toEqual([])
    expect(verdicts).toEqual({})
  })
})

describe('buApi.getTaskAsset in fixture mode', () => {
  it('answers a produced revision instead of calling the service', async () => {
    const calls = stubFetch({ code: 'unauthenticated' }, 401)
    vi.stubGlobal('window', { location: { search: '?buFixtures=1' } })
    const body = await buApi.getTaskAsset('t-1', 'gate-report')
    expect(calls).toEqual([])
    expect(body.revision).toBe(2)
    expect(body.access).toEqual({ kind: 'text', text: '{"exit_code":0}' })
  })
})

describe('buApi.taskAssetViews in fixture mode', () => {
  it('V-11 the fixture detail reads its own bodies without a request', async () => {
    const calls = stubFetch({ code: 'unauthenticated' }, 401)
    vi.stubGlobal('window', { location: { search: '?buFixtures=1' } })
    const views = await buApi.taskAssetViews(
      't-1',
      [{ asset: 'brief.md', latest: 1 }, { asset: 'review.md', latest: 1 }],
      [{ asset: 'srs.md' }, { asset: 'gate-report', revision: 2 }],
    )
    expect(calls).toEqual([])
    expect(views.digests['brief.md'].state).toBe('present')
    expect(views.digests['brief.md'].state === 'present' && views.digests['brief.md'].items.length).toBe(3)
    expect(views.digests['review.md']).toEqual({ state: 'absent' })
    expect(views.verdicts['gate-report']).toEqual({ state: 'pass' })
  })
})

describe('buApi.getTaskAsset', () => {
  it('encodes both ids into the route', async () => {
    const calls = stubFetch({ asset: 'gate-report', revision: 1, access: { kind: 'url', url: '/x' } })
    await buApi.getTaskAsset('wf/1', 'gate report')
    expect(calls).toEqual(['/api/v1/bu/tasks/wf%2F1/assets/gate%20report'])
  })

  it('throws a BuApiError carrying the status', async () => {
    stubFetch({ code: 'not_yours' }, 403)
    await expect(buApi.getTaskAsset('t-1', 'gate-report')).rejects.toMatchObject({
      name: 'BuApiError', code: 'not_yours', status: 403,
    } satisfies Partial<BuApiError>)
  })
})

// The two readings behind one task may share an asset, so the stub answers per
// path and the call list is the assertion: an asset read twice is a bug even
// when both answers are right.
function stubByPath(routes: Record<string, { body?: unknown; status?: number }>) {
  const calls: string[] = []
  const fetch = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input)
    calls.push(url)
    const route = routes[url] ?? { body: { code: 'not_found' }, status: 404 }
    return new Response(JSON.stringify(route.body), {
      status: route.status ?? 200,
      headers: { 'Content-Type': 'application/json' },
    })
  })
  vi.stubGlobal('fetch', fetch)
  return calls
}

const BASE = '/api/v1/bu/tasks/t-1/assets/'

describe('buApi.taskAssetViews', () => {
  it('V-01 reads every summary and verdict asset once, in row order', async () => {
    const calls = stubByPath({
      [`${BASE}brief.md`]: {
        body: {
          asset: 'brief.md', revision: 2, media_type: 'text/markdown',
          access: { kind: 'text', text: '## 给下游的摘要\n- 甲\n- 乙\n' },
        },
      },
      [`${BASE}prd-seed`]: {
        body: { asset: 'prd-seed', revision: 1, media_type: 'text/markdown', access: { kind: 'text', text: '无节。' } },
      },
      [`${BASE}gate-report`]: {
        body: { asset: 'gate-report', revision: 2, media_type: 'application/json', access: { kind: 'text', text: '{"exit_code":0}' } },
      },
    })
    const views = await buApi.taskAssetViews(
      't-1',
      [{ asset: 'brief.md', latest: 2 }, { asset: 'prd-seed', latest: 1 }],
      [{ asset: 'gate-report', revision: 2 }],
    )
    expect(calls).toEqual([`${BASE}brief.md`, `${BASE}prd-seed`, `${BASE}gate-report`])
    expect(views.digests['brief.md']).toEqual({ state: 'present', items: ['甲', '乙'] })
    expect(views.digests['prd-seed']).toEqual({ state: 'absent' })
    expect(views.verdicts).toEqual({ 'gate-report': { state: 'pass' } })
  })

  it('V-02 an asset on both lists is read once and split by purpose', async () => {
    const calls = stubByPath({
      [`${BASE}gate-report`]: {
        body: { asset: 'gate-report', revision: 2, media_type: 'application/json', access: { kind: 'text', text: '{"exit_code":0}' } },
      },
    })
    const views = await buApi.taskAssetViews(
      't-1',
      [{ asset: 'gate-report', latest: 2 }],
      [{ asset: 'gate-report', revision: 2 }],
    )
    expect(calls).toEqual([`${BASE}gate-report`])
    expect(views.digests['gate-report']).toEqual({ state: 'absent' })
    expect(views.verdicts['gate-report']).toEqual({ state: 'pass' })
  })

  it('V-03 a row without a produced revision is not read and says so', async () => {
    const calls = stubByPath({})
    const views = await buApi.taskAssetViews('t-1', [{ asset: 'brief.md', latest: 0 }], [])
    expect(calls).toEqual([])
    expect(views.digests['brief.md']).toEqual({ state: 'absent' })
  })

  it('V-04 a revision 0 answer is absent even when the body has a section', async () => {
    stubByPath({
      [`${BASE}brief.md`]: {
        body: { asset: 'brief.md', revision: 0, access: { kind: 'text', text: '## 给下游的摘要\n- 不该显示\n' } },
      },
    })
    const views = await buApi.taskAssetViews('t-1', [{ asset: 'brief.md', latest: 2 }], [])
    expect(views.digests['brief.md']).toEqual({ state: 'absent' })
  })

  it('V-05 a 404 is absent without a warning', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    stubByPath({ [`${BASE}brief.md`]: { body: { code: 'not_found' }, status: 404 } })
    const views = await buApi.taskAssetViews('t-1', [{ asset: 'brief.md', latest: 2 }], [])
    expect(views.digests['brief.md']).toEqual({ state: 'absent' })
    expect(warn).not.toHaveBeenCalled()
  })

  it('V-06 a failed read is absent with exactly one digest warning', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    stubByPath({ [`${BASE}brief.md`]: { body: { code: 'internal' }, status: 500 } })
    const views = await buApi.taskAssetViews('t-1', [{ asset: 'brief.md', latest: 2 }], [])
    expect(views.digests['brief.md']).toEqual({ state: 'absent' })
    const digestWarns = warn.mock.calls.filter((call) => call[0] === 'bu.task.assetDigest')
    expect(digestWarns.length).toBe(1)
  })

  it('V-07 a body that is a url or a repo is absent, and only two assets are read', async () => {
    const calls = stubByPath({
      [`${BASE}brief.md`]: {
        body: { asset: 'brief.md', revision: 2, access: { kind: 'url', url: '/x', text: '## 给下游的摘要\n- 不该显示\n' } },
      },
      [`${BASE}design.md`]: {
        body: { asset: 'design.md', revision: 1, access: { kind: 'repo', url: 'git@example.com:x/y.git', text: '## 给下游的摘要\n- 不该显示\n' } },
      },
    })
    const views = await buApi.taskAssetViews(
      't-1',
      [{ asset: 'brief.md', latest: 2 }, { asset: 'design.md', latest: 1 }],
      [],
    )
    expect(calls).toEqual([`${BASE}brief.md`, `${BASE}design.md`])
    expect(views.digests['brief.md']).toEqual({ state: 'absent' })
    expect(views.digests['design.md']).toEqual({ state: 'absent' })
  })

  it('V-09 one failed asset warns once per purpose and keeps its own label', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    stubByPath({ [`${BASE}gate-report`]: { body: { code: 'internal' }, status: 500 } })
    const views = await buApi.taskAssetViews(
      't-1',
      [{ asset: 'gate-report', latest: 2 }],
      [{ asset: 'gate-report', revision: 2 }],
    )
    expect(views.digests['gate-report']).toEqual({ state: 'absent' })
    expect(views.verdicts['gate-report']).toEqual({ state: 'unknown' })
    expect(warn.mock.calls.filter((call) => call[0] === 'bu.task.assetDigest').length).toBe(1)
    expect(warn.mock.calls.filter((call) => call[0] === 'bu.task.assetVerdict').length).toBe(1)
  })

  it('V-10 a missing write-only asset adds no summary', async () => {
    stubByPath({ [`${BASE}gate-report`]: { body: { code: 'not_found' }, status: 404 } })
    const views = await buApi.taskAssetViews('t-1', [], [{ asset: 'gate-report', revision: 2 }])
    expect(views.digests).toEqual({})
    expect(views.verdicts).toEqual({})
  })

  it('V-08 a task with only write rows still answers its verdict', async () => {
    const calls = stubByPath({
      [`${BASE}gate-report`]: {
        body: { asset: 'gate-report', revision: 2, media_type: 'application/json', access: { kind: 'text', text: '{"exit_code":0}' } },
      },
    })
    const views = await buApi.taskAssetViews('t-1', [], [{ asset: 'gate-report', revision: 2 }])
    expect(calls).toEqual([`${BASE}gate-report`])
    expect(views.verdicts).toEqual({ 'gate-report': { state: 'pass' } })
    expect(views.digests).toEqual({})
  })
})
