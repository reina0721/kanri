import { apiRequest } from './client'
import type {
  NotificationItem,
  NotificationPreferences,
  PushDeliveryAttempt,
  PushDevice,
  WebPushPublicKey,
} from '@kanri/contracts-sdk'

export async function listNotifications(params?: {
  unreadOnly?: boolean
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: NotificationItem[]; total: number; unread: number }> {
  const res = await apiRequest<{
    items?: NotificationItem[]
    total?: number
    unread?: number
  }>('/api/v1/me/notifications', {
    query: {
      unreadOnly: params?.unreadOnly ? 'true' : undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
    signal: params?.signal,
  })
  const items = Array.isArray(res?.items) ? res.items : []
  return {
    items,
    total: typeof res?.total === 'number' ? res.total : items.length,
    unread: typeof res?.unread === 'number' ? res.unread : 0,
  }
}

export async function markNotificationRead(notificationId: string): Promise<void> {
  await apiRequest<void>(
    `/api/v1/me/notifications/${encodeURIComponent(notificationId)}/read`,
    { method: 'POST' },
  )
}

export async function markAllNotificationsRead(): Promise<{ marked: number }> {
  const res = await apiRequest<{ marked?: number }>('/api/v1/me/notifications/read-all', {
    method: 'POST',
  })
  return { marked: typeof res?.marked === 'number' ? res.marked : 0 }
}

export async function getNotificationPreferences(
  signal?: AbortSignal,
): Promise<NotificationPreferences> {
  return apiRequest<NotificationPreferences>('/api/v1/me/notification-preferences', {
    signal,
  })
}

export async function updateNotificationPreferences(
  payload: Partial<NotificationPreferences> &
    Pick<NotificationPreferences, 'inAppEnabled' | 'emailEnabled' | 'pushEnabled'>,
): Promise<NotificationPreferences> {
  return apiRequest<NotificationPreferences>('/api/v1/me/notification-preferences', {
    method: 'PUT',
    body: payload,
  })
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
  await apiRequest<void>(`/api/v1/me/push-devices/${encodeURIComponent(deviceId)}`, {
    method: 'DELETE',
  })
}

export async function testPushDevice(
  deviceId: string,
  payload?: { title?: string; body?: string },
): Promise<PushDeliveryAttempt> {
  return apiRequest<PushDeliveryAttempt>(
    `/api/v1/me/push-devices/${encodeURIComponent(deviceId)}/test`,
    {
      method: 'POST',
      body: payload ?? {},
    },
  )
}

export async function getWebPushKey(signal?: AbortSignal): Promise<WebPushPublicKey> {
  return apiRequest<WebPushPublicKey>('/api/v1/notifications/web-push-key', {
    signal,
  })
}
