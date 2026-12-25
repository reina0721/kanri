import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kanri/design-system/office'
import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import { DockedSidePanel } from '@kanri/design-system/office'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { listSpaceSyncBatches, rollbackSyncBatch } from '@/lib/api/syncClients'
import type {
  NodeVersion,
  SpaceNode,
  SpaceRevision,
  SyncBatch,
  VersionDiffPayload,
} from '@kanri/contracts-sdk'
import * as versionsAPI from '@/lib/api/versions'
import { hasCapability, isEbookFile, isEmailFile, isOfficeFile, isPdfFile } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useRealtimeStore } from '@/stores/realtime'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { Eye, GitCompare, History, Laptop, Loader2, RotateCcw, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { DiffViewer } from './DiffViewer'
import { VersionPreviewModal } from './VersionPreviewModal'

interface HistoryDrawerProps {
  open: boolean
  spaceId: string
  node: SpaceNode | null
  initialTab?: 'versions' | 'activity' | 'sync'
  onClose: () => void
}

export function HistoryDrawer({
  open,
  spaceId,
  node,
  initialTab,
  onClose,
}: HistoryDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const reloadAllLoaded = useTreeStore((s) => s.reloadAllLoaded)
  const requestWorkspaceRefresh = useRealtimeStore((s) => s.requestWorkspaceRefresh)
  const activeSpace = useSpacesStore(
    (s) => s.spaces.find((sp) => sp.spaceId === spaceId) ?? null,
  )
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const usersById = useUserDirectoryStore((s) => s.usersById)

  const defaultTab = initialTab ?? (node && node.kind === 'file' ? 'versions' : 'activity')
  const [tab, setTab] = useState<'versions' | 'activity' | 'sync'>(defaultTab)
  const [loading, setLoading] = useState(false)

  const [versions, setVersions] = useState<NodeVersion[]>([])
  const [versionsPage, setVersionsPage] = useState(1)
  const [versionsHasMore, setVersionsHasMore] = useState(false)

  const [revisions, setRevisions] = useState<SpaceRevision[]>([])
  const [revisionsPage, setRevisionsPage] = useState(1)
  const [revisionsHasMore, setRevisionsHasMore] = useState(false)

  const [batches, setBatches] = useState<SyncBatch[]>([])
  const [batchesPage, setBatchesPage] = useState(1)
  const [batchesHasMore, setBatchesHasMore] = useState(false)

  const [diff, setDiff] = useState<VersionDiffPayload | null>(null)
  const [diffLoading, setDiffLoading] = useState(false)
  const [compareFrom, setCompareFrom] = useState<number>(0)
  const [compareTo, setCompareTo] = useState<number>(0)

  const [previewVersionNo, setPreviewVersionNo] = useState<number | null>(null)
  const [confirmRestoreVersion, setConfirmRestoreVersion] = useState<number | null>(null)
  const [confirmRollbackBatchId, setConfirmRollbackBatchId] = useState<string | null>(null)

  const canRestoreNode = node
    ? hasCapability(node.effectiveCapabilities, 'history_restore')
    : hasCapability(activeSpace?.effectiveCapabilities, 'history_restore')
  const canRollbackSpace = hasCapability(activeSpace?.effectiveCapabilities, 'history_restore')

  useEffect(() => {
    setTab(initialTab ?? (node && node.kind === 'file' ? 'versions' : 'activity'))
    setDiff(null)
    setPreviewVersionNo(null)
  }, [initialTab, node, open])

  const loadTab = useCallback(
    async (page = 1, append = false) => {
      if (!open || !spaceId) return
      setLoading(true)
      try {
        if (tab === 'versions' && node && node.kind === 'file') {
          const res = await versionsAPI.listNodeVersions(spaceId, node.nodeId, { page, pageSize: 30 })
          setVersions((prev) => (append ? [...prev, ...res.items] : res.items))
          setVersionsPage(page)
          setVersionsHasMore(Boolean(res.page?.hasMore))
          if (!append && res.items.length >= 2) {
            setCompareTo(res.items[0]!.versionNo)
            setCompareFrom(res.items[1]!.versionNo)
          }
          void resolveIds(res.items.map((v) => v.actorAccountId))
        } else if (tab === 'activity') {
          const res = await versionsAPI.listSpaceRevisions(spaceId, { page, pageSize: 30 })
          setRevisions((prev) => (append ? [...prev, ...res.items] : res.items))
          setRevisionsPage(page)
          setRevisionsHasMore(Boolean(res.page?.hasMore))
          void resolveIds(res.items.map((r) => r.actorAccountId))
        } else if (tab === 'sync') {
          const res = await listSpaceSyncBatches(spaceId, { page, pageSize: 20 })
          setBatches((prev) => (append ? [...prev, ...res.items] : res.items))
          setBatchesPage(page)
          setBatchesHasMore(Boolean(res.page?.hasMore))
          void resolveIds(res.items.map((b) => b.accountId))
        }
      } catch (err) {
        toast.error(mapApiError(err, t('common.unknownError')).message)
      } finally {
        setLoading(false)
      }
    },
    [open, spaceId, tab, node, resolveIds, t],
  )

  useEffect(() => {
    void loadTab(1, false)
  }, [loadTab])

  const handleDiff = async (fromVersion: number, toVersion: number) => {
    if (!node || fromVersion === toVersion) return
    setDiffLoading(true)
    try {
      const res = await versionsAPI.diffNodeVersions(spaceId, node.nodeId, fromVersion, toVersion)
      setDiff(res)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDiffLoading(false)
    }
  }

  const executeRestoreVersion = async (versionNo: number) => {
    if (!node) return
    setConfirmRestoreVersion(null)
    try {
      const restored = await versionsAPI.restoreNodeVersion(spaceId, node.nodeId, versionNo)
      upsertNode(restored)
      requestWorkspaceRefresh()
      toast.success(t('history.restoredToast'))
      await loadTab(1, false)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const executeRollbackBatch = async (batchId: string) => {
    setConfirmRollbackBatchId(null)
    try {
      await rollbackSyncBatch(spaceId, batchId)
      toast.success(t('history.rollbackSuccess'))
      await reloadAllLoaded(spaceId)
      requestWorkspaceRefresh()
      await loadTab(1, false)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const sourceLabel = (src: string) => {
    if (src.includes('sync')) return t('history.sourceSync')
    if (src.includes('restore') || src.includes('rollback')) return t('history.sourceRestore')
    if (src.includes('upload')) return t('history.sourceUpload')
    return t('history.sourceWeb')
  }

  const renderActorBadge = (accountId?: string) => {
    if (!accountId) return null
    const card = usersById[accountId]
    const label = card?.nickname || card?.username
    if (!label) return null
    return (
      <span className="inline-flex items-center gap-1">
        <Avatar className="h-4 w-4">
          {card?.avatar && <AvatarImage src={resolveApiUrl(card.avatar)} alt={label} />}
          <AvatarFallback className="text-[9px]">{label[0]?.toUpperCase()}</AvatarFallback>
        </Avatar>
        <span>{label}</span>
      </span>
    )
  }

  return (
    <>
      <DockedSidePanel
        open={open}
        onClose={onClose}
        widthClassName="w-full sm:w-[min(94vw,680px)]"
        className="p-5"
        aria-label={t('history.title')}
        data-testid="history-drawer"
      >
        <div className="mb-3 flex items-center justify-between gap-2">
          <h2 className="flex min-w-0 items-center gap-2 text-base font-semibold tracking-tight">
            <History className="size-4 shrink-0 text-primary" />
            <span className="truncate">
              {t('history.title')}
              {node ? ` · ${node.name}` : ''}
            </span>
          </h2>
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-7 w-7 shrink-0"
            onClick={onClose}
            aria-label={t('common.close')}
          >
            <X className="size-4" />
          </Button>
        </div>

          <Tabs
            value={tab}
            onValueChange={(v) => setTab(v as 'versions' | 'activity' | 'sync')}
            className="flex min-h-0 flex-1 flex-col overflow-hidden"
          >
            <TabsList className="grid w-full grid-cols-3">
              <TabsTrigger value="versions" disabled={!node || node.kind !== 'file'}>
                {t('history.fileVersionsTab')}
              </TabsTrigger>
              <TabsTrigger value="activity">{t('history.spaceActivityTab')}</TabsTrigger>
              <TabsTrigger value="sync">{t('history.syncBatchesTab')}</TabsTrigger>
            </TabsList>

            <TabsContent
              value="versions"
              className="mt-3 flex-1 space-y-3 overflow-y-auto pr-1 custom-scrollbar"
            >
              {/* Arbitrary two-version compare bar */}
              {versions.length >= 2 && (
                <div className="flex flex-wrap items-center gap-2 rounded-lg border bg-muted/30 p-2.5 text-xs">
                  <span className="text-muted-foreground">{t('history.compareFrom')}:</span>
                  <select
                    value={compareFrom}
                    onChange={(e) => setCompareFrom(Number(e.target.value))}
                    className="h-7 rounded border bg-background px-2 text-xs"
                  >
                    {versions.map((v) => (
                      <option key={v.versionNo} value={v.versionNo}>
                        {t('history.versionItem', { version: v.versionNo })}
                      </option>
                    ))}
                  </select>
                  <span className="text-muted-foreground">→ {t('history.compareTo')}:</span>
                  <select
                    value={compareTo}
                    onChange={(e) => setCompareTo(Number(e.target.value))}
                    className="h-7 rounded border bg-background px-2 text-xs"
                  >
                    {versions.map((v) => (
                      <option key={v.versionNo} value={v.versionNo}>
                        {t('history.versionItem', { version: v.versionNo })}
                      </option>
                    ))}
                  </select>
                  <Button
                    type="button"
                    size="sm"
                    variant="secondary"
                    className="h-7 gap-1 text-xs ml-auto"
                    disabled={diffLoading || compareFrom === compareTo}
                    onClick={() => void handleDiff(compareFrom, compareTo)}
                  >
                    <GitCompare className="size-3.5" />
                    {t('history.compareWithPrev')}
                  </Button>
                </div>
              )}

              {diff && (
                <div className="space-y-1.5">
                  {node &&
                    (isOfficeFile(node.name, node.mimeType, node.previewKind) ||
                      isPdfFile(node.name, node.mimeType, node.previewKind) ||
                      isEmailFile(node.name, node.mimeType, node.previewKind) ||
                      isEbookFile(node.name, node.mimeType, node.previewKind)) && (
                      <p className="rounded-md border border-blue-500/30 bg-blue-500/10 px-2.5 py-1.5 text-[11px] text-blue-900 dark:text-blue-200">
                        {t('history.semanticTextDiffHint')}
                      </p>
                    )}
                  <DiffViewer
                    diff={diff}
                    filename={node?.name}
                    mimeType={node?.mimeType}
                    spaceId={spaceId}
                    onClose={() => setDiff(null)}
                  />
                </div>
              )}

              {loading && versions.length === 0 ? (
                <div className="flex justify-center py-10">
                  <Loader2 className="size-5 animate-spin text-muted-foreground" />
                </div>
              ) : versions.length === 0 ? (
                <p className="py-8 text-center text-xs text-muted-foreground">
                  {t('common.empty')}
                </p>
              ) : (
                <div className="space-y-2">
                  {versions.map((v, idx) => {
                    const prev = versions[idx + 1]
                    return (
                      <div
                        key={v.versionId || v.versionNo}
                        className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card p-3 text-sm"
                      >
                        <div className="space-y-1 min-w-0">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="font-semibold">
                              {t('history.versionItem', { version: v.versionNo })}
                            </span>
                            {idx === 0 && (
                              <span className="rounded-full bg-primary/15 px-2 py-0.5 text-[11px] font-medium text-primary">
                                {t('history.latestBadge')}
                              </span>
                            )}
                            <span className="rounded bg-muted-surface px-1.5 py-0.5 text-[11px] text-muted-foreground">
                              {sourceLabel(v.source)}
                            </span>
                          </div>
                          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                            {renderActorBadge(v.actorAccountId)}
                            {v.actorAccountId && usersById[v.actorAccountId] && <span>·</span>}
                            <span>{v.changeNote || '—'}</span>
                            <span>·</span>
                            <span>{formatBytes(v.sizeBytes)}</span>
                            <span>·</span>
                            <span>{formatRelativeTime(v.createdAt, i18n.language)}</span>
                          </div>
                        </div>
                        <div className="flex items-center gap-1.5">
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-7 gap-1 text-xs"
                            onClick={() => setPreviewVersionNo(v.versionNo)}
                            data-testid={`preview-v${v.versionNo}`}
                          >
                            <Eye className="size-3.5" />
                            <span>{t('history.previewVersion')}</span>
                          </Button>
                          {prev && (
                            <Button
                              size="sm"
                              variant="outline"
                              className="h-7 gap-1 text-xs"
                              onClick={() => void handleDiff(prev.versionNo, v.versionNo)}
                              disabled={diffLoading}
                              data-testid={`diff-v${v.versionNo}`}
                            >
                              <GitCompare className="size-3.5" />
                              <span>{t('history.compareWithPrev')}</span>
                            </Button>
                          )}
                          {idx > 0 && canRestoreNode && (
                            <Button
                              size="sm"
                              variant="outline"
                              className="h-7 gap-1 text-xs"
                              onClick={() => setConfirmRestoreVersion(v.versionNo)}
                              data-testid={`restore-v${v.versionNo}`}
                            >
                              <RotateCcw className="size-3.5" />
                              <span>{t('history.restoreVersion')}</span>
                            </Button>
                          )}
                        </div>
                      </div>
                    )
                  })}
                  {versionsHasMore && (
                    <div className="pt-2 text-center">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={loading}
                        onClick={() => void loadTab(versionsPage + 1, true)}
                      >
                        {t('folder.loadMore')}
                      </Button>
                    </div>
                  )}
                </div>
              )}
            </TabsContent>

            <TabsContent
              value="activity"
              className="mt-3 flex-1 space-y-2 overflow-y-auto pr-1 custom-scrollbar"
            >
              {loading && revisions.length === 0 ? (
                <div className="flex justify-center py-10">
                  <Loader2 className="size-5 animate-spin text-muted-foreground" />
                </div>
              ) : revisions.length === 0 ? (
                <p className="py-8 text-center text-xs text-muted-foreground">
                  {t('common.empty')}
                </p>
              ) : (
                <>
                  {revisions.map((rev) => (
                    <div
                      key={rev.revisionNo}
                      className="rounded-lg border bg-card p-3 text-sm space-y-1.5"
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="rounded bg-muted-surface px-1.5 py-0.5 text-xs font-medium">
                          #{rev.revisionNo}
                        </span>
                        <span className="font-medium flex-1">
                          {rev.summary || sourceLabel(rev.source)}
                        </span>
                        {rev.changes && rev.changes.length > 0 && (
                          <span className="text-[11px] text-muted-foreground">
                            {t('history.changesCount', { count: rev.changes.length })}
                          </span>
                        )}
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                        {renderActorBadge(rev.actorAccountId)}
                        {rev.actorAccountId && usersById[rev.actorAccountId] && <span>·</span>}
                        <span>{sourceLabel(rev.source)}</span>
                        <span>·</span>
                        <span>{formatRelativeTime(rev.createdAt, i18n.language)}</span>
                      </div>
                    </div>
                  ))}
                  {revisionsHasMore && (
                    <div className="pt-2 text-center">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={loading}
                        onClick={() => void loadTab(revisionsPage + 1, true)}
                      >
                        {t('folder.loadMore')}
                      </Button>
                    </div>
                  )}
                </>
              )}
            </TabsContent>

            <TabsContent
              value="sync"
              className="mt-3 flex-1 space-y-2 overflow-y-auto pr-1 custom-scrollbar"
            >
              {loading && batches.length === 0 ? (
                <div className="flex justify-center py-10">
                  <Loader2 className="size-5 animate-spin text-muted-foreground" />
                </div>
              ) : batches.length === 0 ? (
                <p className="py-8 text-center text-xs text-muted-foreground">
                  {t('common.empty')}
                </p>
              ) : (
                <>
                  {batches.map((b) => (
                    <div
                      key={b.batchId}
                      className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-card p-3 text-sm"
                    >
                      <div className="space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <Laptop className="size-4 text-primary" />
                          <span className="font-medium">
                            {b.summary || `Sync #${b.revisionNo}`}
                          </span>
                          {b.rolledBackAt && (
                            <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] text-amber-800 dark:text-amber-300">
                              {t('history.rolledBackBadge')}
                            </span>
                          )}
                        </div>
                        <p className="text-xs text-muted-foreground">
                          {t('history.batchSummary', {
                            added: b.addedCount,
                            modified: b.modifiedCount,
                            moved: b.movedCount,
                            deleted: b.deletedCount,
                          })}
                        </p>
                        <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                          {renderActorBadge(b.accountId)}
                          {b.accountId && usersById[b.accountId] && <span>·</span>}
                          <span>{formatRelativeTime(b.createdAt, i18n.language)}</span>
                        </div>
                      </div>
                      {!b.rolledBackAt && canRollbackSpace && (
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1 text-xs"
                          onClick={() => setConfirmRollbackBatchId(b.batchId)}
                        >
                          <RotateCcw className="size-3.5" />
                          <span>{t('history.rollbackBatch')}</span>
                        </Button>
                      )}
                    </div>
                  ))}
                  {batchesHasMore && (
                    <div className="pt-2 text-center">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={loading}
                        onClick={() => void loadTab(batchesPage + 1, true)}
                      >
                        {t('folder.loadMore')}
                      </Button>
                    </div>
                  )}
                </>
              )}
            </TabsContent>
          </Tabs>
      </DockedSidePanel>

      {node && previewVersionNo !== null && (
        <VersionPreviewModal
          open
          onOpenChange={(o) => !o && setPreviewVersionNo(null)}
          spaceId={spaceId}
          node={node}
          versionNo={previewVersionNo}
        />
      )}

      {/* Restore Version Confirmation */}
      <AlertDialog
        open={confirmRestoreVersion !== null}
        onOpenChange={(o) => !o && setConfirmRestoreVersion(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('history.restoreConfirmTitle', { version: confirmRestoreVersion ?? 1 })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('history.restoreConfirm')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() =>
                confirmRestoreVersion !== null && void executeRestoreVersion(confirmRestoreVersion)
              }
            >
              {t('history.restoreVersion')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Rollback Sync Batch Confirmation */}
      <AlertDialog
        open={confirmRollbackBatchId !== null}
        onOpenChange={(o) => !o && setConfirmRollbackBatchId(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('history.rollbackConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('history.rollbackConfirm')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() =>
                confirmRollbackBatchId && void executeRollbackBatch(confirmRollbackBatchId)
              }
            >
              {t('history.rollbackBatch')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
