import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./UnitSelect.tsx', import.meta.url)), 'utf8')

describe('workbench unit selector', () => {
  it('uses the shared select, a narrow trigger and a platform manage button', () => {
    expect(source).toContain('SelectField')
    expect(source).toContain('data-unit-select')
    expect(source).toContain('w-44')
    expect(source).toContain('data-manage')
    expect(source).toContain('ui.Button')
    expect(source).toContain('size="sm"')
    expect(source).not.toContain('<select')
    expect(source).not.toContain('underline')
  })
})
