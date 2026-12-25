import { Field as BaseField } from '@base-ui/react/field'
import { Radio as BaseRadio } from '@base-ui/react/radio'
import { RadioGroup as BaseRadioGroup } from '@base-ui/react/radio-group'
import type { ReactNode } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { useFieldControl } from '../control-contract.ts'

export interface RadioOptionItem<T extends string = string> {
  readonly value: T
  readonly label: ReactNode
  readonly description?: ReactNode
  readonly badge?: ReactNode
  readonly disabled?: boolean
}

export interface RadioGroupProps<T extends string = string> {
  readonly id?: string
  readonly value: T
  readonly onValueChange: (next: T) => void
  readonly options: readonly RadioOptionItem<T>[]
  readonly variant?: 'vertical' | 'horizontal' | 'cards'
  readonly invalid?: boolean
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaLabel?: string
  readonly name?: string
  readonly testId?: string
}

/**
 * Borderless KIRAKIRA RadioGroup supporting vertical rows, horizontal inline options,
 * and soft luminance-separated selection cards with O(1) delegated ripples.
 */
export function RadioGroup<T extends string = string>({
  id: propId,
  value,
  onValueChange,
  options,
  variant = 'vertical',
  invalid: propInvalid,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  name,
  testId,
}: RadioGroupProps<T>) {
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const isDisabled = fieldCtrl.disabled
  const focusTargetValue =
    options.find(opt => opt.value === value && !(isDisabled || opt.disabled))?.value ??
    options.find(opt => !(isDisabled || opt.disabled))?.value

  const groupClass = [
    'dkf-radio-group',
    variant === 'horizontal' ? 'dkf-radio-group--horizontal' : null,
    variant === 'cards' ? 'dkf-radio-group--cards' : null,
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <BaseField.Root disabled={isDisabled} invalid={fieldCtrl.invalid} style={{ display: 'contents' }}>
      <BaseRadioGroup
        id={fieldCtrl.id}
        value={value}
        onValueChange={next => onValueChange(next as T)}
        disabled={isDisabled}
        required={fieldCtrl.required || undefined}
        name={name}
        aria-label={ariaLabel}
        aria-invalid={fieldCtrl.invalid || undefined}
        aria-required={fieldCtrl.required || undefined}
        aria-describedby={fieldCtrl.ariaDescribedBy}
        data-invalid={fieldCtrl.invalid ? 'true' : undefined}
        data-testid={testId}
        className={groupClass}
      >
        {options.map(opt => {
          const itemDisabled = isDisabled || Boolean(opt.disabled)
          const checked = opt.value === value
          const isCard = variant === 'cards'
          return (
            <BaseField.Item key={opt.value} disabled={itemDisabled}>
              <BaseField.Label
                {...rippleProps({ disabled: itemDisabled, tone: isCard ? 'tinted' : 'neutral' })}
                className={isCard ? 'dkf-radio-card' : 'dkf-radio-row'}
                data-checked={checked ? 'true' : undefined}
                data-disabled={itemDisabled ? 'true' : undefined}
                data-testid={testId ? `${testId}-${opt.value}` : undefined}
              >
                <BaseRadio.Root
                  ref={opt.value === focusTargetValue ? el => fieldCtrl.bindFocusTarget(el) : undefined}
                  value={opt.value}
                  disabled={itemDisabled}
                  data-dkf-ripple-passthrough="true"
                  className="dkf-radio"
                >
                  <span aria-hidden="true" className="dkf-radio__dot" />
                </BaseRadio.Root>
                <span style={{ display: 'flex', flexDirection: 'column', gap: '2px', minWidth: 0, flex: 1 }}>
                  <span style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '8px' }}>
                    <span style={{ fontSize: '13.5px', fontWeight: checked ? 700 : 580, color: 'var(--dkf-text-1)' }}>
                      {optionLabel(opt.label)}
                    </span>
                    {opt.badge}
                  </span>
                  {opt.description ? (
                    <span style={{ fontSize: '12px', color: 'var(--dkf-text-3)', lineHeight: 1.45 }}>
                      {opt.description}
                    </span>
                  ) : null}
                </span>
              </BaseField.Label>
            </BaseField.Item>
          )
        })}
      </BaseRadioGroup>
    </BaseField.Root>
  )
}

function optionLabel(label: ReactNode): ReactNode {
  return label
}
