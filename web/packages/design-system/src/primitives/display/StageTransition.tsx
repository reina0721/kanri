import { useState, type ReactNode } from 'react'

export type StageMotionDirection = 'forward' | 'backward' | 'refresh'

export interface StageTransitionProps {
  readonly stageKey: string
  readonly direction?: StageMotionDirection
  readonly className?: string
  readonly children: ReactNode
}

/**
 * Interruptible directional content transition wrapper (`200ms --dkf-ease-out-max`):
 * - Renders silently at `0ms` on initial mount (`data-initial="true"`), then plays directional
 *   transitions only when `stageKey` changes across tabs, destinations, or feed refreshes.
 */
export function StageTransition({
  stageKey,
  direction = 'refresh',
  className,
  children,
}: StageTransitionProps) {
  const [initialKey] = useState(stageKey)
  const [hasTransitioned, setHasTransitioned] = useState(false)

  if (!hasTransitioned && stageKey !== initialKey) {
    setHasTransitioned(true)
  }

  return (
    <div
      key={stageKey}
      data-initial={!hasTransitioned ? 'true' : undefined}
      data-motion={direction}
      className={['dkf-stage', className].filter(Boolean).join(' ')}
    >
      {children}
    </div>
  )
}
