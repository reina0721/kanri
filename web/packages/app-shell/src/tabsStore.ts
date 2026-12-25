import { create } from 'zustand'
import { createWebStoragePort } from '@kanri/host-ports'

export type CloudSuiteKind =
  | 'doc'
  | 'form'
  | 'bitable'
  | 'sheet'
  | 'board'
  | 'mindnote'
  | 'drive'
  | 'other'

export interface WorkspaceTab {
  id: string
  spaceId?: string
  nodeId?: string
  title: string
  icon?: string
  suiteKind: CloudSuiteKind
  routePath: string
  pinned?: boolean
  dirty?: boolean
  scrollTop?: number
}

export interface SidePeekState {
  open: boolean
  title: string
  routePath: string
  spaceId?: string
  nodeId?: string
  suiteKind: CloudSuiteKind
}

interface PersistedShellSnapshot {
  tabs: WorkspaceTab[]
  primaryTabId: string | null
  splitTabId: string | null
  splitRatio: number
}

const SHELL_STORAGE_KEY = 'workspace:tabs:v1'
const storagePort = createWebStoragePort('kanri:web:')
const MAX_OPEN_TABS = 24
export const ACTIVE_ENGINE_CAP = 3

const CLOUD_SUFFIX_RE = /\.(kdoc|kform|kbase|ksheet|kboard|kmind|md|markdown|mdx)$/i

/** Strips technical extensions from cloud-native workspace titles so users never see raw suffixes. */
export function stripCloudSuffix(rawName: string): string {
  const trimmed = rawName.trim()
  if (!trimmed) return ''
  return trimmed.replace(CLOUD_SUFFIX_RE, '') || trimmed
}

/** Infers the cloud suite kind from filename extension or previewKind. */
export function inferSuiteKind(name: string, previewKind?: string): CloudSuiteKind {
  const pk = (previewKind ?? '').toLowerCase()
  if (pk === 'doc' || pk === 'markdown') return 'doc'
  if (pk === 'form') return 'form'
  if (pk === 'bitable') return 'bitable'
  if (pk === 'sheet') return 'sheet'
  if (pk === 'whiteboard' || pk === 'board') return 'board'
  if (pk === 'mindnote') return 'mindnote'
  const lower = name.toLowerCase()
  if (lower.endsWith('.kdoc') || lower.endsWith('.md') || lower.endsWith('.markdown')) return 'doc'
  if (lower.endsWith('.kform')) return 'form'
  if (lower.endsWith('.kbase')) return 'bitable'
  if (lower.endsWith('.ksheet')) return 'sheet'
  if (lower.endsWith('.kboard')) return 'board'
  if (lower.endsWith('.kmind')) return 'mindnote'
  return 'drive'
}

function loadInitialSnapshot(): PersistedShellSnapshot {
  const saved = storagePort.peekJSON?.<PersistedShellSnapshot>(SHELL_STORAGE_KEY) ?? null
  if (!saved || !Array.isArray(saved.tabs)) {
    return { tabs: [], primaryTabId: null, splitTabId: null, splitRatio: 0.5 }
  }
  return {
    tabs: saved.tabs.slice(0, MAX_OPEN_TABS),
    primaryTabId: saved.primaryTabId ?? saved.tabs[0]?.id ?? null,
    splitTabId: saved.splitTabId ?? null,
    splitRatio: typeof saved.splitRatio === 'number' ? Math.max(0.25, Math.min(0.75, saved.splitRatio)) : 0.5,
  }
}

function persistSnapshot(s: PersistedShellSnapshot) {
  void storagePort.setJSON(SHELL_STORAGE_KEY, s).catch(() => {
    // Ignore quota errors in private browsing mode
  })
}

