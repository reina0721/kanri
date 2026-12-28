'use client'

import { createSHA256, type IHasher } from 'hash-wasm'
import pLimit from 'p-limit'
import {
  apiRequest,
  apiRequestWithMeta,
  KanriApiError,
  nodesAPI,
  resolveApiUrl,
  unwrapList,
  type PageMeta,
  type PublicSiteConfig,
} from '@/lib/api'

// ---------------------------------------------------------------------------
// Node URI protocol (kanri-node://<spaceId>/<nodeId>)
// ---------------------------------------------------------------------------

export const KANRI_NODE_PROTOCOL = 'kanri-node'

export interface KanriNodeRef {
  spaceId: string
  nodeId: string
}

const SAFE_NODE_ID_RE = /^[a-zA-Z0-9_-]+$/

export function buildKanriNodeUri(spaceId: string, nodeId: string): string {
  if (!SAFE_NODE_ID_RE.test(spaceId) || !SAFE_NODE_ID_RE.test(nodeId)) {
    throw new TypeError('Invalid Kanri node reference')
  }
  return `${KANRI_NODE_PROTOCOL}://${spaceId}/${nodeId}`
}

export function parseKanriNodeUri(raw: string): KanriNodeRef | null {
  if (!raw || !raw.startsWith(`${KANRI_NODE_PROTOCOL}://`)) return null
  const rest = raw.slice(`${KANRI_NODE_PROTOCOL}://`.length)
  const slash = rest.indexOf('/')
  if (slash <= 0) return null
  const spaceId = rest.slice(0, slash)
  const nodeId = rest.slice(slash + 1).split(/[?#]/)[0] ?? ''
  if (!SAFE_NODE_ID_RE.test(spaceId) || !SAFE_NODE_ID_RE.test(nodeId)) return null
  return { spaceId, nodeId }
}

const IMAGE_EXT_RE = /\.(png|jpe?g|gif|webp|avif|svg|bmp|ico)$/i

export function isImageAttachment(name?: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind?.toLowerCase() === 'image') return true
  if (mimeType?.toLowerCase().startsWith('image/')) return true
  if (name && IMAGE_EXT_RE.test(name)) return true
  return false
}

export interface ResolvedNodeAttachment {
  name: string
  mimeType?: string
  previewKind?: string
  sizeBytes?: number
  previewUrl?: string
  rawStreamUrl?: string
  downloadUrl?: string
}

export async function resolveKanriNodeAttachment(
  ref: KanriNodeRef,
  signal?: AbortSignal,
): Promise<ResolvedNodeAttachment> {
  const res = await apiRequest<Record<string, unknown>>(
    `/api/v1/spaces/${encodeURIComponent(ref.spaceId)}/nodes/${encodeURIComponent(ref.nodeId)}/preview-session`,
    {
      method: 'POST',
      query: { purpose: 'embed' },
      signal,
    },
  )
  const streamUrl =
    (typeof res.streamUrl === 'string' && res.streamUrl) ||
    (typeof res.url === 'string' && res.url) ||
    ''
  const rawStreamUrl =
    (typeof res.rawStreamUrl === 'string' && res.rawStreamUrl) || streamUrl
  return {
    name:
      (typeof res.filename === 'string' && res.filename) ||
      (typeof res.name === 'string' && res.name) ||
      ref.nodeId,
    mimeType: typeof res.mimeType === 'string' ? res.mimeType : undefined,
    previewKind: typeof res.previewKind === 'string' ? res.previewKind : undefined,
    sizeBytes: typeof res.sizeBytes === 'number' ? res.sizeBytes : undefined,
    previewUrl: streamUrl ? resolveApiUrl(streamUrl) : undefined,
    rawStreamUrl: rawStreamUrl ? resolveApiUrl(rawStreamUrl) : undefined,
    downloadUrl:
      typeof res.downloadUrl === 'string' ? resolveApiUrl(res.downloadUrl) : undefined,
  }
}

// ---------------------------------------------------------------------------
// Collaboration API (/collab/session, /collab/presence, /collab/archive, WS)
// ---------------------------------------------------------------------------

export type CollabModality = 'page' | 'canvas' | 'sheet' | 'code'

export interface CollabSessionPayload {
  spaceId: string
  nodeId: string
  modality?: CollabModality
  docField?: string
  ticket: string
  expiresAt: string
  participants?: number
  readOnly: boolean
  offlineCacheAllow?: boolean
  baseVersionNo?: number
  aclEpoch?: number
  wsPath: string
}

export interface CollabPeerPresence {
  accountId: string
  displayName?: string
  avatar?: string
  connectedAt?: string
}

export interface CollabArchiveResult {
  nodeId: string
  versionNo: number
  revisionNo?: number
  blobHash?: string
  sizeBytes?: number
  archivedAt?: string
}

export async function createCollabSession(
  spaceId: string,
  nodeId: string,
  options?: { modality?: CollabModality; signal?: AbortSignal },
): Promise<CollabSessionPayload> {
  return apiRequest<CollabSessionPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/session`,
    {
      method: 'POST',
      body: options?.modality ? { modality: options.modality } : undefined,
      signal: options?.signal,
    },
  )
}

export async function getCollabPresence(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<CollabPeerPresence[]> {
  const res = await apiRequest<{ participants?: CollabPeerPresence[] } | CollabPeerPresence[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/presence`,
    { signal },
  )
  if (Array.isArray(res)) return res
  return Array.isArray(res?.participants) ? res.participants : []
}

