'use client'

import { apiRequest, apiRequestWithMeta, unwrapList } from '@/lib/api/client'

export interface EmployeeDirectoryProfile {
  accountId: string
  uid?: number
  username: string
  nickname?: string
  avatar?: string
  department?: string
  jobTitle?: string
  email?: string
  signature?: string
}

export interface EmployeeLookupInput {
  accountId?: string
  uid?: number
  username?: string
  includeEmail?: boolean
  directorySearchEnabled?: boolean
}

const byAccountId = new Map<string, EmployeeDirectoryProfile>()
const byUid = new Map<number, EmployeeDirectoryProfile>()
const byUsername = new Map<string, EmployeeDirectoryProfile>()

function normalizeHandle(raw?: string | null): string {
  return (raw || '').trim().replace(/^@+/, '').toLowerCase()
}

export function cacheEmployeeProfile(profile: EmployeeDirectoryProfile): EmployeeDirectoryProfile {
  const existing =
    (profile.accountId ? byAccountId.get(profile.accountId) : undefined) ||
    (profile.uid ? byUid.get(profile.uid) : undefined) ||
    (profile.username ? byUsername.get(normalizeHandle(profile.username)) : undefined)

  const merged: EmployeeDirectoryProfile = {
    accountId: profile.accountId || existing?.accountId || '',
    uid: profile.uid ?? existing?.uid,
    username: profile.username || existing?.username || '',
    nickname: profile.nickname || existing?.nickname,
    avatar: profile.avatar || existing?.avatar,
    department: profile.department || existing?.department,
    jobTitle: profile.jobTitle || existing?.jobTitle,
    email: profile.email || existing?.email,
    signature: profile.signature || existing?.signature,
  }

  if (merged.accountId) byAccountId.set(merged.accountId, merged)
  if (typeof merged.uid === 'number' && merged.uid > 0) byUid.set(merged.uid, merged)
  const norm = normalizeHandle(merged.username)
  if (norm) byUsername.set(norm, merged)

  return merged
}

export function getCachedEmployeeProfile(input: {
  accountId?: string
  uid?: number
  username?: string
}): EmployeeDirectoryProfile | undefined {
  if (input.accountId) {
    const found = byAccountId.get(input.accountId.trim())
    if (found) return found
  }
  if (typeof input.uid === 'number' && input.uid > 0) {
    const found = byUid.get(input.uid)
    if (found) return found
  }
  if (input.username) {
    const found = byUsername.get(normalizeHandle(input.username))
    if (found) return found
  }
  return undefined
}

async function fetchPublicProfileByUid(
  uid: number,
  signal?: AbortSignal,
): Promise<EmployeeDirectoryProfile | null> {
  try {
    const data = await apiRequest<EmployeeDirectoryProfile>(
      `/api/v1/users/${encodeURIComponent(String(uid))}`,
      { signal },
    )
    if (!data || (!data.accountId && !data.username && !data.uid)) return null
    return cacheEmployeeProfile(data)
  } catch {
    return null
  }
}

async function fetchDirectorySearch(
  q: string,
  signal?: AbortSignal,
): Promise<EmployeeDirectoryProfile[]> {
  try {
    const res = await apiRequestWithMeta<
      EmployeeDirectoryProfile[] | { items?: EmployeeDirectoryProfile[] }
    >('/api/v1/users/directory', {
      query: { q: q.trim() || undefined, page: 1, pageSize: 15 },
      signal,
    })
    const items = unwrapList(res.data)
    return items.map((item) => cacheEmployeeProfile(item))
  } catch {
    return []
  }
}

async function resolveByAccountId(
  accountId: string,
  signal?: AbortSignal,
): Promise<EmployeeDirectoryProfile | null> {
  try {
    const data = await apiRequest<{ users?: Record<string, EmployeeDirectoryProfile> }>(
      '/api/v1/users/resolve',
      {
        method: 'POST',
        body: { accountIds: [accountId] },
        signal,
      },
    )
    const found = data?.users?.[accountId]
    if (!found) return null
    return cacheEmployeeProfile(found)
  } catch {
    return null
  }
}

/**
 * Resolves and caches an employee's public directory card from:
 * - `GET /api/v1/users/{uid}` (full public profile including signature)
 * - `POST /api/v1/users/resolve` (reliable accountId -> card lookup)
 * - `GET /api/v1/users/directory` (username lookup & email enrichment when directoryShowEmail=true)
 */
export async function fetchEmployeeProfile(
  input: EmployeeLookupInput,
  signal?: AbortSignal,
): Promise<EmployeeDirectoryProfile | null> {
  const accountId = input.accountId?.trim() || undefined
  const uid = typeof input.uid === 'number' && input.uid > 0 ? input.uid : undefined
  const username = normalizeHandle(input.username) || undefined
  const canSearchDirectory = input.directorySearchEnabled !== false
  const wantsEmail = Boolean(input.includeEmail && canSearchDirectory)

  let resolved: EmployeeDirectoryProfile | null = getCachedEmployeeProfile({
    accountId,
    uid,
    username,
  }) ?? null

  // 1. Direct UID lookup gives the richest public profile (including signature)
  if (uid && (!resolved || !resolved.signature)) {
    const byId = await fetchPublicProfileByUid(uid, signal)
    if (byId) resolved = byId
  }

  // 2. AccountID lookup via /api/v1/users/resolve, then enrich via /api/v1/users/{uid}
  if (!resolved && accountId) {
    const card = await resolveByAccountId(accountId, signal)
    if (card) {
      resolved = card
      if (card.uid && !card.signature) {
        const enriched = await fetchPublicProfileByUid(card.uid, signal)
        if (enriched) resolved = enriched
      }
    }
  }

  // 3. Username lookup via /api/v1/users/directory
  if (!resolved && username && canSearchDirectory) {
    const matches = await fetchDirectorySearch(username, signal)
    const exact =
      matches.find((u) => normalizeHandle(u.username) === username) ||
      matches.find((u) => accountId && u.accountId === accountId) ||
      matches[0]
    if (exact) {
      resolved = exact
      if (exact.uid && !exact.signature) {
        const enriched = await fetchPublicProfileByUid(exact.uid, signal)
        if (enriched) resolved = enriched
      }
    }
  }

  // 4. Optional email enrichment from /api/v1/users/directory when policy allows email visibility
  if (resolved && wantsEmail && !resolved.email) {
    const queryTerm = resolved.username || resolved.nickname || ''
    if (queryTerm) {
      const matches = await fetchDirectorySearch(queryTerm, signal)
      const hit = matches.find(
        (u) =>
          (resolved?.accountId && u.accountId === resolved.accountId) ||
          (resolved?.uid && u.uid === resolved.uid) ||
          (resolved?.username && normalizeHandle(u.username) === normalizeHandle(resolved.username)),
      )
      if (hit) {
        resolved = cacheEmployeeProfile({ ...resolved, ...hit })
      }
    }
  }

  return resolved
}

export async function prefetchEmployeeProfile(input: EmployeeLookupInput): Promise<void> {
  if (getCachedEmployeeProfile(input)) return
  await fetchEmployeeProfile(input)
}
