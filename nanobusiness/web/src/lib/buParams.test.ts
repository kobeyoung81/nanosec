import { describe, expect, it } from 'vitest'
import { buildParams, initialValues, type ParamDecl } from './buParams'

const decls: ParamDecl[] = [
  { id: 'goal', type: 'string', required: true },
  { id: 'priority', type: 'string', required: false, default: 'normal', enum: ['low', 'normal', 'high'] },
  { id: 'count', type: 'number', required: false },
  { id: 'dry_run', type: 'boolean', required: false },
  { id: 'payload', type: 'object', required: false },
]

describe('buildParams', () => {
  it('fills defaults and keeps the supplied value', () => {
    const got = buildParams(decls, { goal: 'ship it' })
    expect(got.errors).toEqual([])
    expect(got.params).toEqual({ goal: 'ship it', priority: 'normal' })
  })

  it('reports a missing required field', () => {
    const got = buildParams(decls, {})
    expect(got.errors).toContain('goal 是必填项')
    expect(got.params.goal).toBeUndefined()
  })

  it('treats an empty string as not supplied', () => {
    const got = buildParams(decls, { goal: '' })
    expect(got.errors).toContain('goal 是必填项')
  })

  it('rejects an enum value outside the list', () => {
    const got = buildParams(decls, { goal: 'x', priority: 'urgent' })
    expect(got.errors.join('|')).toContain('priority 只能是 low / normal / high')
  })

  it('accepts an enum value inside the list', () => {
    const got = buildParams(decls, { goal: 'x', priority: 'high' })
    expect(got.errors).toEqual([])
    expect(got.params.priority).toBe('high')
  })

  it('converts numbers and rejects non-numbers', () => {
    expect(buildParams(decls, { goal: 'x', count: '3' }).params.count).toBe(3)
    expect(buildParams(decls, { goal: 'x', count: 'three' }).errors.join('|')).toContain('count 需要数字')
  })

  it('reads a checkbox as a boolean', () => {
    expect(buildParams(decls, { goal: 'x', dry_run: true }).params.dry_run).toBe(true)
  })

  it('parses an object field and rejects broken JSON', () => {
    expect(buildParams(decls, { goal: 'x', payload: '{"a":1}' }).params.payload).toEqual({ a: 1 })
    expect(buildParams(decls, { goal: 'x', payload: '{' }).errors.join('|')).toContain('payload 不是合法 JSON')
  })
})

describe('initialValues', () => {
  it('pre-fills declared defaults only', () => {
    expect(initialValues(decls)).toEqual({ priority: 'normal' })
  })
})
