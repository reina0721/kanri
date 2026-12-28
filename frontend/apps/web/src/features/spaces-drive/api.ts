import { createSHA256, type IHasher } from 'hash-wasm'
import pLimit from 'p-limit'
import i18next from '@/i18n'
import {
  apiRequest,
  apiRequestWithMeta,
  KanriApiError,
  resolveApiUrl,
  unwrapList,
  type ApiErrorBody,
} from '@/lib/api/client'
import type { LifecycleStatus, PageMeta, SpaceNode } from '@/lib/api/types'
import {
  inferBrowserMimeType,
  type BatchOpResult,
  type DocTemplateExtended,
  type ImportConflictPolicy,
  type ImportSourceFormat,
  type MyShareItemExtended,
  type PropertyFieldDef,
  type RecentNodeItemExtended,
  type ResolvedUserSummary,
  type SensitivityLabel,
  type SharedWithMeItemExtended,
  type SpaceImportJob,
  type SpaceNodeExtended,
  type SpacePropertySchema,
  type SpaceRetentionStatus,
  type SpaceStorageUsageDetailed,
  type TagFacetItem,
  type WebhookDelivery,
  type WebhookSubscription,
  type ZipArchiveSession,
} from './types'

// ---------------------------------------------------------------------------
// CAS Blob Storage & Resumable Multipart Upload API
// ---------------------------------------------------------------------------

export interface BlobMeta {
  sha256: string
  sizeBytes: number
  mimeType: string
  createdAt?: string
}

export interface UploadGrant {
  url: string
  method: string
  headers?: Record<string, string>
  expiresAt?: string
  fallbackGrant?: UploadGrant
}

export interface CompletedPart {
  partNumber: number
  etag: string
}

export interface UploadSession {
  alreadyExists: boolean
  blob?: BlobMeta
  uploadId?: string
  mode?: string
  uploadGrant?: UploadGrant
  fallbackGrant?: UploadGrant
  expiresAt?: string
}

export interface UploadSessionDetail {
  uploadId: string
  expectedSha256?: string
  sizeBytes: number
  mimeType: string
  mode: string
  status: string
  uploadedParts: CompletedPart[]
  expiresAt: string
  createdAt: string
}

const HASH_SLICE_BYTES = 4 * 1024 * 1024 // 4 MiB streaming slice
const SMALL_UPLOAD_BUFFER_MAX_BYTES = 4 * 1024 * 1024
const CHECK_BLOBS_CHUNK_SIZE = 400 // <= 400 hashes per batch
const MAX_HASHER_POOL_SIZE = 8
const DEFAULT_MAX_TRANSIENT_RETRIES = 3
const DEFAULT_RETRY_BASE_DELAY_MS = 250
const DEFAULT_MULTIPART_THRESHOLD = 16 * 1024 * 1024
const DEFAULT_PART_SIZE = 8 * 1024 * 1024
const DEFAULT_CONCURRENCY = 3

const sha256HasherPool: IHasher[] = []
const blockedDirectUploadOrigins = new Set<string>()

async function acquireSHA256Hasher(): Promise<IHasher> {
  const cached = sha256HasherPool.pop()
  if (cached) {
    cached.init()
    return cached
  }
  const fresh = await createSHA256()
  fresh.init()
  return fresh
}

function releaseSHA256Hasher(hasher: IHasher): void {
  if (sha256HasherPool.length < MAX_HASHER_POOL_SIZE) {
    sha256HasherPool.push(hasher)
  }
}

function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}

function isFileNotReadableError(err: unknown): boolean {
  return (
    (err instanceof DOMException && err.name === 'NotReadableError') ||
    (err instanceof Error && err.name === 'NotReadableError')
  )
}

function toFriendlyFileReadError(): Error {
  return new Error(
    i18next.t('upload.fileNotReadable', {
      ns: 'kanri',
      defaultValue:
        'Could not read the local file. It may have been moved, modified, or locked by another app.',
    }),
  )
}

function toFriendlyNetworkError(): Error {
  return new Error(
    i18next.t('upload.networkInterrupted', {
      ns: 'kanri',
      defaultValue:
        'Network connection was interrupted during upload. Check your connection and retry.',
    }),
  )
}

