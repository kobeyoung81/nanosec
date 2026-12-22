import type { ApiUnit } from '../../lib/todoApi'
import { SelectField, type UiKit } from '../SelectField'

type Props = {
  ui: UiKit
  units: ApiUnit[]
  selected?: ApiUnit
  // disabled is set on the cron partition: scheduled tasks belong to the
  // account, so switching the unit has no effect there (C-19, T-08).
  disabled?: boolean
  onSelect: (unit: ApiUnit) => void
  onManage: (unit: ApiUnit) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// The unit selector is the panel's global filter, so it comes before the
// partition tabs in the DOM: keyboard order follows the screen (NFR-4).
export function UnitSelect({ ui, units, selected, disabled, onSelect, onManage, t }: Props) {
  if (units.length === 0) {
    return <p className="p-2 text-xs text-muted-foreground">{t('bu.panel.unit.none')}</p>
  }
  const options = units.map((unit) => ({
    value: `${unit.org_id}/${unit.bu_id}`,
    label: unit.name || unit.bu_id,
  }))
  return (
    <div className="flex flex-wrap items-center gap-2">
      <span className="text-xs text-muted-foreground">{t('bu.panel.unit.label')}</span>
      <SelectField
        ui={ui}
        data-unit-select=""
        className="w-44"
        ariaLabel={t('bu.panel.unit.label')}
        placeholder={disabled ? t('bu.cron.unitDisabled') : t('bu.panel.unit.label')}
        disabled={disabled}
        value={selected ? `${selected.org_id}/${selected.bu_id}` : ''}
        options={options}
        onChange={(value) => {
          const found = units.find((u) => `${u.org_id}/${u.bu_id}` === value)
          if (found) onSelect(found)
        }}
      />
      {selected && !disabled ? (
        <ui.Button
          data-manage=""
          size="sm"
          variant="outline"
          onClick={() => onManage(selected)}
        >
          {t('bu.panel.manage')}
        </ui.Button>
      ) : null}
      {selected && !selected.home && !disabled ? (
        <span className="text-xs text-muted-foreground">{t('bu.panel.crossOrg')}</span>
      ) : null}
    </div>
  )
}
