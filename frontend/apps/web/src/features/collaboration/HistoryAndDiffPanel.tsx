'use client'

import './i18n'
import { useEffect, useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Eye, GitCompare, History, Loader2, RefreshCw, RotateCcw } from 'lucide-react'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import {
  notifyExternalNodeVersion,
  syncCanonicalNodeCaches,
} from '@/lib/sync/saveCoordinator'
import { cn, formatBytes, formatDateTime, formatRelativeTime } from '@/lib/utils'
import { diffNodeVersions, listNodeVersions, restoreNodeVersion } from './api'
import { DiffViewerModal } from './DiffViewerModal'
import { useResolvedUsers } from './userCache'
import {
  getNodeVersionNo,
  hasCapability,
  type SpaceNode,
  type VersionDiffPayload,
} from './types'

export interface HistoryAndDiffPanelProps {
  spaceId: string
  node: SpaceNode
  onPreviewHistoricalVersion?: (versionNo: number) => void
  onNodeUpdated?: (node: SpaceNode) => void
}

function sourceLabelKey(source: string): string {
  switch (source) {
    case 'sync':
      return 'history.sourceSync'
    case 'upload':
      return 'history.sourceUpload'
    case 'restore':
      return 'history.sourceRestore'
    default:
      return 'history.sourceWeb'
  }
}

