// The list filter: the one structure that turns controls into a query string.
//
// The statistics page links to the list with archived=include and the list
// clears back to the same defaults, so "statistics == the list under the same
// filter" stays true on screen as well as in the service.

export type ArchivedMode = 'exclude' | 'only' | 'include'

export type TodoSort = 'default' | 'priority'

export type TodoFilter = {
  view: string
  status: string[]
  type: string[]
  source: string[]
  assignee: string[]
  // Priority is the backlog's own condition: the tasks partition keeps its own
  // state filter instead, so the two never share a value (FR-20).
  priority: string[]
  sort: TodoSort
  keyword: string
  archived: ArchivedMode
}

export function defaultFilter(view = 'default'): TodoFilter {
  return {
    view, status: [], type: [], source: [], assignee: [],
    priority: [], sort: 'default', keyword: '', archived: 'exclude',
  }
}

export function isFilterEmpty(f: TodoFilter): boolean {
  return (
    f.status.length === 0 &&
    f.type.length === 0 &&
    f.source.length === 0 &&
    f.assignee.length === 0 &&
    f.priority.length === 0 &&
    f.sort === 'default' &&
    f.keyword.trim() === '' &&
    f.archived === 'exclude'
  )
}

export function filterToQuery(f: TodoFilter): Record<string, string> {
  const q: Record<string, string> = { view: f.view }
  if (f.status.length) q.state = f.status.join(',')
  if (f.type.length) q.type = f.type.join(',')
  if (f.source.length) q.source = f.source.join(',')
  if (f.assignee.length) q.assignee = f.assignee.join(',')
  if (f.priority.length) q.priority = f.priority.join(',')
  if (f.sort !== 'default') q.sort = f.sort
  if (f.keyword.trim()) q.q = f.keyword.trim()
  if (f.archived !== 'exclude') q.archived = f.archived
  return q
}

export function clearFilter(f: TodoFilter): TodoFilter {
  return defaultFilter(f.view)
}

// statsFilter is what the statistics view counts: the same conditions, with the
// archive included and shown apart.
export function statsFilter(): TodoFilter {
  return { ...defaultFilter(), archived: 'include' }
}

export function toggleValue(list: string[], value: string): string[] {
  return list.includes(value) ? list.filter((v) => v !== value) : [...list, value]
}

// defaultHidesFinished mirrors the service's todo.DefaultHidesFinished: only
// the default view with no explicit state and archived=exclude drops finished
// rows. A keyword or priority does not lift it.
export function defaultHidesFinished(view: string, status: string[], archived: ArchivedMode): boolean {
  return view === 'default' && status.length === 0 && archived === 'exclude'
}

// listEmptyKey picks the sentence a 0-row list shows: the default view's own
// hint when finished rows are hidden, the plain "no todos yet" otherwise.
export function listEmptyKey(view: string, status: string[], archived: ArchivedMode): string {
  return defaultHidesFinished(view, status, archived) ? 'bu.todo.emptyHidden' : 'bu.todo.empty'
}