async function sleepWithAbort(ms: number, signal?: AbortSignal): Promise<void> {
  if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
  if (ms <= 0) return
  await new Promise<void>((resolve, reject) => {
    const onAbort = () => {
      clearTimeout(timer)
      reject(new DOMException('Aborted', 'AbortError'))
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

class StoragePolicyRejectionError extends Error {
  readonly isPolicyRejection = true
  readonly status: number
  readonly upstreamCode?: string

  constructor(message: string, status: number, upstreamCode?: string) {
    super(message)
    this.name = 'StoragePolicyRejectionError'
    this.status = status
    this.upstreamCode = upstreamCode
  }
}

function isStoragePolicyRejection(err: unknown): boolean {
  if (err instanceof StoragePolicyRejectionError) return true
  if (err instanceof KanriApiError) {
    return (
      err.status === 413 ||
      err.status === 507 ||
      err.code === 'blobs.size_exceeded' ||
      err.code === 'blobs.storage_policy_size_limit' ||
      err.code === 'blobs.storage_policy_min_size' ||
      err.code === 'blobs.storage_full' ||
      err.code === 'blobs.storage_access_denied'
    )
  }
  return false
}

function isTransientStatus(status: number | undefined): boolean {
  return status === 408 || status === 429 || status === 502 || status === 503 || status === 504
}

function isRetryableTransientError(err: unknown): boolean {
  if (isAbortError(err) || isStoragePolicyRejection(err) || isFileNotReadableError(err)) {
    return false
  }
  if (err instanceof KanriApiError) return isTransientStatus(err.status)
  if (err instanceof TypeError) return true
  if (err instanceof Error && 'transient' in err && Boolean((err as { transient?: boolean }).transient)) {
    return true
  }
  return false
}

async function runWithTransientRetry<T>(
  fn: () => Promise<T>,
  opts: { maxRetries?: number; baseDelayMs?: number; signal?: AbortSignal },
): Promise<T> {
  const maxRetries = Math.max(0, opts.maxRetries ?? DEFAULT_MAX_TRANSIENT_RETRIES)
  const baseDelayMs = Math.max(0, opts.baseDelayMs ?? DEFAULT_RETRY_BASE_DELAY_MS)
  let attempt = 0
  while (true) {
    if (opts.signal?.aborted) throw new DOMException('Aborted', 'AbortError')
    try {
      return await fn()
    } catch (err) {
      if (attempt >= maxRetries || !isRetryableTransientError(err)) throw err
      const backoff = baseDelayMs * 2 ** attempt
      const jitter =
        baseDelayMs > 0 ? Math.round(Math.random() * Math.min(100, baseDelayMs)) : 0
      attempt += 1
      await sleepWithAbort(backoff + jitter, opts.signal)
    }
  }
}

export async function computeFileSHA256(
  file: Blob,
  onProgress?: (percent: number) => void,
  signal?: AbortSignal,
): Promise<string> {
  const hasher = await acquireSHA256Hasher()
  try {
    const total = file.size
    if (total === 0) {
      onProgress?.(100)
      return hasher.digest('hex')
    }
    let offset = 0
    while (offset < total) {
      if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
      const end = Math.min(total, offset + HASH_SLICE_BYTES)
      let buf: ArrayBuffer
      try {
        buf = await file.slice(offset, end).arrayBuffer()
      } catch (err) {
        if (isFileNotReadableError(err)) throw toFriendlyFileReadError()
        throw err
      }
      hasher.update(new Uint8Array(buf))
      offset = end
      onProgress?.(Math.min(100, Math.round((offset / total) * 100)))
    }
    return hasher.digest('hex')
  } finally {
    releaseSHA256Hasher(hasher)
  }
}

export async function checkBlobs(
  hashes: string[],
  signal?: AbortSignal,
): Promise<{ existing: Record<string, BlobMeta>; missing: string[] }> {
  const unique = Array.from(new Set(hashes.filter(Boolean)))
  if (unique.length === 0) return { existing: {}, missing: [] }
  const mergedExisting: Record<string, BlobMeta> = {}
  const mergedMissing: string[] = []
  for (let i = 0; i < unique.length; i += CHECK_BLOBS_CHUNK_SIZE) {
    if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
    const chunk = unique.slice(i, i + CHECK_BLOBS_CHUNK_SIZE)
    const res = await apiRequest<{ existing?: Record<string, BlobMeta>; missing?: string[] }>(
      '/api/v1/storage/blobs/check',
      {
        method: 'POST',
        body: { hashes: chunk },
        signal,
      },
    )
    if (res.existing) Object.assign(mergedExisting, res.existing)
    if (res.missing) mergedMissing.push(...res.missing)
  }
  return { existing: mergedExisting, missing: mergedMissing }
}

export async function createUploadSession(
  payload: {
    expectedSha256?: string
    sizeBytes: number
    mimeType?: string
    filename?: string
    multipart?: boolean
  },
  signal?: AbortSignal,
): Promise<UploadSession> {
  return apiRequest<UploadSession>('/api/v1/storage/uploads', {
    method: 'POST',
    body: payload,
    signal,
  })
}

export async function getUploadSession(uploadId: string): Promise<UploadSessionDetail> {
  return apiRequest<UploadSessionDetail>(
    `/api/v1/storage/uploads/${encodeURIComponent(uploadId)}`,
  )
}

export async function presignUploadPart(
  uploadId: string,
  partNumber: number,
): Promise<UploadGrant> {
  return apiRequest<UploadGrant>(
    `/api/v1/storage/uploads/${encodeURIComponent(uploadId)}/parts`,
    {
      method: 'POST',
      body: { partNumber },
    },
  )
}

export async function ackUploadPart(
  uploadId: string,
  partNumber: number,
  etag: string,
): Promise<{ uploadId: string; partNumber: number; etag: string }> {
  return apiRequest(
    `/api/v1/storage/uploads/${encodeURIComponent(uploadId)}/parts/${partNumber}/ack`,
    {
      method: 'POST',
      body: { etag },
    },
  )
}

export async function completeUploadSession(
  uploadId: string,
  parts?: CompletedPart[],
): Promise<BlobMeta> {
  return apiRequest<BlobMeta>(
    `/api/v1/storage/uploads/${encodeURIComponent(uploadId)}/complete`,
    {
      method: 'POST',
      body: parts && parts.length > 0 ? { parts } : {},
    },
  )
}

export async function abortUploadSession(uploadId: string): Promise<void> {
  await apiRequest(`/api/v1/storage/uploads/${encodeURIComponent(uploadId)}`, {
    method: 'DELETE',
  })
}

function buildUploadHeaders(
  grantHeaders?: Record<string, string>,
  fallbackContentType?: string,
): Headers {
  const headers = new Headers()
  if (grantHeaders) {
    for (const [key, value] of Object.entries(grantHeaders)) {
      if (key && value !== undefined && value !== null) {
        headers.set(key, value)
      }
    }
  }
  if (fallbackContentType && !headers.has('content-type')) {
    headers.set('Content-Type', fallbackContentType)
  }
  return headers
}

function extractExternalOrigin(rawUrl: string): string | null {
  if (!/^https?:\/\//i.test(rawUrl)) return null
  try {
    const parsed = new URL(rawUrl)
    if (
      typeof window !== 'undefined' &&
      window.location?.origin &&
      parsed.origin === window.location.origin
    ) {
      return null
    }
    return parsed.origin
  } catch {
    return null
  }
}

async function readUploadEtag(res: Response, isExternal: boolean): Promise<string> {
  const headerEtag = res.headers.get('ETag') || res.headers.get('etag')
  const cleaned = (headerEtag ? headerEtag.replaceAll('"', '') : '').trim()
  if (cleaned) return cleaned
  if (!isExternal) {
    try {
      const json = (await res.clone().json()) as { etag?: string; data?: { etag?: string } }
      const bodyEtag = (json?.data?.etag ?? json?.etag ?? '').replaceAll('"', '').trim()
      if (bodyEtag) return bodyEtag
    } catch {
      // non-JSON response
    }
  }
  return ''
}

function extractXmlTag(xml: string, tag: string): string {
  const m = xml.match(new RegExp(`<${tag}>([\\s\\S]*?)</${tag}>`, 'i'))
  return m?.[1]?.trim() ?? ''
}

function mapS3XmlPolicyError(
  code: string,
  message: string,
  status: number,
): StoragePolicyRejectionError | null {
  switch (code) {
    case 'EntityTooLarge':
    case 'MaxMessageLengthExceeded':
      return new StoragePolicyRejectionError(
        i18next.t('upload.storagePolicySizeLimit', {
          ns: 'kanri',
          detail: message ? `${code}: ${message}` : code,
        }),
        status,
        code,
      )
    case 'EntityTooSmall':
      return new StoragePolicyRejectionError(
        i18next.t('upload.storagePolicyMinSize', {
          ns: 'kanri',
          detail: message ? `${code}: ${message}` : code,
        }),
        status,
        code,
      )
    case 'AccessDenied':
    case 'InvalidAccessKeyId':
    case 'SignatureDoesNotMatch':
    case 'AccountProblem':
    case 'AllAccessDisabled':
      return new StoragePolicyRejectionError(
        i18next.t('upload.storageAccessDenied', {
          ns: 'kanri',
          detail: message ? `${code}: ${message}` : code,
        }),
        status,
        code,
      )
    case 'QuotaExceeded':
    case 'InsufficientStorage':
    case 'XMinioStorageFull':
    case 'StorageQuotaExceeded':
      return new StoragePolicyRejectionError(
        i18next.t('upload.storageFull', {
          ns: 'kanri',
          detail: message ? `${code}: ${message}` : code,
        }),
        status,
        code,
      )
    case 'SlowDown':
    case 'Throttling':
    case 'RequestLimitExceeded':
      return new StoragePolicyRejectionError(
        i18next.t('upload.storageThrottled', { ns: 'kanri' }),
        status,
        code,
      )
    default:
      return null
  }
}

async function parseUploadFailure(
  res: Response,
  opts: { partNumber?: number; isExternal: boolean },
): Promise<Error> {
  const ct = (res.headers.get('content-type') ?? '').toLowerCase()
  let rawText = ''
  try {
    rawText = (await res.text()).slice(0, 4096).trim()
  } catch {
    // ignore body read failure
  }

  if (ct.includes('application/json') || rawText.startsWith('{')) {
    try {
      const parsed = JSON.parse(rawText) as ApiErrorBody
      const apiErr = parsed?.error
      if (apiErr && (apiErr.code || apiErr.message)) {
        const upstream =
          typeof apiErr.params?.upstreamCode === 'string' ? apiErr.params.upstreamCode : ''
        const baseMsg = apiErr.message || `Upload failed (${res.status})`
        const fullMsg =
          upstream && !baseMsg.includes(upstream) ? `${baseMsg} (${upstream})` : baseMsg
        return new KanriApiError(
          res.status,
          apiErr.code || `http.${res.status}`,
          fullMsg,
          apiErr.params,
          apiErr.details,
          apiErr.requestId,
        )
      }
    } catch {
      // fall through
    }
  }

  if (ct.includes('xml') || rawText.includes('<Error>')) {
    const xmlCode = extractXmlTag(rawText, 'Code')
    const xmlMsg = extractXmlTag(rawText, 'Message')
    if (xmlCode || xmlMsg) {
      const mapped = mapS3XmlPolicyError(xmlCode, xmlMsg, res.status)
      if (mapped) return mapped
      return new Error(
        xmlMsg
          ? `${xmlCode || `HTTP ${res.status}`}: ${xmlMsg}`
          : `Upload failed (${xmlCode || res.status})`,
      )
    }
  }

  if (res.status === 413) {
    return new StoragePolicyRejectionError(
      i18next.t('upload.proxyPayloadTooLarge', { ns: 'kanri' }),
      413,
      'HTTP_413',
    )
  }
  if (res.status === 507) {
    return new StoragePolicyRejectionError(
      i18next.t('upload.storageFull', { ns: 'kanri', detail: 'HTTP 507' }),
      507,
      'HTTP_507',
    )
  }
  if (res.status === 504 || res.status === 408) {
    const err = new Error(i18next.t('upload.storageTimeout', { ns: 'kanri' })) as Error & {
      transient?: boolean
    }
    err.transient = true
    return err
  }

  const label = opts.partNumber
    ? `Part ${opts.partNumber} upload failed (${res.status})`
    : `Blob upload failed (${res.status})`
  const err = new Error(label) as Error & { transient?: boolean }
  if (isTransientStatus(res.status)) err.transient = true
  return err
}

async function materializeSmallBody(body: Blob): Promise<Blob | ArrayBuffer> {
  if (body.size > SMALL_UPLOAD_BUFFER_MAX_BYTES) return body
  try {
    return await body.arrayBuffer()
  } catch (err) {
    if (isFileNotReadableError(err)) throw toFriendlyFileReadError()
    throw err
  }
}

async function executeGrantPut(
  grant: UploadGrant,
  fallbackGrant: UploadGrant | undefined,
  body: Blob,
  opts: {
    contentType?: string
    signal?: AbortSignal
    requireEtag?: boolean
    partNumber?: number
    maxTransientRetries?: number
    retryBaseDelayMs?: number
  },
): Promise<{ etag: string }> {
  const payloadBody = await materializeSmallBody(body)

  const runOnce = async (
    activeGrant: UploadGrant,
    isFallback: boolean,
  ): Promise<{ etag: string }> => {
    const targetUrl = resolveApiUrl(activeGrant.url)
    const externalOrigin = extractExternalOrigin(activeGrant.url)
    const headers = buildUploadHeaders(activeGrant.headers, opts.contentType)
    const putRes = await fetch(targetUrl, {
      method: activeGrant.method || 'PUT',
      headers,
      body: payloadBody,
      credentials: activeGrant.url.startsWith('/') ? 'include' : 'omit',
      signal: opts.signal,
    })
    if (!putRes.ok) {
      throw await parseUploadFailure(putRes, {
        partNumber: opts.partNumber,
        isExternal: Boolean(externalOrigin),
      })
    }
    if (!opts.requireEtag) return { etag: '' }
    const etag = await readUploadEtag(putRes, Boolean(externalOrigin))
    if (etag) return { etag }
    if (!isFallback && externalOrigin) throw new Error('DIRECT_UPLOAD_MISSING_ETAG')
    return { etag: opts.partNumber ? `part-${opts.partNumber}` : '' }
  }

  const runRelayWithRetry = (activeGrant: UploadGrant, isFallback: boolean) =>
    runWithTransientRetry(() => runOnce(activeGrant, isFallback), {
      maxRetries: opts.maxTransientRetries,
      baseDelayMs: opts.retryBaseDelayMs,
      signal: opts.signal,
    }).catch((err) => {
      if (err instanceof TypeError) throw toFriendlyNetworkError()
      throw err
    })

  const externalOrigin = extractExternalOrigin(grant.url)
  const effectiveFallback = fallbackGrant?.url ? fallbackGrant : grant.fallbackGrant

  if (externalOrigin && effectiveFallback?.url && blockedDirectUploadOrigins.has(externalOrigin)) {
    return runRelayWithRetry(effectiveFallback, true)
  }

  if (!externalOrigin) {
    return runRelayWithRetry(grant, false)
  }

  try {
    return await runOnce(grant, false)
  } catch (err) {
    if (isAbortError(err) || isStoragePolicyRejection(err)) throw err
    if (effectiveFallback?.url) {
      blockedDirectUploadOrigins.add(externalOrigin)
      return runRelayWithRetry(effectiveFallback, true)
    }
    if (err instanceof Error && err.message === 'DIRECT_UPLOAD_MISSING_ETAG') {
      throw new Error(i18next.t('upload.directMissingEtag', { ns: 'kanri' }), { cause: err })
    }
    if (err instanceof TypeError) {
      throw new Error(i18next.t('upload.directCorsError', { ns: 'kanri' }), { cause: err })
    }
    throw err
  }
}

export interface UploadBlobOptions {
  multipartThresholdBytes?: number
  partSizeBytes?: number
  concurrency?: number
  maxTransientRetries?: number
  retryBaseDelayMs?: number
  precomputedSha256?: string
  resumeUploadId?: string
  signal?: AbortSignal
  abortOnCancel?: boolean
  onUploadId?: (uploadId: string) => void
  onProgress?: (
    percent: number,
    phase: 'hashing' | 'uploading' | 'completing' | 'dedup',
  ) => void
}

export async function uploadBlobWithDedup(
  file: File,
  onProgressOrOpts?:
    | ((percent: number, phase: 'hashing' | 'uploading' | 'completing' | 'dedup') => void)
    | UploadBlobOptions,
): Promise<{ sha256: string; deduplicated: boolean; sizeBytes: number; mimeType: string }> {
  const opts: UploadBlobOptions =
    typeof onProgressOrOpts === 'function'
      ? { onProgress: onProgressOrOpts }
      : (onProgressOrOpts ?? {})

  const {
    multipartThresholdBytes = DEFAULT_MULTIPART_THRESHOLD,
    partSizeBytes = DEFAULT_PART_SIZE,
    concurrency = DEFAULT_CONCURRENCY,
    maxTransientRetries = DEFAULT_MAX_TRANSIENT_RETRIES,
    retryBaseDelayMs = DEFAULT_RETRY_BASE_DELAY_MS,
    signal,
    abortOnCancel = true,
    onProgress,
    onUploadId,
  } = opts

  const mimeType = inferBrowserMimeType(file.name, file.type)

  let sha256 = opts.precomputedSha256
  if (!sha256) {
    onProgress?.(2, 'hashing')
    sha256 = await computeFileSHA256(
      file,
      (hashPct) => onProgress?.(Math.max(2, Math.round(hashPct * 0.14)), 'hashing'),
      signal,
    )
  }

  if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')

  let uploadId = opts.resumeUploadId
  let mode: string | undefined
  let uploadGrant: UploadGrant | undefined
  let fallbackGrant: UploadGrant | undefined
  const uploadedPartsMap = new Map<number, string>()

  if (uploadId) {
    try {
      const detail = await getUploadSession(uploadId)
      if (detail.status === 'open') {
        mode = detail.mode
        for (const p of detail.uploadedParts ?? []) {
          uploadedPartsMap.set(p.partNumber, p.etag)
        }
      } else {
        uploadId = undefined
      }
    } catch {
      uploadId = undefined
    }
  }

  if (!uploadId) {
    const useMultipart = file.size >= multipartThresholdBytes
    const session = await runWithTransientRetry(
      () =>
        createUploadSession(
          {
            expectedSha256: sha256,
            sizeBytes: file.size,
            mimeType,
            filename: file.name,
            multipart: useMultipart,
          },
          signal,
        ),
      { maxRetries: maxTransientRetries, baseDelayMs: retryBaseDelayMs, signal },
    ).catch((err) => {
      if (err instanceof TypeError) throw toFriendlyNetworkError()
      throw err
    })

    if (session.alreadyExists) {
      onProgress?.(100, 'dedup')
      return {
        sha256: session.blob?.sha256 || sha256,
        deduplicated: true,
        sizeBytes: session.blob?.sizeBytes ?? file.size,
        mimeType: session.blob?.mimeType || mimeType,
      }
    }
    if (!session.uploadId) {
      throw new Error('Upload session missing uploadId')
    }
    uploadId = session.uploadId
    mode = session.mode
    uploadGrant = session.uploadGrant
    fallbackGrant = session.fallbackGrant ?? session.uploadGrant?.fallbackGrant
    onUploadId?.(uploadId)
  }

  let activeUploadId = uploadId

  try {
    if (mode === 'multipart') {
      const safePartSize = Math.max(5 * 1024 * 1024, partSizeBytes)
      const totalParts = Math.max(1, Math.ceil(file.size / safePartSize))
      let completedPartsCount = uploadedPartsMap.size
      const reportUploadPct = () => {
        const pct = Math.min(92, Math.round(15 + (completedPartsCount / totalParts) * 77))
        onProgress?.(pct, 'uploading')
      }
      reportUploadPct()

      const limit = pLimit(Math.max(1, Math.min(8, concurrency)))
      const partTasks: Promise<void>[] = []

      for (let i = 0; i < totalParts; i += 1) {
        const partNumber = i + 1
        if (uploadedPartsMap.has(partNumber)) continue
        partTasks.push(
          limit(async () => {
            if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
            const chunk = file.slice(
              i * safePartSize,
              Math.min(file.size, (i + 1) * safePartSize),
            )
            const grant = await runWithTransientRetry(
              () => presignUploadPart(activeUploadId, partNumber),
              { maxRetries: maxTransientRetries, baseDelayMs: retryBaseDelayMs, signal },
            )
            const { etag } = await executeGrantPut(grant, grant.fallbackGrant, chunk, {
              signal,
              requireEtag: true,
              partNumber,
              maxTransientRetries,
              retryBaseDelayMs,
            })
            const finalEtag = etag || `part-${partNumber}`
            uploadedPartsMap.set(partNumber, finalEtag)
            await ackUploadPart(activeUploadId, partNumber, finalEtag).catch(() => {})
            completedPartsCount += 1
            reportUploadPct()
          }),
        )
      }

      await Promise.all(partTasks)

      const parts: CompletedPart[] = Array.from(uploadedPartsMap.entries())
        .sort((a, b) => a[0] - b[0])
        .map(([partNumber, etag]) => ({ partNumber, etag }))

      onProgress?.(95, 'completing')
      const blob = await runWithTransientRetry(
        () => completeUploadSession(activeUploadId, parts),
        { maxRetries: maxTransientRetries, baseDelayMs: retryBaseDelayMs, signal },
      ).catch((err) => {
        if (err instanceof TypeError) throw toFriendlyNetworkError()
        throw err
      })
      onProgress?.(100, 'completing')
      return {
        sha256: blob.sha256,
        deduplicated: false,
        sizeBytes: blob.sizeBytes,
        mimeType: blob.mimeType,
      }
    } else {
      if (!uploadGrant?.url) {
        const fresh = await runWithTransientRetry(
          () =>
            createUploadSession(
              {
                expectedSha256: sha256,
                sizeBytes: file.size,
                mimeType,
                filename: file.name,
                multipart: false,
              },
              signal,
            ),
          { maxRetries: maxTransientRetries, baseDelayMs: retryBaseDelayMs, signal },
        ).catch((err) => {
          if (err instanceof TypeError) throw toFriendlyNetworkError()
          throw err
        })
        if (fresh.alreadyExists) {
          onProgress?.(100, 'dedup')
          return {
            sha256: fresh.blob?.sha256 || sha256,
            deduplicated: true,
            sizeBytes: file.size,
            mimeType,
          }
        }
        uploadGrant = fresh.uploadGrant
        fallbackGrant = fresh.fallbackGrant ?? fresh.uploadGrant?.fallbackGrant
        if (!fresh.uploadId || !uploadGrant?.url) {
          throw new Error('Upload session missing uploadGrant')
        }
        activeUploadId = fresh.uploadId
        onUploadId?.(fresh.uploadId)
      }
      onProgress?.(30, 'uploading')
      await executeGrantPut(uploadGrant, fallbackGrant, file, {
        contentType: mimeType,
        signal,
        maxTransientRetries,
        retryBaseDelayMs,
      })
      onProgress?.(92, 'completing')
      const blob = await runWithTransientRetry(
        () => completeUploadSession(activeUploadId),
        { maxRetries: maxTransientRetries, baseDelayMs: retryBaseDelayMs, signal },
      ).catch((err) => {
        if (err instanceof TypeError) throw toFriendlyNetworkError()
        throw err
      })
      onProgress?.(100, 'completing')
      return {
        sha256: blob.sha256,
        deduplicated: false,
        sizeBytes: blob.sizeBytes,
        mimeType: blob.mimeType,
      }
    }
  } catch (err) {
    const isAbort = isAbortError(err)
    if (!isAbort || abortOnCancel) {
      await abortUploadSession(activeUploadId).catch(() => {})
    }
    throw err
  }
}

// ---------------------------------------------------------------------------
// Node Thumbnails, Batch Operations, Shortcuts, Transfers & ZIP Archives
// ---------------------------------------------------------------------------

export function getNodeThumbnailUrl(spaceId: string, nodeId: string): string {
  return resolveApiUrl(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/thumbnail`,
  )
}

export async function batchMoveNodes(
  spaceId: string,
  payload: { nodeIds: string[]; targetParentId?: string; moveToRoot?: boolean },
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/batch/move`,
    { method: 'POST', body: payload },
  )
}

export async function batchCopyNodes(
  spaceId: string,
  payload: { nodeIds: string[]; targetParentId?: string },
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/batch/copy`,
    { method: 'POST', body: payload },
  )
}

export async function batchDeleteNodes(
  spaceId: string,
  nodeIds: string[],
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/batch/delete`,
    { method: 'POST', body: { nodeIds } },
  )
}

export async function batchUpdateTags(
  spaceId: string,
  payload: {
    nodeIds: string[]
    addTags?: string[]
    removeTags?: string[]
    tags?: string[]
  },
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/batch/tags`,
    { method: 'POST', body: payload },
  )
}

export async function createZipArchiveSession(
  spaceId: string,
  payload: { nodeIds: string[]; archiveName?: string },
): Promise<ZipArchiveSession> {
  const res = await apiRequest<Partial<ZipArchiveSession>>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/archives/zip`,
    { method: 'POST', body: payload },
  )
  const token = res.token ?? ''
  const downloadUrl =
    res.downloadUrl ||
    (token
      ? `/api/v1/spaces/${encodeURIComponent(spaceId)}/archives/zip/${encodeURIComponent(token)}`
      : '')
  return {
    token,
    downloadUrl,
    archiveName: res.archiveName,
    estimatedFiles: res.estimatedFiles ?? payload.nodeIds.length,
    skippedCount: res.skippedCount ?? 0,
    expiresAt: res.expiresAt,
  }
}

export async function createShortcut(
  spaceId: string,
  payload: {
    parentId?: string
    targetSpaceId: string
    targetNodeId: string
    name?: string
  },
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/shortcuts`, {
    method: 'POST',
    body: payload,
  })
}

export async function transferNodeToSpace(
  spaceId: string,
  nodeId: string,
  payload: {
    targetSpaceId: string
    targetParentId?: string
    newName?: string
  },
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/transfer`,
    {
      method: 'POST',
      body: {
        targetSpaceId: payload.targetSpaceId,
        ...(payload.targetParentId ? { targetParentId: payload.targetParentId } : {}),
        ...(payload.newName ? { newName: payload.newName } : {}),
      },
    },
  )
}

// ---------------------------------------------------------------------------
// Trash Batch & Restore-To-Folder API
// ---------------------------------------------------------------------------

export async function listSpaceTrashExtended(
  spaceId: string,
  params?: { page?: number; pageSize?: number; signal?: AbortSignal },
): Promise<{ items: SpaceNodeExtended[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<
    SpaceNodeExtended[] | { items?: SpaceNodeExtended[] }
  >(`/api/v1/spaces/${encodeURIComponent(spaceId)}/trash`, {
    query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 50 },
    signal: params?.signal,
  })
  return { items: unwrapList(res.data), page: res.page }
}

export async function restoreTrashNodeTo(
  spaceId: string,
  nodeId: string,
  payload?: { targetParentId?: string; name?: string },
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/${encodeURIComponent(nodeId)}/restore`,
    { method: 'POST', body: payload ?? {} },
  )
}

export async function batchRestoreTrash(
  spaceId: string,
  nodeIds: string[],
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/batch/restore`,
    { method: 'POST', body: { nodeIds } },
  )
}

export async function batchPurgeTrash(
  spaceId: string,
  nodeIds: string[],
): Promise<BatchOpResult> {
  return apiRequest<BatchOpResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/trash/batch/purge`,
    { method: 'POST', body: { nodeIds } },
  )
}

// ---------------------------------------------------------------------------
// External Knowledge Base Import Wizard API
// ---------------------------------------------------------------------------

export async function listSpaceImportJobs(
  spaceId: string,
  page = 1,
  pageSize = 20,
  signal?: AbortSignal,
): Promise<{ items: SpaceImportJob[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceImportJob[] | { items?: SpaceImportJob[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/imports`,
    { query: { page, pageSize }, signal },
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

// ---------------------------------------------------------------------------
// Space Governance: Usage, Retention, Sensitivity Labels, Webhooks, Schema, Templates
// ---------------------------------------------------------------------------

export async function getSpaceUsageDetailed(
  spaceId: string,
  signal?: AbortSignal,
): Promise<SpaceStorageUsageDetailed> {
  return apiRequest<SpaceStorageUsageDetailed>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/usage`,
    { signal },
  )
}

export async function getSpaceRetentionStatusDetailed(
  spaceId: string,
  signal?: AbortSignal,
): Promise<SpaceRetentionStatus> {
  return apiRequest<SpaceRetentionStatus>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/retention/status`,
    { signal },
  )
}

export async function listSensitivityLabels(
  signal?: AbortSignal,
): Promise<{ enabled: boolean; items: SensitivityLabel[] }> {
  const res = await apiRequest<{ enabled?: boolean; items?: SensitivityLabel[] }>(
    '/api/v1/security/dlp/sensitivity-labels',
    { signal },
  )
  return {
    enabled: Boolean(res?.enabled),
    items: res?.items ?? [],
  }
}

export const SPACE_WEBHOOK_EVENT_PATTERNS = [
  'node.*',
  'space.*',
  'approval.*',
  'comment.*',
  'share.*',
  'lock.*',
  '*',
] as const

export async function listSpaceWebhooks(
  spaceId: string,
  signal?: AbortSignal,
): Promise<WebhookSubscription[]> {
  const res = await apiRequest<{ webhooks?: WebhookSubscription[] } | WebhookSubscription[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks`,
    { signal },
  )
  if (Array.isArray(res)) return res
  return res?.webhooks ?? []
}

export async function createSpaceWebhook(
  spaceId: string,
  payload: { name: string; url: string; events?: string[]; enabled?: boolean },
): Promise<WebhookSubscription> {
  return apiRequest<WebhookSubscription>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks`,
    { method: 'POST', body: payload },
  )
}

export async function updateSpaceWebhook(
  spaceId: string,
  webhookId: string,
  payload: { name?: string; url?: string; events?: string[]; enabled?: boolean },
): Promise<WebhookSubscription> {
  return apiRequest<WebhookSubscription>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteSpaceWebhook(spaceId: string, webhookId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}`,
    { method: 'DELETE' },
  )
}

export async function rotateSpaceWebhookSecret(
  spaceId: string,
  webhookId: string,
): Promise<WebhookSubscription> {
  return apiRequest<WebhookSubscription>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/rotate-secret`,
    { method: 'POST' },
  )
}

