import type { ApiAgentRef, CronTask } from '../../lib/cronApi'
import { agentLabel, formatRun, scheduleLabel } from '../../lib/cronApi'
import type { UiKit } from '../SelectField'

type Props = {
  ui: UiKit
  tasks: CronTask[]
  agents: ApiAgentRef[]
  selectedId?: string
  loading?: boolean
  onPick: (task: CronTask) => void
  onCreateNew: () => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The scheduled-task list (left column): the account's tasks, with no unit
// filter — the cron partition never reads the unit selector (G-2, AC-16).
export function CronPartition({ ui, tasks, agents, selectedId, loading, onPick, onCreateNew, t }: Props) {
  return (
    <div data-cron-partition="" className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center justify-between border-b px-2 py-1.5">
        <span className="text-xs font-medium">{t('bu.cron.col.name')}</span>
        <ui.Button data-cron-new="" size="sm" variant="outline" onClick={onCreateNew}>
          {t('bu.cron.new')}
        </ui.Button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {!loading && tasks.length === 0 ? (
          <div data-cron-empty="" className="flex flex-col items-start gap-2 p-4 text-xs text-muted-foreground">
            <span>{t('bu.cron.empty')}</span>
            <ui.Button data-cron-empty-new="" size="sm" variant="outline" onClick={onCreateNew}>
              {t('bu.cron.new')}
            </ui.Button>
          </div>
        ) : null}
        {tasks.map((task) => {
          const agent = agents.find((a) => a.id === task.agent_id)
          const selected = task.id === selectedId
          return (
            <button
              key={task.id}
              type="button"
              data-cron-row={task.id}
              data-cron-enabled={task.enabled ? 'true' : 'false'}
              onClick={() => onPick(task)}
              className={
                selected
                  ? 'flex w-full flex-col gap-0.5 border-b border-l-2 border-l-primary bg-accent/40 px-2 py-1.5 text-left'
                  : 'flex w-full flex-col gap-0.5 border-b px-2 py-1.5 text-left hover:bg-accent/20'
              }
            >
              <span data-cron-row-name="" className="truncate text-xs font-medium">
                {task.name}
              </span>
              <span className="flex flex-wrap gap-x-2 text-[11px] text-muted-foreground">
                <span data-cron-row-agent="">{agentLabel(agent, task.agent_id)}</span>
                <span data-cron-row-schedule="">{scheduleLabel(task.schedule, t)}</span>
                <span data-cron-row-enabled="">{task.enabled ? t('bu.cron.enable') : t('bu.cron.disable')}</span>
                <span data-cron-row-last="">
                  {t('bu.cron.col.last')} {formatRun(task.state.last_run_at_ms, t)}
                </span>
                <span data-cron-row-next="">
                  {t('bu.cron.col.next')} {formatRun(task.state.next_run_at_ms, t)}
                </span>
              </span>
            </button>
          )
        })}
      </div>
    </div>
  )
}
