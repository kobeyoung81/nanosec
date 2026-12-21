import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoForm.tsx', import.meta.url)), 'utf8')

describe('todo form priorities', () => {
  it('priority is a shared select with the unset sentinel', () => {
    expect(source).toContain('SelectField')
    expect(source).toContain('NONE_VALUE')
    expect(source).toContain('bu.todo.priority.unset')
    expect(source).toContain("['P0', 'P1', 'P2', 'P3']")
    expect(source).toContain('value === NONE_VALUE ? \'\' : value')
    expect(source).not.toContain('<select')
  })
})
