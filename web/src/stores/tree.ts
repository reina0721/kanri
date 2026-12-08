import * as nodesAPI from '@/lib/api/nodes'
import type { PageNode } from '@/lib/api/pages'
import type { SpaceNode } from '@/lib/api/types'
import type { FlatPageSearchItem } from '@/lib/pageSearch'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { create } from 'zustand'

const ROOT_KEY = '__root__'

function toPageNode(node: SpaceNode): PageNode {
  return {
    id: node.nodeId,
    title: node.name,
    slug: node.name,
    path: `s/${node.spaceId}/node/${node.nodeId}`,
    kind: node.kind,
  }
}

function sortNodes(items: SpaceNode[]): SpaceNode[] {
  return [...items].sort((a, b) => {
    if (a.kind !== b.kind) {
      return a.kind === 'folder' ? -1 : 1
    }
    return a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })
  })
}

interface TreeState {
  spaceId: string | null
  childrenByParent: Record<string, SpaceNode[]>
  hasMoreByParent: Record<string, boolean>
  pageByParent: Record<string, number>
  nodesById: Record<string, SpaceNode>
  byId: Record<string, PageNode>
  flatPages: FlatPageSearchItem[]
  expandedIds: string[]
  loadingParents: Record<string, boolean>
  error: string | null
  setSpace: (spaceId: string | null) => void
  loadChildren: (spaceId: string, parentId?: string) => Promise<SpaceNode[]>
  loadMoreChildren: (spaceId: string, parentId?: string) => Promise<SpaceNode[]>
  reloadAllLoaded: (spaceId: string) => Promise<void>
  toggleExpand: (spaceId: string, folderId: string) => Promise<void>
  ensureExpanded: (spaceId: string, ancestorIds: string[]) => Promise<void>
  upsertNode: (node: SpaceNode) => void
  removeNode: (nodeId: string) => void
  reset: () => void
}

