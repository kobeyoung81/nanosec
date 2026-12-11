// The five blocked reasons, rendered in the reader's language.
//
// The service sends the code plus the numbers that belong in the sentence (which
// asset, how many hours, who was told); the sentence itself lives in the shell's
// locales (`bu.block.*`). A reason the service did not parameterise falls back to
// its own text, so a new code on the server never blanks the row.

import i18n from '../i18n'
import { BLOCK_CODES } from './buStatus'

/** Translator is the shape both the host and a test can provide. */
export type Translator = (key: string, options?: Record<string, unknown>) => string

export type BlockReason = {
  code: string
  text?: string
  params?: Record<string, unknown>
}

function asString(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (Array.isArray(value)) return value.map(asString).filter(Boolean).join('、')
  return String(value)
}

/** paramsFor turns the service's parameters into the template's slots. */
export function paramsFor(reason: BlockReason): Record<string, string> | null {
  const p = reason.params ?? {}
  switch (reason.code) {
    case 'waiting_join': {
      const what = asString(p.upstream)
      return what ? { what } : null
    }
    case 'inputs_missing': {
      const asset = asString(p.asset)
      if (!asset) return null
      const version = asString(p.version) || '1'
      return { asset, version }
    }
    case 'outputs_missing': {
      const asset = asString(p.asset) || asString(p.assets)
      return asset ? { asset } : null
    }
    case 'intent_unknown': {
      const evidence = asString(p.evidence)
      return evidence ? { evidence } : null
    }
    case 'commitment_breached': {
      const hours = asString(p.hours) || '0'
      const owner = asString(p.owner) || '负责人'
      return { hours, owner }
    }
    case 'awaiting_ack': {
      const attempts = asString(p.attempts) || '1'
      return { attempts }
    }
    case 'awaiting_human': {
      // Exhausted means the server sentence is the only honest one: there is no
      // number left to put in the template.
      if (p.exhausted) return null
      const attempts = asString(p.attempts) || '1'
      const remaining = asString(p.remaining)
      return remaining ? { attempts, remaining } : null
    }
    case 'gate_report_stale': {
      const asset = asString(p.asset)
      const expected = asString(p.expected)
      const actual = asString(p.actual)
      return asset && expected && actual ? { asset, expected, actual } : null
    }
    case 'gate_report_invalid': {
      const asset = asString(p.asset)
      return asset ? { asset } : null
    }
    case 'rework_limit': {
      const rework = asString(p.rework) || '0'
      const limit = asString(p.limit) || '0'
      return { rework, limit }
    }
    case 'gate_report_missing_field': {
      const asset = asString(p.asset)
      const missing = asString(p.missing)
      return asset && missing ? { asset, missing } : null
    }
    default:
      return null
  }
}

/** The codes whose sentence quotes the receipt window. */
const WINDOW_CODES = new Set(['awaiting_ack', 'awaiting_human'])

/** formatWindow renders a receipt window exactly like the server's
 *  humanDuration: 5 -> "5 秒", 300 -> "5 分钟", 90 -> "1 分 30 秒", 7200 -> "2 小时".
 *  Units come from the locale, with the server's one space ("5 秒", "5 seconds").
 *  Singular English ("1 minute") is the unit word without its plural s. */
export function formatWindow(seconds: number, t: Translator = i18n.t): string {
  const unit = (key: string, n: number): string => {
    const word = t(`bu.duration.${key}`)
    const singular = n === 1 && word.endsWith('s') ? word.slice(0, -1) : word
    return singular
  }
  const s = Math.max(0, Math.round(seconds))
  if (s < 60) return `${s} ${unit('second', s)}`
  if (s % 3600 === 0) return `${s / 3600} ${unit('hour', s / 3600)}`
  if (s % 60 === 0) return `${s / 60} ${unit('minute', s / 60)}`
  const minutes = Math.floor(s / 60)
  const rest = s % 60
  // The combined form uses the short minute word, as the server does ("1 分 30 秒").
  const shortMinute = unit('minute', minutes).replace(/钟$/, '')
  return `${minutes} ${shortMinute} ${rest} ${unit('second', rest)}`
}

/** reasonText is the one place a code becomes a sentence. */
export function reasonText(
  reason: BlockReason | null | undefined,
  fallback = '',
  t: Translator = i18n.t,
): string {
  if (!reason || !reason.code) return fallback
  if (!(BLOCK_CODES as string[]).includes(reason.code)) {
    return reason.text || fallback
  }
  let params = paramsFor(reason)
  if (!params) {
    return reason.text || fallback
  }
  if (WINDOW_CODES.has(reason.code)) {
    const seconds = Number(reason.params?.window_seconds)
    // An older server sends no window: its own sentence is then the honest one,
    // rather than a template with an empty {{window}}.
    if (!Number.isFinite(seconds) || seconds <= 0) {
      return reason.text || fallback
    }
    params = { ...params, window: formatWindow(seconds, t) }
  }
  const key = `bu.block.${reason.code}`
  const rendered = t(key, params)
  // i18next answers the key itself when a translation is missing.
  if (!rendered || rendered === key) {
    return reason.text || fallback
  }
  return rendered
}
