// Pure helpers for the workbench task panel.
//
// A run's task strip shows every task, but only ready/in_progress are things a
// person can act on; the current task must win the default selection even when
// the definition order puts an inactive task first.
//
// The instance list separates three buckets — running, completed, cancelled. The
// list, the badges and the counts all read the bucket from `bucketOf`, so a
// filter and its counter can never disagree.

export type PanelTask = { state: string }

export type PanelFilter = 'running' | 'completed' | 'cancelled' | 'all'
export type RunBucket = 'running' | 'completed' | 'cancelled'
export type RunCounts = { running: number; completed: number; cancelled: number }

export function isActionable(state: string): boolean {
  // A delivered task is work somebody can pick up, and a handoff is work a
  // person is standing in front of. Both belong in the panel's actionable set.
  return state === 'ready' || state === 'in_progress' || state === 'assigned' || state === 'awaiting_human'
}

/** pickCurrent prefers an actionable task, then the first unfinished one. */
export function pickCurrent<T extends PanelTask>(tasks: T[]): T | undefined {
  return tasks.find((t) => isActionable(t.state))
    ?? tasks.find((t) => t.state !== 'completed' && t.state !== 'skipped')
}

/** activeTaskId keeps a picked stage while it still exists, otherwise falls
 *  back to the current stage: picking never needs a second click. */
export function activeTaskId(picked: string, taskIds: string[], currentId?: string): string {
  return picked && taskIds.includes(picked) ? picked : (currentId ?? '')
}

/** bucketOf is the one place that decides what a state counts as. An unknown
 *  state still runs: dropping it from the running list would hide it entirely. */
export function bucketOf(state: string | undefined): RunBucket {
  if (state === 'completed') return 'completed'
  if (state === 'cancelled') return 'cancelled'
  return 'running'
}

/** isHistory answers "does this instance show its task history read-only?" */
export function isHistory(state: string | undefined): boolean {
  return state === 'completed' || state === 'cancelled'
}

export type BadgeSpec =
  | { label: { kind: 'i18n'; key: string }; variant: 'success' | 'outline' | 'danger' | 'secondary' }
  | { label: { kind: 'raw'; text: string }; variant: 'secondary' }

/** runBadge names a run's state. A cancelled run gets its own label instead of
 *  falling back to the "not started" one, which used to read as a live panel. */
export function runBadge(run: { state?: string; taskState?: string; taskStalled?: boolean; code?: string }): BadgeSpec {
  if (run.taskStalled) {
    return { label: { kind: 'i18n', key: 'bu.taskState.stalled' }, variant: 'danger' }
  }
  if (run.state === 'completed') {
    return { label: { kind: 'i18n', key: 'bu.taskState.completed' }, variant: 'success' }
  }
  if (run.state === 'cancelled') {
    return { label: { kind: 'i18n', key: 'bu.panel.state.cancelled' }, variant: 'outline' }
  }
  if (run.state === 'running' || run.state === 'blocked') {
    return {
      label: { kind: 'i18n', key: `bu.taskState.${run.taskState || 'pending'}` },
      variant: run.code === 'blocked' || run.code === 'awaiting_human' ? 'danger' : 'secondary',
    }
  }
  return { label: { kind: 'raw', text: run.state ?? '' }, variant: 'secondary' }
}

/** runCardSubline is the second line of a run card. A finished run carries no
 *  current task (the list answers `—` for it) and a cancelled run's reason is
 *  not a completion message, so both read from their state; a live run keeps
 *  the current stage, falling back to its reason and then to the shared
 *  placeholder (C-15). */
export function runCardSubline(
  run: { state?: string; task?: string; reason?: string },
  t: (key: string, options?: Record<string, unknown>) => string,
): string {
  if (run.state === 'completed') return t('bu.panel.card.completed')
  if (run.state === 'cancelled') return t('bu.panel.state.cancelled')
  const task = (run.task ?? '').trim()
  if (task && task !== '—') return task
  const reason = (run.reason ?? '').trim()
  if (reason) return reason
  return t('bu.panel.noTask')
}

/** fallbackFilter is the "no running instance, but history exists" rule. */
export function fallbackFilter(counts: RunCounts, filter: PanelFilter): 'completed' | 'cancelled' | null {
  if (filter !== 'running') return null
  if (counts.running > 0) return null
  if (counts.completed > 0) return 'completed'
  if (counts.cancelled > 0) return 'cancelled'
  return null
}

/** nextSelection decides which instance the right column shows once a page has
 *  settled. `cleared` marks the first page after a filter or search change: the
 *  change cleared the selection on purpose, so the list must not put the first
 *  row back. An empty page always clears — there is nothing to show. */
export function nextSelection(ids: string[], selectedRun: string, cleared: boolean): string {
  if (ids.length === 0) return ''
  if (cleared) return ''
  return ids.includes(selectedRun) ? selectedRun : ids[0]
}

/** RunSelection is the instance the right column shows, plus why it is empty.
 *  `cleared` means the reader changed the filter or the search: from then on the
 *  list must not pick a row for them, however many refreshes land first. */
export type RunSelection = { selected: string; cleared: boolean }

export const emptySelection: RunSelection = { selected: '', cleared: false }

/** afterClear is a filter or search change: drop the row and stop auto-picking. */
export function afterClear(): RunSelection {
  return { selected: '', cleared: true }
}

/** afterPick is a click on a row, or a run that was just started. */
export function afterPick(id: string): RunSelection {
  return { selected: id, cleared: false }
}

/** afterPage is what the list does once a page is on screen. It is idempotent,
 *  so a stale page, a refreshed page and a poll all settle the same way. */
export function afterPage(sel: RunSelection, ids: string[]): RunSelection {
  const selected = nextSelection(ids, sel.selected, sel.cleared)
  return selected === sel.selected ? sel : { ...sel, selected }
}

/** neverStarted is true only when no instance of any bucket exists. */
export function neverStarted(counts: RunCounts): boolean {
  return counts.running + counts.completed + counts.cancelled === 0
}

export type TaskTone = 'current' | 'done' | 'waiting' | 'off'

export function taskTone(state: string): TaskTone {
  if (state === 'ready' || state === 'in_progress') return 'current'
  if (state === 'completed' || state === 'skipped') return 'done'
  if (state === 'awaiting_review' || state === 'awaiting_feedback' || state === 'waiting_child' || state === 'awaiting_human') return 'waiting'
  return 'off'
}
