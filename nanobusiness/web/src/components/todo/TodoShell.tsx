import type { ReactNode } from 'react'
import type { ApiUnit } from '../../lib/todoApi'
import { UnitPicker } from './UnitPicker'

export type TodoTab = 'default' | 'triage' | 'transferred' | 'batches' | 'stats' | 'members'

export const TODO_TABS: TodoTab[] = ['default', 'triage', 'transferred', 'batches', 'stats', 'members']

type Props = {
  units: ApiUnit[]
  selected?: { org: string; bu: string }
  onSelect: (unit: ApiUnit) => void
  tab: TodoTab
  onTab: (tab: TodoTab) => void
  error?: string
  children: ReactNode
  t: (key: string, options?: Record<string, unknown>) => string
}

// The frame: one unit at a time, one section at a time, and the error line the
// service's code renders into. The page below owns the data.
export function TodoShell({ units, selected, onSelect, tab, onTab, error, children, t }: Props) {
  return (
    <div className="space-y-4 p-4" data-todo-page>
      <header className="space-y-2">
        <h1 className="text-xl font-semibold">{t('bu.todo.title')}</h1>
        <p className="text-sm text-muted-foreground">{t('bu.todo.subtitle')}</p>
        <UnitPicker units={units} selected={selected} onSelect={onSelect} t={t} />
      </header>

      <nav role="tablist" aria-label={t('bu.todo.tabs.label')} className="flex flex-wrap gap-1 border-b border-border">
        {TODO_TABS.map((item) => (
          <button
            key={item}
            role="tab"
            type="button"
            aria-selected={tab === item}
            onClick={() => onTab(item)}
            className={
              tab === item
                ? 'border-b-2 border-primary px-3 py-1.5 text-sm font-medium'
                : 'px-3 py-1.5 text-sm text-muted-foreground hover:text-foreground'
            }
          >
            {t(`bu.todo.tab.${item}`)}
          </button>
        ))}
      </nav>

      {error ? (
        <p role="alert" className="rounded border border-red-300 bg-red-50 px-3 py-2 text-sm text-red-800 dark:bg-red-950/40 dark:text-red-200">
          {error}
        </p>
      ) : null}

      {children}
    </div>
  )
}
