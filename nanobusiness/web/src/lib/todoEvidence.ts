// Evidence and the buttons a todo offers.
//
// The server decides permissions (allowed_actions); this module only turns that
// list into rows a component can render. Evidence is the one place a link is
// built, so a hostile string cannot become a javascript: href.

import type { ApiEvidence, ApiTodo } from './todoApi'
import { actionLabelKey, actionTone } from './todoStatus'

export type TodoActionButton = {
  action: string
  labelKey: string
  tone: 'primary' | 'outline' | 'danger'
}

// Content actions open their own control (the edit form); they are not state
// transitions and must never be posted to /todos/{id}/{action}. The bar renders
// the state moves only (review B2 of round 4).
const CONTENT_ACTIONS = new Set(['edit'])

export function actionButtons(allowed: string[]): TodoActionButton[] {
  return allowed
    .filter((action) => !CONTENT_ACTIONS.has(action))
    .map((action) => ({
      action,
      labelKey: actionLabelKey(action),
      tone: actionTone(action),
    }))
}

// canEdit is the one place the detail decides whether to offer its form: the
// service puts "edit" in allowed_actions when this caller may write, and leaves
// it out for the read-only mirrors and for an agent on an accepted hand-over.
export function canEdit(todo: ApiTodo): boolean {
  return todo.allowed_actions.includes('edit')
}

export function canRestrict(allowed: string[]): boolean {
  return allowed.includes('restrict')
}

// evidenceHref returns a safe absolute link, or null when the reference is not a
// web address. An asset reference stays plain text rather than a dead link.
export function evidenceHref(ref: string): string | null {
  const trimmed = ref.trim()
  if (!/^https?:\/\//i.test(trimmed)) return null
  try {
    const url = new URL(trimmed)
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return null
    return url.toString()
  } catch {
    return null
  }
}

export function usableEvidence(list: ApiEvidence[] | undefined): ApiEvidence[] {
  if (!list) return []
  return list.filter((ev) => ev.ref.trim() !== '' || (ev.note ?? '').trim() !== '')
}

export function hasEvidence(list: ApiEvidence[] | undefined): boolean {
  return usableEvidence(list).length > 0
}

export function isReadOnly(todo: ApiTodo): boolean {
  return todo.allowed_actions.length === 0
}

// unitLabel is the one way a unit is printed: its name, and the id only when the
// name is missing.
export function unitLabel(unit: { name?: string; org_id: string; bu_id: string }): string {
  const name = (unit.name ?? '').trim()
  return name !== '' ? name : `${unit.org_id}/${unit.bu_id}`
}
