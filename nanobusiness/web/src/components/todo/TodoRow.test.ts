import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoRow.tsx', import.meta.url)), 'utf8')

describe('todo row card', () => {
  it('card stacks short info, title and problem on full lines with a compact updated stamp', () => {
    expect(source).toContain('flex w-full flex-col')
    expect(source).toContain('data-todo-row=""')
    expect(source).toContain('data-todo-short')
    expect(source).toContain('data-todo-updated')
    expect(source).toContain('data-todo-title')
    expect(source).toContain('data-todo-problem')
    expect(source).toContain('formatWhenCompact(todo.updated_at, new Date())')
    expect(source).toContain('title={formatWhen(todo.updated_at)}')
    expect(source).toContain('block w-full truncate')
    expect(source).toContain('tabular-nums')
    expect(source).toContain('ml-auto')
    expect(source).not.toContain('w-12 shrink-0')
  })
})
