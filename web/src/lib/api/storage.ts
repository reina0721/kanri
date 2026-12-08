import { createSHA256 } from 'hash-wasm'
import pLimit from 'p-limit'
import { apiRequest, resolveApiUrl } from './client'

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

export async function computeFileSHA256(
  file: Blob,
  onProgress?: (percent: number) => void,
  signal?: AbortSignal,
): Promise<string> {
  const hasher = await createSHA256()
  hasher.init()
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
    const buf = await file.slice(offset, end).arrayBuffer()
    hasher.update(new Uint8Array(buf))
    offset = end
    onProgress?.(Math.min(100, Math.round((offset / total) * 100)))
  }
  return hasher.digest('hex')
}

export async function checkBlobs(
  hashes: string[],
): Promise<{ existing: Record<string, BlobMeta>; missing: string[] }> {
  return apiRequest('/api/v1/storage/blobs/check', {
    method: 'POST',
    body: { hashes },
  })
}

export async function createUploadSession(payload: {
  expectedSha256?: string
  sizeBytes: number
  mimeType?: string
  multipart?: boolean
}): Promise<UploadSession> {
  return apiRequest<UploadSession>('/api/v1/storage/uploads', {
    method: 'POST',
    body: payload,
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
    signal,
    abortOnCancel = true,
    onProgress,
    onUploadId,
  } = opts

  const mimeType = file.type || 'application/octet-stream'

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
    const session = await createUploadSession({
      expectedSha256: sha256,
      sizeBytes: file.size,
      mimeType,
      multipart: useMultipart,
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
    onUploadId?.(uploadId)
  }

  const activeUploadId = uploadId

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
            const grant = await presignUploadPart(activeUploadId, partNumber)
            const targetUrl = resolveApiUrl(grant.url)
            const putRes = await fetch(targetUrl, {
              method: grant.method || 'PUT',
              headers: grant.headers,
              body: chunk,
              credentials: grant.url.startsWith('/') ? 'include' : 'omit',
              signal,
            })
            if (!putRes.ok) {
              throw new Error(`Part ${partNumber} upload failed (${putRes.status})`)
            }
            const rawEtag = putRes.headers.get('ETag') || putRes.headers.get('etag')
            const etag = (rawEtag ? rawEtag.replaceAll('"', '') : '').trim()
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
      const blob = await completeUploadSession(activeUploadId, parts)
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
        const fresh = await createUploadSession({
          expectedSha256: sha256,
          sizeBytes: file.size,
          mimeType,
          multipart: false,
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
        if (!fresh.uploadId || !uploadGrant?.url) {
          throw new Error('Upload session missing uploadGrant')
        }
        onUploadId?.(fresh.uploadId)
      }
      onProgress?.(30, 'uploading')
      const targetUrl = resolveApiUrl(uploadGrant.url)
      const putRes = await fetch(targetUrl, {
        method: uploadGrant.method || 'PUT',
        headers: {
          'Content-Type': mimeType,
          ...(uploadGrant.headers ?? {}),
        },
        body: file,
        credentials: uploadGrant.url.startsWith('/') ? 'include' : 'omit',
        signal,
      })
      if (!putRes.ok) {
        throw new Error(`Blob upload failed (${putRes.status})`)
      }
      onProgress?.(92, 'completing')
      const blob = await completeUploadSession(activeUploadId)
      onProgress?.(100, 'completing')
      return {
        sha256: blob.sha256,
        deduplicated: false,
        sizeBytes: blob.sizeBytes,
        mimeType: blob.mimeType,
      }
    }
  } catch (err) {
    const isAbort = err instanceof DOMException && err.name === 'AbortError'
    if (!isAbort || abortOnCancel) {
      await abortUploadSession(activeUploadId).catch(() => {})
    }
    throw err
  }
}
