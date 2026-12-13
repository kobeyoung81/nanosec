// The instance API calls a task's key `task_key`; the panel reads `key`.
//
// This is the one place that translation happens, so a run's task chips show
// the key and the title lookup (which is keyed by task id in the definition)
// works (AC-44). Keeping it pure lets the mapping be tested without a DOM or a
// network stub.

export type RawInstanceTask = {
  id: string
  task_key?: string
  key?: string
  state: string
  outcome?: string
  assignee?: string
  updated_at?: string
}

export type InstanceTaskRow = Omit<RawInstanceTask, 'task_key'> & {
  key: string
  updated_at: string
}

export function taskKey(task: RawInstanceTask): string {
  return task.key ?? task.task_key ?? ''
}

export function withTaskKeys(tasks: RawInstanceTask[] | undefined): InstanceTaskRow[] {
  return (tasks ?? []).map((task) => ({
    ...task,
    key: taskKey(task),
    updated_at: task.updated_at ?? '',
  }))
}
