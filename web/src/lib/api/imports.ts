import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './client'
import { uploadBlobWithDedup } from './storage'

export type ImportSourceFormat = 'markdown_zip' | 'notion' | 'confluence'
export type ImportConflictPolicy = 'rename' | 'skip' | 'overwrite'

export interface ImportJobReport {
  totalFiles?: number
  createdFolders?: number
  createdDocs?: number
  updatedDocs?: number
  skippedFiles?: number
  rewrittenLinks?: number
  warnings?: string[]
  errors?: string[]
}

export interface SpaceImportJob {
  importId: string
  spaceId: string
  parentId?: string
  format: ImportSourceFormat | string
  sourceBlobHash: string
  sourceFilename: string
  conflictPolicy: ImportConflictPolicy | string
  actorAccountId?: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled' | string
  stage?: string
  progressPct: number
  jobId?: string
  report?: ImportJobReport
  lastError?: string
  createdAt?: string
  updatedAt?: string
  finishedAt?: string
}

export async function listSpaceImportJobs(
  spaceId: string,
  page = 1,
  pageSize = 20,
): Promise<{ items: SpaceImportJob[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceImportJob[] | { items?: SpaceImportJob[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/imports`,
    { query: { page, pageSize } },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function createSpaceImportJob(
  spaceId: string,
  payload: {
    format: ImportSourceFormat
    parentId?: string
    blobHash: string
    filename: string
    conflictPolicy?: ImportConflictPolicy
  },
): Promise<SpaceImportJob> {
  return apiRequest<SpaceImportJob>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/imports`,
    { method: 'POST', body: payload },
  )
}

export async function getSpaceImportJob(
  spaceId: string,
  importId: string,
): Promise<SpaceImportJob> {
  return apiRequest<SpaceImportJob>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/imports/${encodeURIComponent(importId)}`,
  )
}

export async function cancelSpaceImportJob(
  spaceId: string,
  importId: string,
): Promise<SpaceImportJob> {
  return apiRequest<SpaceImportJob>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/imports/${encodeURIComponent(importId)}/cancel`,
    { method: 'POST', body: {} },
  )
}

export async function uploadImportArchiveAndStart(params: {
  spaceId: string
  parentId?: string
  file: File
  format: ImportSourceFormat
  conflictPolicy: ImportConflictPolicy
  onUploadProgress?: (pct: number) => void
  signal?: AbortSignal
}): Promise<SpaceImportJob> {
  const uploaded = await uploadBlobWithDedup(params.file, {
    onProgress: (pct) => params.onUploadProgress?.(pct),
    signal: params.signal,
  })
  return createSpaceImportJob(params.spaceId, {
    format: params.format,
    parentId: params.parentId,
    blobHash: uploaded.sha256,
    filename: params.file.name,
    conflictPolicy: params.conflictPolicy,
  })
}
