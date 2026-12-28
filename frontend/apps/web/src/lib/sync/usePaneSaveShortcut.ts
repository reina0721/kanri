import { useEffect, useRef, type RefObject } from 'react'

function isElementVisible(el: HTMLElement): boolean {
  if (!el.isConnected) return false
  // React 19 <Activity mode="hidden"> hides subtrees via display: none
  if (el.offsetParent === null && getComputedStyle(el).position !== 'fixed') {
    return false
  }
  const rect = el.getBoundingClientRect()
  return rect.width > 0 && rect.height > 0
}

/**
 * Focus-scoped Ctrl+S / Cmd+S shortcut hook.
 * Fires ONLY when `enabled` is true AND:
 * - `containerRef.current` is visible and contains `document.activeElement`, OR
 * - `document.activeElement === document.body` (or `document.documentElement`) and
 *   `containerRef.current` is visible and marked as the primary pane (default `isPrimaryPane = true`).
 *
 * Prevents Split View, Side Peek, and hidden React 19 `<Activity>` tabs from double-firing saves.
 */
export function usePaneSaveShortcut(
  containerRef: RefObject<HTMLElement | null>,
  onSave: () => void,
  enabled = true,
  isPrimaryPane = true,
): void {
  const onSaveRef = useRef(onSave)
  onSaveRef.current = onSave

  useEffect(() => {
    if (!enabled || typeof window === 'undefined') return

    const handleKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.altKey) return
      if (event.key.toLowerCase() !== 's') return

      const container = containerRef.current
      if (!container || !isElementVisible(container)) return

      const active = document.activeElement
      const focusInsideContainer = Boolean(active && container.contains(active))
      const bodyFocusedFallback =
        isPrimaryPane &&
        (active === null || active === document.body || active === document.documentElement)

      if (!focusInsideContainer && !bodyFocusedFallback) return

      event.preventDefault()
      event.stopPropagation()
      onSaveRef.current()
    }

    window.addEventListener('keydown', handleKeyDown)
    return () => {
      window.removeEventListener('keydown', handleKeyDown)
    }
  }, [containerRef, enabled, isPrimaryPane])
}
