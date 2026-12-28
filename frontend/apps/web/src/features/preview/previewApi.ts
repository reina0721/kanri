import { apiRequest, resolveApiUrl } from '@/lib/api/client'
import type {
  DocumentMeta,
  DownloadSessionPayload,
  PreviewArtifactStatus,
  PreviewSessionPayload,
  ShareAccessPayload,
  SlidesMeta,
  SpreadsheetMeta,
  SpreadsheetRowsPage,
} from './types'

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

export async function createNodePreviewSession(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; purpose?: 'view' | 'embed'; signal?: AbortSignal },
): Promise<PreviewSessionPayload> {
  const raw = await apiRequest<PreviewSessionPayload & { url?: string }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview-session`,
    {
      method: 'POST',
      query: {
        versionNo: options?.versionNo,
        purpose: options?.purpose,
      },
      signal: options?.signal,
    },
  )
  return {
    ...raw,
    streamUrl: raw.streamUrl || raw.url || '',
  }
}

export async function createNodeDownloadSession(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<DownloadSessionPayload> {
  const raw = await apiRequest<DownloadSessionPayload & { url?: string }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/download-session`,
    {
      method: 'POST',
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
  return {
    ...raw,
    downloadUrl: raw.downloadUrl || raw.url || '',
  }
}

export async function createNodeExportPdfSession(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<DownloadSessionPayload> {
  const raw = await apiRequest<DownloadSessionPayload & { url?: string }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/export-pdf-session`,
    {
      method: 'POST',
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
  return {
    ...raw,
    downloadUrl: raw.downloadUrl || raw.url || '',
  }
}

export async function getNodePreviewStatus(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<PreviewArtifactStatus> {
  return apiRequest<PreviewArtifactStatus>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/status`,
    {
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
}

export async function triggerNodePreviewRender(
  spaceId: string,
  nodeId: string,
  force = false,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<PreviewArtifactStatus> {
  return apiRequest<PreviewArtifactStatus>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/render`,
    {
      method: 'POST',
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      body: {
        ...(force ? { force: true } : {}),
        ...(options?.versionNo ? { versionNo: options.versionNo } : {}),
      },
      signal: options?.signal,
    },
  )
}

export function getNodePreviewDocumentUrl(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; cacheKey?: string },
): string {
  const base = resolveApiUrl(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/document`,
  )
  const params = new URLSearchParams()
  if (options?.versionNo) params.set('versionNo', String(options.versionNo))
  if (options?.cacheKey) params.set('v', options.cacheKey)
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

export function getNodePreviewPageUrl(
  spaceId: string,
  nodeId: string,
  page: number,
  options?: { versionNo?: number; format?: 'auto' | 'pdf' | 'image' },
): string {
  const base = resolveApiUrl(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/pages/${page}`,
  )
  const params = new URLSearchParams()
  if (options?.versionNo) params.set('versionNo', String(options.versionNo))
  if (options?.format && options.format !== 'auto') params.set('format', options.format)
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

export async function getNodePreviewMeta(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<DocumentMeta> {
  return apiRequest<DocumentMeta>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/meta`,
    {
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
}

export async function getNodeSpreadsheetMeta(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<SpreadsheetMeta> {
  return apiRequest<SpreadsheetMeta>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/spreadsheet/meta`,
    {
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
}

export async function getNodeSpreadsheetRows(
  spaceId: string,
  nodeId: string,
  sheetIndex: number,
  options?: {
    offset?: number
    limit?: number
    q?: string
    filterCol?: number
    versionNo?: number
    signal?: AbortSignal
  },
): Promise<SpreadsheetRowsPage> {
  return apiRequest<SpreadsheetRowsPage>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/spreadsheet/sheets/${sheetIndex}/rows`,
    {
      query: {
        offset: options?.offset,
        limit: options?.limit,
        q: options?.q || undefined,
        filterCol:
          options?.filterCol !== undefined && options.filterCol >= 0
            ? options.filterCol
            : undefined,
        versionNo: options?.versionNo,
      },
      signal: options?.signal,
    },
  )
}

export async function getNodeSlidesMeta(
  spaceId: string,
  nodeId: string,
  options?: { versionNo?: number; signal?: AbortSignal },
): Promise<SlidesMeta> {
  return apiRequest<SlidesMeta>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/slides/meta`,
    {
      query: options?.versionNo ? { versionNo: options.versionNo } : undefined,
      signal: options?.signal,
    },
  )
}

export async function importBitableSpreadsheet(
  spaceId: string,
  nodeId: string,
  payload: { tableName?: string; fileName: string; contentBase64?: string; csvText?: string },
): Promise<{ fieldCount?: number; importedRows?: number }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/import`,
    { method: 'POST', body: payload },
  )
}

// --- Public Share Preview Endpoints ---

export async function accessShareLink(
  token: string,
  options?: { password?: string; viewToken?: string; openingId?: string; signal?: AbortSignal },
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(`/api/v1/shares/${encodeURIComponent(token)}/access`, {
    method: 'POST',
    body: {
      password: options?.password || undefined,
      viewToken: options?.viewToken || undefined,
      openingId: options?.openingId || undefined,
    },
    signal: options?.signal,
  })
}

export async function accessShareNode(
  token: string,
  nodeId: string,
  options?: { password?: string; viewToken?: string; signal?: AbortSignal },
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(
    `/api/v1/shares/${encodeURIComponent(token)}/nodes/${encodeURIComponent(nodeId)}/access`,
    {
      method: 'POST',
      body: {
        password: options?.password || undefined,
        viewToken: options?.viewToken || undefined,
      },
      signal: options?.signal,
    },
  )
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
  auth?: {
    nodeId?: string
    viewToken?: string
    password?: string
    format?: 'auto' | 'pdf' | 'image'
  },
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
  options?: SharePreviewAuth & {
    offset?: number
    limit?: number
    q?: string
    filterCol?: number
  },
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

export async function diagnoseStreamFailure(
  url: string,
  signal?: AbortSignal,
): Promise<string | null> {
  try {
    const res = await fetch(url, { method: 'HEAD', credentials: 'include', signal })
    if (res.status === 404) return 'HTTP 404'
    if (res.status === 401 || res.status === 403) return 'HTTP 403'
    if (res.ok) {
      const ct = res.headers.get('content-type')
      return ct ? `MIME ${ct}` : null
    }
    return `HTTP ${res.status}`
  } catch {
    return null
  }
}
