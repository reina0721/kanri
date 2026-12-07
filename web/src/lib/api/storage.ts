import { apiRequest } from './client'

export interface BlobMeta {
  sha256: string
  sizeBytes: number
  mimeType: string
  createdAt: string
}

export interface UploadGrant {
  url: string
  method: string
  headers?: Record<string, string>
  expiresAt: string
}

export interface UploadSession {
  alreadyExists: boolean
  blob?: BlobMeta
  uploadId?: string
  mode?: string
  uploadGrant?: UploadGrant
  expiresAt?: string
}

export async function computeFileSHA256(file: Blob): Promise<string> {
  const buf = await file.arrayBuffer()
  const digest = await crypto.subtle.digest('SHA-256', buf)
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('')
}

export async function checkBlobs(
  hashes: string[],
): Promise<{ existing: string[]; missing: string[] }> {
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

export async function completeUploadSession(
  uploadId: string,
  parts?: Array<{ partNumber: number; etag: string }>,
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

const MULTIPART_THRESHOLD = 16 * 1024 * 1024 // 16 MiB
const PART_SIZE = 8 * 1024 * 1024 // 8 MiB

export async function uploadBlobWithDedup(
  file: File,
  onProgress?: (percent: number, phase: 'hashing' | 'uploading' | 'completing' | 'dedup') => void,
): Promise<{ sha256: string; deduplicated: boolean; sizeBytes: number; mimeType: string }> {
  onProgress?.(5, 'hashing')
  const sha256 = await computeFileSHA256(file)
  const mimeType = file.type || 'application/octet-stream'

  const useMultipart = file.size > MULTIPART_THRESHOLD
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

  try {
    if (session.mode === 'multipart') {
      const totalParts = Math.max(1, Math.ceil(file.size / PART_SIZE))
      const parts: Array<{ partNumber: number; etag: string }> = []
      for (let i = 0; i < totalParts; i++) {
        const partNumber = i + 1
        const chunk = file.slice(i * PART_SIZE, Math.min(file.size, (i + 1) * PART_SIZE))
        const grant = await presignUploadPart(session.uploadId, partNumber)
        const putRes = await fetch(grant.url, {
          method: grant.method || 'PUT',
          headers: grant.headers,
          body: chunk,
          credentials: grant.url.startsWith('/') ? 'include' : 'omit',
        })
        if (!putRes.ok) {
          throw new Error(`Part ${partNumber} upload failed (${putRes.status})`)
        }
        const etag = putRes.headers.get('ETag') || putRes.headers.get('etag') || `part-${partNumber}`
        parts.push({ partNumber, etag: etag.replaceAll('"', '') })
        onProgress?.(Math.min(92, Math.round(15 + ((i + 1) / totalParts) * 77)), 'uploading')
      }
      onProgress?.(95, 'completing')
      const blob = await completeUploadSession(session.uploadId, parts)
      onProgress?.(100, 'completing')
      return {
        sha256: blob.sha256,
        deduplicated: false,
        sizeBytes: blob.sizeBytes,
        mimeType: blob.mimeType,
      }
    } else {
      const grant = session.uploadGrant
      if (!grant?.url) {
        throw new Error('Upload session missing uploadGrant')
      }
      onProgress?.(30, 'uploading')
      const putRes = await fetch(grant.url, {
        method: grant.method || 'PUT',
        headers: {
          'Content-Type': mimeType,
          ...(grant.headers ?? {}),
        },
        body: file,
        credentials: grant.url.startsWith('/') ? 'include' : 'omit',
      })
      if (!putRes.ok) {
        throw new Error(`Blob upload failed (${putRes.status})`)
      }
      onProgress?.(92, 'completing')
      const blob = await completeUploadSession(session.uploadId)
      onProgress?.(100, 'completing')
      return {
        sha256: blob.sha256,
        deduplicated: false,
        sizeBytes: blob.sizeBytes,
        mimeType: blob.mimeType,
      }
    }
  } catch (err) {
    await abortUploadSession(session.uploadId).catch(() => {})
    throw err
  }
}
