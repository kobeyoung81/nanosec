import { describe, expect, it } from 'vitest'
import { submitOutcome } from './buTaskOutcome'

describe('submitOutcome', () => {
  it('keeps an execute task at done', () => {
    expect(submitOutcome(false, 'done')).toBe('done')
    expect(submitOutcome(false, 'approved')).toBe('done')
  })

  it('turns the review form default into approved', () => {
    expect(submitOutcome(true, 'done')).toBe('approved')
  })

  it('passes an explicit review choice through', () => {
    expect(submitOutcome(true, 'approved')).toBe('approved')
    expect(submitOutcome(true, 'revise')).toBe('revise')
    expect(submitOutcome(true, 'rejected')).toBe('rejected')
  })
})
