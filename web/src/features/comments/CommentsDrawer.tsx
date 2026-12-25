import {
  AttachmentDropComposer,
  type AttachmentDropComposerRef,
  type UploadedAttachmentItem,
} from '@/components/AttachmentDropComposer'
import { SecureAttachmentGallery } from '@/components/SecureAttachmentGallery'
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
import { resolveApiUrl } from '@/lib/api/client'
import * as commentsAPI from '@/lib/api/comments'
import { mapApiError } from '@/lib/api/errors'
import type { CommentStatus, NodeComment, NodeVersion, SpaceNode } from '@kanri/contracts-sdk'
import * as versionsAPI from '@/lib/api/versions'
import { hasCapability } from '@/lib/capabilities'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { cn } from '@/lib/utils'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { useQueryClient } from '@tanstack/react-query'
import {
  CheckCircle2,
  Loader2,
  MessageSquare,
  Pencil,
  Quote,
  RefreshCw,
  Reply,
  RotateCcw,
  Send,
  Trash2,
  X,
} from 'lucide-react'
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { assembleCommentThreads } from './commentUtils'
import { MentionTextarea } from './MentionTextarea'

function renderCommentBody(body: string) {
  const parts = body.split(/(@[A-Za-z0-9._-]{2,32})/g)
  return parts.map((part, idx) =>
    part.startsWith('@') && part.length >= 3 ? (
      <span key={idx} className="rounded bg-primary/10 px-1 font-medium text-primary">
        {part}
      </span>
    ) : (
      <Fragment key={idx}>{part}</Fragment>
    ),
  )
}

interface CommentsDrawerProps {
  open: boolean
  spaceId: string
  node: SpaceNode
  initialQuote?: string | null
  initialVersionNo?: number | null
  highlightCommentId?: string | null
  onClose: () => void
}

