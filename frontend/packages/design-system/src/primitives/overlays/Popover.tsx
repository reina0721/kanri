import { Popover as BasePopover } from '@base-ui/react/popover'
import type { ReactElement, ReactNode } from 'react'

export type PopoverPlacementSide = 'top' | 'bottom' | 'left' | 'right' | 'auto'

export interface PopoverProps {
  readonly trigger: ReactElement
  readonly children: ReactNode
  readonly side?: PopoverPlacementSide
  readonly align?: 'start' | 'center' | 'end'
  readonly sideOffset?: number
  readonly noPadding?: boolean
  readonly open?: boolean
  readonly onOpenChange?: (open: boolean) => void
  readonly testId?: string
}

/**
 * Borderless Tier 1 specular acrylic anchored Popover (`Flyout`) supporting 4-way
 * cardinal placement + `auto` viewport-collision flip and `--available-height` scroll containment.
 */
export function Popover({
  trigger,
  children,
  side = 'bottom',
  align = 'center',
  sideOffset = 10,
  noPadding = false,
  open,
  onOpenChange,
  testId,
}: PopoverProps) {
  const resolvedSide = side === 'auto' ? 'bottom' : side
  return (
    <BasePopover.Root open={open} onOpenChange={onOpenChange}>
      <BasePopover.Trigger render={trigger} />
      <BasePopover.Portal>
        <BasePopover.Positioner
          side={resolvedSide}
          align={align}
          sideOffset={sideOffset}
          collisionPadding={16}
          collisionAvoidance={
            side === 'auto'
              ? { side: 'flip', align: 'shift', fallbackAxisSide: 'end' }
              : undefined
          }
          style={{ zIndex: 'var(--dkf-z-popover)' }}
        >
          <BasePopover.Popup
            data-testid={testId}
            className={[
              'dkf-acrylic',
              'dkf-acrylic--radius-md',
              'dkf-popover-popup',
              noPadding ? 'dkf-popover-popup--flush' : null,
            ]
              .filter(Boolean)
              .join(' ')}
          >
            {children}
          </BasePopover.Popup>
        </BasePopover.Positioner>
      </BasePopover.Portal>
    </BasePopover.Root>
  )
}

export const Flyout = Popover
