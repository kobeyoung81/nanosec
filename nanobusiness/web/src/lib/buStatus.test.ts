import { describe, expect, it } from 'vitest'

import { BLOCK_CODES, blockCopyKey, blockLabel, canResumeTask, taskStateLabel } from './buStatus'

// The distribution list and the sentence templates read one table: a code that
// is in one and not the other shows an internal name or a raw key.
describe('block codes', () => {
  it('lists every code the service emits, in the order the panel renders them', () => {
    expect(BLOCK_CODES).toEqual([
      'waiting_join',
      'inputs_missing',
      'outputs_missing',
      'commitment_breached',
      'awaiting_ack',
      'awaiting_human',
      'rework_limit',
      'stalled',
      'turn_failed',
    ])
    expect(BLOCK_CODES).toHaveLength(9)
  })

  it('maps an unknown code onto the join template instead of a raw key', () => {
    expect(blockCopyKey('brand_new')).toBe('bu.block.waiting_join')
    expect(blockCopyKey('awaiting_human')).toBe('bu.block.awaiting_human')
  })

  it('has a short label for the two new codes', () => {
    expect(blockLabel('awaiting_ack')).toBe('待接手')
    expect(blockLabel('awaiting_human')).toBe('待人工')
  })

  it('has a short label for the brake and the missing-field code', () => {
    expect(blockLabel('rework_limit')).toBe('返工到顶')
    expect(blockLabel('stalled')).toBe('已停摆')
    expect(blockCopyKey('stalled')).toBe('bu.block.stalled')
    expect(blockCopyKey('rework_limit')).toBe('bu.block.rework_limit')
    expect(blockLabel('turn_failed')).toBe('回合失败')
    expect(blockCopyKey('turn_failed')).toBe('bu.block.turn_failed')
  })
})

describe('taskStateLabel', () => {
  it('shows stalled regardless of the engine state', () => {
    expect(taskStateLabel('awaiting_human', true)).toBe('bu.taskState.stalled')
    expect(taskStateLabel('in_progress', true)).toBe('bu.taskState.stalled')
    expect(taskStateLabel('in_progress', false)).toBe('bu.taskState.in_progress')
    expect(taskStateLabel('awaiting_human', undefined)).toBe('bu.taskState.awaiting_human')
  })
})

describe('canResumeTask', () => {
  it('accepts a stalled task in progress or waiting for a person within budget', () => {
    expect(canResumeTask('in_progress', true, 1)).toBe(true)
    expect(canResumeTask('awaiting_human', true, 1)).toBe(true)
    expect(canResumeTask('awaiting_human', true, 6)).toBe(false)
    expect(canResumeTask('awaiting_human', false, 1)).toBe(false)
    expect(canResumeTask('ready', true, 1)).toBe(false)
  })
})
