import type { UiKit } from '../SelectField'

type Props = {
  ui: UiKit
  value: string
  onChange: (value: string) => void
  onEnter: () => void
  placeholder: string
  canStart: boolean
  onStart: () => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The left column's search row: one shared keyword box, plus the workflow
// start entry only on the runs partition where it belongs.
export function SearchRow({ ui, value, onChange, onEnter, placeholder, canStart, onStart, t }: Props) {
  return (
    <div className="flex items-center gap-1.5 border-b px-2 py-1.5">
      <input
        data-workbench-search=""
        value={value}
        onChange={(event) => onChange(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === 'Enter') onEnter()
        }}
        placeholder={placeholder}
        className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs"
      />
      {canStart ? (
        <ui.Button
          data-bu-start=""
          size="icon"
          variant="outline"
          className="h-8 w-8 shrink-0"
          aria-label={t('bu.panel.start')}
          title={t('bu.panel.start')}
          onClick={onStart}
        >
          ＋
        </ui.Button>
      ) : null}
    </div>
  )
}
