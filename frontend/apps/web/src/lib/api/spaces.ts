import { apiRequest, apiRequestWithMeta, unwrapList } from './client'
import type {
  PageMeta,
  Space,
  SpaceBlueprint,
  SpaceCreatePolicy,
  SpaceStorageUsage,
} from './types'

export async function listSpaces(params?: {
  page?: number
  pageSize?: number
  includeArchived?: boolean
  kind?: 'team' | 'personal' | 'all'
  signal?: AbortSignal
}): Promise<{ items: Space[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<Space[] | { items?: Space[] }>('/api/v1/spaces', {
    query: {
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 100,
      includeArchived: params?.includeArchived ? 'true' : undefined,
      kind: params?.kind,
    },
    signal: params?.signal,
  })
  return { items: unwrapList(res.data), page: res.page }
}

export async function getPersonalSpace(signal?: AbortSignal): Promise<Space> {
  return apiRequest<Space>('/api/v1/spaces/personal', { signal })
}

export async function getSpaceCreatePolicy(signal?: AbortSignal): Promise<SpaceCreatePolicy> {
  return apiRequest<SpaceCreatePolicy>('/api/v1/spaces/create-policy', { signal })
}

export async function listSpaceBlueprints(signal?: AbortSignal): Promise<SpaceBlueprint[]> {
  const data = await apiRequest<SpaceBlueprint[] | { items?: SpaceBlueprint[] }>(
    '/api/v1/space-blueprints',
    { signal },
  )
  return unwrapList(data)
}

export async function getSpace(spaceId: string, signal?: AbortSignal): Promise<Space> {
  return apiRequest<Space>(`/api/v1/spaces/${encodeURIComponent(spaceId)}`, { signal })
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
  ownerTeamId?: string
  coOwnerTeamIds?: string[]
  ownerTeamMemberPreset?: string
  publicAccessPreset?: string
  blueprintId?: string
}): Promise<Space> {
  return apiRequest<Space>('/api/v1/spaces', {
    method: 'POST',
    body: payload,
  })
}

export async function updateSpace(
  spaceId: string,
  payload: Record<string, unknown>,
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

export async function getSpaceRetentionStatus(
  spaceId: string,
  signal?: AbortSignal,
): Promise<{ legalHoldActive?: boolean; wormActive?: boolean; policies?: unknown[] }> {
  return apiRequest(`/api/v1/spaces/${encodeURIComponent(spaceId)}/retention/status`, { signal })
}
