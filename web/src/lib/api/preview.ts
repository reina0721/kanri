import { apiRequest, resolveApiUrl } from './client'
import type {
  DocumentMeta,
  PreviewArtifactStatus,
  SlidesMeta,
  SpreadsheetMeta,
  SpreadsheetRowsPage,
} from '@kanri/contracts-sdk'

export async function getNodePreviewStatus(
  spaceId: string,
  nodeId: string,
  options?: AbortSignal | { versionNo?: number; signal?: AbortSignal },
): Promise<PreviewArtifactStatus> {
  const opts = options && 'aborted' in options ? { signal: options } : (options ?? {})
  return apiRequest<PreviewArtifactStatus>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/status`,
    {
      query: opts.versionNo ? { versionNo: opts.versionNo } : undefined,
      signal: opts.signal,
    },
  )
}

export async function triggerNodePreviewRender(
  spaceId: string,
  nodeId: string,
  force = false,
  options?: AbortSignal | { versionNo?: number; signal?: AbortSignal },
): Promise<PreviewArtifactStatus> {
  const opts = options && 'aborted' in options ? { signal: options } : (options ?? {})
  return apiRequest<PreviewArtifactStatus>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/render`,
    {
      method: 'POST',
      query: opts.versionNo ? { versionNo: opts.versionNo } : undefined,
      body: {
        ...(force ? { force: true } : {}),
        ...(opts.versionNo ? { versionNo: opts.versionNo } : {}),
      },
      signal: opts.signal,
    },
  )
}

export function getNodeThumbnailUrl(spaceId: string, nodeId: string): string {
  return resolveApiUrl(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/thumbnail`,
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
