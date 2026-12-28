'use client'

import React, { useCallback, useMemo, useRef } from 'react'
import { useAppRouter as useRouter, usePathname } from '@/lib/navigation'
import { useTranslation } from 'react-i18next'
import type { ImperativePanelGroupHandle } from 'react-resizable-panels'
import {
  ArrowLeftRight,
  ChevronDown,
  Columns2,
  ExternalLink,
  Maximize2,
  X,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from '@/components/ui/resizable'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import './i18n'
import { WorkspaceRouteIcon } from './routeIcon'
import {
  parseWorkspaceRoute,
  resolveTabDisplayTitle,
  type SystemRouteId,
} from './routeMeta'
import { SplitSecondaryPane } from './SplitSecondaryPane'
import { useWorkspaceTabsStore } from './tabsStore'

export interface SplitWorkspaceContainerProps {
  children: React.ReactNode
  /** Optional override renderer for custom full-suite right pane mounting. */
  renderSplitPane?: (href: string) => React.ReactNode
  className?: string
}

const QUICK_SPLIT_ROUTES: ReadonlyArray<{ href: string; routeId: SystemRouteId }> = [
  { href: '/', routeId: 'home' },
  { href: '/inbox', routeId: 'inbox' },
  { href: '/tasks', routeId: 'tasks' },
  { href: '/recent', routeId: 'recent' },
  { href: '/spaces', routeId: 'spaces' },
  { href: '/calendar', routeId: 'calendar' },
]

export function SplitWorkspaceContainer({
  children,
  renderSplitPane,
  className,
}: SplitWorkspaceContainerProps) {
  const { t } = useTranslation('kanri')
  const pathname = usePathname() || '/'
  const router = useRouter()

  const tabs = useWorkspaceTabsStore((s) => s.tabs)
  const splitHref = useWorkspaceTabsStore((s) => s.splitHref)
  const splitTitle = useWorkspaceTabsStore((s) => s.splitTitle)
  const splitSpaceName = useWorkspaceTabsStore((s) => s.splitSpaceName)
  const splitNodeName = useWorkspaceTabsStore((s) => s.splitNodeName)
  const splitNodeKind = useWorkspaceTabsStore((s) => s.splitNodeKind)
  const splitMimeType = useWorkspaceTabsStore((s) => s.splitMimeType)
  const splitRatio = useWorkspaceTabsStore((s) => s.splitRatio)
  const splitFocusPane = useWorkspaceTabsStore((s) => s.splitFocusPane)

  const openInSplit = useWorkspaceTabsStore((s) => s.openInSplit)
  const closeSplit = useWorkspaceTabsStore((s) => s.closeSplit)
  const swapSplitPanes = useWorkspaceTabsStore((s) => s.swapSplitPanes)
  const setSplitRatio = useWorkspaceTabsStore((s) => s.setSplitRatio)
  const resetSplitRatio = useWorkspaceTabsStore((s) => s.resetSplitRatio)
  const setSplitFocusPane = useWorkspaceTabsStore((s) => s.setSplitFocusPane)

  const panelGroupRef = useRef<ImperativePanelGroupHandle | null>(null)

  const parsedSplit = useMemo(
    () => (splitHref ? parseWorkspaceRoute(splitHref) : null),
    [splitHref],
  )

  const resolvedSplitTitle = useMemo(() => {
    if (!parsedSplit) return ''
    return resolveTabDisplayTitle(
      {
        kind: parsedSplit.kind,
        systemRouteId: parsedSplit.systemRouteId,
        title: splitTitle ?? undefined,
        spaceName: splitSpaceName,
        nodeName: splitNodeName,
      },
      t,
    )
  }, [parsedSplit, splitNodeName, splitSpaceName, splitTitle, t])

  const handleLayout = useCallback(
    (sizes: number[]) => {
      const leftSize = sizes[0]
      if (typeof leftSize === 'number' && Number.isFinite(leftSize)) {
        setSplitRatio(leftSize)
      }
    },
    [setSplitRatio],
  )

  const handleReset5050 = useCallback(() => {
    resetSplitRatio()
    panelGroupRef.current?.setLayout([50, 50])
  }, [resetSplitRatio])

  const handleSwapPanes = useCallback(() => {
    const { nextPrimaryHref } = swapSplitPanes(pathname)
    if (nextPrimaryHref && nextPrimaryHref !== pathname) {
      router.push(nextPrimaryHref)
    }
  }, [pathname, router, swapSplitPanes])

  const handlePromotePrimary = useCallback(
    (targetHref: string) => {
      closeSplit()
      if (targetHref !== pathname) {
        router.push(targetHref)
      }
    },
    [closeSplit, pathname, router],
  )

  const handleNavigateSplit = useCallback(
    (nextHref: string) => {
      openInSplit(nextHref)
    },
    [openInSplit],
  )

  // Single-pane mode: zero wrapper overhead
  if (!splitHref || !parsedSplit) {
    return (
      <div
        data-testid="workspace-primary-pane"
        className={cn('min-h-0 min-w-0 flex-1 overflow-y-auto bg-background', className)}
      >
        {children}
      </div>
    )
  }

  return (
    <div
      data-testid="workspace-split-container"
      className={cn('flex min-h-0 min-w-0 flex-1 overflow-hidden bg-background', className)}
    >
      <ResizablePanelGroup
        ref={panelGroupRef}
        direction="horizontal"
        onLayout={handleLayout}
      >
        {/* Left Primary Pane */}
        <ResizablePanel
          id="kanri-split-left"
          order={1}
          defaultSize={splitRatio}
          minSize={25}
          maxSize={75}
          className="flex min-h-0 min-w-0 flex-col"
        >
          <div
            role="region"
            aria-label={t('shellPower.split.primaryPaneLabel')}
            onPointerDown={() => setSplitFocusPane('left')}
            data-testid="workspace-primary-pane"
            data-focused={splitFocusPane === 'left' ? 'true' : 'false'}
            className={cn(
              'min-h-0 flex-1 overflow-y-auto bg-background transition-shadow',
              splitFocusPane === 'left' && 'ring-1 ring-inset ring-primary/15',
            )}
          >
            {children}
          </div>
        </ResizablePanel>

        {/* Interactive Split Resize Handle (double-click resets 50:50) */}
        <ResizableHandle
          onDoubleClick={handleReset5050}
          aria-label={t('shellPower.split.resizeHandleLabel')}
          title={t('shellPower.split.resizeHandleLabel')}
          data-testid="workspace-split-resize-handle"
          className="group w-1.5 bg-border/60 transition-colors hover:bg-primary/35 active:bg-primary/60"
        >
          <span
            aria-hidden="true"
            className="h-8 w-0.5 rounded-full bg-muted-foreground/35 transition-colors group-hover:bg-primary"
          />
        </ResizableHandle>

        {/* Right Secondary Pane */}
        <ResizablePanel
          id="kanri-split-right"
          order={2}
          defaultSize={100 - splitRatio}
          minSize={25}
          maxSize={75}
          className="flex min-h-0 min-w-0 flex-col"
        >
          <section
            aria-label={t('shellPower.split.paneLabel')}
            onPointerDown={() => setSplitFocusPane('right')}
            data-testid="workspace-secondary-split-pane"
            data-focused={splitFocusPane === 'right' ? 'true' : 'false'}
            className={cn(
              'flex h-full min-h-0 flex-col bg-background',
              splitFocusPane === 'right' && 'ring-1 ring-inset ring-primary/15',
            )}
          >
            {/* Split Pane Control Header */}
            <header className="flex h-9 shrink-0 items-center justify-between gap-2 border-b border-border bg-muted/35 px-2.5">
              {/* Target Route Switcher */}
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <button
                    type="button"
                    title={t('shellPower.split.switchTarget')}
                    data-testid="split-pane-target-switcher"
                    className="flex min-w-0 max-w-[65%] items-center gap-1.5 rounded-md px-1.5 py-1 text-xs font-medium text-foreground transition-colors hover:bg-accent cursor-pointer"
                  >
                    <WorkspaceRouteIcon
                      kind={parsedSplit.kind}
                      systemRouteId={parsedSplit.systemRouteId}
                      nodeName={splitNodeName}
                      nodeKind={splitNodeKind}
                      mimeType={splitMimeType}
                      className="size-3.5 text-primary"
                    />
                    <span className="truncate">{resolvedSplitTitle}</span>
                    <ChevronDown className="size-3 shrink-0 text-muted-foreground" />
                  </button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="start" className="w-60">
                  <DropdownMenuLabel>{t('shellPower.split.openTabsGroup')}</DropdownMenuLabel>
                  {tabs.map((tab) => {
                    const label = resolveTabDisplayTitle(tab, t)
                    return (
                      <DropdownMenuItem
                        key={tab.id}
                        onSelect={() =>
                          openInSplit(tab.href, {
                            title: label,
                            spaceId: tab.spaceId,
                            spaceName: tab.spaceName,
                            nodeId: tab.nodeId,
                            nodeName: tab.nodeName,
                            nodeKind: tab.nodeKind,
                            mimeType: tab.mimeType,
                          })
                        }
                      >
                        <WorkspaceRouteIcon
                          kind={tab.kind}
                          systemRouteId={tab.systemRouteId}
                          nodeName={tab.nodeName}
                          nodeKind={tab.nodeKind}
                          mimeType={tab.mimeType}
                        />
                        <span className="truncate text-xs">{label}</span>
                      </DropdownMenuItem>
                    )
                  })}

                  <DropdownMenuSeparator />
                  <DropdownMenuLabel>{t('shellPower.split.quickViewsGroup')}</DropdownMenuLabel>
                  {QUICK_SPLIT_ROUTES.map((item) => (
                    <DropdownMenuItem
                      key={item.href}
                      onSelect={() => openInSplit(item.href)}
                    >
                      <WorkspaceRouteIcon kind="system" systemRouteId={item.routeId} />
                      <span className="truncate text-xs">
                        {resolveTabDisplayTitle(
                          { kind: 'system', systemRouteId: item.routeId },
                          t,
                        )}
                      </span>
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>

              {/* Split Controls: Swap, 50:50 Reset, Promote, Open External, Close */}
              <div className="flex shrink-0 items-center gap-0.5">
                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      onClick={handleSwapPanes}
                      aria-label={t('shellPower.split.swapPanes')}
                      data-testid="split-pane-swap-btn"
                      className="flex size-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
                    >
                      <ArrowLeftRight className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t('shellPower.split.swapPanes')}</TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      onClick={handleReset5050}
                      aria-label={t('shellPower.split.resetRatio')}
                      data-testid="split-pane-reset-ratio-btn"
                      className="flex size-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
                    >
                      <Columns2 className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t('shellPower.split.resetRatio')}</TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      onClick={() => handlePromotePrimary(splitHref)}
                      aria-label={t('shellPower.split.promoteToPrimary')}
                      data-testid="split-pane-promote-btn"
                      className="flex size-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
                    >
                      <Maximize2 className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">
                    {t('shellPower.split.promoteToPrimary')}
                  </TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <a
                      href={splitHref}
                      target="_blank"
                      rel="noopener noreferrer"
                      data-no-split-intercept="true"
                      aria-label={t('shellPower.split.openExternal')}
                      className="flex size-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                    >
                      <ExternalLink className="size-3.5" />
                    </a>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">
                    {t('shellPower.split.openExternal')}
                  </TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      onClick={closeSplit}
                      aria-label={t('shellPower.split.closeSplit')}
                      data-testid="split-pane-close-btn"
                      className="flex size-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-destructive/15 hover:text-destructive cursor-pointer"
                    >
                      <X className="size-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{t('shellPower.split.closeSplit')}</TooltipContent>
                </Tooltip>
              </div>
            </header>

            {/* Live Secondary Pane Body */}
            <div className="min-h-0 flex-1 overflow-y-auto bg-background">
              {renderSplitPane ? (
                renderSplitPane(splitHref)
              ) : (
                <SplitSecondaryPane
                  href={splitHref}
                  onNavigateSplit={handleNavigateSplit}
                  onPromotePrimary={handlePromotePrimary}
                />
              )}
            </div>
          </section>
        </ResizablePanel>
      </ResizablePanelGroup>
    </div>
  )
}
