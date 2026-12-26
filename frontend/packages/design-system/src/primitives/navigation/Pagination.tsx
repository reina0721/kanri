import { ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight } from 'lucide-react'
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import { RollingNumber } from '../choreography/RollingNumber.tsx'
import { isElementRtl, useDesignSystemMessages, useImeGuard } from '../control-contract.ts'

function PaginationCellButton({
  disabled,
  ariaLabel,
  ariaCurrent,
  testId,
  className,
  style,
  bindRef,
  onClick,
  children,
}: {
  readonly disabled: boolean
  readonly ariaLabel?: string
  readonly ariaCurrent?: 'page'
  readonly testId?: string
  readonly className: string
  readonly style?: React.CSSProperties
  readonly bindRef?: (el: HTMLButtonElement | null) => void
  readonly onClick: () => void
  readonly children: ReactNode
}) {
  return (
    <button
      {...rippleProps({ disabled, tone: 'tinted' })}
      ref={bindRef}
      type="button"
      disabled={disabled}
      aria-label={ariaLabel}
      aria-current={ariaCurrent}
      data-testid={testId}
      className={className}
      style={style}
      onClick={onClick}
    >
      {children}
    </button>
  )
}

export type PaginationSlot = number | 'left-ellipsis' | 'right-ellipsis'

export function buildPaginationWindow(
  currentPage: number,
  totalPages: number,
  maxVisible = 7,
): readonly PaginationSlot[] {
  const safeTotal = Math.max(1, Math.floor(totalPages))
  const safeMax = Math.max(5, Math.floor(maxVisible))
  const page = Math.max(1, Math.min(safeTotal, Math.floor(currentPage)))

  if (safeTotal <= safeMax) {
    return Array.from({ length: safeTotal }, (_, i) => i + 1)
  }

  const sideSlots = safeMax - 2 // excluding first & last
  const nearStartThreshold = sideSlots
  const nearEndThreshold = safeTotal - sideSlots + 1

  if (page < nearStartThreshold) {
    const leadingCount = safeMax - 2
    const leading = Array.from({ length: leadingCount }, (_, i) => i + 1)
    return [...leading, 'right-ellipsis', safeTotal]
  }

  if (page > nearEndThreshold) {
    const trailingCount = safeMax - 2
    const start = safeTotal - trailingCount + 1
    const trailing = Array.from({ length: trailingCount }, (_, i) => start + i)
    return [1, 'left-ellipsis', ...trailing]
  }

  const innerCount = safeMax - 4
  const half = Math.floor(innerCount / 2)
  const start = page - half
  const middle = Array.from({ length: innerCount }, (_, i) => start + i)
  return [1, 'left-ellipsis', ...middle, 'right-ellipsis', safeTotal]
}

export interface PaginationProps {
  readonly page: number
  readonly totalPages: number
  readonly onPageChange: (nextPage: number) => void
  readonly displayCount?: number
  readonly fastJumpStep?: number
  readonly disabled?: boolean
  readonly ariaLabel?: string
  readonly prevLabel?: string
  readonly nextLabel?: string
  readonly jumpAriaLabel?: string
  readonly testId?: string
}

/**
 * KIRAKIRA-Cerasus `Pagination.vue`-inspired borderless recessed Pagination:
 * - Real DOM slot measurement via `ResizeObserver` (`offsetLeft` + `offsetWidth`), keeping the
 *   accent thumb `0px` aligned even across 3–4 digit page numbers (`100`–`9999`).
 * - Directional page-number roll animation inside the active thumb (`forward` vs `backward`).
 * - Interactive `…` ellipsis buttons (`«` / `»` jumping `±fastJumpStep` pages).
 * - Inline numeric jump input when clicking the active thumb + `ArrowLeft / ArrowRight` keyboard paging.
 */
