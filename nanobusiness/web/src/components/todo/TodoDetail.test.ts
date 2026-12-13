// The detail's edit form is gated on the service's permission.
//
// The component needs a DOM to render, and this package deliberately has none,
// so the wiring is pinned against the source: the button must sit behind
// canEdit(todo), which reads allowed_actions (review B2 of round 4).

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoDetail.tsx', import.meta.url)), 'utf8')

describe('todo detail edit entry', () => {
  it('offers the form only behind the service permission', () => {
    expect(source).toContain("import { canEdit } from '../../lib/todoEvidence'")
    expect(source).toMatch(/canEdit\(todo\)\s*\?/)
  })

  it('does not render the edit button unconditionally', () => {
    const editButton = source.slice(source.indexOf("t('bu.todo.action.edit')") - 220, source.indexOf("t('bu.todo.action.edit')"))
    expect(editButton).toContain('canEdit(todo)')
  })
})
