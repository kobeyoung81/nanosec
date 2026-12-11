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
      'intent_unknown',
      'commitment_breached',
      'awaiting_ack',
      'awaiting_human',
      'gate_report_stale',
      'gate_report_invalid',
      'rework_limit',
      'gate_report_missing_field',
    ])
    expect(BLOCK_CODES).toHaveLength(11)
  })

  it('maps an unknown code onto the join template instead of a raw key', () => {
    expect(blockCopyKey('brand_new')).toBe('bu.block.waiting_join')
    expect(blockCopyKey('awaiting_human')).toBe('bu.block.awaiting_human')
  })

  it('has a short label for the two new codes', () => {
    expect(blockLabel('awaiting_ack')).toBe('待接手')
    expect(blockLabel('awaiting_human')).toBe('待人工')
  })

  it('has a short label for the two gate codes', () => {
    expect(blockLabel('gate_report_stale')).toBe('报告失效')
    expect(blockLabel('gate_report_invalid')).toBe('报告不合格')
  })

  it('has a short label for the brake and the missing-field code', () => {
    expect(blockLabel('rework_limit')).toBe('返工到顶')
    expect(blockLabel('gate_report_missing_field')).toBe('报告缺字段')
    expect(blockCopyKey('rework_limit')).toBe('bu.block.rework_limit')
  })
})