export function Pagination({
  page,
  totalPages,
  onPageChange,
  displayCount = 7,
  fastJumpStep = 5,
  disabled = false,
  ariaLabel,
  prevLabel,
  nextLabel,
  jumpAriaLabel,
  testId = 'pagination',
}: PaginationProps) {
  const messages = useDesignSystemMessages()
  const ime = useImeGuard()
  const safeTotal = Math.max(1, Math.floor(totalPages))
  const clampedPage = Math.max(1, Math.min(safeTotal, Math.floor(page)))
  const slots = useMemo(
    () => buildPaginationWindow(clampedPage, safeTotal, displayCount),
    [clampedPage, displayCount, safeTotal],
  )
  const activeSlotIndex = Math.max(0, slots.indexOf(clampedPage))

  const railRef = useRef<HTMLDivElement>(null)
  const slotRefs = useRef<Record<string, HTMLElement | null>>({})
  const [thumbGeom, setThumbGeom] = useState<{ left: number; width: number; ready: boolean }>({
    left: activeSlotIndex * 34 + 3,
    width: 34,
    ready: false,
  })

  const measureThumb = useCallback(() => {
    const el = slotRefs.current[`page-${clampedPage}`]
    if (el && el.offsetWidth > 0) {
      setThumbGeom({
        left: el.offsetLeft,
        width: el.offsetWidth,
        ready: true,
      })
    } else {
      setThumbGeom({
        left: activeSlotIndex * 34 + 3,
        width: 34,
        ready: true,
      })
    }
  }, [activeSlotIndex, clampedPage])

  useLayoutEffect(() => {
    measureThumb()
  }, [clampedPage, measureThumb, slots])

  useEffect(() => {
    if (!railRef.current || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => measureThumb())
    ro.observe(railRef.current)
    return () => ro.disconnect()
  }, [measureThumb])

  const [editingJump, setEditingJump] = useState(false)
  const [jumpDraft, setJumpDraft] = useState(String(clampedPage))
  const jumpInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!editingJump) {
      setJumpDraft(String(clampedPage))
    }
  }, [clampedPage, editingJump])

  useEffect(() => {
    if (editingJump) {
      jumpInputRef.current?.focus()
      jumpInputRef.current?.select()
    }
  }, [editingJump])

  const goToPage = (targetPage: number) => {
    const next = Math.max(1, Math.min(safeTotal, Math.floor(targetPage)))
    if (next !== clampedPage) {
      onPageChange(next)
    }
  }

  const commitJump = () => {
    const parsed = Number.parseInt(jumpDraft.trim(), 10)
    setEditingJump(false)
    if (!Number.isFinite(parsed)) {
      setJumpDraft(String(clampedPage))
      return
    }
    const target = Math.max(1, Math.min(safeTotal, parsed))
    setJumpDraft(String(target))
    if (target !== clampedPage) {
      onPageChange(target)
    }
  }

  const handleNavKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    if (disabled || editingJump) return
    const rtl = isElementRtl(railRef.current)
    const prevKey = rtl ? 'ArrowRight' : 'ArrowLeft'
    const nextKey = rtl ? 'ArrowLeft' : 'ArrowRight'
    if (e.key === prevKey && clampedPage > 1) {
      e.preventDefault()
      goToPage(clampedPage - 1)
    } else if (e.key === nextKey && clampedPage < safeTotal) {
      e.preventDefault()
      goToPage(clampedPage + 1)
    }
  }

  return (
    <nav
      aria-label={ariaLabel ?? messages.paginationLabel}
      data-testid={testId}
      data-disabled={disabled ? 'true' : undefined}
      className="dkf-pagination"
      onKeyDown={handleNavKeyDown}
    >
      <SoftIconButton
        size="sm"
        label={prevLabel ?? messages.prevPage}
        disabled={disabled || clampedPage <= 1}
        data-testid={`${testId}-prev`}
        onClick={() => goToPage(clampedPage - 1)}
      >
        <ChevronLeft size={16} />
      </SoftIconButton>

      <div ref={railRef} className="dkf-pagination__rail">
        {slots.map(slot => {
          if (typeof slot !== 'number') {
            const isLeft = slot === 'left-ellipsis'
            return (
              <PaginationCellButton
                key={slot}
                disabled={disabled}
                ariaLabel={isLeft ? messages.fastPrevPages : messages.fastNextPages}
                testId={`${testId}-${slot}`}
                className="dkf-pagination__cell dkf-pagination__cell--ellipsis"
                onClick={() => {
                  setEditingJump(false)
                  goToPage(isLeft ? clampedPage - fastJumpStep : clampedPage + fastJumpStep)
                }}
              >
                <span className="dkf-pagination__ellipsis-dots" aria-hidden="true">
                  ⋯
                </span>
                <span className="dkf-pagination__ellipsis-jump" aria-hidden="true">
                  {isLeft ? <ChevronsLeft size={14} /> : <ChevronsRight size={14} />}
                </span>
              </PaginationCellButton>
            )
          }
          const isCurrent = slot === clampedPage
          return (
            <PaginationCellButton
              key={`slot-${slot}`}
              bindRef={el => {
                slotRefs.current[`page-${slot}`] = el
              }}
              disabled={disabled}
              ariaCurrent={isCurrent ? 'page' : undefined}
              testId={`${testId}-page-${slot}`}
              className="dkf-pagination__cell"
              style={isCurrent ? { color: 'transparent' } : undefined}
              onClick={() => {
                if (isCurrent) {
                  if (safeTotal > 1) {
                    setJumpDraft(String(clampedPage))
                    setEditingJump(true)
                  }
                } else {
                  setEditingJump(false)
                  goToPage(slot)
                }
              }}
            >
              {slot}
            </PaginationCellButton>
          )
        })}

        <div
          {...rippleProps({ disabled: disabled || editingJump || safeTotal <= 1, tone: 'on-accent' })}
          className="dkf-pagination__thumb"
          data-testid={`${testId}-thumb`}
          style={{
            width: `${thumbGeom.width}px`,
            transform: `translate3d(${thumbGeom.left - 3}px, 0, 0)`,
            cursor: safeTotal > 1 ? 'text' : 'default',
          }}
          onClick={() => {
            if (!disabled && safeTotal > 1 && !editingJump) {
              setJumpDraft(String(clampedPage))
              setEditingJump(true)
            }
          }}
        >
          {editingJump ? (
            <input
              ref={jumpInputRef}
              type="text"
              inputMode="numeric"
              aria-label={jumpAriaLabel ?? messages.jumpToPage}
              data-testid={`${testId}-jump-input`}
              value={jumpDraft}
              className="dkf-pagination__jump-input"
              onChange={e => setJumpDraft(e.target.value.replace(/[^0-9]/g, ''))}
              onCompositionEnd={ime.onCompositionEnd}
              onBlur={commitJump}
              onKeyDown={e => {
                e.stopPropagation()
                if (ime.isImeEvent(e)) return
                if (e.key === 'Enter') {
                  e.preventDefault()
                  commitJump()
                } else if (e.key === 'Escape') {
                  e.preventDefault()
                  setEditingJump(false)
                  setJumpDraft(String(clampedPage))
                }
              }}
            />
          ) : (
            <RollingNumber
              value={clampedPage}
              className="dkf-pagination__roll-num"
              testId={`${testId}-rolling-page`}
            />
          )}
        </div>
      </div>

      <SoftIconButton
        size="sm"
        label={nextLabel ?? messages.nextPage}
        disabled={disabled || clampedPage >= safeTotal}
        data-testid={`${testId}-next`}
        onClick={() => goToPage(clampedPage + 1)}
      >
        <ChevronRight size={16} />
      </SoftIconButton>
    </nav>
  )
}
