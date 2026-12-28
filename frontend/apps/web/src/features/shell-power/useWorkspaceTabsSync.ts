'use client'

import { useEffect, useRef } from 'react'
import { useAppRouter as useRouter, usePathname } from '@/lib/navigation'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { KanriApiError, nodesAPI, type Space, type SpaceNode } from '@/lib/api'
import { realtimeClient } from '@/lib/realtime/realtimeClient'
import { useWorkspaceUiStore } from '@/stores/ui'
import './i18n'
import { parseWorkspaceRoute, resolveTabDisplayTitle } from './routeMeta'
import { useWorkspaceTabsStore } from './tabsStore'

function findCachedNode(
  queryClient: ReturnType<typeof useQueryClient>,
  spaceId: string,
  nodeId: string,
): SpaceNode | undefined {
  const direct = queryClient.getQueryData<SpaceNode>(['node', spaceId, nodeId])
  if (direct && direct.name) return direct

  const treeQueries = queryClient.getQueriesData<{ items?: SpaceNode[] }>({
    queryKey: ['tree', spaceId],
  })
  for (const [, data] of treeQueries) {
    const match = data?.items?.find((item) => item.nodeId === nodeId)
    if (match) return match
  }
  return undefined
}

let activeGlobalSyncCount = 0

/**
 * Synchronizes `useWorkspaceTabsStore` with:
 * 1. Client-side `localStorage` hydration inside `useEffect` (zero SSR hydration mismatch).
 * 2. Next.js route changes (`usePathname()`).
 * 3. `i18n.language` changes (dynamically re-localizes system tabs like Home/Inbox/Tasks).
 * 4. React Query cache & Realtime events (instantly updates tab & split titles on rename).
 */
