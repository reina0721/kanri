import { apiRequest, unwrapList } from './client'
import type { ShareAccessPayload, ShareLink } from './types'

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
    mode?: 'preview_only' | 'preview_download'
    accessScope?: 'authenticated' | 'public'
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

export async function accessShareLink(
  token: string,
  password?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(`/api/v1/shares/${encodeURIComponent(token)}/access`, {
    method: 'POST',
    body: password ? { password } : {},
  })
}
