import { apiRequest } from './client'
import type {
  CommentAttachmentInput,
  CommentStatus,
  CommentStreamGrant,
  NodeComment,
} from '@kanri/contracts-sdk'

export async function listNodeComments(
  spaceId: string,
  nodeId: string,
  params?: {
    versionNo?: number
    status?: CommentStatus | ''
    page?: number
    pageSize?: number
    signal?: AbortSignal
  },
): Promise<{ items: NodeComment[]; total: number }> {
  const res = await apiRequest<{ items?: NodeComment[]; total?: number }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments`,
    {
      query: {
        versionNo: params?.versionNo && params.versionNo > 0 ? params.versionNo : undefined,
        status: params?.status || undefined,
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 100,
      },
      signal: params?.signal,
    },
  )
  return {
    items: Array.isArray(res?.items) ? res.items : [],
    total: typeof res?.total === 'number' ? res.total : (res?.items?.length ?? 0),
  }
}

export async function createNodeComment(
  spaceId: string,
  nodeId: string,
  payload: {
    body: string
    attachments?: CommentAttachmentInput[]
    versionNo?: number
    parentCommentId?: string
    anchorType?: string
    anchorRef?: string
    anchorRelStart?: string
    anchorRelEnd?: string
  },
): Promise<NodeComment> {
  return apiRequest<NodeComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function updateNodeComment(
  spaceId: string,
  nodeId: string,
  commentId: string,
  body: string,
): Promise<NodeComment> {
  return apiRequest<NodeComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}`,
    {
      method: 'PATCH',
      body: { body },
    },
  )
}

export async function deleteNodeComment(
  spaceId: string,
  nodeId: string,
  commentId: string,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}`,
    {
      method: 'DELETE',
    },
  )
}

export async function resolveNodeComment(
  spaceId: string,
  nodeId: string,
  commentId: string,
): Promise<NodeComment> {
  return apiRequest<NodeComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}/resolve`,
    {
      method: 'POST',
    },
  )
}

export async function reopenNodeComment(
  spaceId: string,
  nodeId: string,
  commentId: string,
): Promise<NodeComment> {
  return apiRequest<NodeComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}/reopen`,
    {
      method: 'POST',
    },
  )
}

export async function createCommentAttachmentPreviewSession(
  spaceId: string,
  nodeId: string,
  commentId: string,
  blobHash: string,
): Promise<CommentStreamGrant> {
  return apiRequest<CommentStreamGrant>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}/attachments/${encodeURIComponent(blobHash)}/preview-session`,
    {
      method: 'POST',
    },
  )
}

export async function createCommentAttachmentDownloadSession(
  spaceId: string,
  nodeId: string,
  commentId: string,
  blobHash: string,
): Promise<CommentStreamGrant> {
  return apiRequest<CommentStreamGrant>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}/attachments/${encodeURIComponent(blobHash)}/download-session`,
    {
      method: 'POST',
    },
  )
}
