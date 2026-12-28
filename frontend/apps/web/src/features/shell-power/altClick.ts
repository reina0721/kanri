'use client'

import { useEffect } from 'react'
import { isWorkspaceTrackablePath, normalizeWorkspacePath } from './routeMeta'
import { useWorkspaceTabsStore, type SplitMeta } from './tabsStore'

/**
 * Returns true when a click event is a clean `Alt + Left-Click` intent
 * (Option+Click on macOS) meant to open a workspace link in the Right Split View.
 */
export function shouldOpenInSplitFromClick(
  event: Pick<MouseEvent, 'altKey' | 'ctrlKey' | 'metaKey' | 'shiftKey' | 'button'>,
): boolean {
  return (
    event.altKey &&
    !event.ctrlKey &&
    !event.metaKey &&
    !event.shiftKey &&
    event.button === 0
  )
}

/**
 * Inspects an event target for a same-origin trackable workspace `<a>` link.
 */
export function extractWorkspaceHrefFromAnchor(
  target: EventTarget | null,
): { href: string; title?: string } | null {
  if (!(target instanceof Element)) return null
  const anchor = target.closest('a[href]') as HTMLAnchorElement | null
  if (!anchor) return null

  if (
    anchor.hasAttribute('download') ||
    anchor.getAttribute('target') === '_blank' ||
    anchor.hasAttribute('data-no-split-intercept')
  ) {
    return null
  }

  const rawHref = anchor.getAttribute('href') || ''
  if (!rawHref || rawHref.startsWith('#') || /^(mailto|tel|javascript):/i.test(rawHref)) {
    return null
  }

  if (typeof window !== 'undefined') {
    try {
      const resolved = new URL(rawHref, window.location.origin)
      if (resolved.origin !== window.location.origin) {
        return null
      }
      const path = normalizeWorkspacePath(resolved.pathname)
      if (!isWorkspaceTrackablePath(path)) return null
      const text = (anchor.getAttribute('title') || anchor.textContent || '').trim()
      return { href: path, title: text || undefined }
    } catch {
      return null
    }
  }

  const path = normalizeWorkspacePath(rawHref)
  if (!isWorkspaceTrackablePath(path)) return null
  return { href: path }
}

/**
 * Helper for imperative click handlers (e.g. tree items or cards rendered as `<button>`)
 * to support `Alt+Click` → Open in Right Split View.
 * Returns `true` when intercepted so callers can skip `router.push`.
 */
export function handleAltClickLink(
  event: {
    altKey: boolean
    ctrlKey: boolean
    metaKey: boolean
    shiftKey: boolean
    button: number
    preventDefault: () => void
    stopPropagation: () => void
  },
  href: string,
  meta?: SplitMeta,
): boolean {
  if (!shouldOpenInSplitFromClick(event)) return false
  if (!isWorkspaceTrackablePath(href)) return false
  event.preventDefault()
  event.stopPropagation()
  useWorkspaceTabsStore.getState().openInSplit(href, meta)
  return true
}

let activeAltInterceptorCount = 0

/**
 * Attaches a single capture-phase click listener on `document` that intercepts
 * `Alt + Click` on any workspace `<Link>` / `<a>` element and opens it in Right Split View.
 */
export function useAltClickSplitInterceptor(enabled = true): void {
  useEffect(() => {
    if (!enabled || typeof document === 'undefined') return
    activeAltInterceptorCount += 1
    if (activeAltInterceptorCount > 1) {
      return () => {
        activeAltInterceptorCount = Math.max(0, activeAltInterceptorCount - 1)
      }
    }

    const onCaptureClick = (event: MouseEvent) => {
      if (event.defaultPrevented || !shouldOpenInSplitFromClick(event)) return
      const extracted = extractWorkspaceHrefFromAnchor(event.target)
      if (!extracted) return
      event.preventDefault()
      event.stopPropagation()
      useWorkspaceTabsStore.getState().openInSplit(extracted.href, {
        title: extracted.title,
      })
    }

    document.addEventListener('click', onCaptureClick, true)
    return () => {
      activeAltInterceptorCount = Math.max(0, activeAltInterceptorCount - 1)
      document.removeEventListener('click', onCaptureClick, true)
    }
  }, [enabled])
}
