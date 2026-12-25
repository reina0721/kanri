import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { BatchOpResult, SpaceNode } from '@kanri/contracts-sdk'

export async function listSpaceTrash(
  spaceId: string,
  params?: { page?: number; pageSize?: number },
): Promise<{ items: SpaceNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceNode[] | { items?: SpaceNode[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash`,
    { query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 50 } },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function restoreTrashNode(
  spaceId: string,
  nodeId: string,
  payload?: { targetParentId?: string; name?: string },
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/${encodeURIComponent(nodeId)}/restore`,
    {
      method: 'POST',
      body: payload ?? {},
    },
  )
}

export async function purgeTrashNode(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/${encodeURIComponent(nodeId)}`,
    { method: 'DELETE' },
  )
}

export async function batchRestoreTrash(
  spaceId: string,
  nodeIds: string[],
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/batch/restore`,
    {
      method: 'POST',
      body: { nodeIds },
    },
  )
}

export async function batchPurgeTrash(
  spaceId: string,
  nodeIds: string[],
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/batch/purge`,
    {
      method: 'POST',
      body: { nodeIds },
    },
  )
}
