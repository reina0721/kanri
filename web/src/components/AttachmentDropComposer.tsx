import { Button } from '@kanri/design-system/office'
import { Progress } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import { uploadBlobWithDedup } from '@/lib/api/storage'
import { formatBytes } from '@/lib/config'
import { DIALOG_IMAGE_PREVIEW } from '@/lib/registries'
import { isFileTypeAllowed, useFileDropPaste } from '@/lib/upload/fileDropPaste'
import { sanitizeFilename, validateWindowsFilename } from '@/lib/windowsFilename'
import { cn } from '@/lib/utils'
import { useDialogsStore } from '@/stores/dialogs'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { FileText, Loader2, Paperclip, Upload, X } from 'lucide-react'
import pLimit from 'p-limit'
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export interface UploadedAttachmentItem {
  blobHash: string
  filename: string
  mimeType: string
  sizeBytes: number
  previewUrl?: string
}

interface PendingUploadItem {
  id: string
  filename: string
  sizeBytes: number
  progress: number
  previewUrl?: string
}

export interface AttachmentDropComposerRef {
  addFiles: (files: File[]) => void
  openFilePicker: () => void
  isUploading: () => boolean
}

interface AttachmentDropComposerProps {
  value: UploadedAttachmentItem[]
  onChange: (next: UploadedAttachmentItem[]) => void
  maxFiles: number
  maxFileSizeMb: number
  allowedMimeTypes: string[]
  disabled?: boolean
  compact?: boolean
  onUploadingChange?: (uploading: boolean) => void
  className?: string
  'data-testid'?: string
}

export const AttachmentDropComposer = forwardRef<
  AttachmentDropComposerRef,
  AttachmentDropComposerProps
