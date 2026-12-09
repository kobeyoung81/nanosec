/**
 * One question's answer text, as the agent receives it.
 *
 * The answer is a plain string per question: everything the user picked, plus
 * whatever they typed in the free-text field. Kept out of the card so the rule
 * (trim, and never repeat a label the custom text already matches) is unit
 * tested rather than only exercised by hand.
 */
export function composeAnswer(picked: string[], custom: string): string {
  const text = custom.trim()
  const all = text && !picked.includes(text) ? [...picked, text] : picked
  return all.join(', ')
}

/**
 * The frame a composer message becomes while a question card is on screen.
 *
 * Typing in the composer is an answer to the prompt, not a new turn: the frame
 * carries `metadata.question_id` so the agent routes it to the waiting tool.
 * Without it the message started an ordinary turn and the card never cleared —
 * the reported "my answer turned into plain text" bug. Returns null when there
 * is no prompt (the caller then sends normally).
 */
export type QuestionAnswerFrame = {
  type: 'message'
  content: string
  metadata: { question_id: string; answers: string[] }
}

export function answerFrameFor(
  pending: { id: string } | null | undefined,
  text: string,
): QuestionAnswerFrame | null {
  const trimmed = text.trim()
  if (!pending || trimmed === '') {
    return null
  }
  return {
    type: 'message',
    content: trimmed,
    metadata: { question_id: pending.id, answers: [trimmed] },
  }
}
