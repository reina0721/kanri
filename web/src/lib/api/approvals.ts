import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import type { ApprovalDiffPayload, ApprovalRequest, StageSpec } from '@kanri/contracts-sdk'

export type MyApprovalRole = 'pending_my_review' | 'submitted' | 'all'

export interface SubmitApprovalPayload {
  nodeId?: string
  parentId?: string
  targetName?: string
  baseVersionNo?: number
  draftBlobHash?: string
  content?: string
  mimeType?: string
  title?: string
  changeNote?: string
  reviewerAccountIds?: string[]
  requiredApprovals?: number
  stages?: StageSpec[]
}

export async function listMyApprovals(params?: {
  role?: MyApprovalRole
  status?: string
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: ApprovalRequest[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<ApprovalRequest[] | { items?: ApprovalRequest[] }>(
    '/api/v1/me/approvals',
    {
      query: {
        role: params?.role,
        status: params?.status,
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 30,
      },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function listSpaceApprovals(
  spaceId: string,
  params?: {
    status?: string
    nodeId?: string
    page?: number
    pageSize?: number
    signal?: AbortSignal
  },
): Promise<{ items: ApprovalRequest[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<ApprovalRequest[] | { items?: ApprovalRequest[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals`,
    {
      query: {
        status: params?.status,
        nodeId: params?.nodeId,
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 30,
      },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function submitDocumentApproval(
  spaceId: string,
  payload: SubmitApprovalPayload,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function getDocumentApproval(
  spaceId: string,
  requestId: string,
  signal?: AbortSignal,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}`,
    { signal },
  )
}

export async function diffDocumentApproval(
  spaceId: string,
  requestId: string,
  signal?: AbortSignal,
): Promise<ApprovalDiffPayload> {
  return apiRequest<ApprovalDiffPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/diff`,
    { signal },
  )
}

export async function approveDocumentApproval(
  spaceId: string,
  requestId: string,
  reviewNote?: string,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/approve`,
    {
      method: 'POST',
      body: reviewNote ? { reviewNote } : {},
    },
  )
}

export async function rejectDocumentApproval(
  spaceId: string,
  requestId: string,
  reviewNote?: string,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/reject`,
    {
      method: 'POST',
      body: reviewNote ? { reviewNote } : {},
    },
  )
}

export async function withdrawDocumentApproval(
  spaceId: string,
  requestId: string,
  reviewNote?: string,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/withdraw`,
    {
      method: 'POST',
      body: reviewNote ? { reviewNote } : {},
    },
  )
}

export async function delegateDocumentApproval(
  spaceId: string,
  requestId: string,
  payload: {
    fromAccountId?: string
    toAccountId: string
    reason?: string
  },
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/delegate`,
    {
      method: 'POST',
      body: payload,
    },
  )
}
