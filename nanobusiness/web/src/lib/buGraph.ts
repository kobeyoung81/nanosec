// The definition graph, computed from the published spec.
//
// The engine never traverses this: the transitions are the truth and this is a
// projection for reading and for the static checks. A cycle is allowed in the
// definition (revise edges), so the ranking below is a longest-path pass with a
// cycle guard rather than a topological sort that would drop nodes.
//
// The layout is a swimlane: one row per role, tasks in execution order inside
// the row. A long pipeline grows vertically, not horizontally, so the picture
// stays readable without zooming out.

export type GraphTask = { key: string; title: string; role: string }
export type GraphTransition = { id: string; from: string; to: string }
export type GraphNode = { key: string; label: string; level: number; role: string; index: number }
export type GraphEdge = { id: string; from: string; to: string }

export type Graph = { nodes: GraphNode[]; edges: GraphEdge[]; roles: string[]; maxPerRole: number }

/** buildGraph ranks the tasks, then groups them into role swimlanes. */
export function buildGraph(tasks: GraphTask[], transitions: GraphTransition[]): Graph {
  const keys = new Set(tasks.map((t) => t.key))
  const edges: GraphEdge[] = transitions
    .filter((t) => keys.has(t.from) && (keys.has(t.to) || t.to === '$end' || t.to === 'end'))
    .map((t) => ({ id: t.id, from: t.from, to: t.to }))

  const incoming = new Map<string, number>()
  for (const key of keys) incoming.set(key, 0)
  for (const edge of edges) {
    if (incoming.has(edge.to)) incoming.set(edge.to, (incoming.get(edge.to) ?? 0) + 1)
  }

  const level = new Map<string, number>()
  const queue = [...keys].filter((k) => (incoming.get(k) ?? 0) === 0)
  // A definition with no entry (all in a cycle) still needs a first column.
  if (queue.length === 0 && keys.size > 0) queue.push([...keys][0])
  for (const key of queue) level.set(key, 0)
  // The guard is the number of tasks plus one: a longest path can never take
  // more steps than there are nodes, and a cycle stops instead of spinning.
  const maxSteps = keys.size + 1
  let steps = 0
  while (queue.length > 0 && steps < maxSteps * keys.size) {
    steps += 1
    const key = queue.shift() as string
    const base = level.get(key) ?? 0
    for (const edge of edges) {
      if (edge.from !== key || !keys.has(edge.to)) continue
      const next = Math.max(level.get(edge.to) ?? 0, base + 1)
      if ((level.get(edge.to) ?? -1) < next) {
        level.set(edge.to, next)
        queue.push(edge.to)
      }
    }
  }
  for (const key of keys) if (!level.has(key)) level.set(key, 0)

  // Roles appear in the order their first task runs; a role with no tasks is
  // not a lane.
  const byRole = new Map<string, GraphTask[]>()
  for (const task of tasks) {
    const role = task.role || '—'
    const list = byRole.get(role) ?? []
    list.push(task)
    byRole.set(role, list)
  }
  const roles = [...byRole.keys()].sort((a, b) => {
    const la = Math.min(...byRole.get(a)!.map((t) => level.get(t.key) ?? 0))
    const lb = Math.min(...byRole.get(b)!.map((t) => level.get(t.key) ?? 0))
    return la === lb ? a.localeCompare(b) : la - lb
  })

  const nodes: GraphNode[] = []
  let maxPerRole = 0
  for (const role of roles) {
    const list = [...byRole.get(role)!].sort((a, b) => {
      const la = level.get(a.key) ?? 0
      const lb = level.get(b.key) ?? 0
      return la === lb ? a.key.localeCompare(b.key) : la - lb
    })
    maxPerRole = Math.max(maxPerRole, list.length)
    list.forEach((task, index) => {
      nodes.push({
        key: task.key,
        label: task.title || task.key,
        level: level.get(task.key) ?? 0,
        role,
        index,
      })
    })
  }
  return { nodes, edges, roles, maxPerRole }
}
