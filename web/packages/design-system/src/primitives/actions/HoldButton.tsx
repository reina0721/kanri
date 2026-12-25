import {
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type ComponentPropsWithRef,
  type KeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import {
  resolveTestId,
  useDesignSystemMessages,
  type ControlSize,
} from '../control-contract.ts'
import type { ButtonSeverity, ButtonVariant } from './Button.tsx'

export interface HoldButtonProps
  extends Omit<
    ComponentPropsWithRef<'button'>,
    'children' | 'onClick' | 'onPointerDown' | 'onPointerUp' | 'onPointerCancel' | 'onLostPointerCapture'
  > {
  /** Invoked once when the user holds until 100% charge completion. */
  readonly onHoldComplete: () => void | Promise<void>
  /** Duration in ms to fill the hold charge bar. Default `850ms`. */
  readonly holdDurationMs?: number
  readonly variant?: Exclude<ButtonVariant, 'tertiary'>
  readonly severity?: ButtonSeverity
  readonly shape?: 'rounded' | 'capsule'
  readonly size?: ControlSize
  readonly leadingIcon?: ReactNode
  readonly holdingLabel?: ReactNode
  readonly completedLabel?: ReactNode
  readonly disabled?: boolean
  readonly ariaHint?: string
  readonly className?: string
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * Medium-frequency press-and-hold confirmation control for high-consequence quick actions
 * (e.g., clearing a queue or resetting preferences) without modal dialog fatigue:
 * - Pointer press or keyboard `Space / Enter` hold smoothly charges a compositor `scaleX(0 -> 1)` fill
 *   over `holdDurationMs` (default `850ms`).
 * - Releasing early rapidly drains back to `0` (`160ms`) with zero side effects.
 * - Completing the full hold fires `onHoldComplete` once with a crisp settle pulse.
 */
export function HoldButton({
  onHoldComplete,
  holdDurationMs = 850,
  variant = 'secondary',
  severity = 'danger',
  shape = 'capsule',
  size = 'md',
  leadingIcon,
  holdingLabel,
  completedLabel,
  disabled = false,
  ariaHint,
  className,
  testId,
  children,
  style,
  onBlur,
  onKeyDown,
  onKeyUp,
  ...rest
}: HoldButtonProps) {
  const messages = useDesignSystemMessages()
  const resolvedTestId = resolveTestId(testId, rest as Record<string, unknown>)
  const hintId = useId()
  const [phase, setPhase] = useState<'idle' | 'holding' | 'completed'>('idle')
  const holdTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const settleTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const holdingRef = useRef(false)
  const completedRef = useRef(false)

  const clearHoldTimer = useCallback(() => {
    if (holdTimerRef.current !== null) {
      clearTimeout(holdTimerRef.current)
      holdTimerRef.current = null
    }
  }, [])

  const clearSettleTimer = useCallback(() => {
    if (settleTimerRef.current !== null) {
      clearTimeout(settleTimerRef.current)
      settleTimerRef.current = null
    }
  }, [])

  const cancelHold = useCallback(() => {
    clearHoldTimer()
    if (!holdingRef.current) return
    holdingRef.current = false
    if (!completedRef.current) {
      setPhase('idle')
    }
  }, [clearHoldTimer])

  const startHold = useCallback(() => {
    if (disabled || holdingRef.current) return
    clearSettleTimer()
    completedRef.current = false
    holdingRef.current = true
    setPhase('holding')
    clearHoldTimer()
    holdTimerRef.current = setTimeout(() => {
      holdTimerRef.current = null
      if (!holdingRef.current) return
      holdingRef.current = false
      completedRef.current = true
      setPhase('completed')
      void onHoldComplete()
      clearSettleTimer()
      settleTimerRef.current = setTimeout(() => {
        settleTimerRef.current = null
        completedRef.current = false
        setPhase('idle')
      }, 650)
    }, Math.max(120, holdDurationMs))
  }, [clearHoldTimer, clearSettleTimer, disabled, holdDurationMs, onHoldComplete])

  useEffect(() => {
    if (disabled) {
      cancelHold()
    }
  }, [cancelHold, disabled])

  useEffect(() => {
    return () => {
      clearHoldTimer()
      clearSettleTimer()
    }
  }, [clearHoldTimer, clearSettleTimer])

  const handlePointerDown = (e: ReactPointerEvent<HTMLButtonElement>) => {
    if (disabled || (e.pointerType === 'mouse' && e.button !== 0)) return
    e.currentTarget.setPointerCapture?.(e.pointerId)
    startHold()
  }

  const handleKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (disabled) return
    if ((e.key === ' ' || e.key === 'Enter') && !e.repeat) {
      e.preventDefault()
      startHold()
    }
  }

  const handleKeyUp = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (e.key === ' ' || e.key === 'Enter') {
      e.preventDefault()
      cancelHold()
    }
  }

  const cssVariant = variant === 'primary' ? 'filled' : 'tonal'
  const rippleTone =
    cssVariant === 'filled'
      ? 'on-accent'
      : severity === 'danger'
        ? 'danger'
        : severity === 'warning'
          ? 'warning'
          : severity === 'success'
            ? 'success'
            : 'tinted'

  const labelNode =
    phase === 'completed' && completedLabel
      ? completedLabel
      : phase === 'holding' && holdingLabel
        ? holdingLabel
        : children

  const describedBy = [rest['aria-describedby'], hintId].filter(Boolean).join(' ')

  return (
    <button
      {...rest}
      {...rippleProps({ disabled, tone: rippleTone })}
      type="button"
      disabled={disabled}
      aria-describedby={describedBy}
      data-testid={resolvedTestId}
      data-hold-phase={phase}
      className={[
        'dkf-btn',
        'dkf-hold-btn',
        `dkf-btn--${cssVariant}`,
        severity !== 'default' ? `dkf-btn--sev-${severity}` : null,
        shape === 'capsule' ? 'dkf-btn--capsule' : null,
        size === 'sm' ? 'dkf-btn--sm' : size === 'lg' ? 'dkf-btn--lg' : null,
        className,
      ]
        .filter(Boolean)
        .join(' ')}
      style={{ ...style, ['--dkf-hold-duration' as string]: `${Math.max(120, holdDurationMs)}ms` }}
      onPointerDown={handlePointerDown}
      onPointerUp={cancelHold}
      onPointerCancel={cancelHold}
      onLostPointerCapture={cancelHold}
      onBlur={e => {
        cancelHold()
        onBlur?.(e)
      }}
      onKeyDown={e => {
        onKeyDown?.(e)
        if (!e.defaultPrevented) handleKeyDown(e)
      }}
      onKeyUp={e => {
        onKeyUp?.(e)
        handleKeyUp(e)
      }}
      onClick={e => {
        // Activation happens exclusively on full hold completion, never on stray short clicks
        e.preventDefault()
      }}
    >
      <span aria-hidden="true" className="dkf-hold-btn__fill" />
      <span className="dkf-btn__label">
        {leadingIcon}
        <span>{labelNode}</span>
      </span>
      <span id={hintId} className="dkf-sr-only">
        {ariaHint ?? messages.holdToConfirmHint}
      </span>
    </button>
  )
}
