import {
  AttachmentDropComposer,
  type AttachmentDropComposerRef,
  type UploadedAttachmentItem,
} from '@/components/AttachmentDropComposer'
import { SecureAttachmentGallery } from '@/components/SecureAttachmentGallery'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import * as feedbackAPI from '@/lib/api/feedback'
import type {
  FeedbackClientContext,
  FeedbackDetail,
  FeedbackItem,
  FeedbackStatus,
} from '@/lib/api/feedback'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { extractClipboardFiles } from '@/lib/upload/fileDropPaste'
import { cn } from '@/lib/utils'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import {
  ArrowLeft,
  CheckCircle2,
  Loader2,
  MessageSquarePlus,
  RefreshCw,
  Send,
  ShieldCheck,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation } from 'react-router'
import { toast } from 'sonner'

interface FeedbackDrawerProps {
  open: boolean
  initialTab?: 'submit' | 'mine'
  initialFeedbackId?: string | null
  onClose: () => void
}

const STATUS_BADGE_CLASS: Record<string, string> = {
  open: 'bg-blue-500/15 text-blue-700 dark:text-blue-300',
  triaging: 'bg-violet-500/15 text-violet-700 dark:text-violet-300',
  in_progress: 'bg-amber-500/15 text-amber-800 dark:text-amber-300',
  resolved: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
  closed: 'bg-muted text-muted-foreground',
  wont_fix: 'bg-muted text-muted-foreground',
}

const CLOSED_STATUSES = new Set<string>(['closed', 'wont_fix'])

