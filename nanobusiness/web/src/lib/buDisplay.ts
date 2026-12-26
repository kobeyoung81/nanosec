// Reading helpers for the read-only pages: a name leads, an id backs it up.
//
// The same fallback was written four different ways across the console (`||`,
// `?? ''`, no fallback at all). Putting the three shapes here makes the
// behaviour one thing to assert: a blank name always falls back to the id, and
// a transition table can look a task id up without going blank on `$end`.

/** labelOf prefers a non-blank name and falls back to the id. */
export function labelOf(name?: string | null, id?: string | null): string {
  const trimmed = (name ?? '').trim()
  return trimmed || (id ?? '').trim()
}

/** taskLabel resolves a task id to its label; `$end` stays literal. */
export function taskLabel(tasks: { id: string; title?: string }[], id?: string | null): string {
  if (!id) return '—'
  if (id === '$end') return '$end'
  const task = tasks.find((t) => t.id === id)
  return task ? labelOf(task.title, id) : id
}

/** runFlowLabel names a run's workflow, falling back to the workflow id. */
export function runFlowLabel(run: { workflowName?: string; flow?: string }): string {
  return labelOf(run.workflowName, run.flow)
}
