import { apiRequest, resolveApiUrl } from './client'
import type { CollabArchiveResult, CollabSessionPayload } from './types'

export type CollabDocMode = 'page' | 'canvas' | 'sheet' | 'code'

export interface CollabPresencePeer {
  accountId: string
  displayName?: string
  avatarUrl?: string
  readOnly?: boolean
  connectedAt?: string
}

export interface CollabPresencePayload {
  spaceId: string
  nodeId: string
  mode: CollabDocMode
  active: boolean
  participants: number
  peers: CollabPresencePeer[]
}

export async function createCollabSession(
  spaceId: string,
  nodeId: string,
  options?: { mode?: CollabDocMode },
): Promise<CollabSessionPayload> {
  return apiRequest<CollabSessionPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/session`,
    {
      method: 'POST',
      body: options?.mode ? { mode: options.mode } : undefined,
    },
  )
}

export async function getCollabPresence(
  spaceId: string,
  nodeId: string,
): Promise<CollabPresencePayload> {
  return apiRequest<CollabPresencePayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/presence`,
  )
}

export async function archiveCollab(
  spaceId: string,
  nodeId: string,
  payload?: {
    content?: string
    changeNote?: string
  },
): Promise<CollabArchiveResult> {
  return apiRequest<CollabArchiveResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/collab/archive`,
    {
      method: 'POST',
      body: payload ?? {},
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
