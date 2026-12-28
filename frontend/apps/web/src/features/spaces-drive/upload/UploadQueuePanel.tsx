'use client'

import '../i18n'
import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Pause,
  Play,
  RotateCcw,
  Sparkles,
  Upload,
  X,
} from 'lucide-react'
import { formatBytes, validateWindowsFilename } from '@/lib/utils'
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
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ProgressBar } from '../components/ProgressBar'
import {
  subscribeUploadCompleted,
  useUploadQueueStore,
  type UploadTask,
} from './uploadManager'

function suggestRename(name: string): string {
  const dot = name.lastIndexOf('.')
  if (dot > 0) return `${name.slice(0, dot)}-1${name.slice(dot)}`
  return `${name}-1`
}

function ConflictRow({ task }: { task: UploadTask }) {
  const { t } = useTranslation('kanri')
  const resolveConflictOverwrite = useUploadQueueStore((s) => s.resolveConflictOverwrite)
  const resolveConflictRename = useUploadQueueStore((s) => s.resolveConflictRename)
  const [newName, setNewName] = useState(() => suggestRename(task.filename))
  const err = validateWindowsFilename(newName)

  return (
    <div className="mt-2 space-y-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs">
      <p className="font-medium text-amber-900 dark:text-amber-200">
        {t('upload.conflictTitle', { name: task.filename })}
      </p>
      {!task.canOverwrite && (
        <p className="text-[11px] text-amber-800 dark:text-amber-300">
          {t('upload.conflictAppendOnly')}
        </p>
      )}
      <div className="flex gap-1.5">
        <Input
          value={newName}
          onChange={(e) => setNewName(e.target.value)}
          placeholder={t('upload.newNamePlaceholder')}
          className="h-7 bg-background text-xs"
        />
        <Button
          type="button"
          size="sm"
          variant="secondary"
          className="h-7 shrink-0 px-2 text-xs"
          disabled={Boolean(err)}
          onClick={() => void resolveConflictRename(task.id, newName)}
        >
          {t('upload.conflictRename')}
        </Button>
      </div>
      {err && <p className="text-[11px] text-destructive">{t(`tree.filenameError.${err}`)}</p>}
      {task.canOverwrite && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 w-full text-xs"
          onClick={() => void resolveConflictOverwrite(task.id)}
        >
          {t('upload.conflictOverwrite')}
        </Button>
      )}
    </div>
  )
}

