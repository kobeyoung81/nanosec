// The wiring: instance() must hand the panel a key, not the API's task_key.
//
// fetch.ts is stubbed so the test sees the same shape the service sends (review
// round 4's probe); a pure mapping test alone would not catch instance() not
// calling it.

import { afterEach, describe, expect, it, vi } from 'vitest'

vi.mock('./fetch', () => ({ authorizedFetch: vi.fn() }))

import { authorizedFetch } from './fetch'
import { buApi } from './buApi'

const mocked = authorizedFetch as unknown as ReturnType<typeof vi.fn>

afterEach(() => {
  mocked.mockReset()
})

describe('buApi.instance task keys', () => {
  it('normalises task_key to key', async () => {
    mocked.mockResolvedValue(
      new Response(
        JSON.stringify({
          workflow: { id: 'w1', bu_id: 'bu1', workflow_id: 'flow', state: 'running', started_at: '' },
          tasks: [
            { id: 't1', task_key: 'T1', state: 'ready', updated_at: '2026-12-13T00:00:00Z' },
            { id: 't2', task_key: 'T2', state: 'pending' },
          ],
        }),
        { status: 200, headers: { 'content-type': 'application/json' } },
      ),
    )
    const data = await buApi.instance('w1')
    expect(data.tasks.map((task) => task.key)).toEqual(['T1', 'T2'])
    expect(data.tasks[1].updated_at).toBe('')
  })
})
