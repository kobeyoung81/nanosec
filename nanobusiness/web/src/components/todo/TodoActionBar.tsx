import { actionButtons } from '../../lib/todoEvidence'

type Props = {
  allowed: string[]
  busy?: boolean
  onAction: (action: string) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

const TONE: Record<string, string> = {
  primary: 'bg-primary text-primary-foreground',
  danger: 'bg-red-600 text-white',
  outline: 'border border-border',
}

// The bar renders allowed_actions and nothing else: the server decides what this
// person may press, so the UI never has to guess a rule.
export function TodoActionBar({ allowed, busy, onAction, t }: Props) {
  const buttons = actionButtons(allowed)
  if (buttons.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('bu.todo.readOnly')}</p>
  }
  return (
    <div className="flex flex-wrap gap-2">
      {buttons.map((button) => (
        <button
          key={button.action}
          type="button"
          disabled={busy}
          onClick={() => onAction(button.action)}
          className={`rounded-md px-2.5 py-1.5 text-sm disabled:opacity-50 ${TONE[button.tone]}`}
        >
          {t(button.labelKey)}
        </button>
      ))}
    </div>
  )
}
