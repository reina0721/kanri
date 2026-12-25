import { apiRequest } from './client'
import type { LockKind, NodeLock } from '@kanri/contracts-sdk'

export async function listSpaceLocks(
  spaceId: string,
  signal?: AbortSignal,
): Promise<NodeLock[]> {
  const res = await apiRequest<{ locks?: NodeLock[] } | NodeLock[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/locks`,
    { signal },
  )
  if (Array.isArray(res)) return res
  return Array.isArray(res?.locks) ? res.locks : []
}

export async function getNodeLock(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<{ locked: boolean; lock: NodeLock | null }> {
  const res = await apiRequest<{ locked?: boolean; lock?: NodeLock | null }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { signal },
  )
  return {
    locked: Boolean(res?.locked && res?.lock),
    lock: res?.lock ?? null,
  }
}

export async function acquireNodeLock(
  spaceId: string,
  nodeId: string,
  payload?: {
    kind?: LockKind
    reason?: string
    ttlMinutes?: number
  },
): Promise<NodeLock> {
  return apiRequest<NodeLock>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    {
      method: 'POST',
      body: payload ?? {},
    },
  )
}

export async function renewNodeLock(
  spaceId: string,
  nodeId: string,
  ttlMinutes?: number,
): Promise<NodeLock> {
  return apiRequest<NodeLock>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    {
      method: 'PATCH',
      body: ttlMinutes ? { ttlMinutes } : {},
    },
  )
}

export async function releaseNodeLock(
  spaceId: string,
  nodeId: string,
  force = false,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    {
      method: 'DELETE',
      query: force ? { force: true } : undefined,
    },
  )
}
