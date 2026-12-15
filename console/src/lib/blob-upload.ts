import { createSHA256 } from 'hash-wasm'
import { apiRequest } from './api-client'

export interface ConsoleBlobMeta {
  sha256: string
  sizeBytes: number
  mimeType: string
}

interface UploadGrant {
  url: string
  method: string
  headers?: Record<string, string>
  fallbackGrant?: UploadGrant
}

interface UploadSession {
  alreadyExists: boolean
  blob?: ConsoleBlobMeta
  uploadId?: string
  uploadGrant?: UploadGrant
  fallbackGrant?: UploadGrant
}

const HASH_SLICE_BYTES = 4 * 1024 * 1024

export async function computeBlobSHA256(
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

async function sendGrantPut(
  grant: UploadGrant,
  file: Blob,
  mimeType: string,
  signal?: AbortSignal,
  onProgress?: (pct: number) => void,
): Promise<void> {
  const headers: Record<string, string> = { ...(grant.headers ?? {}) }
  const hasContentType = Object.keys(headers).some((k) => k.toLowerCase() === 'content-type')
  if (!hasContentType && mimeType) {
    headers['Content-Type'] = mimeType
  }
  const sameOrigin =
    grant.url.startsWith('/') ||
    (typeof window !== 'undefined' && grant.url.startsWith(window.location.origin))
  const res = await fetch(grant.url, {
    method: grant.method || 'PUT',
    headers,
    body: file,
    credentials: sameOrigin ? 'include' : 'omit',
    signal,
  })
  if (!res.ok) {
    throw new Error(`Upload failed (${res.status})`)
  }
  onProgress?.(95)
}

export async function uploadConsoleBlob(
  file: File,
  options?: {
    signal?: AbortSignal
    onProgress?: (percent: number) => void
  },
): Promise<ConsoleBlobMeta> {
  const mimeType = file.type || 'application/octet-stream'
  const sha256 = await computeBlobSHA256(
    file,
    (pct) => options?.onProgress?.(Math.round(pct * 0.25)),
    options?.signal,
  )
  const session = await apiRequest<UploadSession>({
    method: 'POST',
    url: '/api/v1/storage/uploads',
    data: {
      expectedSha256: sha256,
      sizeBytes: file.size,
      mimeType,
      multipart: false,
    },
    signal: options?.signal,
  })
  if (session.alreadyExists && session.blob) {
    options?.onProgress?.(100)
    return session.blob
  }
  if (!session.uploadId || !session.uploadGrant) {
    throw new Error('Upload session did not return a valid upload grant')
  }
  options?.onProgress?.(40)
  const fallback = session.fallbackGrant ?? session.uploadGrant.fallbackGrant
  try {
    await sendGrantPut(session.uploadGrant, file, mimeType, options?.signal, options?.onProgress)
  } catch (err) {
    if (options?.signal?.aborted || !fallback) throw err
    await sendGrantPut(fallback, file, mimeType, options?.signal, options?.onProgress)
  }
  const completed = await apiRequest<ConsoleBlobMeta>({
    method: 'POST',
    url: `/api/v1/storage/uploads/${encodeURIComponent(session.uploadId)}/complete`,
    data: {},
    signal: options?.signal,
  })
  options?.onProgress?.(100)
  return completed
}
