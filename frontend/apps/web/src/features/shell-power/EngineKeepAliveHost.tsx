import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  ACTIVE_ENGINE_CAP,
  ActiveEngineBudget,
  DEFAULT_ENGINE_MEMORY_BUDGET_MB,
  type EngineKind,
} from '@kanri/app-shell/engine-budget'
import { usePathname } from '@/lib/navigation'
import { inferSuiteKind } from '@/components/shell/FileSuiteIcon'
import { parseWorkspaceRoute } from './routeMeta'
import { useSidePeekStore } from './sidePeekStore'
import { useWorkspaceTabsStore, type WorkspaceTab } from './tabsStore'

export interface WarmEngineSlot {
  readonly tabId: string
  readonly pathname: string
  readonly spaceId?: string
  readonly nodeId?: string
  readonly engineKind: EngineKind
}

export interface EngineKeepAliveHostProps {
  children: React.ReactNode
  /**
   * Optional custom renderer for cached node stages. When supplied, each warm
   * node stage stays mounted inside React 19 `<Activity mode="visible|hidden">`
   * across route switches until evicted by Carbon's GDSF-Landlord scheduler.
   */
  renderCachedStage?: (slot: WarmEngineSlot) => React.ReactNode
}

type ActivityComponent = React.ComponentType<{
  mode: 'visible' | 'hidden'
  children?: React.ReactNode
}>

const ReactActivity = (React as unknown as { Activity?: ActivityComponent }).Activity

function KeepAliveBoundary({
  mode,
  children,
}: {
  mode: 'visible' | 'hidden'
  children: React.ReactNode
}) {
  if (ReactActivity) {
    return <ReactActivity mode={mode}>{children}</ReactActivity>
  }
  return (
    <div
      style={mode === 'hidden' ? { display: 'none' } : undefined}
      aria-hidden={mode === 'hidden' || undefined}
    >
      {children}
    </div>
  )
}

function mapTabToEngineKind(tab?: WorkspaceTab | null): EngineKind {
  if (!tab || tab.kind !== 'node') return 'default'
  const suite = inferSuiteKind(tab.nodeName ?? tab.title ?? '', tab.nodeKind, tab.mimeType)
  switch (suite) {
    case 'sheet':
    case 'office-sheet':
      return 'sheet'
    case 'pdf':
      return 'pdf'
    case 'whiteboard':
      return 'whiteboard'
    case 'bitable':
      return 'bitable'
    case 'doc':
    case 'office-word':
      return 'doc'
    case 'mindnote':
      return 'mindnote'
    case 'folder':
      return 'folder'
    default:
      return 'default'
  }
}

function findPrimaryScrollElement(host: HTMLElement | null): HTMLElement | null {
  if (!host) return null
  const primaryPane = host.closest<HTMLElement>('[data-testid="workspace-primary-pane"]')
  if (primaryPane && primaryPane.scrollHeight > primaryPane.clientHeight) {
    return primaryPane
  }
  const innerScrollable = host.querySelector<HTMLElement>('[data-stage-scroll="true"]')
  if (innerScrollable) return innerScrollable
  return primaryPane ?? host
}

/**
 * Integrates Carbon's GDSF-Landlord `ActiveEngineBudget` (`maxMemoryMB = 180`)
 * with React 19 `<Activity mode="visible|hidden">` to keep recently visited
 * heavy-engine node stages warm in memory across tab switches without immediate
 * hibernation, while preserving scroll snapshots and protecting all currently
 * visible primary/split/sidePeek slots.
 */