export async function testSpaceWebhook(
  spaceId: string,
  webhookId: string,
): Promise<WebhookDelivery> {
  return apiRequest<WebhookDelivery>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/test`,
    { method: 'POST' },
  )
}

export async function listSpaceWebhookDeliveries(
  spaceId: string,
  webhookId: string,
  params?: {
    page?: number
    pageSize?: number
    status?: 'pending' | 'succeeded' | 'failed' | 'dead_letter'
    eventType?: string
    signal?: AbortSignal
  },
): Promise<{ deliveries: WebhookDelivery[]; total: number }> {
  const res = await apiRequest<{ deliveries?: WebhookDelivery[]; total?: number }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/deliveries`,
    {
      query: {
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 20,
        status: params?.status,
        eventType: params?.eventType,
      },
      signal: params?.signal,
    },
  )
  return {
    deliveries: res?.deliveries ?? [],
    total: res?.total ?? 0,
  }
}

export async function redeliverSpaceWebhook(
  spaceId: string,
  webhookId: string,
  deliveryId: string,
): Promise<WebhookDelivery> {
  return apiRequest<WebhookDelivery>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/deliveries/${encodeURIComponent(deliveryId)}/redeliver`,
    { method: 'POST' },
  )
}

export async function getSpacePropertySchema(
  spaceId: string,
  signal?: AbortSignal,
): Promise<SpacePropertySchema> {
  return apiRequest<SpacePropertySchema>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/property-schema`,
    { signal },
  )
}

