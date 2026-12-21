import type { InstanceTask } from '../../lib/buApi'
import { isActionable, taskTone, type TaskTone } from '../../lib/panelTasks'

type Props = {
  tasks: InstanceTask[]
  titleByKey: Map<string, string>
  currentId?: string
  selectedId: string
  onPick: (taskId: string) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

const TONE_CLASS: Record<TaskTone, string> = {
  current: 'bg-primary text-primary-foreground',
  done: 'bg-muted text-muted-foreground',
  waiting: 'bg-accent text-accent-foreground',
  off: 'bg-muted/50 text-muted-foreground',
}

// The stage strip at the bottom of the run detail: arrow steps showing task
// names only, the current and picked stage marked, a click switches the detail.
export function StageStrip({ tasks, titleByKey, currentId, selectedId, onPick, t }: Props) {
  return (
    <div
      data-task-strip=""
      aria-label={t('bu.panel.stage.label')}
      className="flex shrink-0 items-stretch gap-px border-t bg-background px-2 py-1.5"
    >
      {tasks.map((task) => {
        const label = titleByKey.get(task.key) || t('bu.panel.task.untitled')
        const selected = task.id === selectedId
        return (
          <button
            key={task.id}
            type="button"
            data-task-chip={task.key}
            data-task-current={task.id === currentId ? 'true' : undefined}
            data-task-actionable={isActionable(task.state) ? 'true' : 'false'}
            aria-current={selected ? 'step' : undefined}
            onClick={() => onPick(task.id)}
            title={label}
            className={'h-7 min-w-0 flex-1 truncate px-2 text-xs ' + TONE_CLASS[taskTone(task.state)] + (selected ? ' font-semibold' : '')}
            style={{ clipPath: 'polygon(0 0, calc(100% - 6px) 0, 100% 50%, calc(100% - 6px) 100%, 0 100%, 6px 50%)' }}
          >
            {label}
          </button>
        )
      })}
    </div>
  )
}
