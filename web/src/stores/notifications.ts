import * as notificationsAPI from '@/lib/api/notifications'
import type { NotificationItem } from '@kanri/contracts-sdk'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { useDrawersStore } from '@/stores/drawers'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { toast } from 'sonner'
import { create } from 'zustand'

const PAGE_SIZE = 20

function normalizeIsoTimestamp(val: unknown): string {
  if (typeof val === 'string' && val.trim()) return val
  if (typeof val === 'number' && val > 0) {
    const ms = val < 1e12 ? val * 1000 : val
    return new Date(ms).toISOString()
  }
  return new Date().toISOString()
}

interface NotificationsState {
  items: NotificationItem[]
  total: number
  unreadCount: number
  page: number
  unreadOnly: boolean
  loading: boolean
  loaded: boolean
  fetchUnreadCount: () => Promise<void>
  loadNotifications: (opts?: {
    unreadOnly?: boolean
    page?: number
    append?: boolean
  }) => Promise<void>
  markRead: (notificationId: string) => Promise<void>
  markAllRead: () => Promise<void>
  handleRealtimeCreated: (data: Record<string, unknown>) => void
  handleRealtimeRead: (data: Record<string, unknown>) => void
  reset: () => void
}

export const useNotificationsStore = create<NotificationsState>((set, get) => ({
  items: [],
  total: 0,
  unreadCount: 0,
  page: 1,
  unreadOnly: false,
  loading: false,
  loaded: false,

  fetchUnreadCount: async () => {
    if (!useSiteConfigStore.getState().config.features.notificationsEnabled) return
    try {
      const res = await notificationsAPI.listNotifications({
        unreadOnly: true,
        page: 1,
        pageSize: 1,
      })
      set({ unreadCount: res.unread })
    } catch {
      // ignore transient errors
    }
  },

  loadNotifications: async (opts) => {
    const unreadOnly = opts?.unreadOnly ?? get().unreadOnly
    const page = opts?.page ?? 1
    const append = Boolean(opts?.append)
    set({ loading: true, unreadOnly })
    try {
      const res = await notificationsAPI.listNotifications({
        unreadOnly,
        page,
        pageSize: PAGE_SIZE,
      })
      set((s) => {
        if (!append) {
          return {
            items: res.items,
            total: res.total,
            unreadCount: res.unread,
            page,
            loading: false,
            loaded: true,
          }
        }
        const seen = new Set(s.items.map((it) => it.notificationId))
        const merged = [...s.items]
        for (const it of res.items) {
          if (!seen.has(it.notificationId)) {
            merged.push(it)
            seen.add(it.notificationId)
          }
        }
        return {
          items: merged,
          total: res.total,
          unreadCount: res.unread,
          page,
          loading: false,
          loaded: true,
        }
      })
    } catch {
      set({ loading: false })
    }
  },

  markRead: async (notificationId) => {
    const prevItem = get().items.find((it) => it.notificationId === notificationId)
    const wasUnread = prevItem ? !prevItem.readAt : true
    const nowIso = new Date().toISOString()

    // Optimistic update
    set((s) => ({
      items: s.unreadOnly
        ? s.items.filter((it) => it.notificationId !== notificationId)
        : s.items.map((it) =>
            it.notificationId === notificationId ? { ...it, readAt: it.readAt || nowIso } : it,
          ),
      unreadCount: wasUnread ? Math.max(0, s.unreadCount - 1) : s.unreadCount,
      total: s.unreadOnly && wasUnread ? Math.max(0, s.total - 1) : s.total,
    }))

    try {
      await notificationsAPI.markNotificationRead(notificationId)
    } catch {
      // Refresh on failure to keep counts consistent
      void get().fetchUnreadCount()
    }
  },

  markAllRead: async () => {
    const nowIso = new Date().toISOString()
    set((s) => ({
      items: s.unreadOnly
        ? []
        : s.items.map((it) => ({ ...it, readAt: it.readAt || nowIso })),
      unreadCount: 0,
      total: s.unreadOnly ? 0 : s.total,
    }))
    try {
      await notificationsAPI.markAllNotificationsRead()
    } catch {
      void get().fetchUnreadCount()
    }
  },

  handleRealtimeCreated: (data) => {
    const id = typeof data.notificationId === 'string' ? data.notificationId.trim() : ''
    const title = typeof data.title === 'string' ? data.title : ''
    const body = typeof data.body === 'string' ? data.body : ''
    const kind = typeof data.kind === 'string' ? data.kind : 'system'
    if (!id) return

    const item: NotificationItem = {
      notificationId: id,
      kind,
      title,
      body,
      spaceId: typeof data.spaceId === 'string' ? data.spaceId : undefined,
      nodeId: typeof data.nodeId === 'string' ? data.nodeId : undefined,
      resourceId: typeof data.resourceId === 'string' ? data.resourceId : undefined,
      actorAccountId:
        typeof data.actorAccountId === 'string' ? data.actorAccountId : undefined,
      readAt: null,
      createdAt: normalizeIsoTimestamp(data.createdAt),
    }

    let isNew = false
    set((s) => {
      if (s.items.some((existing) => existing.notificationId === id)) {
        return s
      }
      isNew = true
      return {
        items: [item, ...s.items],
        total: s.total + 1,
        unreadCount: s.unreadCount + 1,
      }
    })

    if (isNew && useDrawersStore.getState().active.type !== 'notifications') {
      toast.info(title || kind, {
        description: body || undefined,
      })
    }
  },

  handleRealtimeRead: (data) => {
    const readAtIso = normalizeIsoTimestamp(data.readAt)
    if (data.all === true) {
      set((s) => ({
        items: s.unreadOnly
          ? []
          : s.items.map((it) => ({ ...it, readAt: it.readAt || readAtIso })),
        unreadCount: 0,
        total: s.unreadOnly ? 0 : s.total,
      }))
      return
    }
    const id = typeof data.notificationId === 'string' ? data.notificationId.trim() : ''
    if (!id) return
    set((s) => {
      const target = s.items.find((it) => it.notificationId === id)
      const wasUnread = target ? !target.readAt : true
      return {
        items: s.unreadOnly
          ? s.items.filter((it) => it.notificationId !== id)
          : s.items.map((it) =>
              it.notificationId === id ? { ...it, readAt: it.readAt || readAtIso } : it,
            ),
        unreadCount: wasUnread ? Math.max(0, s.unreadCount - 1) : s.unreadCount,
        total: s.unreadOnly && wasUnread ? Math.max(0, s.total - 1) : s.total,
      }
    })
  },

  reset: () =>
    set({
      items: [],
      total: 0,
      unreadCount: 0,
      page: 1,
      unreadOnly: false,
      loading: false,
      loaded: false,
    }),
}))

export function bindNotificationsRealtime(): () => void {
  return subscribeRealtimeEventType(
    (evt) => {
      const lower = evt.toLowerCase()
      return lower === 'notification.created' || lower === 'notification.read'
    },
    (event) => {
      const lower = event.eventType.toLowerCase()
      if (lower === 'notification.created') {
        useNotificationsStore.getState().handleRealtimeCreated(event.data)
      } else if (lower === 'notification.read') {
        useNotificationsStore.getState().handleRealtimeRead(event.data)
      }
    },
  )
}
