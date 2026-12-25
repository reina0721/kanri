import { NumberField as BaseNumberField } from '@base-ui/react/number-field'
import { Minus, Plus } from 'lucide-react'
import { useLayoutEffect, useRef, useState } from 'react'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import {
  useDesignSystemMessages,
  useFieldControl,
  useValidationShake,
  type ControlSize,
} from '../control-contract.ts'

export interface NumberFieldProps {
  readonly id?: string
  readonly value: number | null
  readonly onValueChange: (next: number | null) => void
  readonly min?: number
  readonly max?: number
  readonly step?: number
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly disabled?: boolean
  readonly required?: boolean
  readonly prefix?: string
  readonly ariaLabel?: string
  readonly decrementLabel?: string
  readonly incrementLabel?: string
  readonly compact?: boolean
  readonly testId?: string
}

/**
 * Borderless recessed numeric stepper powered by `@base-ui/react/number-field`,
 * aligned to the `32 / 38 / 44px` control grid, integrated with `<Field>`,
 * unified `InputShell` focus/headshake feedback, directional step micro-roll,
 * and subtle boundary-limit nudge when pressing past `min` / `max`.
 */
export function NumberField({
  id: propId,
  value,
  onValueChange,
  min,
  max,
  step = 1,
  size = 'md',
  invalid: propInvalid,
  shakeTrigger = 0,
  disabled: propDisabled,
  required: propRequired,
  prefix,
  ariaLabel,
  decrementLabel,
  incrementLabel,
  compact = false,
  testId = 'number-field',
}: NumberFieldProps) {
  const messages = useDesignSystemMessages()
  const resolvedAriaLabel = ariaLabel ?? messages.numberInputLabel
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { shakeParity } = useValidationShake(shakeTrigger)
  const stepBtnSize = size === 'lg' ? 'sm' : 'xs'

  const inputElRef = useRef<HTMLInputElement | null>(null)
  const prevValRef = useRef<number | null>(value)
  const rollSeqRef = useRef(0)
  const holdDirRef = useRef<'inc' | 'dec' | null>(null)
  const lastNudgeAtRef = useRef(-Infinity)
  const [boundaryCount, setBoundaryCount] = useState(0)

  const triggerBoundaryNudge = () => {
    const now = typeof performance !== 'undefined' ? performance.now() : Date.now()
    if (now - lastNudgeAtRef.current < 180) return
    lastNudgeAtRef.current = now
    setBoundaryCount(c => c + 1)
  }

  const boundaryParity =
    boundaryCount > 0 ? (boundaryCount % 2 === 1 ? 'odd' : 'even') : undefined

  useLayoutEffect(() => {
    const prev = prevValRef.current
    prevValRef.current = value
    if (prev === null || value === null || prev === value || !inputElRef.current) return
    rollSeqRef.current += 1
    inputElRef.current.dataset.stepDir = value > prev ? 'up' : 'down'
    inputElRef.current.dataset.stepParity = rollSeqRef.current % 2 === 1 ? 'odd' : 'even'

    // Catch hold-to-repeat arriving into min/max boundary from an interior value
    if (holdDirRef.current === 'inc' && max !== undefined && prev < max && value >= max) {
      triggerBoundaryNudge()
    } else if (holdDirRef.current === 'dec' && min !== undefined && prev > min && value <= min) {
      triggerBoundaryNudge()
    }
  }, [max, min, value])

  return (
    <BaseNumberField.Root
      id={fieldCtrl.id}
      value={value}
      onValueChange={next => onValueChange(next)}
      min={min}
      max={max}
      step={step}
      disabled={fieldCtrl.disabled}
      required={fieldCtrl.required || undefined}
      data-testid={testId}
    >
      <BaseNumberField.Group
        data-invalid={fieldCtrl.invalid ? 'true' : undefined}
        data-dkf-shake={shakeParity}
        data-boundary-nudge={boundaryParity}
        className={[
          'dkf-input-shell',
          'dkf-number-field',
          size === 'sm' ? 'dkf-number-field--sm' : size === 'lg' ? 'dkf-number-field--lg' : null,
          compact ? 'dkf-number-field--compact' : null,
        ]
          .filter(Boolean)
          .join(' ')}
      >
        {!compact ? (
          <BaseNumberField.Decrement
            render={
              <SoftIconButton
                size={stepBtnSize}
                label={decrementLabel ?? messages.decrease}
                onPointerDown={() => {
                  holdDirRef.current = 'dec'
                  if (min !== undefined && value !== null && value <= min) {
                    triggerBoundaryNudge()
                  }
                }}
                onPointerUp={() => {
                  holdDirRef.current = null
                }}
                onPointerCancel={() => {
                  holdDirRef.current = null
                }}
                onPointerLeave={() => {
                  holdDirRef.current = null
                }}
              >
                <Minus size={13} />
              </SoftIconButton>
            }
          />
        ) : null}
        {prefix ? <span className="dkf-number-field__prefix">{prefix}</span> : null}
        <BaseNumberField.Input
          ref={el => {
            inputElRef.current = el
            fieldCtrl.bindFocusTarget(el)
          }}
          aria-label={resolvedAriaLabel}
          aria-invalid={fieldCtrl.invalid || undefined}
          aria-required={fieldCtrl.required || undefined}
          aria-describedby={fieldCtrl.ariaDescribedBy}
          className="dkf-number-field__input"
          onKeyDown={e => {
            if (e.key === 'ArrowUp' && max !== undefined && value !== null && value >= max) {
              triggerBoundaryNudge()
            } else if (e.key === 'ArrowDown' && min !== undefined && value !== null && value <= min) {
              triggerBoundaryNudge()
            }
          }}
        />
        {!compact ? (
          <BaseNumberField.Increment
            render={
              <SoftIconButton
                size={stepBtnSize}
                label={incrementLabel ?? messages.increase}
                onPointerDown={() => {
                  holdDirRef.current = 'inc'
                  if (max !== undefined && value !== null && value >= max) {
                    triggerBoundaryNudge()
                  }
                }}
                onPointerUp={() => {
                  holdDirRef.current = null
                }}
                onPointerCancel={() => {
                  holdDirRef.current = null
                }}
                onPointerLeave={() => {
                  holdDirRef.current = null
                }}
              >
                <Plus size={13} />
              </SoftIconButton>
            }
          />
        ) : null}
        <span className="dkf-field__stripe" aria-hidden="true" />
      </BaseNumberField.Group>
    </BaseNumberField.Root>
  )
}
