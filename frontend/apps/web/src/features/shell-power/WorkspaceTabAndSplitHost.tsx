'use client'

import React, { useEffect } from 'react'
import { PanelLeftOpen } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { lazyClient } from '@/lib/lazy'
import { useAppRouter as useRouter, usePathname } from '@/lib/navigation'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import './i18n'
import { extractWorkspaceHrefFromAnchor, useAltClickSplitInterceptor } from './altClick'
import { EngineKeepAliveHost } from './EngineKeepAliveHost'
import { isEditableEventTarget } from './KeyboardShortcutsModal'
import { parseWorkspaceRoute } from './routeMeta'
import { isSidePeekEnabled, openInSidePeekIfEnabled, useSidePeekStore } from './sidePeekStore'
import { HOME_TAB_ID, useWorkspaceTabsStore } from './tabsStore'
import { useEffectiveTabStripMode } from './tabStripMode'
import { useWorkspaceTabsSync } from './useWorkspaceTabsSync'
import { WorkspaceTabStrip } from './WorkspaceTabStrip'

const SidePeekHost = lazyClient(
  () => import('./SidePeekHost').then((m) => m.SidePeekHost),
)

const SplitWorkspaceContainer = lazyClient(
  () => import('./SplitWorkspaceContainer').then((m) => m.SplitWorkspaceContainer),
)

export interface WorkspaceTabAndSplitHostProps {
  children: React.ReactNode
  /** Show the multi-tab strip above the main stage. Default `true`. */
  showTabStrip?: boolean
  /** Render expand-sidebar button inside tab strip when sidebar is collapsed. */
  showExpandSidebarButton?: boolean
  /** Optional custom leading slot in the tab strip. */
  leadingSlot?: React.ReactNode
  /** Enable `Alt+Click` link interception for right split view. Default `true`. */
  enableAltClickSplit?: boolean
  /** Enable `Shift+Click` link interception for Universal Side Peek. Default `true`. */
  enableShiftClickSidePeek?: boolean
  /** Enable workspace keyboard shortcuts (`Cmd/Ctrl+\`, `Cmd/Ctrl+B`, `Alt+[/]/W`). Default `true`. */
  enableWorkspaceShortcuts?: boolean
  /** Optional custom renderer for the right split pane. */
  renderSplitPane?: (href: string) => React.ReactNode
  className?: string
}

let activeWorkspaceShortcutCount = 0
let activeShiftPeekInterceptorCount = 0

/**
 * Drop-in host component for `(workspace)/layout.tsx` that composes:
 * - `WorkspaceTabStrip` (sticky multi-tab bar with drag-reorder, pin, middle-click close, overflow scroll & dropdown)
 * - `SplitWorkspaceContainer` (`react-resizable-panels` side-by-side dual pane)
 * - `EngineKeepAliveHost` (`ActiveEngineBudget` Cap = 3 scroll snapshot preservation)
 * - `SidePeekHost` (Universal floating acrylic Side Peek panel)
 * - Global `Alt+Click` Split interceptor & `Shift+Click` Side Peek interceptor
 * - Global workspace shortcuts (`Cmd/Ctrl+\` split toggle, `Cmd/Ctrl+B` sidebar toggle, `Alt+[/]` tab cycling, `Alt+W` close tab)
 */
