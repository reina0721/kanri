import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { MyShareItem, RecentNodeItem, SharedWithMeItem, TagFacetItem } from '@kanri/contracts-sdk'

export async function getMyRecent(params?: {
  action?: 'view' | 'edit'
  limit?: number
  signal?: AbortSignal
}): Promise<RecentNodeItem[]> {
  const data = await apiRequest<RecentNodeItem[] | { items?: RecentNodeItem[] }>(
    '/api/v1/me/recent',
    {
      query: {
        action: params?.action,
        limit: params?.limit,
      },
      signal: params?.signal,
    },
  )
  return unwrapList(data)
}

export async function recordMyRecent(
  spaceId: string,
  nodeId: string,
  action: 'view' | 'edit' = 'view',
): Promise<RecentNodeItem> {
  return apiRequest<RecentNodeItem>('/api/v1/me/recent', {
    method: 'POST',
    body: { spaceId, nodeId, action },
  })
}

export async function listTags(params?: {
  q?: string
  limit?: number
  signal?: AbortSignal
}): Promise<TagFacetItem[]> {
  const data = await apiRequest<{ items?: TagFacetItem[] } | TagFacetItem[]>('/api/v1/tags', {
    query: {
      q: params?.q?.trim() || undefined,
      limit: params?.limit,
    },
    signal: params?.signal,
  })
  return unwrapList(data)
}

export async function listSpaceTags(
  spaceId: string,
  params?: {
    q?: string
    limit?: number
    signal?: AbortSignal
  },
): Promise<TagFacetItem[]> {
  const data = await apiRequest<{ items?: TagFacetItem[] } | TagFacetItem[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/tags`,
    {
      query: {
        q: params?.q?.trim() || undefined,
        limit: params?.limit,
      },
      signal: params?.signal,
    },
  )
  return unwrapList(data)
}

export async function listMyShares(params?: {
  status?: 'active' | 'revoked' | 'expired' | 'all'
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: MyShareItem[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<MyShareItem[] | { items?: MyShareItem[] }>(
    '/api/v1/me/shares',
    {
      query: {
        status: params?.status,
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 20,
      },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function listSharedWithMe(params?: {
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: SharedWithMeItem[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SharedWithMeItem[] | { items?: SharedWithMeItem[] }>(
    '/api/v1/me/shared-with-me',
    {
      query: {
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 20,
      },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}
