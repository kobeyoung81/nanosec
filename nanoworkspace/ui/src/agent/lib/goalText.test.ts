import { describe, expect, it } from 'vitest'

import { TITLE_CHARS, displayTitle, verdictLabel } from './goalText'

// A translator that answers from a table, so the test checks the mapping rather
// than the fake.
const LABELS: Record<string, string> = {
  'goal.verdict.met': '已达成',
  'goal.verdict.not_yet': '未达成',
  'goal.verdict.impossible': '做不到',
  'goal.verdict.interrupted': '被中断',
  'goal.verdict.verify_met': '复验通过',
  'goal.verdict.verify_not_yet': '复验未通过',
}
const t = (key: string) => LABELS[key] ?? key

describe('displayTitle', () => {
  it('keeps a short condition as it is', () => {
    expect(displayTitle({ condition: '把 auth 迁到新接口' })).toBe('把 auth 迁到新接口')
  })

  it('leaves exactly TITLE_CHARS characters alone', () => {
    const text = '一'.repeat(TITLE_CHARS)
    expect(displayTitle({ condition: text })).toBe(text)
  })

  it('cuts one character past TITLE_CHARS and marks the cut', () => {
    const text = '一'.repeat(TITLE_CHARS + 1)
    expect(displayTitle({ condition: text })).toBe(`${'一'.repeat(TITLE_CHARS)}…`)
  })

  it('returns empty for a missing or blank condition', () => {
    expect(displayTitle({})).toBe('')
    expect(displayTitle({ condition: '   ' })).toBe('')
  })

  it('never uses the stored title', () => {
    // The server keeps the draft's "how" answer in `title` (goals_draft.go), so
    // the display name has to come from the condition alone.
    const draft = { condition: 'internal/auth 下不再出现旧调用', title: '一步：写文件' }
    expect(displayTitle(draft)).toBe('internal/auth 下不再出现旧调用')
  })
})

describe('verdictLabel', () => {
  it('maps every code a judge writes', () => {
    expect(verdictLabel('met', t)).toBe('已达成')
    expect(verdictLabel('not_yet', t)).toBe('未达成')
    expect(verdictLabel('impossible', t)).toBe('做不到')
    expect(verdictLabel('interrupted', t)).toBe('被中断')
    expect(verdictLabel('verify_met', t)).toBe('复验通过')
    expect(verdictLabel('verify_not_yet', t)).toBe('复验未通过')
  })

  it('passes an unknown code through', () => {
    expect(verdictLabel('deferred', t)).toBe('deferred')
  })

  it('renders nothing for a missing verdict', () => {
    expect(verdictLabel(undefined, t)).toBe('')
    expect(verdictLabel(null, t)).toBe('')
    expect(verdictLabel('', t)).toBe('')
  })
})
