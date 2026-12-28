'use client'

import { create } from 'zustand'
import { arrayMove } from '@dnd-kit/sortable'
import type { TFunction } from 'i18next'
import {
  normalizeWorkspacePath,
  parseWorkspaceRoute,
  resolveTabDisplayTitle,
  type SystemRouteId,
  type WorkspaceTabKind,
} from './routeMeta'

export const HOME_TAB_ID = 'tab:/'
export const MAX_UNPINNED_TABS = 12
export const MAX_NAV_STACK = 50

const STORAGE_TABS_KEY_PREFIX = 'kanri-workspace-tabs-v3:'
const STORAGE_SPLIT_KEY_PREFIX = 'kanri-workspace-split-v3:'

let lastVisitClock = 0

function nextVisitTimestamp(): number {
  const now = Date.now()
  lastVisitClock = now > lastVisitClock ? now : lastVisitClock + 1
  return lastVisitClock
}

function getTabsStorageKey(accountId: string | null): string | null {
  const clean = accountId?.trim()
  return clean ? `${STORAGE_TABS_KEY_PREFIX}${clean}` : null
}

function getSplitStorageKey(accountId: string | null): string | null {
  const clean = accountId?.trim()
  return clean ? `${STORAGE_SPLIT_KEY_PREFIX}${clean}` : null
}

export type SplitPaneFocus = 'left' | 'right'

export interface WorkspaceTab {
  id: string
  href: string
  canonicalPath: string
  kind: WorkspaceTabKind
  systemRouteId?: SystemRouteId
  title: string
  pinned: boolean
  spaceId?: string
  spaceName?: string
  nodeId?: string
  nodeName?: string
  nodeKind?: string
  mimeType?: string
  lastVisitedAt: number
}

export interface VisitRouteMeta {
  title?: string
  spaceName?: string
  nodeName?: string
  nodeKind?: string
  mimeType?: string
}

export interface SplitMeta {
  title?: string
  spaceId?: string
  spaceName?: string
  nodeId?: string
  nodeName?: string
  nodeKind?: string
  mimeType?: string
}

function createHomeTab(title = ''): WorkspaceTab {
  return {
    id: HOME_TAB_ID,
    href: '/',
    canonicalPath: '/',
    kind: 'system',
    systemRouteId: 'home',
    title,
    pinned: true,
    lastVisitedAt: 0,
  }
}

/**
 * Guarantees deterministic invariants:
 * 1. Exactly one permanent pinned Home tab (`tab:/`) always sits at index 0.
 * 2. All other pinned tabs sit immediately after Home; unpinned tabs follow.
 * 3. No duplicate `id` or `canonicalPath` entries ever exist.
 * 4. Caps unpinned tabs to `MAX_UNPINNED_TABS`, evicting oldest unpinned inactive tabs first.
 */
function normalizeTabs(rawTabs: WorkspaceTab[], activeTabId?: string): WorkspaceTab[] {
  const seenIds = new Set<string>()
  const seenPaths = new Set<string>()

  let homeTab: WorkspaceTab | null = null
  const pinnedOthers: WorkspaceTab[] = []
  const unpinned: WorkspaceTab[] = []

  for (const raw of rawTabs) {
    if (!raw || typeof raw.href !== 'string') continue
    const parsed = parseWorkspaceRoute(raw.canonicalPath || raw.href)
    if (!parsed) continue

    if (parsed.tabId === HOME_TAB_ID) {
      if (!homeTab) {
        homeTab = {
          ...createHomeTab(raw.title || ''),
          lastVisitedAt: Number.isFinite(raw.lastVisitedAt) ? raw.lastVisitedAt : 0,
        }
      }
      continue
    }

    if (seenIds.has(parsed.tabId) || seenPaths.has(parsed.canonicalPath)) continue
    seenIds.add(parsed.tabId)
    seenPaths.add(parsed.canonicalPath)

    const normalized: WorkspaceTab = {
      id: parsed.tabId,
      href: parsed.canonicalPath,
      canonicalPath: parsed.canonicalPath,
      kind: parsed.kind,
      systemRouteId: parsed.systemRouteId,
      title: typeof raw.title === 'string' ? raw.title : '',
      pinned: Boolean(raw.pinned),
      spaceId: parsed.spaceId ?? raw.spaceId,
      spaceName: raw.spaceName,
      nodeId: parsed.nodeId ?? raw.nodeId,
      nodeName: raw.nodeName,
      nodeKind: raw.nodeKind,
      mimeType: raw.mimeType,
      lastVisitedAt: Number.isFinite(raw.lastVisitedAt) ? raw.lastVisitedAt : 0,
    }

    if (normalized.pinned) {
      pinnedOthers.push(normalized)
    } else {
      unpinned.push(normalized)
    }
  }

  const head = [homeTab ?? createHomeTab(), ...pinnedOthers]

  if (unpinned.length > MAX_UNPINNED_TABS) {
    // Evict least-recently-visited unpinned tabs (never evict active tab)
    const ranked = [...unpinned].sort((a, b) => {
      if (a.id === activeTabId) return 1
      if (b.id === activeTabId) return -1
      return a.lastVisitedAt - b.lastVisitedAt
    })
    const toDrop = new Set(ranked.slice(0, unpinned.length - MAX_UNPINNED_TABS).map((t) => t.id))
    return [...head, ...unpinned.filter((t) => !toDrop.has(t.id))]
  }

  return [...head, ...unpinned]
}

