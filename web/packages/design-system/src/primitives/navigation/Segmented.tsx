import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
  type PointerEvent,
  type ReactNode,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { isElementRtl, LabelReserve, type ControlSize } from '../control-contract.ts'

export type SegmentedVariant = 'recessed' | 'surface' | 'soft' | 'glass'

export interface SegmentedOption<T extends string = string> {
  readonly id: T
  readonly label?: string
  readonly ariaLabel?: string
  readonly icon?: ReactNode
  readonly disabled?: boolean
}

export interface SegmentedProps<T extends string = string> {
  readonly options: readonly SegmentedOption<T>[]
  readonly value: T
  readonly onValueChange: (next: T) => void
  readonly ariaLabel: string
  readonly variant?: SegmentedVariant
  readonly size?: ControlSize
  readonly equalWidth?: boolean
  readonly fullWidth?: boolean
  readonly disabled?: boolean
  readonly testId?: string
}

interface MeasuredSegmentedItem<T extends string> {
  readonly id: T
  readonly disabled: boolean
  readonly left: number
  readonly width: number
  readonly center: number
}

const SEGMENTED_DRAG_THRESHOLD_PX = 4

function getVariantTrackInset(variant: SegmentedVariant): number {
  return variant === 'surface' || variant === 'glass' ? 4 : 0
}

function measureElementInRail(
  rail: HTMLDivElement,
  el: HTMLButtonElement,
  railRect: DOMRect | null,
): { left: number; width: number; railWidth: number } | null {
  if (el.offsetWidth > 0 && rail.clientWidth > 0) {
    return {
      left: el.offsetLeft,
      width: el.offsetWidth,
      railWidth: rail.clientWidth,
    }
  }
  const resolvedRailRect = railRect ?? rail.getBoundingClientRect()
  const elRect = el.getBoundingClientRect()
  if (elRect.width > 0 && resolvedRailRect.width > 0) {
    return {
      left: elRect.left - resolvedRailRect.left,
      width: elRect.width,
      railWidth: resolvedRailRect.width,
    }
  }
  return null
}

/**
 * Multi-style direct-draggable sliding Segmented switcher (`recessed` | `surface` | `soft` | `glass`):
 * - `recessed` (default): KIRAKIRA `Segmented.vue` full-height flush thumb + whisper-soft porcelain
 *   inner shadow + equal-width spacious cells + razor-sharp dual-layer `clip-path` inverted ink.
 * - `surface`: Floating elevated ceramic card sliding inside a quiet neutral bay (settings/cards).
 * - `soft`: Zero-track open tinted capsule gliding directly across pure-white or subtle surfaces.
 * - `glass`: Full-pill Tier-1 specular acrylic island with luminous sliding inner capsule.
 * - All 4 styles share transform-immune `offsetLeft`/`offsetWidth` measurement, active-thumb-only
 *   `setPointerCapture` 1:1 drag-follow with velocity snap, and hardware-button zombie-drag self-healing.
 */