function UploadTaskRow({
  task,
  onPause,
  onResume,
  onRetry,
  onCancel,
}: {
  task: UploadTask
  onPause: (id: string) => void
  onResume: (id: string) => void
  onRetry: (id: string) => void
  onCancel: (id: string) => void
}) {
  const { t } = useTranslation('kanri')
  const isRunning =
    task.status === 'queued' ||
    task.status === 'hashing' ||
    task.status === 'uploading' ||
    task.status === 'completing'

  return (
    <div className="border-b px-3 py-2.5 text-xs last:border-b-0">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium text-foreground">
            {task.relativeDir ? `${task.relativeDir}/${task.filename}` : task.filename}
          </p>
          <div className="mt-0.5 flex items-center gap-1.5 text-[11px] tabular-nums text-muted-foreground">
            <span>{formatBytes(task.sizeBytes)}</span>
            <span>·</span>
            {task.status === 'dedup' && (
              <span className="inline-flex items-center gap-0.5 font-medium text-emerald-600 dark:text-emerald-400">
                <Sparkles className="size-3" />
                {t('upload.dedupDone')}
              </span>
            )}
            {task.status === 'done' && (
              <span className="inline-flex items-center gap-0.5 font-medium text-emerald-600 dark:text-emerald-400">
                <CheckCircle2 className="size-3" />
                {t('upload.done')}
              </span>
            )}
            {task.status === 'queued' && <span>{t('upload.queued')}</span>}
            {task.status === 'hashing' && <span>{t('upload.hashing')}</span>}
            {task.status === 'uploading' && (
              <span>{t('upload.uploading', { percent: task.progress })}</span>
            )}
            {task.status === 'completing' && <span>{t('upload.completing')}</span>}
            {task.status === 'paused' && <span>{t('upload.paused')}</span>}
            {task.status === 'failed' && (
              <span className="inline-flex items-center gap-0.5 font-medium text-destructive">
                <AlertTriangle className="size-3 shrink-0" />
                {t('upload.failed')}
              </span>
            )}
          </div>
          {task.status === 'failed' && task.error && (
            <p
              className="mt-1 break-words whitespace-normal text-[11px] leading-relaxed text-destructive"
              title={task.error}
              data-testid="upload-task-error"
            >
              {task.error}
            </p>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-0.5">
          {isRunning && (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="size-6"
              title={t('upload.pause')}
              aria-label={t('upload.pause')}
              onClick={() => onPause(task.id)}
            >
              <Pause className="size-3" />
            </Button>
          )}
          {task.status === 'paused' && (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="size-6"
              title={t('upload.resume')}
              aria-label={t('upload.resume')}
              onClick={() => onResume(task.id)}
            >
              <Play className="size-3" />
            </Button>
          )}
          {task.status === 'failed' && (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="size-6"
              title={t('upload.retry')}
              aria-label={t('upload.retry')}
              onClick={() => onRetry(task.id)}
            >
              <RotateCcw className="size-3" />
            </Button>
          )}
          {task.status !== 'done' && task.status !== 'dedup' && (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="size-6"
              title={t('upload.cancel')}
              aria-label={t('upload.cancel')}
              onClick={() => onCancel(task.id)}
            >
              <X className="size-3" />
            </Button>
          )}
        </div>
      </div>

      {isRunning && <ProgressBar value={task.progress} className="mt-1.5 h-1.5" />}

      {task.status === 'conflict' && <ConflictRow task={task} />}
    </div>
  )
}

export function UploadQueuePanel() {
  const { t } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const tasks = useUploadQueueStore((s) => s.tasks)
  const open = useUploadQueueStore((s) => s.open)
  const setOpen = useUploadQueueStore((s) => s.setOpen)
  const pauseTask = useUploadQueueStore((s) => s.pauseTask)
  const resumeTask = useUploadQueueStore((s) => s.resumeTask)
  const cancelTask = useUploadQueueStore((s) => s.cancelTask)
  const retryTask = useUploadQueueStore((s) => s.retryTask)
  const pauseAll = useUploadQueueStore((s) => s.pauseAll)
  const resumeAll = useUploadQueueStore((s) => s.resumeAll)
  const retryAllFailed = useUploadQueueStore((s) => s.retryAllFailed)
  const cancelAll = useUploadQueueStore((s) => s.cancelAll)
  const clearCompleted = useUploadQueueStore((s) => s.clearCompleted)

  const [collapsed, setCollapsed] = useState(false)
  const [cancelAllConfirmOpen, setCancelAllConfirmOpen] = useState(false)
  const scrollParentRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    return subscribeUploadCompleted((spaceId) => {
      void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      void queryClient.invalidateQueries({ queryKey: ['space', spaceId, 'usage'] })
    })
  }, [queryClient])

  const rowVirtualizer = useVirtualizer({
    count: tasks.length,
    getScrollElement: () => scrollParentRef.current,
    estimateSize: (index) => {
      const task = tasks[index]
      if (!task) return 60
      if (task.status === 'conflict') return 160
      if (task.status === 'failed' && task.error) return 84
      return 62
    },
    overscan: 8,
    initialRect: { width: 380, height: 320 },
  })

  if (!open || tasks.length === 0) return null

  const completedCount = tasks.filter(
    (item) => item.status === 'done' || item.status === 'dedup',
  ).length
  const runningCount = tasks.filter(
    (item) =>
      item.status === 'queued' ||
      item.status === 'hashing' ||
      item.status === 'uploading' ||
      item.status === 'completing',
  ).length
  const pausedCount = tasks.filter((item) => item.status === 'paused').length
  const failedCount = tasks.filter((item) => item.status === 'failed').length
  const activeCount = tasks.length - completedCount

  const handleCancelAllClick = () => {
    if (activeCount <= 1) {
      cancelAll()
    } else {
      setCancelAllConfirmOpen(true)
    }
  }

  return (
    <>
      <div
        className="fixed bottom-4 right-4 z-40 w-[min(92vw,420px)] overflow-hidden rounded-xl border bg-card shadow-lg"
        data-testid="upload-queue-panel"
      >
        <div className="flex flex-wrap items-center justify-between gap-1.5 border-b bg-muted/40 px-3 py-2">
          <div className="flex items-center gap-2 text-xs font-semibold tabular-nums">
            <Upload className="size-3.5 shrink-0 text-primary" />
            <span>
              {t('upload.queueTitle', { active: completedCount, total: tasks.length })}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-1">
            {runningCount > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 px-1.5 text-[11px]"
                onClick={pauseAll}
                data-testid="upload-pause-all-btn"
              >
                {t('upload.pauseAll')}
              </Button>
            )}
            {runningCount === 0 && pausedCount > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 px-1.5 text-[11px]"
                onClick={resumeAll}
                data-testid="upload-resume-all-btn"
              >
                {t('upload.resumeAll')}
              </Button>
            )}
            {failedCount > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 px-1.5 text-[11px]"
                onClick={retryAllFailed}
                data-testid="upload-retry-all-btn"
              >
                {t('upload.retryAllFailed')}
              </Button>
            )}
            {activeCount > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 px-1.5 text-[11px] text-destructive hover:text-destructive"
                onClick={handleCancelAllClick}
                data-testid="upload-cancel-all-btn"
              >
                {t('upload.cancelAll')}
              </Button>
            )}
            {completedCount > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 px-1.5 text-[11px]"
                onClick={clearCompleted}
              >
                {t('upload.clearDone')}
              </Button>
            )}
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="size-6"
              onClick={() => setCollapsed((v) => !v)}
              aria-label={t('spacesDrive.toggleUploadQueue')}
            >
              {collapsed ? (
                <ChevronUp className="size-3.5" />
              ) : (
                <ChevronDown className="size-3.5" />
              )}
            </Button>
            {activeCount === 0 && (
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                className="size-6"
                onClick={() => setOpen(false)}
                aria-label={t('common.close')}
              >
                <X className="size-3.5" />
              </Button>
            )}
          </div>
        </div>

        {!collapsed && (
          <div
            ref={scrollParentRef}
            className="max-h-80 overflow-y-auto"
            data-testid="upload-queue-list"
          >
            <div
              style={{
                height: `${rowVirtualizer.getTotalSize()}px`,
                width: '100%',
                position: 'relative',
              }}
            >
              {rowVirtualizer.getVirtualItems().map((virtualRow) => {
                const task = tasks[virtualRow.index]
                if (!task) return null
                return (
                  <div
                    key={task.id}
                    data-index={virtualRow.index}
                    ref={rowVirtualizer.measureElement}
                    style={{
                      position: 'absolute',
                      top: 0,
                      left: 0,
                      width: '100%',
                      transform: `translateY(${virtualRow.start}px)`,
                    }}
                  >
                    <UploadTaskRow
                      task={task}
                      onPause={pauseTask}
                      onResume={resumeTask}
                      onRetry={retryTask}
                      onCancel={cancelTask}
                    />
                  </div>
                )
              })}
            </div>
          </div>
        )}
      </div>

      <AlertDialog open={cancelAllConfirmOpen} onOpenChange={setCancelAllConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('upload.cancelAllConfirmTitle', { count: activeCount })}
            </AlertDialogTitle>
            <AlertDialogDescription>{t('upload.cancelAllConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                setCancelAllConfirmOpen(false)
                cancelAll()
              }}
              data-testid="upload-cancel-all-confirm"
            >
              {t('upload.cancelAll')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
