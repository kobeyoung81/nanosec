import type { ApiUnit } from '../../lib/todoApi'

type Props = {
  units: ApiUnit[]
  selected?: ApiUnit
  onSelect: (unit: ApiUnit) => void
  onManage: (unit: ApiUnit) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The unit selector is the panel's global filter, so it comes before the
// partition tabs in the DOM: keyboard order follows the screen (NFR-4).
export function UnitSelect({ units, selected, onSelect, onManage, t }: Props) {
  if (units.length === 0) {
    return <p className="p-2 text-xs text-muted-foreground">{t('bu.panel.unit.none')}</p>
  }
  return (
    <div className="flex flex-wrap items-center gap-2 border-b px-2 py-1.5">
      <label className="flex items-center gap-1 text-xs text-muted-foreground">
        <span>{t('bu.panel.unit.label')}</span>
        <select
          data-unit-select=""
          className="h-8 rounded-md border bg-background px-2 text-xs text-foreground"
          value={selected ? `${selected.org_id}/${selected.bu_id}` : ''}
          onChange={(event) => {
            const found = units.find((u) => `${u.org_id}/${u.bu_id}` === event.target.value)
            if (found) onSelect(found)
          }}
        >
          {units.map((unit) => (
            <option key={`${unit.org_id}/${unit.bu_id}`} value={`${unit.org_id}/${unit.bu_id}`}>
              {unit.name || unit.bu_id}
            </option>
          ))}
        </select>
      </label>
      {selected ? (
        <button
          type="button"
          data-manage=""
          className="text-xs text-primary underline"
          onClick={() => onManage(selected)}
        >
          {t('bu.panel.manage')}
        </button>
      ) : null}
      {selected && !selected.home ? (
        <span className="text-xs text-muted-foreground">{t('bu.panel.crossOrg')}</span>
      ) : null}
    </div>
  )
}