export const useTreeStore = create<TreeState>((set, get) => ({
  spaceId: null,
  childrenByParent: {},
  hasMoreByParent: {},
  pageByParent: {},
  nodesById: {},
  byId: {},
  flatPages: [],
  expandedIds: [],
  loadingParents: {},
  error: null,

  setSpace: (spaceId) => {
    if (get().spaceId === spaceId) return
    set({
      spaceId,
      childrenByParent: {},
      hasMoreByParent: {},
      pageByParent: {},
      nodesById: {},
      byId: {},
      expandedIds: [],
      loadingParents: {},
      error: null,
    })
  },

  loadChildren: async (spaceId, parentId) => {
    const key = parentId || ROOT_KEY
    const pageSize = Math.max(
      20,
      Math.min(100, useSiteConfigStore.getState().config.portal.defaultPageSize || 50),
    )
    set((s) => ({
      spaceId,
      loadingParents: { ...s.loadingParents, [key]: true },
      error: null,
    }))
    try {
      const { items, page } = await nodesAPI.listTree(spaceId, {
        parentId: parentId || undefined,
        page: 1,
        pageSize,
      })
      const sorted = sortNodes(items)
      set((s) => {
        if (s.spaceId !== spaceId) return {}
        const nextNodesById = { ...s.nodesById }
        const nextById = { ...s.byId }
        for (const item of sorted) {
          nextNodesById[item.nodeId] = item
          nextById[item.nodeId] = toPageNode(item)
        }
        return {
          childrenByParent: { ...s.childrenByParent, [key]: sorted },
          hasMoreByParent: { ...s.hasMoreByParent, [key]: Boolean(page?.hasMore) },
          pageByParent: { ...s.pageByParent, [key]: 1 },
          nodesById: nextNodesById,
          byId: nextById,
          loadingParents: { ...s.loadingParents, [key]: false },
        }
      })
      return sorted
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Failed to load tree'
      set((s) => ({
        error: msg,
        loadingParents: { ...s.loadingParents, [key]: false },
      }))
      return []
    }
  },

  loadMoreChildren: async (spaceId, parentId) => {
    const key = parentId || ROOT_KEY
    const state = get()
    if (state.loadingParents[key] || !state.hasMoreByParent[key]) {
      return state.childrenByParent[key] ?? []
    }
    const nextPage = (state.pageByParent[key] ?? 1) + 1
    const pageSize = Math.max(
      20,
      Math.min(100, useSiteConfigStore.getState().config.portal.defaultPageSize || 50),
    )
    set((s) => ({
      loadingParents: { ...s.loadingParents, [key]: true },
    }))
    try {
      const { items, page } = await nodesAPI.listTree(spaceId, {
        parentId: parentId || undefined,
        page: nextPage,
        pageSize,
      })
      set((s) => {
        if (s.spaceId !== spaceId) return {}
        const existing = s.childrenByParent[key] ?? []
        const byIdMap = new Map<string, SpaceNode>()
        for (const n of existing) byIdMap.set(n.nodeId, n)
        for (const n of items) byIdMap.set(n.nodeId, n)
        const merged = sortNodes(Array.from(byIdMap.values()))
        const nextNodesById = { ...s.nodesById }
        const nextById = { ...s.byId }
        for (const item of items) {
          nextNodesById[item.nodeId] = item
          nextById[item.nodeId] = toPageNode(item)
        }
        return {
          childrenByParent: { ...s.childrenByParent, [key]: merged },
          hasMoreByParent: { ...s.hasMoreByParent, [key]: Boolean(page?.hasMore) },
          pageByParent: { ...s.pageByParent, [key]: nextPage },
          nodesById: nextNodesById,
          byId: nextById,
          loadingParents: { ...s.loadingParents, [key]: false },
        }
      })
      return get().childrenByParent[key] ?? []
    } catch {
      set((s) => ({ loadingParents: { ...s.loadingParents, [key]: false } }))
      return get().childrenByParent[key] ?? []
    }
  },

  reloadAllLoaded: async (spaceId) => {
    const state = get()
    const keys = Object.keys(state.childrenByParent)
    const parents = keys.length > 0 ? keys : [ROOT_KEY]
    await Promise.all(
      parents.map((k) => get().loadChildren(spaceId, k === ROOT_KEY ? undefined : k)),
    )
  },

  toggleExpand: async (spaceId, folderId) => {
    const state = get()
    const isOpen = state.expandedIds.includes(folderId)
    if (isOpen) {
      set({ expandedIds: state.expandedIds.filter((id) => id !== folderId) })
      return
    }
    set({ expandedIds: [...state.expandedIds, folderId] })
    if (!state.childrenByParent[folderId]) {
      await get().loadChildren(spaceId, folderId)
    }
  },

  ensureExpanded: async (spaceId, ancestorIds) => {
    const state = get()
    const toAdd = ancestorIds.filter((id) => !state.expandedIds.includes(id))
    if (toAdd.length > 0) {
      set({ expandedIds: [...state.expandedIds, ...toAdd] })
    }
    if (!state.childrenByParent[ROOT_KEY]) {
      await get().loadChildren(spaceId)
    }
    for (const id of ancestorIds) {
      if (!get().childrenByParent[id]) {
        await get().loadChildren(spaceId, id)
      }
    }
  },

  upsertNode: (node) =>
    set((s) => {
      const parentKey = node.parentId || ROOT_KEY
      const existingList = s.childrenByParent[parentKey] ?? []
      const filtered = existingList.filter((item) => item.nodeId !== node.nodeId)
      const nextList = sortNodes([...filtered, node])
      return {
        childrenByParent: { ...s.childrenByParent, [parentKey]: nextList },
        nodesById: { ...s.nodesById, [node.nodeId]: node },
        byId: { ...s.byId, [node.nodeId]: toPageNode(node) },
      }
    }),

  removeNode: (nodeId) =>
    set((s) => {
      const nextChildren: Record<string, SpaceNode[]> = {}
      for (const [k, list] of Object.entries(s.childrenByParent)) {
        nextChildren[k] = list.filter((n) => n.nodeId !== nodeId)
      }
      const nextNodesById = { ...s.nodesById }
      delete nextNodesById[nodeId]
      const nextById = { ...s.byId }
      delete nextById[nodeId]
      return {
        childrenByParent: nextChildren,
        nodesById: nextNodesById,
        byId: nextById,
      }
    }),

  reset: () =>
    set({
      spaceId: null,
      childrenByParent: {},
      hasMoreByParent: {},
      pageByParent: {},
      nodesById: {},
      byId: {},
      expandedIds: [],
      loadingParents: {},
      error: null,
    }),
}))

export { ROOT_KEY }