export async function putSpacePropertySchema(
  spaceId: string,
  fields: PropertyFieldDef[],
): Promise<SpacePropertySchema> {
  return apiRequest<SpacePropertySchema>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/property-schema`,
    { method: 'PUT', body: { fields } },
  )
}

export interface SaveTemplatePayload {
  name: string
  description?: string
  category?: string
  defaultFilename?: string
  content: string
  defaultTags?: string[]
  defaultLifecycleStatus?: LifecycleStatus | ''
  defaultCustomProperties?: Record<string, unknown>
}

export async function listSpaceTemplates(
  spaceId: string,
  options?: { scope?: 'space' | 'global'; signal?: AbortSignal },
): Promise<DocTemplateExtended[]> {
  const data = await apiRequest<
    DocTemplateExtended[] | { items?: DocTemplateExtended[] }
  >(`/api/v1/spaces/${encodeURIComponent(spaceId)}/templates`, {
    query: options?.scope ? { scope: options.scope } : undefined,
    signal: options?.signal,
  })
  return unwrapList(data)
}

export async function createSpaceTemplate(
  spaceId: string,
  payload: SaveTemplatePayload,
): Promise<DocTemplateExtended> {
  return apiRequest<DocTemplateExtended>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates`,
    { method: 'POST', body: payload },
  )
}

