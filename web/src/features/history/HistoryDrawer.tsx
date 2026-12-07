import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { mapApiError } from '@/lib/api/errors'
import { listSpaceSyncBatches, rollbackSyncBatch } from '@/lib/api/syncClients'
import type {
  NodeVersion,
  SpaceNode,
  SpaceRevision,
  SyncBatch,
  VersionDiffPayload,
} from '@/lib/api/types'
import * as versionsAPI from '@/lib/api/versions'
import { hasCapability } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { useTreeStore } from '@/stores/tree'
import { formatDistanceToNow } from 'date-fns'
import { GitCompare, History, Laptop, Loader2, RotateCcw } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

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
  const { t } = useTranslation('kanri')
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const reloadAllLoaded = useTreeStore((s) => s.reloadAllLoaded)

  const defaultTab = initialTab ?? (node && node.kind === 'file' ? 'versions' : 'activity')
  const [tab, setTab] = useState<'versions' | 'activity' | 'sync'>(defaultTab)
  const [loading, setLoading] = useState(false)
  const [versions, setVersions] = useState<NodeVersion[]>([])
  const [revisions, setRevisions] = useState<SpaceRevision[]>([])
  const [batches, setBatches] = useState<SyncBatch[]>([])
  const [diff, setDiff] = useState<VersionDiffPayload | null>(null)
  const [diffLoading, setDiffLoading] = useState(false)

  const canRestore = node ? hasCapability(node.effectiveCapabilities, 'history_restore') : true

  useEffect(() => {
    setTab(initialTab ?? (node && node.kind === 'file' ? 'versions' : 'activity'))
    setDiff(null)
  }, [initialTab, node, open])

  const loadTab = useCallback(async () => {
    if (!open || !spaceId) return
    setLoading(true)
    try {
      if (tab === 'versions' && node && node.kind === 'file') {
        const res = await versionsAPI.listNodeVersions(spaceId, node.nodeId)
        setVersions(res.items)
      } else if (tab === 'activity') {
        const res = await versionsAPI.listSpaceRevisions(spaceId)
        setRevisions(res.items)
      } else if (tab === 'sync') {
        const res = await listSpaceSyncBatches(spaceId)
        setBatches(res.items)
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [open, spaceId, tab, node, t])

  useEffect(() => {
    void loadTab()
  }, [loadTab])

  const handleDiff = async (fromVersion: number, toVersion: number) => {
    if (!node) return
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

  const handleRestoreVersion = async (versionNo: number) => {
    if (!node) return
    if (!window.confirm(t('history.restoreConfirm', { version: versionNo }))) return
    try {
      const restored = await versionsAPI.restoreNodeVersion(spaceId, node.nodeId, versionNo)
      upsertNode(restored)
      toast.success(t('history.restoredToast'))
      await loadTab()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleRollbackBatch = async (batchId: string) => {
    if (!window.confirm(t('history.rollbackConfirm'))) return
    try {
      await rollbackSyncBatch(spaceId, batchId)
      toast.success(t('history.restoredToast'))
      await reloadAllLoaded(spaceId)
      await loadTab()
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

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="flex max-h-[88vh] flex-col overflow-hidden sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <History className="size-5 text-primary" />
            <span>
              {t('history.title')}
              {node ? ` · ${node.name}` : ''}
            </span>
          </DialogTitle>
        </DialogHeader>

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

          <TabsContent value="versions" className="mt-3 flex-1 space-y-3 overflow-y-auto pr-1">
            {loading ? (
              <div className="flex justify-center py-10">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : versions.length === 0 ? (
              <p className="py-8 text-center text-xs text-muted-foreground">{t('common.empty')}</p>
            ) : (
              <div className="space-y-2">
                {versions.map((v, idx) => {
                  const prev = versions[idx + 1]
                  return (
                    <div
                      key={v.versionId || v.versionNo}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card p-3 text-sm"
                    >
                      <div className="space-y-0.5">
                        <div className="flex items-center gap-2">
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
                        <p className="text-xs text-muted-foreground">
                          {v.changeNote || '—'} · {formatBytes(v.sizeBytes)} ·{' '}
                          {v.createdAt
                            ? formatDistanceToNow(new Date(v.createdAt), { addSuffix: true })
                            : ''}
                        </p>
                      </div>
                      <div className="flex items-center gap-1.5">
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
                        {idx > 0 && canRestore && (
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 gap-1 text-xs"
                            onClick={() => void handleRestoreVersion(v.versionNo)}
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
              </div>
            )}

            {diff && (
              <div className="space-y-2 rounded-xl border bg-muted-surface/20 p-3">
                <div className="flex items-center justify-between text-xs font-semibold">
                  <span>
                    {t('history.diffTitle', {
                      from: diff.fromVersion,
                      to: diff.toVersion,
                    })}
                  </span>
                  <Button variant="ghost" size="sm" className="h-6 text-xs" onClick={() => setDiff(null)}>
                    {t('common.close')}
                  </Button>
                </div>
                <div className="max-h-72 overflow-auto rounded-lg border bg-background font-mono text-xs">
                  {diff.lines.map((line, i) => (
                    <div
                      key={i}
                      className={`flex gap-3 px-3 py-0.5 ${
                        line.op === 'insert' || line.op === '+'
                          ? 'bg-emerald-500/15 text-emerald-900 dark:text-emerald-200'
                          : line.op === 'delete' || line.op === '-'
                            ? 'bg-red-500/15 text-red-900 dark:text-red-200'
                            : 'text-muted-foreground'
                      }`}
                    >
                      <span className="w-4 shrink-0 select-none font-bold">
                        {line.op === 'insert' || line.op === '+'
                          ? '+'
                          : line.op === 'delete' || line.op === '-'
                            ? '-'
                            : ' '}
                      </span>
                      <span className="whitespace-pre-wrap break-all">{line.text}</span>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </TabsContent>

          <TabsContent value="activity" className="mt-3 flex-1 space-y-2 overflow-y-auto pr-1">
            {loading ? (
              <div className="flex justify-center py-10">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : revisions.length === 0 ? (
              <p className="py-8 text-center text-xs text-muted-foreground">{t('common.empty')}</p>
            ) : (
              revisions.map((rev) => (
                <div
                  key={rev.revisionNo}
                  className="flex items-start justify-between gap-3 rounded-lg border bg-card p-3 text-sm"
                >
                  <div className="space-y-0.5">
                    <div className="flex items-center gap-2">
                      <span className="rounded bg-muted-surface px-1.5 py-0.5 text-xs font-medium">
                        #{rev.revisionNo}
                      </span>
                      <span className="font-medium">{rev.summary || sourceLabel(rev.source)}</span>
                    </div>
                    <p className="text-xs text-muted-foreground">
                      {sourceLabel(rev.source)} ·{' '}
                      {rev.createdAt
                        ? formatDistanceToNow(new Date(rev.createdAt), { addSuffix: true })
                        : ''}
                    </p>
                  </div>
                </div>
              ))
            )}
          </TabsContent>

          <TabsContent value="sync" className="mt-3 flex-1 space-y-2 overflow-y-auto pr-1">
            {loading ? (
              <div className="flex justify-center py-10">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : batches.length === 0 ? (
              <p className="py-8 text-center text-xs text-muted-foreground">{t('common.empty')}</p>
            ) : (
              batches.map((b) => (
                <div
                  key={b.batchId}
                  className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-card p-3 text-sm"
                >
                  <div className="space-y-0.5">
                    <div className="flex items-center gap-2">
                      <Laptop className="size-4 text-primary" />
                      <span className="font-medium">{b.summary || `Sync #${b.revisionNo}`}</span>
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
                  </div>
                  {!b.rolledBackAt && (
                    <Button
                      size="sm"
                      variant="outline"
                      className="h-7 gap-1 text-xs"
                      onClick={() => void handleRollbackBatch(b.batchId)}
                    >
                      <RotateCcw className="size-3.5" />
                      <span>{t('history.rollbackBatch')}</span>
                    </Button>
                  )}
                </div>
              ))
            )}
          </TabsContent>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
