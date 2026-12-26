import type { RunRow } from '../../lib/buFixtures'
import { runFlowLabel } from '../../lib/buDisplay'
import { runBadge, runCardSubline } from '../../lib/panelTasks'
import type { UiKit } from '../SelectField'

type Props = {
  ui: UiKit
  run: RunRow
  selected: boolean
  onPick: () => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// A compact two-line run card: identity, state and age on the first line, and
// a readable second line for every state — the current stage while running, a
// state-derived phrase once finished. Detailed time fields stay in the detail.
export function RunCard({ ui, run, selected, onPick, t }: Props) {
  const { Badge } = ui
  const badge = runBadge(run)
  const workflowName = runFlowLabel(run)
  return (
    <button
      type="button"
      data-run-id={run.id}
      data-run-state={run.state}
      data-selected={selected ? 'true' : 'false'}
      onClick={onPick}
      className={'flex w-full flex-col gap-0.5 border-b px-3 py-1.5 text-left ' + (selected ? 'bg-primary-weak' : 'hover:bg-accent/40')}
    >
      <span data-run-line="top" className="flex items-center gap-2">
        <span className="truncate text-sm font-medium">{workflowName}</span>
        <span className="shrink-0 font-mono text-xs text-muted-foreground">{run.id.slice(-8)}</span>
        <Badge variant={badge.variant} className={run.state === 'cancelled' ? 'opacity-70' : undefined}>
          {badge.label.kind === 'i18n' ? t(badge.label.key) : badge.label.text}
        </Badge>
        <span data-run-time="" className="ml-auto shrink-0 truncate text-xs text-muted-foreground">{run.age}</span>
      </span>
      <span data-run-line="bottom" className="truncate text-sm font-medium">{runCardSubline(run, t)}</span>
    </button>
  )
}
