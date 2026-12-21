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

describe('todo detail layout', () => {
  it('short fields collapse into one status bar above long text', () => {
    expect(source).toContain('data-todo-statusbar')
    for (const field of ['status', 'priority', 'type', 'source', 'assignee', 'created', 'updated']) {
      expect(source).toContain(`name="${field}"`)
    }
    expect(source.indexOf('data-todo-statusbar=""')).toBeLessThan(source.indexOf('<LongBlock field="problem"'))
    expect(source).not.toContain('sm:grid-cols-2')
    expect(source).toContain('inline-flex flex-col gap-px')
    expect(source).toContain('text-[10px]')
    expect(source).toContain('max-w-[16rem] truncate')
    expect(source).not.toContain('max-w-[10rem]')
    expect(source).toContain('formatWhenCompact(todo.created_at, new Date())')
    expect(source).toContain('formatWhenCompact(todo.updated_at, new Date())')
  })

  it('problem and details are full-width stacked blocks', () => {
    expect(source).toContain('<div className="flex flex-col gap-2">')
    expect(source).toContain('data-todo-long={field}')
    expect(source.indexOf('<LongBlock field="problem"')).toBeGreaterThan(-1)
    expect(source.indexOf('<LongBlock field="problem"')).toBeLessThan(source.indexOf('<LongBlock field="details"'))
    expect(source).toContain('className="w-full"')
  })

  it('edit form priority is a shared select', () => {
    expect(source).toContain('SelectField')
    expect(source).toContain('NONE_VALUE')
    expect(source).toContain('bu.todo.priority.unset')
    expect(source).toContain("value === NONE_VALUE ? '' : value")
    expect(source).not.toContain('<select')
  })
})
