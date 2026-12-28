import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { AnimatePresence, m } from 'motion/react'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeft,
  ArrowRight,
  Columns2,
  Link2,
  Maximize2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { triggerNavigationProgress } from '@/components/shell/NavigationProgressBar'
import './i18n'
import { parseWorkspaceRoute, resolveTabDisplayTitle } from './routeMeta'
import {
  isSidePeekEnabled,
  SIDE_PEEK_DEFAULT_WIDTH,
  SIDE_PEEK_MAX_WIDTH,
  SIDE_PEEK_MIN_WIDTH,
  useSidePeekStore,
  type NonNullSidePeekTarget,
} from './sidePeekStore'
import { SplitSecondaryPane } from './SplitSecondaryPane'
import { useWorkspaceTabsStore } from './tabsStore'

const SIDE_PEEK_SPRING = {
  type: 'spring' as const,
  stiffness: 440,
  damping: 38,
  mass: 0.85,
}

function clampSidePeekWidth(rawWidth: number): number {
  if (!Number.isFinite(rawWidth)) return SIDE_PEEK_DEFAULT_WIDTH
  return Math.round(Math.max(SIDE_PEEK_MIN_WIDTH, Math.min(SIDE_PEEK_MAX_WIDTH, rawWidth)))
}

function resolveTargetHref(target: NonNullSidePeekTarget): string {
  if (target.kind === 'node') {
    return `/s/${encodeURIComponent(target.spaceId)}/${encodeURIComponent(target.nodeId)}`
  }
  return target.path
}

/**
 * Universal Floating Acrylic Side Peek panel (Notion × Feishu style).
 * Subscribes to `useSidePeekStore`, supports zero-rerender left-edge drag resize (`420–760px`),
 * Back/Forward peek history, Promote to Full Page, Open in Split View, Copy Link,
 * `Esc` close, and mounts real Kanri suite engines via `SplitSecondaryPane`.
 */
