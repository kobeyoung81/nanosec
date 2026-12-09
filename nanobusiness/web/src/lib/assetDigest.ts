// The one place that turns an asset's body into the short list a reader sees.
//
// A summary is a section the upstream author wrote for the next task: a heading
// that names it, then the points under it. This module reads that section from
// inline text and nothing else — a url or a repo is content the page cannot
// see, so the row says "absent" instead of guessing. Parsing and state are pure
// functions here so the component only binds them.

import { verdictRows, verdictRowsKey } from './assetVerdict'

/** The headings an upstream author may use to mark the section. */
export const DIGEST_MARKERS: readonly string[] = ['给下游的摘要', '给下游的要点']

/** How much of the section a row shows: the first five points. */
export const DIGEST_MAX_ITEMS = 5

/** How long one point may be, in code points, before it is clipped. */
export const DIGEST_MAX_CHARS = 200

export type Digest = { state: 'present'; items: string[] } | { state: 'absent' }
export type DigestRow = { asset: string; latest?: number }
export type DigestTarget = { asset: string; revision: number }
export type DigestStore = { taskId: string; byAsset: Record<string, Digest> }

const LIST_MARKER = /^(?:[-*+]|\d+[.)]|[（(]\d+[）)])\s+/
const MD_HEADING = /^#{1,6}\s/
const FENCE = /^\s*```/
const SECTION_NO = /^(?:[（(]\d+[）)]|\d+[.、．]|\d+(?=\s))\s*/

const ABSENT: Digest = { state: 'absent' }

/**
 * normalizeHeadline strips what a body wraps a heading in — bullets, quotes,
 * a section number, emphasis, a trailing colon — so the same section is
 * recognised however it was typed.
 */
function normalizeHeadline(raw: string): string {
  let s = raw.replace(/^[#>\s*+\-]+/, '')
  s = s.replace(SECTION_NO, '')
  s = s.replace(/^[*_「]+/, '').replace(/[*_」]+$/, '')
  s = s.replace(/[：:]+$/, '')
  return s.replace(/\s+/g, ' ').trim()
}

/**
 * isDigestHeadline accepts only a line that is the heading itself: the marker,
 * then nothing or one whole parenthetical. A sentence that happens to mention
 * the phrase ("给下游的摘要：本节说明…") is prose, not a heading.
 */
function isDigestHeadline(raw: string): boolean {
  const line = normalizeHeadline(raw)
  const marker = DIGEST_MARKERS.find((m) => line.startsWith(m))
  if (!marker) return false
  const rest = line.slice(marker.length).trim()
  return rest === '' || /^[（(][^（()）]*[）)]$/.test(rest)
}

/** clip keeps a point short by code points, not UTF-16 units. */
function clip(s: string): string {
  const points = Array.from(s)
  return points.length > DIGEST_MAX_CHARS
    ? points.slice(0, DIGEST_MAX_CHARS).join('') + '…'
    : s
}

/**
 * digestFor reads the last "给下游的摘要" section of an inline body. Only the
 * last one counts: a body that was revised keeps its old section, and the new
 * one is the answer. Anything else — no heading, a fenced example, a url — is
 * absent, never a guess.
 */
export function digestFor(access: unknown): Digest {
  if (!access || typeof access !== 'object' || Array.isArray(access)) return ABSENT
  const { kind, text } = access as { kind?: unknown; text?: unknown }
  if (kind !== 'text' || typeof text !== 'string' || text.trim() === '') return ABSENT

  const lines = text.split(/\r?\n/)

  // A fenced block is an example, not the author's own summary; the fence lines
  // themselves count as inside so a heading right after an opening fence is not
  // mistaken for the real one.
  const fenced: boolean[] = []
  let open = false
  for (const line of lines) {
    if (FENCE.test(line)) {
      fenced.push(true)
      open = !open
      continue
    }
    fenced.push(open)
  }

  let head = -1
  for (let i = 0; i < lines.length; i++) {
    if (!fenced[i] && isDigestHeadline(lines[i])) head = i
  }
  if (head < 0) return ABSENT

  const items: string[] = []
  let current = ''
  const flush = () => {
    const s = current.replace(/\s+/g, ' ').trim()
    if (s) items.push(s)
    current = ''
  }
  for (let i = head + 1; i < lines.length; i++) {
    const line = lines[i]
    if (fenced[i]) continue
    if (MD_HEADING.test(line)) break
    if (line.trim() === '') continue
    const marker = line.trimStart().match(LIST_MARKER)
    if (marker) {
      flush()
      current = line.trimStart().slice(marker[0].length)
    } else if (/^[ \t]/.test(line) && current) {
      current += ' ' + line.trim()
    } else {
      flush()
      current = line.trim()
    }
  }
  flush()
  if (items.length === 0) return ABSENT

  return {
    state: 'present',
    items: items.slice(0, DIGEST_MAX_ITEMS).map(clip),
  }
}

/**
 * digestTargets lists the read rows that need one read of their own: a row with
 * a produced revision. Revision 0 is the binding's starting point and nobody
 * wrote a section there, so it is not read at all.
 */
export function digestTargets(reads: DigestRow[]): DigestTarget[] {
  const out: DigestTarget[] = []
  for (const row of reads) {
    const revision = row.latest ?? 0
    if (revision < 1 || out.some((t) => t.asset === row.asset)) continue
    out.push({ asset: row.asset, revision })
  }
  return out
}

/** digestKey changes exactly when a summary has to be read again. */
export function digestKey(reads: DigestRow[]): string {
  return digestTargets(reads).map((t) => `${t.asset}@${t.revision}`).join(',')
}

/**
 * digestStore keeps summaries per task. A different task starts empty rather
 * than inheriting the previous one; the same task returns the same object so a
 * render does not churn state.
 */
export function digestStore(taskId: string, prev: DigestStore | null): DigestStore {
  if (prev && prev.taskId === taskId) return prev
  return { taskId, byAsset: {} }
}

/**
 * digestView is what the row may draw: the digest when the read has settled,
 * otherwise "loading" — a row that is still waiting must stay silent instead of
 * claiming there is no summary.
 */
export function digestView(store: DigestStore, asset: string): Digest | 'loading' {
  return Object.prototype.hasOwnProperty.call(store.byAsset, asset) ? store.byAsset[asset] : 'loading'
}

/**
 * assetViewsKey covers both kinds of read behind one task: the summary rows and
 * the verdict rows. A new delivery only changes the revision a row shows, so
 * polling does not re-read anything.
 */
export function assetViewsKey(
  reads: DigestRow[],
  writes: { asset: string; revision?: number }[],
): string {
  return digestKey(reads) + '|' + verdictRowsKey(verdictRows(reads, writes))
}
