import { apiRequest, apiRequestWithMeta, type PageMeta } from './client'
import type { components } from '@kanri/contracts-sdk/generated'

export type FeedbackAttachmentRef = components['schemas']['FeedbackAttachment']
export type FeedbackAttachmentInput = components['schemas']['FeedbackAttachmentInput']
export type FeedbackClientContext = components['schemas']['FeedbackClientContext']
export type FeedbackActorSummary = components['schemas']['FeedbackActorSummary']
export type FeedbackItem = components['schemas']['FeedbackItem']
export type FeedbackReply = components['schemas']['FeedbackReply']
export type FeedbackDetail = components['schemas']['FeedbackDetail']
export type FeedbackStreamGrant = components['schemas']['FeedbackStreamGrant']
export type CreateFeedbackPayload = components['schemas']['CreateFeedbackRequest']
export type AddFeedbackReplyPayload = components['schemas']['AddFeedbackReplyRequest']

export type FeedbackStatus = FeedbackItem['status']
export type FeedbackPriority = FeedbackItem['priority']

export async function createFeedback(
  payload: CreateFeedbackPayload,
): Promise<FeedbackItem> {
  return apiRequest<FeedbackItem>('/api/v1/feedback', {
    method: 'POST',
    body: payload,
  })
}

export async function listMyFeedback(params?: {
  status?: string
  category?: string
  q?: string
  sortBy?: 'createdAt' | 'updatedAt' | 'priority'
  sortOrder?: 'asc' | 'desc'
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: FeedbackItem[]; total: number; page?: PageMeta }> {
  const res = await apiRequestWithMeta<{ items?: FeedbackItem[]; total?: number }>(
    '/api/v1/feedback/mine',
    {
      query: {
        status: params?.status || undefined,
        category: params?.category || undefined,
        q: params?.q || undefined,
        sortBy: params?.sortBy || undefined,
        sortOrder: params?.sortOrder || undefined,
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 20,
      },
      signal: params?.signal,
    },
  )
  const items = Array.isArray(res.data?.items) ? res.data.items : []
  const total = typeof res.data?.total === 'number' ? res.data.total : items.length
  return { items, total, page: res.page }
}

export async function getMyFeedback(
  feedbackId: string,
  signal?: AbortSignal,
): Promise<FeedbackDetail> {
  return apiRequest<FeedbackDetail>(
    `/api/v1/feedback/mine/${encodeURIComponent(feedbackId)}`,
    { signal },
  )
}

export async function addMyFeedbackReply(
  feedbackId: string,
  payload: AddFeedbackReplyPayload,
): Promise<FeedbackReply> {
  return apiRequest<FeedbackReply>(
    `/api/v1/feedback/mine/${encodeURIComponent(feedbackId)}/replies`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function createMyFeedbackAttachmentPreviewSession(
  feedbackId: string,
  blobHash: string,
): Promise<FeedbackStreamGrant> {
  return apiRequest<FeedbackStreamGrant>(
    `/api/v1/feedback/mine/${encodeURIComponent(feedbackId)}/attachments/${encodeURIComponent(blobHash)}/preview-session`,
    {
      method: 'POST',
    },
  )
}

export async function createMyFeedbackAttachmentDownloadSession(
  feedbackId: string,
  blobHash: string,
): Promise<FeedbackStreamGrant> {
  return apiRequest<FeedbackStreamGrant>(
    `/api/v1/feedback/mine/${encodeURIComponent(feedbackId)}/attachments/${encodeURIComponent(blobHash)}/download-session`,
    {
      method: 'POST',
    },
  )
}