function persistTabs(tabs: WorkspaceTab[], accountId: string | null): void {
  if (typeof window === 'undefined') return
  const key = getTabsStorageKey(accountId)
  if (!key) return
  try {
    window.localStorage.setItem(key, JSON.stringify(tabs))
  } catch {
    // ignore storage quota errors
  }
}

interface PersistedSplitState {
  splitHref: string | null
  splitTitle: string | null
  splitSpaceId?: string
  splitSpaceName?: string
  splitNodeId?: string
  splitNodeName?: string
  splitNodeKind?: string
  splitMimeType?: string
  splitRatio: number
}

function emptySplitState(): PersistedSplitState {
  return {
    splitHref: null,
    splitTitle: null,
    splitSpaceId: undefined,
    splitSpaceName: undefined,
    splitNodeId: undefined,
    splitNodeName: undefined,
    splitNodeKind: undefined,
    splitMimeType: undefined,
    splitRatio: 50,
  }
}

function persistSplit(state: PersistedSplitState, accountId: string | null): void {
  if (typeof window === 'undefined') return
  const key = getSplitStorageKey(accountId)
  if (!key) return
  try {
    window.localStorage.setItem(key, JSON.stringify(state))
  } catch {
    // ignore storage errors
  }
}

function readPersistedSplit(accountId: string | null): PersistedSplitState {
  if (typeof window === 'undefined') return emptySplitState()
  const key = getSplitStorageKey(accountId)
  if (!key) return emptySplitState()
  try {
    const rawSplitJson = window.localStorage.getItem(key)
    if (!rawSplitJson) return emptySplitState()
    const parsedSplit = JSON.parse(rawSplitJson) as Partial<PersistedSplitState>
    const validHref =
      typeof parsedSplit.splitHref === 'string' && parseWorkspaceRoute(parsedSplit.splitHref)
        ? normalizeWorkspacePath(parsedSplit.splitHref)
        : null
    const ratio =
      typeof parsedSplit.splitRatio === 'number' &&
      Number.isFinite(parsedSplit.splitRatio) &&
      parsedSplit.splitRatio >= 25 &&
      parsedSplit.splitRatio <= 75
        ? parsedSplit.splitRatio
        : 50
    return {
      splitHref: validHref,
      splitTitle: validHref && typeof parsedSplit.splitTitle === 'string' ? parsedSplit.splitTitle : null,
      splitSpaceId: validHref ? parsedSplit.splitSpaceId : undefined,
      splitSpaceName: validHref ? parsedSplit.splitSpaceName : undefined,
      splitNodeId: validHref ? parsedSplit.splitNodeId : undefined,
      splitNodeName: validHref ? parsedSplit.splitNodeName : undefined,
      splitNodeKind: validHref ? parsedSplit.splitNodeKind : undefined,
      splitMimeType: validHref ? parsedSplit.splitMimeType : undefined,
      splitRatio: ratio,
    }
  } catch {
    return emptySplitState()
  }
}

function readPersistedTabs(accountId: string | null): WorkspaceTab[] | null {
  if (typeof window === 'undefined') return null
  const key = getTabsStorageKey(accountId)
  if (!key) return null
  try {
    const rawTabsJson = window.localStorage.getItem(key)
    if (!rawTabsJson) return null
    const parsed = JSON.parse(rawTabsJson) as unknown
    if (!Array.isArray(parsed)) return null
    return parsed as WorkspaceTab[]
  } catch {
    return null
  }
}

export interface WorkspaceTabsState {
  // Deterministic initial state for SSR (hydrated via hydrateFromStorage inside useEffect)
  activeAccountId: string | null
  tabs: WorkspaceTab[]
  activeTabId: string
  hydrated: boolean

