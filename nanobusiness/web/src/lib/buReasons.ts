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
    default:
      return null
  }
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
  const params = paramsFor(reason)
  if (!params) {
    return reason.text || fallback
  }
  const key = `bu.block.${reason.code}`
  const rendered = t(key, params)
  // i18next answers the key itself when a translation is missing.
  if (!rendered || rendered === key) {
    return reason.text || fallback
  }
  return rendered
}
