import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./StartRunDialog.tsx', import.meta.url)), 'utf8')

describe('start run dialog', () => {
  it('all five selects are shared, conditional params included', () => {
    expect((source.match(/<SelectField/g) ?? []).length).toBe(5)
    expect(source).toContain('data-start-unit')
    expect(source).toContain('data-start-workflow')
    expect((source.match(/data-start-param=/g) ?? []).length).toBe(2)
    expect(source).toContain('data-start-input-type')
    expect(source).toContain('NONE_VALUE')
    expect(source).toContain('value === NONE_VALUE ? \'\' : value')
    expect(source).not.toContain('<select')
    expect(source).not.toContain('<option')
  })
})
