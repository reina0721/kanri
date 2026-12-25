import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Progress } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import * as importsAPI from '@/lib/api/imports'
import { useFileDropPaste } from '@/lib/upload/fileDropPaste'
import type {
  ImportConflictPolicy,
  ImportSourceFormat,
  SpaceImportJob,
} from '@/lib/api/imports'
import {
  CheckCircle2,
  FileArchive,
  Loader2,
  RefreshCw,
  Upload,
  XCircle,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface ImportWizardDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  parentId?: string
  onCompleted?: () => void
}

const TERMINAL_STATUSES = new Set(['succeeded', 'failed', 'canceled'])

export function ImportWizardDialog({
  open,
  onOpenChange,
  spaceId,
  parentId,
  onCompleted,
}: ImportWizardDialogProps) {
  const { t } = useTranslation('kanri')
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const completedNotifiedRef = useRef<string | null>(null)

  const [format, setFormat] = useState<ImportSourceFormat>('markdown_zip')
  const [conflictPolicy, setConflictPolicy] = useState<ImportConflictPolicy>('rename')
  const [file, setFile] = useState<File | null>(null)
  const [uploading, setUploading] = useState(false)
  const [uploadPct, setUploadPct] = useState(0)

  const [activeJob, setActiveJob] = useState<SpaceImportJob | null>(null)
  const [history, setHistory] = useState<SpaceImportJob[]>([])
  const [loadingHistory, setLoadingHistory] = useState(false)
  const [canceling, setCanceling] = useState(false)

  const { dragActive: archiveDragActive, dropHandlers: archiveDropHandlers } = useFileDropPaste({
    disabled: uploading,
    allowPaste: false,
    accept: ['.zip', 'application/zip', 'application/x-zip-compressed'],
    maxFiles: 1,
    onFiles: (files) => {
      if (files[0]) setFile(files[0])
    },
    onReject: (reason, detail) => {
      if (reason === 'mime_not_allowed' && detail.file) {
        toast.error(t('upload.unsupportedType', { filename: detail.file.name }))
      }
    },
  })

  const loadHistory = useCallback(async () => {
    setLoadingHistory(true)
    try {
      const res = await importsAPI.listSpaceImportJobs(spaceId, 1, 10)
      setHistory(res.items)
    } catch {
      // Ignore transient list errors
    } finally {
      setLoadingHistory(false)
    }
  }, [spaceId])

  useEffect(() => {
    if (!open) return
    void loadHistory()
  }, [open, loadHistory])

  // Poll active non-terminal import job
  useEffect(() => {
    if (!open || !activeJob || TERMINAL_STATUSES.has(activeJob.status)) return
    const timer = window.setInterval(() => {
      void importsAPI
        .getSpaceImportJob(spaceId, activeJob.importId)
        .then((fresh) => {
          setActiveJob(fresh)
          if (TERMINAL_STATUSES.has(fresh.status)) {
            void loadHistory()
            if (fresh.status === 'succeeded' && completedNotifiedRef.current !== fresh.importId) {
              completedNotifiedRef.current = fresh.importId
              toast.success(t('imports.succeededToast'))
              onCompleted?.()
            }
          }
        })
        .catch(() => {})
    }, 1500)
    return () => window.clearInterval(timer)
  }, [open, activeJob, spaceId, loadHistory, onCompleted, t])

  const handleStart = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!file) return
    setUploading(true)
    setUploadPct(0)
    try {
      const job = await importsAPI.uploadImportArchiveAndStart({
        spaceId,
        parentId,
        file,
        format,
        conflictPolicy,
        onUploadProgress: setUploadPct,
      })
      setActiveJob(job)
      setFile(null)
      if (fileInputRef.current) fileInputRef.current.value = ''
      toast.success(t('imports.queuedToast'))
      void loadHistory()
      if (job.status === 'succeeded') {
        completedNotifiedRef.current = job.importId
        onCompleted?.()
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setUploading(false)
    }
  }

  const handleCancel = async (importId: string) => {
    setCanceling(true)
    try {
      const updated = await importsAPI.cancelSpaceImportJob(spaceId, importId)
      if (activeJob?.importId === importId) {
        setActiveJob(updated)
      }
      toast.success(t('imports.canceledToast'))
      void loadHistory()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCanceling(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[85vh] overflow-y-auto sm:max-w-xl"
        data-testid="import-wizard-dialog"
      >
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <FileArchive className="size-4 text-primary" />
            <span>{t('imports.title')}</span>
          </DialogTitle>
          <DialogDescription>{t('imports.desc')}</DialogDescription>
        </DialogHeader>

        <form onSubmit={(e) => void handleStart(e)} className="space-y-4">
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="import-format-select" className="text-xs">
                {t('imports.sourceFormat')}
              </Label>
              <select
                id="import-format-select"
                value={format}
                onChange={(e) => setFormat(e.target.value as ImportSourceFormat)}
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                data-testid="import-format-select"
              >
                <option value="markdown_zip">{t('imports.formatMarkdownZip')}</option>
                <option value="notion">{t('imports.formatNotion')}</option>
                <option value="confluence">{t('imports.formatConfluence')}</option>
              </select>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="import-conflict-select" className="text-xs">
                {t('imports.conflictPolicy')}
              </Label>
              <select
                id="import-conflict-select"
                value={conflictPolicy}
                onChange={(e) => setConflictPolicy(e.target.value as ImportConflictPolicy)}
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                data-testid="import-conflict-select"
              >
                <option value="rename">{t('imports.conflictRename')}</option>
                <option value="skip">{t('imports.conflictSkip')}</option>
                <option value="overwrite">{t('imports.conflictOverwrite')}</option>
              </select>
            </div>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="import-archive-file" className="text-xs">
              {t('imports.archiveLabel')}
            </Label>
            <div
              className={`rounded-lg border-2 border-dashed p-3 transition-colors ${
                archiveDragActive
                  ? 'border-primary bg-primary/10'
                  : 'border-input bg-muted/20 hover:border-primary/50'
              }`}
              data-testid="import-archive-dropzone"
              {...archiveDropHandlers}
            >
              <input
                ref={fileInputRef}
                id="import-archive-file"
                type="file"
                accept=".zip,application/zip"
                onChange={(e) => setFile(e.target.files?.[0] ?? null)}
                className="block w-full rounded-md bg-transparent text-xs file:mr-3 file:rounded file:border-0 file:bg-primary/10 file:px-2.5 file:py-1 file:text-xs file:font-medium file:text-primary"
                data-testid="import-file-input"
              />
              <p className="mt-1.5 text-[11px] text-muted-foreground">
                {file ? file.name : t('upload.dropZipHint')}
              </p>
            </div>
          </div>

          {uploading && (
            <div className="space-y-1">
              <div className="flex justify-between text-xs text-muted-foreground">
                <span>{t('imports.uploadingArchive')}</span>
                <span>{uploadPct}%</span>
              </div>
              <Progress value={uploadPct} />
            </div>
          )}

          <div className="flex justify-end">
            <Button
              type="submit"
              disabled={uploading || !file}
              data-testid="import-start-btn"
            >
              {uploading ? (
                <Loader2 className="mr-1.5 size-4 animate-spin" />
              ) : (
                <Upload className="mr-1.5 size-4" />
              )}
              {t('imports.startBtn')}
            </Button>
          </div>
        </form>

        {/* Active Job Progress & Report */}
        {activeJob && (
          <div
            className="space-y-2.5 rounded-lg border bg-muted/20 p-3 text-xs"
            data-testid="import-active-job"
          >
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 font-medium">
                {activeJob.status === 'succeeded' ? (
                  <CheckCircle2 className="size-4 text-emerald-600" />
                ) : activeJob.status === 'failed' || activeJob.status === 'canceled' ? (
                  <XCircle className="size-4 text-destructive" />
                ) : (
                  <Loader2 className="size-4 animate-spin text-primary" />
                )}
                <span className="truncate">{activeJob.sourceFilename}</span>
              </div>
              <div className="flex items-center gap-2">
                <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] uppercase">
                  {activeJob.status}
                </span>
                {!TERMINAL_STATUSES.has(activeJob.status) && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-6 px-2 text-[11px]"
                    disabled={canceling}
                    onClick={() => void handleCancel(activeJob.importId)}
                    data-testid="import-cancel-btn"
                  >
                    {t('common.cancel')}
                  </Button>
                )}
              </div>
            </div>

            <Progress value={activeJob.progressPct ?? 0} />

            {activeJob.report && (
              <div className="grid grid-cols-2 gap-2 pt-1 sm:grid-cols-4">
                <div>
                  <span className="text-muted-foreground">{t('imports.createdFolders')}: </span>
                  <span className="font-mono font-semibold">
                    {activeJob.report.createdFolders ?? 0}
                  </span>
                </div>
                <div>
                  <span className="text-muted-foreground">{t('imports.createdDocs')}: </span>
                  <span className="font-mono font-semibold">
                    {activeJob.report.createdDocs ?? 0}
                  </span>
                </div>
                <div>
                  <span className="text-muted-foreground">{t('imports.rewrittenLinks')}: </span>
                  <span className="font-mono font-semibold">
                    {activeJob.report.rewrittenLinks ?? 0}
                  </span>
                </div>
                <div>
                  <span className="text-muted-foreground">{t('imports.skippedFiles')}: </span>
                  <span className="font-mono font-semibold">
                    {activeJob.report.skippedFiles ?? 0}
                  </span>
                </div>
              </div>
            )}

            {activeJob.lastError && (
              <p className="text-destructive">{activeJob.lastError}</p>
            )}
          </div>
        )}

        {/* Recent Imports History */}
        <div className="space-y-2 border-t pt-3">
          <div className="flex items-center justify-between">
            <h4 className="text-xs font-semibold">{t('imports.recentJobs')}</h4>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 px-2 text-xs"
              disabled={loadingHistory}
              onClick={() => void loadHistory()}
            >
              <RefreshCw className={`mr-1 size-3 ${loadingHistory ? 'animate-spin' : ''}`} />
              {t('common.refresh')}
            </Button>
          </div>
          {history.length === 0 ? (
            <p className="py-3 text-center text-xs text-muted-foreground">
              {t('imports.noJobs')}
            </p>
          ) : (
            <div className="max-h-40 space-y-1.5 overflow-y-auto">
              {history.map((job) => (
                <div
                  key={job.importId}
                  className="flex items-center justify-between gap-2 rounded border px-2.5 py-1.5 text-xs"
                  data-testid={`import-history-${job.importId}`}
                >
                  <div className="min-w-0">
                    <div className="truncate font-medium">{job.sourceFilename}</div>
                    <div className="font-mono text-[10px] text-muted-foreground">
                      {job.format} · {job.progressPct}%
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] uppercase">
                      {job.status}
                    </span>
                    {!TERMINAL_STATUSES.has(job.status) && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-6 px-1.5 text-[11px] text-destructive"
                        onClick={() => void handleCancel(job.importId)}
                      >
                        {t('common.cancel')}
                      </Button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