export function CommentsDrawer({
  open,
  spaceId,
  node,
  initialQuote,
  initialVersionNo,
  highlightCommentId,
  onClose,
}: CommentsDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const currentAccountId = useSessionStore((s) => s.profile?.accountId || '')
  const portalConfig = useSiteConfigStore((s) => s.config.portal)
  const usersById = useUserDirectoryStore((s) => s.usersById)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)

  const allowAttachments = portalConfig.commentsAllowAttachments ?? true
  const maxAttachments = portalConfig.commentsMaxAttachments ?? 5
  const maxAttachmentSizeMb = portalConfig.commentsMaxAttachmentSizeMb ?? 10
  const allowedAttachmentMimeTypes = useMemo(
    () =>
      portalConfig.commentsAllowedMimeTypes ?? [
        'image/png',
        'image/jpeg',
        'image/webp',
        'image/gif',
        'application/pdf',
        'text/plain',
        'text/markdown',
        'application/zip',
      ],
    [portalConfig.commentsAllowedMimeTypes],
  )

  const [statusFilter, setStatusFilter] = useState<'all' | CommentStatus>('all')
  const [versionFilter, setVersionFilter] = useState<string>('all')
  const [versions, setVersions] = useState<NodeVersion[]>([])
  const [comments, setComments] = useState<NodeComment[]>([])
  const [loading, setLoading] = useState(false)

  // Composer state
  const [newBody, setNewBody] = useState('')
  const [newAttachments, setNewAttachments] = useState<UploadedAttachmentItem[]>([])
  const [newUploading, setNewUploading] = useState(false)
  const [quoteAnchor, setQuoteAnchor] = useState<string>(initialQuote?.trim() || '')
  const [attachVersion, setAttachVersion] = useState<boolean>(
    Boolean(initialQuote || initialVersionNo),
  )
  const [submitting, setSubmitting] = useState(false)
  const rootAttachmentsRef = useRef<AttachmentDropComposerRef | null>(null)

  // Inline reply / edit / delete state
  const [replyingToId, setReplyingToId] = useState<string | null>(null)
  const [replyBody, setReplyBody] = useState('')
  const [replyAttachments, setReplyAttachments] = useState<UploadedAttachmentItem[]>([])
  const [replyUploading, setReplyUploading] = useState(false)
  const [replySubmitting, setReplySubmitting] = useState(false)
  const replyAttachmentsRef = useRef<AttachmentDropComposerRef | null>(null)

  const [editingId, setEditingId] = useState<string | null>(null)
  const [editBody, setEditBody] = useState('')
  const [editSubmitting, setEditSubmitting] = useState(false)

  const [deleteTarget, setDeleteTarget] = useState<NodeComment | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [togglingId, setTogglingId] = useState<string | null>(null)

  const commentRefs = useRef<Record<string, HTMLDivElement | null>>({})

  const canComment = hasCapability(node.effectiveCapabilities, 'preview')
  const canDownload = hasCapability(node.effectiveCapabilities, 'download')
  const canManageAcl = hasCapability(node.effectiveCapabilities, 'manage_acl')
  const targetVersionNo = initialVersionNo || node.currentVersionNo || undefined

  useEffect(() => {
    if (!open) return
    setQuoteAnchor(initialQuote?.trim() || '')
    setAttachVersion(Boolean(initialQuote || initialVersionNo))
  }, [open, initialQuote, initialVersionNo])

  const loadComments = useCallback(
    async (signal?: AbortSignal) => {
      if (!open || !spaceId || !node.nodeId) return
      setLoading(true)
      try {
        const parsedVer = versionFilter !== 'all' ? Number(versionFilter) : undefined
        const res = await commentsAPI.listNodeComments(spaceId, node.nodeId, {
          status: statusFilter === 'all' ? '' : statusFilter,
          versionNo: parsedVer && Number.isFinite(parsedVer) ? parsedVer : undefined,
          page: 1,
          pageSize: 100,
          signal,
        })
        if (signal?.aborted) return
        setComments(res.items)
        const ids: string[] = []
        for (const c of res.items) {
          if (c.authorAccountId) ids.push(c.authorAccountId)
          if (c.resolvedBy) ids.push(c.resolvedBy)
          if (c.mentions?.length) ids.push(...c.mentions)
        }
        if (ids.length > 0) void resolveIds(ids)
      } catch (err) {
        if (!signal?.aborted) {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      } finally {
        if (!signal?.aborted) setLoading(false)
      }
    },
    [open, spaceId, node.nodeId, statusFilter, versionFilter, resolveIds, t],
  )

  useEffect(() => {
    const ctrl = new AbortController()
    void loadComments(ctrl.signal)
    return () => ctrl.abort()
  }, [loadComments])

  useEffect(() => {
    if (!open || node.kind !== 'file' || !hasCapability(node.effectiveCapabilities, 'history_view')) {
      setVersions([])
      return
    }
    let cancelled = false
    void versionsAPI
      .listNodeVersions(spaceId, node.nodeId, { page: 1, pageSize: 50 })
      .then((res) => {
        if (!cancelled) setVersions(res.items)
      })
      .catch(() => {
        if (!cancelled) setVersions([])
      })
    return () => {
      cancelled = true
    }
  }, [open, spaceId, node.nodeId, node.kind, node.effectiveCapabilities])

  // Subscribe to live comment events for this node
  useEffect(() => {
    if (!open) return
    return subscribeRealtimeEventType(/^comment\./i, (evt) => {
      if (evt.spaceId === spaceId && evt.nodeId === node.nodeId) {
        void loadComments()
      }
    })
  }, [open, spaceId, node.nodeId, loadComments])

  // Scroll to deep-linked ?commentId=...
  useEffect(() => {
    if (!open || !highlightCommentId || loading) return
    const targetEl = commentRefs.current[highlightCommentId]
    if (targetEl && typeof targetEl.scrollIntoView === 'function') {
      targetEl.scrollIntoView({ behavior: 'smooth', block: 'center' })
    }
  }, [open, highlightCommentId, loading, comments])

  const invalidateCommentCount = useCallback(() => {
    void queryClient.invalidateQueries({
      queryKey: ['node-comments-open-count', spaceId, node.nodeId],
    })
  }, [queryClient, spaceId, node.nodeId])

  const threads = useMemo(() => assembleCommentThreads(comments), [comments])

  const handleCreateRoot = async () => {
    const body = newBody.trim()
    if ((!body && newAttachments.length === 0) || submitting || newUploading) return
    setSubmitting(true)
    try {
      const created = await commentsAPI.createNodeComment(spaceId, node.nodeId, {
        body,
        attachments:
          newAttachments.length > 0
            ? newAttachments.map((a) => ({ blobHash: a.blobHash, filename: a.filename }))
            : undefined,
        versionNo: attachVersion && targetVersionNo ? targetVersionNo : undefined,
        anchorType: quoteAnchor ? 'quote' : undefined,
        anchorRef: quoteAnchor || undefined,
      })
      setNewBody('')
      setNewAttachments([])
      setQuoteAnchor('')
      setComments((prev) => [...prev, created])
      if (created.authorAccountId) void resolveIds([created.authorAccountId])
      invalidateCommentCount()
      toast.success(t('comments.createdToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleCreateReply = async (parent: NodeComment) => {
    const body = replyBody.trim()
    if ((!body && replyAttachments.length === 0) || replySubmitting || replyUploading) return
    setReplySubmitting(true)
    try {
      const created = await commentsAPI.createNodeComment(spaceId, node.nodeId, {
        body,
        attachments:
          replyAttachments.length > 0
            ? replyAttachments.map((a) => ({ blobHash: a.blobHash, filename: a.filename }))
            : undefined,
        parentCommentId: parent.commentId,
        versionNo: parent.versionNo || undefined,
      })
      setReplyBody('')
      setReplyAttachments([])
      setReplyingToId(null)
      setComments((prev) => [...prev, created])
      if (created.authorAccountId) void resolveIds([created.authorAccountId])
      invalidateCommentCount()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setReplySubmitting(false)
    }
  }

  const handleSaveEdit = async (comment: NodeComment) => {
    const body = editBody.trim()
    if (!body || editSubmitting) return
    setEditSubmitting(true)
    try {
      const updated = await commentsAPI.updateNodeComment(
        spaceId,
        node.nodeId,
        comment.commentId,
        body,
      )
      setComments((prev) =>
        prev.map((c) => (c.commentId === updated.commentId ? updated : c)),
      )
      setEditingId(null)
      setEditBody('')
      toast.success(t('comments.updatedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setEditSubmitting(false)
    }
  }

  const handleToggleResolve = async (comment: NodeComment) => {
    if (togglingId) return
    setTogglingId(comment.commentId)
    try {
      const updated =
        comment.status === 'resolved'
          ? await commentsAPI.reopenNodeComment(spaceId, node.nodeId, comment.commentId)
          : await commentsAPI.resolveNodeComment(spaceId, node.nodeId, comment.commentId)
      setComments((prev) =>
        prev.map((c) => (c.commentId === updated.commentId ? updated : c)),
      )
      invalidateCommentCount()
      toast.success(
        updated.status === 'resolved'
          ? t('comments.resolvedToast')
          : t('comments.reopenedToast'),
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setTogglingId(null)
    }
  }

  const handleConfirmDelete = async () => {
    if (!deleteTarget || deleting) return
    setDeleting(true)
    try {
      await commentsAPI.deleteNodeComment(spaceId, node.nodeId, deleteTarget.commentId)
      setComments((prev) => prev.filter((c) => c.commentId !== deleteTarget.commentId))
      setDeleteTarget(null)
      invalidateCommentCount()
      toast.success(t('comments.deletedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDeleting(false)
    }
  }

  const renderCommentCard = (comment: NodeComment, isReply: boolean, rootComment: NodeComment) => {
    const author = usersById[comment.authorAccountId]
    const authorName =
      author?.nickname?.trim() ||
      author?.username?.trim() ||
      comment.authorAccountId.slice(0, 8)
    const isAuthor = Boolean(currentAccountId && currentAccountId === comment.authorAccountId)
    const canDelete = isAuthor || canManageAcl
    const isHighlighted = highlightCommentId === comment.commentId
    const isResolved = comment.status === 'resolved'
    const isEditingThis = editingId === comment.commentId

    return (
      <div
        key={comment.commentId}
        ref={(el) => {
          commentRefs.current[comment.commentId] = el
        }}
        data-testid={`comment-item-${comment.commentId}`}
        className={cn(
          'rounded-lg border p-3 transition-colors',
          isReply ? 'ml-6 bg-muted/25' : 'bg-card',
          isResolved && !isReply && 'opacity-75',
          isHighlighted && 'border-primary ring-2 ring-primary/40 bg-primary/5',
        )}
      >
        <div className="flex items-start justify-between gap-2">
          <div className="flex min-w-0 items-center gap-2">
            <Avatar className="h-6 w-6 shrink-0">
              {author?.avatar && (
                <AvatarImage src={resolveApiUrl(author.avatar)} alt={authorName} />
              )}
              <AvatarFallback className="text-[10px]">
                {authorName[0]?.toUpperCase() || '?'}
              </AvatarFallback>
            </Avatar>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="truncate text-xs font-semibold">{authorName}</span>
                {comment.versionNo ? (
                  <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                    {t('viewer.versionTag', { version: comment.versionNo })}
                  </span>
                ) : null}
                {!isReply && isResolved && (
                  <span className="inline-flex items-center gap-0.5 rounded-full bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-300">
                    <CheckCircle2 className="size-2.5" />
                    {t('comments.statusResolved')}
                  </span>
                )}
              </div>
              <p
                className="text-[11px] text-muted-foreground"
                title={formatDateTime(comment.createdAt, i18n.language)}
              >
                {formatRelativeTime(comment.createdAt, i18n.language)}
                {comment.updatedAt && comment.updatedAt !== comment.createdAt
                  ? ` · ${t('comments.editedLabel')}`
                  : ''}
              </p>
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-0.5">
            {!isReply && canComment && (
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-7 w-7"
                disabled={togglingId === comment.commentId}
                title={isResolved ? t('comments.reopenAction') : t('comments.resolveAction')}
                aria-label={isResolved ? t('comments.reopenAction') : t('comments.resolveAction')}
                data-testid={`comment-resolve-toggle-${comment.commentId}`}
                onClick={() => void handleToggleResolve(comment)}
              >
                {isResolved ? (
                  <RotateCcw className="size-3.5 text-muted-foreground" />
                ) : (
                  <CheckCircle2 className="size-3.5 text-emerald-600" />
                )}
              </Button>
            )}
            {canComment && (
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-7 w-7"
                title={t('comments.replyAction')}
                aria-label={t('comments.replyAction')}
                data-testid={`comment-reply-btn-${comment.commentId}`}
                onClick={() => {
                  setReplyingToId(rootComment.commentId)
                  setReplyBody(
                    isReply && author?.username ? `@${author.username} ` : '',
                  )
                }}
              >
                <Reply className="size-3.5 text-muted-foreground" />
              </Button>
            )}
            {isAuthor && (
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-7 w-7"
                title={t('comments.editAction')}
                aria-label={t('comments.editAction')}
                data-testid={`comment-edit-btn-${comment.commentId}`}
                onClick={() => {
                  setEditingId(comment.commentId)
                  setEditBody(comment.body)
                }}
              >
                <Pencil className="size-3.5 text-muted-foreground" />
              </Button>
            )}
            {canDelete && (
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-7 w-7 text-muted-foreground hover:text-destructive"
                title={t('comments.deleteAction')}
                aria-label={t('comments.deleteAction')}
                data-testid={`comment-delete-btn-${comment.commentId}`}
                onClick={() => setDeleteTarget(comment)}
              >
                <Trash2 className="size-3.5" />
              </Button>
            )}
          </div>
        </div>

        {comment.anchorType === 'quote' && comment.anchorRef && (
          <blockquote className="mt-2 flex items-start gap-1.5 rounded border-l-2 border-primary/60 bg-muted/40 px-2.5 py-1.5 text-xs italic text-muted-foreground">
            <Quote className="mt-0.5 size-3 shrink-0 text-primary/70" />
            <span className="line-clamp-3 break-words">{comment.anchorRef}</span>
          </blockquote>
        )}

        {isEditingThis ? (
          <div className="mt-2 space-y-2">
            <MentionTextarea
              value={editBody}
              onChange={setEditBody}
              rows={2}
              autoFocus
              disabled={editSubmitting}
              onSubmitShortcut={() => void handleSaveEdit(comment)}
              data-testid={`comment-edit-input-${comment.commentId}`}
            />
            <div className="flex justify-end gap-1.5">
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 text-xs"
                onClick={() => {
                  setEditingId(null)
                  setEditBody('')
                }}
              >
                {t('common.cancel')}
              </Button>
              <Button
                type="button"
                size="sm"
                className="h-7 text-xs"
                disabled={editSubmitting || !editBody.trim()}
                onClick={() => void handleSaveEdit(comment)}
                data-testid={`comment-edit-save-${comment.commentId}`}
              >
                {editSubmitting ? t('common.saving') : t('common.save')}
              </Button>
            </div>
          </div>
        ) : (
          <>
            {comment.body && (
              <p className="mt-2 whitespace-pre-wrap break-words text-sm leading-relaxed text-foreground">
                {renderCommentBody(comment.body)}
              </p>
            )}
            {comment.attachments && comment.attachments.length > 0 && (
              <SecureAttachmentGallery
                attachments={comment.attachments}
                canDownload={canDownload}
                onRequestPreviewUrl={(blobHash) =>
                  commentsAPI.createCommentAttachmentPreviewSession(
                    spaceId,
                    node.nodeId,
                    comment.commentId,
                    blobHash,
                  )
                }
                onRequestDownloadUrl={(blobHash) =>
                  commentsAPI.createCommentAttachmentDownloadSession(
                    spaceId,
                    node.nodeId,
                    comment.commentId,
                    blobHash,
                  )
                }
              />
            )}
          </>
        )}
      </div>
    )
  }

  return (
    <>
      <DockedSidePanel
        open={open}
        onClose={onClose}
        widthClassName="w-full sm:w-[430px] lg:w-[460px]"
        aria-label={t('comments.drawerTitle')}
        data-testid="comments-drawer"
      >
        <div className="flex items-start justify-between gap-2 border-b px-5 py-3.5">
          <div className="min-w-0 space-y-0.5">
            <h2 className="flex items-center gap-2 text-base font-semibold tracking-tight">
              <MessageSquare className="size-4 shrink-0 text-primary" />
              <span>{t('comments.drawerTitle')}</span>
            </h2>
            <p className="truncate text-xs text-muted-foreground">{node.name}</p>
          </div>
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

          {/* Filters */}
          <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/20 px-5 py-2.5">
            <div className="flex items-center gap-1 rounded-md border bg-background p-0.5 text-xs">
              {(['all', 'open', 'resolved'] as const).map((st) => (
                <button
                  key={st}
                  type="button"
                  onClick={() => setStatusFilter(st)}
                  data-testid={`comments-filter-${st}`}
                  className={cn(
                    'rounded px-2.5 py-1 font-medium transition-colors',
                    statusFilter === st
                      ? 'bg-primary text-primary-foreground'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  {st === 'all'
                    ? t('comments.filterAll')
                    : st === 'open'
                      ? t('comments.filterOpen')
                      : t('comments.filterResolved')}
                </button>
              ))}
            </div>

            <div className="flex items-center gap-1.5">
              {versions.length > 0 && (
                <select
                  value={versionFilter}
                  onChange={(e) => setVersionFilter(e.target.value)}
                  aria-label={t('comments.versionFilterLabel')}
                  data-testid="comments-version-filter"
                  className="h-7 rounded-md border border-input bg-background px-2 text-xs"
                >
                  <option value="all">{t('comments.allVersions')}</option>
                  {versions.map((v) => (
                    <option key={v.versionId} value={String(v.versionNo)}>
                      {t('viewer.versionTag', { version: v.versionNo })}
                    </option>
                  ))}
                </select>
              )}
              <Button
                type="button"
                size="icon"
                variant="outline"
                className="h-7 w-7"
                onClick={() => void loadComments()}
                aria-label={t('common.refresh')}
              >
                <RefreshCw className={cn('size-3.5', loading && 'animate-spin')} />
              </Button>
            </div>
          </div>

          {/* Comment Threads */}
          <div className="custom-scrollbar min-h-0 flex-1 space-y-3 overflow-y-auto px-5 py-4">
            {loading && comments.length === 0 ? (
              <div className="flex justify-center py-12">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : threads.length === 0 ? (
              <div className="rounded-xl border border-dashed py-12 text-center text-xs text-muted-foreground">
                {t('comments.emptyState')}
              </div>
            ) : (
              threads.map(({ root, replies }) => (
                <div key={root.commentId} className="space-y-2">
                  {renderCommentCard(root, false, root)}
                  {replies.map((reply) => renderCommentCard(reply, true, root))}
                  {replyingToId === root.commentId && (
                    <div
                      className="ml-6 space-y-2 rounded-lg border bg-muted/20 p-3"
                      data-testid={`comment-reply-form-${root.commentId}`}
                    >
                      <MentionTextarea
                        value={replyBody}
                        onChange={setReplyBody}
                        rows={2}
                        autoFocus
                        disabled={replySubmitting}
                        placeholder={t('comments.replyPlaceholder')}
                        onSubmitShortcut={() => void handleCreateReply(root)}
                        onPasteFiles={
                          allowAttachments
                            ? (files) => replyAttachmentsRef.current?.addFiles(files)
                            : undefined
                        }
                        data-testid={`comment-reply-input-${root.commentId}`}
                      />
                      {allowAttachments && maxAttachments > 0 && (
                        <AttachmentDropComposer
                          ref={replyAttachmentsRef}
                          value={replyAttachments}
                          onChange={setReplyAttachments}
                          maxFiles={maxAttachments}
                          maxFileSizeMb={maxAttachmentSizeMb}
                          allowedMimeTypes={allowedAttachmentMimeTypes}
                          disabled={replySubmitting}
                          compact
                          onUploadingChange={setReplyUploading}
                          data-testid={`comment-reply-attachments-${root.commentId}`}
                        />
                      )}
                      <div className="flex justify-end gap-1.5">
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="h-7 text-xs"
                          onClick={() => {
                            setReplyingToId(null)
                            setReplyBody('')
                            setReplyAttachments([])
                          }}
                        >
                          {t('common.cancel')}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          className="h-7 gap-1 text-xs"
                          disabled={
                            replySubmitting ||
                            replyUploading ||
                            (!replyBody.trim() && replyAttachments.length === 0)
                          }
                          onClick={() => void handleCreateReply(root)}
                          data-testid={`comment-reply-submit-${root.commentId}`}
                        >
                          <Send className="size-3" />
                          <span>{t('comments.postReply')}</span>
                        </Button>
                      </div>
                    </div>
                  )}
                </div>
              ))
            )}
          </div>

          {/* New Comment Composer */}
          {canComment && (
            <div className="space-y-2.5 border-t bg-background px-5 py-3.5">
              {quoteAnchor && (
                <div
                  className="flex items-start justify-between gap-2 rounded-md border-l-2 border-primary bg-primary/5 px-2.5 py-1.5 text-xs"
                  data-testid="comment-quote-preview"
                >
                  <div className="flex min-w-0 items-start gap-1.5">
                    <Quote className="mt-0.5 size-3 shrink-0 text-primary" />
                    <span className="line-clamp-2 italic text-muted-foreground">
                      {quoteAnchor}
                    </span>
                  </div>
                  <button
                    type="button"
                    className="shrink-0 text-muted-foreground hover:text-foreground"
                    onClick={() => setQuoteAnchor('')}
                    aria-label={t('common.close')}
                  >
                    <X className="size-3.5" />
                  </button>
                </div>
              )}

              <MentionTextarea
                value={newBody}
                onChange={setNewBody}
                rows={3}
                disabled={submitting}
                placeholder={t('comments.composerPlaceholder')}
                onSubmitShortcut={() => void handleCreateRoot()}
                onPasteFiles={
                  allowAttachments
                    ? (files) => rootAttachmentsRef.current?.addFiles(files)
                    : undefined
                }
                data-testid="comment-composer-input"
              />

              {allowAttachments && maxAttachments > 0 && (
                <AttachmentDropComposer
                  ref={rootAttachmentsRef}
                  value={newAttachments}
                  onChange={setNewAttachments}
                  maxFiles={maxAttachments}
                  maxFileSizeMb={maxAttachmentSizeMb}
                  allowedMimeTypes={allowedAttachmentMimeTypes}
                  disabled={submitting}
                  compact
                  onUploadingChange={setNewUploading}
                  data-testid="comment-composer-attachments"
                />
              )}

              <div className="flex flex-wrap items-center justify-between gap-2">
                {targetVersionNo ? (
                  <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground">
                    <input
                      type="checkbox"
                      checked={attachVersion}
                      onChange={(e) => setAttachVersion(e.target.checked)}
                      className="accent-primary"
                    />
                    <span>
                      {t('comments.pinToVersion', { version: targetVersionNo })}
                    </span>
                  </label>
                ) : (
                  <span className="text-[11px] text-muted-foreground">
                    {t('comments.mentionHint')}
                  </span>
                )}
                <Button
                  type="button"
                  size="sm"
                  className="gap-1.5"
                  disabled={
                    submitting ||
                    newUploading ||
                    (!newBody.trim() && newAttachments.length === 0)
                  }
                  onClick={() => void handleCreateRoot()}
                  data-testid="comment-composer-submit"
                >
                  <Send className="size-3.5" />
                  <span>{submitting ? t('common.saving') : t('comments.postComment')}</span>
                </Button>
              </div>
            </div>
          )}
      </DockedSidePanel>

      <AlertDialog
        open={deleteTarget !== null}
        onOpenChange={(o) => !o && setDeleteTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('comments.deleteConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('comments.deleteConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              disabled={deleting}
              onClick={() => void handleConfirmDelete()}
              data-testid="comment-delete-confirm-btn"
            >
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