export function HistoryAndDiffPanel({
  spaceId,
  node,
  onPreviewHistoricalVersion,
  onNodeUpdated,
}: HistoryAndDiffPanelProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()

  const [compareFrom, setCompareFrom] = useState<number>(0)
  const [compareTo, setCompareTo] = useState<number>(0)
  const [diffLoading, setDiffLoading] = useState(false)
  const [activeDiff, setActiveDiff] = useState<VersionDiffPayload | null>(null)
  const [confirmRestoreVersion, setConfirmRestoreVersion] = useState<number | null>(null)
  const [restoring, setRestoring] = useState(false)

  const currentVersionNo = getNodeVersionNo(node)
  const canRestore =
    !node.effectiveCapabilities ||
    node.effectiveCapabilities.length === 0 ||
    hasCapability(node.effectiveCapabilities, 'history_restore')

  const versionsQ = useQuery({
    queryKey: ['node-versions', spaceId, node.nodeId],
    queryFn: ({ signal }) => listNodeVersions(spaceId, node.nodeId, { page: 1, pageSize: 50, signal }),
    enabled: Boolean(spaceId && node.nodeId && node.kind === 'file'),
    staleTime: 15_000,
  })

  useEffect(() => {
    if (!spaceId || !node.nodeId || node.kind !== 'file' || !currentVersionNo) return
    void queryClient.invalidateQueries({ queryKey: ['node-versions', spaceId, node.nodeId] })
  }, [spaceId, node.nodeId, node.kind, currentVersionNo, queryClient])

  const versions = useMemo(() => versionsQ.data?.items ?? [], [versionsQ.data?.items])
  const { getUser, getDisplayName } = useResolvedUsers(versions.map((v) => v.actorAccountId))

  useEffect(() => {
    if (versions.length >= 2) {
      setCompareTo((prev) => (prev && versions.some((v) => v.versionNo === prev) ? prev : versions[0]!.versionNo))
      setCompareFrom((prev) =>
        prev && versions.some((v) => v.versionNo === prev) ? prev : versions[1]!.versionNo,
      )
    } else if (versions.length === 1) {
      setCompareTo(versions[0]!.versionNo)
      setCompareFrom(versions[0]!.versionNo)
    }
  }, [versions])

  const runDiff = async (fromVer: number, toVer: number) => {
    if (!fromVer || !toVer || fromVer === toVer) {
      toast.info(t('history.sameVersionHint'))
      return
    }
    setDiffLoading(true)
    try {
      const payload = await diffNodeVersions(spaceId, node.nodeId, fromVer, toVer)
      setActiveDiff(payload)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDiffLoading(false)
    }
  }

  const handleRestore = async () => {
    if (confirmRestoreVersion === null || restoring) return
    setRestoring(true)
    try {
      const updated = await restoreNodeVersion(spaceId, node.nodeId, confirmRestoreVersion)
      toast.success(t('history.restoredToast', { version: confirmRestoreVersion }))
      setConfirmRestoreVersion(null)
      const restoredVer = getNodeVersionNo(updated)
      const normalizedUpdated: SpaceNode =
        restoredVer !== undefined
          ? ({ ...updated, currentVersionNo: restoredVer, versionNo: restoredVer } as SpaceNode)
          : updated
      if (restoredVer && restoredVer > 0) {
        setCompareTo(restoredVer)
        syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
          currentVersionNo: restoredVer,
          versionNo: restoredVer,
          updatedAt: updated.updatedAt,
          sizeBytes: updated.sizeBytes,
          blobHash: updated.blobHash,
        })
        notifyExternalNodeVersion(spaceId, node.nodeId, {
          versionNo: restoredVer,
          updatedAt: updated.updatedAt,
        })
      }
      queryClient.setQueryData(['node', spaceId, node.nodeId], normalizedUpdated)
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['node-versions', spaceId, node.nodeId] }),
        queryClient.invalidateQueries({ queryKey: ['node', spaceId, node.nodeId] }),
        queryClient.invalidateQueries({ queryKey: ['node', spaceId, node.nodeId, 'content'] }),
        queryClient.invalidateQueries({ queryKey: ['tree', spaceId] }),
        queryClient.invalidateQueries({ queryKey: ['space', spaceId, 'usage'] }),
      ])
      onNodeUpdated?.(normalizedUpdated)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setRestoring(false)
    }
  }

  if (node.kind !== 'file') {
    return (
      <div className="flex flex-col items-center justify-center p-8 text-center text-xs text-muted-foreground">
        <History className="mb-2 size-6 opacity-40" />
        <p>{t('common.empty')}</p>
      </div>
    )
  }

  return (
    <div className="flex h-full flex-col" data-testid="history-diff-panel">
      {/* Compare 2 Versions Bar */}
      <div className="space-y-2 border-b bg-muted/15 px-3.5 py-2.5">
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs font-semibold text-foreground">{t('history.fileVersionsTab')}</span>
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="size-7"
            onClick={() => void versionsQ.refetch()}
            aria-label={t('common.refresh')}
          >
            <RefreshCw className={cn('size-3.5', versionsQ.isFetching && 'animate-spin')} />
          </Button>
        </div>

        {versions.length >= 2 && (
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            <select
              value={compareFrom}
              onChange={(e) => setCompareFrom(Number(e.target.value))}
              aria-label={t('history.compareFrom')}
              className="h-7 min-w-0 flex-1 rounded-md border border-input bg-background px-2 text-xs tabular-nums"
              data-testid="history-compare-from"
            >
              {versions.map((v) => (
                <option key={v.versionNo} value={v.versionNo}>
                  v{v.versionNo}
                </option>
              ))}
            </select>
            <span className="text-muted-foreground">→</span>
            <select
              value={compareTo}
              onChange={(e) => setCompareTo(Number(e.target.value))}
              aria-label={t('history.compareTo')}
              className="h-7 min-w-0 flex-1 rounded-md border border-input bg-background px-2 text-xs tabular-nums"
              data-testid="history-compare-to"
            >
              {versions.map((v) => (
                <option key={v.versionNo} value={v.versionNo}>
                  v{v.versionNo}
                </option>
              ))}
            </select>
            <Button
              type="button"
              size="sm"
              variant="secondary"
              className="h-7 gap-1 px-2.5 text-xs"
              disabled={diffLoading || compareFrom === compareTo}
              onClick={() => void runDiff(compareFrom, compareTo)}
              data-testid="history-compare-btn"
            >
              {diffLoading ? (
                <Loader2 className="size-3 animate-spin" />
              ) : (
                <GitCompare className="size-3" />
              )}
              <span>Diff</span>
            </Button>
          </div>
        )}
      </div>

      {/* Timeline */}
      <div className="flex-1 space-y-2 overflow-y-auto p-3.5">
        {versionsQ.isLoading ? (
          <div className="flex justify-center py-10">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        ) : versions.length === 0 ? (
          <div className="rounded-xl border border-dashed py-10 text-center text-xs text-muted-foreground">
            {t('common.empty')}
          </div>
        ) : (
          versions.map((v, idx) => {
            const isLatest = currentVersionNo ? v.versionNo === currentVersionNo : idx === 0
            const prevVersion = versions[idx + 1]
            const actorCard = getUser(v.actorAccountId)
            const actorName = getDisplayName(v.actorAccountId)
            return (
              <div
                key={v.versionId || v.versionNo}
                className="space-y-2 rounded-lg border bg-card p-3 text-xs"
                data-testid={`version-row-${v.versionNo}`}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="tabular-nums font-semibold text-foreground">
                        {t('history.versionItem', { version: v.versionNo })}
                      </span>
                      {isLatest && (
                        <span className="rounded-full bg-primary/12 px-1.5 py-0.5 text-[10px] font-medium text-primary">
                          {t('history.latestBadge')}
                        </span>
                      )}
                      <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                        {t(sourceLabelKey(v.source))}
                      </span>
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                      <Avatar className="size-4">
                        {actorCard?.avatar && (
                          <AvatarImage src={resolveApiUrl(actorCard.avatar)} alt={actorName} />
                        )}
                        <AvatarFallback className="text-[9px]">
                          {actorName[0]?.toUpperCase() || '?'}
                        </AvatarFallback>
                      </Avatar>
                      <span className="truncate font-medium text-foreground/90">{actorName}</span>
                      <span>·</span>
                      <span title={formatDateTime(v.createdAt, i18n.language)}>
                        {formatRelativeTime(v.createdAt, i18n.language)}
                      </span>
                      <span>·</span>
                      <span className="tabular-nums">{formatBytes(v.sizeBytes)}</span>
                    </div>

                    {v.changeNote && (
                      <p className="rounded bg-muted/40 px-2 py-1 text-[11px] text-muted-foreground">
                        {v.changeNote}
                      </p>
                    )}
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
                  {onPreviewHistoricalVersion && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-6 gap-1 px-2 text-[11px]"
                      onClick={() => onPreviewHistoricalVersion(v.versionNo)}
                      data-testid={`version-preview-${v.versionNo}`}
                    >
                      <Eye className="size-3" />
                      <span>{t('history.previewVersion')}</span>
                    </Button>
                  )}
                  {prevVersion && (
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="h-6 gap-1 px-2 text-[11px]"
                      disabled={diffLoading}
                      onClick={() => void runDiff(prevVersion.versionNo, v.versionNo)}
                      data-testid={`version-diff-prev-${v.versionNo}`}
                    >
                      <GitCompare className="size-3" />
                      <span>{t('history.compareWithPrev')}</span>
                    </Button>
                  )}
                  {!isLatest && canRestore && (
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="ml-auto h-6 gap-1 px-2 text-[11px] text-primary hover:text-primary"
                      onClick={() => setConfirmRestoreVersion(v.versionNo)}
                      data-testid={`version-restore-${v.versionNo}`}
                    >
                      <RotateCcw className="size-3" />
                      <span>{t('history.restoreVersion')}</span>
                    </Button>
                  )}
                </div>
              </div>
            )
          })
        )}
      </div>

      {/* Diff Modal */}
      {activeDiff && (
        <DiffViewerModal
          open={Boolean(activeDiff)}
          onOpenChange={(o) => !o && setActiveDiff(null)}
          fromVersion={activeDiff.fromVersion}
          toVersion={activeDiff.toVersion}
          lines={activeDiff.lines}
        />
      )}

      {/* Restore Confirmation */}
      <AlertDialog
        open={confirmRestoreVersion !== null}
        onOpenChange={(o) => !o && setConfirmRestoreVersion(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('history.restoreConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('history.restoreConfirm', { version: confirmRestoreVersion ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={restoring}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction disabled={restoring} onClick={() => void handleRestore()}>
              {restoring && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
              {t('history.restoreVersion')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
