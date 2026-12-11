import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { BookmarkItem, SpaceNode } from './types'

export async function listBookmarks(): Promise<BookmarkItem[]> {
  const data = await apiRequest<BookmarkItem[] | { items?: BookmarkItem[] }>(
    '/api/v1/me/bookmarks',
  )
  return unwrapList(data)
}

export async function addBookmark(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/me/bookmarks/${encodeURIComponent(spaceId)}/${encodeURIComponent(nodeId)}`,
    { method: 'PUT' },
  )
}

export async function removeBookmark(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/me/bookmarks/${encodeURIComponent(spaceId)}/${encodeURIComponent(nodeId)}`,
    { method: 'DELETE' },
  )
}

export async function searchLibraryNodes(params: {
  q: string
  spaceId?: string
  kind?: 'folder' | 'file'
  mime?: string
  updatedBy?: string
  updatedAfter?: string
  updatedBefore?: string
  sizeMin?: number
  sizeMax?: number
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: SpaceNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceNode[] | { items?: SpaceNode[] }>('/api/v1/search', {
    query: {
      q: params.q,
      spaceId: params.spaceId,
      kind: params.kind,
      mime: params.mime,
      updatedBy: params.updatedBy,
      updatedAfter: params.updatedAfter,
      updatedBefore: params.updatedBefore,
      sizeMin: params.sizeMin,
      sizeMax: params.sizeMax,
      page: params.page ?? 1,
      pageSize: params.pageSize ?? 30,
    },
    signal: params.signal,
  })
  return { items: unwrapList(res.data), page: res.page }
}
