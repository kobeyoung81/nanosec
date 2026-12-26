import type { ApiUnit } from '../../lib/todoApi'
import type { Partition } from '../../lib/workbenchFilters'
import type { UiKit } from '../SelectField'

type Props = {
  ui: UiKit
  partition: Partition
  unit?: ApiUnit
  query: string
  onQuery: (value: string) => void
  onEnter: () => void
  onNew: () => void
  onManage: () => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The right-hand group of the header's first row: manage (backlog page), the
// one plus that takes the current partition's new action, and the shared
// search box — search is always rightmost and takes the remaining width, with
// a 64px floor so the worst-case English row still fits (L-2).
const ACTIONS_CLASS = 'flex min-w-[136px] flex-1 items-center justify-end gap-1'

export function WorkbenchActions({
  ui, partition, unit, query, onQuery, onEnter, onNew, onManage, t,
}: Props) {
  const placeholderKey =
    partition === 'todo'
      ? 'bu.panel.todo.search'
      : partition === 'run'
        ? 'bu.panel.run.search'
        : 'bu.panel.cron.search'
  const newKey =
    partition === 'todo'
      ? 'bu.panel.todo.new'
      : partition === 'run'
        ? 'bu.panel.start'
        : 'bu.cron.new'
  return (
    <div data-workbench-actions="" className={ACTIONS_CLASS}>
      {unit && unit.home ? (
        <ui.Button
          data-manage=""
          size="icon"
          variant="outline"
          className="h-8 w-8 shrink-0"
          aria-label={t('bu.panel.manage')}
          title={t('bu.panel.manage')}
          onClick={onManage}
        >
          <span aria-hidden="true">↗</span>
        </ui.Button>
      ) : null}
      <ui.Button
        data-workbench-new=""
        size="icon"
        variant="outline"
        className="h-8 w-8 shrink-0"
        aria-label={t(newKey)}
        title={t(newKey)}
        onClick={onNew}
      >
        <span aria-hidden="true">＋</span>
      </ui.Button>
      <input
        data-workbench-search=""
        value={query}
        onChange={(event) => onQuery(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === 'Enter') onEnter()
        }}
        placeholder={t(placeholderKey)}
        aria-label={t(placeholderKey)}
        className="h-8 min-w-[64px] max-w-[240px] flex-1 rounded-md border bg-background px-2 text-xs"
      />
    </div>
  )
}
