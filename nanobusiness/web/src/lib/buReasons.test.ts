import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { formatWindow, paramsFor, reasonText, type Translator } from './buReasons'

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

  it('renders the two handoff codes and drops the exhausted one', () => {
    expect(reasonText({ code: 'awaiting_ack', params: { attempts: 2, window_seconds: 300 } }, '', zh))
      .toBe('已派发，等待接手（第 2 次派发，5 分钟内）')
    expect(reasonText({ code: 'awaiting_human', params: { attempts: 2, remaining: 4, window_seconds: 300 } }, '', zh))
      .toBe('已转人工：5 分钟内无人接手（第 2 次派发），最多再重派 4 次')
    expect(reasonText({ code: 'awaiting_ack', params: { attempts: 2, window_seconds: 5 } }, '', en))
      .toBe('Assigned, waiting for acknowledgement (dispatch 2, within 5 seconds)')
    // An older server sends no window: its own sentence wins over an empty slot.
    expect(reasonText({ code: 'awaiting_ack', text: '已派发，5 分钟内', params: { attempts: 2 } }, '', zh))
      .toBe('已派发，5 分钟内')
    expect(paramsFor({ code: 'awaiting_ack', params: { attempts: 2 } })).toEqual({ attempts: '2' })
    expect(paramsFor({ code: 'awaiting_human', params: { attempts: 2, remaining: 4 } }))
      .toEqual({ attempts: '2', remaining: '4' })
    // Exhausted has no number to put in the template: the server sentence wins.
    expect(paramsFor({ code: 'awaiting_human', params: { attempts: 6, remaining: 0, exhausted: true } })).toBeNull()
    expect(reasonText({ code: 'awaiting_human', text: '已重派 5 次，请改派或结束流程', params: { exhausted: true } }, '', zh))
      .toBe('已重派 5 次，请改派或结束流程')
  })

  it('formatWindow follows the server humanDuration and the locale units', () => {
    expect(formatWindow(5, zh)).toBe('5 秒')
    expect(formatWindow(300, zh)).toBe('5 分钟')
    expect(formatWindow(90, zh)).toBe('1 分 30 秒')
    expect(formatWindow(7200, zh)).toBe('2 小时')
    expect(formatWindow(5, en)).toBe('5 seconds')
    expect(formatWindow(300, en)).toBe('5 minutes')
    expect(formatWindow(90, en)).toBe('1 minute 30 seconds')
    expect(formatWindow(7200, en)).toBe('2 hours')
  })

  it('renders the two gate codes with their parameters', () => {
    expect(reasonText({
      code: 'gate_report_stale',
      params: { asset: 'gate-report', expected: 'aaaaaaaaaaaa', actual: 'bbbbbbbbbbbb' },
    }, '', zh)).toBe('gate-report 与分支头不一致：报告对应 aaaaaaaaaaaa，分支头 bbbbbbbbbbbb')
    expect(reasonText({ code: 'gate_report_invalid', params: { asset: 'gate-report' } }, '', zh))
      .toBe('gate-report 不是合格的门禁报告（缺 commit 或格式不对）')
  })

  it('renders the brake and the missing-field code with their parameters', () => {
    expect(paramsFor({ code: 'rework_limit', params: { rework: 2, limit: 2 } })).toEqual({ rework: '2', limit: '2' })
    expect(paramsFor({ code: 'gate_report_missing_field', params: { asset: 'gate-report', missing: ['mutants'] } }))
      .toEqual({ asset: 'gate-report', missing: 'mutants' })
    expect(reasonText({ code: 'rework_limit', params: { rework: 2, limit: 2 } }, '', zh))
      .toBe('返工已达上限（2/2），请重新派发或结束流程')
  })

  it('paramsFor joins several upstream tasks and several missing assets', () => {
    expect(paramsFor({ code: 'waiting_join', params: { upstream: ['T1', 'T2'] } })).toEqual({ what: 'T1、T2' })
    expect(paramsFor({ code: 'outputs_missing', params: { assets: ['a', 'b'] } })).toEqual({ asset: 'a、b' })
    expect(paramsFor({ code: 'nope', params: {} })).toBeNull()
  })
})
