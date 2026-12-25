import {
  apiRequest,
  apiRequestWithMeta,
  unwrapList,
  type PageMeta,
  type QueryParamValue,
} from './client'
import type { BookmarkItem, LifecycleStatus, SpaceNode } from '@kanri/contracts-sdk'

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

export interface SearchLibraryParams {
  q?: string
  spaceId?: string
  kind?: 'folder' | 'file'
  tags?: string | string[]
  mimePrefix?: string
  /** @deprecated use mimePrefix */
  mime?: string
  updatedBy?: string
  updatedAfter?: string
  updatedBefore?: string
  minBytes?: number
  maxBytes?: number
  /** @deprecated use minBytes */
  sizeMin?: number
  /** @deprecated use maxBytes */
  sizeMax?: number
  lifecycleStatus?: LifecycleStatus
  ownerAccountId?: string
  reviewDueBefore?: string
  /** Custom property filters in `key=value` format */
  prop?: string[]
  page?: number
  pageSize?: number
  signal?: AbortSignal
}

export function buildSearchQueryParams(
  params: Omit<SearchLibraryParams, 'signal'>,
): Record<string, QueryParamValue> {
  const mimePrefix = params.mimePrefix ?? params.mime
  const minBytes = params.minBytes ?? params.sizeMin
  const maxBytes = params.maxBytes ?? params.sizeMax
  const tags = Array.isArray(params.tags)
    ? params.tags.map((t) => t.trim()).filter(Boolean).join(',')
    : params.tags?.trim()
  const props = (params.prop ?? []).map((p) => p.trim()).filter(Boolean)

  return {
    q: params.q?.trim() || undefined,
    spaceId: params.spaceId || undefined,
    kind: params.kind,
    tags: tags || undefined,
    mimePrefix: mimePrefix || undefined,
    updatedBy: params.updatedBy || undefined,
    updatedAfter: params.updatedAfter || undefined,
    updatedBefore: params.updatedBefore || undefined,
    minBytes: minBytes !== undefined && Number.isFinite(minBytes) && minBytes >= 0 ? minBytes : undefined,
    maxBytes: maxBytes !== undefined && Number.isFinite(maxBytes) && maxBytes >= 0 ? maxBytes : undefined,
    lifecycleStatus: params.lifecycleStatus || undefined,
    ownerAccountId: params.ownerAccountId || undefined,
    reviewDueBefore: params.reviewDueBefore || undefined,
    property: props.length > 0 ? props : undefined,
    page: params.page ?? 1,
    pageSize: params.pageSize ?? 30,
  }
}

export function hasActiveSearchFacets(params: Omit<SearchLibraryParams, 'signal'>): boolean {
  const q = buildSearchQueryParams(params)
  return Boolean(
    q.q ||
      q.tags ||
      q.mimePrefix ||
      q.updatedBy ||
      q.updatedAfter ||
      q.updatedBefore ||
      q.minBytes !== undefined ||
      q.maxBytes !== undefined ||
      q.lifecycleStatus ||
      q.ownerAccountId ||
      q.reviewDueBefore ||
      (Array.isArray(q.property) && q.property.length > 0),
  )
}

export async function searchLibraryNodes(
  params: SearchLibraryParams,
): Promise<{ items: SpaceNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceNode[] | { items?: SpaceNode[] }>('/api/v1/search', {
    query: buildSearchQueryParams(params),
    signal: params.signal,
  })
  return { items: unwrapList(res.data), page: res.page }
}

export interface SavedSearchPreset {
  id: string
  name: string
  query: string
  scopeAll: boolean
  kindFilter: 'all' | 'file' | 'folder'
  mimePrefix: string
  timeRange: '' | '7d' | '30d'
  lifecycleStatus: '' | LifecycleStatus
  minBytes: string
  maxBytes: string
  ownerAccountId: string
  reviewDueBefore: string
  tags: string
  props: string[]
}

const SAVED_SEARCHES_KEY = 'kanri-saved-searches-v1'

export function loadSavedSearches(): SavedSearchPreset[] {
  if (typeof window === 'undefined') return []
  try {
    const raw = window.localStorage.getItem(SAVED_SEARCHES_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? (parsed as SavedSearchPreset[]) : []
  } catch {
    return []
  }
}

export function persistSavedSearches(items: SavedSearchPreset[]): void {
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(SAVED_SEARCHES_KEY, JSON.stringify(items.slice(0, 20)))
  } catch {
    // Ignore storage quota errors
  }
}
