import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { NONE_VALUE } from './SelectField'

const source = readFileSync(fileURLToPath(new URL('./SelectField.tsx', import.meta.url)), 'utf8')

describe('SelectField', () => {
  it('one shared trigger shape and non-empty sentinels', () => {
    expect(source).toContain('Select, SelectTrigger, SelectValue, SelectContent, SelectItem')
    expect(source).toContain('<Select value={value} onValueChange={onChange}')
    expect(source).toContain('h-8 text-xs')
    expect(source).toContain('<SelectValue placeholder={placeholder}')
    expect(source).toContain('<SelectItem key={option.value} value={option.value}>')
    expect(source).toContain('NONE_VALUE')
    expect(NONE_VALUE).toBe('none')
    expect(NONE_VALUE).not.toBe('')
  })
})
