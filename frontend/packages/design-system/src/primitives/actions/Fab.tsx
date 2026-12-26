import { useRef, type ComponentPropsWithRef, type MouseEvent, type ReactNode } from 'react'
import { fireConfetti } from '../../motion/confetti.ts'
import { rippleProps } from '../../motion/ripple.ts'
import { resolveTestId } from '../control-contract.ts'

export interface FabProps extends ComponentPropsWithRef<'button'> {
  readonly icon: ReactNode
  readonly label: string
  readonly extended?: boolean
  readonly confetti?: boolean
  readonly testId?: string
}

/**
 * KIRAKIRA-inspired circular / extended capsule FloatingActionButton (`52px`) with accent air halo
 * and O(1) document-delegated water ripples.
 */
export function Fab({
  ref: externalRef,
  icon,
  label,
  extended = false,
  confetti = false,
  testId,
  disabled,
  type = 'button',
  className,
  onClick,
  ...rest
}: FabProps) {
  const ref = useRef<HTMLButtonElement | null>(null)
  const resolvedTestId = resolveTestId(testId, rest as Record<string, unknown>)

  const handleClick = (e: MouseEvent<HTMLButtonElement>) => {
    if (disabled) return
    if (confetti && ref.current) {
      const rect = ref.current.getBoundingClientRect()
      fireConfetti({ originX: rect.left + rect.width / 2, originY: rect.top + rect.height / 2 })
    }
    onClick?.(e)
  }

  return (
    <button
      {...rest}
      {...rippleProps({ disabled: Boolean(disabled), tone: 'on-accent' })}
      ref={node => {
        ref.current = node
        if (typeof externalRef === 'function') externalRef(node)
        else if (externalRef) (externalRef as { current: HTMLButtonElement | null }).current = node
      }}
      type={type}
      disabled={disabled}
      aria-label={label}
      data-testid={resolvedTestId}
      className={['dkf-fab', !extended ? 'dkf-fab--icon-only' : null, className].filter(Boolean).join(' ')}
      onClick={handleClick}
    >
      {icon}
      {extended ? <span>{label}</span> : null}
    </button>
  )
}
