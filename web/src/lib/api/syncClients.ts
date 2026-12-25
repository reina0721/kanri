import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type {
  OfflineSession,
  PATScopeInfo,
  PersonalAccessToken,
  SyncBatch,
  SyncClient,
  Team,
} from '@kanri/contracts-sdk'

export async function listMyPATs(): Promise<PersonalAccessToken[]> {
  const data = await apiRequest<{ items?: PersonalAccessToken[] } | PersonalAccessToken[]>(
    '/api/v1/me/tokens',
  )
  return unwrapList(data)
}

export async function listPATScopes(signal?: AbortSignal): Promise<PATScopeInfo[]> {
  const data = await apiRequest<{ scopes?: PATScopeInfo[] } | PATScopeInfo[]>(
    '/api/v1/pats/scopes',
    { signal },
  )
  if (Array.isArray(data)) return data
  return data?.scopes ?? []
}

export async function createMyPAT(payload: {
  name: string
  scopes: string[]
  expiresInDays?: number
}): Promise<{ item: PersonalAccessToken; token: string }> {
  return apiRequest('/api/v1/me/tokens', {
    method: 'POST',
    body: payload,
  })
}

export async function revokeMyPAT(tokenId: string): Promise<void> {
  await apiRequest(`/api/v1/me/tokens/${encodeURIComponent(tokenId)}`, {
    method: 'DELETE',
  })
}

export async function listMySyncClients(): Promise<SyncClient[]> {
  const data = await apiRequest<{ items?: SyncClient[] } | SyncClient[]>('/api/v1/sync/clients')
  return unwrapList(data)
}

export async function revokeMySyncClient(clientId: string): Promise<void> {
  await apiRequest(`/api/v1/sync/clients/${encodeURIComponent(clientId)}`, {
    method: 'DELETE',
  })
}

export async function listSpaceSyncBatches(
  spaceId: string,
  params?: { page?: number; pageSize?: number },
): Promise<{ items: SyncBatch[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<{ items?: SyncBatch[] } | SyncBatch[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/sync/batches`,
    { query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 20 } },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function rollbackSyncBatch(
  spaceId: string,
  batchId: string,
): Promise<{ batchId: string; spaceId: string; originalRevisionNo: number; rollbackRevisionNo: number }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/sync/batches/${encodeURIComponent(batchId)}/rollback`,
    { method: 'POST' },
  )
}

export async function listTeams(params?: { page?: number; pageSize?: number }): Promise<Team[]> {
  const res = await apiRequestWithMeta<Team[] | { items?: Team[] }>('/api/v1/teams', {
    query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 100 },
  })
  return unwrapList(res.data)
}

export async function listOfflineSessions(signal?: AbortSignal): Promise<OfflineSession[]> {
  const data = await apiRequest<{ sessions?: OfflineSession[] } | OfflineSession[]>(
    '/api/v1/sync/offline-sessions',
    { signal },
  )
  if (Array.isArray(data)) return data
  return data?.sessions ?? []
}

export async function revokeOfflineSession(sessionId: string): Promise<void> {
  await apiRequest(`/api/v1/sync/offline-sessions/${encodeURIComponent(sessionId)}`, {
    method: 'DELETE',
  })
}
