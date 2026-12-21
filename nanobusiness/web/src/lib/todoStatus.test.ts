import { describe, expect, it } from 'vitest'
import { LIST_STATUS_FILTERS, LIST_STATUS_OPTIONS, STATUSES, actionLabelKey, isDecision, isTodoStatus, statusLabelKey, statusTone } from './todoStatus'

describe('todo statuses', () => {
  it('has the ten states the service writes', () => {
    expect(STATUSES).toHaveLength(10)
    expect(new Set(STATUSES).size).toBe(10)
    for (const status of STATUSES) {
      expect(statusLabelKey(status)).toBe(`bu.todo.status.${status}`)
      expect(statusTone(status)).toBeTruthy()
    }
  })

  it('does not mistake an arbitrary string for a state', () => {
    expect(isTodoStatus('schedulable')).toBe(true)
    expect(isTodoStatus('archived ')).toBe(false)
  })

  it('names the six decisions and labels every action', () => {
    for (const action of ['schedule', 'defer', 'decline', 'merge', 'transfer', 'batch']) {
      expect(isDecision(action)).toBe(true)
      expect(actionLabelKey(action)).toBe(`bu.todo.action.${action}`)
    }
    expect(isDecision('triage')).toBe(false)
  })
})

describe('list status filters', () => {
  it('status filter options start with 全部 and keep the eight statuses in order', () => {
    expect(LIST_STATUS_OPTIONS).toEqual([
      'all', 'triaged', 'schedulable', 'deferred', 'declined',
      'merged', 'delivering', 'done', 'reviewed',
    ])
  })

  it('lists the selectable statuses including reviewed', () => {
    expect(LIST_STATUS_FILTERS).toEqual([
      'triaged', 'schedulable', 'deferred', 'declined',
      'merged', 'delivering', 'done', 'reviewed',
    ])
    expect(LIST_STATUS_FILTERS).toContain('done')
    expect(LIST_STATUS_FILTERS).toContain('reviewed')
    expect(LIST_STATUS_FILTERS).not.toContain('triage')
    expect(LIST_STATUS_FILTERS).not.toContain('archived')
  })
})
