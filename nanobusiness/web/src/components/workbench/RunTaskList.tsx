import type { PanelContext } from '../../contract'
import type { InstanceTask } from '../../lib/buApi'
import { taskStateLabel } from '../../lib/buStatus'
import type { UiKit } from '../SelectField'
import { TaskProcess } from '../TaskProcess'

type Props = {
  ctx: PanelContext
  ui: UiKit
  tasks: InstanceTask[]
  titleByKey: Map<string, string>
  currentId?: string
  activeId: string
  workflowId?: string
  onPick: (taskId: string) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The run's task list, shared by running and finished runs: every task is
// shown (no filtering), each row names the task, its key, state, assignee and
// update time, picks the task detail on click and keeps its own process entry.
// The height is capped so a long flow leaves the task detail near the top.
export function RunTaskList({
  ctx, ui, tasks, titleByKey, currentId, activeId, workflowId, onPick, t,
}: Props) {
  const { Badge } = ui
  return (
    <ul data-run-tasks="" className="max-h-72 overflow-y-auto rounded-md border">
      {tasks.map((task) => (
        <li
          key={task.id}
          data-run-task={task.key}
          data-task-state={task.state}
          data-task-current={task.id === currentId ? 'true' : undefined}
          className="flex items-start gap-2 border-b px-2 py-1.5 last:border-b-0"
        >
          <button
            type="button"
            data-run-task-pick={task.key}
            aria-pressed={task.id === activeId}
            onClick={() => onPick(task.id)}
            className="flex min-w-0 flex-1 flex-col gap-0.5 text-left"
          >
            <span className="flex flex-wrap items-center gap-2">
              <span data-run-task-name="" className="truncate text-sm">{titleByKey.get(task.key) || task.key}</span>
              <span data-run-task-key="" className="shrink-0 font-mono text-xs text-muted-foreground">{task.key}</span>
              <Badge variant={task.stalled ? 'danger' : task.state === 'completed' ? 'success' : 'secondary'}>
                {t(taskStateLabel(task.state, task.stalled))}
              </Badge>
            </span>
            <span className="flex flex-wrap gap-x-2 text-[11px] text-muted-foreground">
              <span data-run-task-assignee="">{task.assignee ? task.assignee.replace(/^u:/, '').slice(0, 8) : '—'}</span>
              <span data-run-task-updated="">{task.updated_at?.slice(0, 16).replace('T', ' ') ?? '—'}</span>
            </span>
          </button>
          <TaskProcess
            ctx={ctx}
            taskId={task.id}
            workflowId={workflowId}
            agentId={task.assignee?.startsWith('agent:') ? task.assignee.slice(6) : undefined}
          />
        </li>
      ))}
    </ul>
  )
}