export interface WorkspaceTabsState extends PersistedShellSnapshot {
  sidePeek: SidePeekState | null
  openTab: (tab: Omit<WorkspaceTab, 'id'> & { id?: string }, mode?: 'replace' | 'new-tab' | 'split') => WorkspaceTab
  activateTab: (id: string) => void
  closeTab: (id: string) => void
  closeOtherTabs: (id: string) => void
  closeTabsToRight: (id: string) => void
  togglePinTab: (id: string) => void
  reorderTab: (fromIndex: number, toIndex: number) => void
  updateTabMeta: (id: string, patch: Partial<Pick<WorkspaceTab, 'title' | 'icon' | 'dirty' | 'scrollTop'>>) => void
  setSplitTab: (id: string | null) => void
  swapSplitPanes: () => void
  setSplitRatio: (ratio: number) => void
  openSidePeek: (peek: Omit<SidePeekState, 'open'>) => void
  closeSidePeek: () => void
  pinSidePeekToSplit: () => void
  promoteSidePeekToTab: () => void
  getMountedTabIds: () => string[]
}

const initial = loadInitialSnapshot()

export const useWorkspaceTabsStore = create<WorkspaceTabsState>((set, get) => ({
  ...initial,
  sidePeek: null,

  openTab(input, mode = 'replace') {
    const id = input.id ?? (input.spaceId && input.nodeId ? `${input.spaceId}:${input.nodeId}` : input.routePath)
    const normalized: WorkspaceTab = {
      ...input,
      id,
      title: input.suiteKind === 'drive' ? input.title : stripCloudSuffix(input.title),
    }

    set((state) => {
      const existing = state.tabs.find((t) => t.id === id)
      let nextTabs = state.tabs
      let primaryTabId = state.primaryTabId
      let splitTabId = state.splitTabId

      if (existing) {
        nextTabs = state.tabs.map((t) => (t.id === id ? { ...t, ...normalized, pinned: t.pinned } : t))
        if (mode === 'split') {
          splitTabId = id === primaryTabId ? splitTabId : id
        } else {
          primaryTabId = id
        }
      } else if (mode === 'split') {
        nextTabs = [...state.tabs, normalized].slice(-MAX_OPEN_TABS)
        splitTabId = id
        if (!primaryTabId) primaryTabId = id
      } else if (mode === 'replace' && primaryTabId) {
        const currentPrimary = state.tabs.find((t) => t.id === primaryTabId)
        if (currentPrimary && !currentPrimary.pinned) {
          nextTabs = state.tabs.map((t) => (t.id === primaryTabId ? normalized : t))
        } else {
          nextTabs = [...state.tabs, normalized].slice(-MAX_OPEN_TABS)
        }
        primaryTabId = id
      } else {
        nextTabs = [...state.tabs, normalized].slice(-MAX_OPEN_TABS)
        primaryTabId = id
      }

      const snap = { tabs: nextTabs, primaryTabId, splitTabId, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })

    return normalized
  },

  activateTab(id) {
    set((state) => {
      if (!state.tabs.some((t) => t.id === id)) return state
      const splitTabId = state.splitTabId === id ? null : state.splitTabId
      const snap = { tabs: state.tabs, primaryTabId: id, splitTabId, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })
  },

  closeTab(id) {
    set((state) => {
      const target = state.tabs.find((t) => t.id === id)
      if (!target || target.pinned) return state
      const idx = state.tabs.findIndex((t) => t.id === id)
      const nextTabs = state.tabs.filter((t) => t.id !== id)
      let primaryTabId = state.primaryTabId
      let splitTabId = state.splitTabId
      if (splitTabId === id) splitTabId = null
      if (primaryTabId === id) {
        primaryTabId = nextTabs[Math.min(idx, nextTabs.length - 1)]?.id ?? null
        if (primaryTabId && primaryTabId === splitTabId) splitTabId = null
      }
      const snap = { tabs: nextTabs, primaryTabId, splitTabId, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })
  },

  closeOtherTabs(id) {
    set((state) => {
      const nextTabs = state.tabs.filter((t) => t.id === id || t.pinned)
      const splitTabId = state.splitTabId && nextTabs.some((t) => t.id === state.splitTabId) ? state.splitTabId : null
      const snap = { tabs: nextTabs, primaryTabId: id, splitTabId, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })
  },

  closeTabsToRight(id) {
    set((state) => {
      const idx = state.tabs.findIndex((t) => t.id === id)
      if (idx < 0) return state
      const nextTabs = state.tabs.filter((t, i) => i <= idx || t.pinned)
      const primaryTabId = nextTabs.some((t) => t.id === state.primaryTabId) ? state.primaryTabId : id
      const splitTabId = nextTabs.some((t) => t.id === state.splitTabId) ? state.splitTabId : null
      const snap = { tabs: nextTabs, primaryTabId, splitTabId, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })
  },

  togglePinTab(id) {
    set((state) => {
      const nextTabs = state.tabs.map((t) => (t.id === id ? { ...t, pinned: !t.pinned } : t))
      nextTabs.sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)))
      const snap = { tabs: nextTabs, primaryTabId: state.primaryTabId, splitTabId: state.splitTabId, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })
  },

  reorderTab(fromIndex, toIndex) {
    set((state) => {
      if (fromIndex < 0 || toIndex < 0 || fromIndex >= state.tabs.length || toIndex >= state.tabs.length || fromIndex === toIndex) {
        return state
      }
      const nextTabs = [...state.tabs]
      const [moved] = nextTabs.splice(fromIndex, 1)
      nextTabs.splice(toIndex, 0, moved)
      const snap = { tabs: nextTabs, primaryTabId: state.primaryTabId, splitTabId: state.splitTabId, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })
  },

  updateTabMeta(id, patch) {
    set((state) => {
      const nextTabs = state.tabs.map((t) => (t.id === id ? { ...t, ...patch } : t))
      const snap = { tabs: nextTabs, primaryTabId: state.primaryTabId, splitTabId: state.splitTabId, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })
  },

  setSplitTab(id) {
    set((state) => {
      const nextSplit = id && id !== state.primaryTabId ? id : null
      const snap = { tabs: state.tabs, primaryTabId: state.primaryTabId, splitTabId: nextSplit, splitRatio: state.splitRatio }
      persistSnapshot(snap)
      return snap
    })
  },

  swapSplitPanes() {
    set((state) => {
      if (!state.primaryTabId || !state.splitTabId) return state
      const snap = {
        tabs: state.tabs,
        primaryTabId: state.splitTabId,
        splitTabId: state.primaryTabId,
        splitRatio: 1 - state.splitRatio,
      }
      persistSnapshot(snap)
      return snap
    })
  },

  setSplitRatio(ratio) {
    set((state) => {
      const clamped = Math.max(0.25, Math.min(0.75, ratio))
      const snap = { tabs: state.tabs, primaryTabId: state.primaryTabId, splitTabId: state.splitTabId, splitRatio: clamped }
      persistSnapshot(snap)
      return snap
    })
  },

  openSidePeek(peek) {
    set({ sidePeek: { ...peek, open: true } })
  },

  closeSidePeek() {
    set({ sidePeek: null })
  },

  pinSidePeekToSplit() {
    const peek = get().sidePeek
    if (!peek) return
    get().openTab(
      {
        spaceId: peek.spaceId,
        nodeId: peek.nodeId,
        title: peek.title,
        suiteKind: peek.suiteKind,
        routePath: peek.routePath,
      },
      'split',
    )
    set({ sidePeek: null })
  },

  promoteSidePeekToTab() {
    const peek = get().sidePeek
    if (!peek) return
    get().openTab(
      {
        spaceId: peek.spaceId,
        nodeId: peek.nodeId,
        title: peek.title,
        suiteKind: peek.suiteKind,
        routePath: peek.routePath,
      },
      'new-tab',
    )
    set({ sidePeek: null })
  },

  getMountedTabIds() {
    const state = get()
    const mounted: string[] = []
    if (state.primaryTabId) mounted.push(state.primaryTabId)
    if (state.splitTabId && state.splitTabId !== state.primaryTabId) mounted.push(state.splitTabId)
    return mounted.slice(0, ACTIVE_ENGINE_CAP)
  },
}))
