import { create } from 'zustand'

export type RealtimeTransportStatus = 'idle' | 'connecting' | 'ws' | 'sse' | 'disconnected'

export interface RealtimeNotice {
  spaceId?: string
  kind: 'content' | 'acl'
  eventType: string
  receivedAt: number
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

interface RealtimeState {
  status: RealtimeTransportStatus
  notice: RealtimeNotice | null
  refreshNonce: number
  setStatus: (status: RealtimeTransportStatus) => void
  notifyEvent: (notice: RealtimeNotice) => void
  dismissNotice: () => void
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
  requestWorkspaceRefresh: () =>
    set((s) => ({ notice: null, refreshNonce: s.refreshNonce + 1 })),
  reset: () => set({ status: 'idle', notice: null }),
}))
