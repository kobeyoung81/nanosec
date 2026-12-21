// The empty list must be able to say why it is empty: when the default filter
// hides finished rows the caller passes its own key. The component has no DOM
// in this package, so the wiring is pinned against the source, the way
// TodoDetail.test.ts does.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoList.tsx', import.meta.url)), 'utf8')

describe('todo list empty state', () => {
  it('renders the emptyKey prop', () => {
    expect(source).toContain('emptyKey?: string')
    expect(source).toContain("t(emptyKey ?? 'bu.todo.empty')")
  })
})
