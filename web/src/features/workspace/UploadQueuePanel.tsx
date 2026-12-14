import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Progress } from '@/components/ui/progress'
import { formatBytes } from '@/lib/config'
import { useUploadQueueStore, type UploadTask } from '@/lib/upload/uploadManager'
import { validateWindowsFilename } from '@/lib/windowsFilename'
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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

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
          className="h-7 text-xs bg-background"
        />
        <Button
          type="button"
          size="sm"
          variant="secondary"
          className="h-7 px-2 text-xs shrink-0"
          disabled={Boolean(err)}
          onClick={() => void resolveConflictRename(task.id, newName)}
        >
          {t('upload.conflictRename')}
        </Button>
      </div>
      {err && (
        <p className="text-[11px] text-destructive">{t(`tree.filenameError.${err}`)}</p>
      )}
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

export function UploadQueuePanel() {
  const { t } = useTranslation('kanri')
  const tasks = useUploadQueueStore((s) => s.tasks)
  const open = useUploadQueueStore((s) => s.open)
  const setOpen = useUploadQueueStore((s) => s.setOpen)
  const pauseTask = useUploadQueueStore((s) => s.pauseTask)
  const resumeTask = useUploadQueueStore((s) => s.resumeTask)
  const cancelTask = useUploadQueueStore((s) => s.cancelTask)
  const retryTask = useUploadQueueStore((s) => s.retryTask)
  const clearCompleted = useUploadQueueStore((s) => s.clearCompleted)

  const [collapsed, setCollapsed] = useState(false)

  if (!open || tasks.length === 0) return null

  const completedCount = tasks.filter(
    (item) => item.status === 'done' || item.status === 'dedup',
  ).length
  const activeCount = tasks.length - completedCount

  return (
    <div
      className="fixed bottom-4 right-4 z-40 w-[min(92vw,380px)] rounded-xl border bg-card shadow-lg overflow-hidden"
      data-testid="upload-queue-panel"
    >
      <div className="flex items-center justify-between gap-2 border-b bg-muted/40 px-3 py-2">
        <div className="flex items-center gap-2 text-xs font-semibold">
          <Upload className="size-3.5 text-primary" />
          <span>
            {t('upload.queueTitle', { active: completedCount, total: tasks.length })}
          </span>
        </div>
        <div className="flex items-center gap-1">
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
            size="icon"
            className="h-6 w-6"
            onClick={() => setCollapsed((v) => !v)}
            aria-label="Toggle queue"
          >
            {collapsed ? <ChevronUp className="size-3.5" /> : <ChevronDown className="size-3.5" />}
          </Button>
          {activeCount === 0 && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-6 w-6"
              onClick={() => setOpen(false)}
              aria-label={t('common.close')}
            >
              <X className="size-3.5" />
            </Button>
          )}
        </div>
      </div>

      {!collapsed && (
        <div className="max-h-80 divide-y overflow-y-auto custom-scrollbar">
          {tasks.map((task) => {
            const isRunning =
              task.status === 'queued' ||
              task.status === 'hashing' ||
              task.status === 'uploading' ||
              task.status === 'completing'
            return (
              <div key={task.id} className="px-3 py-2.5 text-xs">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium text-foreground">
                      {task.relativeDir ? `${task.relativeDir}/${task.filename}` : task.filename}
                    </p>
                    <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-muted-foreground">
                      <span>{formatBytes(task.sizeBytes)}</span>
                      <span>·</span>
                      {task.status === 'dedup' && (
                        <span className="inline-flex items-center gap-0.5 text-emerald-600 dark:text-emerald-400 font-medium">
                          <Sparkles className="size-3" />
                          {t('upload.dedupDone')}
                        </span>
                      )}
                      {task.status === 'done' && (
                        <span className="inline-flex items-center gap-0.5 text-emerald-600 dark:text-emerald-400 font-medium">
                          <CheckCircle2 className="size-3" />
                          {t('upload.done')}
                        </span>
                      )}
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

                  <div className="flex items-center gap-0.5 shrink-0">
                    {isRunning && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-6 w-6"
                        title={t('upload.pause')}
                        onClick={() => pauseTask(task.id)}
                      >
                        <Pause className="size-3" />
                      </Button>
                    )}
                    {task.status === 'paused' && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-6 w-6"
                        title={t('upload.resume')}
                        onClick={() => resumeTask(task.id)}
                      >
                        <Play className="size-3" />
                      </Button>
                    )}
                    {task.status === 'failed' && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-6 w-6"
                        title={t('upload.retry')}
                        onClick={() => retryTask(task.id)}
                      >
                        <RotateCcw className="size-3" />
                      </Button>
                    )}
                    {task.status !== 'done' && task.status !== 'dedup' && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-6 w-6"
                        title={t('upload.cancel')}
                        onClick={() => cancelTask(task.id)}
                      >
                        <X className="size-3" />
                      </Button>
                    )}
                  </div>
                </div>

                {isRunning && <Progress value={task.progress} className="mt-1.5 h-1.5" />}

                {task.status === 'conflict' && <ConflictRow task={task} />}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
