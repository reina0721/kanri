import * as nodesAPI from '@/lib/api/nodes'
import type { PageNode } from '@/lib/api/pages'
import type { SpaceNode } from '@kanri/contracts-sdk'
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
    kind: node.kind === 'folder' ? 'folder' : 'file',
  }
}

function buildFlatPages(nodesById: Record<string, SpaceNode>): FlatPageSearchItem[] {
  const items: FlatPageSearchItem[] = []
  for (const node of Object.values(nodesById)) {
    const ancestorNames = (node.ancestorIds ?? [])
      .map((id) => nodesById[id]?.name)
      .filter((n): n is string => Boolean(n))
    items.push({
      id: node.nodeId,
      title: node.name,
      path: `s/${node.spaceId}/node/${node.nodeId}`,
      breadcrumb: ancestorNames.length > 0 ? `${ancestorNames.join(' / ')} / ${node.name}` : node.name,
    })
  }
  return items
}

function sortNodes(items: SpaceNode[]): SpaceNode[] {
  return [...items].sort((a, b) => {
    const aPinned = Boolean(a.pinnedAt)
    const bPinned = Boolean(b.pinnedAt)
    if (aPinned !== bPinned) {
      return aPinned ? -1 : 1
    }
    if (a.sortRank && b.sortRank && a.sortRank !== b.sortRank) {
      return a.sortRank.localeCompare(b.sortRank)
    }
    if (a.kind !== b.kind) {
      if (a.kind === 'folder') return -1
      if (b.kind === 'folder') return 1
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
  loadChildren: (
    spaceId: string,
    parentId?: string,
    options?: { force?: boolean },
  ) => Promise<SpaceNode[]>
  loadMoreChildren: (spaceId: string, parentId?: string) => Promise<SpaceNode[]>
  reloadAllLoaded: (spaceId: string) => Promise<void>
  toggleExpand: (spaceId: string, folderId: string) => Promise<void>
  ensureExpanded: (spaceId: string, ancestorIds: string[]) => Promise<void>
  upsertNode: (node: SpaceNode) => void
  removeNode: (nodeId: string) => void
  reset: () => void
}

interface InFlightLoad {
  promise: Promise<SpaceNode[]>
  generation: number
  seq: number
}

let spaceGeneration = 0
const loadSeqByKey = new Map<string, number>()
const inFlightLoads = new Map<string, InFlightLoad>()

function nextLoadSeq(inflightKey: string): number {
  const next = (loadSeqByKey.get(inflightKey) ?? 0) + 1
  loadSeqByKey.set(inflightKey, next)
  return next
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
    spaceGeneration += 1
    inFlightLoads.clear()
    loadSeqByKey.clear()
    set({
      spaceId,
      childrenByParent: {},
      hasMoreByParent: {},
      pageByParent: {},
      nodesById: {},
      byId: {},
      flatPages: [],
      expandedIds: [],
      loadingParents: {},
      error: null,
    })
  },

  loadChildren: async (spaceId, parentId, options) => {
    const key = parentId || ROOT_KEY
    const currentSpace = get().spaceId
    if (currentSpace === null) {
      set({ spaceId })
    } else if (currentSpace !== spaceId) {
      return []
    }
    const reqGen = spaceGeneration
    const inflightKey = `${spaceId}:${key}`
    if (!options?.force) {
      const existing = inFlightLoads.get(inflightKey)
      if (existing && existing.generation === reqGen) {
        return existing.promise
      }
    }
    const reqSeq = nextLoadSeq(inflightKey)
    const pageSize = Math.max(
      20,
      Math.min(100, useSiteConfigStore.getState().config.portal.defaultPageSize || 50),
    )
    set((s) => {
      if (s.spaceId !== spaceId || spaceGeneration !== reqGen) return {}
      return {
        loadingParents: { ...s.loadingParents, [key]: true },
        error: null,
      }
    })
    const promise = (async () => {
      try {
        const { items, page } = await nodesAPI.listTree(spaceId, {
          parentId: parentId || undefined,
          page: 1,
          pageSize,
        })
        const sorted = sortNodes(items)
        set((s) => {
          if (
            s.spaceId !== spaceId ||
            spaceGeneration !== reqGen ||
            loadSeqByKey.get(inflightKey) !== reqSeq
          ) {
            return {}
          }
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
            flatPages: buildFlatPages(nextNodesById),
            loadingParents: { ...s.loadingParents, [key]: false },
          }
        })
        return sorted
      } catch (err) {
        const msg = err instanceof Error ? err.message : 'Failed to load tree'
        set((s) => {
          if (
            s.spaceId !== spaceId ||
            spaceGeneration !== reqGen ||
            loadSeqByKey.get(inflightKey) !== reqSeq
          ) {
            return {}
          }
          return {
            error: msg,
            loadingParents: { ...s.loadingParents, [key]: false },
          }
        })
        return []
      } finally {
        const cur = inFlightLoads.get(inflightKey)
        if (cur && cur.generation === reqGen && cur.seq === reqSeq) {
          inFlightLoads.delete(inflightKey)
        }
      }
    })()
    inFlightLoads.set(inflightKey, { promise, generation: reqGen, seq: reqSeq })
    return promise
  },

  loadMoreChildren: async (spaceId, parentId) => {
    const key = parentId || ROOT_KEY
    const state = get()
    if (state.spaceId !== spaceId || state.loadingParents[key] || !state.hasMoreByParent[key]) {
      return state.childrenByParent[key] ?? []
    }
    const reqGen = spaceGeneration
    const inflightKey = `${spaceId}:${key}`
    const reqSeq = nextLoadSeq(inflightKey)
    const nextPage = (state.pageByParent[key] ?? 1) + 1
    const pageSize = Math.max(
      20,
      Math.min(100, useSiteConfigStore.getState().config.portal.defaultPageSize || 50),
    )
    set((s) => {
      if (s.spaceId !== spaceId || spaceGeneration !== reqGen) return {}
      return {
        loadingParents: { ...s.loadingParents, [key]: true },
      }
    })
    try {
      const { items, page } = await nodesAPI.listTree(spaceId, {
        parentId: parentId || undefined,
        page: nextPage,
        pageSize,
      })
      set((s) => {
        if (
          s.spaceId !== spaceId ||
          spaceGeneration !== reqGen ||
          loadSeqByKey.get(inflightKey) !== reqSeq
        ) {
          return {}
        }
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
          flatPages: buildFlatPages(nextNodesById),
          loadingParents: { ...s.loadingParents, [key]: false },
        }
      })
      return get().childrenByParent[key] ?? []
    } catch {
      set((s) => {
        if (
          s.spaceId !== spaceId ||
          spaceGeneration !== reqGen ||
          loadSeqByKey.get(inflightKey) !== reqSeq
        ) {
          return {}
        }
        return { loadingParents: { ...s.loadingParents, [key]: false } }
      })
      return get().childrenByParent[key] ?? []
    }
  },

  reloadAllLoaded: async (spaceId) => {
    const state = get()
    if (state.spaceId !== null && state.spaceId !== spaceId) {
      return
    }
    const keys = Object.keys(state.childrenByParent)
    const parents = keys.length > 0 ? keys : [ROOT_KEY]
    await Promise.all(
      parents.map((k) =>
        get().loadChildren(spaceId, k === ROOT_KEY ? undefined : k, { force: true }),
      ),
    )
  },

  toggleExpand: async (spaceId, folderId) => {
    let shouldLoad = false
    set((s) => {
      if (s.spaceId !== spaceId) return {}
      const isOpen = s.expandedIds.includes(folderId)
      if (isOpen) {
        return { expandedIds: s.expandedIds.filter((id) => id !== folderId) }
      }
      shouldLoad = !s.childrenByParent[folderId]
      return { expandedIds: [...s.expandedIds, folderId] }
    })
    if (shouldLoad) {
      await get().loadChildren(spaceId, folderId)
    }
  },

  ensureExpanded: async (spaceId, ancestorIds) => {
    if (get().spaceId !== spaceId) {
      get().setSpace(spaceId)
    }
    set((s) => {
      if (s.spaceId !== spaceId) return {}
      const toAdd = ancestorIds.filter((id) => !s.expandedIds.includes(id))
      if (toAdd.length === 0) return {}
      return { expandedIds: [...s.expandedIds, ...toAdd] }
    })
    const state = get()
    if (state.spaceId !== spaceId) return
    const missingParents: Array<string | undefined> = []
    if (!state.childrenByParent[ROOT_KEY]) {
      missingParents.push(undefined)
    }
    const seen = new Set<string>()
    for (const id of ancestorIds) {
      if (!seen.has(id) && !state.childrenByParent[id]) {
        seen.add(id)
        missingParents.push(id)
      }
    }
    if (missingParents.length > 0) {
      await Promise.all(
        missingParents.map((parentId) => get().loadChildren(spaceId, parentId)),
      )
    }
  },

  upsertNode: (node) =>
    set((s) => {
      if (s.spaceId && node.spaceId && s.spaceId !== node.spaceId) return {}
      const parentKey = node.parentId || ROOT_KEY
      const targetSpace = s.spaceId ?? node.spaceId
      if (targetSpace) {
        nextLoadSeq(`${targetSpace}:${parentKey}`)
      }
      const existingList = s.childrenByParent[parentKey] ?? []
      const filtered = existingList.filter((item) => item.nodeId !== node.nodeId)
      const nextList = sortNodes([...filtered, node])
      const nextNodesById = { ...s.nodesById, [node.nodeId]: node }
      return {
        childrenByParent: { ...s.childrenByParent, [parentKey]: nextList },
        nodesById: nextNodesById,
        byId: { ...s.byId, [node.nodeId]: toPageNode(node) },
        flatPages: buildFlatPages(nextNodesById),
      }
    }),

  removeNode: (nodeId) =>
    set((s) => {
      const nextChildren: Record<string, SpaceNode[]> = {}
      for (const [k, list] of Object.entries(s.childrenByParent)) {
        const filtered = list.filter((n) => n.nodeId !== nodeId)
        if (filtered.length !== list.length && s.spaceId) {
          nextLoadSeq(`${s.spaceId}:${k}`)
        }
        nextChildren[k] = filtered
      }
      const nextNodesById = { ...s.nodesById }
      delete nextNodesById[nodeId]
      const nextById = { ...s.byId }
      delete nextById[nodeId]
      return {
        childrenByParent: nextChildren,
        nodesById: nextNodesById,
        byId: nextById,
        flatPages: buildFlatPages(nextNodesById),
      }
    }),

  reset: () => {
    spaceGeneration += 1
    inFlightLoads.clear()
    loadSeqByKey.clear()
    set({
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
    })
  },
}))

export { ROOT_KEY }
