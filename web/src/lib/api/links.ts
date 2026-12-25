import { apiRequest, unwrapList } from './client'
import type { LinkSuggestion, NodeLink } from '@kanri/contracts-sdk'

export async function suggestInternalLinks(params?: {
  q?: string
  spaceId?: string
  limit?: number
  signal?: AbortSignal
}): Promise<LinkSuggestion[]> {
  const data = await apiRequest<LinkSuggestion[] | { items?: LinkSuggestion[] }>(
    '/api/v1/links/suggest',
    {
      query: {
        q: params?.q,
        spaceId: params?.spaceId,
        limit: params?.limit,
      },
      signal: params?.signal,
    },
  )
  return unwrapList(data)
}

export async function listNodeOutgoingLinks(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<NodeLink[]> {
  const data = await apiRequest<NodeLink[] | { items?: NodeLink[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/links`,
    { signal },
  )
  return unwrapList(data)
}

export async function listNodeBacklinks(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<NodeLink[]> {
  const data = await apiRequest<NodeLink[] | { items?: NodeLink[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/backlinks`,
    { signal },
  )
  return unwrapList(data)
}
