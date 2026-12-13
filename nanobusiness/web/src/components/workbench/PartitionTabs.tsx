import type { Partition } from '../../lib/workbenchFilters'

type Props = {
  partition: Partition
  todoCount: number
  runCount: number
  onSwitch: (partition: Partition) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

const TABS: Partition[] = ['todo', 'run']

// Two partitions, each named and counted. A view inside the backlog is a
// different control: this one never grows a third tab (N-8).
export function PartitionTabs({ partition, todoCount, runCount, onSwitch, t }: Props) {
  const counts: Record<Partition, number> = { todo: todoCount, run: runCount }
  return (
    <div role="tablist" aria-label={t('bu.panel.partition.label')} className="flex gap-1 border-b px-2">
      {TABS.map((item) => (
        <button
          key={item}
          role="tab"
          type="button"
          data-partition={item}
          aria-selected={partition === item}
          aria-label={t('bu.panel.partition.entry', {
            name: t(`bu.panel.partition.${item}`),
            count: counts[item],
          })}
          onClick={() => onSwitch(item)}
          className={
            partition === item
              ? 'border-b-2 border-primary px-3 py-1.5 text-sm font-medium'
              : 'px-3 py-1.5 text-sm text-muted-foreground hover:text-foreground'
          }
        >
          {t(`bu.panel.partition.${item}`)}
          <span className="ml-1 text-xs text-muted-foreground">{counts[item]}</span>
        </button>
      ))}
    </div>
  )
}