export async function archiveCollab(
  spaceId: string,
  nodeId: string,
  payload?: { changeNote?: string },
): Promise<CollabArchiveResult> {
  return apiRequest<CollabArchiveResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/archive`,
    {
      method: 'POST',
      body: payload?.changeNote ? { changeNote: payload.changeNote } : {},
    },
  )
}

export function buildCollabWsUrl(wsPath: string, baseOverride?: string): string {
  const trimmed = baseOverride?.trim().replace(/\/+$/, '')
  if (trimmed && wsPath.startsWith('/')) {
    const wsBase = trimmed
      .replace(/^http:\/\//i, 'ws://')
      .replace(/^https:\/\//i, 'wss://')
    return `${wsBase}${wsPath}`
  }
  const resolved = resolveApiUrl(wsPath)
  if (/^wss?:\/\//i.test(resolved)) return resolved
  if (/^https?:\/\//i.test(resolved)) {
    return resolved.replace(/^http:\/\//i, 'ws://').replace(/^https:\/\//i, 'wss://')
  }
  const proto =
    typeof window !== 'undefined' && window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const host = typeof window !== 'undefined' ? window.location.host : 'localhost'
  return `${proto}//${host}${resolved.startsWith('/') ? resolved : `/${resolved}`}`
}

// ---------------------------------------------------------------------------
// Node Locks API
// ---------------------------------------------------------------------------

export interface NodeLockInfo {
  nodeId: string
  spaceId?: string
  holderAccountId: string
  holderName?: string
  kind: 'exclusive' | 'advisory' | string
  reason?: string
  expiresAt: string
  createdAt?: string
}

export async function getNodeLock(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<{ locked: boolean; lock: NodeLockInfo | null }> {
  const res = await apiRequest<{ locked?: boolean; lock?: NodeLockInfo | null }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { signal },
  )
  return {
    locked: Boolean(res?.locked && res?.lock),
    lock: res?.lock ?? null,
  }
}

export async function acquireNodeLock(
  spaceId: string,
  nodeId: string,
  payload?: { kind?: 'exclusive' | 'advisory'; reason?: string; ttlMinutes?: number },
): Promise<NodeLockInfo> {
  return apiRequest<NodeLockInfo>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { method: 'POST', body: payload ?? { kind: 'exclusive', ttlMinutes: 30 } },
  )
}

export async function renewNodeLock(
  spaceId: string,
  nodeId: string,
  ttlMinutes = 30,
): Promise<NodeLockInfo> {
  return apiRequest<NodeLockInfo>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { method: 'PATCH', body: { ttlMinutes } },
  )
}

export async function releaseNodeLock(
  spaceId: string,
  nodeId: string,
  force = false,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { method: 'DELETE', query: force ? { force: true } : undefined },
  )
}

// ---------------------------------------------------------------------------
// Reactions, Suggestions (Track Changes), Polls
// ---------------------------------------------------------------------------

export interface DocReactionGroup {
  emoji: string
  count: number
  accountIds: string[]
  meReacted: boolean
}

