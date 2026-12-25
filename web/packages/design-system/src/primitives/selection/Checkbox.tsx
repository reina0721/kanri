import { Checkbox as BaseCheckbox } from '@base-ui/react/checkbox'
import { CheckboxGroup as BaseCheckboxGroup } from '@base-ui/react/checkbox-group'
import { Field as BaseField } from '@base-ui/react/field'
import { useEffect, useRef, type ReactNode } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { DkfFieldContext, useDesignSystemMessages, useFieldControl } from '../control-contract.ts'

function AnimatedCheckGlyph({ indeterminate = false }: { readonly indeterminate?: boolean }) {
  if (indeterminate) {
    return (
      <svg width={12} height={12} viewBox="0 0 12 12" fill="none" className="dkf-checkbox__svg">
        <path
          d="M2.5 6H9.5"
          pathLength={1}
          stroke="currentColor"
          strokeWidth="2.4"
          strokeLinecap="round"
          className="dkf-checkbox__stroke"
        />
      </svg>
    )
  }
  return (
    <svg width={12} height={12} viewBox="0 0 12 12" fill="none" className="dkf-checkbox__svg">
      <path
        d="M2.2 6.3L4.8 8.9L9.8 3.2"
        pathLength={1}
        stroke="currentColor"
        strokeWidth="2.3"
        strokeLinecap="round"
        strokeLinejoin="round"
        className="dkf-checkbox__stroke"
      />
    </svg>
  )
}

export interface CheckboxProps {
  readonly id?: string
  readonly checked?: boolean
  readonly defaultChecked?: boolean
  readonly indeterminate?: boolean
  readonly onCheckedChange?: (checked: boolean) => void
  readonly value?: string
  readonly parent?: boolean
  readonly label?: ReactNode
  readonly description?: ReactNode
  readonly ariaLabel?: string
  readonly invalid?: boolean
  readonly disabled?: boolean
  readonly required?: boolean
  readonly testId?: string
}

/**
 * KIRAKIRA-inspired 18px rounded square Checkbox:
 * - Smoothly fills inward via `inset 0 0 0 10px var(--dkf-accent)` with 2-beat SVG stroke draw-in.
 * - Powered by O(1) delegated ripples on labelled rows with passthrough on the inner checkbox button.
 */
export function Checkbox({
  id: propId,
  checked,
  defaultChecked,
  indeterminate,
  onCheckedChange,
  value,
  parent = false,
  label,
  description,
  ariaLabel,
  invalid: propInvalid,
  disabled: propDisabled,
  required: propRequired,
  testId,
}: CheckboxProps) {
  const messages = useDesignSystemMessages()
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const isDisabled = fieldCtrl.disabled
  const box = (
    <BaseCheckbox.Root
      ref={el => fieldCtrl.bindFocusTarget(el)}
      id={fieldCtrl.id}
      aria-label={!label ? (ariaLabel ?? messages.checkboxLabel) : undefined}
      aria-invalid={fieldCtrl.invalid || undefined}
      aria-describedby={fieldCtrl.ariaDescribedBy}
      checked={checked}
      defaultChecked={defaultChecked}
      indeterminate={indeterminate}
      onCheckedChange={onCheckedChange ? next => onCheckedChange(next) : undefined}
      value={value}
      parent={parent}
      disabled={isDisabled}
      required={fieldCtrl.required || undefined}
      data-testid={testId}
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      data-dkf-ripple-passthrough={label ? 'true' : undefined}
      className="dkf-checkbox"
    >
      <BaseCheckbox.Indicator
        className="dkf-checkbox__indicator"
        render={(props, state) => (
          <span {...props}>
            <AnimatedCheckGlyph indeterminate={state.indeterminate} />
          </span>
        )}
      />
    </BaseCheckbox.Root>
  )

  if (!label) {
    return box
  }

  return (
    <BaseField.Root disabled={isDisabled} invalid={fieldCtrl.invalid} style={{ display: 'contents' }}>
      <BaseField.Item
        {...rippleProps({ disabled: isDisabled, tone: 'neutral' })}
        disabled={isDisabled}
        className="dkf-checkbox-row"
        data-disabled={isDisabled ? 'true' : undefined}
        data-invalid={fieldCtrl.invalid ? 'true' : undefined}
        style={{ gap: 0 }}
      >
        {box}
        <BaseField.Label
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: '2px',
            minWidth: 0,
            flex: 1,
            paddingInlineStart: '9px',
            cursor: 'inherit',
          }}
        >
          <span style={{ fontSize: '13.5px', fontWeight: 560, color: 'var(--dkf-text-1)', lineHeight: 1.4 }}>
            {label}
          </span>
          {description ? (
            <span style={{ fontSize: '12px', color: 'var(--dkf-text-3)', lineHeight: 1.45 }}>
              {description}
            </span>
          ) : null}
        </BaseField.Label>
      </BaseField.Item>
    </BaseField.Root>
  )
}

