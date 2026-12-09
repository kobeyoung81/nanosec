import { describe, expect, it } from 'vitest'
import { matchesPendingQuestion, parseAnswers, parseQuestions, questionPairs } from './questionRecord'

describe('parseQuestions', () => {
  it('reads the question and header out of a tool call', () => {
    const args = JSON.stringify({
      questions: [{ question: 'Which one?', header: 'Pick' }, { question: 'When?' }],
    })
    expect(parseQuestions(args)).toEqual([{ question: 'Which one?', header: 'Pick' }, { question: 'When?' }])
  })

  it('is null for a call that is not a question', () => {
    expect(parseQuestions('{"path":"a.md"}')).toBeNull()
    expect(parseQuestions('not json')).toBeNull()
  })
})

describe('parseAnswers', () => {
  it('aligns answers positionally and pads missing ones with null', () => {
    expect(parseAnswers('["a","b"]', 2)).toEqual(['a', 'b'])
    expect(parseAnswers('["a"]', 2)).toEqual(['a', null])
    expect(parseAnswers('', 2)).toEqual([null, null])
    expect(parseAnswers('error text', 1)).toEqual([null])
  })
})

describe('questionPairs', () => {
  it('pairs each question with its answer', () => {
    const args = JSON.stringify({ questions: [{ question: 'a?' }, { question: 'b?' }] })
    expect(questionPairs(args, '["yes","no"]')).toEqual([
      { question: 'a?', answer: 'yes' },
      { question: 'b?', answer: 'no' },
    ])
  })

  it('is null for an ordinary tool call', () => {
    expect(questionPairs('{"path":"x"}', 'ok')).toBeNull()
  })
})

describe('matchesPendingQuestion', () => {
  const pairs = [{ question: 'Which one?', answer: null }]

  it('matches by question text when a pending prompt exists', () => {
    expect(matchesPendingQuestion(pairs, { questions: [{ question: 'Which one?' }] })).toBe(true)
  })

  it('does not match when the last question was answered (no pending prompt)', () => {
    // This is what stops a card from blinking forever: once the agent clears
    // the pending marker, the transcript renders the question as a record, not
    // as a prompt still waiting.
    expect(matchesPendingQuestion(pairs, null)).toBe(false)
    expect(matchesPendingQuestion(pairs, undefined)).toBe(false)
  })

  it('does not match a different question or a different count', () => {
    expect(matchesPendingQuestion(pairs, { questions: [{ question: 'Another?' }] })).toBe(false)
    expect(
      matchesPendingQuestion(pairs, { questions: [{ question: 'Which one?' }, { question: 'When?' }] }),
    ).toBe(false)
  })
})
