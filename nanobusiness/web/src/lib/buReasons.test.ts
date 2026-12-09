import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { paramsFor, reasonText, type Translator } from './buReasons'

const LOCALES = '../../../../nanoportal/web/src/i18n/locales'

function load(locale: string): Record<string, unknown> {
  return JSON.parse(readFileSync(fileURLToPath(new URL(`${LOCALES}/${locale}.json`, import.meta.url)), 'utf8')) as Record<string, unknown>
}

function translator(tree: Record<string, unknown>): Translator {
  return (key, options) => {
    const value = key.split('.').reduce<unknown>((acc, part) => (acc as Record<string, unknown> | undefined)?.[part], tree)
    if (typeof value !== 'string') return key
    return value.replace(/\{\{(\w+)\}\}/g, (_, name: string) => String(options?.[name] ?? `{{${name}}}`))
  }
}

const zh = translator(load('zh-CN'))
const en = translator(load('en'))

describe('buReasons', () => {
  it('renders all five codes in Chinese with their parameters', () => {
    expect(reasonText({ code: 'waiting_join', params: { upstream: ['T1'] } }, '', zh)).toBe('在等：T1')
    expect(reasonText({ code: 'inputs_missing', params: { asset: 'request.md', version: 2 } }, '', zh))
      .toBe('缺 request.md（要求第 2 版以上）')
    expect(reasonText({ code: 'outputs_missing', params: { assets: ['result.md'] } }, '', zh)).toBe('还差 result.md 未提交')
    expect(reasonText({ code: 'intent_unknown', params: { evidence: 'manual_review' } }, '', zh))
      .toBe('无法判定：缺少 manual_review')
    expect(reasonText({ code: 'commitment_breached', params: { hours: 3, owner: 'product_owner' } }, '', zh))
      .toBe('已超期 3 小时，已通知 product_owner')
  })

  it('renders the same five in English', () => {
    expect(reasonText({ code: 'waiting_join', params: { upstream: ['T1'] } }, '', en)).toBe('Waiting for: T1')
    expect(reasonText({ code: 'inputs_missing', params: { asset: 'request.md', version: 2 } }, '', en))
      .toBe('Missing request.md (needs revision 2 or later)')
    expect(reasonText({ code: 'outputs_missing', params: { assets: ['result.md'] } }, '', en)).toBe('result.md has not been submitted')
    expect(reasonText({ code: 'intent_unknown', params: { evidence: 'manual_review' } }, '', en))
      .toBe('Cannot decide: manual_review is missing')
    expect(reasonText({ code: 'commitment_breached', params: { hours: 3, owner: 'product_owner' } }, '', en))
      .toBe('Overdue by 3h; product_owner has been told')
  })

  it('falls back to the server sentence when a parameter is missing', () => {
    expect(reasonText({ code: 'inputs_missing', text: '缺 X', params: {} }, '', zh)).toBe('缺 X')
    expect(reasonText({ code: 'waiting_join', text: '在等：上游任务' }, '', zh)).toBe('在等：上游任务')
  })

  it('falls back for a code the shell does not know', () => {
    expect(reasonText({ code: 'brand_new', text: '新原因' }, '', zh)).toBe('新原因')
  })

  it('returns the caller fallback when there is no reason at all', () => {
    expect(reasonText(null, '可以领取', zh)).toBe('可以领取')
    expect(reasonText(undefined, '', zh)).toBe('')
  })

  it('paramsFor joins several upstream tasks and several missing assets', () => {
    expect(paramsFor({ code: 'waiting_join', params: { upstream: ['T1', 'T2'] } })).toEqual({ what: 'T1、T2' })
    expect(paramsFor({ code: 'outputs_missing', params: { assets: ['a', 'b'] } })).toEqual({ asset: 'a、b' })
    expect(paramsFor({ code: 'nope', params: {} })).toBeNull()
  })
})
