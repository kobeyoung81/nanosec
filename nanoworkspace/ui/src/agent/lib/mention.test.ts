import { describe, expect, it } from 'vitest'

import { applyMention, mentionOptions, mentionQuery, moveMention } from './mention'
import type { ThreadMember } from './threads'

const members: ThreadMember[] = [
  { kind: 'user', id: 'u-1' },
  { kind: 'agent', id: 'a-1' },
  { kind: 'agent', id: 'a-2' },
  { kind: 'agent', id: 'a-3' },
]
const names: Record<string, string> = { 'a-1': '助理', 'a-2': '前端工程师', 'a-3': '代码评审' }
const nameOf = (id: string) => names[id] ?? id

describe('mentionQuery', () => {
  it('opens after an @ that starts a word', () => {
    expect(mentionQuery('@', 1)).toEqual({ query: '', start: 0 })
    expect(mentionQuery('请 @助', 4)).toEqual({ query: '助', start: 2 })
  })

  it('stays closed for an address and for a finished word', () => {
    expect(mentionQuery('a@b', 3)).toBeNull()
    expect(mentionQuery('@助理 说了', 7)).toBeNull()
    expect(mentionQuery('没有提到谁', 5)).toBeNull()
  })
})

describe('mentionOptions', () => {
  it('offers agents only, and only those that match', () => {
    expect(mentionOptions(members, nameOf, '').map((o) => o.label)).toEqual(['助理', '前端工程师', '代码评审'])
    expect(mentionOptions(members, nameOf, '工程').map((o) => o.label)).toEqual(['前端工程师'])
    expect(mentionOptions(members, nameOf, '评').map((o) => o.id)).toEqual(['a-3'])
  })

  it('never offers the reader', () => {
    expect(mentionOptions(members, nameOf, 'u-1').length).toBe(0)
  })

  it('stops at the limit', () => {
    expect(mentionOptions(members, nameOf, '', 2).length).toBe(2)
  })
})

describe('moveMention', () => {
  it('wraps at both ends', () => {
    expect(moveMention(0, -1, 3)).toBe(2)
    expect(moveMention(2, 1, 3)).toBe(0)
    expect(moveMention(1, 1, 3)).toBe(2)
  })

  it('answers 0 for an empty list', () => {
    expect(moveMention(0, 1, 0)).toBe(0)
  })
})

describe('applyMention', () => {
  it('replaces the half-typed word and puts the caret after a space', () => {
    const text = '请 @助 看一下'
    const start = text.indexOf('@')
    const caret = start + 2 // after "@助"
    const out = applyMention(text, start, caret, '助理')
    expect(out.text).toBe('请 @助理  看一下')
    expect(out.caret).toBe(start + '助理'.length + 2)
  })

  it('appends cleanly at the end of the text', () => {
    const out = applyMention('@', 0, 1, '代码评审')
    expect(out.text).toBe('@代码评审 ')
    expect(out.caret).toBe('代码评审'.length + 2)
  })
})
