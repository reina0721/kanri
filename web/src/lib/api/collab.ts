import { apiRequest, resolveApiUrl } from './client'
import type {
  CollabArchiveRequest,
  CollabArchiveResult,
  CollabModality,
  CollabPeerPresence,
  CollabPresencePayload,
  CollabSessionContract,
  CollabSessionPayload,
  CollabSessionRequest,
} from '@kanri/contracts-sdk'

export type {
  CollabArchiveRequest,
  CollabArchiveResult,
  CollabModality,
  CollabPeerPresence,
  CollabPresencePayload,
  CollabSessionContract,
  CollabSessionPayload,
  CollabSessionRequest,
}

/** @deprecated Prefer `CollabModality`. */
export type CollabDocMode = CollabModality

/** @deprecated Prefer `CollabPeerPresence`. */
export type CollabPresencePeer = CollabPeerPresence

/** Canonical Yjs primary root shared-type field names assigned by `domains/collab/engine`. */
export const COLLAB_DOC_FIELDS = {
  page: 'blocks',
  canvas: 'canvas',
  sheet: 'sheets',
  code: 'codemirror',
} as const satisfies Record<CollabModality, string>

export const COLLAB_PAGE_META_FIELD = 'pageMeta' as const
export const COLLAB_ANNOTATIONS_FIELD = 'annotations' as const

export const COLLAB_WS_MSG_SYNC = 0 as const
export const COLLAB_WS_MSG_AWARENESS = 1 as const
export const COLLAB_WS_MSG_EPOCH_SYNC = 2 as const

export type CollabDocField = (typeof COLLAB_DOC_FIELDS)[CollabModality]

/** Server-pushed JSON control frames on `/collab/ws` (`domains/collab/engine`). */
export interface CollabControlMessage {
  type:
    | 'synced'
    | 'acl_updated'
    | 'acl_revoked'
    | 'checkpointed'
    | 'external_update'
    | 'write_rejected'
    | 'spotlight'
    | string
  readOnly?: boolean
  reason?: string
  aclEpoch?: number
  versionNo?: number
  revisionNo?: number
  modality?: CollabModality | string
  offlineCacheAllow?: boolean
}

export interface CreateCollabSessionOptions extends CollabSessionRequest {
  /** @deprecated Legacy alias for `modality`; always serialized on the wire as `{ modality }`. */
  mode?: CollabModality
  signal?: AbortSignal
}

export function resolveCollabDocField(
  session: Pick<CollabSessionPayload, 'modality' | 'docField'>,
  fallbackModality: CollabModality = 'page',
): string {
  const assigned = session.docField?.trim()
  if (assigned) return assigned
  return COLLAB_DOC_FIELDS[session.modality ?? fallbackModality]
}

export async function createCollabSession(
  spaceId: string,
  nodeId: string,
  options?: CreateCollabSessionOptions,
): Promise<CollabSessionContract> {
  const modality = options?.modality ?? options?.mode
  const body: CollabSessionRequest | undefined = modality ? { modality } : undefined
  return apiRequest<CollabSessionContract>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/session`,
    {
      method: 'POST',
      body,
      signal: options?.signal,
    },
  )
}

export async function getCollabPresence(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<CollabPresencePayload> {
  const res = await apiRequest<{ participants?: CollabPeerPresence[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/presence`,
    { signal },
  )
  return {
    participants: Array.isArray(res?.participants) ? res.participants : [],
  }
}

export async function archiveCollab(
  spaceId: string,
  nodeId: string,
  payload?: CollabArchiveRequest,
): Promise<CollabArchiveResult> {
  const body: CollabArchiveRequest = {}
  if (payload?.changeNote !== undefined) {
    body.changeNote = payload.changeNote
  }
  return apiRequest<CollabArchiveResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/archive`,
    {
      method: 'POST',
      body,
    },
  )
}

export function buildCollabWsUrl(wsPath: string, baseOverride?: string): string {
  const trimmedOverride = baseOverride?.trim().replace(/\/+$/, '')
  if (trimmedOverride && wsPath.startsWith('/')) {
    const wsBase = trimmedOverride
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
