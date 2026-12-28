'use client'

import React, { Suspense, useEffect, useState } from 'react'
import { lazyClient } from '@/lib/lazy'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Bell,
  Calendar,
  CheckCircle2,
  ChevronRight,
  Circle,
  Clock,
  FolderKanban,
  LayoutTemplate,
  Loader2,
  Monitor,
  Moon,
  RefreshCw,
  Settings,
  Share2,
  Star,
  Sun,
  Tag,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  KanriApiError,
  mapApiError,
  notificationsAPI,
  spacesAPI,
  workspaceAPI,
  type SpaceNode,
} from '@/lib/api'
import { nodeQueries, spaceQueries } from '@/lib/queries/workspaceQueries'
import { localSearchIndex } from '@/lib/search/localSearchIndex'
import { syncCanonicalNodeCaches } from '@/lib/sync/saveCoordinator'
import { cn, formatBytes, formatDateTime } from '@/lib/utils'
import { useWorkspaceUiStore } from '@/stores/ui'
import { FileSuiteIcon, inferSuiteKind, stripSuiteExtension } from '@/components/shell/FileSuiteIcon'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import './i18n'
import { parseWorkspaceRoute } from './routeMeta'
import { useWorkspaceTabsStore } from './tabsStore'

const SuitePaneFallback = () => (
  <div className="space-y-4 p-4 sm:p-6">
    <Skeleton className="h-8 w-52 rounded-lg" />
    <Skeleton className="h-[58dvh] w-full rounded-2xl" />
  </div>
)

const CloudDocEditorView = lazyClient(
  () => import('@/features/cloud-docs/components/CloudDocEditorView').then((m) => m.CloudDocEditorView),
  { loading: SuitePaneFallback },
)
const BitableWorkspaceView = lazyClient(
  () => import('@/features/tables-sheets/BitableWorkspaceView').then((m) => m.BitableWorkspaceView),
  { loading: SuitePaneFallback },
)
const UniverSheetView = lazyClient(
  () => import('@/features/tables-sheets/UniverSheetView').then((m) => m.UniverSheetView),
  { loading: SuitePaneFallback },
)
const BasesDirectoryView = lazyClient(
  () => import('@/features/tables-sheets/BasesDirectoryView').then((m) => m.BasesDirectoryView),
  { loading: SuitePaneFallback },
)
const FormsStudioView = lazyClient(
  () => import('@/features/forms-board-mind/forms/FormsStudioView').then((m) => m.FormsStudioView),
  { loading: SuitePaneFallback },
)
const ExcalidrawBoardView = lazyClient(
  () => import('@/features/forms-board-mind/board/ExcalidrawBoardView').then((m) => m.ExcalidrawBoardView),
  { loading: SuitePaneFallback },
)
const MindNotesStudioView = lazyClient(
  () => import('@/features/forms-board-mind/mind/MindNotesStudioView').then((m) => m.MindNotesStudioView),
  { loading: SuitePaneFallback },
)
const FilePreviewStage = lazyClient(
  () => import('@/features/preview/FilePreviewStage').then((m) => m.FilePreviewStage),
  { loading: SuitePaneFallback },
)
const FolderWorkspaceView = lazyClient(
  () => import('@/features/spaces-drive/FolderWorkspaceView').then((m) => m.FolderWorkspaceView),
  { loading: SuitePaneFallback },
)
const SpaceSettingsView = lazyClient(
  () => import('@/features/spaces-drive/views/SpaceSettingsView').then((m) => m.SpaceSettingsView),
  { loading: SuitePaneFallback },
)
const SpaceTrashView = lazyClient(
  () => import('@/features/spaces-drive/views/SpaceTrashView').then((m) => m.SpaceTrashView),
  { loading: SuitePaneFallback },
)
const AiAndMcpWorkspaceView = lazyClient(
  () => import('@/features/efficiency-ai/AiAndMcpWorkspaceView').then((m) => m.AiAndMcpWorkspaceView),
  { loading: SuitePaneFallback },
)

export interface SplitSecondaryPaneProps {
  href: string
  onNavigateSplit: (nextHref: string) => void
  onPromotePrimary: (targetHref: string) => void
}

function hasEditCapability(caps?: string[] | null): boolean {
  if (!caps || caps.length === 0) return true
  return (
    caps.includes('*') ||
    caps.includes('edit') ||
    caps.includes('write') ||
    caps.includes('upload') ||
    caps.includes('manage')
  )
}

