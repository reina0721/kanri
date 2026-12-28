import { apiRequest, apiRequestWithMeta, resolveApiUrl } from './client'
import type { OpenAPIComponents, PageMeta } from './types'

export type FeedbackAttachmentRef = OpenAPIComponents['schemas']['FeedbackAttachment']
export type FeedbackAttachmentInput = OpenAPIComponents['schemas']['FeedbackAttachmentInput']
export type FeedbackClientContext = OpenAPIComponents['schemas']['FeedbackClientContext']
export type FeedbackItem = OpenAPIComponents['schemas']['FeedbackItem']
export type FeedbackReply = OpenAPIComponents['schemas']['FeedbackReply']
export type FeedbackDetail = OpenAPIComponents['schemas']['FeedbackDetail']
export type CreateFeedbackPayload = OpenAPIComponents['schemas']['CreateFeedbackRequest']
export type AddFeedbackReplyPayload = OpenAPIComponents['schemas']['AddFeedbackReplyRequest']

export async function createFeedback(payload: CreateFeedbackPayload): Promise<FeedbackItem> {
  return apiRequest<FeedbackItem>('/api/v1/feedback', {
    method: 'POST',
    body: payload,
  })
}

export async function listMyFeedback(params?: {
  status?: string
  category?: string
  q?: string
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

export async function uploadBlobQuick(file: File): Promise<{
  sha256: string
  sizeBytes: number
  mimeType: string
}> {
  const { sha256 } = await import('hash-wasm')
  const buffer = await file.arrayBuffer()
  const digest = await sha256(new Uint8Array(buffer))
  const mimeType = file.type || 'application/octet-stream'

  const session = await apiRequest<{
    alreadyExists?: boolean
    blob?: { sha256: string; sizeBytes: number; mimeType: string }
    uploadId?: string
    uploadGrant?: { url: string; method?: string; headers?: Record<string, string> }
  }>('/api/v1/storage/uploads', {
    method: 'POST',
    body: {
      expectedSha256: digest,
      sizeBytes: file.size,
      mimeType,
      filename: file.name,
    },
  })

  if (session.alreadyExists && session.blob) {
    return session.blob
  }

  if (session.uploadGrant?.url) {
    const grantUrl = session.uploadGrant.url
    const putRes = await fetch(resolveApiUrl(grantUrl), {
      method: session.uploadGrant.method || 'PUT',
      headers: {
        'Content-Type': mimeType,
        ...(session.uploadGrant.headers ?? {}),
      },
      body: buffer,
      credentials: /^https?:\/\//i.test(grantUrl) ? 'omit' : 'include',
    })
    if (!putRes.ok) {
      throw new Error(`Upload failed (${putRes.status})`)
    }
  }

  if (session.uploadId) {
    const completed = await apiRequest<{ sha256?: string; sizeBytes?: number; mimeType?: string }>(
      `/api/v1/storage/uploads/${encodeURIComponent(session.uploadId)}/complete`,
      {
        method: 'POST',
        body: {},
      },
    )
    return {
      sha256: completed.sha256 || digest,
      sizeBytes: completed.sizeBytes ?? file.size,
      mimeType: completed.mimeType || mimeType,
    }
  }

  return { sha256: digest, sizeBytes: file.size, mimeType }
}
