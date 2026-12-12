import type { ApiUnit } from '../../lib/todoApi'
import { unitLabel } from '../../lib/todoEvidence'

type Props = {
  units: ApiUnit[]
  selected?: { org: string; bu: string }
  onSelect: (unit: ApiUnit) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The picker is the entry point E-1 asks for: a member reaches a unit their
// account does not own through this list, and the role says what they may do.
export function UnitPicker({ units, selected, onSelect, t }: Props) {
  if (units.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('bu.todo.unit.none')}</p>
  }
  return (
    <nav aria-label={t('bu.todo.unit.label')} className="flex flex-wrap gap-2">
      {units.map((unit) => {
        const active = selected?.org === unit.org_id && selected?.bu === unit.bu_id
        return (
          <button
            key={`${unit.org_id}/${unit.bu_id}`}
            type="button"
            aria-pressed={active}
            onClick={() => onSelect(unit)}
            className={
              active
                ? 'rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground'
                : 'rounded-md border border-border px-3 py-1.5 text-sm hover:bg-accent'
            }
          >
            {unitLabel(unit)}
            <span className="ml-2 text-xs opacity-70">{t(`bu.todo.role.${unit.role}`)}</span>
          </button>
        )
      })}
    </nav>
  )
}