function SplitNodeView({
  spaceId,
  nodeId,
  onNavigateSplit,
}: {
  spaceId: string
  nodeId: string
  onNavigateSplit: (nextHref: string) => void
}) {
  const { t } = useTranslation('kanri')
  const queryClient = useQueryClient()

  const spaceQuery = useQuery({
    queryKey: ['space', spaceId],
    queryFn: ({ signal }) => spacesAPI.getSpace(spaceId, signal),
    enabled: Boolean(spaceId),
    retry: (failureCount, err) =>
      err instanceof KanriApiError && (err.status === 403 || err.status === 404)
        ? false
        : failureCount < 1,
  })

  const nodeQuery = useQuery({
    ...nodeQueries.detail(spaceId, nodeId, queryClient),
    enabled: Boolean(spaceId && nodeId),
    retry: (failureCount, err) =>
      err instanceof KanriApiError && (err.status === 403 || err.status === 404)
        ? false
        : failureCount < 1,
  })

  const node = nodeQuery.data ?? null

  // Sync resolved node name back to tabsStore
  useEffect(() => {
    if (!node?.name) return
    useWorkspaceTabsStore.getState().renameNodeTab(spaceId, nodeId, node.name, {
      nodeKind: node.kind,
      mimeType: node.mimeType,
    })
  }, [node?.kind, node?.mimeType, node?.name, nodeId, spaceId])

  // Auto-follow cross-space shortcuts within the secondary pane
  useEffect(() => {
    if (node?.kind === 'shortcut' && node.targetSpaceId && node.targetNodeId) {
      onNavigateSplit(
        `/s/${encodeURIComponent(node.targetSpaceId)}/${encodeURIComponent(node.targetNodeId)}`,
      )
    }
  }, [node, onNavigateSplit])

  if (nodeQuery.isLoading) {
    return <SuitePaneFallback />
  }

  if (nodeQuery.isError || !node) {
    const errMsg = nodeQuery.isError
      ? mapApiError(nodeQuery.error).message
      : t('shellPower.split.loadFailed')
    return (
      <div className="flex flex-col items-center justify-center gap-3 px-4 py-16 text-center text-xs text-muted-foreground">
        <p>{errMsg}</p>
        <Button size="sm" variant="outline" onClick={() => void nodeQuery.refetch()}>
          <RefreshCw className="size-3.5" />
          <span>{t('shellPower.split.retry')}</span>
        </Button>
      </div>
    )
  }

  const caps = node.effectiveCapabilities ?? spaceQuery.data?.effectiveCapabilities
  const canEdit = hasEditCapability(caps)
  const suite = inferSuiteKind(node.name, node.kind, node.mimeType)

  const handleNodeUpdated = (updated: SpaceNode) => {
    const ext = updated as SpaceNode & { currentVersionNo?: number }
    const nextVer = ext.currentVersionNo ?? ext.versionNo
    queryClient.setQueryData(['node', spaceId, nodeId], updated)
    syncCanonicalNodeCaches(queryClient, spaceId, nodeId, {
      currentVersionNo: nextVer,
      versionNo: nextVer,
      updatedAt: updated.updatedAt,
      sizeBytes: updated.sizeBytes,
      blobHash: updated.blobHash,
    })
  }

  const handleNavigateCreated = (created: SpaceNode) => {
    void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
    const targetSpaceId = created.spaceId || spaceId
    onNavigateSplit(
      `/s/${encodeURIComponent(targetSpaceId)}/${encodeURIComponent(created.nodeId)}`,
    )
  }

  if (suite === 'folder') {
    return (
      <div className="px-4 py-4 sm:px-5">
        <FolderWorkspaceView
          spaceId={spaceId}
          folderId={node.nodeId}
          space={spaceQuery.data}
        />
      </div>
    )
  }

  if (suite === 'doc') {
    return (
      <CloudDocEditorView
        key={`${spaceId}:${node.nodeId}`}
        spaceId={spaceId}
        node={node}
        readOnly={!canEdit}
        isPrimaryPane={false}
        onNodeSaved={handleNodeUpdated}
      />
    )
  }

  if (suite === 'bitable') {
    return (
      <BitableWorkspaceView
        key={`${spaceId}:${node.nodeId}`}
        spaceId={spaceId}
        node={node}
        readOnly={!canEdit}
        onConvertedToSheet={handleNavigateCreated}
      />
    )
  }

  if (suite === 'sheet') {
    return (
      <UniverSheetView
        key={`${spaceId}:${node.nodeId}`}
        spaceId={spaceId}
        node={node}
        readOnly={!canEdit}
        onConvertedToBase={handleNavigateCreated}
      />
    )
  }

  if (suite === 'form') {
    return (
      <FormsStudioView
        key={`${spaceId}:${node.nodeId}`}
        spaceId={spaceId}
        node={node}
        readOnly={!canEdit}
      />
    )
  }

  if (suite === 'whiteboard') {
    return (
      <ExcalidrawBoardView
        key={`${spaceId}:${node.nodeId}`}
        spaceId={spaceId}
        node={node}
        readOnly={!canEdit}
      />
    )
  }

  if (suite === 'mindnote') {
    return (
      <MindNotesStudioView
        key={`${spaceId}:${node.nodeId}`}
        spaceId={spaceId}
        node={node}
        readOnly={!canEdit}
        onConvertedToDoc={handleNavigateCreated}
      />
    )
  }

  return (
    <FilePreviewStage
      key={`${spaceId}:${node.nodeId}`}
      spaceId={spaceId}
      node={node}
      onConvertedToSuite={handleNavigateCreated}
    />
  )
}

