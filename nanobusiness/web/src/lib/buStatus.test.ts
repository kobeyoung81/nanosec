import { describe, expect, it } from 'vitest'

import { BLOCK_CODES, blockCopyKey, blockLabel } from './buStatus'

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
    ])
    expect(BLOCK_CODES).toHaveLength(8)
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
  })
})
