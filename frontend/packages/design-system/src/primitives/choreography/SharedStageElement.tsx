import { ViewTransition, useEffect, useId, useLayoutEffect, type ReactNode } from 'react'
import { useViewTransitionBypass } from '../control-contract.ts'

const useIsomorphicLayoutEffect = typeof window !== 'undefined' ? useLayoutEffect : useEffect
const activeSharedElementOwners = new Map<string, string>()

function sanitizeSharedKey(raw: string): string {
  return `dkf-sh-${raw.replace(/[^a-zA-Z0-9_-]/g, '-').slice(0, 56)}`
}

export interface SharedStageElementProps {
  /** Globally unique cross-view / cross-route element key (e.g. `work-cover-${work.id}`). */
  readonly sharedKey: string
  readonly disabled?: boolean
  readonly children: ReactNode
}

/**
 * Cross-route & card-to-detail shared-element transition primitive powered by React 19.3 `<ViewTransition>`:
 * - Claims unique ownership synchronously on initial render (with layout-effect unmount cleanup) so
 *   React 19 `startTransition` first commits pair immediately while duplicate mounted keys yield safely.
 * - Automatically bypasses synthetic ViewTransition snapshots during browser `popstate` / back-swipe
 *   gestures or reduced-motion via `useViewTransitionBypass()`.
 */
export function SharedStageElement({
  sharedKey,
  disabled = false,
  children,
}: SharedStageElementProps) {
  const bypassViewTransition = useViewTransitionBypass()
  const ownerId = useId()
  const safeName = sanitizeSharedKey(sharedKey)

  let ownsName = false
  if (!disabled && !bypassViewTransition) {
    const existing = activeSharedElementOwners.get(safeName)
    if (!existing || existing === ownerId) {
      if (typeof window !== 'undefined') {
        activeSharedElementOwners.set(safeName, ownerId)
      }
      ownsName = true
    }
  }

  useIsomorphicLayoutEffect(() => {
    if (disabled || bypassViewTransition) {
      if (activeSharedElementOwners.get(safeName) === ownerId) {
        activeSharedElementOwners.delete(safeName)
      }
      return undefined
    }
    const existing = activeSharedElementOwners.get(safeName)
    if (!existing || existing === ownerId) {
      activeSharedElementOwners.set(safeName, ownerId)
    }
    return () => {
      if (activeSharedElementOwners.get(safeName) === ownerId) {
        activeSharedElementOwners.delete(safeName)
      }
    }
  }, [bypassViewTransition, disabled, ownerId, safeName])

  if (disabled || bypassViewTransition || !ownsName) {
    return <>{children}</>
  }

  return (
    <ViewTransition name={safeName} default="none" share="dkf-vt-shared-stage">
      {children}
    </ViewTransition>
  )
}
