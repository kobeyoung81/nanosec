import type { ApiStats } from '../../lib/todoApi'
import { statsExclusions, statsRows } from '../../lib/todoData'
import { statusLabelKey } from '../../lib/todoStatus'

type Props = {
  stats: ApiStats
  onOpenList: (archived: 'include') => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The archive is a separate row on purpose: the total includes it, the state
// buckets do not, and the link to the list says which filter it used. The
// default-list line reconciles the two counts on screen.
export function TodoStats({ stats, onOpenList, t }: Props) {
  const rows = statsRows(stats)
  const exclusions = statsExclusions(stats)
  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center gap-4">
        <p className="text-2xl font-semibold">{stats.total}</p>
        <p className="text-sm text-muted-foreground">{t('bu.todo.stat.total')}</p>
        <button type="button" className="text-sm text-primary underline" onClick={() => onOpenList('include')}>
          {t('bu.todo.stat.openList')}
        </button>
      </div>
      <p className="text-sm text-muted-foreground">
        {t('bu.todo.stat.defaultDiff', {
          total: stats.total,
          done: exclusions.done,
          reviewed: exclusions.reviewed,
          archived: exclusions.archived,
          default: exclusions.defaultList,
        })}
      </p>
      <p className="text-sm">
        {t('bu.todo.stat.archived')}: <span className="font-medium">{stats.archived}</span>
      </p>
      <table className="w-full text-sm">
        <thead>
          <tr className="text-left text-muted-foreground">
            <th className="py-1">{t('bu.todo.stat.dimension')}</th>
            <th className="py-1">{t('bu.todo.stat.value')}</th>
            <th className="py-1 text-right">{t('bu.todo.stat.count')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => {
            return (
              <tr key={row.key} className="border-t border-border">
                <td className="py-1">{t(row.labelKey)}</td>
                <td className="py-1">
                  {row.dimension === 'status' ? t(statusLabelKey(row.value)) : row.value || t('bu.todo.stat.empty')}
                </td>
                <td className="py-1 text-right">{row.count}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </section>
  )
}
