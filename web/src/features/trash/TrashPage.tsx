import { FolderPickerDialog } from '@/components/FolderPickerDialog'
import { TooltipWrapper } from '@/components/TooltipWrapper'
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
import { Checkbox } from '@kanri/design-system/office'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as trashAPI from '@/lib/api/trash'
import type { SpaceNode } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { formatRelativeTime, parseTimestamp } from '@/lib/dateLocale'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import {
  Clock,
  FileText,
  Folder,
  FolderInput,
  Loader2,
  RotateCcw,
  ShieldAlert,
  Trash2,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'
import { toast } from 'sonner'

const BATCH_TRASH_CHUNK_SIZE = 200

export function TrashPage() {
  const { t, i18n } = useTranslation('kanri')
  const { spaceId } = useParams()
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const targetSpaceId = spaceId || activeSpaceId || ''
  const space = useSpacesStore((s) => s.spaces.find((sp) => sp.spaceId === targetSpaceId) ?? null)
  const reloadAllLoaded = useTreeStore((s) => s.reloadAllLoaded)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const usersById = useUserDirectoryStore((s) => s.usersById)

  const [items, setItems] = useState<SpaceNode[]>([])
  const [page, setPage] = useState(1)
  const [hasMore, setHasMore] = useState(false)
  const [loading, setLoading] = useState(true)
  const [nowMs, setNowMs] = useState(() => Date.now())
  const [purgeTarget, setPurgeTarget] = useState<SpaceNode | null>(null)
  const [restoreFolderTarget, setRestoreFolderTarget] = useState<SpaceNode | null>(null)
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set())
  const [batchPurgeOpen, setBatchPurgeOpen] = useState(false)
  const [emptyTrashOpen, setEmptyTrashOpen] = useState(false)
  const [batchBusy, setBatchBusy] = useState(false)

  const retention = useSpaceRetentionStatus(targetSpaceId)
  const retentionDays = space?.trashRetentionDays || 30

  useEffect(() => {
    setSelectedIds(new Set())
  }, [targetSpaceId])

  const loadTrash = useCallback(
    async (nextPage = 1, append = false) => {
      if (!targetSpaceId) return
      setLoading(true)
      try {
        const res = await trashAPI.listSpaceTrash(targetSpaceId, { page: nextPage, pageSize: 50 })
        setItems((prev) => (append ? [...prev, ...res.items] : res.items))
        setPage(nextPage)
        setHasMore(Boolean(res.page?.hasMore))
        setNowMs(Date.now())
        void resolveIds(res.items.map((it) => it.deletedBy || it.updatedBy))
      } catch (err) {
        toast.error(mapApiError(err, t('common.unknownError')).message)
      } finally {
        setLoading(false)
      }
    },
    [targetSpaceId, resolveIds, t],
  )

  useEffect(() => {
    void loadTrash(1, false)
  }, [loadTrash])

  const handleRestore = async (item: SpaceNode, targetParentId?: string) => {
    try {
      await trashAPI.restoreTrashNode(
        targetSpaceId,
        item.nodeId,
        targetParentId !== undefined ? { targetParentId } : undefined,
      )
      setItems((prev) => prev.filter((n) => n.nodeId !== item.nodeId))
      await reloadAllLoaded(targetSpaceId)
      toast.success(t('trash.restoredToast', { name: item.name }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const executePurge = async (item: SpaceNode) => {
    setPurgeTarget(null)
    try {
      await trashAPI.purgeTrashNode(targetSpaceId, item.nodeId)
      setItems((prev) => prev.filter((n) => n.nodeId !== item.nodeId))
      setSelectedIds((prev) => {
        const next = new Set(prev)
        next.delete(item.nodeId)
        return next
      })
      toast.success(t('trash.purgedToast', { name: item.name }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const allItemIds = useMemo(() => items.map((it) => it.nodeId), [items])
  const allSelected = items.length > 0 && selectedIds.size === items.length
  const someSelected = selectedIds.size > 0 && selectedIds.size < items.length

  const toggleSelectAll = () => {
    if (allSelected) {
      setSelectedIds(new Set())
    } else {
      setSelectedIds(new Set(allItemIds))
    }
  }

  const toggleSelectItem = (nodeId: string) => {
    setSelectedIds((prev) => {
      const next = new Set(prev)
      if (next.has(nodeId)) next.delete(nodeId)
      else next.add(nodeId)
      return next
    })
  }

  const handleBatchRestore = async () => {
    const ids = Array.from(selectedIds)
    if (ids.length === 0) return
    setBatchBusy(true)
    const doneSet = new Set<string>()
    let totalProcessed = 0
    try {
      for (let i = 0; i < ids.length; i += BATCH_TRASH_CHUNK_SIZE) {
        const chunk = ids.slice(i, i + BATCH_TRASH_CHUNK_SIZE)
        const res = await trashAPI.batchRestoreTrash(targetSpaceId, chunk)
        const restored = res.nodeIds.length > 0 ? res.nodeIds : chunk
        for (const id of restored) doneSet.add(id)
        totalProcessed += res.processed || restored.length
      }
      setItems((prev) => prev.filter((n) => !doneSet.has(n.nodeId)))
      setSelectedIds(new Set())
      await reloadAllLoaded(targetSpaceId)
      toast.success(t('trash.batchRestoredToast', { count: totalProcessed || doneSet.size }))
    } catch (err) {
      if (doneSet.size > 0) {
        setItems((prev) => prev.filter((n) => !doneSet.has(n.nodeId)))
      }
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  const executeBatchPurge = async () => {
    const ids = Array.from(selectedIds)
    setBatchPurgeOpen(false)
    if (ids.length === 0) return
    setBatchBusy(true)
    const doneSet = new Set<string>()
    let totalProcessed = 0
    try {
      for (let i = 0; i < ids.length; i += BATCH_TRASH_CHUNK_SIZE) {
        const chunk = ids.slice(i, i + BATCH_TRASH_CHUNK_SIZE)
        const res = await trashAPI.batchPurgeTrash(targetSpaceId, chunk)
        const purged = res.nodeIds.length > 0 ? res.nodeIds : chunk
        for (const id of purged) doneSet.add(id)
        totalProcessed += res.processed || purged.length
      }
      setItems((prev) => prev.filter((n) => !doneSet.has(n.nodeId)))
      setSelectedIds(new Set())
      toast.success(t('trash.batchPurgedToast', { count: totalProcessed || doneSet.size }))
    } catch (err) {
      if (doneSet.size > 0) {
        setItems((prev) => prev.filter((n) => !doneSet.has(n.nodeId)))
      }
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  const executeEmptyTrash = async () => {
    setEmptyTrashOpen(false)
    if (!targetSpaceId) return
    setBatchBusy(true)
    let totalPurged = 0
    try {
      const allIds: string[] = []
      if (!hasMore) {
        for (const it of items) allIds.push(it.nodeId)
      } else {
        let nextPage = 1
        while (nextPage <= 200) {
          const res = await trashAPI.listSpaceTrash(targetSpaceId, {
            page: nextPage,
            pageSize: 100,
          })
          for (const it of res.items) allIds.push(it.nodeId)
          if (!res.page?.hasMore || res.items.length === 0) break
          nextPage += 1
        }
      }
      const uniqueIds = Array.from(new Set(allIds))
      for (let i = 0; i < uniqueIds.length; i += BATCH_TRASH_CHUNK_SIZE) {
        const chunk = uniqueIds.slice(i, i + BATCH_TRASH_CHUNK_SIZE)
        const res = await trashAPI.batchPurgeTrash(targetSpaceId, chunk)
        totalPurged += res.processed || res.nodeIds.length || chunk.length
      }
      setItems([])
      setHasMore(false)
      setSelectedIds(new Set())
      toast.success(t('trash.emptiedToast', { count: totalPurged }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
      void loadTrash(1, false)
    } finally {
      setBatchBusy(false)
    }
  }

  const computeRemainingDays = (deletedAt?: string | null): number | null => {
    const d = parseTimestamp(deletedAt)
    if (!d) return null
    const expireMs = d.getTime() + retentionDays * 86400_000
    const diff = Math.ceil((expireMs - nowMs) / 86400_000)
    return Math.max(0, diff)
  }

  const canRestoreSpace = hasCapability(space?.effectiveCapabilities, 'history_restore')
  const canPurgeSpace =
    hasCapability(space?.effectiveCapabilities, 'manage_acl') ||
    hasCapability(space?.effectiveCapabilities, 'history_restore')

  return (
    <div className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8">
      <div className="flex flex-wrap items-start justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <Trash2 className="size-5 text-primary" />
            <h1 className="text-2xl font-semibold tracking-tight">{t('trash.title')}</h1>
            <RetentionBadges status={retention.status} />
          </div>
          <p className="text-sm text-muted-foreground">{t('trash.subtitle')}</p>
        </div>
        {canPurgeSpace && items.length > 0 && (
          <TooltipWrapper
            label={retention.isDeleteProtected ? t('retention.purgeDisabledTip') : ''}
          >
            <span className="inline-flex">
              <Button
                type="button"
                size="sm"
                variant="destructive"
                disabled={batchBusy || retention.isDeleteProtected}
                onClick={() => setEmptyTrashOpen(true)}
                className="gap-1.5"
                data-testid="trash-empty-all-btn"
              >
                {batchBusy ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Trash2 className="size-3.5" />
                )}
                <span>{t('trash.emptyTrashButton')}</span>
              </Button>
            </span>
          </TooltipWrapper>
        )}
      </div>

      {retention.isDeleteProtected && (
        <div
          className="flex items-start gap-2.5 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-xs text-amber-900 dark:text-amber-200"
          data-testid="trash-retention-banner"
        >
          <ShieldAlert className="mt-0.5 size-4 shrink-0" />
          <p>{t('retention.purgeBlockedBanner')}</p>
        </div>
      )}

      {selectedIds.size > 0 && (
        <div
          className="flex flex-wrap items-center justify-between gap-2 rounded-xl border bg-card px-4 py-2.5 shadow-xs"
          data-testid="trash-batch-bar"
        >
          <div className="flex items-center gap-2 text-xs font-medium">
            <span>{t('batch.selectedCount', { count: selectedIds.size })}</span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-6 px-1.5 text-xs text-muted-foreground"
              onClick={() => setSelectedIds(new Set())}
            >
              <X className="size-3.5" />
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {canRestoreSpace && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={batchBusy}
                onClick={() => void handleBatchRestore()}
                className="h-7 gap-1.5 text-xs"
                data-testid="trash-batch-restore-btn"
              >
                <RotateCcw className="size-3.5" />
                <span>{t('trash.batchRestore')}</span>
              </Button>
            )}
            {canPurgeSpace && (
              <TooltipWrapper
                label={retention.isDeleteProtected ? t('retention.purgeDisabledTip') : ''}
              >
                <span className="inline-flex">
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    disabled={batchBusy || retention.isDeleteProtected}
                    onClick={() => setBatchPurgeOpen(true)}
                    className="h-7 gap-1.5 text-xs"
                    data-testid="trash-batch-purge-btn"
                  >
                    <Trash2 className="size-3.5" />
                    <span>{t('trash.batchPurge')}</span>
                  </Button>
                </span>
              </TooltipWrapper>
            )}
          </div>
        </div>
      )}

      {loading && items.length === 0 ? (
        <div className="flex justify-center py-16">
          <Loader2 className="size-6 animate-spin text-muted-foreground" />
        </div>
      ) : items.length === 0 ? (
        <div className="rounded-xl border border-dashed py-16 text-center text-sm text-muted-foreground">
          {t('trash.empty')}
        </div>
      ) : (
        <div className="space-y-3">
          <div className="overflow-hidden rounded-xl border bg-card">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b bg-muted-surface/40 text-left text-xs text-muted-foreground">
                  <th className="w-10 px-3 py-2.5">
                    <Checkbox
                      checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                      onCheckedChange={toggleSelectAll}
                      aria-label={t('batch.selectAll')}
                      data-testid="trash-select-all"
                    />
                  </th>
                  <th className="px-4 py-2.5 font-medium">{t('folder.nameCol')}</th>
                  <th className="hidden px-4 py-2.5 font-medium sm:table-cell">
                    {t('trash.originalPath')}
                  </th>
                  <th className="hidden px-4 py-2.5 font-medium lg:table-cell">
                    {t('trash.deletedBy')}
                  </th>
                  <th className="hidden px-4 py-2.5 font-medium md:table-cell">
                    {t('trash.deletedAt')}
                  </th>
                  <th className="px-4 py-2.5 text-right font-medium">{t('common.actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {items.map((item) => {
                  const deleterId = item.deletedBy || item.updatedBy
                  const deleter = deleterId ? usersById[deleterId] : undefined
                  const deleterName = deleter?.nickname || deleter?.username || '—'
                  const remaining = computeRemainingDays(item.deletedAt)
                  const canRestoreItem =
                    canRestoreSpace || hasCapability(item.effectiveCapabilities, 'history_restore')
                  const canPurgeItem =
                    canPurgeSpace || hasCapability(item.effectiveCapabilities, 'manage_acl')
                  const isSelected = selectedIds.has(item.nodeId)

                  return (
                    <tr key={item.nodeId} className={isSelected ? 'bg-primary/5' : undefined}>
                      <td className="px-3 py-3">
                        <Checkbox
                          checked={isSelected}
                          onCheckedChange={() => toggleSelectItem(item.nodeId)}
                          aria-label={item.name}
                          data-testid={`trash-select-${item.name}`}
                        />
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-2">
                          {item.kind === 'folder' ? (
                            <Folder className="size-4 text-amber-500 shrink-0" />
                          ) : (
                            <FileText className="size-4 text-primary shrink-0" />
                          )}
                          <span className="font-medium">{item.name}</span>
                        </div>
                      </td>
                      <td className="hidden px-4 py-3 text-xs text-muted-foreground sm:table-cell">
                        {item.originalPath || '/'}
                      </td>
                      <td className="hidden px-4 py-3 text-xs text-muted-foreground lg:table-cell">
                        <div className="flex items-center gap-1.5">
                          {deleter && (
                            <Avatar className="h-5 w-5">
                              {deleter.avatar && (
                                <AvatarImage src={resolveApiUrl(deleter.avatar)} alt={deleterName} />
                              )}
                              <AvatarFallback className="text-[10px]">
                                {deleterName[0]?.toUpperCase()}
                              </AvatarFallback>
                            </Avatar>
                          )}
                          <span>{deleterName}</span>
                        </div>
                      </td>
                      <td className="hidden px-4 py-3 text-xs text-muted-foreground md:table-cell">
                        <div className="space-y-0.5">
                          <div>{formatRelativeTime(item.deletedAt, i18n.language) || '—'}</div>
                          {remaining !== null && (
                            <span
                              className={`inline-flex items-center gap-1 text-[11px] ${
                                remaining <= 3 ? 'text-amber-600 dark:text-amber-400 font-medium' : ''
                              }`}
                            >
                              <Clock className="size-3" />
                              {remaining === 0
                                ? t('trash.expiredSoon')
                                : t('trash.remainingDays', { days: remaining })}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="px-4 py-3 text-right">
                        <div className="flex flex-wrap justify-end gap-1.5">
                          {canRestoreItem && (
                            <>
                              <Button
                                size="sm"
                                variant="outline"
                                className="h-7 gap-1 text-xs"
                                onClick={() => void handleRestore(item)}
                                data-testid={`trash-restore-${item.name}`}
                              >
                                <RotateCcw className="size-3.5" />
                                <span>{t('trash.restore')}</span>
                              </Button>
                              <Button
                                size="sm"
                                variant="outline"
                                className="h-7 gap-1 text-xs"
                                onClick={() => setRestoreFolderTarget(item)}
                                data-testid={`trash-restore-to-${item.name}`}
                              >
                                <FolderInput className="size-3.5" />
                                <span className="hidden sm:inline">
                                  {t('trash.restoreToFolder')}
                                </span>
                              </Button>
                            </>
                          )}
                          {canPurgeItem && (
                            <TooltipWrapper
                              label={
                                retention.isDeleteProtected ? t('retention.purgeDisabledTip') : ''
                              }
                            >
                              <span className="inline-flex">
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  disabled={retention.isDeleteProtected}
                                  className="h-7 gap-1 text-xs text-destructive hover:text-destructive"
                                  onClick={() => setPurgeTarget(item)}
                                  data-testid={`trash-purge-${item.name}`}
                                >
                                  <Trash2 className="size-3.5" />
                                  <span>{t('trash.purge')}</span>
                                </Button>
                              </span>
                            </TooltipWrapper>
                          )}
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>

          {hasMore && (
            <div className="flex justify-center">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={loading}
                onClick={() => void loadTrash(page + 1, true)}
              >
                {t('folder.loadMore')}
              </Button>
            </div>
          )}
        </div>
      )}

      {/* Restore to Chosen Folder */}
      {restoreFolderTarget && (
        <FolderPickerDialog
          open
          onOpenChange={(o) => !o && setRestoreFolderTarget(null)}
          spaceId={targetSpaceId}
          spaceName={space?.name}
          title={t('trash.restorePickerTitle')}
          description={t('trash.restorePickerDesc', { name: restoreFolderTarget.name })}
          confirmLabel={t('trash.restore')}
          onConfirm={async (targetParentId) => {
            await handleRestore(restoreFolderTarget, targetParentId)
          }}
        />
      )}

      {/* Permanent Purge Confirmation */}
      <AlertDialog open={purgeTarget !== null} onOpenChange={(o) => !o && setPurgeTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('trash.purgeConfirmTitle', { name: purgeTarget?.name ?? '' })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('trash.purgeConfirm')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => purgeTarget && void executePurge(purgeTarget)}
            >
              {t('trash.purge')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Batch Permanent Purge Confirmation */}
      <AlertDialog open={batchPurgeOpen} onOpenChange={setBatchPurgeOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('trash.batchPurgeConfirmTitle', { count: selectedIds.size })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('trash.purgeConfirm')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => void executeBatchPurge()}
              data-testid="trash-batch-purge-confirm"
            >
              {t('trash.batchPurge')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Empty Trash Confirmation */}
      <AlertDialog open={emptyTrashOpen} onOpenChange={setEmptyTrashOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('trash.emptyTrashConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('trash.emptyTrashConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => void executeEmptyTrash()}
              data-testid="trash-empty-all-confirm"
            >
              {t('trash.emptyTrashButton')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
