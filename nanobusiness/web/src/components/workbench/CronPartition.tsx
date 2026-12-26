import { useState } from 'react'
import type { ApiAgentRef, CronTask } from '../../lib/cronApi'
import { agentLabel, formatRun, scheduleLabel } from '../../lib/cronApi'
import { groupCronTasks } from '../../lib/cronGroups'
import type { UiKit } from '../SelectField'

type Props = {
  ui?: UiKit
  tasks: CronTask[]
  agents: ApiAgentRef[]
  selectedId?: string
  loading?: boolean
  onPick: (task: CronTask) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The scheduled-task list (left column): the account's tasks grouped by their
// target agent, with no unit filter — the cron partition never reads the unit
// selector (G-2, AC-16). Every group starts expanded; collapsing is component
// state only, so a reload starts from all-open again (T-10).
export function CronPartition({ tasks, agents, selectedId, loading, onPick, t }: Props) {
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({})
  const groups = groupCronTasks(tasks, agents)
  return (
    <div data-cron-partition="" className="flex min-h-0 flex-1 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto">
        {!loading && tasks.length === 0 ? (
          <div data-cron-empty="" className="flex flex-col items-start gap-2 p-4 text-xs text-muted-foreground">
            <span>{t('bu.cron.empty')}</span>
          </div>
        ) : null}
        {groups.map((group) => {
          const open = !collapsed[group.agentId]
          const name = group.agentId ? group.label : t('bu.cron.group.unknown')
          return (
            <section key={group.agentId}>
              <button
                type="button"
                data-cron-group={group.agentId}
                aria-expanded={open}
                aria-label={t('bu.cron.group.label', { name, count: group.tasks.length })}
                onClick={() =>
                  setCollapsed((current) => ({ ...current, [group.agentId]: !current[group.agentId] }))
                }
                className="flex w-full items-center gap-1.5 bg-muted px-2 py-1.5 text-left text-xs font-medium"
              >
                <span aria-hidden="true">{open ? '▾' : '▸'}</span>
                <span data-cron-group-name="">{name}</span>
                <span data-cron-group-count="" className="ml-auto text-muted-foreground">{group.tasks.length}</span>
              </button>
              {open
                ? group.tasks.map((task) => {
                    const agent = agents.find((a) => a.id === task.agent_id)
                    const selected = task.id === selectedId
                    return (
                      <button
                        key={task.id}
                        type="button"
                        data-cron-row={task.id}
                        data-cron-enabled={task.enabled ? 'true' : 'false'}
                        aria-pressed={selected}
                        onClick={() => onPick(task)}
                        className={
                          selected
                            ? 'flex min-h-[56px] w-full flex-col gap-1 border-b border-l-2 border-l-primary bg-accent/40 px-3 py-2.5 text-left'
                            : 'flex min-h-[56px] w-full flex-col gap-1 border-b px-3 py-2.5 text-left hover:bg-accent/20'
                        }
                      >
                        <span data-cron-row-name="" className="truncate text-sm font-medium">
                          {task.name}
                        </span>
                        <span data-cron-row-agent="" className="text-xs text-muted-foreground">
                          {agentLabel(agent, task.agent_id)}
                        </span>
                        <span className="flex flex-wrap gap-x-2 text-xs text-muted-foreground">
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
                  })
                : null}
            </section>
          )
        })}
      </div>
    </div>
  )
}
