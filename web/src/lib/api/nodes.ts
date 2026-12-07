import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type {
  BreadcrumbItem,
  DownloadSessionPayload,
  PreviewSessionPayload,
  SpaceNode,
  TextContentPayload,
} from './types'

export async function listTree(
  spaceId: string,
  params?: { parentId?: string; path?: string; page?: number; pageSize?: number },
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
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function getNode(spaceId: string, nodeId: string): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
  )
}

export async function getNodeBreadcrumbs(
  spaceId: string,
  nodeId: string,
): Promise<BreadcrumbItem[]> {
  const data = await apiRequest<BreadcrumbItem[] | { items?: BreadcrumbItem[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/breadcrumbs`,
  )
  return unwrapList(data)
}

export async function createFolder(
  spaceId: string,
  payload: { parentId?: string; name: string },
): Promise<SpaceNode> {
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
  return apiRequest<SpaceNode>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/files`, {
    method: 'POST',
    body: payload,
  })
}

export async function readNodeTextContent(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<TextContentPayload> {
  return apiRequest<TextContentPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/content`,
    { signal },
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
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/content`,
    {
      method: 'PUT',
      body: payload,
    },
  )
}

export async function updateNode(
  spaceId: string,
  nodeId: string,
  payload: { name?: string; parentId?: string; tags?: string[] },
): Promise<SpaceNode> {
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
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/copy`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function deleteNodeToTrash(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
    { method: 'DELETE' },
  )
}

export async function createPreviewSession(
  spaceId: string,
  nodeId: string,
): Promise<PreviewSessionPayload> {
  return apiRequest<PreviewSessionPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview-session`,
    { method: 'POST' },
  )
}

export async function createDownloadSession(
  spaceId: string,
  nodeId: string,
): Promise<DownloadSessionPayload> {
  return apiRequest<DownloadSessionPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/download-session`,
    { method: 'POST' },
  )
}
