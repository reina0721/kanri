import { apiRequest } from './client'

export type AccessRequestTier = 'viewer' | 'commenter' | 'download' | 'editor' | 'manager'
export type AccessRequestStatus = 'pending' | 'approved' | 'rejected' | 'cancelled'

export interface AccessRequestActorSummary {
  accountId: string
  uid?: number
  username?: string
  nickname?: string
  avatar?: string
  department?: string
}

export interface AccessRequestItem {
  requestId: string
  spaceId: string
  spaceName?: string
  targetKind: 'space' | 'node'
  targetId: string
  targetName?: string
  targetNodeKind?: string
  requesterAccountId: string
  requester?: AccessRequestActorSummary
  requestedTier: AccessRequestTier
  reason?: string
  status: AccessRequestStatus
  approverAccountIds: string[]
  grantedTier?: AccessRequestTier
  grantedRuleId?: string
  grantedExpiresAt?: string
  reviewerAccountId?: string
  reviewer?: AccessRequestActorSummary
  reviewNote?: string
  reviewedAt?: string
  remindCount: number
  lastRemindedAt?: string
  createdAt: string
  updatedAt: string
}

export interface AccessRequestProbe {
  spaceId: string
  spaceName?: string
  targetKind: 'space' | 'node'
  targetId: string
  targetName?: string
  targetNodeKind?: string
  currentCapabilities: string[]
  hasPreviewAccess: boolean
  hasEditAccess: boolean
  canRequest: boolean
  approverCount: number
  pendingRequest?: AccessRequestItem
}

export interface AccessRequestInboxPayload {
  items: AccessRequestItem[]
  total: number
  page: number
  pageSize: number
}

export async function probeAccessRequestTarget(
  spaceId: string,
  nodeId?: string,
  signal?: AbortSignal,
): Promise<AccessRequestProbe> {
  return apiRequest<AccessRequestProbe>('/api/v1/access-requests/probe', {
    query: { spaceId, nodeId: nodeId || undefined },
    signal,
  })
}

export async function createAccessRequest(payload: {
  spaceId: string
  nodeId?: string
  requestedTier: AccessRequestTier
  reason?: string
}): Promise<AccessRequestItem> {
  return apiRequest<AccessRequestItem>('/api/v1/access-requests', {
    method: 'POST',
    body: payload,
  })
}

export async function listAccessRequestInbox(params?: {
  scope?: 'review' | 'mine'
  status?: AccessRequestStatus
  spaceId?: string
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<AccessRequestInboxPayload> {
  return apiRequest<AccessRequestInboxPayload>('/api/v1/access-requests/inbox', {
    query: {
      scope: params?.scope,
      status: params?.status,
      spaceId: params?.spaceId,
      page: params?.page,
      pageSize: params?.pageSize,
    },
    signal: params?.signal,
  })
}

export async function approveAccessRequest(
  requestId: string,
  payload: {
    grantedTier?: AccessRequestTier
    expiresAt?: string
    inheritToChildren?: boolean
    reviewNote?: string
  } = {},
): Promise<AccessRequestItem> {
  return apiRequest<AccessRequestItem>(
    `/api/v1/access-requests/${encodeURIComponent(requestId)}/approve`,
    { method: 'POST', body: payload },
  )
}

export async function rejectAccessRequest(
  requestId: string,
  payload: { reviewNote?: string } = {},
): Promise<AccessRequestItem> {
  return apiRequest<AccessRequestItem>(
    `/api/v1/access-requests/${encodeURIComponent(requestId)}/reject`,
    { method: 'POST', body: payload },
  )
}

export async function remindAccessRequest(requestId: string): Promise<AccessRequestItem> {
  return apiRequest<AccessRequestItem>(
    `/api/v1/access-requests/${encodeURIComponent(requestId)}/remind`,
    { method: 'POST', body: {} },
  )
}