export function EngineKeepAliveHost({
  children,
  renderCachedStage,
}: EngineKeepAliveHostProps) {
  const pathname = usePathname() || '/'
  const tabs = useWorkspaceTabsStore((s) => s.tabs)
  const splitHref = useWorkspaceTabsStore((s) => s.splitHref)
  const sidePeekOpen = useSidePeekStore((s) => s.isOpen)
  const sidePeekTarget = useSidePeekStore((s) => s.target)

  const hostRef = useRef<HTMLDivElement | null>(null)
  const budgetRef = useRef<ActiveEngineBudget | null>(null)
  if (!budgetRef.current) {
    budgetRef.current = new ActiveEngineBudget({
      maxMemoryMB: DEFAULT_ENGINE_MEMORY_BUDGET_MB,
    })
  }

  const liveScrollRef = useRef<Map<string, number>>(new Map())
  const trackedKeysRef = useRef<Set<string>>(new Set())
  const prevTabKeyRef = useRef<string | null>(null)
  const isInitialTabRef = useRef(true)

  const [warmSlots, setWarmSlots] = useState<WarmEngineSlot[]>([])
  const [metrics, setMetrics] = useState({
    activeEngines: 0,
    memoryMB: 0,
  })

  const parsedCurrent = useMemo(() => parseWorkspaceRoute(pathname), [pathname])
  const currentTabKey = parsedCurrent?.tabId ?? `tab:${pathname}`

  const currentTab = useMemo(
    () => tabs.find((tab) => tab.id === currentTabKey) ?? null,
    [currentTabKey, tabs],
  )
  const currentEngineKind = useMemo(() => mapTabToEngineKind(currentTab), [currentTab])

  // Keep visible slots (primary + split + sidePeek) protected with H_i = +Infinity
  useEffect(() => {
    const budget = budgetRef.current
    if (!budget) return

    const visible: string[] = [currentTabKey]
    if (splitHref) {
      const splitParsed = parseWorkspaceRoute(splitHref)
      if (splitParsed?.tabId) visible.push(splitParsed.tabId)
    }
    if (sidePeekOpen && sidePeekTarget) {
      const peekPath =
        sidePeekTarget.kind === 'node'
          ? `/s/${encodeURIComponent(sidePeekTarget.spaceId)}/${encodeURIComponent(sidePeekTarget.nodeId)}`
          : sidePeekTarget.path
      const peekParsed = parseWorkspaceRoute(peekPath)
      if (peekParsed?.tabId) visible.push(peekParsed.tabId)
    }
    budget.setVisibleSlots(visible)
  }, [currentTabKey, sidePeekOpen, sidePeekTarget, splitHref])

  // Trigger a GPU-only stage entrance animation on route switches without remounting children
  useEffect(() => {
    if (isInitialTabRef.current) {
      isInitialTabRef.current = false
      return
    }
    const host = hostRef.current
    if (!host) return

    const reducedMotion =
      document.documentElement.dataset.reducedMotion === 'true' ||
      (document.documentElement.dataset.reducedMotion !== 'false' &&
        window.matchMedia?.('(prefers-reduced-motion: reduce)').matches)
    if (reducedMotion) return

    host.classList.remove('kanri-page-enter')
    host.removeAttribute('data-stage-transition')

    let cleanupTimer = 0
    const clearTransition = () => {
      host.classList.remove('kanri-page-enter')
      host.removeAttribute('data-stage-transition')
      if (cleanupTimer) {
        window.clearTimeout(cleanupTimer)
        cleanupTimer = 0
      }
    }

    const onAnimationEnd = (event: AnimationEvent) => {
      if (event.target === host) {
        clearTransition()
      }
    }

    const rafId = window.requestAnimationFrame(() => {
      host.setAttribute('data-stage-transition', 'enter')
      host.classList.add('kanri-page-enter')
      host.addEventListener('animationend', onAnimationEnd)
      cleanupTimer = window.setTimeout(clearTransition, 240)
    })

    return () => {
      window.cancelAnimationFrame(rafId)
      host.removeEventListener('animationend', onAnimationEnd)
      clearTransition()
    }
  }, [currentTabKey])

  // Passively track scroll position for the active tab key
  useEffect(() => {
    const host = hostRef.current
    if (!host) return
    const scrollEl = findPrimaryScrollElement(host)
    if (!scrollEl) return

    const onScroll = () => {
      liveScrollRef.current.set(currentTabKey, scrollEl.scrollTop)
    }

    scrollEl.addEventListener('scroll', onScroll, { passive: true })
    return () => {
      scrollEl.removeEventListener('scroll', onScroll)
    }
  }, [currentTabKey])

  // Register or touch active tab in GDSF-Landlord budget (never immediately hibernate prevKey!)
  useEffect(() => {
    const budget = budgetRef.current
    if (!budget) return

    const prevKey = prevTabKeyRef.current
    if (prevKey && prevKey !== currentTabKey) {
      const host = hostRef.current
      const scrollEl = findPrimaryScrollElement(host)
      if (scrollEl) {
        liveScrollRef.current.set(prevKey, scrollEl.scrollTop)
      }
    }

    prevTabKeyRef.current = currentTabKey
    trackedKeysRef.current.add(currentTabKey)

    const existingSnapshot = budget.getSnapshot(currentTabKey)
    const savedScroll = existingSnapshot?.scrollTop ?? liveScrollRef.current.get(currentTabKey) ?? 0

    if (budget.has(currentTabKey)) {
      budget.touch(currentTabKey)
    } else {
      budget.mount({
        tabId: currentTabKey,
        slot: 'primary',
        engineKind: currentEngineKind,
        captureSnapshot: () => ({
          scrollTop: liveScrollRef.current.get(currentTabKey) ?? 0,
        }),
        destroy: () => {
          trackedKeysRef.current.delete(currentTabKey)
          setWarmSlots((prev) => prev.filter((slot) => slot.tabId !== currentTabKey))
        },
      })
    }

    if (parsedCurrent?.kind === 'node') {
      setWarmSlots((prev) => {
        const activeIds = new Set(budget.activeTabIds())
        const kept = prev.filter((slot) => activeIds.has(slot.tabId))
        if (kept.some((slot) => slot.tabId === currentTabKey)) {
          return kept
        }
        return [
          ...kept,
          {
            tabId: currentTabKey,
            pathname,
            spaceId: parsedCurrent.spaceId,
            nodeId: parsedCurrent.nodeId,
            engineKind: currentEngineKind,
          },
        ]
      })
    } else {
      const activeIds = new Set(budget.activeTabIds())
      setWarmSlots((prev) => prev.filter((slot) => activeIds.has(slot.tabId)))
    }

    setMetrics({
      activeEngines: budget.activeCount(),
      memoryMB: budget.totalMemoryMB(),
    })

    // Restore saved scroll position snapshot across up to 3 animation frames
    if (savedScroll > 0) {
      let cancelled = false
      let rafId = 0
      let attempts = 0

      const tryRestore = () => {
        if (cancelled) return
        attempts += 1
        const scrollEl = findPrimaryScrollElement(hostRef.current)
        if (scrollEl) {
          scrollEl.scrollTop = savedScroll
          if (Math.abs(scrollEl.scrollTop - savedScroll) <= 2 || attempts >= 3) {
            return
          }
        }
        if (attempts < 3) {
          rafId = window.requestAnimationFrame(tryRestore)
        }
      }

      rafId = window.requestAnimationFrame(tryRestore)
      return () => {
        cancelled = true
        if (rafId) window.cancelAnimationFrame(rafId)
      }
    }
  }, [currentEngineKind, currentTabKey, parsedCurrent?.kind, parsedCurrent?.nodeId, parsedCurrent?.spaceId, pathname])

  // Hibernate & purge explicitly closed tabs immediately so memory never leaks
  useEffect(() => {
    const budget = budgetRef.current
    if (!budget) return
    const openTabIds = new Set(tabs.map((tab) => tab.id))

    for (const key of Array.from(trackedKeysRef.current)) {
      if (key !== currentTabKey && !openTabIds.has(key)) {
        budget.hibernate(key)
        liveScrollRef.current.delete(key)
        trackedKeysRef.current.delete(key)
      }
    }
    const activeIds = new Set(budget.activeTabIds())
    setWarmSlots((prev) => prev.filter((slot) => activeIds.has(slot.tabId)))
    setMetrics({
      activeEngines: budget.activeCount(),
      memoryMB: budget.totalMemoryMB(),
    })
  }, [currentTabKey, tabs])

  // Full disposal on unmount
  useEffect(() => {
    const budget = budgetRef.current
    const scrollMap = liveScrollRef.current
    const trackedKeys = trackedKeysRef.current
    return () => {
      budget?.disposeAll()
      scrollMap.clear()
      trackedKeys.clear()
    }
  }, [])

  const useCachedRenderer =
    typeof renderCachedStage === 'function' && parsedCurrent?.kind === 'node'

  return (
    <div
      ref={hostRef}
      data-testid="engine-keep-alive-host"
      data-active-engines={metrics.activeEngines}
      data-engine-memory-mb={metrics.memoryMB}
      data-engine-budget-mb={DEFAULT_ENGINE_MEMORY_BUDGET_MB}
      data-engine-cap={ACTIVE_ENGINE_CAP}
      className="min-h-full min-w-0"
    >
      {typeof renderCachedStage === 'function'
        ? warmSlots.map((slot) => (
            <KeepAliveBoundary
              key={slot.tabId}
              mode={useCachedRenderer && slot.tabId === currentTabKey ? 'visible' : 'hidden'}
            >
              {renderCachedStage(slot)}
            </KeepAliveBoundary>
          ))
        : null}

      {!useCachedRenderer ? (
        <KeepAliveBoundary mode="visible">{children}</KeepAliveBoundary>
      ) : null}
    </div>
  )
}