export function WorkspaceTabAndSplitHost({
  children,
  showTabStrip = true,
  showExpandSidebarButton = false,
  leadingSlot,
  enableAltClickSplit = true,
  enableShiftClickSidePeek = true,
  enableWorkspaceShortcuts = true,
  renderSplitPane,
  className,
}: WorkspaceTabAndSplitHostProps) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const pathname = usePathname() || '/'
  const { siteConfig } = useBootstrap()
  const sidebarCollapsed = useWorkspaceUiStore((s) => s.sidebarCollapsed)
  const setSidebarCollapsed = useWorkspaceUiStore((s) => s.setSidebarCollapsed)
  const sidePeekEnabled = enableShiftClickSidePeek && isSidePeekEnabled(siteConfig)
  const sidePeekOpen = useSidePeekStore((s) => s.isOpen)
  const splitOpen = useWorkspaceTabsStore((s) => Boolean(s.splitHref))

  // Always keep tabsStore (MRU working set, navStack, CommandPalette, EngineKeepAliveHost) synced
  // even when the visual tab strip is hidden (Feishu × Notion single-topbar default).
  useWorkspaceTabsSync()

  const effectiveTabStripMode = useEffectiveTabStripMode(siteConfig?.portal?.workspaceTabStripMode)
  const shouldRenderTabStrip = showTabStrip !== false && effectiveTabStripMode === 'compact'
  const isNodeRoute = parseWorkspaceRoute(pathname)?.kind === 'node'
  const showFloatingSidebarExpand =
    showExpandSidebarButton && sidebarCollapsed && !shouldRenderTabStrip && !isNodeRoute

  useAltClickSplitInterceptor(enableAltClickSplit)

  // Global Shift+Click link interceptor for `/s/[spaceId]/[nodeId]` -> Universal Side Peek
  useEffect(() => {
    if (!sidePeekEnabled || typeof document === 'undefined') return
    activeShiftPeekInterceptorCount += 1
    if (activeShiftPeekInterceptorCount > 1) {
      return () => {
        activeShiftPeekInterceptorCount = Math.max(0, activeShiftPeekInterceptorCount - 1)
      }
    }

    const onCaptureClick = (event: MouseEvent) => {
      if (
        event.defaultPrevented ||
        !event.shiftKey ||
        event.altKey ||
        event.ctrlKey ||
        event.metaKey ||
        event.button !== 0
      ) {
        return
      }
      const extracted = extractWorkspaceHrefFromAnchor(event.target)
      if (!extracted) return
      const parsed = parseWorkspaceRoute(extracted.href)
      if (parsed?.kind !== 'node' || !parsed.spaceId || !parsed.nodeId) return

      event.preventDefault()
      event.stopPropagation()
      openInSidePeekIfEnabled({
        spaceId: parsed.spaceId,
        nodeId: parsed.nodeId,
        title: extracted.title,
        siteConfig,
      })
    }

    document.addEventListener('click', onCaptureClick, true)
    return () => {
      activeShiftPeekInterceptorCount = Math.max(0, activeShiftPeekInterceptorCount - 1)
      document.removeEventListener('click', onCaptureClick, true)
    }
  }, [sidePeekEnabled, siteConfig])

  // Global workspace power shortcuts with strict IME & editor focus safety
  useEffect(() => {
    if (!enableWorkspaceShortcuts || typeof window === 'undefined') return
    activeWorkspaceShortcutCount += 1
    if (activeWorkspaceShortcutCount > 1) {
      return () => {
        activeWorkspaceShortcutCount = Math.max(0, activeWorkspaceShortcutCount - 1)
      }
    }

    let lastCompositionEndAt = 0
    const onCompositionEnd = () => {
      lastCompositionEndAt = performance.now()
    }

    const onKeyDown = (event: KeyboardEvent) => {
      if (
        event.isComposing ||
        event.keyCode === 229 ||
        performance.now() - lastCompositionEndAt < 20
      ) {
        return
      }

      const mod = event.metaKey || event.ctrlKey
      const editable = isEditableEventTarget(event.target)

      // Cmd/Ctrl + \ -> Toggle side-by-side Split View
      if (mod && !event.altKey && !event.shiftKey && (event.key === '\\' || event.code === 'Backslash')) {
        event.preventDefault()
        const state = useWorkspaceTabsStore.getState()
        if (state.splitHref) {
          state.closeSplit()
        } else {
          const otherTab = [...state.tabs]
            .filter((tb) => tb.id !== state.activeTabId)
            .sort((a, b) => b.lastVisitedAt - a.lastVisitedAt)[0]
          const targetHref = otherTab?.href ?? pathname
          state.openInSplit(targetHref)
        }
        return
      }

      // Cmd/Ctrl + B -> Toggle Secondary Sidebar (only outside editors/inputs so Bold keeps working!)
      if (mod && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'b' && !editable) {
        event.preventDefault()
        const ui = useWorkspaceUiStore.getState()
        ui.setSidebarCollapsed(!ui.sidebarCollapsed)
        return
      }

      // Alt + ArrowLeft / ArrowRight -> Back / Forward in workspace navStack
      // Alt + [ / Alt + ] -> Previous / Next workspace tab
      if (event.altKey && !mod && !event.shiftKey && !editable) {
        if (event.key === 'ArrowLeft') {
          const prevHref = useWorkspaceTabsStore.getState().goBack()
          if (prevHref && prevHref !== pathname) {
            event.preventDefault()
            router.push(prevHref)
          }
          return
        }
        if (event.key === 'ArrowRight') {
          const nextHref = useWorkspaceTabsStore.getState().goForward()
          if (nextHref && nextHref !== pathname) {
            event.preventDefault()
            router.push(nextHref)
          }
          return
        }
        if (event.key === '[' || event.code === 'BracketLeft') {
          event.preventDefault()
          const { tabs, activeTabId } = useWorkspaceTabsStore.getState()
          if (tabs.length < 2) return
          const idx = tabs.findIndex((tb) => tb.id === activeTabId)
          const prev = tabs[(idx - 1 + tabs.length) % tabs.length]
          if (prev && prev.href !== pathname) router.push(prev.href)
          return
        }
        if (event.key === ']' || event.code === 'BracketRight') {
          event.preventDefault()
          const { tabs, activeTabId } = useWorkspaceTabsStore.getState()
          if (tabs.length < 2) return
          const idx = tabs.findIndex((tb) => tb.id === activeTabId)
          const next = tabs[(idx + 1) % tabs.length]
          if (next && next.href !== pathname) router.push(next.href)
          return
        }
        if (event.key.toLowerCase() === 'w') {
          const store = useWorkspaceTabsStore.getState()
          const active = store.tabs.find((tb) => tb.id === store.activeTabId)
          if (active && active.id !== HOME_TAB_ID && !active.pinned) {
            event.preventDefault()
            const nextHref = store.closeTab(active.id)
            if (nextHref && nextHref !== pathname) router.push(nextHref)
          }
        }
      }
    }

    window.addEventListener('compositionend', onCompositionEnd)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      activeWorkspaceShortcutCount = Math.max(0, activeWorkspaceShortcutCount - 1)
      window.removeEventListener('compositionend', onCompositionEnd)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [enableWorkspaceShortcuts, pathname, router])

  return (
    <div
      data-testid="workspace-tab-split-host"
      className={cn(
        'relative flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-background',
        className,
      )}
    >
      {shouldRenderTabStrip && (
        <WorkspaceTabStrip
          leadingSlot={leadingSlot}
          showExpandSidebarButton={showExpandSidebarButton}
        />
      )}
      {showFloatingSidebarExpand && (
        <div className="pointer-events-auto absolute left-3 top-2.5 z-30">
          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                onClick={() => setSidebarCollapsed(false)}
                aria-label={t('shellPower.tabs.expandSidebar')}
                data-testid="floating-expand-sidebar-btn"
                className="flex size-8 items-center justify-center rounded-lg border border-border/70 bg-background/90 text-muted-foreground shadow-xs backdrop-blur-sm transition-[transform,background-color,color] duration-150 ease-out hover:bg-accent hover:text-foreground active:scale-[0.96] cursor-pointer"
              >
                <PanelLeftOpen className="size-4" />
              </button>
            </TooltipTrigger>
            <TooltipContent side="right">{t('shellPower.tabs.expandSidebar')}</TooltipContent>
          </Tooltip>
        </div>
      )}
      {splitOpen ? (
        <SplitWorkspaceContainer renderSplitPane={renderSplitPane}>
          <EngineKeepAliveHost>{children}</EngineKeepAliveHost>
        </SplitWorkspaceContainer>
      ) : (
        <div
          data-testid="workspace-primary-pane"
          className="min-h-0 min-w-0 flex-1 overflow-y-auto bg-background"
        >
          <EngineKeepAliveHost>{children}</EngineKeepAliveHost>
        </div>
      )}
      {sidePeekOpen && <SidePeekHost />}
    </div>
  )
}
