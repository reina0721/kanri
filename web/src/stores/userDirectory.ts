import { resolveUsers } from '@/lib/api/directory'
import type { DirectoryUserCard } from '@kanri/contracts-sdk'
import { create } from 'zustand'

interface UserDirectoryState {
  usersById: Record<string, DirectoryUserCard>
  pendingIds: Record<string, boolean>
  resolveIds: (accountIds: Array<string | undefined | null>) => Promise<void>
  upsertUsers: (cards: DirectoryUserCard[]) => void
  getDisplayName: (accountId?: string | null, fallback?: string) => string
  reset: () => void
}

export const useUserDirectoryStore = create<UserDirectoryState>((set, get) => ({
  usersById: {},
  pendingIds: {},

  resolveIds: async (accountIds) => {
    const state = get()
    const toFetch = Array.from(
      new Set(
        accountIds
          .map((id) => (id ?? '').trim())
          .filter((id) => id && !state.usersById[id] && !state.pendingIds[id]),
      ),
    )
    if (toFetch.length === 0) return

    set((s) => {
      const nextPending = { ...s.pendingIds }
      for (const id of toFetch) nextPending[id] = true
      return { pendingIds: nextPending }
    })

    try {
      const resolved = await resolveUsers(toFetch)
      set((s) => {
        const nextPending = { ...s.pendingIds }
        for (const id of toFetch) delete nextPending[id]
        return {
          usersById: { ...s.usersById, ...resolved },
          pendingIds: nextPending,
        }
      })
    } catch {
      set((s) => {
        const nextPending = { ...s.pendingIds }
        for (const id of toFetch) delete nextPending[id]
        return { pendingIds: nextPending }
      })
    }
  },

  upsertUsers: (cards) =>
    set((s) => {
      if (cards.length === 0) return s
      const next = { ...s.usersById }
      for (const c of cards) {
        if (c.accountId) next[c.accountId] = c
      }
      return { usersById: next }
    }),

  getDisplayName: (accountId, fallback = '') => {
    const id = (accountId ?? '').trim()
    if (!id) return fallback
    const card = get().usersById[id]
    if (!card) return fallback
    return card.nickname?.trim() || card.username?.trim() || fallback
  },

  reset: () => set({ usersById: {}, pendingIds: {} }),
}))
