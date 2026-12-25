import * as locksAPI from '@/lib/api/locks'
import type { NodeLock } from '@kanri/contracts-sdk'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { create } from 'zustand'

function normalizeTimestampField(val: unknown): string {
  if (typeof val === 'string') return val
  if (typeof val === 'number' && val > 0) {
    const ms = val < 1e12 ? val * 1000 : val
    return new Date(ms).toISOString()
  }
  return ''
}

export function isLockActive(lock: NodeLock | null | undefined, now = Date.now()): boolean {
  if (!lock) return false
  if (!lock.expiresAt) return true
  const expiresMs = Date.parse(lock.expiresAt)
  if (Number.isNaN(expiresMs)) return true
  return expiresMs > now
}

interface LocksState {
  locksBySpace: Record<string, Record<string, NodeLock>>
  loadedSpaces: Record<string, boolean>
  loadingSpaces: Record<string, boolean>
  loadSpaceLocks: (spaceId: string, force?: boolean) => Promise<void>
  refreshNodeLock: (spaceId: string, nodeId: string) => Promise<NodeLock | null>
  setNodeLock: (lock: NodeLock) => void
  clearNodeLock: (spaceId: string, nodeId: string) => void
  getNodeLock: (spaceId: string, nodeId: string) => NodeLock | null
  reset: () => void
}

export const useLocksStore = create<LocksState>((set, get) => ({
  locksBySpace: {},
  loadedSpaces: {},
  loadingSpaces: {},

  loadSpaceLocks: async (spaceId, force = false) => {
    if (!spaceId) return
    if (!useSiteConfigStore.getState().config.features.locksEnabled) return
    const state = get()
    if (!force && (state.loadedSpaces[spaceId] || state.loadingSpaces[spaceId])) {
      return
    }
    set((s) => ({ loadingSpaces: { ...s.loadingSpaces, [spaceId]: true } }))
    try {
      const items = await locksAPI.listSpaceLocks(spaceId)
      const byNode: Record<string, NodeLock> = {}
      const holderIds: string[] = []
      for (const lock of items) {
        if (lock.nodeId && isLockActive(lock)) {
          byNode[lock.nodeId] = lock
          if (lock.holderId) holderIds.push(lock.holderId)
        }
      }
      set((s) => ({
        locksBySpace: { ...s.locksBySpace, [spaceId]: byNode },
        loadedSpaces: { ...s.loadedSpaces, [spaceId]: true },
        loadingSpaces: { ...s.loadingSpaces, [spaceId]: false },
      }))
      if (holderIds.length > 0) {
        void useUserDirectoryStore.getState().resolveIds(holderIds)
      }
    } catch {
      set((s) => ({ loadingSpaces: { ...s.loadingSpaces, [spaceId]: false } }))
    }
  },

  refreshNodeLock: async (spaceId, nodeId) => {
    if (!spaceId || !nodeId) return null
    if (!useSiteConfigStore.getState().config.features.locksEnabled) return null
    try {
      const res = await locksAPI.getNodeLock(spaceId, nodeId)
      if (res.locked && res.lock && isLockActive(res.lock)) {
        get().setNodeLock(res.lock)
        return res.lock
      }
      get().clearNodeLock(spaceId, nodeId)
      return null
    } catch {
      return get().getNodeLock(spaceId, nodeId)
    }
  },

  setNodeLock: (lock) => {
    if (!lock.spaceId || !lock.nodeId) return
    set((s) => ({
      locksBySpace: {
        ...s.locksBySpace,
        [lock.spaceId]: {
          ...(s.locksBySpace[lock.spaceId] ?? {}),
          [lock.nodeId]: lock,
        },
      },
    }))
    if (lock.holderId) {
      void useUserDirectoryStore.getState().resolveIds([lock.holderId])
    }
  },

  clearNodeLock: (spaceId, nodeId) => {
    if (!spaceId || !nodeId) return
    set((s) => {
      const current = s.locksBySpace[spaceId]
      if (!current || !(nodeId in current)) return s
      const nextSpace = { ...current }
      delete nextSpace[nodeId]
      return {
        locksBySpace: {
          ...s.locksBySpace,
          [spaceId]: nextSpace,
        },
      }
    })
  },

  getNodeLock: (spaceId, nodeId) => {
    const lock = get().locksBySpace[spaceId]?.[nodeId] ?? null
    return isLockActive(lock) ? lock : null
  },

  reset: () => set({ locksBySpace: {}, loadedSpaces: {}, loadingSpaces: {} }),
}))

export function bindLocksRealtime(): () => void {
  return subscribeRealtimeEventType(
    (evt) => evt.toLowerCase() === 'node.locked' || evt.toLowerCase() === 'node.unlocked',
    (event) => {
      const lower = event.eventType.toLowerCase()
      const spaceId = event.spaceId || (typeof event.data.spaceId === 'string' ? event.data.spaceId : '')
      const nodeId = event.nodeId || (typeof event.data.nodeId === 'string' ? event.data.nodeId : '')
      if (!spaceId || !nodeId) return

      if (lower === 'node.unlocked') {
        useLocksStore.getState().clearNodeLock(spaceId, nodeId)
        return
      }

      const holderId = typeof event.data.holderId === 'string' ? event.data.holderId : ''
      const kind = typeof event.data.kind === 'string' ? event.data.kind : 'exclusive'
      const reason = typeof event.data.reason === 'string' ? event.data.reason : undefined
      const expiresAt = normalizeTimestampField(event.data.expiresAt)
      const nowIso = new Date().toISOString()
      const prev = useLocksStore.getState().locksBySpace[spaceId]?.[nodeId]
      useLocksStore.getState().setNodeLock({
        spaceId,
        nodeId,
        holderId: holderId || prev?.holderId || '',
        kind,
        reason: reason ?? prev?.reason,
        acquiredAt: prev?.acquiredAt || nowIso,
        renewedAt: nowIso,
        expiresAt: expiresAt || prev?.expiresAt || '',
      })
    },
  )
}
