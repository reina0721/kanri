import { Slider as BaseSlider } from '@base-ui/react/slider'
import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import { isReducedMotionPreferred } from '../../motion/ripple.ts'
import {
  isElementRtl,
  useDesignSystemMessages,
  useFieldControl,
  type ControlSize,
} from '../control-contract.ts'

export type SliderBufferedSegment = readonly [startRatio: number, endRatio: number]

export interface SliderProps<V extends number | readonly [number, number] = number> {
  readonly id?: string
  readonly value: V
  readonly onValueChange: (next: V) => void
  readonly min?: number
  readonly max?: number
  readonly step?: number
  /**
   * Optional bipolar origin (e.g. `origin={0}` for audio pitch `-24 .. +24`),
   * expanding the accent fill leftward or rightward from `origin` rather than always from `min`.
   */
  readonly origin?: number
  readonly resetValue?: V
  readonly size?: ControlSize
  readonly buffered?: readonly SliderBufferedSegment[]
  readonly tooltip?: false | 'current' | 'cursor'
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
 * KIRAKIRA-inspired elastic Slider wrapping `@base-ui/react/slider`:
 * - Supports single-thumb scalar values, dual-thumb `[min, max]` range intervals, bipolar centered-zero
 *   fills (`origin={0}` with pointer-only magnetic detent), normalized `[0..1, 0..1]` media `buffered`
 *   segments, pure-`transform` hyperbolic overscroll rubber-banding, and RTL direction mirroring.
 * - Middle-click, double-click, OR `500ms` touch long-press smoothly glides back to `resetValue`.
 */
export function Slider<V extends number | readonly [number, number] = number>({
  id: propId,
  value,
  onValueChange,
  min = 0,
  max = 100,
  step = 1,
  origin,
  resetValue,
  size = 'md',
  buffered,
  tooltip = 'current',
  formatValue = v => String(Math.round(v * 100) / 100),
  invalid: propInvalid,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  testId,
}: SliderProps<V>) {
  const messages = useDesignSystemMessages()
  const resolvedAriaLabel = ariaLabel ?? messages.sliderLabel
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const isDisabled = fieldCtrl.disabled
  const controlRef = useRef<HTMLDivElement>(null)
  const trackRef = useRef<HTMLDivElement>(null)
  const bubbleRef = useRef<HTMLSpanElement>(null)
  const isPointerDraggingRef = useRef(false)
  const hadMouseButtonsOnDownRef = useRef(false)
  const longPressTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const longPressStartRef = useRef<{ x: number; y: number } | null>(null)
  const resetTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const cursorRatioRef = useRef<number>(0.5)

  const [hovered, setHovered] = useState(false)
  const [cursorValue, setCursorValue] = useState<number | null>(null)
  const [dragging, setDragging] = useState(false)
  const [resetting, setResetting] = useState(false)

  const isRange = Array.isArray(value)
  const span = Math.max(1e-6, max - min)

  const cancelLongPress = () => {
    if (longPressTimerRef.current) {
      clearTimeout(longPressTimerRef.current)
      longPressTimerRef.current = null
    }
    longPressStartRef.current = null
  }

  const releaseOverscroll = (animated: boolean) => {
    const track = trackRef.current
    if (!track) return
    if (!track.dataset.overscrolling && !track.style.transform) return
    delete track.dataset.overscrolling
    track.style.transition = animated ? 'transform 220ms var(--dkf-ease-out-damped)' : 'none'
    track.style.transform = ''
  }

  const applyOverscrollFromPointer = (clientX: number, rect: DOMRect) => {
    const track = trackRef.current
    if (!track || isReducedMotionPreferred()) return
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
    const scaleY = 1 - stretch * 0.025
    track.dataset.overscrolling = overflowPx < 0 ? 'start' : 'end'
    track.style.transition = 'none'
    track.style.transformOrigin = overflowPx < 0 ? 'right center' : 'left center'
    track.style.transform = `translate3d(${pullX.toFixed(2)}px, 0, 0) scale(${scaleX.toFixed(4)}, ${scaleY.toFixed(4)})`
  }

  const endPointerDrag = () => {
    cancelLongPress()
    if (!isPointerDraggingRef.current) return
    isPointerDraggingRef.current = false
    hadMouseButtonsOnDownRef.current = false
    releaseOverscroll(true)
    setDragging(false)
  }

  useEffect(() => {
    const handleGlobalRelease = () => {
      if (!isPointerDraggingRef.current) return
      cancelLongPress()
      isPointerDraggingRef.current = false
      hadMouseButtonsOnDownRef.current = false
      releaseOverscroll(true)
      setDragging(false)
    }
    window.addEventListener('pointerup', handleGlobalRelease, true)
    window.addEventListener('pointercancel', handleGlobalRelease, true)
    window.addEventListener('blur', handleGlobalRelease)
    return () => {
      window.removeEventListener('pointerup', handleGlobalRelease, true)
      window.removeEventListener('pointercancel', handleGlobalRelease, true)
      window.removeEventListener('blur', handleGlobalRelease)
      cancelLongPress()
      if (resetTimerRef.current) clearTimeout(resetTimerRef.current)
    }
  }, [])

  const handleReset = () => {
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

  const handlePointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (
      isPointerDraggingRef.current &&
      hadMouseButtonsOnDownRef.current &&
      e.pointerType === 'mouse' &&
      (e.buttons & 1) === 0
    ) {
      endPointerDrag()
      return
    }
    if (longPressStartRef.current) {
      const moved = Math.hypot(
        e.clientX - longPressStartRef.current.x,
        e.clientY - longPressStartRef.current.y,
      )
      if (moved > 8) {
        cancelLongPress()
      }
    }
    const needsCursorCoords = tooltip === 'cursor' && e.pointerType !== 'touch' && !isPointerDraggingRef.current
    if (!isPointerDraggingRef.current && !needsCursorCoords) return

    if (!controlRef.current) return
    const rect = controlRef.current.getBoundingClientRect()
    if (rect.width <= 0) return

    if (isPointerDraggingRef.current) {
      applyOverscrollFromPointer(e.clientX, rect)
    }

    if (!needsCursorCoords) return
    const rawRatio = isElementRtl(controlRef.current)
      ? (rect.right - e.clientX) / rect.width
      : (e.clientX - rect.left) / rect.width
    const clampedRatio = clamp(rawRatio, 0, 1)
    cursorRatioRef.current = clampedRatio
    if (bubbleRef.current) {
      bubbleRef.current.style.insetInlineStart = `${(clamp(clampedRatio, 0.04, 0.96) * 100).toFixed(2)}%`
    }
    const raw = min + clampedRatio * span
    const stepped = Math.round((raw - min) / step) * step + min
    const quantized = clamp(stepped, min, max)
    setCursorValue(prev => (prev === quantized ? prev : quantized))
  }

  let bubbleRatio: number | null = null
  let bubbleText = ''
  if (tooltip !== false && (hovered || dragging)) {
    if (tooltip === 'cursor' && cursorValue !== null && !dragging) {
      bubbleRatio = cursorRatioRef.current
      bubbleText = formatValue(cursorValue)
    } else if (isRange) {
      const pair = value as readonly [number, number]
      const r0 = clamp((pair[0] - min) / span, 0, 1)
      const r1 = clamp((pair[1] - min) / span, 0, 1)
      bubbleRatio = (r0 + r1) / 2
      bubbleText = `${formatValue(pair[0])} – ${formatValue(pair[1])}`
    } else {
      const scalar = value as number
      bubbleRatio = clamp((scalar - min) / span, 0, 1)
      bubbleText = formatValue(scalar)
    }
  }

  const hasBipolarOrigin = !isRange && typeof origin === 'number' && origin > min && origin < max
  const bipolarStartRatio = hasBipolarOrigin
    ? Math.min(clamp(((value as number) - min) / span, 0, 1), clamp((origin - min) / span, 0, 1))
    : 0
  const bipolarEndRatio = hasBipolarOrigin
    ? Math.max(clamp(((value as number) - min) / span, 0, 1), clamp((origin - min) / span, 0, 1))
    : 0
  const originRatio = hasBipolarOrigin ? clamp((origin - min) / span, 0, 1) : null

  return (
    <BaseSlider.Root
      id={fieldCtrl.id}
      value={value as number | readonly number[]}
      min={min}
      max={max}
      step={step}
      disabled={isDisabled}
      thumbAlignment="edge"
      data-testid={testId}
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      data-resetting={resetting ? 'true' : undefined}
      className={[
        'dkf-slider',
        size === 'sm' ? 'dkf-slider--sm' : size === 'lg' ? 'dkf-slider--lg' : null,
      ]
        .filter(Boolean)
        .join(' ')}
      onValueChange={next => {
        if (isRange && Array.isArray(next)) {
          onValueChange([next[0] ?? min, next[1] ?? max] as unknown as V)
        } else if (typeof next === 'number') {
          let resolved = next
          if (hasBipolarOrigin && isPointerDraggingRef.current) {
            const snapWindow = span * BIPOLAR_MAGNETIC_SNAP_RATIO
            if (Math.abs(resolved - origin) <= snapWindow) {
              resolved = origin
            }
          }
          onValueChange(resolved as unknown as V)
        }
      }}
    >
      <BaseSlider.Control
        ref={controlRef}
        className="dkf-slider__control"
        onKeyDown={() => {
          isPointerDraggingRef.current = false
        }}
        onPointerEnter={e => {
          if (e.pointerType === 'touch' || tooltip === false) return
          setHovered(true)
          if (tooltip === 'cursor' && controlRef.current) {
            const rect = controlRef.current.getBoundingClientRect()
            if (rect.width > 0) {
              const rawRatio = isElementRtl(controlRef.current)
                ? (rect.right - e.clientX) / rect.width
                : (e.clientX - rect.left) / rect.width
              const clampedRatio = clamp(rawRatio, 0, 1)
              cursorRatioRef.current = clampedRatio
              const raw = min + clampedRatio * span
              const stepped = Math.round((raw - min) / step) * step + min
              setCursorValue(clamp(stepped, min, max))
            }
          }
        }}
        onPointerMove={handlePointerMove}
        onPointerLeave={() => {
          setHovered(false)
          setCursorValue(null)
          cancelLongPress()
        }}
        onPointerDown={e => {
          if (e.button === 1) {
            e.preventDefault()
            handleReset()
            return
          }
          if (e.pointerType === 'touch' && resetValue !== undefined && !isDisabled) {
            longPressStartRef.current = { x: e.clientX, y: e.clientY }
            longPressTimerRef.current = setTimeout(() => {
              longPressTimerRef.current = null
              longPressStartRef.current = null
              isPointerDraggingRef.current = false
              hadMouseButtonsOnDownRef.current = false
              setDragging(false)
              handleReset()
            }, TOUCH_LONG_PRESS_RESET_MS)
          }
          hadMouseButtonsOnDownRef.current = (e.buttons & 1) !== 0
          isPointerDraggingRef.current = true
          setDragging(true)
        }}
        onPointerUp={endPointerDrag}
        onPointerCancel={endPointerDrag}
        onLostPointerCapture={endPointerDrag}
        onDoubleClick={handleReset}
      >
        <BaseSlider.Track ref={trackRef} className="dkf-slider__track">
          {buffered?.map(([start, end], idx) => {
            const s = clamp(start, 0, 1)
            const e = clamp(end, s, 1)
            return (
              <span
                key={idx}
                aria-hidden="true"
                className="dkf-slider__buffered"
                style={{
                  insetInlineStart: `${(s * 100).toFixed(2)}%`,
                  width: `${((e - s) * 100).toFixed(2)}%`,
                }}
              />
            )
          })}
          {originRatio !== null ? (
            <span
              aria-hidden="true"
              className="dkf-slider__origin-tick"
              style={{ insetInlineStart: `${(originRatio * 100).toFixed(2)}%` }}
            />
          ) : null}
          {hasBipolarOrigin ? (
            <span
              aria-hidden="true"
              className="dkf-slider__bipolar-fill"
              style={{
                insetInlineStart: `${(bipolarStartRatio * 100).toFixed(2)}%`,
                width: `${((bipolarEndRatio - bipolarStartRatio) * 100).toFixed(2)}%`,
              }}
            />
          ) : (
            <BaseSlider.Indicator className="dkf-slider__indicator" />
          )}
          {isRange ? (
            <>
              <BaseSlider.Thumb
                index={0}
                ref={el => fieldCtrl.bindFocusTarget(el?.querySelector('input') ?? el)}
                aria-invalid={fieldCtrl.invalid || undefined}
                aria-required={fieldCtrl.required || undefined}
                aria-describedby={fieldCtrl.ariaDescribedBy}
                className="dkf-slider__thumb"
                getAriaLabel={() => `${resolvedAriaLabel} ${messages.sliderRangeStart}`}
              />
              <BaseSlider.Thumb
                index={1}
                aria-invalid={fieldCtrl.invalid || undefined}
                aria-required={fieldCtrl.required || undefined}
                aria-describedby={fieldCtrl.ariaDescribedBy}
                className="dkf-slider__thumb"
                getAriaLabel={() => `${resolvedAriaLabel} ${messages.sliderRangeEnd}`}
              />
            </>
          ) : (
            <BaseSlider.Thumb
              index={0}
              ref={el => fieldCtrl.bindFocusTarget(el?.querySelector('input') ?? el)}
              aria-invalid={fieldCtrl.invalid || undefined}
              aria-required={fieldCtrl.required || undefined}
              aria-describedby={fieldCtrl.ariaDescribedBy}
              className="dkf-slider__thumb"
              getAriaLabel={() => resolvedAriaLabel}
            />
          )}
        </BaseSlider.Track>
        {bubbleRatio !== null ? (
          <span
            ref={bubbleRef}
            aria-hidden="true"
            className="dkf-slider__bubble"
            style={{ insetInlineStart: `${(clamp(bubbleRatio, 0.04, 0.96) * 100).toFixed(2)}%` }}
          >
            {bubbleText}
          </span>
        ) : null}
      </BaseSlider.Control>
    </BaseSlider.Root>
  )
}
