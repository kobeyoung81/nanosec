import { describe, expect, it } from 'vitest'
import { bodyText, reviewNeedsComment } from './taskBody'

describe('bodyText', () => {
  it('returns an inline body', () => {
    expect(bodyText({ kind: 'text', text: '# 架构\n正文' })).toBe('# 架构\n正文')
  })

  it('has nothing to show for an address', () => {
    expect(bodyText({ kind: 'repo', url: 'git@x' })).toBe('')
    expect(bodyText({ kind: 'url', url: 'https://x' })).toBe('')
  })

  it('has nothing to show for a missing or odd body', () => {
    expect(bodyText(null)).toBe('')
    expect(bodyText([])).toBe('')
    expect(bodyText({ kind: 'text' })).toBe('')
  })
})

describe('reviewNeedsComment', () => {
  it('requires a reason on revise', () => {
    expect(reviewNeedsComment('revise', '')).toBe(true)
    expect(reviewNeedsComment('revise', '   ')).toBe(true)
    expect(reviewNeedsComment('revise', '接口没覆盖')).toBe(false)
  })

  it('lets an approval stay silent', () => {
    expect(reviewNeedsComment('approved', '')).toBe(false)
  })
})
