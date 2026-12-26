import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
} from 'react'
import { isReducedMotionPreferred } from '../../motion/ripple.ts'
import {
  isElementRtl,
  useDesignSystemMessages,
  useFieldControl,
  usePointerDragCapture,
  type ControlSize,
} from '../control-contract.ts'

export interface CapsuleSliderProps {
  readonly id?: string
  readonly value: number
  readonly onValueChange: (next: number) => void
  readonly min?: number
  readonly max?: number
  readonly step?: number
  readonly origin?: number
  readonly resetValue?: number
  readonly size?: ControlSize
  readonly label?: ReactNode
  readonly formatValue?: (val: number) => string
  readonly invalid?: boolean
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v))
}

const TOUCH_LONG_PRESS_RESET_MS = 500
const BIPOLAR_MAGNETIC_SNAP_RATIO = 0.018
const PROGRAMMATIC_RESET_TRANSITION_MS = 210

/**
 * KIRAKIRA-Cerasus compact dual-layer `clip-path` CapsuleSlider (scoped to media/danmaku overlays):
 * - Aligned to the `32 / 38 / 44px` control height grid (`size="sm" | "md" | "lg"`).
 * - Supports standard `[min -> value]` sweep, bipolar `[origin <-> value]` sweep with pointer
 *   magnetic detent, pure-`transform` hyperbolic overscroll rubber-banding, and full RTL mirroring.
 * - Middle-click, double-click, and `500ms` touch long-press glide smoothly back to `resetValue`.
 */
