import * as spacesAPI from '@/lib/api/spaces'
import type { SpaceCreatePolicy } from '@/lib/api/spaces'
import type { Space } from '@kanri/contracts-sdk'
import { create } from 'zustand'

interface SpacesState {
  spaces: Space[]
  activeSpaceId: string | null
  showArchived: boolean
  loading: boolean
  error: string | null
  createPolicy: SpaceCreatePolicy | null
  loadSpaces: (includeArchived?: boolean) => Promise<Space[]>
  setShowArchived: (showArchived: boolean) => Promise<Space[]>
  setActiveSpaceId: (spaceId: string | null) => void
  upsertSpace: (space: Space) => void
  reset: () => void
}

export const useSpacesStore = create<SpacesState>((set, get) => ({
  spaces: [],
  activeSpaceId: null,
  showArchived: false,
  loading: false,
  error: null,
  createPolicy: null,

  loadSpaces: async (includeArchived?: boolean) => {
    const useArchived = includeArchived ?? get().showArchived
    set({ loading: true, error: null })
    try {
      const [{ items }, policy] = await Promise.all([
        spacesAPI.listSpaces({
          page: 1,
          pageSize: 100,
          includeArchived: useArchived,
        }),
        typeof spacesAPI.getSpaceCreatePolicy === 'function'
          ? spacesAPI.getSpaceCreatePolicy().catch(() => null)
          : Promise.resolve(null),
      ])
      const current = get().activeSpaceId
      const validCurrent = items.some((s) => s.spaceId === current) ? current : null
      set({
        spaces: items,
        activeSpaceId: validCurrent ?? items[0]?.spaceId ?? null,
        createPolicy: policy ?? get().createPolicy,
        loading: false,
      })
      return items
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Failed to load spaces'
      set({ error: msg, loading: false })
      return []
    }
  },

  setShowArchived: async (showArchived: boolean) => {
    set({ showArchived })
    return get().loadSpaces(showArchived)
  },

  setActiveSpaceId: (spaceId) => set({ activeSpaceId: spaceId }),

  upsertSpace: (space) =>
    set((state) => {
      const exists = state.spaces.some((s) => s.spaceId === space.spaceId)
      const spaces = exists
        ? state.spaces.map((s) => (s.spaceId === space.spaceId ? space : s))
        : [...state.spaces, space]
      return { spaces }
    }),

  reset: () =>
    set({
      spaces: [],
      activeSpaceId: null,
      showArchived: false,
      loading: false,
      error: null,
      createPolicy: null,
    }),
}))
