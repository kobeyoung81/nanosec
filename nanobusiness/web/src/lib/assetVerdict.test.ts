import { describe, expect, it } from 'vitest'
import {
  verdictField, verdictFor, verdictRows, verdictRowsKey, verdictState, verdictTargets, verdictText, verdictVariant,
} from './assetVerdict'

const text = (body: string) => ({ kind: 'text', text: body })
const judge = (access: unknown, field = 'exit_code') => verdictFor(access, field)

describe('verdictFor', () => {
  const cases = [
    { name: 'exit 0 passes', access: text('{"exit_code":0}'), want: 'pass' },
    { name: 'a non-zero exit fails with the code', access: text('{"exit_code":1}'), want: 'fail' },
    { name: 'an empty body has no verdict', access: text(''), want: 'unknown' },
    { name: 'a body without the field has no verdict', access: text('{}'), want: 'unknown' },
    { name: 'text that is not json has no verdict', access: text('not json'), want: 'unknown' },
    { name: 'a quoted code is not an integer', access: text('{"exit_code":"0"}'), want: 'unknown' },
    { name: 'a null code is not an integer', access: text('{"exit_code":null}'), want: 'unknown' },
    { name: 'a boolean code is not an integer', access: text('{"exit_code":true}'), want: 'unknown' },
    { name: 'a fractional code is not an integer', access: text('{"exit_code":0.5}'), want: 'unknown' },
    { name: 'a url is content this module cannot see', access: { kind: 'url', url: '/x' }, want: 'unknown' },
    { name: 'a repo is content this module cannot see', access: { kind: 'repo', url: 'git@…' }, want: 'unknown' },
    { name: 'no access at all has no verdict', access: undefined, want: 'unknown' },
    { name: 'a bare number is not an object', access: text('0'), want: 'unknown' },
  ] as const

  for (const c of cases) {
    it(c.name, () => {
      expect(judge(c.access).state).toBe(c.want)
    })
  }

  it('a failing verdict carries its code', () => {
    expect(judge(text('{"exit_code":3}'))).toEqual({ state: 'fail', code: 3 })
  })

  it('reads the field the table names', () => {
    expect(judge(text('{"exit_code":0}'), 'exit_code').state).toBe('pass')
    expect(judge(text('{"total":0}'), 'total').state).toBe('pass')
  })
})

describe('verdictField', () => {
  it('knows which assets are judged', () => {
    expect(verdictField('gate-report')).toBe('exit_code')
    expect(verdictField('detailed-design')).toBeNull()
  })
})

describe('verdictTargets', () => {
  it('asks for nothing when no asset carries a verdict', () => {
    expect(verdictTargets([{ asset: 'detailed-design', revision: 3 }])).toEqual([])
  })

  it('asks once for a verdict asset that has a revision', () => {
    expect(verdictTargets([{ asset: 'gate-report', revision: 2 }])).toEqual(['gate-report'])
  })

  it('does not ask for revision 0, the binding start', () => {
    expect(verdictTargets([{ asset: 'gate-report', revision: 0 }])).toEqual([])
  })

  it('asks once when the same asset is both a read and a write', () => {
    expect(verdictTargets([
      { asset: 'gate-report', revision: 2 },
      { asset: 'gate-report', revision: 2 },
    ])).toEqual(['gate-report'])
  })
})

describe('verdictRows', () => {
  it('takes a read latest revision and a write own revision', () => {
    const rows = verdictRows(
      [{ asset: 'gate-report', latest: 2 }, { asset: 'requirements', latest: undefined }],
      [{ asset: 'source', revision: 1 }, { asset: 'coverage' }],
    )
    expect(rows).toEqual([
      { asset: 'gate-report', revision: 2 },
      { asset: 'requirements', revision: 0 },
      { asset: 'source', revision: 1 },
      { asset: 'coverage', revision: 0 },
    ])
  })

  it('changes the key when a revision lands', () => {
    expect(verdictRowsKey([{ asset: 'gate-report', revision: 1 }]))
      .not.toBe(verdictRowsKey([{ asset: 'gate-report', revision: 2 }]))
  })
})

describe('verdictState', () => {
  it('says absent when the row carries no verdict', () => {
    expect(verdictState({}, 'gate-report')).toBe('absent')
    expect(verdictState({ 'gate-report': { state: 'pass' } }, 'source')).toBe('absent')
  })

  it('passes the verdict through when there is one', () => {
    expect(verdictState({ 'gate-report': { state: 'pass' } }, 'gate-report')).toBe('pass')
    expect(verdictState({ 'gate-report': { state: 'fail', code: 1 } }, 'gate-report')).toBe('fail')
    expect(verdictState({ 'gate-report': { state: 'unknown' } }, 'gate-report')).toBe('unknown')
  })
})

describe('verdictText', () => {
  const t = (key: string, params?: Record<string, unknown>) => `${key}${params ? `:${JSON.stringify(params)}` : ''}`

  it('names the three states and carries the code', () => {
    expect(verdictText({ state: 'pass' }, t)).toBe('bu.task.assetVerdict.pass')
    expect(verdictText({ state: 'unknown' }, t)).toBe('bu.task.assetVerdict.unknown')
    expect(verdictText({ state: 'fail', code: 1 }, t)).toBe('bu.task.assetVerdict.fail:{"code":1}')
    expect(verdictText({ state: 'fail' }, t)).toBe('bu.task.assetVerdict.fail:{"code":0}')
  })
})

describe('verdictVariant', () => {
  it('maps the three states onto badge variants', () => {
    expect(verdictVariant({ state: 'pass' })).toBe('success')
    expect(verdictVariant({ state: 'fail', code: 1 })).toBe('danger')
    expect(verdictVariant({ state: 'unknown' })).toBe('secondary')
  })
})