export interface CheckboxGroupProps {
  readonly id?: string
  readonly value: readonly string[]
  readonly onValueChange: (next: string[]) => void
  readonly allValues?: readonly string[]
  readonly invalid?: boolean
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaLabel?: string
  readonly className?: string
  readonly testId?: string
  readonly children: ReactNode
}

export function CheckboxGroup({
  id: propId,
  value,
  onValueChange,
  allValues,
  invalid: propInvalid,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  className,
  testId,
  children,
}: CheckboxGroupProps) {
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { bindFocusTarget } = fieldCtrl
  const groupRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const firstFocusable =
      groupRef.current?.querySelector<HTMLElement>('[role="checkbox"]:not([aria-disabled="true"]), button:not(:disabled)') ??
      null
    bindFocusTarget(firstFocusable)
  }, [bindFocusTarget, value])

  return (
    <DkfFieldContext.Provider value={null}>
      <BaseCheckboxGroup
        ref={groupRef}
        id={fieldCtrl.id}
        value={[...value]}
        allValues={allValues ? [...allValues] : undefined}
        onValueChange={next => onValueChange(next)}
        disabled={fieldCtrl.disabled}
        aria-label={ariaLabel}
        aria-invalid={fieldCtrl.invalid || undefined}
        aria-required={fieldCtrl.required || undefined}
        aria-describedby={fieldCtrl.ariaDescribedBy}
        data-invalid={fieldCtrl.invalid ? 'true' : undefined}
        data-testid={testId}
        className={className}
        style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}
      >
        {children}
      </BaseCheckboxGroup>
    </DkfFieldContext.Provider>
  )
}

export interface CheckCardProps {
  readonly checked: boolean
  readonly onCheckedChange: (checked: boolean) => void
  readonly cover: ReactNode
  readonly title?: ReactNode
  readonly subtitle?: ReactNode
  readonly ariaLabel?: string
  readonly disabled?: boolean
  readonly testId?: string
}

/**
 * KIRAKIRA `CheckCard.vue`-inspired batch-selectable media card with floating top-left check badge,
 * sharing the exact same 2-beat SVG checkmark stroke animation as `Checkbox` and full-card O(1) ripples.
 */
export function CheckCard({
  checked,
  onCheckedChange,
  cover,
  title,
  subtitle,
  ariaLabel,
  disabled = false,
  testId,
}: CheckCardProps) {
  const messages = useDesignSystemMessages()
  return (
    <BaseCheckbox.Root
      nativeButton
      render={<button {...rippleProps({ disabled, tone: 'tinted', layer: 'overlay' })} type="button" />}
      checked={checked}
      onCheckedChange={next => onCheckedChange(next)}
      aria-label={ariaLabel ?? (typeof title === 'string' ? title : messages.selectableCardLabel)}
      disabled={disabled}
      data-testid={testId}
      className="dkf-check-card"
      style={disabled ? { opacity: 0.5, cursor: 'not-allowed' } : undefined}
    >
      <div
        data-dkf-ripple-surface=""
        data-dkf-ripple-layer="overlay"
        className="dkf-check-card__stage"
      >
        {cover}
        <span aria-hidden="true" className="dkf-check-card__tint" />
        <span aria-hidden="true" className="dkf-check-card__badge">
          <span
            className="dkf-checkbox"
            data-checked={checked ? '' : undefined}
            style={{ pointerEvents: 'none', margin: 0 }}
          >
            {checked ? (
              <span className="dkf-checkbox__indicator">
                <AnimatedCheckGlyph />
              </span>
            ) : null}
          </span>
        </span>
      </div>
      {title ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: '1px', paddingInline: '2px' }}>
          <span
            style={{
              fontSize: '13px',
              fontWeight: checked ? 700 : 600,
              color: checked ? 'var(--dkf-accent-text)' : 'var(--dkf-text-1)',
            }}
          >
            {title}
          </span>
          {subtitle ? (
            <span style={{ fontSize: '11.5px', color: 'var(--dkf-text-3)' }}>{subtitle}</span>
          ) : null}
        </div>
      ) : null}
    </BaseCheckbox.Root>
  )
}