export function useWorkspaceTabsSync(): void {
  const { t, i18n } = useTranslation('kanri')
  const pathname = usePathname() || '/'
  const router = useRouter()
  const routerRef = useRef(router)
  routerRef.current = router
  const queryClient = useQueryClient()
  const spacesCache = useWorkspaceUiStore((s) => s.spacesCache)

  const hydrated = useWorkspaceTabsStore((s) => s.hydrated)

  // 1. Hydrate persisted tabs & split state strictly after mount (SSR-safe)
  useEffect(() => {
    useWorkspaceTabsStore.getState().hydrateFromStorage()
  }, [])

  // 2. Re-localize system tab titles after hydration and whenever language changes
  useEffect(() => {
    useWorkspaceTabsStore.getState().syncLocalizedSystemTitles(t)
  }, [hydrated, i18n.language, t])

  // 3. Track visited workspace routes & resolve missing space/node names
  useEffect(() => {
    const parsed = parseWorkspaceRoute(pathname)
    if (!parsed) return

    const store = useWorkspaceTabsStore.getState()
    store.recordNavigation(pathname)
    const spaceMatch = parsed.spaceId
      ? useWorkspaceUiStore.getState().spacesCache.find((s) => s.spaceId === parsed.spaceId)
      : undefined
    const cachedNode =
      parsed.spaceId && parsed.nodeId
        ? findCachedNode(queryClient, parsed.spaceId, parsed.nodeId)
        : undefined

    const initialTitle =
      parsed.kind === 'system'
        ? resolveTabDisplayTitle({ kind: 'system', systemRouteId: parsed.systemRouteId }, t)
        : parsed.kind === 'node'
          ? cachedNode?.name
          : parsed.kind === 'space'
            ? spaceMatch?.name
            : parsed.kind === 'space-settings' || parsed.kind === 'space-trash'
              ? resolveTabDisplayTitle({ kind: parsed.kind, spaceName: spaceMatch?.name }, t)
              : undefined

    const visited = store.visitRoute(pathname, {
      title: initialTitle,
      spaceName: spaceMatch?.name,
      nodeName: cachedNode?.name,
      nodeKind: cachedNode?.kind,
      mimeType: cachedNode?.mimeType,
    })

    // Lazily fetch node name on cold reload directly onto `/s/[spaceId]/[nodeId]`
    if (
      parsed.kind === 'node' &&
      parsed.spaceId &&
      parsed.nodeId &&
      !cachedNode &&
      !visited?.nodeName
    ) {
      const targetSpaceId = parsed.spaceId
      const targetNodeId = parsed.nodeId
      let cancelled = false
      void queryClient
        .fetchQuery({
          queryKey: ['node', targetSpaceId, targetNodeId],
          queryFn: ({ signal }) => nodesAPI.getNode(targetSpaceId, targetNodeId, signal),
          staleTime: 30_000,
        })
        .then((node) => {
          if (cancelled || !node?.name) return
          useWorkspaceTabsStore.getState().renameNodeTab(targetSpaceId, targetNodeId, node.name, {
            nodeKind: node.kind,
            mimeType: node.mimeType,
          })
        })
        .catch(() => {
          // Non-fatal: fallback label stays displayed
        })
      return () => {
        cancelled = true
      }
    }
  }, [pathname, queryClient, t])

  // 4. Backfill space names whenever spacesCache updates
  useEffect(() => {
    if (!spacesCache || spacesCache.length === 0) return
    const { renameSpaceTab } = useWorkspaceTabsStore.getState()
    for (const space of spacesCache) {
      if (space.spaceId && space.name) {
        renameSpaceTab(space.spaceId, space.name)
      }
    }
  }, [spacesCache])

  // 5. Subscribe once to React Query cache & RealtimeClient for live node/space rename sync
  useEffect(() => {
    activeGlobalSyncCount += 1
    if (activeGlobalSyncCount > 1) {
      return () => {
        activeGlobalSyncCount = Math.max(0, activeGlobalSyncCount - 1)
      }
    }

    const unsubQueryCache = queryClient.getQueryCache().subscribe((event) => {
      if (event.type !== 'updated') return
      const key = event.query.queryKey
      if (!Array.isArray(key)) return

      const store = useWorkspaceTabsStore.getState()

      // Single node query: ['node', spaceId, nodeId]
      if (
        key[0] === 'node' &&
        typeof key[1] === 'string' &&
        typeof key[2] === 'string' &&
        key.length === 3
      ) {
        if (
          event.query.state.status === 'error' &&
          event.query.state.error instanceof KanriApiError &&
          event.query.state.error.status === 404
        ) {
          const nextHref = store.closeNodeTabs(key[1], [key[2]])
          if (nextHref) routerRef.current.replace(nextHref)
          return
        }
        const data = event.query.state.data
        if (!data) return
        const node = data as Partial<SpaceNode> & { deletedAt?: string | null }
        if (node.deletedAt) {
          const nextHref = store.closeNodeTabs(key[1], [key[2]])
          if (nextHref) routerRef.current.replace(nextHref)
          return
        }
        if (typeof node.name === 'string' && node.name.trim()) {
          store.renameNodeTab(key[1], key[2], node.name, {
            nodeKind: node.kind,
            mimeType: node.mimeType,
          })
        }
        return
      }

      const data = event.query.state.data
      if (!data) return

      // Single space query: ['space', spaceId]
      if (key[0] === 'space' && typeof key[1] === 'string' && key.length === 2) {
        const sp = data as Partial<Space>
        if (typeof sp.name === 'string' && sp.name.trim()) {
          store.renameSpaceTab(key[1], sp.name)
        }
        return
      }

      // Directory tree query: ['tree', spaceId, ...]
      if (key[0] === 'tree' && typeof key[1] === 'string') {
        const treeData = data as { items?: SpaceNode[] }
        const items = Array.isArray(treeData?.items) ? treeData.items : []
        if (items.length === 0) return
        const openNodeIds = new Set<string>()
        for (const tab of store.tabs) {
          if (tab.spaceId === key[1] && tab.nodeId) openNodeIds.add(tab.nodeId)
        }
        if (store.splitSpaceId === key[1] && store.splitNodeId) {
          openNodeIds.add(store.splitNodeId)
        }
        if (openNodeIds.size === 0) return
        for (const item of items) {
          if (openNodeIds.has(item.nodeId) && item.name) {
            store.renameNodeTab(key[1], item.nodeId, item.name, {
              nodeKind: item.kind,
              mimeType: item.mimeType,
            })
          }
        }
        return
      }

      // Spaces list query: ['spaces', ...]
      if (key[0] === 'spaces') {
        const spaceList = data as { items?: Space[] } | Space[]
        const items = Array.isArray(spaceList)
          ? spaceList
          : Array.isArray(spaceList?.items)
            ? spaceList.items
            : []
        for (const sp of items) {
          if (sp?.spaceId && sp?.name) {
            store.renameSpaceTab(sp.spaceId, sp.name)
          }
        }
      }
    })

    const unsubRealtime = realtimeClient.subscribe((msg) => {
      const lower = msg.type.toLowerCase()
      const store = useWorkspaceTabsStore.getState()
      const payload = msg.payload || {}

      if (lower.includes('node') && msg.spaceId) {
        if (lower.includes('delete') || lower.includes('trash') || lower.includes('purge')) {
          const deletedIds: string[] = []
          if (msg.nodeId) deletedIds.push(msg.nodeId)
          if (Array.isArray(payload.nodeIds)) {
            for (const id of payload.nodeIds) {
              if (typeof id === 'string' && id) deletedIds.push(id)
            }
          }
          if (deletedIds.length > 0) {
            const nextHref = store.closeNodeTabs(msg.spaceId, deletedIds)
            if (nextHref) routerRef.current.replace(nextHref)
          }
          return
        }
        if (msg.nodeId) {
          const nextName =
            (typeof payload.name === 'string' && payload.name) ||
            (typeof payload.newName === 'string' && payload.newName) ||
            (typeof payload.title === 'string' && payload.title) ||
            ''
          if (nextName.trim()) {
            store.renameNodeTab(msg.spaceId, msg.nodeId, nextName, {
              nodeKind: typeof payload.kind === 'string' ? payload.kind : undefined,
              mimeType: typeof payload.mimeType === 'string' ? payload.mimeType : undefined,
            })
          }
        }
      } else if (lower.includes('space') && msg.spaceId) {
        const nextSpaceName =
          (typeof payload.name === 'string' && payload.name) ||
          (typeof payload.spaceName === 'string' && payload.spaceName) ||
          ''
        if (nextSpaceName.trim()) {
          store.renameSpaceTab(msg.spaceId, nextSpaceName)
        }
      }
    })

    return () => {
      activeGlobalSyncCount = Math.max(0, activeGlobalSyncCount - 1)
      unsubQueryCache()
      unsubRealtime()
    }
  }, [queryClient])
}
