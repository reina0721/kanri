import { Select as BaseSelect } from '@base-ui/react/select'
import { Check, ChevronDown } from 'lucide-react'
import { useMemo, type ReactNode } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import {
  useDesignSystemMessages,
  useFieldControl,
  useValidationShake,
  type ControlSize,
} from '../control-contract.ts'
import { ScrollArea } from '../navigation/ScrollArea.tsx'

export interface SelectOption<T extends string = string> {
  readonly value: T
  readonly label: string
  readonly subtitle?: string
  readonly icon?: ReactNode
  readonly disabled?: boolean
}

export interface SelectOptionGroup<T extends string = string> {
  readonly id?: string
  readonly label: string
  readonly options: readonly SelectOption<T>[]
}

export interface SelectProps<T extends string = string> {
  readonly id?: string
  readonly options?: readonly SelectOption<T>[]
  readonly groups?: readonly SelectOptionGroup<T>[]
  readonly value: T
  readonly onValueChange: (next: T) => void
  readonly placeholder?: string
  readonly size?: ControlSize
  readonly fullWidth?: boolean
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
}

/**
 * Borderless recessed Select trigger paired with a Tier 1 acrylic dropdown popup:
 * - Shares unified `InputShell` focus tint, bottom stripe, damped headshake, and O(1) delegated ripples.
 * - Uses Flex-aware `ScrollArea` and unified `.dkf-option-item` hover glide with active accent bar.
 */
export function Select<T extends string = string>({
  id: propId,
  options,
  groups,
  value,
  onValueChange,
  placeholder,
  size = 'md',
  fullWidth = false,
  invalid: propInvalid,
  shakeTrigger = 0,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  testId,
}: SelectProps<T>) {
  const messages = useDesignSystemMessages()
  const resolvedPlaceholder = placeholder ?? messages.selectPlaceholder
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { shakeParity } = useValidationShake(shakeTrigger)

  const flatOptions = useMemo<readonly SelectOption<T>[]>(() => {
    if (groups && groups.length > 0) {
      return groups.flatMap(g => g.options)
    }
    return options ?? []
  }, [groups, options])

  const selected = flatOptions.find(opt => opt.value === value)
  const triggerClass = [
    'dkf-input-shell',
    'dkf-select-trigger',
    size === 'sm' ? 'dkf-select-trigger--sm' : size === 'lg' ? 'dkf-select-trigger--lg' : null,
    fullWidth ? 'dkf-select-trigger--full' : null,
  ]
    .filter(Boolean)
    .join(' ')

  const renderItem = (opt: SelectOption<T>, idx: number) => (
    <BaseSelect.Item
      {...rippleProps({ disabled: opt.disabled, tone: 'tinted' })}
      key={opt.value}
      value={opt.value}
      disabled={opt.disabled}
      data-testid={testId ? `${testId}-option-${opt.value}` : undefined}
      className="dkf-option-item"
      style={{ ['--dkf-option-idx' as string]: Math.min(idx, 7) }}
    >
      <BaseSelect.ItemText>
        <span className="dkf-option-item__lead">
          {opt.icon}
          <span style={{ display: 'flex', flexDirection: 'column', minWidth: 0 }}>
            <span className="dkf-option-item__label">{opt.label}</span>
            {opt.subtitle ? <span className="dkf-option-item__subtitle">{opt.subtitle}</span> : null}
          </span>
        </span>
      </BaseSelect.ItemText>
      <BaseSelect.ItemIndicator style={{ display: 'inline-flex', color: 'var(--dkf-accent-text)', flexShrink: 0 }}>
        <Check size={14} strokeWidth={2.6} />
      </BaseSelect.ItemIndicator>
    </BaseSelect.Item>
  )

  return (
    <BaseSelect.Root
      id={fieldCtrl.id}
      value={value}
      disabled={fieldCtrl.disabled}
      required={fieldCtrl.required || undefined}
      onValueChange={next => {
        if (next !== null) onValueChange(next as T)
      }}
    >
      <BaseSelect.Trigger
        {...rippleProps({ disabled: fieldCtrl.disabled, tone: 'tinted' })}
        ref={el => fieldCtrl.bindFocusTarget(el)}
        aria-label={ariaLabel}
        aria-invalid={fieldCtrl.invalid || undefined}
        aria-required={fieldCtrl.required || undefined}
        aria-describedby={fieldCtrl.ariaDescribedBy}
        data-invalid={fieldCtrl.invalid ? 'true' : undefined}
        data-dkf-shake={shakeParity}
        data-testid={testId}
        className={triggerClass}
        style={fieldCtrl.disabled ? { opacity: 0.5, cursor: 'not-allowed' } : undefined}
      >
        <span
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: '7px',
            minWidth: 0,
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
            color: selected ? 'var(--dkf-text-1)' : 'var(--dkf-text-3)',
          }}
        >
          {selected?.icon}
          <span>{selected ? selected.label : resolvedPlaceholder}</span>
        </span>
        <BaseSelect.Icon className="dkf-select-trigger__chevron">
          <ChevronDown size={15} />
        </BaseSelect.Icon>
        <span className="dkf-field__stripe" aria-hidden="true" />
      </BaseSelect.Trigger>

      <BaseSelect.Portal>
        <BaseSelect.Positioner
          alignItemWithTrigger={false}
          sideOffset={6}
          collisionPadding={16}
          style={{ zIndex: 'var(--dkf-z-popover)' }}
        >
          <BaseSelect.Popup className="dkf-acrylic dkf-acrylic--radius-md dkf-select-popup">
            <ScrollArea maxHeight={264}>
              <BaseSelect.List>
                {groups && groups.length > 0
                  ? groups.map(group => (
                      <BaseSelect.Group key={group.id ?? group.label}>
                        <BaseSelect.GroupLabel className="dkf-option-group-label">
                          {group.label}
                        </BaseSelect.GroupLabel>
                        {group.options.map(renderItem)}
                      </BaseSelect.Group>
                    ))
                  : flatOptions.map(renderItem)}
              </BaseSelect.List>
            </ScrollArea>
          </BaseSelect.Popup>
        </BaseSelect.Positioner>
      </BaseSelect.Portal>
    </BaseSelect.Root>
  )
}