  // Bounded navigation history stack for topbar Back / Forward controls
  navStack: string[]
  navIndex: number
  navigatingHistory: boolean

  // Side-by-side split view state
  splitHref: string | null
  splitTitle: string | null
  splitSpaceId?: string
  splitSpaceName?: string
  splitNodeId?: string
  splitNodeName?: string
  splitNodeKind?: string
  splitMimeType?: string
  splitRatio: number
  splitFocusPane: SplitPaneFocus

  // Account & lifecycle actions
  setActiveAccount: (accountId: string | null) => void
  hydrateFromStorage: () => void
  visitRoute: (href: string, meta?: VisitRouteMeta) => WorkspaceTab | null
  setActiveTab: (tabId: string) => void

  // Navigation history stack actions
  recordNavigation: (href: string) => void
  goBack: () => string | null
  goForward: () => string | null
  canGoBack: () => boolean
  canGoForward: () => boolean

  // Dynamic localization & live title synchronization
  syncLocalizedSystemTitles: (t: TFunction) => void
  updateTabMeta: (tabId: string, patch: Partial<WorkspaceTab>) => void
  renameNodeTab: (
    spaceId: string,
    nodeId: string,
    newName: string,
    extra?: { nodeKind?: string; mimeType?: string },
  ) => void
  renameSpaceTab: (spaceId: string, newName: string) => void

  // Tab management actions (return next href to navigate when active tab closes)
  closeTab: (tabId: string) => string | null
  closeNodeTabs: (spaceId: string, nodeIds: readonly string[]) => string | null
  closeOtherTabs: (tabId: string) => string | null
  closeTabsToRight: (tabId: string) => string | null
  closeAllUnpinnedTabs: () => string | null
  togglePinTab: (tabId: string) => void
  reorderTabs: (activeId: string, overId: string) => void

  // Split-screen actions
  openInSplit: (href: string, meta?: SplitMeta) => void
  closeSplit: () => void
  swapSplitPanes: (currentPrimaryHref: string) => {
    nextPrimaryHref: string | null
    nextSplitHref: string | null
  }
  setSplitRatio: (ratio: number) => void
  resetSplitRatio: () => void
  setSplitFocusPane: (pane: SplitPaneFocus) => void

  // Cleanup
  resetTabs: () => void
}