export interface DocSuggestion {
  suggestionId: string
  spaceId: string
  nodeId: string
  authorAccountId: string
  quote: string
  proposedText: string
  anchorJson?: string
  status: 'open' | 'accepted' | 'rejected' | 'withdrawn' | string
  reviewedBy?: string
  reviewedAt?: string
  createdAt: string
  updatedAt: string
}

export interface DocPollSummary {
  pollId: string
  spaceId: string
  nodeId: string
  title?: string
  options?: string[]
  counts: Record<string, number>
  totalVotes: number
  myOption?: string
}

export async function listDocReactions(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<DocReactionGroup[]> {
  const res = await apiRequest<DocReactionGroup[] | { items?: DocReactionGroup[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/reactions`,
    { signal },
  )
  return unwrapList(res)
}

export async function toggleDocReaction(
  spaceId: string,
  nodeId: string,
  emoji: string,
): Promise<DocReactionGroup[]> {
  const res = await apiRequest<DocReactionGroup[] | { items?: DocReactionGroup[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/reactions/toggle`,
    { method: 'POST', body: { emoji } },
  )
  return unwrapList(res)
}

export async function listDocSuggestions(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<DocSuggestion[]> {
  const res = await apiRequest<DocSuggestion[] | { items?: DocSuggestion[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/suggestions`,
    { signal },
  )
  return unwrapList(res)
}

export async function createDocSuggestion(
  spaceId: string,
  nodeId: string,
  payload: { quote: string; proposedText: string; anchorJson?: string },
): Promise<DocSuggestion> {
  return apiRequest<DocSuggestion>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/suggestions`,
    { method: 'POST', body: payload },
  )
}

export async function decideDocSuggestion(
  spaceId: string,
  nodeId: string,
  suggestionId: string,
  action: 'accept' | 'reject' | 'withdraw',
): Promise<DocSuggestion> {
  return apiRequest<DocSuggestion>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/suggestions/${encodeURIComponent(suggestionId)}/${action}`,
    { method: 'POST', body: {} },
  )
}

export async function getDocPoll(
  spaceId: string,
  nodeId: string,
  pollId: string,
  signal?: AbortSignal,
): Promise<DocPollSummary> {
  return apiRequest<DocPollSummary>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/polls/${encodeURIComponent(pollId)}`,
    { signal },
  )
}

export async function upsertDocPoll(
  spaceId: string,
  nodeId: string,
  pollId: string,
  payload: { title: string; options: string[] },
): Promise<DocPollSummary> {
  return apiRequest<DocPollSummary>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/polls/${encodeURIComponent(pollId)}`,
    { method: 'PUT', body: payload },
  )
}

export async function voteDocPoll(
  spaceId: string,
  nodeId: string,
  pollId: string,
  optionKey: string,
): Promise<DocPollSummary> {
  return apiRequest<DocPollSummary>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/polls/${encodeURIComponent(pollId)}/vote`,
    { method: 'POST', body: { optionKey } },
  )
}

// ---------------------------------------------------------------------------
// Doc Tasks Sync, Links Suggest, Employee Directory, AI Assist, Approvals
// ---------------------------------------------------------------------------

export async function syncDocTasks(
  spaceId: string,
  nodeId: string,
  items: Array<{ blockRef: string; title: string; checked: boolean; assigneeIds?: string[] }>,
): Promise<unknown[]> {
  const res = await apiRequest<unknown[] | { items?: unknown[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/doc-tasks/sync`,
    { method: 'POST', body: { items } },
  )
  return unwrapList(res)
}

export interface LinkSuggestionItem {
  spaceId: string
  spaceName?: string
  nodeId: string
  title: string
  name?: string
  path?: string
}

export async function suggestInternalLinks(params: {
  q?: string
  spaceId?: string
  limit?: number
  signal?: AbortSignal
}): Promise<LinkSuggestionItem[]> {
  const res = await apiRequest<LinkSuggestionItem[] | { items?: LinkSuggestionItem[] }>(
    '/api/v1/links/suggest',
    {
      query: { q: params.q, spaceId: params.spaceId, limit: params.limit ?? 20 },
      signal: params.signal,
    },
  )
  return unwrapList(res)
}

export interface DirectoryUserCard {
  accountId: string
  username: string
  nickname?: string
  avatar?: string
  department?: string
  jobTitle?: string
  email?: string
}

export async function searchUserDirectory(params: {
  q?: string
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: DirectoryUserCard[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<DirectoryUserCard[] | { items?: DirectoryUserCard[] }>(
    '/api/v1/users/directory',
    {
      query: {
        q: params.q,
        page: params.page ?? 1,
        pageSize: params.pageSize ?? 15,
      },
      signal: params.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function resolveUserCards(
  accountIds: string[],
): Promise<Record<string, DirectoryUserCard>> {
  const unique = Array.from(new Set(accountIds.map((id) => id.trim()).filter(Boolean)))
  if (unique.length === 0) return {}
  const data = await apiRequest<{ users?: Record<string, DirectoryUserCard> }>(
    '/api/v1/users/resolve',
    { method: 'POST', body: { accountIds: unique.slice(0, 100) } },
  )
  return data?.users ?? {}
}

export type CloudDocAiAction =
  | 'polish'
  | 'summarize'
  | 'translate'
  | 'expand'
  | 'action_items'
  | 'suggest_tags'

export interface AiAssistResult {
  action: string
  result: string
  tags?: string[]
  model?: string
}

export async function runAiAssist(
  action: CloudDocAiAction,
  content: string,
): Promise<AiAssistResult> {
  // Backend /api/v1/ai/assist strictly accepts "summarize" | "polish" | "suggest_tags".
  // Map extended inline writing actions onto the validated backend actions with crisp directives.
  let wireAction: 'summarize' | 'polish' | 'suggest_tags' = 'polish'
  let wireContent = content

  switch (action) {
    case 'summarize':
      wireAction = 'summarize'
      break
    case 'suggest_tags':
      wireAction = 'suggest_tags'
      break
    case 'polish':
      wireAction = 'polish'
      break
    case 'translate': {
      const hasCjk = /[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/.test(content)
      wireAction = 'polish'
      wireContent = hasCjk
        ? `[Translate into fluent, natural English while preserving Markdown structure and formatting. Output only the translation.]\n\n${content}`
        : `[Translate into fluent, natural Simplified Chinese while preserving Markdown structure and formatting. Output only the translation.]\n\n${content}`
      break
    }
    case 'expand':
      wireAction = 'polish'
      wireContent = `[Expand the following passage with clear, helpful supporting details, examples, and structure in the same language. Output only the expanded Markdown.]\n\n${content}`
      break
    case 'action_items':
      wireAction = 'summarize'
      wireContent = `[Extract all concrete action items from the following text as a Markdown checklist (- [ ] ...). Keep the same language.]\n\n${content}`
      break
  }

  return apiRequest<AiAssistResult>('/api/v1/ai/assist', {
    method: 'POST',
    body: { action: wireAction, content: wireContent },
    timeoutMs: 45_000,
  })
}

export async function submitApprovalFallback(
  spaceId: string,
  payload: {
    nodeId: string
    baseVersionNo?: number
    content: string
    mimeType?: string
    changeNote?: string
  },
): Promise<unknown> {
  return apiRequest(`/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals`, {
    method: 'POST',
    body: payload,
  })
}

// ---------------------------------------------------------------------------
// CAS Blob Upload + Space Attachment Node Creation
// ---------------------------------------------------------------------------

interface BlobMeta {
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

interface UploadSessionResponse {
  alreadyExists: boolean
  blob?: BlobMeta
  uploadId?: string
  mode?: string
  uploadGrant?: UploadGrant
  fallbackGrant?: UploadGrant
}

const hasherPool: IHasher[] = []

async function computeSha256Hex(file: Blob, signal?: AbortSignal): Promise<string> {
  const hasher = hasherPool.pop() ?? (await createSHA256())
  hasher.init()
  try {
    const sliceSize = 4 * 1024 * 1024
    let offset = 0
    while (offset < file.size) {
      if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
      const buf = await file.slice(offset, Math.min(file.size, offset + sliceSize)).arrayBuffer()
      hasher.update(new Uint8Array(buf))
      offset += sliceSize
    }
    return hasher.digest('hex')
  } finally {
    if (hasherPool.length < 4) hasherPool.push(hasher)
  }
}

async function putToGrant(
  grant: UploadGrant,
  fallback: UploadGrant | undefined,
  body: Blob,
  contentType?: string,
  signal?: AbortSignal,
): Promise<string> {
  const attempt = async (g: UploadGrant): Promise<Response> => {
    const headers = new Headers(g.headers ?? {})
    if (contentType && !headers.has('content-type')) {
      headers.set('Content-Type', contentType)
    }
    const url = resolveApiUrl(g.url)
    const isSameOrigin = !/^https?:\/\//i.test(g.url)
    const res = await fetch(url, {
      method: g.method || 'PUT',
      headers,
      body,
      credentials: isSameOrigin ? 'include' : 'omit',
      signal,
    })
    if (!res.ok) {
      throw new KanriApiError(res.status, `upload.http_${res.status}`, `Upload failed (${res.status})`)
    }
    return res
  }

  let res: Response
  try {
    res = await attempt(grant)
  } catch (err) {
    if (fallback && !(err instanceof DOMException && err.name === 'AbortError')) {
      res = await attempt(fallback)
    } else {
      throw err
    }
  }
  const headerEtag = (res.headers.get('ETag') || res.headers.get('etag') || '').replaceAll('"', '').trim()
  if (headerEtag) return headerEtag
  try {
    const json = (await res.clone().json()) as { etag?: string; data?: { etag?: string } }
    return (json?.data?.etag ?? json?.etag ?? '').replaceAll('"', '').trim()
  } catch {
    return ''
  }
}

function sanitizeAttachmentName(raw: string): string {
  const cleaned = raw
    // eslint-disable-next-line no-control-regex
    .replace(/[<>:"/\\|?*\u0000-\u001f]/g, '_')
    .replace(/[. ]+$/, '')
    .trim()
  return cleaned.slice(0, 200) || `attachment-${Date.now()}`
}

async function resolveAttachmentFolderId(
  spaceId: string,
  parentId: string | undefined,
  subfolder: string | undefined,
): Promise<string | undefined> {
  const cleaned = (subfolder ?? '').trim().replace(/^\/+|\/+$/g, '')
  if (!cleaned) return parentId
  const segments = cleaned
    .split('/')
    .map((s) => sanitizeAttachmentName(s))
    .filter((s) => s && s !== '.' && s !== '..')
  let current = parentId
  for (const seg of segments) {
    const { items } = await nodesAPI.listTree(spaceId, { parentId: current, pageSize: 100 })
    const found = items.find((n) => n.kind === 'folder' && n.name.toLowerCase() === seg.toLowerCase())
    if (found) {
      current = found.nodeId
      continue
    }
    try {
      const created = await nodesAPI.createFolder(spaceId, { parentId: current, name: seg })
      current = created.nodeId
    } catch (err) {
      if (err instanceof KanriApiError && err.status === 409) {
        const retry = await nodesAPI.listTree(spaceId, { parentId: current, pageSize: 100 })
        const retryFound = retry.items.find(
          (n) => n.kind === 'folder' && n.name.toLowerCase() === seg.toLowerCase(),
        )
        if (retryFound) {
          current = retryFound.nodeId
          continue
        }
      }
      throw err
    }
  }
  return current
}

export interface UploadedDocAttachment {
  uri: string
  nodeId: string
  name: string
  mimeType: string
  sizeBytes: number
}

export async function uploadCloudDocAttachment(params: {
  spaceId: string
  parentId?: string
  file: File
  portal?: PublicSiteConfig['portal']
  signal?: AbortSignal
  onProgress?: (percent: number) => void
}): Promise<UploadedDocAttachment> {
  const { spaceId, parentId, file, portal, signal, onProgress } = params
  const mimeType = file.type || 'application/octet-stream'
  const thresholdBytes = (portal?.uploadMultipartThresholdMb ?? 16) * 1024 * 1024
  const chunkSizeBytes = Math.max(5, portal?.uploadChunkSizeMb ?? 8) * 1024 * 1024
  const concurrency = Math.max(1, Math.min(6, portal?.uploadConcurrency ?? 3))

  onProgress?.(5)
  const sha256 = await computeSha256Hex(file, signal)
  onProgress?.(18)

  const check = await apiRequest<{ existing?: Record<string, BlobMeta> }>(
    '/api/v1/storage/blobs/check',
    { method: 'POST', body: { hashes: [sha256] }, signal },
  ).catch(() => ({ existing: {} as Record<string, BlobMeta> }))

  let finalHash = sha256
  if (!check.existing?.[sha256]) {
    const multipart = file.size >= thresholdBytes
    const session = await apiRequest<UploadSessionResponse>('/api/v1/storage/uploads', {
      method: 'POST',
      body: {
        expectedSha256: sha256,
        sizeBytes: file.size,
        mimeType,
        filename: file.name,
        multipart,
      },
      signal,
    })

    if (session.alreadyExists) {
      finalHash = session.blob?.sha256 || sha256
      onProgress?.(90)
    } else if (session.uploadId) {
      const uploadId = session.uploadId
      try {
        if (session.mode === 'multipart') {
          const totalParts = Math.max(1, Math.ceil(file.size / chunkSizeBytes))
          const limit = pLimit(concurrency)
          let done = 0
          const parts: Array<{ partNumber: number; etag: string }> = []
          await Promise.all(
            Array.from({ length: totalParts }, (_, idx) =>
              limit(async () => {
                const partNumber = idx + 1
                const grant = await apiRequest<UploadGrant>(
                  `/api/v1/storage/uploads/${encodeURIComponent(uploadId)}/parts`,
                  { method: 'POST', body: { partNumber }, signal },
                )
                const slice = file.slice(idx * chunkSizeBytes, Math.min(file.size, (idx + 1) * chunkSizeBytes))
                const etag = await putToGrant(grant, grant.fallbackGrant, slice, undefined, signal)
                const finalEtag = etag || `part-${partNumber}`
                parts.push({ partNumber, etag: finalEtag })
                await apiRequest(
                  `/api/v1/storage/uploads/${encodeURIComponent(uploadId)}/parts/${partNumber}/ack`,
                  { method: 'POST', body: { etag: finalEtag }, signal },
                ).catch(() => {})
                done += 1
                onProgress?.(Math.min(88, 20 + Math.round((done / totalParts) * 68)))
              }),
            ),
          )
          parts.sort((a, b) => a.partNumber - b.partNumber)
          const completed = await apiRequest<BlobMeta>(
            `/api/v1/storage/uploads/${encodeURIComponent(uploadId)}/complete`,
            { method: 'POST', body: { parts }, signal },
          )
          finalHash = completed.sha256 || sha256
        } else {
          if (!session.uploadGrant?.url) {
            throw new Error('Upload session missing uploadGrant')
          }
          onProgress?.(35)
          await putToGrant(
            session.uploadGrant,
            session.fallbackGrant ?? session.uploadGrant.fallbackGrant,
            file,
            mimeType,
            signal,
          )
          onProgress?.(85)
          const completed = await apiRequest<BlobMeta>(
            `/api/v1/storage/uploads/${encodeURIComponent(uploadId)}/complete`,
            { method: 'POST', body: {}, signal },
          )
          finalHash = completed.sha256 || sha256
        }
      } catch (err) {
        await apiRequest(`/api/v1/storage/uploads/${encodeURIComponent(uploadId)}`, {
          method: 'DELETE',
        }).catch(() => {})
        throw err
      }
    }
  }

  const targetParentId = await resolveAttachmentFolderId(
    spaceId,
    parentId,
    portal?.editorAttachmentSubfolder,
  )

  const baseName = sanitizeAttachmentName(file.name)
  let created
  try {
    created = await nodesAPI.createFile(spaceId, {
      parentId: targetParentId,
      name: baseName,
      blobHash: finalHash,
      mimeType,
    })
  } catch (err) {
    if (err instanceof KanriApiError && err.status === 409) {
      const suffix = Math.random().toString(36).slice(2, 7)
      created = await nodesAPI.createFile(spaceId, {
        parentId: targetParentId,
        name: `${suffix}-${baseName}`,
        blobHash: finalHash,
        mimeType,
      })
    } else {
      throw err
    }
  }

  onProgress?.(100)
  return {
    uri: buildKanriNodeUri(spaceId, created.nodeId),
    nodeId: created.nodeId,
    name: created.name,
    mimeType,
    sizeBytes: file.size,
  }
}

// ---------------------------------------------------------------------------
// Error classifiers
// ---------------------------------------------------------------------------

export function isApprovalRequiredError(err: unknown): boolean {
  return (
    err instanceof KanriApiError &&
    (err.status === 403 || err.status === 409) &&
    (err.code === 'spaces.approval_required' || err.code === 'collab.approval_required')
  )
}

export function isConflictError(err: unknown): boolean {
  return err instanceof KanriApiError && err.status === 409
}

export function isForbiddenOrUnauthorized(err: unknown): boolean {
  return err instanceof KanriApiError && (err.status === 401 || err.status === 403)
}
