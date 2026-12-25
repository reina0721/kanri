import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { NodeVersion, SpaceNode, SpaceRevision, VersionDiffPayload } from '@kanri/contracts-sdk'

export async function listNodeVersions(
  spaceId: string,
  nodeId: string,
  params?: { page?: number; pageSize?: number },
): Promise<{ items: NodeVersion[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<NodeVersion[] | { items?: NodeVersion[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/versions`,
    { query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 30 } },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function diffNodeVersions(
  spaceId: string,
  nodeId: string,
  fromVersion: number,
  toVersion: number,
): Promise<VersionDiffPayload> {
  return apiRequest<VersionDiffPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/versions/diff`,
    { query: { from: fromVersion, to: toVersion } },
  )
}

export async function restoreNodeVersion(
  spaceId: string,
  nodeId: string,
  versionNo: number,
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/versions/${versionNo}/restore`,
    { method: 'POST' },
  )
}

export async function listSpaceRevisions(
  spaceId: string,
  params?: { page?: number; pageSize?: number },
): Promise<{ items: SpaceRevision[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceRevision[] | { items?: SpaceRevision[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/revisions`,
    { query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 30 } },
  )
  return { items: unwrapList(res.data), page: res.page }
}