export function CapsuleSlider({
  id: propId,
  value,
  onValueChange,
  min = 0,
  max = 100,
  step = 1,
  origin,
  resetValue,
  size = 'md',
  label,
  formatValue = v => `${Math.round(v)}%`,
  invalid: propInvalid,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  testId = 'capsule-slider',
}: CapsuleSliderProps) {
  const messages = useDesignSystemMessages()
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const isDisabled = fieldCtrl.disabled
  const railRef = useRef<HTMLDivElement>(null)
  const longPressTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const longPressStartRef = useRef<{ x: number; y: number } | null>(null)
  const resetTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const [resetting, setResetting] = useState(false)

  const span = Math.max(1e-6, max - min)
  const ratio = clamp((value - min) / span, 0, 1)
  const hasBipolar = typeof origin === 'number' && origin > min && origin < max
  const originRatio = hasBipolar ? clamp((origin - min) / span, 0, 1) : 0
  const startPct = hasBipolar ? Math.min(ratio, originRatio) * 100 : 0
  const endPct = (1 - (hasBipolar ? Math.max(ratio, originRatio) : ratio)) * 100
  const formatted = formatValue(value)

  const cancelLongPress = useCallback(() => {
    if (longPressTimerRef.current) {
      clearTimeout(longPressTimerRef.current)
      longPressTimerRef.current = null
    }
    longPressStartRef.current = null
  }, [])

  const releaseOverscroll = useCallback((animated: boolean) => {
    const el = railRef.current
    if (!el) return
    if (!el.dataset.overscrolling && !el.style.transform) return
    delete el.dataset.overscrolling
    el.style.transition = animated ? 'transform 220ms var(--dkf-ease-out-damped)' : 'none'
    el.style.transform = ''
  }, [])

  const dragCapture = usePointerDragCapture(() => {
    cancelLongPress()
    releaseOverscroll(true)
  })

  const applyOverscroll = (clientX: number, rect: DOMRect) => {
    const el = railRef.current
    if (!el || isReducedMotionPreferred()) return
    let overflowPx = 0
    if (clientX < rect.left) {
      overflowPx = clientX - rect.left
    } else if (clientX > rect.right) {
      overflowPx = clientX - rect.right
    }
    if (overflowPx === 0) {
      releaseOverscroll(true)
      return
    }
    const pullX = Math.tanh(overflowPx / 90) * 5
    const stretch = Math.min(1, Math.abs(overflowPx) / 90)
    const scaleX = 1 + stretch * 0.016
    const scaleY = 1 - stretch * 0.022
    el.dataset.overscrolling = overflowPx < 0 ? 'start' : 'end'
    el.style.transition = 'none'
    el.style.transformOrigin = overflowPx < 0 ? 'right center' : 'left center'
    el.style.transform = `translate3d(${pullX.toFixed(2)}px, 0, 0) scale(${scaleX.toFixed(4)}, ${scaleY.toFixed(4)})`
  }

  const triggerReset = () => {
    if (isDisabled || resetValue === undefined) return
    releaseOverscroll(false)
    setResetting(true)
    if (resetTimerRef.current) clearTimeout(resetTimerRef.current)
    resetTimerRef.current = setTimeout(() => {
      setResetting(false)
      resetTimerRef.current = null
    }, PROGRAMMATIC_RESET_TRANSITION_MS)
    onValueChange(resetValue)
  }

  useEffect(() => {
    return () => {
      cancelLongPress()
      if (resetTimerRef.current) clearTimeout(resetTimerRef.current)
    }
  }, [cancelLongPress])

  const commitRatio = (nextRatio: number) => {
    const clampedRatio = clamp(nextRatio, 0, 1)
    if (hasBipolar && Math.abs(clampedRatio - originRatio) <= BIPOLAR_MAGNETIC_SNAP_RATIO) {
      onValueChange(origin)
      return
    }
    const raw = min + clampedRatio * span
    const snapped = Math.round((raw - min) / step) * step + min
    const decimals = (String(step).split('.')[1] ?? '').length
    const rounded = Number(clamp(snapped, min, max).toFixed(decimals))
    onValueChange(rounded)
  }

  const updateFromClientX = (clientX: number, allowOverscroll = false) => {
    const el = railRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    if (rect.width <= 0) return
    if (allowOverscroll) {
      applyOverscroll(clientX, rect)
    }
    const rawRatio = isElementRtl(el)
      ? (rect.right - clientX) / rect.width
      : (clientX - rect.left) / rect.width
    commitRatio(rawRatio)
  }

  const handlePointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (isDisabled) return
    if (e.button === 1) {
      e.preventDefault()
      triggerReset()
      return
    }
    if (e.button !== 0) return
    e.preventDefault()
    dragCapture.acquire(e.currentTarget, e.pointerId)

    if (e.pointerType === 'touch' && resetValue !== undefined) {
      longPressStartRef.current = { x: e.clientX, y: e.clientY }
      longPressTimerRef.current = setTimeout(() => {
        longPressTimerRef.current = null
        longPressStartRef.current = null
        triggerReset()
      }, TOUCH_LONG_PRESS_RESET_MS)
      return
    }

    updateFromClientX(e.clientX, false)
  }

  const handlePointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (isDisabled || !dragCapture.isCaptured(e.currentTarget, e.pointerId)) return
    if (longPressStartRef.current) {
      const dist = Math.hypot(
        e.clientX - longPressStartRef.current.x,
        e.clientY - longPressStartRef.current.y,
      )
      if (dist <= 6) return
      cancelLongPress()
    }
    updateFromClientX(e.clientX, true)
  }

  const handleKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (isDisabled) return
    const isRtl = isElementRtl(railRef.current)
    const increaseKey = isRtl ? 'ArrowLeft' : 'ArrowRight'
    const decreaseKey = isRtl ? 'ArrowRight' : 'ArrowLeft'
    if (e.key === increaseKey || e.key === 'ArrowUp') {
      e.preventDefault()
      onValueChange(clamp(Number((value + step).toFixed(4)), min, max))
    } else if (e.key === decreaseKey || e.key === 'ArrowDown') {
      e.preventDefault()
      onValueChange(clamp(Number((value - step).toFixed(4)), min, max))
    } else if (e.key === 'Home') {
      e.preventDefault()
      onValueChange(min)
    } else if (e.key === 'End') {
      e.preventDefault()
      onValueChange(max)
    }
  }

  return (
    <div
      ref={node => {
        railRef.current = node
        fieldCtrl.bindFocusTarget(node)
      }}
      id={fieldCtrl.id}
      role="slider"
      tabIndex={isDisabled ? -1 : 0}
      aria-label={ariaLabel ?? (typeof label === 'string' ? label : messages.sliderLabel)}
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={value}
      aria-valuetext={formatted}
      aria-disabled={isDisabled || undefined}
      aria-invalid={fieldCtrl.invalid || undefined}
      aria-required={fieldCtrl.required || undefined}
      aria-describedby={fieldCtrl.ariaDescribedBy}
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      data-testid={testId}
      data-resetting={resetting ? 'true' : undefined}
      className={[
        'dkf-capsule-slider',
        size === 'sm' ? 'dkf-capsule-slider--sm' : size === 'lg' ? 'dkf-capsule-slider--lg' : null,
      ]
        .filter(Boolean)
        .join(' ')}
      style={isDisabled ? { opacity: 0.48, pointerEvents: 'none' } : undefined}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={e => {
        dragCapture.release(e.currentTarget, e.pointerId)
        releaseOverscroll(true)
        if (longPressTimerRef.current) {
          cancelLongPress()
          updateFromClientX(e.clientX, false)
        }
      }}
      onPointerCancel={e => {
        dragCapture.release(e.currentTarget, e.pointerId)
        cancelLongPress()
        releaseOverscroll(true)
      }}
      onLostPointerCapture={e => {
        dragCapture.release(e.currentTarget, e.pointerId)
        cancelLongPress()
        releaseOverscroll(true)
      }}
      onDoubleClick={triggerReset}
      onKeyDown={handleKeyDown}
    >
      <div className="dkf-capsule-slider__layer dkf-capsule-slider__layer--base" aria-hidden="true">
        <span>{label}</span>
        <span>{formatted}</span>
      </div>
      <div
        className="dkf-capsule-slider__layer dkf-capsule-slider__layer--fill"
        aria-hidden="true"
        style={
          {
            '--dkf-capsule-start': `${startPct.toFixed(2)}%`,
            '--dkf-capsule-end': `${endPct.toFixed(2)}%`,
          } as CSSProperties
        }
      >
        <span>{label}</span>
        <span>{formatted}</span>
      </div>
    </div>
  )
}
