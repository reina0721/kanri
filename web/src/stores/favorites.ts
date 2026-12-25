import * as bookmarksAPI from '@/lib/api/bookmarks'
import type { BookmarkItem } from '@kanri/contracts-sdk'
import { create } from 'zustand'

interface FavoritesState {
  items: BookmarkItem[]
  loading: boolean
  loadFavorites: () => Promise<void>
  isBookmarked: (spaceId: string, nodeId: string) => boolean
  toggleBookmark: (spaceId: string, nodeId: string, nodeName?: string, nodeKind?: 'folder' | 'file') => Promise<boolean>
  clearFavorites: () => void
}

export const useFavoritesStore = create<FavoritesState>((set, get) => ({
  items: [],
  loading: false,

  loadFavorites: async () => {
    set({ loading: true })
    try {
      const items = await bookmarksAPI.listBookmarks()
      set({ items, loading: false })
    } catch {
      set({ loading: false })
    }
  },

  isBookmarked: (spaceId, nodeId) =>
    get().items.some((b) => b.spaceId === spaceId && b.nodeId === nodeId),

  toggleBookmark: async (spaceId, nodeId, nodeName = '', nodeKind = 'file') => {
    const exists = get().isBookmarked(spaceId, nodeId)
    if (exists) {
      await bookmarksAPI.removeBookmark(spaceId, nodeId)
      set((s) => ({
        items: s.items.filter((b) => !(b.spaceId === spaceId && b.nodeId === nodeId)),
      }))
      return false
    } else {
      await bookmarksAPI.addBookmark(spaceId, nodeId)
      set((s) => ({
        items: [
          {
            spaceId,
            nodeId,
            nodeName,
            nodeKind,
            createdAt: new Date().toISOString(),
          },
          ...s.items,
        ],
      }))
      return true
    }
  },

  clearFavorites: () => set({ items: [], loading: false }),
}))
