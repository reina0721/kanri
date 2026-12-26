import { PreviewCard as BasePreviewCard } from '@base-ui/react/preview-card'
import { useState, type ReactElement, type ReactNode } from 'react'

export interface HoverCardProps {
  readonly trigger: ReactElement
  readonly side?: 'top' | 'right' | 'bottom' | 'left'
  readonly align?: 'start' | 'center' | 'end'
  readonly sideOffset?: number
  readonly delay?: number
  readonly closeDelay?: number
  readonly open?: boolean
  readonly onOpenChange?: (open: boolean) => void
  readonly testId?: string
  readonly children: ReactNode
}

const WARM_HANDOFF_WINDOW_MS = 420
const WARM_HANDOFF_DELAY_MS = 35

const documentWarmClock = new WeakMap<Document, { closedAt: number }>()

function getWarmClock(doc: Document | null | undefined): { closedAt: number } | null {
  if (!doc) return null
  let entry = documentWarmClock.get(doc)
  if (!entry) {
    entry = { closedAt: 0 }
    documentWarmClock.set(doc, entry)
  }
  return entry
}

function isCoarseTouchPointer(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  return window.matchMedia('(hover: none) and (pointer: coarse)').matches
}

/**
 * Interactive pointer-bridged HoverCard wrapping `@base-ui/react/preview-card`:
 * - Scopes the `420ms` warm-handoff window per `Document` via `WeakMap` (SSR- & multi-window-safe).
 * - Keeps `data-instant` locked throughout `[data-ending-style]` until `onOpenChangeComplete(false)`
 *   so closing a warm-handed card never snaps/shrinks mid-exit.
 */
export function HoverCard({
  trigger,
  side = 'bottom',
  align = 'start',
  sideOffset = 10,
  delay = 220,
  closeDelay = 160,
  open: controlledOpen,
  onOpenChange,
  testId = 'hover-card',
  children,
}: HoverCardProps) {
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false)
  const [warmHandoff, setWarmHandoff] = useState(false)
  const resolvedOpen = controlledOpen ?? uncontrolledOpen

  const syncWarmState = (doc?: Document | null) => {
    const clock = getWarmClock(doc ?? (typeof document !== 'undefined' ? document : null))
    const isWarm = Boolean(clock && clock.closedAt > 0 && Date.now() - clock.closedAt <= WARM_HANDOFF_WINDOW_MS)
    setWarmHandoff(isWarm)
  }

  const handleOpenChange = (next: boolean) => {
    const doc = typeof document !== 'undefined' ? document : null
    if (next) {
      syncWarmState(doc)
    } else {
      const clock = getWarmClock(doc)
      if (clock) clock.closedAt = Date.now()
      // Keep warmHandoff frozen during [data-ending-style]; reset only in onOpenChangeComplete(false)
    }
    setUncontrolledOpen(next)
    onOpenChange?.(next)
  }

  return (
    <BasePreviewCard.Root
      open={resolvedOpen}
      onOpenChange={handleOpenChange}
      onOpenChangeComplete={nextOpen => {
        if (!nextOpen) {
          setWarmHandoff(false)
        }
      }}
    >
      <BasePreviewCard.Trigger
        delay={warmHandoff ? Math.min(delay, WARM_HANDOFF_DELAY_MS) : delay}
        closeDelay={closeDelay}
        render={trigger}
        onPointerEnter={e => syncWarmState(e.currentTarget.ownerDocument)}
        onClick={e => {
          if (isCoarseTouchPointer()) {
            e.preventDefault()
            e.stopPropagation()
            handleOpenChange(!resolvedOpen)
          }
        }}
      />
      <BasePreviewCard.Portal>
        <BasePreviewCard.Positioner
          side={side}
          align={align}
          sideOffset={sideOffset}
          collisionPadding={16}
          style={{ zIndex: 'var(--dkf-z-popover)' }}
        >
          <BasePreviewCard.Popup
            data-testid={testId}
            data-instant={warmHandoff ? 'true' : undefined}
            className="dkf-acrylic dkf-acrylic--radius-md dkf-hover-card"
          >
            {children}
          </BasePreviewCard.Popup>
        </BasePreviewCard.Positioner>
      </BasePreviewCard.Portal>
    </BasePreviewCard.Root>
  )
}
