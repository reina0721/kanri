import type { SpaceNode } from '@/lib/api/types'
import { create } from 'zustand'

export type DrawerState =
  | { type: null }
  | { type: 'acl'; spaceId: string; node?: SpaceNode | null }
  | { type: 'history'; spaceId: string; node?: SpaceNode | null; initialTab?: 'versions' | 'activity' | 'sync' }
  | { type: 'share'; spaceId: string; node: SpaceNode }

interface DrawersStore {
  active: DrawerState
  openAcl: (spaceId: string, node?: SpaceNode | null) => void
  openHistory: (
    spaceId: string,
    node?: SpaceNode | null,
    initialTab?: 'versions' | 'activity' | 'sync',
  ) => void
  openShare: (spaceId: string, node: SpaceNode) => void
  close: () => void
}

export const useDrawersStore = create<DrawersStore>((set) => ({
  active: { type: null },
  openAcl: (spaceId, node = null) => set({ active: { type: 'acl', spaceId, node } }),
  openHistory: (spaceId, node = null, initialTab) =>
    set({ active: { type: 'history', spaceId, node, initialTab } }),
  openShare: (spaceId, node) => set({ active: { type: 'share', spaceId, node } }),
  close: () => set({ active: { type: null } }),
}))
