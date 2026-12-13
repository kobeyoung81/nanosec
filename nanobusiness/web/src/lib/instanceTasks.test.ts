import { describe, expect, it } from 'vitest'
import { taskKey, withTaskKeys } from './instanceTasks'

describe('instance task keys', () => {
  it('maps task_key to key', () => {
    const rows = withTaskKeys([{ id: 't1', task_key: 'T1', state: 'ready', updated_at: '2026-12-13T00:00:00Z' }])
    expect(rows[0].key).toBe('T1')
    expect(rows[0].state).toBe('ready')
  })

  it('keeps an already-normalised key and tolerates a missing one', () => {
    expect(taskKey({ id: 't1', key: 'K1', state: 'ready' })).toBe('K1')
    expect(taskKey({ id: 't1', state: 'ready' })).toBe('')
    expect(withTaskKeys(undefined)).toEqual([])
    expect(withTaskKeys([{ id: 't2', task_key: 'T2', state: 'pending' }])[0].updated_at).toBe('')
  })
})