>(function AttachmentDropComposer(
  {
    value,
    onChange,
    maxFiles,
    maxFileSizeMb,
    allowedMimeTypes,
    disabled = false,
    compact = false,
    onUploadingChange,
    className,
    'data-testid': testId,
  },
  ref,
) {
  const { t } = useTranslation('kanri')
  const portal = useSiteConfigStore((s) => s.config.portal)
  const openDialog = useDialogsStore((s) => s.openDialog)

  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const controllersRef = useRef<Map<string, AbortController>>(new Map())
  const objectUrlsRef = useRef<Set<string>>(new Set())
  const valueRef = useRef(value)
  valueRef.current = value

  const [pending, setPending] = useState<PendingUploadItem[]>([])
  const pendingCountRef = useRef(0)

  useEffect(() => {
    pendingCountRef.current = pending.length
    onUploadingChange?.(pending.length > 0)
  }, [pending.length, onUploadingChange])

  useEffect(() => {
    const controllers = controllersRef.current
    const urls = objectUrlsRef.current
    return () => {
      for (const ctrl of controllers.values()) {
        ctrl.abort()
      }
      controllers.clear()
      for (const u of urls) {
        URL.revokeObjectURL(u)
      }
      urls.clear()
    }
  }, [])

  const maxBytes = maxFileSizeMb * 1024 * 1024

  const addFiles = useCallback(
    (incoming: File[]) => {
      if (disabled || maxFiles <= 0 || incoming.length === 0) return
      const existingCount = valueRef.current.length + pendingCountRef.current
      const remaining = maxFiles - existingCount
      if (remaining <= 0) {
        toast.error(t('upload.maxAttachmentsReached', { max: maxFiles }))
        return
      }
      const sliced = incoming.slice(0, remaining)
      if (incoming.length > remaining) {
        toast.warning(t('upload.batchTruncated', { max: maxFiles }))
      }

      const valid: File[] = []
      for (const rawFile of sliced) {
        const f =
          validateWindowsFilename(rawFile.name) !== null
            ? new File([rawFile], sanitizeFilename(rawFile.name), {
                type: rawFile.type,
                lastModified: rawFile.lastModified,
              })
            : rawFile
        if (allowedMimeTypes.length > 0 && !isFileTypeAllowed(f, allowedMimeTypes)) {
          toast.error(t('upload.unsupportedType', { filename: f.name }))
          continue
        }
        if (maxBytes > 0 && f.size > maxBytes) {
          toast.error(
            t('upload.fileTooLarge', {
              filename: f.name,
              maxSize: formatBytes(maxBytes),
            }),
          )
          continue
        }
        valid.push(f)
      }
      if (valid.length === 0) return

      const limit = pLimit(Math.max(1, portal.uploadConcurrency || 3))
      for (const file of valid) {
        const id = `att_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
        const ctrl = new AbortController()
        controllersRef.current.set(id, ctrl)
        let previewUrl: string | undefined
        if (file.type.startsWith('image/')) {
          previewUrl = URL.createObjectURL(file)
          objectUrlsRef.current.add(previewUrl)
        }
        setPending((prev) => [
          ...prev,
          {
            id,
            filename: file.name,
            sizeBytes: file.size,
            progress: 0,
            previewUrl,
          },
        ])

        void limit(async () => {
          try {
            const blob = await uploadBlobWithDedup(file, {
              multipartThresholdBytes: (portal.uploadMultipartThresholdMb || 16) * 1024 * 1024,
              partSizeBytes: (portal.uploadChunkSizeMb || 8) * 1024 * 1024,
              concurrency: portal.uploadConcurrency || 3,
              signal: ctrl.signal,
              abortOnCancel: true,
              onProgress: (pct) => {
                setPending((prev) =>
                  prev.map((p) => (p.id === id ? { ...p, progress: pct } : p)),
                )
              },
            })
            if (ctrl.signal.aborted) return
            const current = valueRef.current
            if (current.some((item) => item.blobHash === blob.sha256)) {
              if (previewUrl) {
                URL.revokeObjectURL(previewUrl)
                objectUrlsRef.current.delete(previewUrl)
              }
              return
            }
            const nextItem: UploadedAttachmentItem = {
              blobHash: blob.sha256,
              filename: file.name,
              mimeType: blob.mimeType || file.type || 'application/octet-stream',
              sizeBytes: blob.sizeBytes || file.size,
              previewUrl,
            }
            const nextList = [...current, nextItem]
            valueRef.current = nextList
            onChange(nextList)
          } catch (err) {
            if (previewUrl) {
              URL.revokeObjectURL(previewUrl)
              objectUrlsRef.current.delete(previewUrl)
            }
            if ((err as { name?: string })?.name === 'AbortError') return
            toast.error(
              mapApiError(err, t('upload.uploadFailed', { filename: file.name })).message,
            )
          } finally {
            controllersRef.current.delete(id)
            setPending((prev) => prev.filter((p) => p.id !== id))
          }
        })
      }
    },
    [
      disabled,
      maxFiles,
      allowedMimeTypes,
      maxBytes,
      portal.uploadConcurrency,
      portal.uploadMultipartThresholdMb,
      portal.uploadChunkSizeMb,
      onChange,
      t,
    ],
  )

  const cancelPending = (id: string) => {
    const ctrl = controllersRef.current.get(id)
    ctrl?.abort()
    controllersRef.current.delete(id)
    setPending((prev) => {
      const target = prev.find((p) => p.id === id)
      if (target?.previewUrl) {
        URL.revokeObjectURL(target.previewUrl)
        objectUrlsRef.current.delete(target.previewUrl)
      }
      return prev.filter((p) => p.id !== id)
    })
  }

  const removeUploaded = (blobHash: string) => {
    const target = value.find((it) => it.blobHash === blobHash)
    if (target?.previewUrl) {
      URL.revokeObjectURL(target.previewUrl)
      objectUrlsRef.current.delete(target.previewUrl)
    }
    onChange(value.filter((it) => it.blobHash !== blobHash))
  }

  // Reconcile tracked blob URLs whenever value or pending changes (e.g. parent resets list on submit)
  useEffect(() => {
    const active = new Set<string>()
    for (const item of value) {
      if (item.previewUrl) active.add(item.previewUrl)
    }
    for (const item of pending) {
      if (item.previewUrl) active.add(item.previewUrl)
    }
    for (const url of Array.from(objectUrlsRef.current)) {
      if (!active.has(url)) {
        URL.revokeObjectURL(url)
        objectUrlsRef.current.delete(url)
      }
    }
  }, [value, pending])

  useImperativeHandle(
    ref,
    () => ({
      addFiles,
      openFilePicker: () => fileInputRef.current?.click(),
      isUploading: () => pendingCountRef.current > 0,
    }),
    [addFiles],
  )

  const { dragActive, dropHandlers, pasteHandler } = useFileDropPaste({
    disabled: disabled || maxFiles <= 0,
    allowDrop: true,
    allowPaste: true,
    onFiles: (files) => addFiles(files),
  })

  if (maxFiles <= 0) return null

  const atLimit = value.length + pending.length >= maxFiles

  return (
    <div
      className={cn(
        'rounded-lg border border-dashed transition-colors',
        dragActive
          ? 'border-primary bg-primary/5 ring-2 ring-primary/20'
          : 'border-border/80 bg-muted/20',
        compact ? 'p-2' : 'p-3',
        className,
      )}
      data-testid={testId ?? 'attachment-drop-composer'}
      {...dropHandlers}
      onPaste={pasteHandler}
    >
      <input
        ref={fileInputRef}
        type="file"
        multiple={maxFiles > 1}
        accept={allowedMimeTypes.join(',')}
        className="hidden"
        disabled={disabled || atLimit}
        onChange={(e) => {
          const files = e.target.files ? Array.from(e.target.files) : []
          if (files.length > 0) addFiles(files)
          e.target.value = ''
        }}
        data-testid={testId ? `${testId}-input` : 'attachment-drop-input'}
      />

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
          {dragActive ? (
            <>
              <Upload className="size-3.5 shrink-0 text-primary" />
              <span className="font-medium text-primary">{t('upload.dropHere')}</span>
            </>
          ) : (
            <>
              <Paperclip className="size-3.5 shrink-0" />
              <span className="truncate">
                {compact
                  ? t('upload.dropOrPasteCompact', { max: maxFiles, maxMb: maxFileSizeMb })
                  : t('upload.dropOrPasteHint', { max: maxFiles, maxMb: maxFileSizeMb })}
              </span>
            </>
          )}
        </div>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="h-6 shrink-0 gap-1 px-2 text-xs"
          disabled={disabled || atLimit}
          onClick={() => fileInputRef.current?.click()}
          data-testid={testId ? `${testId}-pick` : 'attachment-pick-btn'}
        >
          <Paperclip className="size-3" />
          <span>{t('upload.attachFileBtn')}</span>
        </Button>
      </div>

      {(value.length > 0 || pending.length > 0) && (
        <div className="mt-2 flex flex-wrap gap-2">
          {value.map((att) => {
            const isImg = att.mimeType.startsWith('image/') && att.previewUrl
            return (
              <div
                key={att.blobHash}
                className="group relative flex max-w-[200px] items-center gap-2 rounded-md border bg-background px-2 py-1.5 text-xs shadow-xs"
              >
                {isImg ? (
                  <button
                    type="button"
                    className="h-8 w-8 shrink-0 overflow-hidden rounded border bg-muted"
                    onClick={() =>
                      openDialog(DIALOG_IMAGE_PREVIEW, {
                        src: att.previewUrl!,
                        alt: att.filename,
                      })
                    }
                    title={att.filename}
                  >
                    <img
                      src={att.previewUrl}
                      alt={att.filename}
                      className="h-full w-full object-cover"
                    />
                  </button>
                ) : (
                  <FileText className="size-4 shrink-0 text-muted-foreground" />
                )}
                <div className="min-w-0 flex-1">
                  <p className="truncate font-medium" title={att.filename}>
                    {att.filename}
                  </p>
                  <p className="text-[10px] text-muted-foreground">
                    {formatBytes(att.sizeBytes)}
                  </p>
                </div>
                {!disabled && (
                  <button
                    type="button"
                    onClick={() => removeUploaded(att.blobHash)}
                    className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-destructive"
                    aria-label={t('common.remove')}
                  >
                    <X className="size-3.5" />
                  </button>
                )}
              </div>
            )
          })}

          {pending.map((item) => (
            <div
              key={item.id}
              className="flex w-[200px] items-center gap-2 rounded-md border border-primary/30 bg-background px-2 py-1.5 text-xs"
            >
              <Loader2 className="size-3.5 shrink-0 animate-spin text-primary" />
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex items-center justify-between gap-1">
                  <span className="truncate font-medium">{item.filename}</span>
                  <span className="shrink-0 tabular-nums text-[10px] text-muted-foreground">
                    {item.progress}%
                  </span>
                </div>
                <Progress value={item.progress} className="h-1" />
              </div>
              <button
                type="button"
                onClick={() => cancelPending(item.id)}
                className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-destructive"
                aria-label={t('common.cancel')}
              >
                <X className="size-3.5" />
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  )
})
