import { describe, expect, it } from 'vitest'
import { ACTION_LABELS, actionFor } from './buActions'

describe('buActions', () => {
  it('uses the design sentence for each of the five blocked codes', () => {
    for (const [code, label] of Object.entries(ACTION_LABELS)) {
      const row = actionFor(code, 'blocked')
      expect(row.label).toBe(label)
    }
  })

  it('sends a missing input to the writes block and a join to the upstream', () => {
    expect(actionFor('waiting_join', 'blocked').kind).toBe('upstream')
    expect(actionFor('inputs_missing', 'blocked').kind).toBe('writes')
    expect(actionFor('outputs_missing', 'blocked').kind).toBe('writes')
    expect(actionFor('commitment_breached', 'blocked').kind).toBe('escalate')
  })

  it('acknowledges a delivered row, sends a handoff again, continues an in-progress one', () => {
    expect(actionFor('awaiting_ack', 'blocked')).toEqual({ label: '确认接手', kind: 'ack' })
    expect(actionFor('awaiting_human', 'blocked')).toEqual({ label: '重新派发', kind: 'redispatch' })
    expect(actionFor('in_progress', 'blocked')).toEqual({ label: '继续', kind: 'continue' })
    expect(actionFor('ready', 'ready')).toEqual({ label: '去处理', kind: 'open' })
    // The state key is gone: a row still carrying it falls back instead of
    // showing an action the server does not have.
    expect(actionFor('assigned', 'blocked').kind).toBe('open')
  })

  it('sends a braked task back to a person with the same button', () => {
    expect(actionFor('rework_limit', 'blocked')).toEqual({ label: '重新派发', kind: 'redispatch' })
    expect(actionFor('stalled', 'blocked')).toEqual({ label: '续派', kind: 'resume' })
  })

  it('falls back by state for a code the panel does not know', () => {
    expect(actionFor('brand_new', 'ready').kind).toBe('open')
    expect(actionFor('brand_new', 'blocked').kind).toBe('open')
  })
})
