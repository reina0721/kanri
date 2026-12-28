import { apiRequest, apiRequestWithMeta, unwrapList } from './client'
import type {
  NotificationItem,
  NotificationPreferences,
  PageMeta,
  PushDevice,
} from './types'

type RawNotificationItem = Omit<NotificationItem, 'read'> & {
  read?: boolean
  readAt?: string | null
}

type NotificationsListResponse =
  | RawNotificationItem[]
  | {
      items?: RawNotificationItem[]
      total?: number
      unread?: number
      unreadCount?: number
    }

export async function listNotifications(params?: {
  unreadOnly?: boolean
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: NotificationItem[]; unreadCount: number; page?: PageMeta }> {
  const res = await apiRequestWithMeta<NotificationsListResponse>('/api/v1/me/notifications', {
    query: {
      unreadOnly: params?.unreadOnly ? 'true' : undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 30,
    },
    signal: params?.signal,
  })
  const items: NotificationItem[] = unwrapList(res.data).map((item) => ({
    ...item,
    type: item.type ?? item.kind ?? '',
    read: typeof item.read === 'boolean' ? item.read : Boolean(item.readAt),
  }))
  const rawUnread = !Array.isArray(res.data)
    ? typeof res.data?.unread === 'number'
      ? res.data.unread
      : typeof res.data?.unreadCount === 'number'
        ? res.data.unreadCount
        : items.filter((n) => !n.read).length
    : items.filter((n) => !n.read).length
  return { items, unreadCount: rawUnread, page: res.page }
}

export async function markNotificationRead(notificationId: string): Promise<void> {
  await apiRequest(`/api/v1/me/notifications/${encodeURIComponent(notificationId)}/read`, {
    method: 'POST',
  })
}

export async function markAllNotificationsRead(): Promise<void> {
  await apiRequest('/api/v1/me/notifications/read-all', { method: 'POST' })
}

function normalizePreferences(raw: Partial<NotificationPreferences>): NotificationPreferences {
  return {
    inAppEnabled: Boolean(raw.inAppEnabled),
    emailEnabled: Boolean(raw.emailEnabled),
    pushEnabled: Boolean(raw.pushEnabled),
    mutedKinds: Array.isArray(raw.mutedKinds) ? raw.mutedKinds : [],
    quietHoursEnabled: raw.quietHoursEnabled,
    quietHoursStart: raw.quietHoursStart,
    quietHoursEnd: raw.quietHoursEnd,
    quietHoursTimezone: raw.quietHoursTimezone,
    digestMode: raw.digestMode,
    digestHour: raw.digestHour,
    updatedAt: raw.updatedAt,
  }
}

export async function getNotificationPreferences(
  signal?: AbortSignal,
): Promise<NotificationPreferences> {
  const res = await apiRequest<Partial<NotificationPreferences>>(
    '/api/v1/me/notification-preferences',
    { signal },
  )
  return normalizePreferences(res)
}

export interface UpdateNotificationPreferencesRequest {
  inAppEnabled: boolean
  emailEnabled: boolean
  pushEnabled: boolean
  mutedKinds?: string[]
  quietHoursEnabled?: boolean
  quietHoursStart?: string
  quietHoursEnd?: string
  quietHoursTimezone?: string
  digestMode?: 'immediate' | 'hourly' | 'daily' | 'off' | string
  digestHour?: number
}

export async function updateNotificationPreferences(
  payload: Partial<NotificationPreferences>,
): Promise<NotificationPreferences> {
  const body: UpdateNotificationPreferencesRequest = {
    inAppEnabled: Boolean(payload.inAppEnabled),
    emailEnabled: Boolean(payload.emailEnabled),
    pushEnabled: Boolean(payload.pushEnabled),
  }
  if (Array.isArray(payload.mutedKinds)) {
    body.mutedKinds = payload.mutedKinds
  }
  if (typeof payload.quietHoursEnabled === 'boolean') {
    body.quietHoursEnabled = payload.quietHoursEnabled
  }
  if (typeof payload.quietHoursStart === 'string' && payload.quietHoursStart) {
    body.quietHoursStart = payload.quietHoursStart
  }
  if (typeof payload.quietHoursEnd === 'string' && payload.quietHoursEnd) {
    body.quietHoursEnd = payload.quietHoursEnd
  }
  if (typeof payload.quietHoursTimezone === 'string' && payload.quietHoursTimezone) {
    body.quietHoursTimezone = payload.quietHoursTimezone
  }
  if (typeof payload.digestMode === 'string' && payload.digestMode) {
    body.digestMode = payload.digestMode
  }
  if (typeof payload.digestHour === 'number' && Number.isFinite(payload.digestHour)) {
    body.digestHour = payload.digestHour
  }
  const res = await apiRequest<Partial<NotificationPreferences>>(
    '/api/v1/me/notification-preferences',
    {
      method: 'PUT',
      body,
    },
  )
  return normalizePreferences(res)
}

export async function listPushDevices(signal?: AbortSignal): Promise<PushDevice[]> {
  const res = await apiRequest<{ devices?: PushDevice[] } | PushDevice[]>(
    '/api/v1/me/push-devices',
    { signal },
  )
  if (Array.isArray(res)) return res
  return Array.isArray(res?.devices) ? res.devices : []
}

export async function registerPushDevice(payload: {
  channel?: string
  platform?: string
  label?: string
  endpoint: string
  p256dh?: string
  authSecret?: string
}): Promise<PushDevice> {
  return apiRequest<PushDevice>('/api/v1/me/push-devices', {
    method: 'POST',
    body: payload,
  })
}

export async function deletePushDevice(deviceId: string): Promise<void> {
  await apiRequest(`/api/v1/me/push-devices/${encodeURIComponent(deviceId)}`, {
    method: 'DELETE',
  })
}

export async function testPushDevice(
  deviceId: string,
  payload?: { title?: string; body?: string },
): Promise<{ delivered?: boolean; error?: string; errorText?: string }> {
  return apiRequest(`/api/v1/me/push-devices/${encodeURIComponent(deviceId)}/test`, {
    method: 'POST',
    body: payload ?? {},
  })
}

export async function getWebPushKey(
  signal?: AbortSignal,
): Promise<{ configured?: boolean; vapidPublicKey?: string; publicKey?: string; enabled?: boolean }> {
  const res = await apiRequest<{
    configured?: boolean
    vapidPublicKey?: string
    publicKey?: string
    enabled?: boolean
  }>('/api/v1/notifications/web-push-key', { signal })
  const key = res.vapidPublicKey ?? res.publicKey
  const configured = res.configured ?? res.enabled ?? Boolean(key)
  return {
    configured,
    vapidPublicKey: key,
    publicKey: key,
    enabled: configured,
  }
}
