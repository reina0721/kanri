import { ArrowUp } from 'lucide-react'
import { useRef, type KeyboardEvent } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { isElementRtl, useDesignSystemMessages, type ControlSize } from '../control-contract.ts'

export type SortDirection = 'asc' | 'desc'

export interface SortOption<T extends string = string> {
  readonly id: T
  readonly label: string
  readonly bidirectional?: boolean
  readonly defaultOrder?: SortDirection
}

export interface SortControlProps<T extends string = string> {
  readonly options: readonly SortOption<T>[]
  readonly sortBy: T
  readonly sortOrder: SortDirection
  readonly onSortChange: (sortBy: T, sortOrder: SortDirection) => void
  readonly size?: Exclude<ControlSize, 'lg'>
  readonly disabled?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
}

/**
 * KIRAKIRA-Cerasus `Sort.vue`-inspired borderless sort bar:
 * - Aligned to `32px (sm) / 38px (md)` toolbar height grid.
 * - Active sort pill displays a 3px left accent indicator; clicking flips `desc` ↔ `asc` with 180° arrow rotation.
 * - Supports roving keyboard `ArrowLeft / ArrowRight / Home / End` navigation.
 */
export function SortControl<T extends string = string>({
  options,
  sortBy,
  sortOrder,
  onSortChange,
  size = 'sm',
  disabled = false,
  ariaLabel,
  testId,
}: SortControlProps<T>) {
  const messages = useDesignSystemMessages()
  const groupRef = useRef<HTMLDivElement>(null)
  const itemRefs = useRef<Record<string, HTMLButtonElement | null>>({})

  const handleKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (disabled || options.length === 0) return
    const idx = Math.max(0, options.findIndex(o => o.id === sortBy))
    const rtl = isElementRtl(groupRef.current)
    const nextKey = rtl ? 'ArrowLeft' : 'ArrowRight'
    const prevKey = rtl ? 'ArrowRight' : 'ArrowLeft'
    if (e.key === nextKey) {
      e.preventDefault()
      const next = options[(idx + 1) % options.length]
      if (next) {
        onSortChange(next.id, next.defaultOrder ?? 'desc')
        itemRefs.current[next.id]?.focus()
      }
    } else if (e.key === prevKey) {
      e.preventDefault()
      const prev = options[(idx - 1 + options.length) % options.length]
      if (prev) {
        onSortChange(prev.id, prev.defaultOrder ?? 'desc')
        itemRefs.current[prev.id]?.focus()
      }
    } else if (e.key === 'Home') {
      e.preventDefault()
      const first = options[0]
      if (first) {
        onSortChange(first.id, first.defaultOrder ?? 'desc')
        itemRefs.current[first.id]?.focus()
      }
    } else if (e.key === 'End') {
      e.preventDefault()
      const last = options[options.length - 1]
      if (last) {
        onSortChange(last.id, last.defaultOrder ?? 'desc')
        itemRefs.current[last.id]?.focus()
      }
    }
  }

  return (
    <div
      ref={groupRef}
      role="group"
      aria-label={ariaLabel ?? messages.sortOrderLabel}
      data-testid={testId}
      className={['dkf-sort-control', size === 'md' ? 'dkf-sort-control--md' : null]
        .filter(Boolean)
        .join(' ')}
      style={disabled ? { opacity: 0.48, pointerEvents: 'none' } : undefined}
      onKeyDown={handleKeyDown}
    >
      {options.map(opt => {
        const active = opt.id === sortBy
        const bidirectional = opt.bidirectional ?? true
        return (
          <SortButton
            key={opt.id}
            label={opt.label}
            active={active}
            bidirectional={bidirectional}
            sortOrder={sortOrder}
            size={size}
            disabled={disabled}
            testId={testId ? `${testId}-${opt.id}` : undefined}
            bindRef={el => {
              itemRefs.current[opt.id] = el
            }}
            onClick={() => {
              if (disabled) return
              if (!active) {
                onSortChange(opt.id, opt.defaultOrder ?? 'desc')
              } else if (bidirectional) {
                onSortChange(opt.id, sortOrder === 'desc' ? 'asc' : 'desc')
              }
            }}
          />
        )
      })}
    </div>
  )
}

function SortButton({
  label,
  active,
  bidirectional,
  sortOrder,
  size,
  disabled,
  testId,
  bindRef,
  onClick,
}: {
  readonly label: string
  readonly active: boolean
  readonly bidirectional: boolean
  readonly sortOrder: SortDirection
  readonly size: 'sm' | 'md'
  readonly disabled: boolean
  readonly testId?: string
  readonly bindRef: (el: HTMLButtonElement | null) => void
  readonly onClick: () => void
}) {
  return (
    <button
      {...rippleProps({ disabled, tone: active ? 'tinted' : 'neutral' })}
      ref={bindRef}
      type="button"
      tabIndex={active ? 0 : -1}
      disabled={disabled}
      aria-pressed={active}
      data-active={active ? 'true' : 'false'}
      data-testid={testId}
      className={['dkf-sort-item', size === 'md' ? 'dkf-sort-item--md' : null]
        .filter(Boolean)
        .join(' ')}
      onClick={onClick}
    >
      <span className="dkf-label-reserve">
        <span className="dkf-label-reserve__text">{label}</span>
        <span aria-hidden="true" className="dkf-label-reserve__sizer">
          {label}
        </span>
      </span>
      {active && bidirectional ? (
        <span aria-hidden="true" className="dkf-sort-item__arrow" data-order={sortOrder}>
          <ArrowUp size={13} strokeWidth={2.5} />
        </span>
      ) : null}
    </button>
  )
}
