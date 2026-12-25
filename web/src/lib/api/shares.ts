import { apiRequest, apiRequestWithMeta, resolveApiUrl, unwrapList, type PageMeta } from './client'
import type {
  AttachmentCandidate,
  PreviewArtifactStatus,
  ShareAccessPayload,
  ShareLink,
  SharePeekPayload,
  ShareTreeNode,
  SlidesMeta,
  SpreadsheetMeta,
  SpreadsheetRowsPage,
} from '@kanri/contracts-sdk'

export async function listSpaceShares(spaceId: string, nodeId?: string): Promise<ShareLink[]> {
  const items: ShareLink[] = []
  for (let page = 1; ; page++) {
    const res = await apiRequestWithMeta<ShareLink[] | { items?: ShareLink[] }>(
      `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`, { query: { nodeId, page } },
    )
    items.push(...unwrapList(res.data))
    if (!res.page?.hasMore) return items
  }
}

export async function createShareLink(
  spaceId: string,
  payload: {
    nodeId: string
    mode?: 'preview_only' | 'preview_and_download'
    accessScope?: 'internal' | 'public'
    password?: string
    expiresAt?: string
    maxViews?: number
    attachmentNodeIds?: string[]
    documentVersionNo?: number
  },
): Promise<ShareLink> {
  return apiRequest<ShareLink>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`, {
    method: 'POST',
    body: payload,
  })
}

export function getShareAttachmentCandidates(spaceId: string, nodeId: string) {
  return apiRequest<{ versionNo: number; items: AttachmentCandidate[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/share-attachments`,
  )
}

