import { apiRequest, apiRequestWithMeta, unwrapList } from './client'
import type { BreadcrumbItem, LifecycleStatus, PageMeta, SpaceNode } from './types'

export function normalizeNode(n: SpaceNode): SpaceNode {
  const raw = n as SpaceNode & { currentVersionNo?: number }
  const ver = raw.currentVersionNo ?? raw.versionNo
  return { ...raw, currentVersionNo: ver, versionNo: ver } as SpaceNode
}

export async function listTree(
  spaceId: string,
  params?: {
    parentId?: string
    path?: string
    page?: number
    pageSize?: number
    signal?: AbortSignal
  },
): Promise<{ items: SpaceNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceNode[] | { items?: SpaceNode[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/tree`,
    {
      query: {
        parentId: params?.parentId,
        path: params?.path,
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 100,
      },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data).map(normalizeNode), page: res.page }
}

export async function getNode(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<SpaceNode> {
  const node = await apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
    { signal },
  )
  return normalizeNode(node)
}

export async function getNodeBreadcrumbs(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<BreadcrumbItem[]> {
  const data = await apiRequest<BreadcrumbItem[] | { items?: BreadcrumbItem[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/breadcrumbs`,
    { signal },
  )
  return unwrapList(data)
}

export async function createFolder(
  spaceId: string,
  payload: { parentId?: string; name: string },
): Promise<SpaceNode> {
  const node = await apiRequest<SpaceNode>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/folders`, {
    method: 'POST',
    body: payload,
  })
  return normalizeNode(node)
}

export async function createFile(
  spaceId: string,
  payload: {
    parentId?: string
    name: string
    blobHash?: string
    content?: string
    mimeType?: string
    changeNote?: string
    tags?: string[]
  },
): Promise<SpaceNode> {
  const node = await apiRequest<SpaceNode>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/files`, {
    method: 'POST',
    body: payload,
  })
  return normalizeNode(node)
}

export async function readNodeTextContent(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<{ content: string; versionNo?: number; currentVersionNo?: number; mimeType?: string }> {
  const res = await apiRequest<{
    content: string
    versionNo?: number
    currentVersionNo?: number
    mimeType?: string
  }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/content`,
    {
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
  const ver = res.currentVersionNo ?? res.versionNo
  return { ...res, versionNo: ver, currentVersionNo: ver }
}

export async function updateFileContent(
  spaceId: string,
  nodeId: string,
  payload: {
    baseVersionNo?: number
    blobHash?: string
    content?: string
    mimeType?: string
    changeNote?: string
    idempotencyKey?: string
  },
): Promise<SpaceNode> {
  const { idempotencyKey, ...bodyPayload } = payload
  const headers: Record<string, string> | undefined = idempotencyKey
    ? { 'Idempotency-Key': idempotencyKey }
    : undefined
  const node = await apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/content`,
    {
      method: 'PUT',
      headers,
      body: bodyPayload,
    },
  )
  return normalizeNode(node)
}

export const updateNodeContent = updateFileContent

export async function updateNode(
  spaceId: string,
  nodeId: string,
  payload: {
    name?: string
    parentId?: string
    tags?: string[]
    ownerAccountId?: string
    lifecycleStatus?: LifecycleStatus | ''
    effectiveAt?: string | null
    reviewCycleDays?: number
    customProperties?: Record<string, unknown>
  },
): Promise<SpaceNode> {
  const node = await apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
    {
      method: 'PATCH',
      body: payload,
    },
  )
  return normalizeNode(node)
}

export async function copyNode(
  spaceId: string,
  nodeId: string,
  payload: { targetParentId?: string; name?: string },
): Promise<SpaceNode> {
  const node = await apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/copy`,
    {
      method: 'POST',
      body: payload,
    },
  )
  return normalizeNode(node)
}

export async function pinNode(spaceId: string, nodeId: string, pinned: boolean): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/pin`,
    { method: pinned ? 'PUT' : 'DELETE' },
  )
}

export async function deleteNodeToTrash(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
    { method: 'DELETE' },
  )
}

