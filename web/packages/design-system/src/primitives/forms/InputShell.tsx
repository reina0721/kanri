import { X } from 'lucide-react'
import type { MouseEventHandler, ReactNode, Ref } from 'react'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import { useDesignSystemMessages, type ControlSize } from '../control-contract.ts'

export interface InputShellProps {
  readonly ref?: Ref<HTMLDivElement>
  readonly baseClass?: string
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly disabled?: boolean
  readonly shakeParity?: 'odd' | 'even'
  readonly className?: string
  readonly testId?: string
  readonly onClick?: MouseEventHandler<HTMLDivElement>
  readonly children: ReactNode
}

/**
 * Shared recessed borderless input container aligning `TextField`, `Autocomplete`, `Combobox`,
 * `NumberField`, `TagInput`, and `Textarea` to one unified geometry, focus tint, bottom 2px stripe,
 * and damped headshake contract.
 */
export function InputShell({
  ref,
  baseClass = 'dkf-field',
  size = 'md',
  invalid = false,
  disabled = false,
  shakeParity,
  className,
  testId,
  onClick,
  children,
}: InputShellProps) {
  return (
    <div
      ref={ref}
      data-testid={testId}
      data-invalid={invalid ? 'true' : undefined}
      data-disabled={disabled ? 'true' : undefined}
      data-dkf-shake={shakeParity}
      onClick={onClick}
      className={[
        'dkf-input-shell',
        baseClass,
        size === 'sm' ? `${baseClass}--sm` : size === 'lg' ? `${baseClass}--lg` : null,
        className,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      {children}
      <span className="dkf-field__stripe" aria-hidden="true" />
    </div>
  )
}

export function InputClearButton({
  label,
  testId,
  onClick,
}: {
  readonly label?: string
  readonly testId?: string
  readonly onClick: () => void
}) {
  const messages = useDesignSystemMessages()
  return (
    <SoftIconButton
      size="xs"
      label={label ?? messages.clear}
      tabIndex={-1}
      testId={testId}
      onClick={onClick}
    >
      <X size={13} />
    </SoftIconButton>
  )
}
