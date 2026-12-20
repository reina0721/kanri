import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Copy,
  Download,
  Eye,
  FileText,
  Image as ImageIcon,
  Loader2,
  Lock,
  Paperclip,
  Send,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import pLimit from 'p-limit'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { uploadConsoleBlob } from '@/lib/blob-upload'
import { extractClipboardFiles, useFileDropPaste } from '@/lib/file-drop-paste'
import { cn } from '@/lib/utils'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

interface UploadedReplyAttachment {
  blobHash: string
  filename: string
  mimeType: string
  sizeBytes: number
  previewUrl?: string
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${idx === 0 || val >= 100 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

function AttachmentThumb({
  feedbackId,
  att,
  onOpenPreview,
  onDownload,
}: {
  feedbackId: string
  att: adminAPI.FeedbackAttachment
  onOpenPreview: (url: string, name: string) => void
  onDownload: (att: adminAPI.FeedbackAttachment) => void
}) {
  const { t } = useTranslation()
  const isImage = att.mimeType.startsWith('image/')
  const previewQ = useQuery({
    queryKey: ['admin-feedback-preview', feedbackId, att.blobHash],
    queryFn: () => adminAPI.createAdminFeedbackAttachmentPreviewSession(feedbackId, att.blobHash),
    enabled: isImage,
    staleTime: 60_000,
    retry: false,
  })
  const previewUrl = previewQ.data?.url ?? null
  const loading = isImage && previewQ.isPending

  if (isImage) {
    return (
      <div className='flex flex-col items-start gap-1'>
        <button
          type='button'
          disabled={!previewUrl}
          onClick={() => previewUrl && onOpenPreview(previewUrl, att.filename)}
          className='group relative flex h-16 w-24 items-center justify-center overflow-hidden rounded-md border bg-muted/40 hover:border-primary'
          title={att.filename}
        >
          {loading ? (
            <Loader2 className='size-4 animate-spin text-muted-foreground' />
          ) : previewUrl ? (
            <>
              <img
                src={previewUrl}
                alt={att.filename}
                className='h-full w-full object-cover'
              />
              <span className='pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 text-white opacity-0 transition-all group-hover:bg-black/35 group-hover:opacity-100'>
                <Eye className='size-4' />
              </span>
            </>
          ) : (
            <ImageIcon className='size-4 text-muted-foreground' />
          )}
        </button>
        <button
          type='button'
          onClick={() => onDownload(att)}
          className='max-w-24 truncate text-[10px] text-muted-foreground hover:text-primary hover:underline'
        >
          {att.filename}
        </button>
      </div>
    )
  }

  return (
    <div className='inline-flex items-center gap-1.5 rounded-md border bg-muted/30 px-2 py-1 text-xs'>
      <FileText className='size-3.5 shrink-0 text-muted-foreground' />
      <span className='max-w-[160px] truncate font-medium' title={att.filename}>
        {att.filename}
      </span>
      <span className='text-[10px] text-muted-foreground'>{formatBytes(att.sizeBytes)}</span>
      <Button
        type='button'
        size='icon'
        variant='ghost'
        className='h-5 w-5'
        onClick={() => onDownload(att)}
        aria-label={t('feedback.downloadAttachment')}
      >
        <Download className='size-3' />
      </Button>
    </div>
  )
}

interface FeedbackDetailSheetProps {
  feedbackId: string | null
  canWrite: boolean
  onClose: () => void
  onChanged: () => void
}

export function FeedbackDetailSheet({
  feedbackId,
  canWrite,
  onClose,
  onChanged,
}: FeedbackDetailSheetProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const objectUrlsRef = useRef<Set<string>>(new Set())

  const [replyBody, setReplyBody] = useState('')
  const [isInternal, setIsInternal] = useState(false)
  const [replyAttachments, setReplyAttachments] = useState<UploadedReplyAttachment[]>([])
  const [uploadingCount, setUploadingCount] = useState(0)
  const [tagsDraft, setTagsDraft] = useState<string | null>(null)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [lightbox, setLightbox] = useState<{ url: string; name: string } | null>(null)
  const [contextExpanded, setContextExpanded] = useState(false)

  const detailQ = useQuery({
    queryKey: ['admin-feedback-detail', feedbackId],
    queryFn: () => adminAPI.getAdminFeedback(feedbackId!),
    enabled: Boolean(feedbackId),
  })

  const detail = detailQ.data
  const item = detail?.item
  const displayedTags = tagsDraft ?? (item?.tags ?? []).join(', ')

  useEffect(() => {
    const urls = objectUrlsRef.current
    return () => {
      for (const u of urls) URL.revokeObjectURL(u)
      urls.clear()
    }
  }, [])

  const updateMut = useMutation({
    mutationFn: (payload: Parameters<typeof adminAPI.updateAdminFeedback>[1]) =>
      adminAPI.updateAdminFeedback(feedbackId!, payload),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['admin-feedback-detail', feedbackId] })
      onChanged()
      toast.success(t('feedback.updatedToast'))
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const replyMut = useMutation({
    mutationFn: () =>
      adminAPI.replyAdminFeedback(feedbackId!, {
        body: replyBody.trim(),
        isInternal,
        attachments:
          replyAttachments.length > 0
            ? replyAttachments.map((a) => ({ blobHash: a.blobHash, filename: a.filename }))
            : undefined,
      }),
    onSuccess: () => {
      setReplyBody('')
      for (const a of replyAttachments) {
        if (a.previewUrl) {
          URL.revokeObjectURL(a.previewUrl)
          objectUrlsRef.current.delete(a.previewUrl)
        }
      }
      setReplyAttachments([])
      void qc.invalidateQueries({ queryKey: ['admin-feedback-detail', feedbackId] })
      onChanged()
      toast.success(
        isInternal ? t('feedback.internalNoteSavedToast') : t('feedback.replySentToast'),
      )
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteMut = useMutation({
    mutationFn: () => adminAPI.deleteAdminFeedback(feedbackId!),
    onSuccess: () => {
      setDeleteOpen(false)
      onChanged()
      onClose()
      toast.success(t('feedback.deletedToast'))
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleUploadFiles = (files: File[]) => {
    if (!canWrite || files.length === 0) return
    const limit = pLimit(3)
    const remaining = Math.max(0, 5 - replyAttachments.length)
    const batch = files.slice(0, remaining)
    if (batch.length === 0) {
      toast.error(t('feedback.maxAttachmentsReached'))
      return
    }
    setUploadingCount((c) => c + batch.length)
    for (const file of batch) {
      void limit(async () => {
        try {
          const blob = await uploadConsoleBlob(file)
          let previewUrl: string | undefined
          if (file.type.startsWith('image/')) {
            previewUrl = URL.createObjectURL(file)
            objectUrlsRef.current.add(previewUrl)
          }
          setReplyAttachments((prev) => {
            if (prev.some((x) => x.blobHash === blob.sha256)) return prev
            return [
              ...prev,
              {
                blobHash: blob.sha256,
                filename: file.name,
                mimeType: blob.mimeType || file.type || 'application/octet-stream',
                sizeBytes: blob.sizeBytes || file.size,
                previewUrl,
              },
            ]
          })
        } catch (err) {
          toast.error(parseAdminError(err).message)
        } finally {
          setUploadingCount((c) => Math.max(0, c - 1))
        }
      })
    }
  }

  const { dragActive, dropHandlers, pasteHandler } = useFileDropPaste({
    disabled: !canWrite || replyMut.isPending,
    maxFiles: 5,
    onFiles: handleUploadFiles,
  })

  const handleDownloadAttachment = async (att: adminAPI.FeedbackAttachment) => {
    if (!feedbackId) return
    try {
      const grant = await adminAPI.createAdminFeedbackAttachmentDownloadSession(
        feedbackId,
        att.blobHash,
      )
      const a = document.createElement('a')
      a.href = grant.url
      a.download = att.filename
      a.rel = 'noopener noreferrer'
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleSaveTags = () => {
    const tags = displayedTags
      .split(/[,，]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    setTagsDraft(null)
    updateMut.mutate({ tags })
  }

  const handleCopyContext = async () => {
    if (!item?.clientContext) return
    const ok = await copyTextToClipboard(JSON.stringify(item.clientContext, null, 2))
    if (ok) toast.success(t('common.copied'))
    else toast.error(t('common.error'))
  }

  const reporterLabel =
    item?.reporter?.nickname?.trim() ||
    item?.reporter?.username?.trim() ||
    item?.reporterAccountId ||
    '—'

  return (
    <>
      <Sheet open={Boolean(feedbackId)} onOpenChange={(open) => !open && onClose()}>
        <SheetContent
          className='flex w-full flex-col gap-0 p-0 sm:max-w-2xl'
          data-testid='feedback-detail-sheet'
        >
          <SheetHeader className='border-b px-5 py-4 pr-12 text-left'>
            <div className='flex items-center gap-2'>
              <span className='font-mono text-xs font-semibold text-primary'>
                {item?.ticketCode || '—'}
              </span>
              {item && (
                <Badge variant='secondary' className='text-[11px]'>
                  {t(`feedback.categories.${item.category}`, { defaultValue: item.category })}
                </Badge>
              )}
            </div>
            <SheetTitle className='line-clamp-2 text-base'>
              {item?.title || t('common.loading')}
            </SheetTitle>
            <SheetDescription className='text-xs'>
              {t('feedback.reportedBy', { reporter: reporterLabel })}
              {item?.createdAt ? ` · ${new Date(item.createdAt).toLocaleString()}` : ''}
            </SheetDescription>
          </SheetHeader>

          <div className='min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4'>
            {detailQ.isPending || !item ? (
              <div className='flex justify-center py-12'>
                <Loader2 className='size-5 animate-spin text-muted-foreground' />
              </div>
            ) : (
              <>
                {/* Triage Metadata Controls */}
                <div className='grid gap-3 rounded-lg border bg-muted/20 p-3 sm:grid-cols-3'>
                  <div className='space-y-1'>
                    <Label className='text-[11px] text-muted-foreground'>
                      {t('feedback.colStatus')}
                    </Label>
                    <select
                      value={item.status}
                      disabled={!canWrite || updateMut.isPending}
                      onChange={(e) => updateMut.mutate({ status: e.target.value })}
                      className='flex h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                      data-testid='feedback-detail-status'
                    >
                      {(
                        ['open', 'triaging', 'in_progress', 'resolved', 'closed', 'wont_fix'] as const
                      ).map((st) => (
                        <option key={st} value={st}>
                          {t(`feedback.statuses.${st}`)}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-[11px] text-muted-foreground'>
                      {t('feedback.colPriority')}
                    </Label>
                    <select
                      value={item.priority}
                      disabled={!canWrite || updateMut.isPending}
                      onChange={(e) => updateMut.mutate({ priority: e.target.value })}
                      className='flex h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                      data-testid='feedback-detail-priority'
                    >
                      {(['low', 'medium', 'high', 'urgent'] as const).map((pr) => (
                        <option key={pr} value={pr}>
                          {t(`feedback.priorities.${pr}`)}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-[11px] text-muted-foreground'>
                      {t('feedback.tagsLabel')}
                    </Label>
                    <div className='flex gap-1'>
                      <Input
                        value={displayedTags}
                        disabled={!canWrite || updateMut.isPending}
                        onChange={(e) => setTagsDraft(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.nativeEvent.isComposing || e.keyCode === 229) return
                          if (e.key === 'Enter') {
                            e.preventDefault()
                            handleSaveTags()
                          }
                        }}
                        placeholder='ui, safari'
                        className='h-8 text-xs'
                      />
                      {canWrite && (
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          className='h-8 px-2 text-xs'
                          disabled={updateMut.isPending}
                          onClick={handleSaveTags}
                        >
                          {t('common.save')}
                        </Button>
                      )}
                    </div>
                  </div>
                </div>

                {/* Description & Attachments */}
                <div className='space-y-2.5 rounded-lg border bg-card p-3.5'>
                  <p className='whitespace-pre-wrap break-words text-sm leading-relaxed'>
                    {item.description}
                  </p>
                  {item.attachments && item.attachments.length > 0 && (
                    <div className='flex flex-wrap gap-2 border-t pt-2.5'>
                      {item.attachments.map((att) => (
                        <AttachmentThumb
                          key={att.blobHash}
                          feedbackId={item.feedbackId}
                          att={att}
                          onOpenPreview={(url, name) => setLightbox({ url, name })}
                          onDownload={(a) => void handleDownloadAttachment(a)}
                        />
                      ))}
                    </div>
                  )}
                </div>

                {/* Collapsible Diagnostic Context */}
                {item.clientContext && (
                  <div className='rounded-lg border bg-muted/20 p-3 text-xs'>
                    <div className='flex items-center justify-between gap-2'>
                      <button
                        type='button'
                        onClick={() => setContextExpanded((v) => !v)}
                        className='font-medium text-foreground hover:text-primary'
                      >
                        {t('feedback.diagnosticContext')} ({contextExpanded ? '−' : '+'})
                      </button>
                      <Button
                        type='button'
                        size='sm'
                        variant='ghost'
                        className='h-6 gap-1 px-2 text-[11px]'
                        onClick={handleCopyContext}
                      >
                        <Copy className='size-3' />
                        <span>{t('feedback.copyContext')}</span>
                      </Button>
                    </div>
                    {contextExpanded && (
                      <pre className='mt-2 overflow-x-auto rounded bg-background p-2 font-mono text-[11px] text-muted-foreground'>
                        {JSON.stringify(item.clientContext, null, 2)}
                      </pre>
                    )}
                  </div>
                )}

                {/* Conversation & Internal Notes */}
                <div className='space-y-2.5'>
                  <h4 className='text-xs font-semibold uppercase tracking-wide text-muted-foreground'>
                    {t('feedback.timelineHeading', { count: detail?.replies.length ?? 0 })}
                  </h4>
                  {(detail?.replies ?? []).length === 0 ? (
                    <p className='rounded-lg border border-dashed py-6 text-center text-xs text-muted-foreground'>
                      {t('feedback.noRepliesYet')}
                    </p>
                  ) : (
                    detail!.replies.map((reply) => {
                      const authorLabel =
                        reply.author?.nickname?.trim() ||
                        reply.author?.username?.trim() ||
                        reply.authorAccountId.slice(0, 8)
                      return (
                        <div
                          key={reply.replyId}
                          data-testid={`admin-feedback-reply-${reply.replyId}`}
                          className={cn(
                            'rounded-lg border p-3 text-sm',
                            reply.isInternal
                              ? 'border-amber-500/40 bg-amber-500/10'
                              : reply.authorRole === 'admin'
                                ? 'border-primary/30 bg-primary/5'
                                : 'bg-card',
                          )}
                        >
                          <div className='flex items-center justify-between gap-2 text-xs'>
                            <div className='flex items-center gap-1.5 font-medium'>
                              <span>{authorLabel}</span>
                              {reply.isInternal ? (
                                <Badge
                                  variant='outline'
                                  className='gap-1 border-amber-500/50 text-[10px] text-amber-800 dark:text-amber-300'
                                >
                                  <Lock className='size-2.5' />
                                  {t('feedback.internalNoteBadge')}
                                </Badge>
                              ) : reply.authorRole === 'admin' ? (
                                <Badge variant='secondary' className='text-[10px]'>
                                  {t('feedback.adminReplyBadge')}
                                </Badge>
                              ) : null}
                            </div>
                            <span className='text-[11px] text-muted-foreground'>
                              {new Date(reply.createdAt).toLocaleString()}
                            </span>
                          </div>
                          {reply.body && (
                            <p className='mt-1.5 whitespace-pre-wrap break-words leading-relaxed'>
                              {reply.body}
                            </p>
                          )}
                          {reply.attachments && reply.attachments.length > 0 && (
                            <div className='mt-2 flex flex-wrap gap-2'>
                              {reply.attachments.map((att) => (
                                <AttachmentThumb
                                  key={att.blobHash}
                                  feedbackId={item.feedbackId}
                                  att={att}
                                  onOpenPreview={(url, name) => setLightbox({ url, name })}
                                  onDownload={(a) => void handleDownloadAttachment(a)}
                                />
                              ))}
                            </div>
                          )}
                        </div>
                      )
                    })
                  )}
                </div>
              </>
            )}
          </div>

          {/* Reply / Internal Note Composer */}
          {item && canWrite && (
            <div
              className={cn(
                'space-y-2.5 border-t bg-background px-5 py-3.5 transition-colors',
                dragActive && 'bg-primary/5 ring-2 ring-inset ring-primary',
              )}
              {...dropHandlers}
              onPaste={pasteHandler}
            >
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <label className='flex cursor-pointer items-center gap-2 text-xs font-medium'>
                  <Switch
                    checked={isInternal}
                    onCheckedChange={setIsInternal}
                    data-testid='feedback-internal-note-switch'
                  />
                  <Lock className='size-3.5 text-amber-600' />
                  <span>{t('feedback.internalNoteToggle')}</span>
                </label>

                <div className='flex items-center gap-1.5'>
                  <input
                    ref={fileInputRef}
                    type='file'
                    multiple
                    className='hidden'
                    onChange={(e) => {
                      const files = e.target.files ? Array.from(e.target.files) : []
                      handleUploadFiles(files)
                      e.target.value = ''
                    }}
                  />
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    className='h-7 gap-1 text-xs'
                    onClick={() => fileInputRef.current?.click()}
                  >
                    <Paperclip className='size-3' />
                    <span>{t('feedback.attachBtn')}</span>
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant='ghost'
                    className='h-7 gap-1 text-xs text-destructive hover:text-destructive'
                    onClick={() => setDeleteOpen(true)}
                    data-testid='feedback-delete-btn'
                  >
                    <Trash2 className='size-3.5' />
                    <span>{t('common.delete')}</span>
                  </Button>
                </div>
              </div>

              <Textarea
                value={replyBody}
                onChange={(e) => setReplyBody(e.target.value)}
                rows={3}
                placeholder={
                  isInternal
                    ? t('feedback.internalNotePlaceholder')
                    : t('feedback.publicReplyPlaceholder')
                }
                disabled={replyMut.isPending}
                onPaste={(e) => {
                  const files = extractClipboardFiles(e.clipboardData)
                  if (files.length === 0) return
                  e.preventDefault()
                  handleUploadFiles(files)
                }}
                data-testid='feedback-admin-reply-input'
              />

              {dragActive && (
                <div className='flex items-center gap-1.5 text-xs font-medium text-primary'>
                  <Upload className='size-3.5' />
                  <span>{t('feedback.dropAttachmentsHint')}</span>
                </div>
              )}

              {(replyAttachments.length > 0 || uploadingCount > 0) && (
                <div className='flex flex-wrap gap-1.5'>
                  {replyAttachments.map((att) => (
                    <div
                      key={att.blobHash}
                      className='inline-flex items-center gap-1.5 rounded-md border bg-muted/40 px-2 py-1 text-xs'
                    >
                      <span className='max-w-[140px] truncate'>{att.filename}</span>
                      <button
                        type='button'
                        onClick={() =>
                          setReplyAttachments((prev) =>
                            prev.filter((x) => x.blobHash !== att.blobHash),
                          )
                        }
                        className='text-muted-foreground hover:text-destructive'
                      >
                        <X className='size-3' />
                      </button>
                    </div>
                  ))}
                  {uploadingCount > 0 && (
                    <span className='inline-flex items-center gap-1 text-xs text-muted-foreground'>
                      <Loader2 className='size-3 animate-spin' />
                      {t('common.loading')}
                    </span>
                  )}
                </div>
              )}

              <div className='flex justify-end'>
                <Button
                  type='button'
                  size='sm'
                  className='gap-1.5'
                  variant={isInternal ? 'secondary' : 'default'}
                  disabled={
                    replyMut.isPending ||
                    uploadingCount > 0 ||
                    (!replyBody.trim() && replyAttachments.length === 0)
                  }
                  onClick={() => replyMut.mutate()}
                  data-testid='feedback-admin-reply-submit'
                >
                  {replyMut.isPending ? (
                    <Loader2 className='size-3.5 animate-spin' />
                  ) : (
                    <Send className='size-3.5' />
                  )}
                  <span>
                    {isInternal ? t('feedback.saveInternalNoteBtn') : t('feedback.sendPublicReplyBtn')}
                  </span>
                </Button>
              </div>
            </div>
          )}
        </SheetContent>
      </Sheet>

      <Dialog open={Boolean(lightbox)} onOpenChange={(o) => !o && setLightbox(null)}>
        <DialogContent className='max-w-3xl'>
          <DialogHeader>
            <DialogTitle className='truncate text-sm'>{lightbox?.name}</DialogTitle>
          </DialogHeader>
          {lightbox && (
            <img
              src={lightbox.url}
              alt={lightbox.name}
              className='max-h-[75vh] w-full rounded-md object-contain'
            />
          )}
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        destructive
        title={t('feedback.deleteConfirmTitle')}
        desc={t('feedback.deleteConfirmDesc', { code: item?.ticketCode || '' })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        isLoading={deleteMut.isPending}
        handleConfirm={() => deleteMut.mutate()}
      />
    </>
  )
}
