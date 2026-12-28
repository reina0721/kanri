'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { m } from 'motion/react'
import { useAppRouter as useRouter, usePathname } from '@/lib/navigation'
import { useTranslation } from 'react-i18next'
import {
  DndContext,
  KeyboardSensor,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import {
  SortableContext,
  horizontalListSortingStrategy,
  sortableKeyboardCoordinates,
  useSortable,
} from '@dnd-kit/sortable'
import { CSS as DndCSS } from '@dnd-kit/utilities'
import {
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Columns2,
  Keyboard,
  Link2,
  PanelLeftOpen,
  Pin,
  PinOff,
  Search,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn, copyTextToClipboard } from '@/lib/utils'
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from '@/components/ui/context-menu'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { triggerNavigationProgress } from '@/components/shell/NavigationProgressBar'
import './i18n'
import { shouldOpenInSplitFromClick } from './altClick'
import { useKeyboardShortcutsModalStore } from './KeyboardShortcutsModal'
import { WorkspaceRouteIcon } from './routeIcon'
import { parseWorkspaceRoute, resolveTabDisplayTitle } from './routeMeta'
import { HOME_TAB_ID, useWorkspaceTabsStore, type WorkspaceTab } from './tabsStore'

const TAB_UNDERLINE_SPRING = {
  type: 'spring' as const,
  stiffness: 520,
  damping: 38,
  mass: 0.7,
}

export interface WorkspaceTabStripProps {
  /** Optional leading slot (e.g. expand-sidebar button when sidebar is collapsed). */
  leadingSlot?: React.ReactNode
  /** Automatically render an expand-sidebar button when `sidebarCollapsed` is true. */
  showExpandSidebarButton?: boolean
  /** Additional classes on the outer tab strip container. */
  className?: string
}

interface SortableTabItemProps {
  tab: WorkspaceTab
  displayTitle: string
  isActive: boolean
  isInSplit: boolean
  hasOtherUnpinned: boolean
  hasRightUnpinned: boolean
  hasAnyUnpinned: boolean
  onActivate: (tab: WorkspaceTab, e: React.MouseEvent) => void
  onClose: (tabId: string) => void
  onCloseOthers: (tabId: string) => void
  onCloseToRight: (tabId: string) => void
  onCloseAllUnpinned: () => void
  onTogglePin: (tabId: string) => void
  onOpenInSplit: (tab: WorkspaceTab) => void
  onCopyLink: (tab: WorkspaceTab) => void
}

function SortableTabItem({
  tab,
  displayTitle,
  isActive,
  isInSplit,
  hasOtherUnpinned,
  hasRightUnpinned,
  hasAnyUnpinned,
  onActivate,
  onClose,
  onCloseOthers,
  onCloseToRight,
  onCloseAllUnpinned,
  onTogglePin,
  onOpenInSplit,
  onCopyLink,
}: SortableTabItemProps) {
  const { t } = useTranslation('kanri')
  const isHome = tab.id === HOME_TAB_ID
  const canClose = !isHome && !tab.pinned

  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({
    id: tab.id,
    disabled: isHome,
  })

  // Clamp drag strictly to horizontal axis & use Translate to avoid width scaling distortion
  const style: React.CSSProperties = {
    transform: DndCSS.Translate.toString(transform ? { ...transform, y: 0 } : null),
    transition,
  }

  return (
    <ContextMenu>
      <ContextMenuTrigger asChild>
        <div
          ref={setNodeRef}
          style={style}
          {...attributes}
          {...listeners}
          role="tab"
          aria-selected={isActive}
          data-tab-id={tab.id}
          data-active={isActive ? 'true' : 'false'}
          data-pinned={tab.pinned ? 'true' : 'false'}
          data-testid={`workspace-tab-${tab.id}`}
          title={displayTitle}
          onMouseDown={(e) => {
            // Prevent browser auto-scroll icon from hijacking middle-click close
            if (e.button === 1) {
              e.preventDefault()
            }
          }}
          onAuxClick={(e) => {
            if (e.button === 1 && canClose) {
              e.preventDefault()
              e.stopPropagation()
              onClose(tab.id)
            }
          }}
          onClick={(e) => onActivate(tab, e)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              onActivate(tab, e as unknown as React.MouseEvent)
              return
            }
            if (isHome && e.key === ' ') {
              e.preventDefault()
              onActivate(tab, e as unknown as React.MouseEvent)
              return
            }
            listeners?.onKeyDown?.(e)
          }}
          className={cn(
            'group relative flex h-8 shrink-0 select-none items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium transition-[transform,background-color,color,box-shadow] duration-150 ease-out cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
            !isDragging && 'active:scale-[0.96]',
            tab.pinned ? 'max-w-[144px]' : 'min-w-[112px] max-w-[196px]',
            isActive
              ? 'bg-background text-foreground shadow-2xs ring-1 ring-border/80'
              : 'text-muted-foreground hover:bg-background/65 hover:text-foreground',
            isDragging && 'z-30 opacity-90 shadow-md ring-1 ring-primary/40',
          )}
        >
          {/* Crisp active accent underline */}
          {isActive && (
            <m.span
              layoutId="tab-active-underline"
              aria-hidden="true"
              transition={TAB_UNDERLINE_SPRING}
              className="pointer-events-none absolute inset-x-2.5 -bottom-[4px] h-[2px] rounded-full bg-primary"
            />
          )}

          <WorkspaceRouteIcon
            kind={tab.kind}
            systemRouteId={tab.systemRouteId}
            nodeName={tab.nodeName}
            nodeKind={tab.nodeKind}
            mimeType={tab.mimeType}
            className={cn(
              'size-3.5 shrink-0',
              isActive ? 'text-primary' : 'text-muted-foreground group-hover:text-foreground',
            )}
          />

          <span className="min-w-0 flex-1 truncate">{displayTitle}</span>

          {/* Subtle badge when this tab is currently mirrored in the right split pane */}
          {isInSplit && (
            <span
              aria-hidden="true"
              className="size-1.5 shrink-0 rounded-full bg-primary/70"
              title={t('shellPower.split.paneLabel')}
            />
          )}

          {/* Pinned indicator or Close button */}
          {tab.pinned ? (
            !isHome ? (
              <button
                type="button"
                onPointerDown={(e) => e.stopPropagation()}
                onClick={(e) => {
                  e.stopPropagation()
                  onTogglePin(tab.id)
                }}
                title={t('shellPower.tabs.unpinTab')}
                aria-label={t('shellPower.tabs.unpinTab')}
                className="flex size-4 shrink-0 items-center justify-center rounded text-muted-foreground/75 transition-[transform,background-color,color] duration-150 ease-out hover:bg-accent hover:text-foreground active:scale-[0.92] cursor-pointer"
              >
                <Pin className="size-3" />
              </button>
            ) : null
          ) : (
            <button
              type="button"
              onPointerDown={(e) => e.stopPropagation()}
              onClick={(e) => {
                e.stopPropagation()
                onClose(tab.id)
              }}
              title={t('shellPower.tabs.closeTab')}
              aria-label={`${t('shellPower.tabs.closeTab')}: ${displayTitle}`}
              data-testid={`workspace-tab-close-${tab.id}`}
              className={cn(
                'flex size-4 shrink-0 items-center justify-center rounded transition-[transform,opacity,background-color,color] duration-150 ease-out hover:bg-muted-foreground/15 hover:text-foreground active:scale-[0.92] cursor-pointer',
                isActive ? 'opacity-70 hover:opacity-100' : 'opacity-0 group-hover:opacity-80 hover:!opacity-100 focus-visible:opacity-100',
              )}
            >
              <X className="size-3" />
            </button>
          )}
        </div>
      </ContextMenuTrigger>

      <ContextMenuContent className="w-52">
        <ContextMenuItem onClick={() => onOpenInSplit(tab)}>
          <Columns2 className="size-3.5 text-primary" />
          <span>{t('shellPower.tabs.openInSplit')}</span>
        </ContextMenuItem>

        <ContextMenuItem onClick={() => onCopyLink(tab)}>
          <Link2 className="size-3.5 text-muted-foreground" />
          <span>{t('shellPower.tabs.copyLink')}</span>
        </ContextMenuItem>

        {!isHome && (
          <>
            <ContextMenuSeparator />
            <ContextMenuItem onClick={() => onTogglePin(tab.id)}>
              {tab.pinned ? (
                <>
                  <PinOff className="size-3.5 text-muted-foreground" />
                  <span>{t('shellPower.tabs.unpinTab')}</span>
                </>
              ) : (
                <>
                  <Pin className="size-3.5 text-muted-foreground" />
                  <span>{t('shellPower.tabs.pinTab')}</span>
                </>
              )}
            </ContextMenuItem>
          </>
        )}

        <ContextMenuSeparator />

        <ContextMenuItem disabled={!canClose} onClick={() => onClose(tab.id)}>
          <X className="size-3.5 text-muted-foreground" />
          <span>{t('shellPower.tabs.closeTab')}</span>
        </ContextMenuItem>

        <ContextMenuItem disabled={!hasOtherUnpinned} onClick={() => onCloseOthers(tab.id)}>
          <span>{t('shellPower.tabs.closeOthers')}</span>
        </ContextMenuItem>

        <ContextMenuItem disabled={!hasRightUnpinned} onClick={() => onCloseToRight(tab.id)}>
          <span>{t('shellPower.tabs.closeToRight')}</span>
        </ContextMenuItem>

        {hasAnyUnpinned && (
          <>
            <ContextMenuSeparator />
            <ContextMenuItem
              onClick={onCloseAllUnpinned}
              className="text-destructive focus:text-destructive"
            >
              <span>{t('shellPower.tabs.closeAllUnpinned')}</span>
            </ContextMenuItem>
          </>
        )}
      </ContextMenuContent>
    </ContextMenu>
  )
}