export function SidePeekHost() {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const { siteConfig } = useBootstrap()

  const isOpen = useSidePeekStore((s) => s.isOpen)
  const target = useSidePeekStore((s) => s.target)
  const width = useSidePeekStore((s) => s.width)
  const historyIndex = useSidePeekStore((s) => s.historyIndex)
  const historyLength = useSidePeekStore((s) => s.history.length)
  const closePeek = useSidePeekStore((s) => s.closePeek)
  const setWidth = useSidePeekStore((s) => s.setWidth)
  const goBack = useSidePeekStore((s) => s.goBack)
  const goForward = useSidePeekStore((s) => s.goForward)
  const openNodePeek = useSidePeekStore((s) => s.openNodePeek)
  const openRoutePeek = useSidePeekStore((s) => s.openRoutePeek)

  const [resizing, setResizing] = useState(false)
  const panelRef = useRef<HTMLElement | null>(null)
  const pendingWidthRef = useRef(width)
  const dragCleanupRef = useRef<(() => void) | null>(null)

  const enabled = isSidePeekEnabled(siteConfig)
  const active = enabled && isOpen && target !== null

  // Keep CSS custom property synced whenever store width changes (keyboard / double-click / commit)
  useEffect(() => {
    pendingWidthRef.current = width
    panelRef.current?.style.setProperty('--side-peek-w', `${width}px`)
  }, [width])

  const targetHref = useMemo(() => (target ? resolveTargetHref(target) : ''), [target])
  const parsedRoute = useMemo(
    () => (targetHref ? parseWorkspaceRoute(targetHref) : null),
    [targetHref],
  )

  const resolvedTitle = useMemo(() => {
    if (!target) return ''
    if (target.title?.trim()) return target.title.trim()
    if (parsedRoute) {
      return resolveTabDisplayTitle(
        {
          kind: parsedRoute.kind,
          systemRouteId: parsedRoute.systemRouteId,
          title: target.title,
        },
        t,
      )
    }
    return t('shellPower.tabs.nodeFallback')
  }, [parsedRoute, t, target])

  const canGoBack = historyIndex > 0
  const canGoForward = historyIndex >= 0 && historyIndex < historyLength - 1

  // Close Side Peek on Escape (respecting IME composition and already-handled dialogs)
  useEffect(() => {
    if (!active || typeof window === 'undefined') return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing || event.keyCode === 229) return
      if (event.key === 'Escape') {
        event.preventDefault()
        closePeek()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [active, closePeek])

  // Clean up any active resize listeners on unmount
  useEffect(() => {
    return () => {
      dragCleanupRef.current?.()
      dragCleanupRef.current = null
    }
  }, [])

  const handleResizePointerDown = useCallback(
    (event: React.PointerEvent<HTMLDivElement>) => {
      if (event.button !== 0) return
      event.preventDefault()
      event.stopPropagation()
      pendingWidthRef.current = width
      setResizing(true)

      const onPointerMove = (moveEvent: PointerEvent) => {
        const nextW = clampSidePeekWidth(window.innerWidth - moveEvent.clientX - 8)
        pendingWidthRef.current = nextW
        // Mutate CSS variable directly during pointer drag for 0 React re-renders
        panelRef.current?.style.setProperty('--side-peek-w', `${nextW}px`)
      }

      const cleanup = () => {
        window.removeEventListener('pointermove', onPointerMove)
        window.removeEventListener('pointerup', cleanup)
        window.removeEventListener('pointercancel', cleanup)
        dragCleanupRef.current = null
        setResizing(false)
        setWidth(pendingWidthRef.current)
      }

      dragCleanupRef.current = cleanup
      window.addEventListener('pointermove', onPointerMove)
      window.addEventListener('pointerup', cleanup)
      window.addEventListener('pointercancel', cleanup)
    },
    [setWidth, width],
  )

  const handleResizeKeyDown = useCallback(
    (event: React.KeyboardEvent<HTMLDivElement>) => {
      if (event.key === 'ArrowLeft') {
        event.preventDefault()
        setWidth(width + 24)
      } else if (event.key === 'ArrowRight') {
        event.preventDefault()
        setWidth(width - 24)
      } else if (event.key === 'Home') {
        event.preventDefault()
        setWidth(SIDE_PEEK_DEFAULT_WIDTH)
      }
    },
    [setWidth, width],
  )

  const handleNavigateInPeek = useCallback(
    (nextHref: string) => {
      const parsed = parseWorkspaceRoute(nextHref)
      if (parsed?.kind === 'node' && parsed.spaceId && parsed.nodeId) {
        openNodePeek(parsed.spaceId, parsed.nodeId)
      } else {
        openRoutePeek(nextHref)
      }
    },
    [openNodePeek, openRoutePeek],
  )

  const handleOpenFullPage = useCallback(
    (hrefOverride?: string) => {
      const dest = hrefOverride || targetHref
      if (!dest) return
      closePeek()
      triggerNavigationProgress()
      router.push(dest)
    },
    [closePeek, router, targetHref],
  )

  const handleOpenInSplit = useCallback(() => {
    if (!targetHref) return
    useWorkspaceTabsStore.getState().openInSplit(targetHref, {
      title: resolvedTitle || undefined,
      ...(target?.kind === 'node'
        ? { spaceId: target.spaceId, nodeId: target.nodeId }
        : {}),
    })
    closePeek()
  }, [closePeek, resolvedTitle, target, targetHref])

  const handleCopyLink = useCallback(() => {
    if (!targetHref || typeof window === 'undefined') return
    const fullUrl = new URL(targetHref, window.location.origin).toString()
    copyTextToClipboard(fullUrl)
    toast.success(t('shellPower.tabs.linkCopied'))
  }, [t, targetHref])

  return (
    <AnimatePresence>
      {active && targetHref ? (
        <React.Fragment key="side-peek-layer">
          {/* Subtle click-outside backdrop */}
          <m.div
            key="side-peek-backdrop"
            aria-hidden="true"
            data-testid="side-peek-backdrop"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.16, ease: 'easeOut' }}
            onClick={closePeek}
            className="fixed inset-0 z-40 bg-black/15 backdrop-blur-[1px] dark:bg-black/35"
          />

          {/* Resizable Floating Acrylic Side Peek Panel */}
          <m.aside
            key="side-peek-panel"
            ref={panelRef}
            role="dialog"
            aria-modal="false"
            aria-label={resolvedTitle || t('shellPower.sidePeek.label')}
            data-testid="side-peek-panel"
            initial={{ opacity: 0, x: 24 }}
            animate={{ opacity: 1, x: 0 }}
            exit={{ opacity: 0, x: 24 }}
            transition={SIDE_PEEK_SPRING}
            style={
              {
                '--side-peek-w': `${width}px`,
                width: 'min(var(--side-peek-w), calc(100vw - 16px))',
              } as React.CSSProperties
            }
            className={cn(
              'fixed inset-y-2 right-2 z-50 flex flex-col overflow-hidden rounded-2xl',
              'bg-background/92 backdrop-blur-xl backdrop-saturate-180 dark:bg-background/88',
              'shadow-2xl ring-1 ring-black/[0.06] dark:ring-white/[0.10]',
              !resizing && 'transition-[width] duration-150 ease-out',
            )}
          >
            {/* Left-edge Resize Handle */}
            <div
              role="separator"
              aria-orientation="vertical"
              aria-label={t('shellPower.sidePeek.resizeHandle')}
              aria-valuemin={SIDE_PEEK_MIN_WIDTH}
              aria-valuemax={SIDE_PEEK_MAX_WIDTH}
              aria-valuenow={width}
              tabIndex={0}
              data-testid="side-peek-resize-handle"
              onPointerDown={handleResizePointerDown}
              onKeyDown={handleResizeKeyDown}
              onDoubleClick={() => setWidth(SIDE_PEEK_DEFAULT_WIDTH)}
              className={cn(
                'group absolute inset-y-0 left-0 z-20 flex w-2 cursor-col-resize items-center justify-center focus:outline-none',
                resizing && 'bg-primary/20',
              )}
            >
              <span
                aria-hidden="true"
                className={cn(
                  'h-10 w-1 rounded-full bg-muted-foreground/25 transition-colors group-hover:bg-primary/60 group-focus-visible:bg-primary',
                  resizing && 'bg-primary',
                )}
              />
            </div>

            {/* Top Action Bar */}
            <header className="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-border/60 bg-muted/25 px-3 pl-4">
              <div className="flex min-w-0 flex-1 items-center gap-1">
                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      disabled={!canGoBack}
                      onClick={goBack}
                      aria-label={t('common.back')}
                      data-testid="side-peek-back-btn"
                      className="flex size-7 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-accent hover:text-foreground active:scale-[0.96] disabled:pointer-events-none disabled:opacity-35 cursor-pointer"
                    >
                      <ArrowLeft className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t('common.back')}</TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      disabled={!canGoForward}
                      onClick={goForward}
                      aria-label={t('common.forward')}
                      data-testid="side-peek-forward-btn"
                      className="flex size-7 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-accent hover:text-foreground active:scale-[0.96] disabled:pointer-events-none disabled:opacity-35 cursor-pointer"
                    >
                      <ArrowRight className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t('common.forward')}</TooltipContent>
                </Tooltip>

                <span className="ml-1 truncate text-xs font-medium text-foreground">
                  {resolvedTitle}
                </span>
              </div>

              <div className="flex shrink-0 items-center gap-0.5">
                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      onClick={() => handleOpenFullPage()}
                      aria-label={t('shellPower.sidePeek.openFullPage')}
                      data-testid="side-peek-open-full-btn"
                      className="flex size-7 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-accent hover:text-foreground active:scale-[0.96] cursor-pointer"
                    >
                      <Maximize2 className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">
                    {t('shellPower.sidePeek.openFullPage')}
                  </TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      onClick={handleOpenInSplit}
                      aria-label={t('shellPower.tabs.openInSplit')}
                      data-testid="side-peek-open-split-btn"
                      className="flex size-7 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-accent hover:text-foreground active:scale-[0.96] cursor-pointer"
                    >
                      <Columns2 className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t('shellPower.tabs.openInSplit')}</TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      onClick={() => void handleCopyLink()}
                      aria-label={t('shellPower.tabs.copyLink')}
                      data-testid="side-peek-copy-link-btn"
                      className="flex size-7 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-accent hover:text-foreground active:scale-[0.96] cursor-pointer"
                    >
                      <Link2 className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t('shellPower.tabs.copyLink')}</TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      onClick={closePeek}
                      aria-label={t('common.close')}
                      data-testid="side-peek-close-btn"
                      className="flex size-7 items-center justify-center rounded-lg text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-destructive/15 hover:text-destructive active:scale-[0.96] cursor-pointer"
                    >
                      <X className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t('common.close')} (Esc)</TooltipContent>
                </Tooltip>
              </div>
            </header>

            {/* Live Suite / Node Stage */}
            <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden">
              <SplitSecondaryPane
                href={targetHref}
                onNavigateSplit={handleNavigateInPeek}
                onPromotePrimary={handleOpenFullPage}
              />
            </div>
          </m.aside>
        </React.Fragment>
      ) : null}
    </AnimatePresence>
  )
}