export async function listSpaceTrash(
  spaceId: string,
  params?: { page?: number; pageSize?: number; signal?: AbortSignal },
): Promise<{ items: SpaceNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceNode[] | { items?: SpaceNode[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash`,
    {
      query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 50 },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data).map(normalizeNode), page: res.page }
}

export async function restoreTrashNode(spaceId: string, nodeId: string): Promise<SpaceNode> {
  const node = await apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/${encodeURIComponent(nodeId)}/restore`,
    { method: 'POST' },
  )
  return normalizeNode(node)
}

export async function purgeTrashNode(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/${encodeURIComponent(nodeId)}`,
    { method: 'DELETE' },
  )
}

export async function listSpaceLocks(
  spaceId: string,
  signal?: AbortSignal,
): Promise<Array<{ nodeId: string; holderAccountId: string; holderName?: string; kind: string; expiresAt: string }>> {
  const res = await apiRequest<
    | Array<{ nodeId: string; holderAccountId: string; holderName?: string; kind: string; expiresAt: string }>
    | { items?: Array<{ nodeId: string; holderAccountId: string; holderName?: string; kind: string; expiresAt: string }> }
  >(`/api/v1/spaces/${encodeURIComponent(spaceId)}/locks`, { signal })
  return unwrapList(res)
}

export async function createDownloadSession(
  spaceId: string,
  nodeId: string,
): Promise<{ url: string; expiresAt?: string }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/download-session`,
    { method: 'POST' },
  )
}

export async function createPreviewSession(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; purpose?: 'view' | 'embed'; signal?: AbortSignal },
): Promise<{ url: string; expiresAt?: string; mimeType?: string }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview-session`,
    {
      method: 'POST',
      query: {
        versionNo: options?.versionNo,
        purpose: options?.purpose,
      },
      signal: options?.signal,
    },
  )
}

export interface CreateSpaceSharePayload {
  nodeId: string
  mode?: 'preview_only' | 'preview_and_download'
  accessScope?: 'internal' | 'public'
  attachmentNodeIds?: string[]
  documentVersionNo?: number
  password?: string
  expiresAt?: string
  maxViews?: number
  /** @deprecated Legacy alias normalized to `mode`; never emitted on the wire */
  permission?: string
  /** @deprecated Legacy alias normalized to `expiresAt`; never emitted on the wire */
  expiresInDays?: number
  /** @deprecated Legacy alias normalized to `mode`; never emitted on the wire */
  allowDownload?: boolean
}

export async function createSpaceShare(
  spaceId: string,
  payload: CreateSpaceSharePayload,
): Promise<{ shareId: string; token: string; url?: string }> {
  const mode =
    payload.mode ??
    (payload.allowDownload === true
      ? 'preview_and_download'
      : payload.allowDownload === false || payload.permission === 'viewer'
        ? 'preview_only'
        : undefined)
  const expiresAt =
    payload.expiresAt ??
    (typeof payload.expiresInDays === 'number' && payload.expiresInDays > 0
      ? new Date(Date.now() + payload.expiresInDays * 86_400_000).toISOString()
      : undefined)

  const body: {
    nodeId: string
    mode?: 'preview_only' | 'preview_and_download'
    accessScope?: 'internal' | 'public'
    attachmentNodeIds?: string[]
    documentVersionNo?: number
    password?: string
    expiresAt?: string
    maxViews?: number
  } = {
    nodeId: payload.nodeId,
  }
  if (mode) body.mode = mode
  if (payload.accessScope) body.accessScope = payload.accessScope
  if (payload.attachmentNodeIds && payload.attachmentNodeIds.length > 0) {
    body.attachmentNodeIds = payload.attachmentNodeIds
  }
  if (typeof payload.documentVersionNo === 'number') {
    body.documentVersionNo = payload.documentVersionNo
  }
  if (payload.password) body.password = payload.password
  if (expiresAt) body.expiresAt = expiresAt
  if (typeof payload.maxViews === 'number') body.maxViews = payload.maxViews

  return apiRequest(`/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`, {
    method: 'POST',
    body,
  })
}
