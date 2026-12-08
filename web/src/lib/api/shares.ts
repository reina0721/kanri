import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { ShareAccessPayload, ShareLink, SharePeekPayload, ShareTreeNode } from './types'

export async function listSpaceShares(spaceId: string): Promise<ShareLink[]> {
  const data = await apiRequest<ShareLink[] | { items?: ShareLink[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`,
  )
  return unwrapList(data)
}

export async function createShareLink(
  spaceId: string,
  payload: {
    nodeId: string
    mode?: 'preview_only' | 'preview_and_download'
    accessScope?: 'internal' | 'public'
    password?: string
    expiresAt?: string
    maxViews?: number
  },
): Promise<ShareLink> {
  return apiRequest<ShareLink>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`, {
    method: 'POST',
    body: payload,
  })
}

export async function revokeShareLink(spaceId: string, shareId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares/${encodeURIComponent(shareId)}`,
    { method: 'DELETE' },
  )
}

export async function peekShareLink(token: string): Promise<SharePeekPayload> {
  return apiRequest<SharePeekPayload>(`/api/v1/shares/${encodeURIComponent(token)}`)
}

export async function accessShareLink(
  token: string,
  password?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(`/api/v1/shares/${encodeURIComponent(token)}/access`, {
    method: 'POST',
    body: password ? { password } : {},
  })
}

export async function listShareTree(
  token: string,
  payload?: { password?: string; parentId?: string; page?: number; pageSize?: number },
): Promise<{ items: ShareTreeNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<ShareTreeNode[] | { items?: ShareTreeNode[] }>(
    `/api/v1/shares/${encodeURIComponent(token)}/tree`,
    {
      method: 'POST',
      query: {
        page: payload?.page ?? 1,
        pageSize: payload?.pageSize ?? 100,
      },
      body: {
        password: payload?.password || undefined,
        parentId: payload?.parentId || undefined,
      },
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function accessShareNode(
  token: string,
  nodeId: string,
  password?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(
    `/api/v1/shares/${encodeURIComponent(token)}/nodes/${encodeURIComponent(nodeId)}/access`,
    {
      method: 'POST',
      body: password ? { password } : {},
    },
  )
}
