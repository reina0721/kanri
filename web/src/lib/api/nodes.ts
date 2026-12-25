import { markLocalSpaceMutation } from '@/stores/realtime'
import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type {
  BatchOpResult,
  BreadcrumbItem,
  DownloadSessionPayload,
  LifecycleStatus,
  PreviewSessionPayload,
  PropertyFieldDef,
  ReviewDueItem,
  SpaceNode,
  SpacePropertySchema,
  TextContentPayload,
  ZipArchiveSession,
} from '@kanri/contracts-sdk'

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
  return { items: unwrapList(res.data), page: res.page }
}

export async function getNode(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
    { signal },
  )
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
  markLocalSpaceMutation(spaceId)
  return apiRequest<SpaceNode>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/folders`, {
    method: 'POST',
    body: payload,
  })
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
  markLocalSpaceMutation(spaceId)
  return apiRequest<SpaceNode>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/files`, {
    method: 'POST',
    body: payload,
  })
}

export async function readNodeTextContent(
  spaceId: string,
  nodeId: string,
  options?: AbortSignal | { versionNo?: number; signal?: AbortSignal },
): Promise<TextContentPayload> {
  const opts =
    options && 'aborted' in options ? { signal: options } : (options ?? {})
  return apiRequest<TextContentPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/content`,
    {
      query: opts.versionNo ? { versionNo: opts.versionNo } : undefined,
      signal: opts.signal,
    },
  )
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
  },
): Promise<SpaceNode> {
  markLocalSpaceMutation(spaceId, nodeId)
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/content`,
    {
      method: 'PUT',
      body: payload,
    },
  )
}

export interface UpdateNodePayload {
  name?: string
  parentId?: string
  tags?: string[]
  ownerAccountId?: string
  lifecycleStatus?: LifecycleStatus | ''
  effectiveAt?: string | null
  reviewCycleDays?: number
  customProperties?: Record<string, unknown>
}

export async function updateNode(
  spaceId: string,
  nodeId: string,
  payload: UpdateNodePayload,
): Promise<SpaceNode> {
  markLocalSpaceMutation(spaceId, nodeId)
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
    {
      method: 'PATCH',
      body: payload,
    },
  )
}

export async function copyFileNode(
  spaceId: string,
  nodeId: string,
  payload: { targetParentId?: string; name?: string },
): Promise<SpaceNode> {
  markLocalSpaceMutation(spaceId)
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/copy`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function deleteNodeToTrash(spaceId: string, nodeId: string): Promise<void> {
  markLocalSpaceMutation(spaceId, nodeId)
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
    { method: 'DELETE' },
  )
}

export async function createPreviewSession(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; purpose?: 'view' | 'embed'; signal?: AbortSignal },
): Promise<PreviewSessionPayload> {
  const query: Record<string, string | number> = {}
  if (options?.versionNo) query.versionNo = options.versionNo
  if (options?.purpose) query.purpose = options.purpose
  return apiRequest<PreviewSessionPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview-session`,
    {
      method: 'POST',
      query: Object.keys(query).length > 0 ? query : undefined,
      signal: options?.signal,
    },
  )
}

export async function createDownloadSession(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<DownloadSessionPayload> {
  return apiRequest<DownloadSessionPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/download-session`,
    {
      method: 'POST',
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
}

export async function createPDFExportSession(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<DownloadSessionPayload> {
  return apiRequest<DownloadSessionPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/export-pdf-session`,
    {
      method: 'POST',
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
}

// --- Batch Operations & Streaming ZIP ---

export async function batchMoveNodes(
  spaceId: string,
  payload: { nodeIds: string[]; targetParentId?: string; moveToRoot?: boolean },
): Promise<BatchOpResult> {
  markLocalSpaceMutation(spaceId)
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/batch/move`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function batchCopyNodes(
  spaceId: string,
  payload: { nodeIds: string[]; targetParentId?: string },
): Promise<BatchOpResult> {
  markLocalSpaceMutation(spaceId)
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/batch/copy`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function batchDeleteNodes(
  spaceId: string,
  nodeIds: string[],
): Promise<BatchOpResult> {
  markLocalSpaceMutation(spaceId)
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/batch/delete`,
    {
      method: 'POST',
      body: { nodeIds },
    },
  )
}

export async function batchUpdateTags(
  spaceId: string,
  payload: {
    nodeIds: string[]
    addTags?: string[]
    removeTags?: string[]
    tags?: string[]
  },
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/batch/tags`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function createZipArchiveSession(
  spaceId: string,
  payload: { nodeIds: string[]; archiveName?: string },
): Promise<ZipArchiveSession> {
  return apiRequest<ZipArchiveSession>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/archives/zip`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

// --- Structured Metadata & Reviews ---

export async function getSpacePropertySchema(
  spaceId: string,
  signal?: AbortSignal,
): Promise<SpacePropertySchema> {
  return apiRequest<SpacePropertySchema>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/property-schema`,
    { signal },
  )
}

export async function putSpacePropertySchema(
  spaceId: string,
  fields: PropertyFieldDef[],
): Promise<SpacePropertySchema> {
  return apiRequest<SpacePropertySchema>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/property-schema`,
    {
      method: 'PUT',
      body: { fields },
    },
  )
}

export async function markNodeReviewed(
  spaceId: string,
  nodeId: string,
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/review`,
    { method: 'POST' },
  )
}

export async function listMyDueReviews(
  days?: number,
  signal?: AbortSignal,
): Promise<ReviewDueItem[]> {
  const data = await apiRequest<ReviewDueItem[] | { items?: ReviewDueItem[] }>(
    '/api/v1/me/reviews-due',
    {
      query: days !== undefined ? { days } : undefined,
      signal,
    },
  )
  return unwrapList(data)
}

// --- Feishu Workspace Extensions: Shortcuts, Transfer, Reorder & Pin ---

export async function createShortcut(
  spaceId: string,
  payload: {
    parentId?: string
    targetSpaceId: string
    targetNodeId: string
    name?: string
  },
): Promise<SpaceNode> {
  markLocalSpaceMutation(spaceId)
  return apiRequest<SpaceNode>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/shortcuts`, {
    method: 'POST',
    body: payload,
  })
}

export async function transferNodeToSpace(
  spaceId: string,
  nodeId: string,
  payload: {
    targetSpaceId: string
    targetParentId?: string
    mode?: 'copy' | 'move'
  },
): Promise<SpaceNode> {
  markLocalSpaceMutation(spaceId, nodeId)
  markLocalSpaceMutation(payload.targetSpaceId)
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/transfer`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function reorderNode(
  spaceId: string,
  payload: {
    nodeId: string
    parentId?: string
    sortRank: string
  },
): Promise<SpaceNode> {
  markLocalSpaceMutation(spaceId, payload.nodeId)
  return apiRequest<SpaceNode>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/reorder`, {
    method: 'POST',
    body: payload,
  })
}

export async function pinNode(spaceId: string, nodeId: string): Promise<SpaceNode> {
  markLocalSpaceMutation(spaceId, nodeId)
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/pin`,
    {
      method: 'PUT',
      body: {},
    },
  )
}

export async function unpinNode(spaceId: string, nodeId: string): Promise<SpaceNode> {
  markLocalSpaceMutation(spaceId, nodeId)
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/pin`,
    {
      method: 'DELETE',
    },
  )
}
