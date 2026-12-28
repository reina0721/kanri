'use client'

import { create } from 'zustand'

export const SIDE_PEEK_DEFAULT_WIDTH = 560
export const SIDE_PEEK_MIN_WIDTH = 420
export const SIDE_PEEK_MAX_WIDTH = 760

const MAX_PEEK_HISTORY = 50

export type SidePeekNodeTarget = {
  kind: 'node'
  spaceId: string
  nodeId: string
  title?: string
}

export type SidePeekRouteTarget = {
  kind: 'route'
  path: string
  title?: string
}

export type SidePeekTarget = SidePeekNodeTarget | SidePeekRouteTarget | null
export type NonNullSidePeekTarget = NonNullable<SidePeekTarget>

export interface SidePeekState {
  isOpen: boolean
  target: SidePeekTarget
  width: number
  history: Array<NonNullSidePeekTarget>
  historyIndex: number

  openNodePeek: (spaceId: string, nodeId: string, title?: string) => void
  openRoutePeek: (path: string, title?: string) => void
  closePeek: () => void
  setWidth: (w: number) => void
  goBack: () => void
  goForward: () => void
  canGoBack: () => boolean
  canGoForward: () => boolean
}

function clampSidePeekWidth(width: number): number {
  if (!Number.isFinite(width)) return SIDE_PEEK_DEFAULT_WIDTH
  return Math.round(Math.max(SIDE_PEEK_MIN_WIDTH, Math.min(SIDE_PEEK_MAX_WIDTH, width)))
}

function isSameTarget(a: NonNullSidePeekTarget, b: NonNullSidePeekTarget): boolean {
  if (a.kind !== b.kind) return false
  if (a.kind === 'node' && b.kind === 'node') {
    return a.spaceId === b.spaceId && a.nodeId === b.nodeId
  }
  if (a.kind === 'route' && b.kind === 'route') {
    return a.path === b.path
  }
  return false
}

function pushTarget(
  state: Pick<SidePeekState, 'history' | 'historyIndex'>,
  nextTarget: NonNullSidePeekTarget,
): Pick<SidePeekState, 'isOpen' | 'target' | 'history' | 'historyIndex'> {
  const current =
    state.historyIndex >= 0 && state.historyIndex < state.history.length
      ? state.history[state.historyIndex]
      : null

  if (current && isSameTarget(current, nextTarget)) {
    const merged: NonNullSidePeekTarget = {
      ...current,
      title: nextTarget.title ?? current.title,
    }
    const nextHistory = [...state.history]
    nextHistory[state.historyIndex] = merged
    return {
      isOpen: true,
      target: merged,
      history: nextHistory,
      historyIndex: state.historyIndex,
    }
  }

  const branch = state.history.slice(0, state.historyIndex + 1)
  branch.push(nextTarget)
  const bounded =
    branch.length > MAX_PEEK_HISTORY ? branch.slice(branch.length - MAX_PEEK_HISTORY) : branch

  return {
    isOpen: true,
    target: nextTarget,
    history: bounded,
    historyIndex: bounded.length - 1,
  }
}

export const useSidePeekStore = create<SidePeekState>((set, get) => ({
  isOpen: false,
  target: null,
  width: SIDE_PEEK_DEFAULT_WIDTH,
  history: [],
  historyIndex: -1,

  openNodePeek: (spaceId, nodeId, title) => {
    const cleanSpaceId = spaceId.trim()
    const cleanNodeId = nodeId.trim()
    if (!cleanSpaceId || !cleanNodeId) return
    const nextTarget: SidePeekNodeTarget = {
      kind: 'node',
      spaceId: cleanSpaceId,
      nodeId: cleanNodeId,
      ...(title !== undefined ? { title } : {}),
    }
    set((state) => pushTarget(state, nextTarget))
  },

  openRoutePeek: (path, title) => {
    const cleanPath = path.trim()
    if (!cleanPath) return
    const nextTarget: SidePeekRouteTarget = {
      kind: 'route',
      path: cleanPath,
      ...(title !== undefined ? { title } : {}),
    }
    set((state) => pushTarget(state, nextTarget))
  },

  closePeek: () => {
    set({ isOpen: false })
  },

  setWidth: (w) => {
    set({ width: clampSidePeekWidth(w) })
  },

  goBack: () => {
    const { history, historyIndex } = get()
    if (historyIndex <= 0) return
    const nextIndex = historyIndex - 1
    const nextTarget = history[nextIndex] ?? null
    set({
      historyIndex: nextIndex,
      target: nextTarget,
      isOpen: nextTarget !== null,
    })
  },

  goForward: () => {
    const { history, historyIndex } = get()
    if (historyIndex < 0 || historyIndex >= history.length - 1) return
    const nextIndex = historyIndex + 1
    const nextTarget = history[nextIndex] ?? null
    set({
      historyIndex: nextIndex,
      target: nextTarget,
      isOpen: nextTarget !== null,
    })
  },

  canGoBack: () => get().historyIndex > 0,

  canGoForward: () => {
    const { history, historyIndex } = get()
    return historyIndex >= 0 && historyIndex < history.length - 1
  },
}))

export interface SidePeekSiteConfigLike {
  portal?: {
    workspaceSidePeekEnabled?: boolean | null
  } | null
}

export function isSidePeekEnabled(siteConfig?: SidePeekSiteConfigLike | null): boolean {
  return siteConfig?.portal?.workspaceSidePeekEnabled !== false
}

export type OpenInSidePeekOptions = (
  | {
      kind?: 'node'
      spaceId: string
      nodeId: string
      path?: never
      title?: string
    }
  | {
      kind?: 'route'
      path: string
      spaceId?: never
      nodeId?: never
      title?: string
    }
) & {
  siteConfig?: SidePeekSiteConfigLike | null
  onFallbackNavigate?: (href: string) => void
}

/**
 * Opens a node or route in the Universal Side Peek drawer when enabled by site config
 * (`siteConfig?.portal?.workspaceSidePeekEnabled !== false`).
 * Returns `true` if opened in Side Peek, or `false` if disabled (invoking `onFallbackNavigate` if provided).
 */
export function openInSidePeekIfEnabled(opts: OpenInSidePeekOptions): boolean {
  if (!isSidePeekEnabled(opts.siteConfig)) {
    if (opts.onFallbackNavigate) {
      const fallbackHref =
        'path' in opts && typeof opts.path === 'string'
          ? opts.path
          : `/s/${encodeURIComponent(opts.spaceId)}/${encodeURIComponent(opts.nodeId)}`
      opts.onFallbackNavigate(fallbackHref)
    }
    return false
  }

  const store = useSidePeekStore.getState()
  if ('path' in opts && typeof opts.path === 'string') {
    store.openRoutePeek(opts.path, opts.title)
  } else {
    store.openNodePeek(opts.spaceId, opts.nodeId, opts.title)
  }
  return true
}