export const useWorkspaceTabsStore = create<WorkspaceTabsState>((set, get) => ({
  activeAccountId: null,
  tabs: [createHomeTab('')],
  activeTabId: HOME_TAB_ID,
  hydrated: false,

  navStack: [],
  navIndex: -1,
  navigatingHistory: false,

  splitHref: null,
  splitTitle: null,
  splitSpaceId: undefined,
  splitSpaceName: undefined,
  splitNodeId: undefined,
  splitNodeName: undefined,
  splitNodeKind: undefined,
  splitMimeType: undefined,
  splitRatio: 50,
  splitFocusPane: 'left',

  setActiveAccount: (accountId) => {
    const nextAccountId = accountId?.trim() || null
    const state = get()

    if (nextAccountId === state.activeAccountId) {
      if (nextAccountId !== null && !state.hydrated) {
        get().hydrateFromStorage()
      }
      return
    }

    if (nextAccountId === null) {
      set({
        activeAccountId: null,
        tabs: [createHomeTab('')],
        activeTabId: HOME_TAB_ID,
        hydrated: false,
        navStack: [],
        navIndex: -1,
        navigatingHistory: false,
        ...emptySplitState(),
        splitFocusPane: 'left',
      })
      return
    }

    const persistedTabs = readPersistedTabs(nextAccountId)
    const restoredTabs = persistedTabs ? normalizeTabs(persistedTabs, HOME_TAB_ID) : [createHomeTab('')]
    const splitPatch = readPersistedSplit(nextAccountId)

    set({
      activeAccountId: nextAccountId,
      tabs: restoredTabs,
      activeTabId: HOME_TAB_ID,
      hydrated: typeof window !== 'undefined',
      navStack: [],
      navIndex: -1,
      navigatingHistory: false,
      ...splitPatch,
      splitFocusPane: 'left',
    })
  },

  hydrateFromStorage: () => {
    if (typeof window === 'undefined' || get().hydrated) return
    const accountId = get().activeAccountId
    if (!accountId) {
      set({ hydrated: true })
      return
    }
    try {
      let restoredTabs = get().tabs
      const persisted = readPersistedTabs(accountId)
      if (persisted) {
        // Preserve persisted order while overlaying fresher in-memory metadata from initial route visit
        const currentById = new Map(get().tabs.map((tab) => [tab.id, tab]))
        const mergedPersisted = persisted.map((item) => {
          const fresh = item?.id ? currentById.get(item.id) : undefined
          if (!fresh) return item
          return {
            ...item,
            title: fresh.title || item.title,
            spaceName: fresh.spaceName ?? item.spaceName,
            nodeName: fresh.nodeName ?? item.nodeName,
            nodeKind: fresh.nodeKind ?? item.nodeKind,
            mimeType: fresh.mimeType ?? item.mimeType,
            lastVisitedAt: Math.max(item.lastVisitedAt || 0, fresh.lastVisitedAt || 0),
          }
        })
        restoredTabs = normalizeTabs(
          [...mergedPersisted, ...get().tabs],
          get().activeTabId,
        )
      }

      const splitPatch = readPersistedSplit(accountId)
      const activeStillExists = restoredTabs.some((t) => t.id === get().activeTabId)
      set({
        tabs: restoredTabs,
        activeTabId: activeStillExists ? get().activeTabId : HOME_TAB_ID,
        hydrated: true,
        ...splitPatch,
      })
    } catch {
      set({ hydrated: true })
    }
  },

  recordNavigation: (rawHref) => {
    const trimmed = (rawHref || '').trim()
    if (!trimmed) return
    const normalized = normalizeWorkspacePath(trimmed)
    const state = get()

    if (state.navigatingHistory) {
      set({ navigatingHistory: false })
      return
    }

    if (state.navIndex >= 0 && state.navStack[state.navIndex] === normalized) {
      return
    }

    const base = state.navIndex >= 0 ? state.navStack.slice(0, state.navIndex + 1) : []
    let nextStack = [...base, normalized]
    if (nextStack.length > MAX_NAV_STACK) {
      nextStack = nextStack.slice(nextStack.length - MAX_NAV_STACK)
    }

    set({
      navStack: nextStack,
      navIndex: nextStack.length - 1,
      navigatingHistory: false,
    })
  },

  goBack: () => {
    const { navStack, navIndex } = get()
    if (navIndex <= 0) return null
    const nextIndex = navIndex - 1
    const target = navStack[nextIndex] ?? null
    if (!target) return null
    set({ navIndex: nextIndex, navigatingHistory: true })
    return target
  },

  goForward: () => {
    const { navStack, navIndex } = get()
    if (navIndex < 0 || navIndex >= navStack.length - 1) return null
    const nextIndex = navIndex + 1
    const target = navStack[nextIndex] ?? null
    if (!target) return null
    set({ navIndex: nextIndex, navigatingHistory: true })
    return target
  },

  canGoBack: () => get().navIndex > 0,

  canGoForward: () => {
    const { navStack, navIndex } = get()
    return navIndex >= 0 && navIndex < navStack.length - 1
  },

  visitRoute: (rawHref, meta) => {
    const parsed = parseWorkspaceRoute(rawHref)
    if (!parsed) return null

    const now = nextVisitTimestamp()
    const state = get()
    const existingIndex = state.tabs.findIndex(
      (t) => t.id === parsed.tabId || t.canonicalPath === parsed.canonicalPath,
    )

    let nextTabs: WorkspaceTab[]
    let resultingTab: WorkspaceTab

    if (existingIndex >= 0) {
      const prev = state.tabs[existingIndex]!
      resultingTab = {
        ...prev,
        href: parsed.canonicalPath,
        canonicalPath: parsed.canonicalPath,
        title: meta?.title || prev.title,
        spaceName: meta?.spaceName ?? prev.spaceName,
        nodeName: meta?.nodeName ?? prev.nodeName,
        nodeKind: meta?.nodeKind ?? prev.nodeKind,
        mimeType: meta?.mimeType ?? prev.mimeType,
        lastVisitedAt: now,
      }
      nextTabs = [...state.tabs]
      nextTabs[existingIndex] = resultingTab
      nextTabs = normalizeTabs(nextTabs, resultingTab.id)
    } else {
      resultingTab = {
        id: parsed.tabId,
        href: parsed.canonicalPath,
        canonicalPath: parsed.canonicalPath,
        kind: parsed.kind,
        systemRouteId: parsed.systemRouteId,
        title: meta?.title || '',
        pinned: parsed.tabId === HOME_TAB_ID,
        spaceId: parsed.spaceId,
        spaceName: meta?.spaceName,
        nodeId: parsed.nodeId,
        nodeName: meta?.nodeName,
        nodeKind: meta?.nodeKind,
        mimeType: meta?.mimeType,
        lastVisitedAt: now,
      }
      nextTabs = normalizeTabs([...state.tabs, resultingTab], resultingTab.id)
    }

    set({ tabs: nextTabs, activeTabId: resultingTab.id })
    if (state.hydrated) {
      persistTabs(nextTabs, state.activeAccountId)
    }
    return resultingTab
  },

  setActiveTab: (tabId) => {
    const exists = get().tabs.some((t) => t.id === tabId)
    if (!exists) return
    set({ activeTabId: tabId })
  },

  syncLocalizedSystemTitles: (t) => {
    const state = get()
    let changed = false
    const nextTabs = state.tabs.map((tab) => {
      if (tab.kind === 'system' || tab.kind === 'space-settings' || tab.kind === 'space-trash') {
        const localized = resolveTabDisplayTitle(tab, t)
        if (localized !== tab.title) {
          changed = true
          return { ...tab, title: localized }
        }
      }
      return tab
    })

    let nextSplitTitle = state.splitTitle
    if (state.splitHref) {
      const parsedSplit = parseWorkspaceRoute(state.splitHref)
      if (
        parsedSplit &&
        (parsedSplit.kind === 'system' ||
          parsedSplit.kind === 'space-settings' ||
          parsedSplit.kind === 'space-trash')
      ) {
        const localizedSplit = resolveTabDisplayTitle(
          {
            kind: parsedSplit.kind,
            systemRouteId: parsedSplit.systemRouteId,
            spaceName: state.splitSpaceName,
          },
          t,
        )
        if (localizedSplit !== state.splitTitle) {
          nextSplitTitle = localizedSplit
          changed = true
        }
      }
    }

    if (changed) {
      set({ tabs: nextTabs, splitTitle: nextSplitTitle })
      if (state.hydrated) {
        persistTabs(nextTabs, state.activeAccountId)
      }
    }
  },

  updateTabMeta: (tabId, patch) => {
    const state = get()
    let changed = false
    const nextTabs = state.tabs.map((tab) => {
      if (tab.id !== tabId) return tab
      changed = true
      return {
        ...tab,
        ...patch,
        // Never allow unpinning Home tab
        pinned: tab.id === HOME_TAB_ID ? true : (patch.pinned ?? tab.pinned),
      }
    })
    if (!changed) return
    set({ tabs: nextTabs })
    if (state.hydrated) {
      persistTabs(nextTabs, state.activeAccountId)
    }
  },

  renameNodeTab: (spaceId, nodeId, newName, extra) => {
    const cleanName = newName.trim()
    if (!cleanName) return
    const targetId = `tab:node:${spaceId}:${nodeId}`
    const state = get()
    let changed = false

    const nextTabs = state.tabs.map((tab) => {
      if (tab.id !== targetId) return tab
      if (
        tab.nodeName === cleanName &&
        tab.title === cleanName &&
        (extra?.nodeKind === undefined || tab.nodeKind === extra.nodeKind) &&
        (extra?.mimeType === undefined || tab.mimeType === extra.mimeType)
      ) {
        return tab
      }
      changed = true
      return {
        ...tab,
        title: cleanName,
        nodeName: cleanName,
        nodeKind: extra?.nodeKind ?? tab.nodeKind,
        mimeType: extra?.mimeType ?? tab.mimeType,
      }
    })

    let splitChanged = false
    let splitUpdate: Partial<WorkspaceTabsState> = {}
    if (state.splitSpaceId === spaceId && state.splitNodeId === nodeId) {
      if (
        state.splitNodeName !== cleanName ||
        state.splitTitle !== cleanName ||
        (extra?.nodeKind !== undefined && state.splitNodeKind !== extra.nodeKind) ||
        (extra?.mimeType !== undefined && state.splitMimeType !== extra.mimeType)
      ) {
        splitChanged = true
        splitUpdate = {
          splitTitle: cleanName,
          splitNodeName: cleanName,
          splitNodeKind: extra?.nodeKind ?? state.splitNodeKind,
          splitMimeType: extra?.mimeType ?? state.splitMimeType,
        }
      }
    }

    if (!changed && !splitChanged) return
    set({
      ...(changed ? { tabs: nextTabs } : {}),
      ...splitUpdate,
    })
    if (state.hydrated) {
      if (changed) persistTabs(nextTabs, state.activeAccountId)
      if (splitChanged) {
        const s = get()
        persistSplit(
          {
            splitHref: s.splitHref,
            splitTitle: s.splitTitle,
            splitSpaceId: s.splitSpaceId,
            splitSpaceName: s.splitSpaceName,
            splitNodeId: s.splitNodeId,
            splitNodeName: s.splitNodeName,
            splitNodeKind: s.splitNodeKind,
            splitMimeType: s.splitMimeType,
            splitRatio: s.splitRatio,
          },
          s.activeAccountId,
        )
      }
    }
  },

  renameSpaceTab: (spaceId, newName) => {
    const cleanName = newName.trim()
    if (!cleanName) return
    const state = get()
    let changed = false

    const nextTabs = state.tabs.map((tab) => {
      if (tab.spaceId !== spaceId) return tab
      if (tab.spaceName === cleanName && (tab.kind !== 'space' || tab.title === cleanName)) {
        return tab
      }
      changed = true
      return {
        ...tab,
        spaceName: cleanName,
        title: tab.kind === 'space' ? cleanName : tab.title,
      }
    })

    let splitChanged = false
    let splitUpdate: Partial<WorkspaceTabsState> = {}
    if (state.splitSpaceId === spaceId && state.splitSpaceName !== cleanName) {
      splitChanged = true
      const parsedSplit = state.splitHref ? parseWorkspaceRoute(state.splitHref) : null
      splitUpdate = {
        splitSpaceName: cleanName,
        ...(parsedSplit?.kind === 'space' ? { splitTitle: cleanName } : {}),
      }
    }

    if (!changed && !splitChanged) return
    set({
      ...(changed ? { tabs: nextTabs } : {}),
      ...splitUpdate,
    })
    if (state.hydrated) {
      if (changed) persistTabs(nextTabs, state.activeAccountId)
      if (splitChanged) {
        const s = get()
        persistSplit(
          {
            splitHref: s.splitHref,
            splitTitle: s.splitTitle,
            splitSpaceId: s.splitSpaceId,
            splitSpaceName: s.splitSpaceName,
            splitNodeId: s.splitNodeId,
            splitNodeName: s.splitNodeName,
            splitNodeKind: s.splitNodeKind,
            splitMimeType: s.splitMimeType,
            splitRatio: s.splitRatio,
          },
          s.activeAccountId,
        )
      }
    }
  },

  closeNodeTabs: (spaceId, nodeIds) => {
    if (!spaceId || nodeIds.length === 0) return null
    const idSet = new Set(nodeIds.filter(Boolean))
    if (idSet.size === 0) return null

    const state = get()
    const removedIndices: number[] = []
    const nextTabs = state.tabs.filter((tab, idx) => {
      if (tab.kind === 'node' && tab.spaceId === spaceId && tab.nodeId && idSet.has(tab.nodeId)) {
        removedIndices.push(idx)
        return false
      }
      return true
    })

    const splitMatches = Boolean(
      state.splitSpaceId === spaceId && state.splitNodeId && idSet.has(state.splitNodeId),
    )

    if (removedIndices.length === 0 && !splitMatches) return null

    let nextHref: string | null = null
    let nextActiveId = state.activeTabId
    const activeStillExists = nextTabs.some((t) => t.id === state.activeTabId)
    if (!activeStillExists) {
      const firstRemovedIdx = removedIndices[0] ?? nextTabs.length
      const fallback = nextTabs[Math.min(firstRemovedIdx, nextTabs.length - 1)] ?? nextTabs[0]
      if (fallback) {
        nextActiveId = fallback.id
        nextHref = fallback.href
      } else {
        nextActiveId = HOME_TAB_ID
        nextHref = '/'
      }
    }

    const splitClearPatch: Partial<WorkspaceTabsState> = splitMatches
      ? {
          splitHref: null,
          splitTitle: null,
          splitSpaceId: undefined,
          splitSpaceName: undefined,
          splitNodeId: undefined,
          splitNodeName: undefined,
          splitNodeKind: undefined,
          splitMimeType: undefined,
          splitFocusPane: 'left',
        }
      : {}

    set({
      ...(removedIndices.length > 0 ? { tabs: nextTabs, activeTabId: nextActiveId } : {}),
      ...splitClearPatch,
    })

    if (state.hydrated) {
      if (removedIndices.length > 0) persistTabs(nextTabs, state.activeAccountId)
      if (splitMatches) {
        persistSplit(
          {
            splitHref: null,
            splitTitle: null,
            splitSpaceId: undefined,
            splitSpaceName: undefined,
            splitNodeId: undefined,
            splitNodeName: undefined,
            splitNodeKind: undefined,
            splitMimeType: undefined,
            splitRatio: state.splitRatio,
          },
          state.activeAccountId,
        )
      }
    }

    return nextHref
  },

  closeTab: (tabId) => {
    const state = get()
    const idx = state.tabs.findIndex((t) => t.id === tabId)
    if (idx < 0) return null
    const target = state.tabs[idx]!
    // Never close the permanent Home tab or pinned tabs
    if (target.id === HOME_TAB_ID || target.pinned) return null

    const nextTabs = state.tabs.filter((t) => t.id !== tabId)
    let nextHref: string | null = null
    let nextActiveId = state.activeTabId

    if (state.activeTabId === tabId) {
      const fallback = nextTabs[Math.min(idx, nextTabs.length - 1)] ?? nextTabs[0]
      if (fallback) {
        nextActiveId = fallback.id
        nextHref = fallback.href
      }
    }

    set({ tabs: nextTabs, activeTabId: nextActiveId })
    if (state.hydrated) persistTabs(nextTabs, state.activeAccountId)
    return nextHref
  },

  closeOtherTabs: (tabId) => {
    const state = get()
    const target = state.tabs.find((t) => t.id === tabId)
    if (!target) return null

    const nextTabs = state.tabs.filter((t) => t.id === HOME_TAB_ID || t.pinned || t.id === tabId)
    const activeStillExists = nextTabs.some((t) => t.id === state.activeTabId)
    const nextActiveId = activeStillExists ? state.activeTabId : target.id
    const nextHref = activeStillExists ? null : target.href

    set({ tabs: nextTabs, activeTabId: nextActiveId })
    if (state.hydrated) persistTabs(nextTabs, state.activeAccountId)
    return nextHref
  },

  closeTabsToRight: (tabId) => {
    const state = get()
    const idx = state.tabs.findIndex((t) => t.id === tabId)
    if (idx < 0) return null

    const nextTabs = state.tabs.filter((t, i) => i <= idx || t.pinned || t.id === HOME_TAB_ID)
    const activeStillExists = nextTabs.some((t) => t.id === state.activeTabId)
    const fallback = state.tabs[idx] ?? nextTabs[nextTabs.length - 1]
    const nextActiveId = activeStillExists ? state.activeTabId : (fallback?.id ?? HOME_TAB_ID)
    const nextHref = activeStillExists ? null : (fallback?.href ?? '/')

    set({ tabs: nextTabs, activeTabId: nextActiveId })
    if (state.hydrated) persistTabs(nextTabs, state.activeAccountId)
    return nextHref
  },

  closeAllUnpinnedTabs: () => {
    const state = get()
    const nextTabs = state.tabs.filter((t) => t.id === HOME_TAB_ID || t.pinned)
    const activeStillExists = nextTabs.some((t) => t.id === state.activeTabId)
    const fallback = nextTabs[nextTabs.length - 1] ?? nextTabs[0]
    const nextActiveId = activeStillExists ? state.activeTabId : (fallback?.id ?? HOME_TAB_ID)
    const nextHref = activeStillExists ? null : (fallback?.href ?? '/')

    set({ tabs: nextTabs, activeTabId: nextActiveId })
    if (state.hydrated) persistTabs(nextTabs, state.activeAccountId)
    return nextHref
  },

  togglePinTab: (tabId) => {
    if (tabId === HOME_TAB_ID) return
    const state = get()
    const target = state.tabs.find((t) => t.id === tabId)
    if (!target) return

    const toggled: WorkspaceTab = { ...target, pinned: !target.pinned }
    const remaining = state.tabs.filter((t) => t.id !== tabId)
    const pinned = remaining.filter((t) => t.pinned)
    const unpinned = remaining.filter((t) => !t.pinned)

    // Newly pinned sits at end of pinned group; newly unpinned sits at start of unpinned group
    const nextTabs = [...pinned, toggled, ...unpinned]

    set({ tabs: nextTabs })
    if (state.hydrated) persistTabs(nextTabs, state.activeAccountId)
  },

  reorderTabs: (activeId, overId) => {
    if (activeId === overId || activeId === HOME_TAB_ID) return
    const state = get()
    const oldIndex = state.tabs.findIndex((t) => t.id === activeId)
    const newIndex = state.tabs.findIndex((t) => t.id === overId)
    if (oldIndex < 0 || newIndex < 0) return

    const activeTab = state.tabs[oldIndex]!
    const pinnedCount = state.tabs.filter((t) => t.pinned).length

    // Keep Home fixed at index 0 and keep pinned/unpinned groups cleanly partitioned
    const clampedNewIndex = activeTab.pinned
      ? Math.max(1, Math.min(pinnedCount - 1, newIndex))
      : Math.max(pinnedCount, Math.min(state.tabs.length - 1, newIndex))

    if (clampedNewIndex === oldIndex) return
    const nextTabs = arrayMove(state.tabs, oldIndex, clampedNewIndex)
    set({ tabs: nextTabs })
    if (state.hydrated) persistTabs(nextTabs, state.activeAccountId)
  },

  openInSplit: (rawHref, meta) => {
    const parsed = parseWorkspaceRoute(rawHref)
    if (!parsed) return
    const state = get()
    const existingTab = state.tabs.find(
      (t) => t.id === parsed.tabId || t.canonicalPath === parsed.canonicalPath,
    )

    const nextState: PersistedSplitState = {
      splitHref: parsed.canonicalPath,
      splitTitle: meta?.title || existingTab?.title || null,
      splitSpaceId: parsed.spaceId ?? meta?.spaceId ?? existingTab?.spaceId,
      splitSpaceName: meta?.spaceName ?? existingTab?.spaceName,
      splitNodeId: parsed.nodeId ?? meta?.nodeId ?? existingTab?.nodeId,
      splitNodeName: meta?.nodeName ?? existingTab?.nodeName,
      splitNodeKind: meta?.nodeKind ?? existingTab?.nodeKind,
      splitMimeType: meta?.mimeType ?? existingTab?.mimeType,
      splitRatio: state.splitRatio,
    }

    set({
      ...nextState,
      splitFocusPane: 'right',
    })
    if (state.hydrated) persistSplit(nextState, state.activeAccountId)
  },

  closeSplit: () => {
    const state = get()
    const nextState: PersistedSplitState = {
      splitHref: null,
      splitTitle: null,
      splitSpaceId: undefined,
      splitSpaceName: undefined,
      splitNodeId: undefined,
      splitNodeName: undefined,
      splitNodeKind: undefined,
      splitMimeType: undefined,
      splitRatio: state.splitRatio,
    }
    set({
      ...nextState,
      splitFocusPane: 'left',
    })
    if (state.hydrated) persistSplit(nextState, state.activeAccountId)
  },

  swapSplitPanes: (currentPrimaryHref) => {
    const state = get()
    if (!state.splitHref) {
      return { nextPrimaryHref: null, nextSplitHref: null }
    }
    const nextPrimaryHref = state.splitHref
    const parsedPrimary = parseWorkspaceRoute(currentPrimaryHref)
    const nextSplitHref = parsedPrimary?.canonicalPath ?? '/'
    const primaryTab = state.tabs.find((t) => t.canonicalPath === nextSplitHref)

    const nextState: PersistedSplitState = {
      splitHref: nextSplitHref,
      splitTitle: primaryTab?.title || null,
      splitSpaceId: parsedPrimary?.spaceId ?? primaryTab?.spaceId,
      splitSpaceName: primaryTab?.spaceName,
      splitNodeId: parsedPrimary?.nodeId ?? primaryTab?.nodeId,
      splitNodeName: primaryTab?.nodeName,
      splitNodeKind: primaryTab?.nodeKind,
      splitMimeType: primaryTab?.mimeType,
      splitRatio: state.splitRatio,
    }

    set({ ...nextState, splitFocusPane: 'left' })
    if (state.hydrated) persistSplit(nextState, state.activeAccountId)
    return { nextPrimaryHref, nextSplitHref }
  },

  setSplitRatio: (ratio) => {
    const clamped = Math.round(Math.max(25, Math.min(75, ratio)))
    const state = get()
    if (state.splitRatio === clamped) return
    set({ splitRatio: clamped })
    if (state.hydrated) {
      persistSplit(
        {
          splitHref: state.splitHref,
          splitTitle: state.splitTitle,
          splitSpaceId: state.splitSpaceId,
          splitSpaceName: state.splitSpaceName,
          splitNodeId: state.splitNodeId,
          splitNodeName: state.splitNodeName,
          splitNodeKind: state.splitNodeKind,
          splitMimeType: state.splitMimeType,
          splitRatio: clamped,
        },
        state.activeAccountId,
      )
    }
  },

  resetSplitRatio: () => {
    get().setSplitRatio(50)
  },

  setSplitFocusPane: (pane) => set({ splitFocusPane: pane }),

  resetTabs: () => {
    const accountId = get().activeAccountId
    const initial = [createHomeTab('')]
    set({
      tabs: initial,
      activeTabId: HOME_TAB_ID,
      navStack: [],
      navIndex: -1,
      navigatingHistory: false,
      ...emptySplitState(),
      splitFocusPane: 'left',
    })
    if (typeof window !== 'undefined') {
      const tabsKey = getTabsStorageKey(accountId)
      const splitKey = getSplitStorageKey(accountId)
      try {
        if (tabsKey) window.localStorage.removeItem(tabsKey)
        if (splitKey) window.localStorage.removeItem(splitKey)
      } catch {
        // ignore
      }
    }
  },
}))