export function updateShareAttachments(spaceId: string, shareId: string, body: {
  attachmentNodeIds: string[]
  documentVersionNo: number
  expectedRevision: number
}) {
  return apiRequest<{ revision: number; attachmentNodeIds: string[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares/${encodeURIComponent(shareId)}/attachments`,
    { method: 'PUT', body },
  )
}

export async function revokeShareLink(spaceId: string, shareId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares/${encodeURIComponent(shareId)}`,
    { method: 'DELETE' },
  )
}

export async function peekShareLink(token: string): Promise<SharePeekPayload> {
  return apiRequest<SharePeekPayload>(`/api/v1/shares/${encodeURIComponent(token)}`)
}

export async function accessShareLink(
  token: string,
  password?: string,
  openingId?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(`/api/v1/shares/${encodeURIComponent(token)}/access`, {
    method: 'POST',
    body: { password, openingId },
  })
}

export async function listShareTree(
  token: string,
  payload?: { password?: string; viewToken?: string; parentId?: string; page?: number; pageSize?: number },
): Promise<{ items: ShareTreeNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<ShareTreeNode[] | { items?: ShareTreeNode[] }>(
    `/api/v1/shares/${encodeURIComponent(token)}/tree`,
    {
      method: 'POST',
      query: {
        page: payload?.page ?? 1,
        pageSize: payload?.pageSize ?? 100,
      },
      body: {
        password: payload?.password || undefined,
        viewToken: payload?.viewToken,
        parentId: payload?.parentId || undefined,
      },
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function accessShareNode(
  token: string,
  nodeId: string,
  password?: string,
  viewToken?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(
    `/api/v1/shares/${encodeURIComponent(token)}/nodes/${encodeURIComponent(nodeId)}/access`,
    {
      method: 'POST',
      body: { password, viewToken },
    },
  )
}

export function getShareArchiveZipUrl(token: string, password?: string): string {
  const base = resolveApiUrl(`/api/v1/shares/${encodeURIComponent(token)}/archive.zip`)
  if (!password) return base
  const qs = new URLSearchParams({ password }).toString()
  return `${base}?${qs}`
}

export interface SharePreviewAuth {
  nodeId?: string
  viewToken?: string
  password?: string
  signal?: AbortSignal
}

function shareAuthHeaders(auth?: SharePreviewAuth): Record<string, string> | undefined {
  const headers: Record<string, string> = {}
  if (auth?.viewToken) headers['X-Kanri-Share-View-Token'] = auth.viewToken
  if (auth?.password) headers['X-Kanri-Share-Password'] = auth.password
  return Object.keys(headers).length > 0 ? headers : undefined
}

export async function getSharePreviewStatus(
  token: string,
  auth?: SharePreviewAuth,
): Promise<PreviewArtifactStatus> {
  return apiRequest<PreviewArtifactStatus>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/status`,
    {
      query: auth?.nodeId ? { nodeId: auth.nodeId } : undefined,
      headers: shareAuthHeaders(auth),
      signal: auth?.signal,
    },
  )
}

export async function triggerSharePreviewRender(
  token: string,
  force = false,
  auth?: SharePreviewAuth,
): Promise<PreviewArtifactStatus> {
  return apiRequest<PreviewArtifactStatus>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/render`,
    {
      method: 'POST',
      body: {
        force: force || undefined,
        nodeId: auth?.nodeId || undefined,
        viewToken: auth?.viewToken || undefined,
        password: auth?.password || undefined,
      },
      headers: shareAuthHeaders(auth),
      signal: auth?.signal,
    },
  )
}

export function getSharePreviewDocumentUrl(
  token: string,
  auth?: { nodeId?: string; viewToken?: string; password?: string; cacheKey?: string },
): string {
  const base = resolveApiUrl(`/api/v1/shares/${encodeURIComponent(token)}/preview/document`)
  const params = new URLSearchParams()
  if (auth?.nodeId) params.set('nodeId', auth.nodeId)
  if (auth?.viewToken) params.set('viewToken', auth.viewToken)
  if (auth?.password) params.set('password', auth.password)
  if (auth?.cacheKey) params.set('v', auth.cacheKey)
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

export function getSharePreviewPageUrl(
  token: string,
  page: number,
  auth?: { nodeId?: string; viewToken?: string; password?: string; format?: 'auto' | 'pdf' | 'image' },
): string {
  const base = resolveApiUrl(`/api/v1/shares/${encodeURIComponent(token)}/preview/pages/${page}`)
  const params = new URLSearchParams()
  if (auth?.nodeId) params.set('nodeId', auth.nodeId)
  if (auth?.viewToken) params.set('viewToken', auth.viewToken)
  if (auth?.password) params.set('password', auth.password)
  if (auth?.format && auth.format !== 'auto') params.set('format', auth.format)
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

export async function getShareSpreadsheetMeta(
  token: string,
  auth?: SharePreviewAuth,
): Promise<SpreadsheetMeta> {
  return apiRequest<SpreadsheetMeta>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/spreadsheet/meta`,
    {
      query: auth?.nodeId ? { nodeId: auth.nodeId } : undefined,
      headers: shareAuthHeaders(auth),
      signal: auth?.signal,
    },
  )
}

export async function getShareSpreadsheetRows(
  token: string,
  sheetIndex: number,
  options?: SharePreviewAuth & { offset?: number; limit?: number; q?: string; filterCol?: number },
): Promise<SpreadsheetRowsPage> {
  return apiRequest<SpreadsheetRowsPage>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/spreadsheet/sheets/${sheetIndex}/rows`,
    {
      query: {
        nodeId: options?.nodeId,
        offset: options?.offset,
        limit: options?.limit,
        q: options?.q || undefined,
        filterCol:
          options?.filterCol !== undefined && options.filterCol >= 0
            ? options.filterCol
            : undefined,
      },
      headers: shareAuthHeaders(options),
      signal: options?.signal,
    },
  )
}

export async function getShareSlidesMeta(
  token: string,
  auth?: SharePreviewAuth,
): Promise<SlidesMeta> {
  return apiRequest<SlidesMeta>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/slides/meta`,
    {
      query: auth?.nodeId ? { nodeId: auth.nodeId } : undefined,
      headers: shareAuthHeaders(auth),
      signal: auth?.signal,
    },
  )
}