export async function updateSpaceTemplate(
  spaceId: string,
  templateId: string,
  payload: Partial<SaveTemplatePayload>,
): Promise<DocTemplateExtended> {
  return apiRequest<DocTemplateExtended>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates/${encodeURIComponent(templateId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteSpaceTemplate(
  spaceId: string,
  templateId: string,
): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates/${encodeURIComponent(templateId)}`,
    { method: 'DELETE' },
  )
}

export async function createNodeFromTemplate(
  spaceId: string,
  payload: {
    templateId: string
    parentId?: string
    title?: string
    filename?: string
    variables?: Record<string, string>
  },
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/from-template`,
    { method: 'POST', body: payload },
  )
}

export function renderTemplatePreview(
  raw: string,
  vars: Record<string, string>,
): string {
  let out = raw
  for (const [k, v] of Object.entries(vars)) {
    out = out.split(`{{${k}}}`).join(v)
  }
  return out
}

// ---------------------------------------------------------------------------
// Hubs: Recent, Tags, Shares, Users Resolve
// ---------------------------------------------------------------------------

export async function getMyRecentDetailed(params?: {
  action?: 'view' | 'edit'
  limit?: number
  signal?: AbortSignal
}): Promise<RecentNodeItemExtended[]> {
  const data = await apiRequest<
    RecentNodeItemExtended[] | { items?: RecentNodeItemExtended[] }
  >('/api/v1/me/recent', {
    query: {
      action: params?.action,
      limit: params?.limit ?? 50,
    },
    signal: params?.signal,
  })
  return unwrapList(data)
}

export async function listTagsDetailed(params?: {
  q?: string
  limit?: number
  signal?: AbortSignal
}): Promise<TagFacetItem[]> {
  const data = await apiRequest<TagFacetItem[] | { items?: TagFacetItem[] }>(
    '/api/v1/tags',
    {
      query: {
        q: params?.q?.trim() || undefined,
        limit: params?.limit ?? 200,
      },
      signal: params?.signal,
    },
  )
  return unwrapList(data)
}

export async function listSpaceTags(
  spaceId: string,
  params?: { q?: string; limit?: number; signal?: AbortSignal },
): Promise<TagFacetItem[]> {
  const data = await apiRequest<TagFacetItem[] | { items?: TagFacetItem[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/tags`,
    {
      query: {
        q: params?.q?.trim() || undefined,
        limit: params?.limit ?? 100,
      },
      signal: params?.signal,
    },
  )
  return unwrapList(data)
}

export async function listMySharesDetailed(params?: {
  status?: 'active' | 'revoked' | 'expired' | 'all'
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: MyShareItemExtended[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<
    MyShareItemExtended[] | { items?: MyShareItemExtended[] }
  >('/api/v1/me/shares', {
    query: {
      status: params?.status,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
    signal: params?.signal,
  })
  return { items: unwrapList(res.data), page: res.page }
}

export async function listSharedWithMeDetailed(params?: {
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: SharedWithMeItemExtended[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<
    SharedWithMeItemExtended[] | { items?: SharedWithMeItemExtended[] }
  >('/api/v1/me/shared-with-me', {
    query: {
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
    signal: params?.signal,
  })
  return { items: unwrapList(res.data), page: res.page }
}

export async function revokeShareLink(spaceId: string, shareId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares/${encodeURIComponent(shareId)}`,
    { method: 'DELETE' },
  )
}

export async function resolveUsersByIds(
  accountIds: string[],
  signal?: AbortSignal,
): Promise<Record<string, ResolvedUserSummary>> {
  const unique = Array.from(new Set(accountIds.filter(Boolean)))
  if (unique.length === 0) return {}
  try {
    const res = await apiRequest<
      | ResolvedUserSummary[]
      | { items?: ResolvedUserSummary[]; users?: Record<string, ResolvedUserSummary> }
    >('/api/v1/users/resolve', {
      method: 'POST',
      body: { accountIds: unique },
      signal,
    })
    const out: Record<string, ResolvedUserSummary> = {}
    if (Array.isArray(res)) {
      for (const u of res) {
        if (u.accountId) out[u.accountId] = u
      }
    } else if (res && Array.isArray(res.items)) {
      for (const u of res.items) {
        if (u.accountId) out[u.accountId] = u
      }
    } else if (res && res.users) {
      Object.assign(out, res.users)
    }
    return out
  } catch {
    return {}
  }
}
