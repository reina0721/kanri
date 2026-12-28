'use client'

import { useCallback, useEffect, useState } from 'react'
import { resolveDirectoryUsers } from './api'
import type { DirectoryUserCard } from './types'

const globalUserCache = new Map<string, DirectoryUserCard>()
const inFlightIds = new Set<string>()
const listeners = new Set<() => void>()

function emitChange() {
  for (const fn of listeners) {
    fn()
  }
}

export function upsertCachedUsers(users: DirectoryUserCard[]): void {
  let changed = false
  for (const u of users) {
    if (u?.accountId) {
      globalUserCache.set(u.accountId, u)
      changed = true
    }
  }
  if (changed) emitChange()
}

export function getCachedUser(accountId?: string | null): DirectoryUserCard | undefined {
  if (!accountId) return undefined
  return globalUserCache.get(accountId)
}

export async function resolveAndCacheUsers(ids: Array<string | undefined | null>): Promise<void> {
  const missing = Array.from(
    new Set(
      ids
        .map((id) => (id || '').trim())
        .filter((id) => id && !globalUserCache.has(id) && !inFlightIds.has(id)),
    ),
  )
  if (missing.length === 0) return
  for (const id of missing) inFlightIds.add(id)
  try {
    const resolved = await resolveDirectoryUsers(missing)
    let changed = false
    for (const [id, card] of Object.entries(resolved)) {
      if (card) {
        globalUserCache.set(id, card)
        changed = true
      }
    }
    if (changed) emitChange()
  } catch {
    // Non-fatal: fallback to truncated accountId
  } finally {
    for (const id of missing) inFlightIds.delete(id)
  }
}

export function useResolvedUsers(ids?: Array<string | undefined | null>) {
  const [, setTick] = useState(0)

  useEffect(() => {
    const fn = () => setTick((n) => n + 1)
    listeners.add(fn)
    return () => {
      listeners.delete(fn)
    }
  }, [])

  const idKey = (ids ?? []).filter(Boolean).join(',')
  useEffect(() => {
    if (!idKey) return
    void resolveAndCacheUsers(idKey.split(','))
  }, [idKey])

  const resolveIds = useCallback((moreIds: Array<string | undefined | null>) => {
    void resolveAndCacheUsers(moreIds)
  }, [])

  const getUser = useCallback((accountId?: string | null) => getCachedUser(accountId), [])

  const getDisplayName = useCallback((accountId?: string | null, fallbackName?: string) => {
    if (fallbackName && fallbackName.trim()) return fallbackName.trim()
    if (!accountId) return '—'
    const card = globalUserCache.get(accountId)
    return card?.nickname?.trim() || card?.username?.trim() || accountId.slice(0, 8)
  }, [])

  return {
    getUser,
    getDisplayName,
    resolveIds,
    upsertUsers: upsertCachedUsers,
  }
}
