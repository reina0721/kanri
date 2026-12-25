import {
  ViewTransition,
  addTransitionType,
  createContext,
  startTransition,
  useContext,
  useId,
  useMemo,
  type ReactNode,
} from 'react'
import { isReducedMotionPreferred } from '../../motion/ripple.ts'
import { useViewTransitionBypass } from '../control-contract.ts'

export type FluidTransitionKind = 'dkf-fluid-reorder' | 'dkf-fluid-layout' | 'dkf-fluid-mutate'

interface FluidCollectionContextValue {
  readonly scopeToken: string
  readonly maxAnimatedItems: number
  readonly enabled: boolean
}

const FluidCollectionContext = createContext<FluidCollectionContextValue | null>(null)

function sanitizeTransitionSegment(raw: string): string {
  return raw.replace(/[^a-zA-Z0-9_-]/g, '-').replace(/-+/g, '-').slice(0, 48)
}

function supportsBrowserViewTransition(): boolean {
  if (typeof document === 'undefined') return false
  if (isReducedMotionPreferred(document)) return false
  const doc = document as Document & { startViewTransition?: unknown }
  return typeof doc.startViewTransition === 'function'
}

/**
 * Wraps discrete collection state mutations (sorting, switching grid/list/tile layouts,
 * adding or removing cards) inside React 19.3 `startTransition` + `addTransitionType` so
 * `<FluidItem>` elements glide cleanly via native `<ViewTransition>` snapshots, while
 * degrading cleanly to a synchronous update under `reducedMotion` or browsers without
 * `document.startViewTransition`.
 */
export function runFluidTransition(
  mutation: () => void,
  type: FluidTransitionKind = 'dkf-fluid-reorder',
): void {
  if (!supportsBrowserViewTransition()) {
    mutation()
    return
  }
  startTransition(() => {
    try {
      addTransitionType(type)
    } catch {
      // Ignore if invoked outside a concurrent transition environment
    }
    mutation()
  })
}

export interface FluidCollectionProps {
  /** Stable identifier scoping child `view-transition-name` values so sibling collections never collide. */
  readonly scopeId?: string
  /** Upper cap on simultaneously named GPU snapshots to protect VRAM on long feeds. Default `24`. */
  readonly maxAnimatedItems?: number
  readonly disabled?: boolean
  readonly children: ReactNode
}

/**
 * Bounded React 19.3 `<ViewTransition>` coordinator for feeds, playlists, and multi-mode grids.
 * Renders zero extra layout DOM wrapper so CSS grids and `@container` tracks stay untouched.
 */
export function FluidCollection({
  scopeId,
  maxAnimatedItems = 24,
  disabled = false,
  children,
}: FluidCollectionProps) {
  const bypassViewTransition = useViewTransitionBypass()
  const autoId = useId()
  const scopeToken = sanitizeTransitionSegment(scopeId ?? autoId)

  const ctx = useMemo<FluidCollectionContextValue>(
    () => ({
      scopeToken,
      maxAnimatedItems: Math.max(0, maxAnimatedItems),
      enabled: !disabled && !bypassViewTransition,
    }),
    [bypassViewTransition, disabled, maxAnimatedItems, scopeToken],
  )

  return <FluidCollectionContext.Provider value={ctx}>{children}</FluidCollectionContext.Provider>
}

export interface FluidItemProps {
  readonly itemKey: string | number
  /** Zero-based position used to enforce `maxAnimatedItems` VRAM ceiling. */
  readonly index?: number
  readonly children: ReactNode
}

/**
 * Marks an item inside `<FluidCollection>` for continuous geometric glide on sort,
 * layout switch, insertion, and removal. Uses `default="none"` so unrelated state updates
 * never trigger spurious snapshot flashes.
 */
export function FluidItem({ itemKey, index = 0, children }: FluidItemProps) {
  const bypassViewTransition = useViewTransitionBypass()
  const ctx = useContext(FluidCollectionContext)
  if (bypassViewTransition || !ctx || !ctx.enabled || index >= ctx.maxAnimatedItems) {
    return <>{children}</>
  }

  const name = `dkf-fl-${ctx.scopeToken}-${sanitizeTransitionSegment(String(itemKey))}`

  return (
    <ViewTransition
      name={name}
      default="none"
      update="dkf-vt-fluid-move"
      enter="dkf-vt-fluid-enter"
      exit="dkf-vt-fluid-exit"
    >
      {children}
    </ViewTransition>
  )
}