function SplitSpaceOverview({
  spaceId,
  onNavigateSplit,
}: {
  spaceId: string
  onNavigateSplit: (nextHref: string) => void
}) {
  const { t } = useTranslation('kanri')

  const spaceQuery = useQuery({
    queryKey: ['space', spaceId],
    queryFn: ({ signal }) => spacesAPI.getSpace(spaceId, signal),
    enabled: Boolean(spaceId),
  })

  const treeQuery = useQuery({
    ...spaceQueries.tree(spaceId, 'root'),
    enabled: Boolean(spaceId),
  })

  useEffect(() => {
    const items = treeQuery.data?.items
    if (!spaceId || !items || items.length === 0) return
    localSearchIndex.upsertNodes(spaceId, spaceQuery.data?.name ?? '', items)
  }, [spaceId, spaceQuery.data?.name, treeQuery.data?.items])

  useEffect(() => {
    if (spaceQuery.data?.name) {
      useWorkspaceTabsStore.getState().renameSpaceTab(spaceId, spaceQuery.data.name)
    }
  }, [spaceId, spaceQuery.data?.name])

  if (spaceQuery.isLoading || treeQuery.isLoading) {
    return (
      <div className="flex items-center justify-center py-16 text-xs text-muted-foreground">
        <Loader2 className="mr-2 size-4 animate-spin" />
        <span>{t('shellPower.split.loadingContent')}</span>
      </div>
    )
  }

  const items = treeQuery.data?.items ?? []

  return (
    <div className="space-y-4 p-4 sm:p-5">
      <div className="space-y-1 border-b pb-3">
        <div className="flex items-center gap-2">
          <FolderKanban className="size-4.5 text-primary" />
          <h2 className="truncate text-base font-semibold">
            {spaceQuery.data?.name || t('shellPower.tabs.spaceFallback')}
          </h2>
          <Badge variant="secondary" className="tabular-nums text-[10px]">
            {t('shellPower.split.itemsCount', { count: items.length })}
          </Badge>
        </div>
        {spaceQuery.data?.description && (
          <p className="text-xs text-muted-foreground">{spaceQuery.data.description}</p>
        )}
      </div>

      {items.length === 0 ? (
        <p className="py-10 text-center text-xs text-muted-foreground">
          {t('shellPower.split.emptyFolder')}
        </p>
      ) : (
        <div className="divide-y rounded-xl border bg-card">
          {items.map((node) => (
            <button
              key={node.nodeId}
              type="button"
              onClick={() =>
                onNavigateSplit(
                  `/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(node.nodeId)}`,
                )
              }
              className="flex w-full items-center gap-2.5 px-3 py-2.5 text-left text-xs transition-colors hover:bg-muted/50 cursor-pointer"
            >
              <FileSuiteIcon name={node.name} kind={node.kind} mimeType={node.mimeType} />
              <span className="min-w-0 flex-1 truncate font-medium">
                {stripSuiteExtension(node.name)}
              </span>
              <span className="tabular-nums shrink-0 text-[11px] text-muted-foreground">
                {node.kind === 'file' ? formatBytes(node.sizeBytes) : '—'}
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

function SplitTasksView({ onNavigateSplit }: { onNavigateSplit: (nextHref: string) => void }) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const [updatingId, setUpdatingId] = useState<string | null>(null)

  const tasksQuery = useQuery({
    queryKey: ['my-tasks'],
    queryFn: ({ signal }) => workspaceAPI.listMyTasks(signal),
  })

  const toggleDone = async (taskId: string, currentStatus: string) => {
    setUpdatingId(taskId)
    try {
      const nextStatus = currentStatus === 'done' ? 'open' : 'done'
      await workspaceAPI.updateTask(taskId, { status: nextStatus })
      await queryClient.invalidateQueries({ queryKey: ['my-tasks'] })
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setUpdatingId(null)
    }
  }

  if (tasksQuery.isLoading) {
    return (
      <div className="flex justify-center py-14">
        <Loader2 className="size-5 animate-spin text-muted-foreground" />
      </div>
    )
  }

  const tasks = tasksQuery.data ?? []

  return (
    <div className="space-y-3 p-4">
      <div className="flex items-center justify-between">
        <h2 className="text-sm font-semibold">{t('shellPower.split.tasksTitle')}</h2>
        <Badge variant="secondary" className="tabular-nums text-[10px]">
          {t('shellPower.split.itemsCount', { count: tasks.length })}
        </Badge>
      </div>
      {tasks.length === 0 ? (
        <p className="py-10 text-center text-xs text-muted-foreground">
          {t('shellPower.split.emptyList')}
        </p>
      ) : (
        <div className="divide-y rounded-xl border bg-card">
          {tasks.map((task) => {
            const done = task.status === 'done'
            return (
              <div key={task.taskId} className="flex items-start gap-2.5 px-3 py-2.5 text-xs">
                <button
                  type="button"
                  disabled={updatingId === task.taskId}
                  onClick={() => void toggleDone(task.taskId, task.status)}
                  aria-label={done ? t('shellPower.split.markTodo') : t('shellPower.split.markDone')}
                  className="mt-0.5 shrink-0 text-muted-foreground hover:text-primary cursor-pointer"
                >
                  {done ? (
                    <CheckCircle2 className="size-4 text-emerald-600 dark:text-emerald-400" />
                  ) : (
                    <Circle className="size-4" />
                  )}
                </button>
                <div className="min-w-0 flex-1">
                  <p className={cn('font-medium', done && 'line-through text-muted-foreground')}>
                    {task.title}
                  </p>
                  {task.dueAt && (
                    <p className="mt-0.5 text-[11px] text-muted-foreground">
                      {formatDateTime(task.dueAt, i18n.language)}
                    </p>
                  )}
                </div>
                {task.spaceId && task.nodeId && (
                  <button
                    type="button"
                    onClick={() =>
                      onNavigateSplit(
                        `/s/${encodeURIComponent(task.spaceId!)}/${encodeURIComponent(task.nodeId!)}`,
                      )
                    }
                    className="shrink-0 rounded px-1.5 py-0.5 text-[11px] text-primary hover:bg-primary/10 cursor-pointer"
                  >
                    <ChevronRight className="size-3.5" />
                  </button>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

function SplitQuickSettingsView() {
  const { t } = useTranslation('kanri')
  const themeMode = useWorkspaceUiStore((s) => s.themeMode)
  const setThemeMode = useWorkspaceUiStore((s) => s.setThemeMode)
  const reducedMotion = useWorkspaceUiStore((s) => s.reducedMotion)
  const setReducedMotion = useWorkspaceUiStore((s) => s.setReducedMotion)

  const modes: Array<{ id: 'light' | 'dark' | 'system'; icon: React.ComponentType<{ className?: string }> }> = [
    { id: 'light', icon: Sun },
    { id: 'dark', icon: Moon },
    { id: 'system', icon: Monitor },
  ]

  return (
    <div className="space-y-4 p-4 sm:p-5">
      <div className="flex items-center gap-2 border-b pb-3">
        <Settings className="size-4 text-primary" />
        <h2 className="text-sm font-semibold">{t('shell.rail.settings')}</h2>
      </div>

      <div className="space-y-2">
        <p className="text-xs font-medium text-muted-foreground">
          {t('settings.appearance.theme', 'Theme')}
        </p>
        <div className="grid grid-cols-3 gap-2">
          {modes.map(({ id, icon: Icon }) => (
            <button
              key={id}
              type="button"
              onClick={() => setThemeMode(id)}
              className={cn(
                'flex items-center justify-center gap-1.5 rounded-xl px-3 py-2 text-xs font-medium transition-colors cursor-pointer',
                themeMode === id
                  ? 'bg-primary text-primary-foreground shadow-xs'
                  : 'bg-muted/60 text-muted-foreground hover:bg-muted hover:text-foreground',
              )}
            >
              <Icon className="size-3.5" />
              <span>{t(`shell.theme.${id}`, id)}</span>
            </button>
          ))}
        </div>
      </div>

      <div className="flex items-center justify-between rounded-xl bg-muted/40 px-3.5 py-2.5">
        <span className="text-xs font-medium text-foreground">
          {t('settings.appearance.reducedMotion', 'Reduced motion')}
        </span>
        <Button
          size="sm"
          variant={reducedMotion ? 'default' : 'outline'}
          className="h-7 text-xs"
          onClick={() => setReducedMotion(!reducedMotion)}
        >
          {reducedMotion ? t('common.enabled', 'On') : t('common.disabled', 'Off')}
        </Button>
      </div>
    </div>
  )
}

function SplitSystemCollectionView({
  routeId,
  onNavigateSplit,
}: {
  routeId: string
  onNavigateSplit: (nextHref: string) => void
}) {
  const { t, i18n } = useTranslation('kanri')

  const bookmarksQuery = useQuery({
    queryKey: ['bookmarks'],
    queryFn: ({ signal }) => workspaceAPI.listBookmarks(signal),
    enabled: routeId === 'home',
  })

  const recentQuery = useQuery({
    queryKey: ['recent-files'],
    queryFn: ({ signal }) => workspaceAPI.listMyRecent(signal),
    enabled: routeId === 'home' || routeId === 'recent',
  })

  const spacesQuery = useQuery({
    queryKey: ['spaces', { includeArchived: false }],
    queryFn: () => spacesAPI.listSpaces({ pageSize: 100 }),
    enabled: routeId === 'spaces' || routeId === 'drive',
  })

  const notificationsQuery = useQuery({
    queryKey: ['notifications', 'split'],
    queryFn: ({ signal }) => notificationsAPI.listNotifications({ pageSize: 30, signal }),
    enabled: routeId === 'inbox',
  })

  const calendarQuery = useQuery({
    queryKey: ['calendar-events', 'split'],
    queryFn: ({ signal }) => workspaceAPI.listCalendarEvents({ limit: 40, signal }),
    enabled: routeId === 'calendar',
  })

  const templatesQuery = useQuery({
    queryKey: ['templates', 'split'],
    queryFn: ({ signal }) => workspaceAPI.listGlobalTemplates(signal),
    enabled: routeId === 'templates',
  })

  const sharesQuery = useQuery({
    queryKey: ['my-shares', 'split'],
    queryFn: ({ signal }) => workspaceAPI.listMyShares(signal),
    enabled: routeId === 'shares',
  })

  const tagsQuery = useQuery({
    queryKey: ['global-tags', 'split'],
    queryFn: ({ signal }) => workspaceAPI.listGlobalTags(signal),
    enabled: routeId === 'tags',
  })

  if (routeId === 'ai') {
    return <AiAndMcpWorkspaceView />
  }

  if (routeId === 'bases') {
    return <BasesDirectoryView />
  }

  if (routeId === 'settings') {
    return <SplitQuickSettingsView />
  }

  if (routeId === 'tasks') {
    return <SplitTasksView onNavigateSplit={onNavigateSplit} />
  }

  if (routeId === 'home') {
    const bookmarks = bookmarksQuery.data ?? []
    const recent = recentQuery.data ?? []
    return (
      <div className="space-y-5 p-4">
        <section className="space-y-2">
          <div className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
            <Star className="size-3.5 text-amber-500" />
            <span>{t('shellPower.split.bookmarksTitle')}</span>
          </div>
          {bookmarks.length === 0 ? (
            <p className="rounded-xl border border-dashed py-5 text-center text-xs text-muted-foreground">
              {t('shellPower.split.emptyList')}
            </p>
          ) : (
            <div className="divide-y rounded-xl border bg-card">
              {bookmarks.slice(0, 8).map((bm) => {
                const rawName = bm.nodeName || (bm as unknown as { name?: string }).name || ''
                const rawKind = bm.nodeKind || (bm as unknown as { kind?: string }).kind
                return (
                  <button
                    key={`${bm.spaceId}:${bm.nodeId}`}
                    type="button"
                    onClick={() =>
                      onNavigateSplit(
                        `/s/${encodeURIComponent(bm.spaceId)}/${encodeURIComponent(bm.nodeId)}`,
                      )
                    }
                    className="flex w-full items-center gap-2 px-3 py-2 text-left text-xs hover:bg-muted/50 cursor-pointer"
                  >
                    <FileSuiteIcon name={rawName} kind={rawKind} />
                    <span className="min-w-0 flex-1 truncate font-medium">
                      {stripSuiteExtension(rawName) || bm.nodeId}
                    </span>
                    {bm.spaceName && (
                      <span className="shrink-0 text-[11px] text-muted-foreground">
                        {bm.spaceName}
                      </span>
                    )}
                  </button>
                )
              })}
            </div>
          )}
        </section>

        <section className="space-y-2">
          <div className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
            <Clock className="size-3.5 text-primary" />
            <span>{t('shellPower.split.recentTitle')}</span>
          </div>
          {recent.length === 0 ? (
            <p className="rounded-xl border border-dashed py-5 text-center text-xs text-muted-foreground">
              {t('shellPower.split.emptyList')}
            </p>
          ) : (
            <div className="divide-y rounded-xl border bg-card">
              {recent.slice(0, 12).map((item) => {
                const rawName = item.name || (item as unknown as { nodeName?: string }).nodeName || ''
                const rawKind = item.kind || (item as unknown as { nodeKind?: string }).nodeKind
                return (
                  <button
                    key={`${item.spaceId}:${item.nodeId}`}
                    type="button"
                    onClick={() =>
                      onNavigateSplit(
                        `/s/${encodeURIComponent(item.spaceId)}/${encodeURIComponent(item.nodeId)}`,
                      )
                    }
                    className="flex w-full items-center gap-2 px-3 py-2 text-left text-xs hover:bg-muted/50 cursor-pointer"
                  >
                    <FileSuiteIcon name={rawName} kind={rawKind} mimeType={item.mimeType} />
                    <span className="min-w-0 flex-1 truncate font-medium">
                      {stripSuiteExtension(rawName) || item.nodeId}
                    </span>
                    <span className="shrink-0 text-[11px] text-muted-foreground">
                      {formatDateTime(item.updatedAt, i18n.language)}
                    </span>
                  </button>
                )
              })}
            </div>
          )}
        </section>
      </div>
    )
  }

  if (routeId === 'recent') {
    const items = recentQuery.data ?? []
    return (
      <div className="space-y-3 p-4">
        <h2 className="text-sm font-semibold">{t('shellPower.split.recentTitle')}</h2>
        {recentQuery.isLoading ? (
          <div className="flex justify-center py-10">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        ) : items.length === 0 ? (
          <p className="py-10 text-center text-xs text-muted-foreground">
            {t('shellPower.split.emptyList')}
          </p>
        ) : (
          <div className="divide-y rounded-xl border bg-card">
            {items.map((node) => {
              const rawName = node.name || (node as unknown as { nodeName?: string }).nodeName || ''
              const rawKind = node.kind || (node as unknown as { nodeKind?: string }).nodeKind
              return (
                <button
                  key={`${node.spaceId}:${node.nodeId}`}
                  type="button"
                  onClick={() =>
                    onNavigateSplit(
                      `/s/${encodeURIComponent(node.spaceId)}/${encodeURIComponent(node.nodeId)}`,
                    )
                  }
                  className="flex w-full items-center gap-2.5 px-3 py-2.5 text-left text-xs hover:bg-muted/50 cursor-pointer"
                >
                  <FileSuiteIcon name={rawName} kind={rawKind} mimeType={node.mimeType} />
                  <span className="min-w-0 flex-1 truncate font-medium">
                    {stripSuiteExtension(rawName) || node.nodeId}
                  </span>
                  <span className="shrink-0 text-[11px] text-muted-foreground">
                    {formatDateTime(node.updatedAt, i18n.language)}
                  </span>
                </button>
              )
            })}
          </div>
        )}
      </div>
    )
  }

  if (routeId === 'spaces' || routeId === 'drive') {
    const spaces = spacesQuery.data?.items ?? []
    const personal = spaces.find((sp) => sp.spaceKind === 'personal')
    if (routeId === 'drive' && personal) {
      return (
        <SplitSpaceOverview spaceId={personal.spaceId} onNavigateSplit={onNavigateSplit} />
      )
    }
    return (
      <div className="space-y-3 p-4">
        <h2 className="text-sm font-semibold">{t('shellPower.split.spacesTitle')}</h2>
        {spacesQuery.isLoading ? (
          <div className="flex justify-center py-10">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        ) : spaces.length === 0 ? (
          <p className="py-10 text-center text-xs text-muted-foreground">
            {t('shellPower.split.emptyList')}
          </p>
        ) : (
          <div className="divide-y rounded-xl border bg-card">
            {spaces.map((sp) => (
              <button
                key={sp.spaceId}
                type="button"
                onClick={() => onNavigateSplit(`/s/${encodeURIComponent(sp.spaceId)}`)}
                className="flex w-full items-center gap-2.5 px-3 py-2.5 text-left text-xs hover:bg-muted/50 cursor-pointer"
              >
                <FolderKanban className="size-4 shrink-0 text-primary" />
                <div className="min-w-0 flex-1">
                  <p className="truncate font-medium">{sp.name}</p>
                  {sp.description && (
                    <p className="truncate text-[11px] text-muted-foreground">{sp.description}</p>
                  )}
                </div>
                <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
              </button>
            ))}
          </div>
        )}
      </div>
    )
  }

  if (routeId === 'inbox') {
    const items = notificationsQuery.data?.items ?? []
    return (
      <div className="space-y-3 p-4">
        <div className="flex items-center gap-1.5">
          <Bell className="size-4 text-primary" />
          <h2 className="text-sm font-semibold">{t('shellPower.split.inboxTitle')}</h2>
        </div>
        {notificationsQuery.isLoading ? (
          <div className="flex justify-center py-10">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        ) : items.length === 0 ? (
          <p className="py-10 text-center text-xs text-muted-foreground">
            {t('shellPower.split.emptyList')}
          </p>
        ) : (
          <div className="divide-y rounded-xl border bg-card">
            {items.map((n) => {
              const isRead = Boolean(n.read ?? (n as { readAt?: string | null }).readAt)
              return (
                <div key={n.notificationId} className="space-y-1 px-3 py-2.5 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <span className={cn('font-medium', !isRead && 'text-primary')}>{n.title}</span>
                    <span className="shrink-0 text-[10px] text-muted-foreground">
                      {formatDateTime(n.createdAt, i18n.language)}
                    </span>
                  </div>
                  {n.body && <p className="line-clamp-2 text-muted-foreground">{n.body}</p>}
                  {n.spaceId && n.nodeId && (
                    <button
                      type="button"
                      onClick={() =>
                        onNavigateSplit(
                          `/s/${encodeURIComponent(n.spaceId!)}/${encodeURIComponent(n.nodeId!)}`,
                        )
                      }
                      className="inline-flex items-center gap-0.5 text-[11px] font-medium text-primary hover:underline cursor-pointer"
                    >
                      <span>{t('common.open', 'Open')}</span>
                      <ChevronRight className="size-3" />
                    </button>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </div>
    )
  }

  if (routeId === 'calendar') {
    const events = calendarQuery.data ?? []
    return (
      <div className="space-y-3 p-4">
        <div className="flex items-center gap-1.5">
          <Calendar className="size-4 text-primary" />
          <h2 className="text-sm font-semibold">{t('shellPower.split.calendarTitle')}</h2>
        </div>
        {events.length === 0 ? (
          <p className="py-10 text-center text-xs text-muted-foreground">
            {t('shellPower.split.emptyList')}
          </p>
        ) : (
          <div className="divide-y rounded-xl border bg-card">
            {events.map((ev) => (
              <div key={ev.id} className="flex items-center justify-between gap-2 px-3 py-2.5 text-xs">
                <span className="truncate font-medium">{ev.title}</span>
                <span className="tabular-nums shrink-0 text-[11px] text-muted-foreground">
                  {formatDateTime(ev.startAt, i18n.language)}
                </span>
              </div>
            ))}
          </div>
        )}
      </div>
    )
  }

  if (routeId === 'templates') {
    const list = templatesQuery.data ?? []
    return (
      <div className="space-y-3 p-4">
        <div className="flex items-center gap-1.5">
          <LayoutTemplate className="size-4 text-primary" />
          <h2 className="text-sm font-semibold">{t('shellPower.split.templatesTitle')}</h2>
        </div>
        {list.length === 0 ? (
          <p className="py-10 text-center text-xs text-muted-foreground">
            {t('shellPower.split.emptyList')}
          </p>
        ) : (
          <div className="divide-y rounded-xl border bg-card">
            {list.map((tpl) => (
              <div key={tpl.templateId} className="space-y-0.5 px-3 py-2.5 text-xs">
                <p className="font-medium">{tpl.name}</p>
                {tpl.description && (
                  <p className="line-clamp-2 text-[11px] text-muted-foreground">
                    {tpl.description}
                  </p>
                )}
              </div>
            ))}
          </div>
        )}
      </div>
    )
  }

  if (routeId === 'shares') {
    const list = sharesQuery.data ?? []
    return (
      <div className="space-y-3 p-4">
        <div className="flex items-center gap-1.5">
          <Share2 className="size-4 text-primary" />
          <h2 className="text-sm font-semibold">{t('shellPower.split.sharesTitle')}</h2>
        </div>
        {list.length === 0 ? (
          <p className="py-10 text-center text-xs text-muted-foreground">
            {t('shellPower.split.emptyList')}
          </p>
        ) : (
          <div className="divide-y rounded-xl border bg-card">
            {list.map((sh) => (
              <div key={sh.shareId} className="flex items-center justify-between gap-2 px-3 py-2.5 text-xs">
                <span className="truncate font-medium">{sh.nodeName || sh.spaceName || sh.token}</span>
                {sh.permission && <Badge variant="secondary">{sh.permission}</Badge>}
              </div>
            ))}
          </div>
        )}
      </div>
    )
  }

  if (routeId === 'tags') {
    const list = tagsQuery.data ?? []
    return (
      <div className="space-y-3 p-4">
        <div className="flex items-center gap-1.5">
          <Tag className="size-4 text-primary" />
          <h2 className="text-sm font-semibold">{t('shellPower.split.tagsTitle')}</h2>
        </div>
        {list.length === 0 ? (
          <p className="py-10 text-center text-xs text-muted-foreground">
            {t('shellPower.split.emptyList')}
          </p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {list.map((item) => (
              <Badge key={item.tag} variant="secondary" className="gap-1.5 px-2.5 py-1 text-xs">
                <span>#{item.tag}</span>
                <span className="tabular-nums text-muted-foreground">{item.count}</span>
              </Badge>
            ))}
          </div>
        )}
      </div>
    )
  }

  return null
}

class SplitPaneErrorBoundary extends React.Component<
  { href: string; children: React.ReactNode },
  { hasError: boolean; message: string }
> {
  constructor(props: { href: string; children: React.ReactNode }) {
    super(props)
    this.state = { hasError: false, message: '' }
  }

  static getDerivedStateFromError(error: unknown) {
    return {
      hasError: true,
      message: error instanceof Error ? error.message : String(error),
    }
  }

  override componentDidUpdate(prevProps: { href: string }) {
    if (prevProps.href !== this.props.href && this.state.hasError) {
      this.setState({ hasError: false, message: '' })
    }
  }

  override render() {
    if (this.state.hasError) {
      return (
        <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center text-xs text-muted-foreground">
          <p className="font-medium text-foreground">分屏视图加载异常</p>
          {this.state.message ? (
            <p className="max-w-sm break-all font-mono text-[11px] opacity-80">{this.state.message}</p>
          ) : null}
          <div className="flex items-center gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => this.setState({ hasError: false, message: '' })}
            >
              重试
            </Button>
            <Button
              type="button"
              size="sm"
              variant="secondary"
              onClick={() => useWorkspaceTabsStore.getState().closeSplit()}
            >
              关闭分屏
            </Button>
          </div>
        </div>
      )
    }
    return this.props.children
  }
}

export function SplitSecondaryPane({
  href,
  onNavigateSplit,
}: SplitSecondaryPaneProps) {
  const parsed = parseWorkspaceRoute(href)

  if (!parsed) {
    return null
  }

  let content: React.ReactNode
  if (parsed.kind === 'node' && parsed.spaceId && parsed.nodeId) {
    content = (
      <SplitNodeView
        spaceId={parsed.spaceId}
        nodeId={parsed.nodeId}
        onNavigateSplit={onNavigateSplit}
      />
    )
  } else if (parsed.kind === 'space-settings' && parsed.spaceId) {
    content = (
      <Suspense fallback={<SuitePaneFallback />}>
        <SpaceSettingsView spaceId={parsed.spaceId} />
      </Suspense>
    )
  } else if (parsed.kind === 'space-trash' && parsed.spaceId) {
    content = <SpaceTrashView spaceId={parsed.spaceId} />
  } else if (parsed.kind === 'space' && parsed.spaceId) {
    content = (
      <SplitSpaceOverview spaceId={parsed.spaceId} onNavigateSplit={onNavigateSplit} />
    )
  } else {
    content = (
      <SplitSystemCollectionView
        routeId={parsed.systemRouteId || 'home'}
        onNavigateSplit={onNavigateSplit}
      />
    )
  }

  return <SplitPaneErrorBoundary href={href}>{content}</SplitPaneErrorBoundary>
}
