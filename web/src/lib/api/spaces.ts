import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { Space, SpaceStorageUsage } from '@kanri/contracts-sdk'

export async function listSpaces(params?: {
  page?: number
  pageSize?: number
  includeArchived?: boolean
  kind?: 'team' | 'personal' | 'all'
}): Promise<{ items: Space[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<Space[] | { items?: Space[] }>('/api/v1/spaces', {
    query: {
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 100,
      includeArchived: params?.includeArchived ? 'true' : undefined,
      kind: params?.kind,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export async function getPersonalSpace(signal?: AbortSignal): Promise<Space> {
  return apiRequest<Space>('/api/v1/spaces/personal', { signal })
}

export interface SpaceCreatePolicy {
  canCreateSpace: boolean
  isAdminWriter: boolean
  allowTeamOwnersCreateSpaces: boolean
  allowCrossDepartmentSpaces?: boolean
  autoProvisionDepartmentSpaceRules: boolean
  defaultDepartmentMemberPreset: string
  defaultPublicAccessPreset?: string
  managedTeams: Array<{ teamId: string; name: string; kind: string; parentTeamId?: string }>
}

export interface InitialTeamGrantInput {
  teamId: string
  presetKey: string
  teamRoleScope?: 'any' | 'manager_and_above' | 'owner_only'
  includeSubteams?: boolean
}

export async function getSpaceCreatePolicy(signal?: AbortSignal): Promise<SpaceCreatePolicy> {
  return apiRequest<SpaceCreatePolicy>('/api/v1/spaces/create-policy', { signal })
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
  ownerTeamId?: string
  coOwnerTeamIds?: string[]
  ownerTeamMemberPreset?: string
  publicAccessPreset?: string
  sharedTeamGrants?: InitialTeamGrantInput[]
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
    uploadIgnorePatterns?: string
    uploadIgnorePresets?: string[]
    uploadIgnoreEnforced?: boolean
    ownerTeamId?: string
    coOwnerTeamIds?: string[]
    syncDepartmentAcl?: 'add_new' | 'replace_old' | 'none'
    ownerTeamMemberPreset?: string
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
