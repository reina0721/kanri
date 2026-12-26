import { Field as BaseField } from '@base-ui/react/field'
import { Fieldset as BaseFieldset } from '@base-ui/react/fieldset'
import { useCallback, useId, useMemo, useRef, type MouseEvent, type ReactNode } from 'react'
import { CollapsibleRegion } from '../choreography/CollapsibleRegion.tsx'
import { DkfFieldContext, type DkfFieldContextValue } from '../control-contract.ts'

export interface FieldProps {
  readonly label?: ReactNode
  readonly required?: boolean
  readonly description?: ReactNode
  readonly error?: ReactNode
  readonly counter?: ReactNode
  readonly invalid?: boolean
  readonly disabled?: boolean
  readonly className?: string
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * Accessible form field wrapper powered by `@base-ui/react/field` + `DkfFieldContext`:
 * - Clicking `<Field label>` deterministically focuses both native inputs (`TextField`, `Textarea`)
 *   and composite controls (`Select`, `Combobox`, `Autocomplete`, `OtpInput`, `TagInput`,
 *   `NumberField`, `DateTimePicker`, `TimecodePicker`, `FileDropzone`).
 * - Automatically propagates `invalid` (activating the 2px `--dkf-danger` bottom stripe),
 *   `disabled`, `required`, and `aria-describedby` (`error` + `description`).
 */
export function Field({
  label,
  required = false,
  description,
  error,
  counter,
  invalid,
  disabled = false,
  className,
  testId,
  children,
}: FieldProps) {
  const baseId = useId()
  const controlId = `${baseId}-ctrl`
  const labelId = `${baseId}-lbl`
  const descriptionId = description ? `${baseId}-desc` : undefined
  const errorId = error ? `${baseId}-err` : undefined
  const isInvalid = Boolean(invalid || error)
  const focusTargetRef = useRef<HTMLElement | null>(null)

  const setFocusTarget = useCallback((el: HTMLElement | null) => {
    focusTargetRef.current = el
  }, [])

  const ctxValue = useMemo<DkfFieldContextValue>(
    () => ({
      controlId,
      labelId,
      descriptionId,
      errorId,
      errorText: typeof error === 'string' ? error : undefined,
      invalid: isInvalid,
      disabled,
      required,
      setFocusTarget,
    }),
    [controlId, descriptionId, disabled, error, errorId, isInvalid, labelId, required, setFocusTarget],
  )

  const handleLabelClick = (event: MouseEvent<HTMLLabelElement>) => {
    if (disabled) return
    const byId =
      typeof document !== 'undefined' ? document.getElementById(controlId) : null
    const target = focusTargetRef.current ?? byId
    if (target && typeof target.focus === 'function') {
      if (document.activeElement !== target) {
        event.preventDefault()
        target.focus()
      }
    }
  }

  return (
    <DkfFieldContext.Provider value={ctxValue}>
      <BaseField.Root
        invalid={isInvalid}
        disabled={disabled}
        data-testid={testId}
        data-invalid={isInvalid ? 'true' : undefined}
        className={['dkf-form-field', className].filter(Boolean).join(' ')}
      >
        {label || counter ? (
          <div className="dkf-form-field__header">
            {label ? (
              <label
                id={labelId}
                htmlFor={controlId}
                className="dkf-form-field__label"
                onClick={handleLabelClick}
              >
                <span>{label}</span>
                {required ? <span className="dkf-form-field__req">*</span> : null}
              </label>
            ) : (
              <span />
            )}
            {counter ? (
              <span className="dkf-tabular" style={{ fontSize: '12px', color: 'var(--dkf-text-3)' }}>
                {counter}
              </span>
            ) : null}
          </div>
        ) : null}
        {children}
        <CollapsibleRegion open={Boolean(error)}>
          {error ? (
            <div id={errorId} role="alert" className="dkf-form-field__error">
              {error}
            </div>
          ) : null}
        </CollapsibleRegion>
        {!error && description ? (
          <div id={descriptionId} className="dkf-form-field__meta">
            {description}
          </div>
        ) : null}
      </BaseField.Root>
    </DkfFieldContext.Provider>
  )
}

export interface FieldsetProps {
  readonly legend: ReactNode
  readonly disabled?: boolean
  readonly className?: string
  readonly children: ReactNode
}

export function Fieldset({ legend, disabled = false, className, children }: FieldsetProps) {
  return (
    <BaseFieldset.Root
      disabled={disabled}
      className={className}
      style={{ border: 0, margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: '12px' }}
    >
      <BaseFieldset.Legend style={{ fontSize: '14px', fontWeight: 700, color: 'var(--dkf-text-1)', padding: 0 }}>
        {legend}
      </BaseFieldset.Legend>
      {children}
    </BaseFieldset.Root>
  )
}
