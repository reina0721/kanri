import { ScrollArea as BaseScrollArea } from '@base-ui/react/scroll-area'
import type { CSSProperties, ReactNode, Ref } from 'react'

export type ScrollAreaBleed = 'none' | 'sm' | 'md'

export interface ScrollAreaProps {
  readonly maxHeight?: number | string
  readonly height?: number | string
  /**
   * Optical bleed gutter that expands the scroll clip box via negative margin while restoring
   * exact inner visual alignment via matching viewport padding. Prevents outer selection rings,
   * 8px hover/focus halos, hover lifts, and ambient shadows from clipping against `x=0`/`y=0`
   * and keeps trailing edges clear of the 10px floating vertical scrollbar.
   */
  readonly bleed?: ScrollAreaBleed
  readonly className?: string
  readonly viewportClassName?: string
  readonly viewportRef?: Ref<HTMLDivElement>
  readonly style?: CSSProperties
  readonly testId?: string
  readonly viewportTestId?: string
  readonly children: ReactNode
}

/**
 * Custom auto-hiding thin capsule ScrollArea wrapping `@base-ui/react/scroll-area`.
 * Uses a Flex vertical height chain (`display: flex; flex-direction: column; min-height: 0` on Root
 * + `flex: 1 1 auto; min-height: 0; overflow: auto` on Viewport) so scrolling stays 100% functional
 * inside both explicit `maxHeight` popups AND `max-height`-only Flex modals/drawers (`Dialog`, `Drawer`, `AlertModal`).
 */
export function ScrollArea({
  maxHeight,
  height,
  bleed = 'none',
  className,
  viewportClassName,
  viewportRef,
  style,
  testId,
  viewportTestId,
  children,
}: ScrollAreaProps) {
  return (
    <BaseScrollArea.Root
      data-testid={testId}
      data-bleed={bleed !== 'none' ? bleed : undefined}
      className={[
        'dkf-scroll-area',
        bleed !== 'none' ? `dkf-scroll-area--bleed-${bleed}` : null,
        className,
      ]
        .filter(Boolean)
        .join(' ')}
      style={{ height, maxHeight, ...style }}
    >
      <BaseScrollArea.Viewport
        ref={viewportRef}
        data-testid={viewportTestId ?? (testId ? `${testId}-viewport` : undefined)}
        className={['dkf-scroll-area__viewport', viewportClassName].filter(Boolean).join(' ')}
        style={maxHeight !== undefined ? { maxHeight } : undefined}
      >
        <BaseScrollArea.Content className="dkf-scroll-area__content">
          {children}
        </BaseScrollArea.Content>
      </BaseScrollArea.Viewport>
      <BaseScrollArea.Scrollbar
        orientation="vertical"
        className="dkf-scroll-area__bar dkf-scroll-area__bar--vertical"
      >
        <BaseScrollArea.Thumb className="dkf-scroll-area__thumb" />
      </BaseScrollArea.Scrollbar>
      <BaseScrollArea.Scrollbar
        orientation="horizontal"
        className="dkf-scroll-area__bar dkf-scroll-area__bar--horizontal"
      >
        <BaseScrollArea.Thumb className="dkf-scroll-area__thumb" />
      </BaseScrollArea.Scrollbar>
    </BaseScrollArea.Root>
  )
}
