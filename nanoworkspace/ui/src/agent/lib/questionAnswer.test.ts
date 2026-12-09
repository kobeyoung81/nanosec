import { describe, expect, it } from 'vitest'
import { answerFrameFor, composeAnswer } from './questionAnswer'

describe('composeAnswer', () => {
  it('joins the picked options with the custom text', () => {
    expect(composeAnswer(['a', 'b'], 'c')).toBe('a, b, c')
  })

  it('does not repeat a custom value that is already picked', () => {
    expect(composeAnswer(['a'], 'a')).toBe('a')
  })

  it('trims the custom text and ignores an empty one', () => {
    expect(composeAnswer(['a'], '   ')).toBe('a')
    expect(composeAnswer([], '  b  ')).toBe('b')
    expect(composeAnswer([], '   ')).toBe('')
  })
})

describe('answerFrameFor', () => {
  it('turns composer text into an answer for the pending question', () => {
    expect(answerFrameFor({ id: 'q-1' }, '  yes  ')).toEqual({
      type: 'message',
      content: 'yes',
      metadata: { question_id: 'q-1', answers: ['yes'] },
    })
  })

  it('returns null when nothing is pending, so the caller sends normally', () => {
    expect(answerFrameFor(null, 'hello')).toBeNull()
    expect(answerFrameFor(undefined, 'hello')).toBeNull()
  })

  it('returns null for empty text', () => {
    expect(answerFrameFor({ id: 'q-1' }, '   ')).toBeNull()
  })
})
