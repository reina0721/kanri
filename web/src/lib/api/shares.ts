import { apiRequest, apiRequestWithMeta, resolveApiUrl, unwrapList, type PageMeta } from './client'
import type { AttachmentCandidate, ShareAccessPayload, ShareLink, SharePeekPayload, ShareTreeNode } from './types'

export async function listSpaceShares(spaceId: string, nodeId?: string): Promise<ShareLink[]> {
  const items: ShareLink[] = []
  for (let page = 1; ; page++) {
    const res = await apiRequestWithMeta<ShareLink[] | { items?: ShareLink[] }>(
      `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`, { query: { nodeId, page } },
    )
    items.push(...unwrapList(res.data))
    if (!res.page?.hasMore) return items
  }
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
    attachmentNodeIds?: string[]
    documentVersionNo?: number
  },
): Promise<ShareLink> {
  return apiRequest<ShareLink>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`, {
    method: 'POST',
    body: payload,
  })
}

export function getShareAttachmentCandidates(spaceId: string, nodeId: string) {
  return apiRequest<{ versionNo: number; items: AttachmentCandidate[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/share-attachments`,
  )
}

export function updateShareAttachments(spaceId: string, shareId: string, body: {
  attachmentNodeIds: string[]
  documentVersionNo: number
  expectedRevision: number
}) {
  return apiRequest<{ revision: number; attachmentNodeIds: string[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares/${encodeURIComponent(shareId)}/attachments`,
    { method: 'PUT', body },
  )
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
  openingId?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(`/api/v1/shares/${encodeURIComponent(token)}/access`, {
    method: 'POST',
    body: { password, openingId },
  })
}

export async function listShareTree(
  token: string,
  payload?: { password?: string; viewToken?: string; parentId?: string; page?: number; pageSize?: number },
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
        viewToken: payload?.viewToken,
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
  viewToken?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(
    `/api/v1/shares/${encodeURIComponent(token)}/nodes/${encodeURIComponent(nodeId)}/access`,
    {
      method: 'POST',
      body: { password, viewToken },
    },
  )
}

export function getShareArchiveZipUrl(token: string, password?: string): string {
  const base = resolveApiUrl(`/api/v1/shares/${encodeURIComponent(token)}/archive.zip`)
  if (!password) return base
  const qs = new URLSearchParams({ password }).toString()
  return `${base}?${qs}`
}
