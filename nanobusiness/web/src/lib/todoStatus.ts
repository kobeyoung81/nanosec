// Statuses, actions and the one label key each one reads.
//
// The keys live under bu.todo.* in the shell's locales; keeping the mapping here
// means a component never builds a key by hand and the i18n test can scan it.

export type TodoStatus =
  | 'triage' | 'triaged' | 'schedulable' | 'deferred' | 'declined'
  | 'merged' | 'delivering' | 'done' | 'reviewed' | 'archived'

export const STATUSES: TodoStatus[] = [
  'triage', 'triaged', 'schedulable', 'deferred', 'declined',
  'merged', 'delivering', 'done', 'reviewed', 'archived',
]

// The status buttons a list filter shows, in display order: the states a
// person filters a backlog by, finished ones last. The management page and the
// workbench partition share this list so the two cannot drift apart again.
export const LIST_STATUS_FILTERS: TodoStatus[] = [
  'triaged', 'schedulable', 'deferred', 'declined',
  'merged', 'delivering', 'done', 'reviewed',
]

// The workbench's single-select status filter: "all" first, then the eight
// statuses in their fixed display order.
export const LIST_STATUS_OPTIONS: string[] = ['all', ...LIST_STATUS_FILTERS]

export function isTodoStatus(value: string): value is TodoStatus {
  return (STATUSES as string[]).includes(value)
}

export function statusLabelKey(status: string): string {
  return `bu.todo.status.${status}`
}

export function statusTone(status: string): 'success' | 'warning' | 'danger' | 'info' | 'muted' {
  switch (status) {
    case 'done':
    case 'reviewed':
      return 'success'
    case 'delivering':
      return 'info'
    case 'deferred':
    case 'triaged':
      return 'warning'
    case 'declined':
      return 'danger'
    case 'merged':
    case 'archived':
      return 'muted'
    default:
      return 'info'
  }
}

export function actionLabelKey(action: string): string {
  return `bu.todo.action.${action}`
}

export function actionTone(action: string): 'primary' | 'outline' | 'danger' {
  switch (action) {
    case 'schedule':
    case 'triage':
      return 'primary'
    case 'decline':
    case 'delete':
      return 'danger'
    default:
      return 'outline'
  }
}

// The six decisions an agent may never take. The UI does not enforce them (the
// server does), but naming them keeps the tooltip honest.
export const DECISION_ACTIONS = ['schedule', 'defer', 'decline', 'merge', 'transfer', 'batch'] as const

export function isDecision(action: string): boolean {
  return (DECISION_ACTIONS as readonly string[]).includes(action)
}
