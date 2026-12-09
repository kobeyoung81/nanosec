// The composer's @ completion, as pure functions.
//
// A channel's composer names people: typing @ offers the channel's agents and
// inserts the one the reader picks. None of that is DOM work — what belongs to
// the component is the popover; what belongs here is which members match, where
// the caret goes, and what the text becomes.

import type { ThreadMember } from './threads'

/** One candidate row. `label` is what the reader sees; `insert` is what lands in
 *  the text (a name without the @, because the @ is already typed). */
export type MentionOption = { id: string; label: string }

/** How many rows the popover shows at once (the design's six). */
export const MENTION_LIMIT = 6

/**
 * The query the caret sits in: the text after an `@` that is still part of a
 * word. `null` means "no completion is open".
 *
 * The `@` must start a word: an address like `a@b` must not open a roster.
 */
export function mentionQuery(text: string, caret: number): { query: string; start: number } | null {
  let i = caret - 1
  while (i >= 0) {
    const ch = text[i]
    if (ch === '@') {
      const before = i === 0 ? '' : text[i - 1]
      if (before === '' || /\s/.test(before)) {
        return { query: text.slice(i + 1, caret), start: i }
      }
      return null
    }
    if (/\s/.test(ch)) {
      return null
    }
    i--
  }
  return null
}

/** The agent members whose name matches the query, in roster order. */
export function mentionOptions(
  members: ThreadMember[],
  nameOf: (id: string) => string,
  query: string,
  limit: number = MENTION_LIMIT,
): MentionOption[] {
  const needle = query.trim().toLowerCase()
  const out: MentionOption[] = []
  for (const member of members) {
    if (member.kind !== 'agent') continue
    const label = nameOf(member.id)
    if (needle === '' || label.toLowerCase().includes(needle)) {
      out.push({ id: member.id, label })
      if (out.length >= limit) break
    }
  }
  return out
}

/** Moves the highlighted row by one, wrapping at both ends. */
export function moveMention(index: number, delta: number, length: number): number {
  if (length <= 0) return 0
  return (index + delta + length) % length
}

/**
 * Replaces the half-typed mention with the chosen name and answers where the
 * caret lands (after a space, so the next word starts cleanly).
 */
export function applyMention(
  text: string,
  start: number,
  caret: number,
  label: string,
): { text: string; caret: number } {
  const next = `${text.slice(0, start)}@${label} ${text.slice(caret)}`
  return { text: next, caret: start + label.length + 2 }
}
