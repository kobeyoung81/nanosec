// The three-partition workbench's pure state.
//
// A partition switch may only change `partition`: nothing else here is derived
// from it, which is what keeps "switching does not refetch" (AC-40/41) a
// property of the shape rather than of a component's effect deps. The cron
// partition is account-wide and never reads the unit selector.

export type Partition = 'todo' | 'run' | 'cron'
export type TodoView = 'default' | 'triage' | 'transferred'

export type TodoConditions = {
  view: TodoView
  state: string[]
  // Priority is a backlog-only condition: the run partition keeps it but never
  // applies it, and `runQuery` does not read it (FR-20).
  priority: string[]
}

/** ALL_VALUE is the select sentinel for "no condition": Radix SelectItem
 *  refuses an empty value, and the query builder omits the parameter. */
export const ALL_VALUE = 'all'

export function stateFilterValue(state: string[]): string {
  return state[0] ?? ALL_VALUE
}

export function stateFromFilterValue(value: string): string[] {
  return value === ALL_VALUE ? [] : [value]
}

export type RunState = 'running' | 'completed' | 'cancelled' | 'all'
export type RunConditions = { state: RunState }

export type WorkbenchState = {
  partition: Partition
  keyword: string
  todo: TodoConditions
  run: RunConditions
}

export function defaultTodoConditions(view: TodoView = 'default'): TodoConditions {
  return { view, state: [], priority: [] }
}

export function defaultWorkbenchState(): WorkbenchState {
  return { partition: 'todo', keyword: '', todo: defaultTodoConditions(), run: { state: 'running' } }
}

export function switchPartition(s: WorkbenchState, p: Partition): WorkbenchState {
  return { ...s, partition: p }
}

/** clearCurrent resets the keyword and the current partition's conditions only:
 *  the other partition keeps what was chosen there, and so does the partition
 *  itself (C-16). */
export function clearCurrent(s: WorkbenchState, partition: Partition): WorkbenchState {
  if (partition === 'todo') return { ...s, keyword: '', todo: defaultTodoConditions('default') }
  if (partition === 'run') return { ...s, keyword: '', run: { state: 'running' } }
  return { ...s, keyword: '' }
}

export function todoQuery(s: WorkbenchState): Record<string, string> {
  const q: Record<string, string> = { view: s.todo.view }
  if (s.todo.state.length) q.state = s.todo.state.join(',')
  if (s.todo.priority.length) q.priority = s.todo.priority.join(',')
  const keyword = s.keyword.trim()
  if (keyword) q.q = keyword
  return q
}

export function runQuery(s: WorkbenchState): Record<string, string> {
  const q: Record<string, string> = {}
  if (s.run.state !== 'all') q.state = s.run.state
  const keyword = s.keyword.trim()
  if (keyword) q.q = keyword
  return q
}

/** The triage view is owner/triage only; a member still sees the default and
 *  the handed-over views (FR-17). */
export function visibleViews(role: string): TodoView[] {
  if (role === 'owner' || role === 'triage') return ['default', 'triage', 'transferred']
  return ['default', 'transferred']
}
