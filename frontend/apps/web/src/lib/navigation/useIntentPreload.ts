import { useCallback, useEffect, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useAppRouter } from '@/lib/navigation'
import type { SpaceNode } from '@/lib/api'
import { inferSuiteKind } from '@/components/shell/FileSuiteIcon'
import {
  isTextBackedSuite,
  nodeQueries,
  resolvePreloadSuiteKind,
  spaceQueries,
  SUITE_PRELOADERS,
} from '@/lib/queries/workspaceQueries'

const HOVER_PRELOAD_DELAY_MS = 65

export type PreloadableNodeTarget = Pick<SpaceNode, 'nodeId' | 'name' | 'kind' | 'mimeType'>

export interface NodePreloadHandlers {
  onPointerEnter: () => void
  onPointerLeave: () => void
  onPointerDown: () => void
}

/**
 * Two-stage intent preloading for workspace node entries:
 * - `onPointerEnter` (65ms hover dwell, cancelled on `onPointerLeave`):
 *   warms route chunk, predicted suite JS chunk, and node detail / folder tree.
 * - `onPointerDown` (0ms immediate):
 *   additionally prefetches text-backed suite content so click-to-render is instant.
 */
export function useIntentPreload() {
  const router = useAppRouter()
  const queryClient = useQueryClient()
  const hoverTimerRef = useRef<number | null>(null)

  const clearHoverTimer = useCallback(() => {
    if (hoverTimerRef.current !== null) {
      window.clearTimeout(hoverTimerRef.current)
      hoverTimerRef.current = null
    }
  }, [])

  useEffect(() => clearHoverTimer, [clearHoverTimer])

  const triggerPreload = useCallback(
    (spaceId: string, node: PreloadableNodeTarget, includeContent: boolean) => {
      if (!spaceId || !node.nodeId) return
      const href = `/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(node.nodeId)}`
      const suiteKind = inferSuiteKind(node.name, node.kind, node.mimeType)
      const preloadKey = resolvePreloadSuiteKind(suiteKind)

      // 1. Preload route bundle
      router.prefetch(href)

      // 2. Preload predicted suite JS chunk (memoized to fire at most once)
      void SUITE_PRELOADERS[preloadKey]().catch(() => {
        // ignore speculative preload errors
      })

      // 3. Prefetch node metadata (and folder children or text content when appropriate)
      void queryClient
        .ensureQueryData(nodeQueries.detail(spaceId, node.nodeId, queryClient))
        .catch(() => {
          // ignore speculative preload errors
        })

      if (preloadKey === 'folder') {
        void queryClient.prefetchQuery(spaceQueries.tree(spaceId, node.nodeId)).catch(() => {})
      } else if (includeContent && isTextBackedSuite(preloadKey)) {
        void queryClient.prefetchQuery(nodeQueries.content(spaceId, node.nodeId)).catch(() => {})
      }
    },
    [queryClient, router],
  )

  const getNodePreloadHandlers = useCallback(
    (spaceId: string, node: PreloadableNodeTarget): NodePreloadHandlers => ({
      onPointerEnter: () => {
        clearHoverTimer()
        hoverTimerRef.current = window.setTimeout(() => {
          hoverTimerRef.current = null
          triggerPreload(spaceId, node, false)
        }, HOVER_PRELOAD_DELAY_MS)
      },
      onPointerLeave: () => {
        clearHoverTimer()
      },
      onPointerDown: () => {
        clearHoverTimer()
        triggerPreload(spaceId, node, true)
      },
    }),
    [clearHoverTimer, triggerPreload],
  )

  return { getNodePreloadHandlers, preloadNode: triggerPreload }
}
