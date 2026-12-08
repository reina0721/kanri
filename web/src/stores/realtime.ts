import { create } from 'zustand'

export type RealtimeTransportStatus = 'idle' | 'connecting' | 'ws' | 'sse' | 'disconnected'

export interface RealtimeNotice {
  spaceId?: string
  kind: 'content' | 'acl'
  eventType: string
  receivedAt: number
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
