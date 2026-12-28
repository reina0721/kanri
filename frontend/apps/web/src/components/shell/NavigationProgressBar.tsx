import { useEffect, useRef } from 'react'
import { useRouterState } from '@tanstack/react-router'
import LoadingBar, { type LoadingBarRef } from 'react-top-loading-bar'

/**
 * Compatibility no-op retained for callers that previously kicked off manual
 * Next.js navigation progress; TanStack Router tracks pending transitions natively.
 */
export function triggerNavigationProgress(): void {
  // Handled automatically via TanStack Router pending state
}

export function NavigationProgressBar() {
  const ref = useRef<LoadingBarRef>(null)
  const isPending = useRouterState({
    select: (state) => state.status === 'pending',
  })

  useEffect(() => {
    if (isPending) {
      ref.current?.continuousStart()
    } else {
      ref.current?.complete()
    }
  }, [isPending])

  return (
    <LoadingBar
      color="var(--primary)"
      ref={ref}
      shadow={true}
      height={2}
    />
  )
}
