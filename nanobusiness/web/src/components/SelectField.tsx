// One shared select for the business plugin's own screens.
//
// The shell injects its Radix-based Select suite through ctx.ui; every dropdown
// in the workbench panel and the backlog management page goes through this
// wrapper so the trigger height, type size and option list cannot drift apart.
// Radix forbids an empty SelectItem value, so callers map their "all / unset"
// semantics to non-empty sentinels and translate back.

export type UiKit = Record<string, any>

export const NONE_VALUE = 'none'

type Option = { value: string; label: string }

type Props = {
  ui: UiKit
  value: string
  options: Option[]
  onChange: (value: string) => void
  placeholder?: string
  ariaLabel?: string
  disabled?: boolean
  className?: string
  [key: string]: unknown
}

export function SelectField({
  ui, value, options, onChange, placeholder, ariaLabel, disabled, className, ...rest
}: Props) {
  const { Select, SelectTrigger, SelectValue, SelectContent, SelectItem } = ui
  return (
    <Select value={value} onValueChange={onChange} disabled={disabled}>
      <SelectTrigger
        className={`h-8 text-xs ${className ?? ''}`.trim()}
        aria-label={ariaLabel}
        disabled={disabled}
        {...rest}
      >
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectContent>
        {options.map((option) => (
          <SelectItem key={option.value} value={option.value}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
