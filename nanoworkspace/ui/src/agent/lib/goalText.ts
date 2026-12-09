// Display text for a goal: the one-line name a list row shows, and the words
// for a verdict code.
//
// Both exist because the same value used to be rendered several ways. The goal's
// `title` holds the draft's "how" answer (see goals_draft.go: the confirmation
// card has no field for it yet), so it is never the display name; and the raw
// verdict codes (`met`, `not_yet`, …) were printed by the round card, the judge
// card and the task panel, each in its own place.

import type { Goal } from './goalApi'

/** Characters kept before the ellipsis; what one task row can show. */
export const TITLE_CHARS = 24

/** displayTitle is a goal's name: its condition, cut to fit one line.
 *
 * `title` is deliberately ignored — the server stores the draft's "how" answer
 * there, so showing it would put the plan's step text where the name belongs. */
export function displayTitle(g: Pick<Goal, 'condition'>): string {
  const text = (g.condition ?? '').trim()
  if (!text) {
    return ''
  }
  return text.length > TITLE_CHARS ? `${text.slice(0, TITLE_CHARS)}…` : text
}

const VERDICT_KEYS: Record<string, string> = {
  met: 'goal.verdict.met',
  not_yet: 'goal.verdict.not_yet',
  impossible: 'goal.verdict.impossible',
  interrupted: 'goal.verdict.interrupted',
  verify_met: 'goal.verdict.verify_met',
  verify_not_yet: 'goal.verdict.verify_not_yet',
}

/** The translator signature this module needs, not all of i18next's. */
type Translate = (key: string, options?: { defaultValue?: string }) => string

/** verdictLabel turns a judge's code into the words a user reads.
 *
 * An unknown code is passed through: a new verdict must still be visible, and a
 * code is better than an empty cell. */
export function verdictLabel(code: string | undefined | null, t: Translate): string {
  if (!code) {
    return ''
  }
  const key = VERDICT_KEYS[code]
  return key ? t(key, { defaultValue: code }) : code
}