export function FeedbackDrawer({
  open,
  initialTab = 'submit',
  initialFeedbackId = null,
  onClose,
}: FeedbackDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const location = useLocation()
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const fbPolicy = useSiteConfigStore((s) => s.config.feedback)

  const rawCategories = fbPolicy?.categories
  const categories = useMemo(
    () =>
      rawCategories && rawCategories.length > 0
        ? rawCategories
        : ['bug', 'feature', 'ux', 'performance', 'security', 'other'],
    [rawCategories],
  )
  const allowAttachments = fbPolicy?.allowAttachments ?? true
  const maxSubmissionAttachments = fbPolicy?.maxAttachmentsPerSubmission ?? 5
  const maxReplyAttachments = fbPolicy?.maxAttachmentsPerReply ?? 3
  const maxAttachmentSizeMb = fbPolicy?.maxAttachmentSizeMb ?? 10
  const rawAllowedMimes = fbPolicy?.allowedAttachmentMimeTypes
  const allowedMimeTypes = useMemo(
    () =>
      rawAllowedMimes ?? [
        'image/png',
        'image/jpeg',
        'image/webp',
        'image/gif',
        'application/pdf',
        'text/plain',
        'text/markdown',
        'application/json',
        'application/zip',
      ],
    [rawAllowedMimes],
  )
  const maxTitleLength = fbPolicy?.maxTitleLength ?? 200
  const maxDescriptionLength = fbPolicy?.maxDescriptionLength ?? 8000
  const allowUserReplies = fbPolicy?.allowUserReplies ?? true
  const allowContextCapture = fbPolicy?.allowContextCapture ?? true

  const [tab, setTab] = useState<'submit' | 'mine'>(
    initialFeedbackId ? 'mine' : initialTab,
  )

  // Submit form state
  const [category, setCategory] = useState(categories[0] ?? 'bug')
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
  const [attachments, setAttachments] = useState<UploadedAttachmentItem[]>([])
  const [uploadingSubmit, setUploadingSubmit] = useState(false)
  const [includeContext, setIncludeContext] = useState(allowContextCapture)
  const [submitting, setSubmitting] = useState(false)
  const submitAttachmentsRef = useRef<AttachmentDropComposerRef | null>(null)

  // My Feedback list & detail state
  const [statusFilter, setStatusFilter] = useState<string>('')
  const [items, setItems] = useState<FeedbackItem[]>([])
  const [loadingList, setLoadingList] = useState(false)
  const [selectedId, setSelectedId] = useState<string | null>(initialFeedbackId)
  const [detail, setDetail] = useState<FeedbackDetail | null>(null)
  const [loadingDetail, setLoadingDetail] = useState(false)

  // Reply state
  const [replyBody, setReplyBody] = useState('')
  const [replyAttachments, setReplyAttachments] = useState<UploadedAttachmentItem[]>([])
  const [uploadingReply, setUploadingReply] = useState(false)
  const [sendingReply, setSendingReply] = useState(false)
  const replyAttachmentsRef = useRef<AttachmentDropComposerRef | null>(null)

  useEffect(() => {
    if (!open) return
    if (initialFeedbackId) {
      setTab('mine')
      setSelectedId(initialFeedbackId)
    } else {
      setTab(initialTab)
      setSelectedId(null)
      setDetail(null)
    }
    setIncludeContext(allowContextCapture)
  }, [open, initialTab, initialFeedbackId, allowContextCapture])

  useEffect(() => {
    if (!categories.includes(category)) {
      setCategory(categories[0] ?? 'bug')
    }
  }, [categories, category])

  const capturedContext = useMemo<FeedbackClientContext>(() => {
    const nodeMatch = location.pathname.match(/\/s\/([^/]+)\/node\/([^/]+)/)
    const spaceMatch = location.pathname.match(/\/s\/([^/]+)/)
    return {
      app: 'web',
      pageUrl: location.pathname,
      spaceId: nodeMatch?.[1] || spaceMatch?.[1] || activeSpaceId || undefined,
      nodeId: nodeMatch?.[2] || undefined,
      locale: i18n.language,
      viewport:
        typeof window !== 'undefined'
          ? `${window.innerWidth}x${window.innerHeight}`
          : undefined,
      userAgent: typeof navigator !== 'undefined' ? navigator.userAgent : undefined,
    }
  }, [location.pathname, activeSpaceId, i18n.language])

  const loadMyList = useCallback(
    async (signal?: AbortSignal) => {
      if (!open) return
      setLoadingList(true)
      try {
        const res = await feedbackAPI.listMyFeedback({
          status: statusFilter || undefined,
          page: 1,
          pageSize: 50,
          signal,
        })
        if (!signal?.aborted) setItems(res.items)
      } catch (err) {
        if (!signal?.aborted) {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      } finally {
        if (!signal?.aborted) setLoadingList(false)
      }
    },
    [open, statusFilter, t],
  )

  const loadDetail = useCallback(
    async (feedbackId: string, signal?: AbortSignal) => {
      setLoadingDetail(true)
      try {
        const res = await feedbackAPI.getMyFeedback(feedbackId, signal)
        if (!signal?.aborted) setDetail(res)
      } catch (err) {
        if (!signal?.aborted) {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      } finally {
        if (!signal?.aborted) setLoadingDetail(false)
      }
    },
    [t],
  )

  useEffect(() => {
    if (!open || tab !== 'mine') return
    const ctrl = new AbortController()
    void loadMyList(ctrl.signal)
    return () => ctrl.abort()
  }, [open, tab, loadMyList])

  useEffect(() => {
    if (!open || tab !== 'mine' || !selectedId) {
      setDetail(null)
      return
    }
    const ctrl = new AbortController()
    void loadDetail(selectedId, ctrl.signal)
    return () => ctrl.abort()
  }, [open, tab, selectedId, loadDetail])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!title.trim() || !description.trim() || submitting || uploadingSubmit) return
    setSubmitting(true)
    try {
      const created = await feedbackAPI.createFeedback({
        category,
        title: title.trim(),
        description: description.trim(),
        attachments:
          attachments.length > 0
            ? attachments.map((a) => ({ blobHash: a.blobHash, filename: a.filename }))
            : undefined,
        clientContext: allowContextCapture && includeContext ? capturedContext : undefined,
      })
      toast.success(t('feedback.submittedToast', { code: created.ticketCode }))
      setTitle('')
      setDescription('')
      setAttachments([])
      setTab('mine')
      setSelectedId(created.feedbackId)
      void loadMyList()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleSendReply = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!detail) return
    const body = replyBody.trim()
    if ((!body && replyAttachments.length === 0) || sendingReply || uploadingReply) return
    setSendingReply(true)
    try {
      const created = await feedbackAPI.addMyFeedbackReply(detail.item.feedbackId, {
        body,
        attachments:
          replyAttachments.length > 0
            ? replyAttachments.map((a) => ({ blobHash: a.blobHash, filename: a.filename }))
            : undefined,
      })
      setDetail((prev) =>
        prev
          ? {
              ...prev,
              item: { ...prev.item, replyCount: prev.item.replyCount + 1 },
              replies: [...prev.replies, created],
            }
          : prev,
      )
      setReplyBody('')
      setReplyAttachments([])
      toast.success(t('feedback.replySentToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSendingReply(false)
    }
  }

  const renderStatusBadge = (status: FeedbackStatus | string) => (
    <span
      className={cn(
        'inline-flex shrink-0 items-center rounded-full px-2 py-0.5 text-[10px] font-medium',
        STATUS_BADGE_CLASS[status] ?? 'bg-muted text-muted-foreground',
      )}
    >
      {t(`feedback.status.${status}`, { defaultValue: status })}
    </span>
  )

  const renderCategoryLabel = (cat: string) =>
    t(`feedback.category.${cat}`, { defaultValue: cat })

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        className="fixed inset-y-0 right-0 left-auto top-0 flex h-full w-full max-w-md translate-x-0 translate-y-0 flex-col gap-0 rounded-none border-l p-0 sm:max-w-lg sm:rounded-l-xl"
        data-testid="feedback-drawer"
      >
        <DialogHeader className="border-b px-5 py-4 pr-12 text-left">
          <DialogTitle className="flex items-center gap-2 text-base">
            <MessageSquarePlus className="size-4 text-primary" />
            <span>{t('feedback.drawerTitle')}</span>
          </DialogTitle>
          <DialogDescription className="text-xs">
            {t('feedback.drawerSubtitle')}
          </DialogDescription>
        </DialogHeader>

        {/* Top Tabs */}
        <div className="flex items-center justify-between gap-2 border-b bg-muted/20 px-5 py-2.5">
          <div className="flex items-center gap-1 rounded-md border bg-background p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setTab('submit')}
              data-testid="feedback-tab-submit"
              className={cn(
                'rounded px-3 py-1 font-medium transition-colors',
                tab === 'submit'
                  ? 'bg-primary text-primary-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {t('feedback.tabSubmit')}
            </button>
            <button
              type="button"
              onClick={() => setTab('mine')}
              data-testid="feedback-tab-mine"
              className={cn(
                'rounded px-3 py-1 font-medium transition-colors',
                tab === 'mine'
                  ? 'bg-primary text-primary-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {t('feedback.tabMine')}
            </button>
          </div>

          {tab === 'mine' && !selectedId && (
            <div className="flex items-center gap-1.5">
              <select
                value={statusFilter}
                onChange={(e) => setStatusFilter(e.target.value)}
                aria-label={t('feedback.statusFilterLabel')}
                className="h-7 rounded-md border border-input bg-background px-2 text-xs"
              >
                <option value="">{t('feedback.statusAll')}</option>
                {(['open', 'triaging', 'in_progress', 'resolved', 'closed', 'wont_fix'] as const).map(
                  (st) => (
                    <option key={st} value={st}>
                      {t(`feedback.status.${st}`)}
                    </option>
                  ),
                )}
              </select>
              <Button
                type="button"
                size="icon"
                variant="outline"
                className="h-7 w-7"
                onClick={() => void loadMyList()}
                aria-label={t('common.refresh')}
              >
                <RefreshCw className={cn('size-3.5', loadingList && 'animate-spin')} />
              </Button>
            </div>
          )}
        </div>

        {/* SUBMIT TAB */}
        {tab === 'submit' && (
          <form
            onSubmit={(e) => void handleSubmit(e)}
            className="custom-scrollbar flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4"
            data-testid="feedback-submit-form"
          >
            <div className="space-y-1.5">
              <Label className="text-xs font-medium">{t('feedback.categoryLabel')}</Label>
              <div className="flex flex-wrap gap-1.5">
                {categories.map((cat) => (
                  <button
                    key={cat}
                    type="button"
                    onClick={() => setCategory(cat)}
                    data-testid={`feedback-cat-${cat}`}
                    className={cn(
                      'rounded-md border px-2.5 py-1 text-xs font-medium transition-colors',
                      category === cat
                        ? 'border-primary bg-primary/10 text-primary'
                        : 'border-border bg-background text-muted-foreground hover:bg-muted/50 hover:text-foreground',
                    )}
                  >
                    {renderCategoryLabel(cat)}
                  </button>
                ))}
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <Label htmlFor="feedback-title" className="text-xs font-medium">
                  {t('feedback.titleLabel')}
                </Label>
                <span className="text-[11px] tabular-nums text-muted-foreground">
                  {title.length}/{maxTitleLength}
                </span>
              </div>
              <Input
                id="feedback-title"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                maxLength={maxTitleLength}
                placeholder={t('feedback.titlePlaceholder')}
                required
                disabled={submitting}
                data-testid="feedback-title-input"
              />
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <Label htmlFor="feedback-desc" className="text-xs font-medium">
                  {t('feedback.descriptionLabel')}
                </Label>
                <span className="text-[11px] tabular-nums text-muted-foreground">
                  {description.length}/{maxDescriptionLength}
                </span>
              </div>
              <Textarea
                id="feedback-desc"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                maxLength={maxDescriptionLength}
                rows={5}
                placeholder={t('feedback.descriptionPlaceholder')}
                required
                disabled={submitting}
                onPaste={(e) => {
                  if (!allowAttachments) return
                  const files = extractClipboardFiles(e.clipboardData)
                  if (files.length === 0) return
                  e.preventDefault()
                  submitAttachmentsRef.current?.addFiles(files)
                }}
                data-testid="feedback-desc-input"
              />
            </div>

            {allowAttachments && maxSubmissionAttachments > 0 && (
              <div className="space-y-1.5">
                <Label className="text-xs font-medium">{t('feedback.attachmentsLabel')}</Label>
                <AttachmentDropComposer
                  ref={submitAttachmentsRef}
                  value={attachments}
                  onChange={setAttachments}
                  maxFiles={maxSubmissionAttachments}
                  maxFileSizeMb={maxAttachmentSizeMb}
                  allowedMimeTypes={allowedMimeTypes}
                  disabled={submitting}
                  onUploadingChange={setUploadingSubmit}
                  data-testid="feedback-submit-attachments"
                />
              </div>
            )}

            {allowContextCapture && (
              <div className="rounded-lg border bg-muted/25 p-3 text-xs">
                <label className="flex cursor-pointer items-center gap-2 font-medium">
                  <input
                    type="checkbox"
                    checked={includeContext}
                    onChange={(e) => setIncludeContext(e.target.checked)}
                    className="accent-primary"
                    data-testid="feedback-context-checkbox"
                  />
                  <ShieldCheck className="size-3.5 text-primary" />
                  <span>{t('feedback.includeContextLabel')}</span>
                </label>
                {includeContext && (
                  <p className="mt-1.5 pl-6 text-[11px] text-muted-foreground">
                    {t('feedback.contextPreview', {
                      page: capturedContext.pageUrl || '/',
                      locale: capturedContext.locale || '-',
                      viewport: capturedContext.viewport || '-',
                    })}
                  </p>
                )}
              </div>
            )}

            <div className="mt-auto flex justify-end gap-2 border-t pt-3">
              <Button type="button" variant="outline" size="sm" onClick={onClose}>
                {t('common.cancel')}
              </Button>
              <Button
                type="submit"
                size="sm"
                className="gap-1.5"
                disabled={
                  submitting || uploadingSubmit || !title.trim() || !description.trim()
                }
                data-testid="feedback-submit-btn"
              >
                {submitting ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Send className="size-3.5" />
                )}
                <span>{submitting ? t('common.saving') : t('feedback.submitBtn')}</span>
              </Button>
            </div>
          </form>
        )}

        {/* MY FEEDBACK TAB — LIST */}
        {tab === 'mine' && !selectedId && (
          <div className="custom-scrollbar min-h-0 flex-1 space-y-2 overflow-y-auto px-5 py-4">
            {loadingList && items.length === 0 ? (
              <div className="flex justify-center py-12">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : items.length === 0 ? (
              <div className="rounded-xl border border-dashed py-12 text-center text-xs text-muted-foreground">
                <p>{t('feedback.emptyMine')}</p>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="mt-3"
                  onClick={() => setTab('submit')}
                >
                  {t('feedback.tabSubmit')}
                </Button>
              </div>
            ) : (
              items.map((item) => (
                <button
                  key={item.feedbackId}
                  type="button"
                  onClick={() => setSelectedId(item.feedbackId)}
                  data-testid={`feedback-row-${item.feedbackId}`}
                  className="flex w-full flex-col gap-1.5 rounded-xl border bg-card p-3 text-left transition-colors hover:border-primary/40 hover:bg-muted/30"
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span className="shrink-0 font-mono text-[11px] font-semibold text-primary">
                        {item.ticketCode}
                      </span>
                      <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                        {renderCategoryLabel(item.category)}
                      </span>
                    </div>
                    {renderStatusBadge(item.status)}
                  </div>
                  <p className="line-clamp-1 text-sm font-medium text-foreground">
                    {item.title}
                  </p>
                  <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                    <span title={formatDateTime(item.createdAt, i18n.language)}>
                      {formatRelativeTime(item.createdAt, i18n.language)}
                    </span>
                    <span>
                      {t('feedback.replyCount', { count: item.replyCount })}
                    </span>
                  </div>
                </button>
              ))
            )}
          </div>
        )}

        {/* MY FEEDBACK TAB — DETAIL & CONVERSATION */}
        {tab === 'mine' && selectedId && (
          <div className="flex min-h-0 flex-1 flex-col">
            <div className="flex items-center justify-between gap-2 border-b px-5 py-2.5">
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 gap-1 px-2 text-xs"
                onClick={() => {
                  setSelectedId(null)
                  setDetail(null)
                }}
              >
                <ArrowLeft className="size-3.5" />
                <span>{t('feedback.backToList')}</span>
              </Button>
              {detail && (
                <div className="flex items-center gap-1.5">
                  <span className="font-mono text-xs font-semibold text-primary">
                    {detail.item.ticketCode}
                  </span>
                  {renderStatusBadge(detail.item.status)}
                </div>
              )}
            </div>

            <div className="custom-scrollbar min-h-0 flex-1 space-y-3 overflow-y-auto px-5 py-4">
              {loadingDetail || !detail ? (
                <div className="flex justify-center py-12">
                  <Loader2 className="size-5 animate-spin text-muted-foreground" />
                </div>
              ) : (
                <>
                  <div className="rounded-xl border bg-card p-3.5">
                    <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                      <span className="rounded bg-muted px-1.5 py-0.5 text-[10px]">
                        {renderCategoryLabel(detail.item.category)}
                      </span>
                      <span title={formatDateTime(detail.item.createdAt, i18n.language)}>
                        {formatRelativeTime(detail.item.createdAt, i18n.language)}
                      </span>
                    </div>
                    <h3 className="mt-1.5 text-sm font-semibold text-foreground">
                      {detail.item.title}
                    </h3>
                    <p className="mt-2 whitespace-pre-wrap break-words text-sm leading-relaxed text-foreground">
                      {detail.item.description}
                    </p>
                    {detail.item.attachments && detail.item.attachments.length > 0 && (
                      <SecureAttachmentGallery
                        attachments={detail.item.attachments}
                        onRequestPreviewUrl={(blobHash) =>
                          feedbackAPI.createMyFeedbackAttachmentPreviewSession(
                            detail.item.feedbackId,
                            blobHash,
                          )
                        }
                        onRequestDownloadUrl={(blobHash) =>
                          feedbackAPI.createMyFeedbackAttachmentDownloadSession(
                            detail.item.feedbackId,
                            blobHash,
                          )
                        }
                      />
                    )}
                  </div>

                  {/* Conversation replies */}
                  <div className="space-y-2">
                    {detail.replies.map((reply) => {
                      const isAdmin = reply.authorRole === 'admin'
                      const authorLabel =
                        reply.author?.nickname?.trim() ||
                        reply.author?.username?.trim() ||
                        (isAdmin ? t('feedback.supportTeam') : t('feedback.youLabel'))
                      return (
                        <div
                          key={reply.replyId}
                          data-testid={`feedback-reply-${reply.replyId}`}
                          className={cn(
                            'rounded-xl border p-3 text-sm',
                            isAdmin
                              ? 'border-primary/30 bg-primary/5'
                              : 'bg-muted/25',
                          )}
                        >
                          <div className="flex items-center justify-between gap-2 text-xs">
                            <div className="flex items-center gap-1.5 font-medium">
                              <span>{authorLabel}</span>
                              {isAdmin && (
                                <span className="rounded bg-primary/15 px-1.5 py-0.5 text-[10px] text-primary">
                                  {t('feedback.adminBadge')}
                                </span>
                              )}
                            </div>
                            <span
                              className="text-[11px] text-muted-foreground"
                              title={formatDateTime(reply.createdAt, i18n.language)}
                            >
                              {formatRelativeTime(reply.createdAt, i18n.language)}
                            </span>
                          </div>
                          {reply.body && (
                            <p className="mt-1.5 whitespace-pre-wrap break-words leading-relaxed">
                              {reply.body}
                            </p>
                          )}
                          {reply.attachments && reply.attachments.length > 0 && (
                            <SecureAttachmentGallery
                              attachments={reply.attachments}
                              onRequestPreviewUrl={(blobHash) =>
                                feedbackAPI.createMyFeedbackAttachmentPreviewSession(
                                  detail.item.feedbackId,
                                  blobHash,
                                )
                              }
                              onRequestDownloadUrl={(blobHash) =>
                                feedbackAPI.createMyFeedbackAttachmentDownloadSession(
                                  detail.item.feedbackId,
                                  blobHash,
                                )
                              }
                            />
                          )}
                        </div>
                      )
                    })}
                  </div>
                </>
              )}
            </div>

            {/* Reply composer */}
            {detail && allowUserReplies && (
              <div className="border-t bg-background px-5 py-3">
                {CLOSED_STATUSES.has(detail.item.status) ? (
                  <div className="flex items-center gap-2 rounded-lg bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
                    <CheckCircle2 className="size-3.5 shrink-0" />
                    <span>{t('feedback.closedNoReplyHint')}</span>
                  </div>
                ) : (
                  <form onSubmit={(e) => void handleSendReply(e)} className="space-y-2">
                    <Textarea
                      value={replyBody}
                      onChange={(e) => setReplyBody(e.target.value)}
                      rows={2}
                      placeholder={t('feedback.replyPlaceholder')}
                      disabled={sendingReply}
                      onPaste={(e) => {
                        if (!allowAttachments) return
                        const files = extractClipboardFiles(e.clipboardData)
                        if (files.length === 0) return
                        e.preventDefault()
                        replyAttachmentsRef.current?.addFiles(files)
                      }}
                      data-testid="feedback-reply-input"
                    />
                    {allowAttachments && maxReplyAttachments > 0 && (
                      <AttachmentDropComposer
                        ref={replyAttachmentsRef}
                        value={replyAttachments}
                        onChange={setReplyAttachments}
                        maxFiles={maxReplyAttachments}
                        maxFileSizeMb={maxAttachmentSizeMb}
                        allowedMimeTypes={allowedMimeTypes}
                        disabled={sendingReply}
                        compact
                        onUploadingChange={setUploadingReply}
                        data-testid="feedback-reply-attachments"
                      />
                    )}
                    <div className="flex justify-end">
                      <Button
                        type="submit"
                        size="sm"
                        className="gap-1.5"
                        disabled={
                          sendingReply ||
                          uploadingReply ||
                          (!replyBody.trim() && replyAttachments.length === 0)
                        }
                        data-testid="feedback-reply-submit"
                      >
                        {sendingReply ? (
                          <Loader2 className="size-3.5 animate-spin" />
                        ) : (
                          <Send className="size-3.5" />
                        )}
                        <span>{t('feedback.sendReplyBtn')}</span>
                      </Button>
                    </div>
                  </form>
                )}
              </div>
            )}
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
