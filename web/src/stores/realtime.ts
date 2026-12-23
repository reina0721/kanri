import { create } from 'zustand'

export type RealtimeTransportStatus = 'idle' | 'connecting' | 'ws' | 'sse' | 'disconnected'

export interface RealtimeNotice {
  spaceId?: string
  kind: 'content' | 'acl'
  eventType: string
  receivedAt: number
  /** True when the remote update was authored by the signed-in account from another tab/device. */
  selfActor?: boolean
}

export interface RealtimeStructuredEvent {
  eventType: string
  channel?: string
  spaceId?: string
  nodeId?: string
  data: Record<string, unknown>
  receivedAt: number
}

export type RealtimeEventListener = (event: RealtimeStructuredEvent) => void

const eventListeners = new Set<RealtimeEventListener>()

export function subscribeRealtimeEvents(listener: RealtimeEventListener): () => void {
  eventListeners.add(listener)
  return () => {
    eventListeners.delete(listener)
  }
}

export function subscribeRealtimeEventType(
  matcher: string | RegExp | ((eventType: string) => boolean),
  listener: RealtimeEventListener,
): () => void {
  const matches =
    typeof matcher === 'string'
      ? (evt: string) => evt.toLowerCase() === matcher.toLowerCase()
      : matcher instanceof RegExp
        ? (evt: string) => matcher.test(evt)
        : matcher
  const wrapped: RealtimeEventListener = (event) => {
    if (matches(event.eventType)) {
      listener(event)
    }
  }
  return subscribeRealtimeEvents(wrapped)
}

export function dispatchRealtimeEvent(event: RealtimeStructuredEvent): void {
  for (const listener of Array.from(eventListeners)) {
    try {
      listener(event)
    } catch {
      // Keep one subscriber failure isolated from other listeners
    }
  }
}

interface LocalMutationRecord {
  spaceId: string
  nodeId?: string
  expiresAt: number
}

const DEFAULT_LOCAL_MUTATION_TTL_MS = 10_000
const localMutations: LocalMutationRecord[] = []

function pruneExpiredLocalMutations(now: number): void {
  for (let i = localMutations.length - 1; i >= 0; i--) {
    if (localMutations[i].expiresAt <= now) {
      localMutations.splice(i, 1)
    }
  }
}

/**
 * Records a short-lived local write marker for this browser tab so realtime
 * broadcasts echoed back for the user's own save/create/delete do not trigger
 * a false "colleague updated content" banner.
 */
export function markLocalSpaceMutation(
  spaceId: string,
  nodeId?: string,
  ttlMs: number = DEFAULT_LOCAL_MUTATION_TTL_MS,
): void {
  if (!spaceId) return
  const now = Date.now()
  pruneExpiredLocalMutations(now)
  localMutations.push({
    spaceId,
    nodeId: nodeId || undefined,
    expiresAt: now + Math.max(1000, ttlMs),
  })
}

export function isRecentLocalSpaceMutation(spaceId?: string, nodeId?: string): boolean {
  if (!spaceId) return false
  const now = Date.now()
  pruneExpiredLocalMutations(now)
  return localMutations.some((item) => {
    if (item.spaceId !== spaceId) return false
    if (nodeId && item.nodeId && item.nodeId !== nodeId) return false
    return true
  })
}

export function clearLocalSpaceMutations(): void {
  localMutations.length = 0
}

interface RealtimeState {
  status: RealtimeTransportStatus
  notice: RealtimeNotice | null
  refreshNonce: number
  setStatus: (status: RealtimeTransportStatus) => void
  notifyEvent: (notice: RealtimeNotice) => void
  dismissNotice: () => void
  dismissContentNoticeForSpace: (spaceId: string) => void
  requestWorkspaceRefresh: () => void
  reset: () => void
}

export const useRealtimeStore = create<RealtimeState>((set) => ({
  status: 'idle',
  notice: null,
  refreshNonce: 0,

  setStatus: (status) => set({ status }),
  notifyEvent: (notice) => set({ notice }),
  dismissNotice: () => set({ notice: null }),
  dismissContentNoticeForSpace: (spaceId) =>
    set((s) =>
      s.notice && s.notice.kind === 'content' && (!s.notice.spaceId || s.notice.spaceId === spaceId)
        ? { notice: null }
        : s,
    ),
  requestWorkspaceRefresh: () =>
    set((s) => ({ notice: null, refreshNonce: s.refreshNonce + 1 })),
  reset: () => {
    clearLocalSpaceMutations()
    set({ status: 'idle', notice: null })
  },
}))
