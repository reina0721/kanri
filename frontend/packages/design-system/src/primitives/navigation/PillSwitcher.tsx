import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { isElementRtl, LabelReserve, type ControlSize } from '../control-contract.ts'

export interface PillSwitcherOption<T extends string = string> {
  readonly id: T
  readonly label: string
  readonly ariaLabel?: string
  readonly icon?: ReactNode
  readonly badge?: string | number
  readonly disabled?: boolean
}

export interface PillSwitcherProps<T extends string = string> {
  readonly options: readonly PillSwitcherOption<T>[]
  readonly value: T
  readonly onValueChange: (next: T) => void
  readonly ariaLabel: string
  readonly size?: ControlSize
  readonly tone?: 'soft' | 'chip'
  readonly wrap?: boolean
  readonly disabled?: boolean
  readonly testId?: string
}

/**
 * Sliding zero-groove capsule switcher (`soft` tinted pill or `chip` floating ceramic pill):
 * - Measures transform-immune layout coordinates (`offsetLeft` / `offsetWidth`) so single-row
 *   switchers glide smoothly across options with zero CLS; gracefully falls back to per-pill
 *   active fill if narrow viewports wrap items onto multiple lines.
 * - Full WAI-ARIA `radiogroup` with RTL-aware arrow keys, zero-CLS bold weight reservation,
 *   and O(1) document-delegated ripples.
 */
export function PillSwitcher<T extends string = string>({
  options,
  value,
  onValueChange,
  ariaLabel,
  size = 'md',
  tone = 'soft',
  wrap = true,
  disabled = false,
  testId,
}: PillSwitcherProps<T>) {
  const railRef = useRef<HTMLDivElement>(null)
  const itemRefs = useRef<Record<string, HTMLButtonElement | null>>({})
  const thumbInset = tone === 'chip' ? 3 : 0

  const [thumb, setThumb] = useState<{
    left: number
    width: number
    sliding: boolean
  }>({
    left: 0,
    width: 0,
    sliding: false,
  })

  const measure = useCallback(() => {
    const rail = railRef.current
    const activeEl = itemRefs.current[value]
    if (!rail || !activeEl || activeEl.offsetWidth <= 0) {
      setThumb(prev => (prev.sliding ? { ...prev, sliding: false } : prev))
      return
    }

    let firstTop: number | null = null
    let wrapped = false
    for (const opt of options) {
      const el = itemRefs.current[opt.id]
      if (!el || el.offsetWidth <= 0) continue
      if (firstTop === null) {
        firstTop = el.offsetTop
      } else if (Math.abs(el.offsetTop - firstTop) > 4) {
        wrapped = true
        break
      }
    }

    if (wrapped) {
      setThumb(prev => (prev.sliding ? { ...prev, sliding: false } : prev))
      return
    }

    const left = activeEl.offsetLeft
    const width = activeEl.offsetWidth
    setThumb(prev =>
      prev.sliding && Math.abs(prev.left - left) < 0.25 && Math.abs(prev.width - width) < 0.25
        ? prev
        : { left, width, sliding: true },
    )
  }, [options, value])

  useLayoutEffect(() => {
    measure()
  }, [measure, size, tone, wrap])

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
  }, [measure, options])

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (disabled) return
    const enabled = options.filter(opt => !opt.disabled)
    if (enabled.length === 0) return
    const currentIdx = enabled.findIndex(opt => opt.id === value)
    const rtl = isElementRtl(railRef.current)
    const nextArrow = rtl ? 'ArrowLeft' : 'ArrowRight'
    const prevArrow = rtl ? 'ArrowRight' : 'ArrowLeft'

    let target: PillSwitcherOption<T> | undefined
    if (event.key === nextArrow || event.key === 'ArrowDown') {
      event.preventDefault()
      target = enabled[(Math.max(0, currentIdx) + 1) % enabled.length]
    } else if (event.key === prevArrow || event.key === 'ArrowUp') {
      event.preventDefault()
      target = enabled[(Math.max(0, currentIdx) - 1 + enabled.length) % enabled.length]
    } else if (event.key === 'Home') {
      event.preventDefault()
      target = enabled[0]
    } else if (event.key === 'End') {
      event.preventDefault()
      target = enabled[enabled.length - 1]
    }

    if (target) {
      if (target.id !== value) onValueChange(target.id)
      itemRefs.current[target.id]?.focus()
    }
  }

  return (
    <div
      ref={railRef}
      role="radiogroup"
      aria-label={ariaLabel}
      data-testid={testId}
      data-tone={tone}
      data-sliding={thumb.sliding ? 'true' : undefined}
      className={[
        'dkf-pill-switcher',
        size === 'sm' ? 'dkf-pill-switcher--sm' : size === 'lg' ? 'dkf-pill-switcher--lg' : null,
        tone === 'chip' ? 'dkf-pill-switcher--chip' : null,
        wrap ? 'dkf-pill-switcher--wrap' : null,
      ]
        .filter(Boolean)
        .join(' ')}
      style={disabled ? { opacity: 0.48, pointerEvents: 'none' } : undefined}
      onKeyDown={handleKeyDown}
    >
      {thumb.sliding ? (
        <span
          aria-hidden="true"
          className="dkf-pill-switcher__thumb"
          style={{
            width: `${thumb.width}px`,
            transform: `translate3d(${thumb.left - thumbInset}px, 0, 0)`,
          }}
        />
      ) : null}
      {options.map(option => {
        const checked = option.id === value
        const itemDisabled = disabled || Boolean(option.disabled)
        return (
          <button
            {...rippleProps({
              disabled: itemDisabled,
              tone: checked ? 'tinted' : 'neutral',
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
            data-testid={testId ? `${testId}-${option.id}` : undefined}
            className="dkf-pill-switcher__item"
            onClick={() => {
              if (!itemDisabled && option.id !== value) {
                onValueChange(option.id)
              }
            }}
          >
            {option.icon}
            <LabelReserve>{option.label}</LabelReserve>
            {option.badge !== undefined ? (
              <span className="dkf-pill-switcher__badge dkf-tabular">{option.badge}</span>
            ) : null}
          </button>
        )
      })}
    </div>
  )
}
