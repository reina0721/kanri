import {
  useLayoutEffect,
  useRef,
  type ComponentPropsWithRef,
  type KeyboardEvent,
  type ReactNode,
  type Ref,
} from 'react'
import { resolveTestId, useFieldControl, useImeGuard, useValidationShake } from '../control-contract.ts'

export interface TextareaProps extends Omit<ComponentPropsWithRef<'textarea'>, 'onChange' | 'ref'> {
  readonly ref?: Ref<HTMLTextAreaElement>
  readonly value: string
  readonly onValueChange: (next: string) => void
  readonly onSubmitShortcut?: (value: string) => void
  readonly autoResize?: boolean
  readonly minRows?: number
  readonly maxRows?: number
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly showCount?: boolean
  readonly headerToolbar?: ReactNode
  readonly toolbar?: ReactNode
  readonly testId?: string
}

/**
 * Borderless recessed multiline Textarea integrated with `<Field>`:
 * - Auto-grow height, optional top/bottom toolbar slots, live tabular character counter,
 *   centered 2px focus/danger stripe, damped validation headshake, and CJK IME shortcut guard.
 */
export function Textarea({
  ref: externalRef,
  id: propId,
  value,
  onValueChange,
  onSubmitShortcut,
  autoResize = true,
  minRows = 3,
  maxRows = 8,
  invalid: propInvalid,
  shakeTrigger = 0,
  showCount = true,
  maxLength,
  headerToolbar,
  toolbar,
  testId,
  disabled: propDisabled,
  required: propRequired,
  className,
  onCompositionEnd,
  onKeyDown,
  ...rest
}: TextareaProps) {
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
    ariaDescribedBy: rest['aria-describedby'],
  })
  const { shakeParity, triggerShake } = useValidationShake(shakeTrigger)
  const ref = useRef<HTMLTextAreaElement | null>(null)
  const ime = useImeGuard()
  const resolvedTestId = resolveTestId(testId, rest as Record<string, unknown>)

  useLayoutEffect(() => {
    const el = ref.current
    if (!el || !autoResize) return
    const lineHeight = 22
    const minH = minRows * lineHeight + 22
    const maxH = maxRows * lineHeight + 22
    el.style.height = 'auto'
    const nextH = Math.max(minH, Math.min(maxH, el.scrollHeight))
    el.style.height = `${nextH}px`
  }, [value, autoResize, minRows, maxRows])

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    onKeyDown?.(event)
    if (event.defaultPrevented) return
    if (event.key === 'Enter' && (event.metaKey || event.ctrlKey) && onSubmitShortcut) {
      if (ime.isImeEvent(event)) return
      event.preventDefault()
      if (fieldCtrl.invalid) {
        triggerShake()
      }
      onSubmitShortcut(value)
    }
  }

  const hasFooter = Boolean(toolbar || (showCount && typeof maxLength === 'number'))

  return (
    <div
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      data-disabled={fieldCtrl.disabled ? 'true' : undefined}
      data-dkf-shake={shakeParity}
      className={['dkf-input-shell', 'dkf-textarea', className].filter(Boolean).join(' ')}
    >
      {headerToolbar ? <div className="dkf-textarea__header">{headerToolbar}</div> : null}
      <textarea
        {...rest}
        ref={node => {
          ref.current = node
          fieldCtrl.bindFocusTarget(node)
          if (typeof externalRef === 'function') externalRef(node)
          else if (externalRef) (externalRef as { current: HTMLTextAreaElement | null }).current = node
        }}
        id={fieldCtrl.id}
        rows={minRows}
        value={value}
        maxLength={maxLength}
        disabled={fieldCtrl.disabled}
        required={fieldCtrl.required || undefined}
        aria-invalid={fieldCtrl.invalid || undefined}
        aria-describedby={fieldCtrl.ariaDescribedBy}
        data-testid={resolvedTestId}
        className="dkf-textarea__input"
        onChange={e => onValueChange(e.target.value)}
        onCompositionEnd={e => {
          onCompositionEnd?.(e)
          ime.onCompositionEnd()
        }}
        onKeyDown={handleKeyDown}
      />
      {hasFooter ? (
        <div className="dkf-textarea__footer">
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '4px' }}>
            {toolbar}
          </div>
          {showCount && typeof maxLength === 'number' ? (
            <span className="dkf-textarea__counter dkf-tabular">
              {value.length} / {maxLength}
            </span>
          ) : null}
        </div>
      ) : null}
      <span className="dkf-field__stripe" aria-hidden="true" />
    </div>
  )
}
