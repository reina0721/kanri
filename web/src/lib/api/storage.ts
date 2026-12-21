import { createSHA256, type IHasher } from 'hash-wasm'
import pLimit from 'p-limit'
import i18next from '@/lib/i18n'
import { inferBrowserMimeType } from '@/lib/capabilities'
import { apiRequest, KanriApiError, resolveApiUrl, type ApiErrorBody } from './client'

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
  expiresAt: string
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
const SMALL_UPLOAD_BUFFER_MAX_BYTES = 4 * 1024 * 1024 // 4 MiB buffer cap for safe retries
const CHECK_BLOBS_CHUNK_SIZE = 400 // stays strictly below backend's 500-hash cap
const MAX_HASHER_POOL_SIZE = 8
const DEFAULT_MAX_TRANSIENT_RETRIES = 3
const DEFAULT_RETRY_BASE_DELAY_MS = 250

const sha256HasherPool: IHasher[] = []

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

function isFileNotReadableError(err: unknown): boolean {
  if (err instanceof DOMException && err.name === 'NotReadableError') return true
  if (err instanceof Error && err.name === 'NotReadableError') return true
  return false
}

function toFriendlyFileReadError(): Error {
  return new Error(
    i18next.t('upload.fileNotReadable', {
      ns: 'kanri',
      defaultValue:
        'Could not read the local file. It may have been moved, modified, or locked by another app. Please re-select the file and try again.',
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
  if (signal?.aborted) {
    throw new DOMException('Aborted', 'AbortError')
  }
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

function isTransientStatus(status: number | undefined): boolean {
  return status === 408 || status === 429 || status === 502 || status === 503 || status === 504
}

function isRetryableTransientError(err: unknown): boolean {
  if (isAbortError(err) || isStoragePolicyRejection(err) || isFileNotReadableError(err)) {
    return false
  }
  if (err instanceof KanriApiError) {
    return isTransientStatus(err.status)
  }
  if (err instanceof TypeError) {
    return true
  }
  if (err instanceof Error && 'transient' in err && Boolean((err as { transient?: boolean }).transient)) {
    return true
  }
  return false
}

async function runWithTransientRetry<T>(
  fn: () => Promise<T>,
  opts: {
    maxRetries?: number
    baseDelayMs?: number
    signal?: AbortSignal
  },
): Promise<T> {
  const maxRetries = Math.max(0, opts.maxRetries ?? DEFAULT_MAX_TRANSIENT_RETRIES)
  const baseDelayMs = Math.max(0, opts.baseDelayMs ?? DEFAULT_RETRY_BASE_DELAY_MS)
  let attempt = 0
  while (true) {
    if (opts.signal?.aborted) {
      throw new DOMException('Aborted', 'AbortError')
    }
    try {
      return await fn()
    } catch (err) {
      if (attempt >= maxRetries || !isRetryableTransientError(err)) {
        throw err
      }
      const backoff = baseDelayMs * 2 ** attempt
      const jitter = baseDelayMs > 0 ? Math.round(Math.random() * Math.min(100, baseDelayMs)) : 0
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
      if (signal?.aborted) {
        throw new DOMException('Aborted', 'AbortError')
      }
      const end = Math.min(total, offset + HASH_SLICE_BYTES)
      let buf: ArrayBuffer
      try {
        buf = await file.slice(offset, end).arrayBuffer()
      } catch (err) {
        if (isFileNotReadableError(err)) {
          throw toFriendlyFileReadError()
        }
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
  if (unique.length === 0) {
    return { existing: {}, missing: [] }
  }
  const mergedExisting: Record<string, BlobMeta> = {}
  const mergedMissing: string[] = []
  for (let i = 0; i < unique.length; i += CHECK_BLOBS_CHUNK_SIZE) {
    if (signal?.aborted) {
      throw new DOMException('Aborted', 'AbortError')
    }
    const chunk = unique.slice(i, i + CHECK_BLOBS_CHUNK_SIZE)
    const res = await apiRequest<{ existing?: Record<string, BlobMeta>; missing?: string[] }>(
      '/api/v1/storage/blobs/check',
      {
        method: 'POST',
        body: { hashes: chunk },
        signal,
      },
    )
    if (res.existing) {
      Object.assign(mergedExisting, res.existing)
    }
    if (res.missing) {
      mergedMissing.push(...res.missing)
    }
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

const DEFAULT_MULTIPART_THRESHOLD = 16 * 1024 * 1024
const DEFAULT_PART_SIZE = 8 * 1024 * 1024
const DEFAULT_CONCURRENCY = 3

// Session-scoped cache of external S3 origins that blocked direct browser PUT (e.g. missing CORS
// or missing ExposeHeaders: ETag), so subsequent parts/files use fallbackGrant immediately.
const blockedDirectUploadOrigins = new Set<string>()

export function resetBlockedDirectUploadOrigins(): void {
  blockedDirectUploadOrigins.clear()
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
  if (!/^https?:\/\//i.test(rawUrl)) {
    return null
  }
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
  if (cleaned) {
    return cleaned
  }
  if (!isExternal) {
    try {
      const json = (await res.clone().json()) as {
        etag?: string
        data?: { etag?: string }
      }
      const bodyEtag = (json?.data?.etag ?? json?.etag ?? '').replaceAll('"', '').trim()
      if (bodyEtag) {
        return bodyEtag
      }
    } catch {
      // Non-JSON response body
    }
  }
  return ''
}

function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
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

function extractXmlTag(xml: string, tag: string): string {
  const m = xml.match(new RegExp(`<${tag}>([\\s\\S]*?)</${tag}>`, 'i'))
  return m?.[1]?.trim() ?? ''
}

function mapS3XmlPolicyError(code: string, message: string, status: number): StoragePolicyRejectionError | null {
  switch (code) {
    case 'EntityTooLarge':
    case 'MaxMessageLengthExceeded':
      return new StoragePolicyRejectionError(
        i18next.t('upload.storagePolicySizeLimit', {
          ns: 'kanri',
          detail: message ? `${code}: ${message}` : code,
          defaultValue:
            'The file storage server rejected this upload because it exceeds the storage provider maximum size policy ({{detail}}).',
        }),
        status,
        code,
      )
    case 'EntityTooSmall':
      return new StoragePolicyRejectionError(
        i18next.t('upload.storagePolicyMinSize', {
          ns: 'kanri',
          detail: message ? `${code}: ${message}` : code,
          defaultValue:
            'An upload chunk is smaller than the minimum part size enforced by the file storage server ({{detail}}).',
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
          defaultValue:
            'The file storage server denied access ({{detail}}). Check bucket policy, credentials, or CORS settings.',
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
          defaultValue:
            'The file storage server is out of disk space or reached its storage quota ({{detail}}).',
        }),
        status,
        code,
      )
    case 'SlowDown':
    case 'Throttling':
    case 'RequestLimitExceeded':
      return new StoragePolicyRejectionError(
        i18next.t('upload.storageThrottled', {
          ns: 'kanri',
          defaultValue: 'The file storage server is throttling requests. Please retry shortly.',
        }),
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
    // Ignore body read failure on aborted/opaque responses
  }

  if (ct.includes('application/json') || rawText.startsWith('{')) {
    try {
      const parsed = JSON.parse(rawText) as ApiErrorBody
      const apiErr = parsed?.error
      if (apiErr && (apiErr.code || apiErr.message)) {
        const upstream =
          typeof apiErr.params?.upstreamCode === 'string' ? apiErr.params.upstreamCode : ''
        const detail = typeof apiErr.params?.detail === 'string' ? apiErr.params.detail : ''
        const baseMsg = apiErr.message || `Upload failed (${res.status})`
        const fullMsg =
          upstream && !baseMsg.includes(upstream) ? `${baseMsg} (${upstream})` : baseMsg
        console.error('[Kanri Upload]', {
          status: res.status,
          partNumber: opts.partNumber,
          code: apiErr.code,
          message: apiErr.message,
          upstreamCode: upstream || undefined,
          detail: detail || undefined,
        })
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
      // Not valid JSON; continue to XML / status fallbacks
    }
  }

  if (ct.includes('xml') || rawText.includes('<Error>')) {
    const xmlCode = extractXmlTag(rawText, 'Code')
    const xmlMsg = extractXmlTag(rawText, 'Message')
    if (xmlCode || xmlMsg) {
      console.error('[Kanri Upload S3 XML]', {
        status: res.status,
        partNumber: opts.partNumber,
        code: xmlCode,
        message: xmlMsg,
      })
      const mapped = mapS3XmlPolicyError(xmlCode, xmlMsg, res.status)
      if (mapped) return mapped
      return new Error(
        xmlMsg ? `${xmlCode || `HTTP ${res.status}`}: ${xmlMsg}` : `Upload failed (${xmlCode || res.status})`,
      )
    }
  }

  console.error('[Kanri Upload HTTP Error]', {
    status: res.status,
    partNumber: opts.partNumber,
    isExternal: opts.isExternal,
    bodyPreview: rawText.slice(0, 300),
  })

  if (res.status === 413) {
    return new StoragePolicyRejectionError(
      i18next.t('upload.proxyPayloadTooLarge', {
        ns: 'kanri',
        defaultValue:
          'Upload was rejected with HTTP 413 (Payload Too Large) by the reverse proxy or file storage server. Check Nginx/gateway body size limit and storage policies.',
      }),
      413,
      'HTTP_413',
    )
  }
  if (res.status === 507) {
    return new StoragePolicyRejectionError(
      i18next.t('upload.storageFull', {
        ns: 'kanri',
        detail: 'HTTP 507',
        defaultValue:
          'The file storage server is out of disk space or reached its storage quota (HTTP 507).',
      }),
      507,
      'HTTP_507',
    )
  }
  if (res.status === 504 || res.status === 408) {
    const err = new Error(
      i18next.t('upload.storageTimeout', {
        ns: 'kanri',
        defaultValue:
          'Upload timed out on the gateway or file storage server. Retry or increase the upload timeout in Admin Console.',
      }),
    ) as Error & { transient?: boolean }
    err.transient = true
    return err
  }

  const label = opts.partNumber
    ? `Part ${opts.partNumber} upload failed (${res.status})`
    : `Blob upload failed (${res.status})`
  const err = new Error(label) as Error & { transient?: boolean }
  if (isTransientStatus(res.status)) {
    err.transient = true
  }
  return err
}

async function materializeSmallBody(body: Blob): Promise<Blob | ArrayBuffer> {
  if (body.size > SMALL_UPLOAD_BUFFER_MAX_BYTES) {
    return body
  }
  try {
    return await body.arrayBuffer()
  } catch (err) {
    if (isFileNotReadableError(err)) {
      throw toFriendlyFileReadError()
    }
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

  const runOnce = async (activeGrant: UploadGrant, isFallback: boolean): Promise<{ etag: string }> => {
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
    if (!opts.requireEtag) {
      return { etag: '' }
    }
    const etag = await readUploadEtag(putRes, Boolean(externalOrigin))
    if (etag) {
      return { etag }
    }
    if (!isFallback && externalOrigin) {
      throw new Error('DIRECT_UPLOAD_MISSING_ETAG')
    }
    return { etag: opts.partNumber ? `part-${opts.partNumber}` : '' }
  }

  const runRelayWithRetry = (activeGrant: UploadGrant, isFallback: boolean) =>
    runWithTransientRetry(() => runOnce(activeGrant, isFallback), {
      maxRetries: opts.maxTransientRetries,
      baseDelayMs: opts.retryBaseDelayMs,
      signal: opts.signal,
    }).catch((err) => {
      if (err instanceof TypeError) {
        throw toFriendlyNetworkError()
      }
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
    if (isAbortError(err) || isStoragePolicyRejection(err)) {
      throw err
    }
    if (effectiveFallback?.url) {
      blockedDirectUploadOrigins.add(externalOrigin)
      return runRelayWithRetry(effectiveFallback, true)
    }
    if (err instanceof Error && err.message === 'DIRECT_UPLOAD_MISSING_ETAG') {
      throw new Error(
        i18next.t('upload.directMissingEtag', {
          ns: 'kanri',
          defaultValue:
            'Direct object storage upload did not expose the ETag header (CORS ExposeHeaders: ETag missing). Switch upload transport mode to proxy/auto in Admin Console or enable ETag in S3 CORS.',
        }),
      )
    }
    if (err instanceof TypeError) {
      throw new Error(
        i18next.t('upload.directCorsError', {
          ns: 'kanri',
          defaultValue:
            'Direct upload to object storage was blocked by CORS or network policy. Switch upload transport mode to proxy/auto in Admin Console or configure S3 bucket CORS.',
        }),
      )
    }
    throw err
  }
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

  if (signal?.aborted) {
    throw new DOMException('Aborted', 'AbortError')
  }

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
    const useMultipart = file.size > multipartThresholdBytes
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
        sizeBytes: file.size,
        mimeType,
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
      const tasks: Promise<void>[] = []

      for (let i = 0; i < totalParts; i++) {
        const partNumber = i + 1
        if (uploadedPartsMap.has(partNumber)) {
          continue
        }
        tasks.push(
          limit(async () => {
            if (signal?.aborted) {
              throw new DOMException('Aborted', 'AbortError')
            }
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

      await Promise.all(tasks)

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
        // Session was resumed as single-part; recreate a fresh single-part session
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
