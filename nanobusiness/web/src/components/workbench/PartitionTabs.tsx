import type { Partition } from '../../lib/workbenchFilters'

type Props = {
  partition: Partition
  todoCount: number
  runCount: number
  // undefined = the cron list has not been loaded yet: the count slot keeps
  // its 2ch width and stays empty instead of showing a misleading 0 (C-19).
  cronCount?: number
  onSwitch: (partition: Partition) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

const TABS: Partition[] = ['todo', 'run', 'cron']

// Three partitions, each named and counted. A view inside the backlog is a
// different control, and the scheduled-task tab stays alongside the two work
// partitions (G-2). The count slot is rendered unconditionally so the first
// load of the cron count cannot change a tab's width (C-29).
export function PartitionTabs({ partition, todoCount, runCount, cronCount, onSwitch, t }: Props) {
  const counts: Record<Partition, number | undefined> = { todo: todoCount, run: runCount, cron: cronCount }
  return (
    <div role="tablist" aria-label={t('bu.panel.partition.label')} className="flex shrink-0 items-center gap-1">
      {TABS.map((item) => {
        const count = counts[item]
        return (
          <button
            key={item}
            role="tab"
            type="button"
            data-partition={item}
            aria-selected={partition === item}
            aria-label={
              count === undefined
                ? t(`bu.panel.partition.${item}`)
                : t('bu.panel.partition.entry', {
                    name: t(`bu.panel.partition.${item}`),
                    count,
                  })
            }
            onClick={() => onSwitch(item)}
            className={
              partition === item
                ? 'h-8 border-b-2 border-primary px-1 text-xs font-medium'
                : 'h-8 px-1 text-xs text-muted-foreground hover:text-foreground'
            }
          >
            {t(`bu.panel.partition.${item}`)}
            <span className="ml-0.5 inline-block min-w-[2ch] text-right text-[11px] text-muted-foreground">{count ?? ''}</span>
          </button>
        )
      })}
    </div>
  )
}
