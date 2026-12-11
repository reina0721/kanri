import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { Space, SpaceStorageUsage } from './types'

export async function listSpaces(params?: {
  page?: number
  pageSize?: number
  includeArchived?: boolean
}): Promise<{ items: Space[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<Space[] | { items?: Space[] }>('/api/v1/spaces', {
    query: {
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 100,
      includeArchived: params?.includeArchived ? 'true' : undefined,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export async function getSpace(spaceId: string): Promise<Space> {
  return apiRequest<Space>(`/api/v1/spaces/${encodeURIComponent(spaceId)}`)
}

export async function createSpace(payload: {
  slug: string
  name: string
  description?: string
  icon?: string
  trashRetentionDays?: number
  maxFileSizeBytes?: number
  watermarkEnabled?: boolean
  watermarkOnDownload?: boolean
  watermarkTemplate?: string
  defaultSensitivityLabelId?: string
  blueprintId?: string
}): Promise<Space> {
  return apiRequest<Space>('/api/v1/spaces', {
    method: 'POST',
    body: payload,
  })
}

export async function updateSpace(
  spaceId: string,
  payload: {
    name?: string
    description?: string
    icon?: string
    trashRetentionDays?: number
    maxFileSizeBytes?: number
    watermarkEnabled?: boolean
    watermarkOnDownload?: boolean
    watermarkTemplate?: string
    defaultSensitivityLabelId?: string | null
  },
): Promise<Space> {
  return apiRequest<Space>(`/api/v1/spaces/${encodeURIComponent(spaceId)}`, {
    method: 'PATCH',
    body: payload,
  })
}

export async function archiveSpace(spaceId: string): Promise<void> {
  await apiRequest(`/api/v1/spaces/${encodeURIComponent(spaceId)}`, {
    method: 'DELETE',
  })
}

export async function unarchiveSpace(spaceId: string): Promise<Space> {
  return apiRequest<Space>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/unarchive`, {
    method: 'POST',
  })
}

export async function getSpaceUsage(
  spaceId: string,
  signal?: AbortSignal,
): Promise<SpaceStorageUsage> {
  return apiRequest<SpaceStorageUsage>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/usage`, {
    signal,
  })
}