export function WorkspaceTabStrip({
  leadingSlot,
  showExpandSidebarButton = false,
  className,
}: WorkspaceTabStripProps) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const pathname = usePathname() || '/'

  const tabs = useWorkspaceTabsStore((s) => s.tabs)
  const activeTabId = useWorkspaceTabsStore((s) => s.activeTabId)
  const splitHref = useWorkspaceTabsStore((s) => s.splitHref)
  const closeTab = useWorkspaceTabsStore((s) => s.closeTab)
  const closeOtherTabs = useWorkspaceTabsStore((s) => s.closeOtherTabs)
  const closeTabsToRight = useWorkspaceTabsStore((s) => s.closeTabsToRight)
  const closeAllUnpinnedTabs = useWorkspaceTabsStore((s) => s.closeAllUnpinnedTabs)
  const togglePinTab = useWorkspaceTabsStore((s) => s.togglePinTab)
  const reorderTabs = useWorkspaceTabsStore((s) => s.reorderTabs)
  const openInSplit = useWorkspaceTabsStore((s) => s.openInSplit)
  const closeSplit = useWorkspaceTabsStore((s) => s.closeSplit)

  const sidebarCollapsed = useWorkspaceUiStore((s) => s.sidebarCollapsed)
  const setSidebarCollapsed = useWorkspaceUiStore((s) => s.setSidebarCollapsed)
  const reducedMotion = useWorkspaceUiStore((s) => s.reducedMotion)
  const setShortcutsOpen = useKeyboardShortcutsModalStore((s) => s.setOpen)

  const scrollContainerRef = useRef<HTMLDivElement | null>(null)
  const trackRef = useRef<HTMLDivElement | null>(null)
  const [scrollState, setScrollState] = useState({
    canScrollLeft: false,
    canScrollRight: false,
    hasOverflow: false,
  })
  const [overflowOpen, setOverflowOpen] = useState(false)
  const [overflowQuery, setOverflowQuery] = useState('')

  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: { distance: 6 },
    }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  )

  const measureScroll = useCallback(() => {
    const el = scrollContainerRef.current
    if (!el) return
    const overflow = el.scrollWidth - el.clientWidth > 2
    const canLeft = el.scrollLeft > 2
    const canRight = el.scrollLeft + el.clientWidth < el.scrollWidth - 2
    setScrollState((prev) =>
      prev.canScrollLeft === canLeft &&
      prev.canScrollRight === canRight &&
      prev.hasOverflow === overflow
        ? prev
        : { canScrollLeft: canLeft, canScrollRight: canRight, hasOverflow: overflow },
    )
  }, [])

  // Observe container & inner tab track resize + scroll position
  useEffect(() => {
    const scroller = scrollContainerRef.current
    const track = trackRef.current
    if (!scroller) return

    let rafId: number | null = null
    const scheduleMeasure = () => {
      if (rafId !== null) window.cancelAnimationFrame(rafId)
      rafId = window.requestAnimationFrame(() => {
        rafId = null
        measureScroll()
      })
    }

    scheduleMeasure()
    scroller.addEventListener('scroll', scheduleMeasure, { passive: true })

    let ro: ResizeObserver | null = null
    if (typeof ResizeObserver !== 'undefined') {
      ro = new ResizeObserver(scheduleMeasure)
      ro.observe(scroller)
      if (track) ro.observe(track)
    }

    return () => {
      scroller.removeEventListener('scroll', scheduleMeasure)
      ro?.disconnect()
      if (rafId !== null) window.cancelAnimationFrame(rafId)
    }
  }, [measureScroll, tabs.length])

  // Auto-scroll active tab into view when navigating or opening new tabs
  useEffect(() => {
    const scroller = scrollContainerRef.current
    if (!scroller || !activeTabId) return
    const tabEls = scroller.querySelectorAll<HTMLElement>('[data-tab-id]')
    let activeEl: HTMLElement | null = null
    for (const el of tabEls) {
      if (el.dataset.tabId === activeTabId) {
        activeEl = el
        break
      }
    }
    if (!activeEl) return
    activeEl.scrollIntoView({
      behavior: reducedMotion ? 'auto' : 'smooth',
      inline: 'nearest',
      block: 'nearest',
    })
    measureScroll()
  }, [activeTabId, measureScroll, reducedMotion, tabs.length])

  const scrollByDelta = useCallback(
    (delta: number) => {
      const scroller = scrollContainerRef.current
      if (!scroller) return
      scroller.scrollBy({
        left: delta,
        behavior: reducedMotion ? 'auto' : 'smooth',
      })
    },
    [reducedMotion],
  )

  const handleDragEnd = useCallback(
    (event: DragEndEvent) => {
      const { active, over } = event
      if (!over || active.id === over.id) return
      reorderTabs(String(active.id), String(over.id))
    },
    [reorderTabs],
  )

  const handleActivateTab = useCallback(
    (tab: WorkspaceTab, event: React.MouseEvent) => {
      if (shouldOpenInSplitFromClick(event)) {
        event.preventDefault()
        event.stopPropagation()
        openInSplit(tab.href, {
          title: resolveTabDisplayTitle(tab, t),
          spaceId: tab.spaceId,
          spaceName: tab.spaceName,
          nodeId: tab.nodeId,
          nodeName: tab.nodeName,
          nodeKind: tab.nodeKind,
          mimeType: tab.mimeType,
        })
        return
      }
      if (tab.href !== pathname) {
        triggerNavigationProgress()
        router.push(tab.href)
      }
    },
    [openInSplit, pathname, router, t],
  )

  const handleCloseTab = useCallback(
    (tabId: string) => {
      const nextHref = closeTab(tabId)
      if (nextHref && nextHref !== pathname) {
        triggerNavigationProgress()
        router.push(nextHref)
      }
    },
    [closeTab, pathname, router],
  )

  const handleCloseOthers = useCallback(
    (tabId: string) => {
      const nextHref = closeOtherTabs(tabId)
      if (nextHref && nextHref !== pathname) {
        triggerNavigationProgress()
        router.push(nextHref)
      }
    },
    [closeOtherTabs, pathname, router],
  )

  const handleCloseToRight = useCallback(
    (tabId: string) => {
      const nextHref = closeTabsToRight(tabId)
      if (nextHref && nextHref !== pathname) {
        triggerNavigationProgress()
        router.push(nextHref)
      }
    },
    [closeTabsToRight, pathname, router],
  )

  const handleCloseAllUnpinned = useCallback(() => {
    const nextHref = closeAllUnpinnedTabs()
    if (nextHref && nextHref !== pathname) {
      triggerNavigationProgress()
      router.push(nextHref)
    }
  }, [closeAllUnpinnedTabs, pathname, router])

  const handleOpenInSplit = useCallback(
    (tab: WorkspaceTab) => {
      openInSplit(tab.href, {
        title: resolveTabDisplayTitle(tab, t),
        spaceId: tab.spaceId,
        spaceName: tab.spaceName,
        nodeId: tab.nodeId,
        nodeName: tab.nodeName,
        nodeKind: tab.nodeKind,
        mimeType: tab.mimeType,
      })
    },
    [openInSplit, t],
  )

  const handleCopyLink = useCallback(
    (tab: WorkspaceTab) => {
      const origin = typeof window !== 'undefined' ? window.location.origin : ''
      copyTextToClipboard(`${origin}${tab.href}`)
      toast.success(t('shellPower.tabs.linkCopied'))
    },
    [t],
  )

  const handleToggleSplitButton = useCallback(() => {
    if (splitHref) {
      closeSplit()
      return
    }
    // Prefer opening the most recently visited OTHER tab, or fall back to current route / Home
    const otherTab = [...tabs]
      .filter((tb) => tb.id !== activeTabId)
      .sort((a, b) => b.lastVisitedAt - a.lastVisitedAt)[0]
    const fallbackTab = otherTab ?? tabs.find((tb) => tb.id === activeTabId) ?? tabs[0]
    if (fallbackTab) {
      handleOpenInSplit(fallbackTab)
    } else {
      openInSplit(pathname)
    }
  }, [activeTabId, closeSplit, handleOpenInSplit, openInSplit, pathname, splitHref, tabs])

  const unpinnedCount = useMemo(
    () => tabs.filter((tb) => tb.id !== HOME_TAB_ID && !tb.pinned).length,
    [tabs],
  )

  const resolvedTabEntries = useMemo(
    () =>
      tabs.map((tab, index) => ({
        tab,
        index,
        displayTitle: resolveTabDisplayTitle(tab, t),
      })),
    [tabs, t],
  )

  const filteredOverflowTabs = useMemo(() => {
    const q = overflowQuery.trim().toLowerCase()
    if (!q) return resolvedTabEntries
    return resolvedTabEntries.filter(
      (entry) =>
        entry.displayTitle.toLowerCase().includes(q) ||
        entry.tab.href.toLowerCase().includes(q),
    )
  }, [overflowQuery, resolvedTabEntries])

  const activeParsedPath = parseWorkspaceRoute(pathname)?.canonicalPath ?? pathname

  return (
    <div
      role="tablist"
      aria-label={t('shellPower.tabs.stripLabel')}
      data-testid="workspace-tab-strip"
      className={cn(
        'flex h-10 w-full shrink-0 items-center gap-1 border-b border-border bg-sidebar/60 px-2 select-none',
        className,
      )}
    >
      {/* Optional leading slot or collapsed sidebar expand toggle */}
      {leadingSlot}
      {showExpandSidebarButton && sidebarCollapsed && (
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              onClick={() => setSidebarCollapsed(false)}
              aria-label={t('shellPower.tabs.expandSidebar')}
              data-testid="tabstrip-expand-sidebar-btn"
              className="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-foreground active:scale-[0.96] cursor-pointer"
            >
              <PanelLeftOpen className="size-4" />
            </button>
          </TooltipTrigger>
          <TooltipContent side="bottom">{t('shellPower.tabs.expandSidebar')}</TooltipContent>
        </Tooltip>
      )}

      {/* Left Scroll Chevron (shown when overflowed) */}
      {scrollState.hasOverflow && (
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              onClick={() => scrollByDelta(-220)}
              disabled={!scrollState.canScrollLeft}
              aria-label={t('shellPower.tabs.scrollLeft')}
              data-testid="workspace-tabs-scroll-left"
              className="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-foreground active:scale-[0.96] disabled:pointer-events-none disabled:opacity-30 cursor-pointer"
            >
              <ChevronLeft className="size-4" />
            </button>
          </TooltipTrigger>
          <TooltipContent side="bottom">{t('shellPower.tabs.scrollLeft')}</TooltipContent>
        </Tooltip>
      )}

      {/* Scrollable Horizontal Tab Rail */}
      <div className="relative min-w-0 flex-1">
        {scrollState.canScrollLeft && (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-y-0 left-0 z-10 w-5 bg-gradient-to-r from-sidebar to-transparent"
          />
        )}

        <div
          ref={scrollContainerRef}
          onWheel={(e) => {
            // Translate vertical mouse-wheel over the tab strip into smooth horizontal scroll
            if (Math.abs(e.deltaY) > Math.abs(e.deltaX) && scrollState.hasOverflow) {
              e.currentTarget.scrollLeft += e.deltaY
            }
          }}
          className="flex items-center overflow-x-auto py-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        >
          <DndContext
            id="kanri-workspace-tabs-dnd"
            sensors={sensors}
            collisionDetection={closestCenter}
            onDragEnd={handleDragEnd}
          >
            <SortableContext
              items={tabs.map((tb) => tb.id)}
              strategy={horizontalListSortingStrategy}
            >
              <div ref={trackRef} className="flex items-center gap-1 pr-1">
                {resolvedTabEntries.map(({ tab, index, displayTitle }) => {
                  const isActive =
                    tab.id === activeTabId || tab.canonicalPath === activeParsedPath
                  const hasOtherUnpinned = tabs.some(
                    (other) => other.id !== HOME_TAB_ID && !other.pinned && other.id !== tab.id,
                  )
                  const hasRightUnpinned = tabs
                    .slice(index + 1)
                    .some((rightTab) => rightTab.id !== HOME_TAB_ID && !rightTab.pinned)

                  return (
                    <SortableTabItem
                      key={tab.id}
                      tab={tab}
                      displayTitle={displayTitle}
                      isActive={isActive}
                      isInSplit={Boolean(splitHref && splitHref === tab.canonicalPath)}
                      hasOtherUnpinned={hasOtherUnpinned}
                      hasRightUnpinned={hasRightUnpinned}
                      hasAnyUnpinned={unpinnedCount > 0}
                      onActivate={handleActivateTab}
                      onClose={handleCloseTab}
                      onCloseOthers={handleCloseOthers}
                      onCloseToRight={handleCloseToRight}
                      onCloseAllUnpinned={handleCloseAllUnpinned}
                      onTogglePin={togglePinTab}
                      onOpenInSplit={handleOpenInSplit}
                      onCopyLink={handleCopyLink}
                    />
                  )
                })}
              </div>
            </SortableContext>
          </DndContext>
        </div>

        {scrollState.canScrollRight && (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-y-0 right-0 z-10 w-5 bg-gradient-to-l from-sidebar to-transparent"
          />
        )}
      </div>

      {/* Right Scroll Chevron (shown when overflowed) */}
      {scrollState.hasOverflow && (
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              onClick={() => scrollByDelta(220)}
              disabled={!scrollState.canScrollRight}
              aria-label={t('shellPower.tabs.scrollRight')}
              data-testid="workspace-tabs-scroll-right"
              className="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-foreground active:scale-[0.96] disabled:pointer-events-none disabled:opacity-30 cursor-pointer"
            >
              <ChevronRight className="size-4" />
            </button>
          </TooltipTrigger>
          <TooltipContent side="bottom">{t('shellPower.tabs.scrollRight')}</TooltipContent>
        </Tooltip>
      )}

      {/* Right Action Cluster: Overflow Tabs Dropdown + Split View Toggle + Keyboard Shortcuts */}
      <div className="flex shrink-0 items-center gap-0.5 border-l border-border/80 pl-1.5">
        <DropdownMenu
          open={overflowOpen}
          onOpenChange={(next) => {
            setOverflowOpen(next)
            if (!next) setOverflowQuery('')
          }}
        >
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              aria-label={t('shellPower.tabs.overflowTrigger', { count: tabs.length })}
              title={t('shellPower.tabs.overflowTitle')}
              data-testid="workspace-tabs-overflow-trigger"
              className={cn(
                'flex h-7 items-center gap-1 rounded-md px-1.5 text-xs text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-foreground active:scale-[0.96] cursor-pointer',
                scrollState.hasOverflow && 'bg-background/80 text-foreground ring-1 ring-border/70',
              )}
            >
              <span className="tabular-nums text-[11px] font-medium">{tabs.length}</span>
              <ChevronDown className="size-3.5" />
            </button>
          </DropdownMenuTrigger>

          <DropdownMenuContent align="end" className="w-72 p-1.5">
            <DropdownMenuLabel className="flex items-center justify-between px-2 py-1 text-xs">
              <span>{t('shellPower.tabs.overflowTitle')}</span>
              <span className="tabular-nums text-[11px] font-normal text-muted-foreground">
                {t('shellPower.tabs.tabCount', { count: tabs.length })}
              </span>
            </DropdownMenuLabel>

            {tabs.length >= 6 && (
              <div className="px-1.5 pb-1.5">
                <div className="relative">
                  <Search className="pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={overflowQuery}
                    onChange={(e) => setOverflowQuery(e.target.value)}
                    onKeyDown={(e) => e.stopPropagation()}
                    placeholder={t('shellPower.tabs.searchTabsPlaceholder')}
                    className="h-7 pl-7 text-xs"
                  />
                </div>
              </div>
            )}

            <div className="max-h-72 overflow-y-auto">
              {filteredOverflowTabs.length === 0 ? (
                <div className="py-5 text-center text-xs text-muted-foreground">
                  {t('shellPower.tabs.noMatchingTabs')}
                </div>
              ) : (
                filteredOverflowTabs.map(({ tab, displayTitle }) => {
                  const isActive =
                    tab.id === activeTabId || tab.canonicalPath === activeParsedPath
                  const canClose = tab.id !== HOME_TAB_ID && !tab.pinned
                  return (
                    <DropdownMenuItem
                      key={tab.id}
                      onSelect={() => {
                        if (tab.href !== pathname) {
                          triggerNavigationProgress()
                          router.push(tab.href)
                        }
                      }}
                      className="group/item flex items-center gap-2 pr-1.5"
                    >
                      <WorkspaceRouteIcon
                        kind={tab.kind}
                        systemRouteId={tab.systemRouteId}
                        nodeName={tab.nodeName}
                        nodeKind={tab.nodeKind}
                        mimeType={tab.mimeType}
                        className={cn(isActive && 'text-primary')}
                      />
                      <span
                        className={cn(
                          'min-w-0 flex-1 truncate text-xs',
                          isActive && 'font-semibold text-primary',
                        )}
                      >
                        {displayTitle}
                      </span>

                      {tab.pinned && (
                        <Pin className="size-3 shrink-0 text-muted-foreground/70" />
                      )}
                      {isActive && <Check className="size-3.5 shrink-0 text-primary" />}

                      <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover/item:opacity-100">
                        <button
                          type="button"
                          onClick={(e) => {
                            e.preventDefault()
                            e.stopPropagation()
                            handleOpenInSplit(tab)
                            setOverflowOpen(false)
                          }}
                          title={t('shellPower.tabs.openInSplit')}
                          aria-label={t('shellPower.tabs.openInSplit')}
                          className="flex size-5 items-center justify-center rounded text-muted-foreground hover:bg-background hover:text-primary cursor-pointer"
                        >
                          <Columns2 className="size-3" />
                        </button>
                        {canClose && (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.preventDefault()
                              e.stopPropagation()
                              handleCloseTab(tab.id)
                            }}
                            title={t('shellPower.tabs.closeTab')}
                            aria-label={t('shellPower.tabs.closeTab')}
                            className="flex size-5 items-center justify-center rounded text-muted-foreground hover:bg-background hover:text-destructive cursor-pointer"
                          >
                            <X className="size-3" />
                          </button>
                        )}
                      </div>
                    </DropdownMenuItem>
                  )
                })
              )}
            </div>

            {unpinnedCount > 0 && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  onSelect={handleCloseAllUnpinned}
                  className="text-xs text-destructive focus:text-destructive"
                >
                  <X className="size-3.5" />
                  <span>{t('shellPower.tabs.closeAllUnpinned')}</span>
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>

        {/* Split View Toggle */}
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              onClick={handleToggleSplitButton}
              aria-label={
                splitHref
                  ? t('shellPower.tabs.toggleSplitClose')
                  : t('shellPower.tabs.toggleSplitOpen')
              }
              aria-pressed={Boolean(splitHref)}
              data-testid="workspace-split-toggle-btn"
              className={cn(
                'flex size-7 items-center justify-center rounded-md transition-[transform,background-color,color] duration-150 ease-out active:scale-[0.96] cursor-pointer',
                splitHref
                  ? 'bg-primary/12 text-primary'
                  : 'text-muted-foreground hover:bg-sidebar-accent hover:text-foreground',
              )}
            >
              <Columns2 className="size-3.5" />
            </button>
          </TooltipTrigger>
          <TooltipContent side="bottom">
            {splitHref
              ? t('shellPower.tabs.toggleSplitClose')
              : t('shellPower.tabs.toggleSplitOpen')}
          </TooltipContent>
        </Tooltip>

        {/* Keyboard Shortcuts Trigger */}
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              onClick={() => setShortcutsOpen(true)}
              aria-label={t('shellPower.tabs.shortcutsButton')}
              data-testid="workspace-shortcuts-trigger-btn"
              className="flex size-7 items-center justify-center rounded-md text-muted-foreground transition-[transform,background-color,color] duration-150 ease-out hover:bg-sidebar-accent hover:text-foreground active:scale-[0.96] cursor-pointer"
            >
              <Keyboard className="size-3.5" />
            </button>
          </TooltipTrigger>
          <TooltipContent side="bottom">
            {t('shellPower.tabs.shortcutsButton')} (?)
          </TooltipContent>
        </Tooltip>
      </div>
    </div>
  )
}
