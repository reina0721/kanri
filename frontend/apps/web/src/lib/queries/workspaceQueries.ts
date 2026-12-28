import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { nodesAPI, type PageMeta, type SpaceNode } from '@/lib/api'
import type { SuiteKind } from '@/components/shell/FileSuiteIcon'

export type PreloadableSuiteKind =
  | 'doc'
  | 'sheet'
  | 'bitable'
  | 'form'
  | 'whiteboard'
  | 'mindnote'
  | 'preview'
  | 'folder'

export interface TreeListResult {
  items: SpaceNode[]
  page?: PageMeta
}

/**
 * Canonical single-source TanStack Query registry for workspace tree, locks,
 * node metadata, and node text content. Sharing exact query keys across
 * TreePanel, SpaceOverviewView, FolderWorkspaceView, and SplitSecondaryPane
 * collapses duplicate concurrent /tree flights into 1 deduplicated request.
 */
export const spaceQueries = {
  tree: (spaceId: string, parentId = 'root', page = 1, pageSize = 100) => {
    const normalizedParent = parentId || 'root'
    return queryOptions({
      queryKey: ['tree', spaceId, normalizedParent, { page, pageSize }] as const,
      queryFn: ({ signal }) =>
        nodesAPI.listTree(spaceId, {
          parentId: normalizedParent === 'root' ? undefined : normalizedParent,
          page,
          pageSize,
          signal,
        }),
      staleTime: 30_000,
    })
  },

  locks: (spaceId: string) =>
    queryOptions({
      queryKey: ['locks', spaceId] as const,
      queryFn: ({ signal }) => nodesAPI.listSpaceLocks(spaceId, signal),
      staleTime: 30_000,
    }),
}

/**
 * O(1)-per-folder synchronous lookup across cached `['tree', spaceId, ...]`
 * queries so opening a node from TreePanel or FolderWorkspaceView can render
 * immediately on frame 0 without a skeleton flash while full node metadata
 * refreshes in the background.
 */
export function findCachedNodeInTrees(
  queryClient: QueryClient | undefined,
  spaceId: string,
  nodeId: string,
): SpaceNode | undefined {
  if (!queryClient || !spaceId || !nodeId) return undefined
  const cachedTrees = queryClient.getQueriesData<TreeListResult>({
    queryKey: ['tree', spaceId],
  })
  for (const [, data] of cachedTrees) {
    const items = data?.items
    if (!items) continue
    for (const item of items) {
      if (item.nodeId === nodeId) {
        return item
      }
    }
  }
  return undefined
}

export const nodeQueries = {
  detail: (spaceId: string, nodeId: string, queryClient?: QueryClient) =>
    queryOptions({
      queryKey: ['node', spaceId, nodeId] as const,
      queryFn: ({ signal }) => nodesAPI.getNode(spaceId, nodeId, signal),
      initialData: () => findCachedNodeInTrees(queryClient, spaceId, nodeId),
      initialDataUpdatedAt: 0,
      staleTime: 15_000,
    }),

  content: (spaceId: string, nodeId: string) =>
    queryOptions({
      queryKey: ['node', spaceId, nodeId, 'content'] as const,
      queryFn: ({ signal }) => nodesAPI.readNodeTextContent(spaceId, nodeId, { signal }),
      staleTime: 15_000,
    }),
}

const RAW_SUITE_IMPORTERS: Record<PreloadableSuiteKind, () => Promise<unknown>> = {
  doc: () => import('@/features/cloud-docs/components/CloudDocEditorView'),
  sheet: () => import('@/features/tables-sheets/UniverSheetView'),
  bitable: () => import('@/features/tables-sheets/BitableWorkspaceView'),
  form: () => import('@/features/forms-board-mind/forms/FormsStudioView'),
  whiteboard: () => import('@/features/forms-board-mind/board/ExcalidrawBoardView'),
  mindnote: () => import('@/features/forms-board-mind/mind/MindNotesStudioView'),
  preview: () => import('@/features/preview/FilePreviewStage'),
  folder: () => import('@/features/spaces-drive/FolderWorkspaceView'),
}

const suitePreloadCache = new Map<PreloadableSuiteKind, Promise<unknown>>()

function createMemoizedPreloader(kind: PreloadableSuiteKind): () => Promise<unknown> {
  return () => {
    const existing = suitePreloadCache.get(kind)
    if (existing) return existing
    const pending = RAW_SUITE_IMPORTERS[kind]().catch((err) => {
      // Allow retry if a transient network error occurred
      suitePreloadCache.delete(kind)
      throw err
    })
    suitePreloadCache.set(kind, pending)
    return pending
  }
}

export const SUITE_PRELOADERS: Record<PreloadableSuiteKind, () => Promise<unknown>> = {
  doc: createMemoizedPreloader('doc'),
  sheet: createMemoizedPreloader('sheet'),
  bitable: createMemoizedPreloader('bitable'),
  form: createMemoizedPreloader('form'),
  whiteboard: createMemoizedPreloader('whiteboard'),
  mindnote: createMemoizedPreloader('mindnote'),
  preview: createMemoizedPreloader('preview'),
  folder: createMemoizedPreloader('folder'),
}

const DIRECT_SUITES = new Set<PreloadableSuiteKind>([
  'doc',
  'sheet',
  'bitable',
  'form',
  'whiteboard',
  'mindnote',
  'folder',
])

export function resolvePreloadSuiteKind(suiteKind: SuiteKind | PreloadableSuiteKind): PreloadableSuiteKind {
  if (DIRECT_SUITES.has(suiteKind as PreloadableSuiteKind)) {
    return suiteKind as PreloadableSuiteKind
  }
  return 'preview'
}

const TEXT_BACKED_SUITES = new Set<PreloadableSuiteKind>([
  'doc',
  'sheet',
  'bitable',
  'form',
  'whiteboard',
  'mindnote',
])

export function isTextBackedSuite(suiteKind: SuiteKind | PreloadableSuiteKind): boolean {
  return TEXT_BACKED_SUITES.has(resolvePreloadSuiteKind(suiteKind))
}

export function preloadSuiteChunk(suiteKind: SuiteKind | PreloadableSuiteKind): Promise<unknown> {
  return SUITE_PRELOADERS[resolvePreloadSuiteKind(suiteKind)]()
}
