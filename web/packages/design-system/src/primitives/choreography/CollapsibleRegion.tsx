import { useEffect, useRef, useState, type ReactNode } from 'react'

export interface CollapsibleRegionProps {
  readonly open: boolean
  readonly className?: string
  readonly testId?: string
  readonly children: ReactNode
}

const COLLAPSE_DURATION_MS = 165

/**
 * Smooth intrinsic-height reveal container powered by CSS `grid-template-rows: 0fr <-> 1fr`:
 * - Eliminates `0ms` vertical height snaps when field errors, search banners, or inline notices appear/disappear.
 * - Freezes the last rendered child content while collapsing so the closing box never collapses empty,
 *   and marks collapsed content `inert` + `aria-hidden` so keyboard focus never enters hidden controls.
 */
export function CollapsibleRegion({
  open,
  className,
  testId,
  children,
}: CollapsibleRegionProps) {
  const hasContent = children !== null && children !== undefined && children !== false
  const [rendered, setRendered] = useState(open)
  const [frozenNode, setFrozenNode] = useState<ReactNode>(() => (open && hasContent ? children : null))
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  // Synchronously freeze the latest open child content on frame 0; never overwrite while closing
  if (open && hasContent && frozenNode !== children) {
    setFrozenNode(children)
  }
  if (open && !rendered) {
    setRendered(true)
  }

  useEffect(() => {
    if (timerRef.current !== null) {
      clearTimeout(timerRef.current)
      timerRef.current = null
    }
    if (open) {
      return undefined
    }
    if (!rendered) return undefined
    timerRef.current = setTimeout(() => {
      timerRef.current = null
      setRendered(false)
      setFrozenNode(null)
    }, COLLAPSE_DURATION_MS)
    return () => {
      if (timerRef.current !== null) {
        clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
  }, [open, rendered])

  const body = open ? children : frozenNode

  return (
    <div
      data-testid={testId}
      data-open={open ? 'true' : 'false'}
      aria-hidden={!open || undefined}
      inert={!open ? true : undefined}
      className={['dkf-collapsible', className].filter(Boolean).join(' ')}
    >
      <div className="dkf-collapsible__inner">{rendered ? body : null}</div>
    </div>
  )
}
