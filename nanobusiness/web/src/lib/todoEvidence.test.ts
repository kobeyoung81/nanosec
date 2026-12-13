import { describe, expect, it } from 'vitest'
import { actionButtons, canEdit, evidenceHref, hasEvidence, isReadOnly, unitLabel, usableEvidence } from './todoEvidence'
import type { ApiTodo } from './todoApi'

const baseTodo: ApiTodo = {
  id: 'tn_1', org_id: 'u:a', bu_id: 'bu1', number: 1, rev: 1, title: 't', problem: 'p',
  status: 'triage', restricted: false, created_by: 'u:a', created_at: '', updated_at: '',
  role: 'owner', allowed_actions: ['triage', 'schedule'],
}

describe('evidence', () => {
  it('links only http(s) addresses', () => {
    expect(evidenceHref('https://example.test/a')).toBe('https://example.test/a')
    expect(evidenceHref('http://example.test/a')).toBe('http://example.test/a')
    expect(evidenceHref('javascript:alert(1)')).toBeNull()
    expect(evidenceHref('/local/path')).toBeNull()
    expect(evidenceHref('asset:spec#3')).toBeNull()
  })

  it('needs one usable row', () => {
    expect(hasEvidence([])).toBe(false)
    expect(hasEvidence([{ ref: '   ' }])).toBe(false)
    expect(hasEvidence([{ ref: '', note: 'see the ticket' }])).toBe(true)
    expect(usableEvidence([{ ref: ' a ' }, { ref: '' }])).toHaveLength(1)
  })
})

describe('allowed actions', () => {
  it('renders exactly what the service allowed', () => {
    const buttons = actionButtons(baseTodo.allowed_actions)
    expect(buttons.map((b) => b.action)).toEqual(['triage', 'schedule'])
    expect(buttons[0].labelKey).toBe('bu.todo.action.triage')
  })

  it('keeps content actions out of the state-move bar', () => {
    // The service puts "edit" in allowed_actions so the detail knows it may
    // open its form; posting that name to /todos/{id}/edit would be a state
    // move and always fails (review B2).
    const buttons = actionButtons(['edit', 'triage', 'schedule'])
    expect(buttons.map((b) => b.action)).toEqual(['triage', 'schedule'])
  })

  it('offers the edit form only when the service allowed it', () => {
    expect(canEdit({ ...baseTodo, allowed_actions: ['edit'] })).toBe(true)
    expect(canEdit({ ...baseTodo, allowed_actions: [] })).toBe(false)
    expect(canEdit({ ...baseTodo, allowed_actions: ['triage'] })).toBe(false)
  })

  it('treats an empty list as read-only', () => {
    expect(isReadOnly({ ...baseTodo, allowed_actions: [] })).toBe(true)
    expect(isReadOnly(baseTodo)).toBe(false)
  })
})

describe('unit label', () => {
  it('prefers the unit name and falls back to the id', () => {
    expect(unitLabel({ name: 'Unit One', org_id: 'u:a', bu_id: 'bu1' })).toBe('Unit One')
    expect(unitLabel({ name: '  ', org_id: 'u:a', bu_id: 'bu1' })).toBe('u:a/bu1')
  })
})
