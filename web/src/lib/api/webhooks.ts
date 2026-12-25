import { apiRequest } from './client'
import type { WebhookDelivery, WebhookSubscription } from '@kanri/contracts-sdk'

export const SPACE_WEBHOOK_EVENT_PATTERNS = [
  'node.*',
  'space.*',
  'approval.*',
  'comment.*',
  'share.*',
  'lock.*',
  '*',
] as const

export async function listSpaceWebhooks(
  spaceId: string,
  signal?: AbortSignal,
): Promise<WebhookSubscription[]> {
  const res = await apiRequest<{ webhooks?: WebhookSubscription[] } | WebhookSubscription[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks`,
    { signal },
  )
  if (Array.isArray(res)) return res
  return res?.webhooks ?? []
}

export async function createSpaceWebhook(
  spaceId: string,
  payload: {
    name: string
    url: string
    events?: string[]
    enabled?: boolean
  },
): Promise<WebhookSubscription> {
  return apiRequest<WebhookSubscription>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function updateSpaceWebhook(
  spaceId: string,
  webhookId: string,
  payload: {
    name?: string
    url?: string
    events?: string[]
    enabled?: boolean
  },
): Promise<WebhookSubscription> {
  return apiRequest<WebhookSubscription>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}`,
    {
      method: 'PATCH',
      body: payload,
    },
  )
}

export async function deleteSpaceWebhook(spaceId: string, webhookId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}`,
    { method: 'DELETE' },
  )
}

export async function rotateSpaceWebhookSecret(
  spaceId: string,
  webhookId: string,
): Promise<WebhookSubscription> {
  return apiRequest<WebhookSubscription>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/rotate-secret`,
    { method: 'POST' },
  )
}

export async function testSpaceWebhook(
  spaceId: string,
  webhookId: string,
): Promise<WebhookDelivery> {
  return apiRequest<WebhookDelivery>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/test`,
    { method: 'POST' },
  )
}

export async function listSpaceWebhookDeliveries(
  spaceId: string,
  webhookId: string,
  params?: {
    page?: number
    pageSize?: number
    status?: 'pending' | 'succeeded' | 'failed' | 'dead_letter'
    eventType?: string
    signal?: AbortSignal
  },
): Promise<{ deliveries: WebhookDelivery[]; total: number }> {
  const res = await apiRequest<{ deliveries?: WebhookDelivery[]; total?: number }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/deliveries`,
    {
      query: {
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 20,
        status: params?.status,
        eventType: params?.eventType,
      },
      signal: params?.signal,
    },
  )
  return {
    deliveries: res?.deliveries ?? [],
    total: res?.total ?? 0,
  }
}

export async function redeliverSpaceWebhook(
  spaceId: string,
  webhookId: string,
  deliveryId: string,
): Promise<WebhookDelivery> {
  return apiRequest<WebhookDelivery>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/deliveries/${encodeURIComponent(deliveryId)}/redeliver`,
    { method: 'POST' },
  )
}