export function Segmented<T extends string = string>({
  options,
  value,
  onValueChange,
  ariaLabel,
  variant = 'recessed',
  size = 'md',
  equalWidth,
  fullWidth = false,
  disabled = false,
  testId,
}: SegmentedProps<T>) {
  const resolvedEqualWidth = equalWidth ?? (variant !== 'soft')
  const trackInset = getVariantTrackInset(variant)
  const useInvertedOverlay = variant === 'recessed'

  const railRef = useRef<HTMLDivElement>(null)
  const thumbRef = useRef<HTMLSpanElement>(null)
  const overlayRef = useRef<HTMLDivElement>(null)
  const itemRefs = useRef<Record<string, HTMLButtonElement | null>>({})
  const suppressClickRef = useRef(false)
  const suppressClickTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const dragRef = useRef<{
    pointerId: number
    pointerType: string
    hadButtonsOnDown: boolean
    startX: number
    lastX: number
    lastTime: number
    vx: number
    dragging: boolean
    railWidth: number
    startCenter: number
    minLeft: number
    maxRight: number
    items: readonly MeasuredSegmentedItem<T>[]
    currentLeft: number
    currentWidth: number
  } | null>(null)
  const selectedIndex = Math.max(0, options.findIndex(o => o.id === value))
  const count = Math.max(1, options.length)

  const [thumb, setThumb] = useState<{
    left: number
    width: number
    railWidth: number
    measured: boolean
  }>({
    left: 0,
    width: 0,
    railWidth: 0,
    measured: false,
  })

  const measure = useCallback(() => {
    const rail = railRef.current
    const activeEl = itemRefs.current[value]
    if (rail && activeEl) {
      const box = measureElementInRail(rail, activeEl, null)
      if (box) {
        setThumb(prev =>
          prev.measured &&
          Math.abs(prev.left - box.left) < 0.25 &&
          Math.abs(prev.width - box.width) < 0.25 &&
          Math.abs(prev.railWidth - box.railWidth) < 0.25
            ? prev
            : {
                left: box.left,
                width: box.width,
                railWidth: box.railWidth,
                measured: true,
              },
        )
        return
      }
    }
    setThumb(prev => (prev.measured ? { ...prev, measured: false } : prev))
  }, [value])

  useLayoutEffect(() => {
    measure()
  }, [measure, options, size, variant, resolvedEqualWidth, fullWidth])

  useEffect(() => {
    if (!railRef.current) return
    let active = true
    const ro =
      typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => measure()) : null
    ro?.observe(railRef.current)
    for (const el of Object.values(itemRefs.current)) {
      if (el) ro?.observe(el)
    }
    void document.fonts?.ready?.then(() => {
      if (active) measure()
    })
    return () => {
      active = false
      ro?.disconnect()
    }
  }, [measure, options, variant])

  const applyThumbGeometry = useCallback(
    (left: number, width: number, railWidth: number) => {
      if (thumbRef.current) {
        thumbRef.current.style.width = `${width.toFixed(1)}px`
        thumbRef.current.style.transform = `translate3d(${(left - trackInset).toFixed(1)}px, 0, 0)`
      }
      if (useInvertedOverlay && overlayRef.current) {
        const rightInset = Math.max(0, railWidth - (left + width))
        const leftInset = Math.max(0, left)
        overlayRef.current.style.clipPath = `inset(0px ${rightInset.toFixed(1)}px 0px ${leftInset.toFixed(1)}px round 8px)`
      }
    },
    [trackInset, useInvertedOverlay],
  )

  const snapBackToCurrentValue = useCallback(() => {
    const rail = railRef.current
    const activeEl = itemRefs.current[value]
    if (!rail || !activeEl) return
    const box = measureElementInRail(rail, activeEl, null)
    if (box) {
      applyThumbGeometry(box.left, box.width, box.railWidth)
    }
  }, [applyThumbGeometry, value])

  const clearDragSession = useCallback(
    (snapBack: boolean) => {
      const session = dragRef.current
      const rail = railRef.current
      if (!session) return
      dragRef.current = null

      if (rail) {
        delete rail.dataset.dragging
        delete rail.dataset.pressedActive
        try {
          if (rail.hasPointerCapture?.(session.pointerId)) {
            rail.releasePointerCapture?.(session.pointerId)
          }
        } catch {
          // Safe cleanup for synthetic pointers
        }
      }

      if (snapBack) {
        snapBackToCurrentValue()
      }
    },
    [snapBackToCurrentValue],
  )

  useEffect(() => {
    const handleWindowBlur = () => {
      if (dragRef.current) {
        clearDragSession(true)
      }
    }
    const handleWindowPointerEnd = (event: globalThis.PointerEvent) => {
      const session = dragRef.current
      if (!session || session.pointerId !== event.pointerId) return
      clearDragSession(true)
    }
    window.addEventListener('blur', handleWindowBlur)
    window.addEventListener('pointerup', handleWindowPointerEnd, false)
    window.addEventListener('pointercancel', handleWindowPointerEnd, false)
    return () => {
      window.removeEventListener('blur', handleWindowBlur)
      window.removeEventListener('pointerup', handleWindowPointerEnd, false)
      window.removeEventListener('pointercancel', handleWindowPointerEnd, false)
      if (suppressClickTimerRef.current !== null) {
        clearTimeout(suppressClickTimerRef.current)
      }
    }
  }, [clearDragSession])

  const handlePointerDown = useCallback(
    (event: PointerEvent<HTMLDivElement>) => {
      if (disabled || event.button !== 0) return
      const rail = railRef.current
      if (!rail) return
      const railRect = rail.getBoundingClientRect()
      const railWidth = rail.clientWidth > 0 ? rail.clientWidth : railRect.width
      if (railWidth <= 0) return

      const measuredItems: MeasuredSegmentedItem<T>[] = []
      for (const option of options) {
        const el = itemRefs.current[option.id]
        if (!el) continue
        const box = measureElementInRail(rail, el, railRect)
        if (!box) continue
        measuredItems.push({
          id: option.id,
          disabled: Boolean(option.disabled),
          left: box.left,
          width: box.width,
          center: box.left + box.width / 2,
        })
      }
      if (measuredItems.length < 2) return
      measuredItems.sort((a, b) => a.left - b.left)

      const activeBox = measuredItems.find(item => item.id === value)
      const activeEl = itemRefs.current[value]
      if (!activeBox || !activeEl) return

      // Only initiate thumb press/drag when the pointer targets the currently active thumb/item
      // (matching KIRAKIRA Segmented.vue). Pressing an inactive tab stays a clean tap/click target.
      const targetNode = event.target as Node | null
      const hitActiveButton = Boolean(targetNode && activeEl.contains(targetNode))
      const relX = event.clientX - railRect.left
      const hitActiveThumbBounds =
        targetNode === rail && relX >= activeBox.left && relX <= activeBox.left + activeBox.width
      if (!hitActiveButton && !hitActiveThumbBounds) {
        return
      }

      const firstBox = measuredItems[0]
      const lastBox = measuredItems[measuredItems.length - 1]
      if (!firstBox || !lastBox) return

      rail.dataset.pressedActive = 'true'
      try {
        rail.setPointerCapture?.(event.pointerId)
      } catch {
        // Ignore synthetic pointers in unit tests
      }

      dragRef.current = {
        pointerId: event.pointerId,
        pointerType: event.pointerType || 'mouse',
        hadButtonsOnDown: (event.buttons & 1) !== 0,
        startX: event.clientX,
        lastX: event.clientX,
        lastTime: performance.now(),
        vx: 0,
        dragging: false,
        railWidth,
        startCenter: activeBox.center,
        minLeft: firstBox.left,
        maxRight: lastBox.left + lastBox.width,
        items: measuredItems,
        currentLeft: activeBox.left,
        currentWidth: activeBox.width,
      }
    },
    [disabled, options, value],
  )

  const handlePointerMove = useCallback(
    (event: PointerEvent<HTMLDivElement>) => {
      const session = dragRef.current
      const rail = railRef.current
      if (!session || session.pointerId !== event.pointerId || !rail) return

      if (session.pointerType === 'mouse' && session.hadButtonsOnDown && (event.buttons & 1) === 0) {
        clearDragSession(true)
        return
      }

      const deltaX = event.clientX - session.startX
      if (!session.dragging) {
        if (Math.abs(deltaX) <= SEGMENTED_DRAG_THRESHOLD_PX) return
        session.dragging = true
        rail.dataset.dragging = 'true'
      }

      const now = performance.now()
      const dt = Math.max(1, now - session.lastTime)
      session.vx = (event.clientX - session.lastX) / dt
      session.lastX = event.clientX
      session.lastTime = now

      const targetCenter = session.startCenter + deltaX
      const items = session.items
      let width = session.currentWidth

      const first = items[0]
      const last = items[items.length - 1]
      if (first && last) {
        if (targetCenter <= first.center) {
          width = first.width
        } else if (targetCenter >= last.center) {
          width = last.width
        } else {
          for (let i = 0; i < items.length - 1; i++) {
            const leftItem = items[i]
            const rightItem = items[i + 1]
            if (!leftItem || !rightItem) continue
            if (targetCenter >= leftItem.center && targetCenter <= rightItem.center) {
              const span = Math.max(1, rightItem.center - leftItem.center)
              const t = (targetCenter - leftItem.center) / span
              width = leftItem.width + (rightItem.width - leftItem.width) * t
              break
            }
          }
        }
      }

      const clampedLeft = Math.max(
        session.minLeft,
        Math.min(session.maxRight - width, targetCenter - width / 2),
      )
      session.currentLeft = clampedLeft
      session.currentWidth = width
      applyThumbGeometry(clampedLeft, width, session.railWidth)
    },
    [applyThumbGeometry, clearDragSession],
  )

  const finishDrag = useCallback(
    (event: PointerEvent<HTMLDivElement>, cancelled: boolean) => {
      const session = dragRef.current
      const rail = railRef.current
      if (!session || session.pointerId !== event.pointerId) return
      dragRef.current = null

      const wasDragging = session.dragging
      if (rail) {
        delete rail.dataset.dragging
        delete rail.dataset.pressedActive
        try {
          if (rail.hasPointerCapture?.(event.pointerId)) {
            rail.releasePointerCapture?.(event.pointerId)
          }
        } catch {
          // Safe cleanup for synthetic pointers
        }
      }

      if (!wasDragging) return

      suppressClickRef.current = true
      if (suppressClickTimerRef.current !== null) {
        clearTimeout(suppressClickTimerRef.current)
      }
      suppressClickTimerRef.current = setTimeout(() => {
        suppressClickRef.current = false
        suppressClickTimerRef.current = null
      }, 80)

      const enabledItems = session.items.filter(item => !item.disabled)
      let target = session.items.find(item => item.id === value) ?? enabledItems[0]

      if (!cancelled && enabledItems.length > 0) {
        const projectedCenter =
          session.currentLeft + session.currentWidth / 2 + session.vx * 85
        let best = enabledItems[0]
        let bestDist = best ? Math.abs(best.center - projectedCenter) : Number.POSITIVE_INFINITY
        for (const candidate of enabledItems) {
          const dist = Math.abs(candidate.center - projectedCenter)
          if (dist < bestDist) {
            best = candidate
            bestDist = dist
          }
        }
        if (best) target = best
      }

      if (target) {
        applyThumbGeometry(target.left, target.width, session.railWidth)
        if (target.id !== value) {
          onValueChange(target.id)
        }
      }
    },
    [applyThumbGeometry, onValueChange, value],
  )

  const handleClickCapture = useCallback((event: MouseEvent<HTMLDivElement>) => {
    if (!suppressClickRef.current) return
    event.preventDefault()
    event.stopPropagation()
    suppressClickRef.current = false
  }, [])

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (disabled) return
    const enabled = options.filter(o => !o.disabled)
    if (enabled.length === 0) return
    const cur = enabled.findIndex(o => o.id === value)
    const rtl = isElementRtl(railRef.current)
    const nextArrow = rtl ? 'ArrowLeft' : 'ArrowRight'
    const prevArrow = rtl ? 'ArrowRight' : 'ArrowLeft'

    if (event.key === nextArrow || event.key === 'ArrowDown') {
      event.preventDefault()
      const next = enabled[(Math.max(0, cur) + 1) % enabled.length]
      if (next) {
        onValueChange(next.id)
        itemRefs.current[next.id]?.focus()
      }
    } else if (event.key === prevArrow || event.key === 'ArrowUp') {
      event.preventDefault()
      const prev = enabled[(Math.max(0, cur) - 1 + enabled.length) % enabled.length]
      if (prev) {
        onValueChange(prev.id)
        itemRefs.current[prev.id]?.focus()
      }
    } else if (event.key === 'Home') {
      event.preventDefault()
      const first = enabled[0]
      if (first) {
        onValueChange(first.id)
        itemRefs.current[first.id]?.focus()
      }
    } else if (event.key === 'End') {
      event.preventDefault()
      const last = enabled[enabled.length - 1]
      if (last) {
        onValueChange(last.id)
        itemRefs.current[last.id]?.focus()
      }
    }
  }

  const clipPathValue = thumb.measured
    ? `inset(0px ${Math.max(0, thumb.railWidth - (thumb.left + thumb.width))}px 0px ${Math.max(0, thumb.left)}px round 8px)`
    : `inset(0px ${(((count - 1 - selectedIndex) / count) * 100).toFixed(3)}% 0px ${((selectedIndex / count) * 100).toFixed(3)}% round 8px)`

  return (
    <div
      ref={railRef}
      role="radiogroup"
      aria-label={ariaLabel}
      data-testid={testId}
      data-variant={variant}
      data-measured={thumb.measured ? 'true' : undefined}
      className={[
        'dkf-segmented',
        `dkf-segmented--${variant}`,
        variant === 'glass' ? 'dkf-acrylic dkf-acrylic--radius-pill' : null,
        resolvedEqualWidth ? 'dkf-segmented--equal' : null,
        size === 'sm' ? 'dkf-segmented--sm' : size === 'lg' ? 'dkf-segmented--lg' : null,
        fullWidth ? 'dkf-segmented--full' : null,
      ]
        .filter(Boolean)
        .join(' ')}
      style={disabled ? { opacity: 0.46, pointerEvents: 'none' } : undefined}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={e => finishDrag(e, false)}
      onPointerCancel={e => finishDrag(e, true)}
      onLostPointerCapture={() => clearDragSession(true)}
      onClickCapture={handleClickCapture}
      onKeyDown={handleKeyDown}
    >
      <span
        ref={thumbRef}
        aria-hidden="true"
        className="dkf-segmented__thumb"
        style={
          thumb.measured
            ? {
                width: `${thumb.width}px`,
                transform: `translate3d(${thumb.left - trackInset}px, 0, 0)`,
              }
            : {
                width:
                  trackInset > 0
                    ? `calc((100% - ${trackInset * 2}px) / ${count})`
                    : `calc(100% / ${count})`,
                transform: `translate3d(${selectedIndex * 100}%, 0, 0)`,
              }
        }
      />
      {options.map(option => {
        const checked = option.id === value
        const itemDisabled = disabled || Boolean(option.disabled)
        const iconOnly = !option.label
        return (
          <button
            {...rippleProps({
              disabled: itemDisabled,
              tone: checked && useInvertedOverlay ? 'on-accent' : 'tinted',
            })}
            key={option.id}
            ref={el => {
              itemRefs.current[option.id] = el
            }}
            type="button"
            role="radio"
            tabIndex={checked ? 0 : -1}
            disabled={itemDisabled}
            aria-checked={checked}
            aria-label={option.ariaLabel ?? option.label}
            data-icon-only={iconOnly ? 'true' : undefined}
            data-testid={testId ? `${testId}-${option.id}` : undefined}
            className="dkf-segmented__item"
            onClick={() => {
              if (!itemDisabled && !suppressClickRef.current && option.id !== value) {
                onValueChange(option.id)
              }
            }}
          >
            <span className="dkf-segmented__item-inner">
              {option.icon}
              {option.label ? <LabelReserve>{option.label}</LabelReserve> : null}
            </span>
          </button>
        )
      })}
      {useInvertedOverlay ? (
        <div
          ref={overlayRef}
          aria-hidden="true"
          className="dkf-segmented__overlay"
          style={{ clipPath: clipPathValue }}
        >
          {options.map(option => {
            const checked = option.id === value
            const iconOnly = !option.label
            return (
              <span
                key={option.id}
                data-active={checked ? 'true' : undefined}
                data-icon-only={iconOnly ? 'true' : undefined}
                className="dkf-segmented__overlay-item"
              >
                <span className="dkf-segmented__item-inner">
                  {option.icon}
                  {option.label ? <LabelReserve>{option.label}</LabelReserve> : null}
                </span>
              </span>
            )
          })}
        </div>
      ) : null}
    </div>
  )
}
