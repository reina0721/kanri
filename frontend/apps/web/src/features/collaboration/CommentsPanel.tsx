'use client'

import './i18n'
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  CheckCircle2,
  Download,
  Eye,
  FileText,
  Image as ImageIcon,
  Loader2,
  MessageSquare,
  Paperclip,
  Pencil,
  Quote,
  RefreshCw,
  Reply,
  RotateCcw,
  Send,
  Trash2,
  X,
} from 'lucide-react'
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
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { realtimeClient } from '@/lib/realtime/realtimeClient'
import { cn, formatBytes, formatDateTime, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import {
  createCommentAttachmentDownloadSession,
  createCommentAttachmentPreviewSession,
  createNodeComment,
  deleteNodeComment,
  listNodeComments,
  reopenNodeComment,
  resolveNodeComment,
  searchUserDirectory,
  updateNodeComment,
  uploadCommentAttachmentBlob,
} from './api'
import { useResolvedUsers } from './userCache'
import {
  getNodeVersionNo,
  hasCapability,
  type CommentAttachmentRef,
  type CommentStatus,
  type DirectoryUserCard,
  type NodeComment,
  type SpaceNode,
} from './types'

interface ActiveMentionMatch {
  query: string
  start: number
  end: number
}

const ACTIVE_MENTION_RE = /(?:^|[\s(（[【,;，；])@([A-Za-z0-9._-]{0,32})$/

function detectActiveMention(text: string, caretPos: number): ActiveMentionMatch | null {
  if (caretPos < 0 || caretPos > text.length) return null
  const before = text.slice(0, caretPos)
  const match = ACTIVE_MENTION_RE.exec(before)
  if (!match) return null
  const query = match[1] ?? ''
  const atIndex = caretPos - query.length - 1
  if (atIndex < 0 || text[atIndex] !== '@') return null
  return { query, start: atIndex, end: caretPos }
}

interface CommentThread {
  root: NodeComment
  replies: NodeComment[]
}

function assembleCommentThreads(items: NodeComment[]): CommentThread[] {
  const byId = new Map<string, NodeComment>()
  for (const item of items) byId.set(item.commentId, item)

  const resolveRootId = (comment: NodeComment): string => {
    const visited = new Set<string>([comment.commentId])
    let cur = comment
    while (
      cur.parentCommentId &&
      byId.has(cur.parentCommentId) &&
      !visited.has(cur.parentCommentId)
    ) {
      visited.add(cur.parentCommentId)
      cur = byId.get(cur.parentCommentId)!
    }
    return cur.commentId
  }

  const roots: NodeComment[] = []
  const repliesByRoot = new Map<string, NodeComment[]>()
  for (const item of items) {
    const rootId = resolveRootId(item)
    if (rootId === item.commentId) {
      roots.push(item)
    } else {
      const bucket = repliesByRoot.get(rootId) ?? []
      bucket.push(item)
      repliesByRoot.set(rootId, bucket)
    }
  }
  return roots.map((root) => ({
    root,
    replies: repliesByRoot.get(root.commentId) ?? [],
  }))
}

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

function extractClipboardFiles(data: DataTransfer | null): File[] {
  if (!data) return []
  const files: File[] = []
  if (data.files && data.files.length > 0) {
    for (let i = 0; i < data.files.length; i += 1) {
      const f = data.files[i]
      if (f) files.push(f)
    }
    return files
  }
  if (data.items) {
    for (let i = 0; i < data.items.length; i += 1) {
      const item = data.items[i]
      if (item && item.kind === 'file') {
        const f = item.getAsFile()
        if (f) files.push(f)
      }
    }
  }
  return files
}

interface MentionTextareaProps {
  value: string
  onChange: (value: string) => void
  placeholder?: string
  disabled?: boolean
  rows?: number
  className?: string
  autoFocus?: boolean
  onSubmitShortcut?: () => void
  onPasteFiles?: (files: File[]) => void
  testId?: string
  ariaLabel?: string
}

function MentionTextarea({
  value,
  onChange,
  placeholder,
  disabled,
  rows = 3,
  className,
  autoFocus,
  onSubmitShortcut,
  onPasteFiles,
  testId,
  ariaLabel,
}: MentionTextareaProps) {
  const { t } = useTranslation('kanri')
  const { siteConfig } = useBootstrap()
  const directoryEnabled = siteConfig.portal.directorySearchEnabled ?? true
  const textareaRef = useRef<HTMLTextAreaElement | null>(null)
  const [mention, setMention] = useState<ActiveMentionMatch | null>(null)
  const [candidates, setCandidates] = useState<DirectoryUserCard[]>([])
  const [loading, setLoading] = useState(false)
  const [activeIndex, setActiveIndex] = useState(0)

  const syncMention = (nextText: string, caretPos: number | null) => {
    if (!directoryEnabled || caretPos === null) {
      setMention(null)
      return
    }
    const found = detectActiveMention(nextText, caretPos)
    setMention(found)
    if (!found) {
      setCandidates([])
      setActiveIndex(0)
    }
  }

  useEffect(() => {
    if (!directoryEnabled || !mention) {
      setCandidates([])
      setLoading(false)
      return
    }
    const ctrl = new AbortController()
    const timer = window.setTimeout(async () => {
      setLoading(true)
      try {
        const res = await searchUserDirectory({
          q: mention.query,
          page: 1,
          pageSize: 8,
          signal: ctrl.signal,
        })
        if (!ctrl.signal.aborted) {
          setCandidates(res.items)
          setActiveIndex(0)
        }
      } catch {
        if (!ctrl.signal.aborted) setCandidates([])
      } finally {
        if (!ctrl.signal.aborted) setLoading(false)
      }
    }, 100)
    return () => {
      window.clearTimeout(timer)
      ctrl.abort()
    }
  }, [directoryEnabled, mention])

  const insertCandidate = (user: DirectoryUserCard) => {
    if (!mention) return
    const insertion = `@${user.username} `
    const nextValue = value.slice(0, mention.start) + insertion + value.slice(mention.end)
    const nextCaret = mention.start + insertion.length
    onChange(nextValue)
    setMention(null)
    setCandidates([])
    setActiveIndex(0)
    requestAnimationFrame(() => {
      const el = textareaRef.current
      if (el) {
        el.focus()
        el.setSelectionRange(nextCaret, nextCaret)
      }
    })
  }

  const popoverOpen = Boolean(directoryEnabled && mention)

  return (
    <div className="relative">
      <Textarea
        ref={textareaRef}
        value={value}
        rows={rows}
        disabled={disabled}
        autoFocus={autoFocus}
        placeholder={placeholder}
        aria-label={ariaLabel}
        data-testid={testId}
        className={cn('resize-none text-xs leading-relaxed', className)}
        onChange={(e) => {
          onChange(e.target.value)
          syncMention(e.target.value, e.target.selectionStart)
        }}
        onClick={(e) => syncMention(e.currentTarget.value, e.currentTarget.selectionStart)}
        onKeyUp={(e) => {
          if (['ArrowDown', 'ArrowUp', 'Enter', 'Escape', 'Tab'].includes(e.key)) return
          syncMention(e.currentTarget.value, e.currentTarget.selectionStart)
        }}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing || e.keyCode === 229) return
          if (popoverOpen && candidates.length > 0) {
            if (e.key === 'ArrowDown') {
              e.preventDefault()
              setActiveIndex((idx) => (idx + 1) % candidates.length)
              return
            }
            if (e.key === 'ArrowUp') {
              e.preventDefault()
              setActiveIndex((idx) => (idx - 1 + candidates.length) % candidates.length)
              return
            }
            if (e.key === 'Enter' || e.key === 'Tab') {
              e.preventDefault()
              const picked = candidates[activeIndex] ?? candidates[0]
              if (picked) insertCandidate(picked)
              return
            }
          }
          if (popoverOpen && e.key === 'Escape') {
            e.preventDefault()
            e.stopPropagation()
            setMention(null)
            return
          }
          if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && onSubmitShortcut) {
            e.preventDefault()
            onSubmitShortcut()
          }
        }}
        onPaste={(e) => {
          if (!onPasteFiles || disabled) return
          const files = extractClipboardFiles(e.clipboardData)
          if (files.length === 0) return
          e.preventDefault()
          e.stopPropagation()
          onPasteFiles(files)
        }}
        onBlur={() => window.setTimeout(() => setMention(null), 150)}
      />

      {popoverOpen && (
        <div
          role="listbox"
          aria-label={t('comments.mentionSuggestions')}
          data-testid="mention-popover"
          className="absolute bottom-full left-0 right-0 z-50 mb-1 max-h-52 overflow-y-auto rounded-lg border bg-popover p-1 text-popover-foreground shadow-lg"
        >
          {loading && candidates.length === 0 ? (
            <div className="flex items-center justify-center gap-2 py-3 text-xs text-muted-foreground">
              <Loader2 className="size-3.5 animate-spin" />
              <span>{t('common.loading')}</span>
            </div>
          ) : candidates.length === 0 ? (
            <div className="px-2.5 py-2 text-xs text-muted-foreground">
              {t('comments.mentionNoMatches')}
            </div>
          ) : (
            candidates.map((user, idx) => {
              const displayName = user.nickname?.trim() || user.username
              const active = idx === activeIndex
              return (
                <button
                  key={user.accountId}
                  type="button"
                  role="option"
                  aria-selected={active}
                  data-testid={`mention-option-${user.username}`}
                  className={cn(
                    'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors',
                    active ? 'bg-accent text-accent-foreground' : 'hover:bg-accent/60',
                  )}
                  onMouseDown={(e) => {
                    e.preventDefault()
                    insertCandidate(user)
                  }}
                >
                  <Avatar className="size-6 shrink-0">
                    {user.avatar && (
                      <AvatarImage src={resolveApiUrl(user.avatar)} alt={displayName} />
                    )}
                    <AvatarFallback className="text-[10px]">
                      {displayName[0]?.toUpperCase() || '?'}
                    </AvatarFallback>
                  </Avatar>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      <span className="truncate font-medium">{displayName}</span>
                      <span className="truncate text-[11px] text-muted-foreground">
                        @{user.username}
                      </span>
                    </div>
                    {(user.department || user.jobTitle) && (
                      <p className="truncate text-[10px] text-muted-foreground">
                        {[user.department, user.jobTitle].filter(Boolean).join(' · ')}
                      </p>
                    )}
                  </div>
                </button>
              )
            })
          )}
        </div>
      )}
    </div>
  )
}

export interface CommentsPanelProps {
  spaceId: string
  node: SpaceNode
  initialQuote?: string | null
  highlightCommentId?: string | null
  onOpenCountChange?: (count: number) => void
}

export function CommentsPanel({
  spaceId,
  node,
  initialQuote,
  highlightCommentId,
  onOpenCountChange,
}: CommentsPanelProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { profile, siteConfig } = useBootstrap()
  const currentAccountId = profile?.accountId ?? ''

  const allowAttachments = siteConfig.portal.commentsAllowAttachments ?? true
  const maxAttachments = siteConfig.portal.commentsMaxAttachments ?? 5
  const maxAttachmentSizeMb = siteConfig.portal.commentsMaxAttachmentSizeMb ?? 10

  const [statusFilter, setStatusFilter] = useState<'all' | CommentStatus>('all')
  const [newBody, setNewBody] = useState('')
  const [newAttachments, setNewAttachments] = useState<CommentAttachmentRef[]>([])
  const [uploading, setUploading] = useState(false)
  const [quoteAnchor, setQuoteAnchor] = useState(initialQuote?.trim() || '')
  const [pinToVersion, setPinToVersion] = useState(Boolean(initialQuote))
  const [submitting, setSubmitting] = useState(false)
  const [dragOver, setDragOver] = useState(false)

  const [replyingToId, setReplyingToId] = useState<string | null>(null)
  const [replyBody, setReplyBody] = useState('')
  const [replyAttachments, setReplyAttachments] = useState<CommentAttachmentRef[]>([])
  const [replySubmitting, setReplySubmitting] = useState(false)

  const [editingId, setEditingId] = useState<string | null>(null)
  const [editBody, setEditBody] = useState('')
  const [editSubmitting, setEditSubmitting] = useState(false)

  const [deleteTarget, setDeleteTarget] = useState<NodeComment | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [togglingId, setTogglingId] = useState<string | null>(null)

  const [previewAttachment, setPreviewAttachment] = useState<{
    filename: string
    mimeType: string
    url: string
  } | null>(null)

  const commentRefs = useRef<Record<string, HTMLDivElement | null>>({})
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const replyFileInputRef = useRef<HTMLInputElement | null>(null)

  const currentVersionNo = getNodeVersionNo(node)
  const canComment =
    !node.effectiveCapabilities ||
    node.effectiveCapabilities.length === 0 ||
    hasCapability(node.effectiveCapabilities, 'preview')
  const canDownload =
    !node.effectiveCapabilities ||
    node.effectiveCapabilities.length === 0 ||
    hasCapability(node.effectiveCapabilities, 'download')
  const canManageAcl = hasCapability(node.effectiveCapabilities, 'manage_acl')

  useEffect(() => {
    setNewBody('')
    setNewAttachments([])
    setReplyingToId(null)
    setReplyBody('')
    setReplyAttachments([])
    setEditingId(null)
    setEditBody('')
    setDeleteTarget(null)
    setPreviewAttachment(null)
    setQuoteAnchor(initialQuote?.trim() || '')
    setPinToVersion(Boolean(initialQuote?.trim()))
  }, [spaceId, node.nodeId, initialQuote])

  const commentsQ = useQuery({
    queryKey: ['node-comments', spaceId, node.nodeId],
    queryFn: ({ signal }) => listNodeComments(spaceId, node.nodeId, { page: 1, pageSize: 100, signal }),
    enabled: Boolean(spaceId && node.nodeId),
    staleTime: 10_000,
  })

  const allComments = useMemo(() => commentsQ.data?.items ?? [], [commentsQ.data?.items])

  const authorIds = useMemo(
    () => allComments.flatMap((c) => [c.authorAccountId, c.resolvedBy]),
    [allComments],
  )
  const { getUser, getDisplayName } = useResolvedUsers(authorIds)

  const openRootCount = useMemo(
    () => allComments.filter((c) => !c.parentCommentId && c.status !== 'resolved').length,
    [allComments],
  )

  useEffect(() => {
    onOpenCountChange?.(openRootCount)
  }, [openRootCount, onOpenCountChange])

  // Subscribe to realtime comment updates
  useEffect(() => {
    if (!spaceId || !node.nodeId) return
    return realtimeClient.subscribe((msg) => {
      if (msg.type.toLowerCase().includes('comment') && msg.nodeId === node.nodeId) {
        void queryClient.invalidateQueries({ queryKey: ['node-comments', spaceId, node.nodeId] })
      }
    })
  }, [spaceId, node.nodeId, queryClient])

  const threads = useMemo(() => {
    const grouped = assembleCommentThreads(allComments)
    if (statusFilter === 'all') return grouped
    return grouped.filter((th) => th.root.status === statusFilter)
  }, [allComments, statusFilter])

  // Scroll highlighted deep-linked comment into view
  useEffect(() => {
    if (!highlightCommentId || allComments.length === 0) return
    const timer = window.setTimeout(() => {
      const el = commentRefs.current[highlightCommentId]
      el?.scrollIntoView({ behavior: 'smooth', block: 'center' })
    }, 150)
    return () => window.clearTimeout(timer)
  }, [highlightCommentId, allComments.length])

  const uploadFiles = useCallback(
    async (files: File[], target: 'new' | 'reply') => {
      if (!allowAttachments || files.length === 0) return
      const existing = target === 'new' ? newAttachments : replyAttachments
      const remainingSlots = maxAttachments - existing.length
      if (remainingSlots <= 0) {
        toast.error(t('comments.maxAttachmentsReached', { max: maxAttachments }))
        return
      }
      const maxBytes = maxAttachmentSizeMb * 1024 * 1024
      const toUpload = files.slice(0, remainingSlots)
      setUploading(true)
      try {
        const uploaded: CommentAttachmentRef[] = []
        for (const f of toUpload) {
          if (f.size > maxBytes) {
            toast.error(t('comments.attachmentTooLarge', { maxMb: maxAttachmentSizeMb }))
            continue
          }
          const ref = await uploadCommentAttachmentBlob(f)
          uploaded.push(ref)
        }
        if (uploaded.length > 0) {
          if (target === 'new') {
            setNewAttachments((prev) => [...prev, ...uploaded])
          } else {
            setReplyAttachments((prev) => [...prev, ...uploaded])
          }
          toast.success(t('comments.attachmentUploaded'))
        }
      } catch (err) {
        toast.error(mapApiError(err, t('common.unknownError')).message)
      } finally {
        setUploading(false)
      }
    },
    [allowAttachments, maxAttachments, maxAttachmentSizeMb, newAttachments, replyAttachments, t],
  )

  const invalidateComments = () =>
    queryClient.invalidateQueries({ queryKey: ['node-comments', spaceId, node.nodeId] })

  const handleCreateRoot = async () => {
    const trimmed = newBody.trim()
    if ((!trimmed && newAttachments.length === 0) || submitting || uploading) return
    setSubmitting(true)
    try {
      await createNodeComment(spaceId, node.nodeId, {
        body: trimmed || ' ',
        attachments:
          newAttachments.length > 0
            ? newAttachments.map((a) => ({ blobHash: a.blobHash, filename: a.filename }))
            : undefined,
        versionNo: pinToVersion && currentVersionNo ? currentVersionNo : undefined,
        anchorType: quoteAnchor ? 'quote' : undefined,
        anchorRef: quoteAnchor || undefined,
      })
      setNewBody('')
      setNewAttachments([])
      setQuoteAnchor('')
      toast.success(t('comments.createdToast'))
      await invalidateComments()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleCreateReply = async (parentId: string) => {
    const trimmed = replyBody.trim()
    if ((!trimmed && replyAttachments.length === 0) || replySubmitting || uploading) return
    setReplySubmitting(true)
    try {
      await createNodeComment(spaceId, node.nodeId, {
        body: trimmed || ' ',
        parentCommentId: parentId,
        attachments:
          replyAttachments.length > 0
            ? replyAttachments.map((a) => ({ blobHash: a.blobHash, filename: a.filename }))
            : undefined,
      })
      setReplyBody('')
      setReplyAttachments([])
      setReplyingToId(null)
      toast.success(t('comments.createdToast'))
      await invalidateComments()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setReplySubmitting(false)
    }
  }

  const handleSaveEdit = async (commentId: string) => {
    const trimmed = editBody.trim()
    if (!trimmed || editSubmitting) return
    setEditSubmitting(true)
    try {
      await updateNodeComment(spaceId, node.nodeId, commentId, trimmed)
      setEditingId(null)
      setEditBody('')
      toast.success(t('comments.updatedToast'))
      await invalidateComments()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setEditSubmitting(false)
    }
  }

  const handleToggleResolve = async (comment: NodeComment) => {
    setTogglingId(comment.commentId)
    try {
      if (comment.status === 'resolved') {
        await reopenNodeComment(spaceId, node.nodeId, comment.commentId)
        toast.success(t('comments.reopenedToast'))
      } else {
        await resolveNodeComment(spaceId, node.nodeId, comment.commentId)
        toast.success(t('comments.resolvedToast'))
      }
      await invalidateComments()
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
      await deleteNodeComment(spaceId, node.nodeId, deleteTarget.commentId)
      setDeleteTarget(null)
      toast.success(t('comments.deletedToast'))
      await invalidateComments()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDeleting(false)
    }
  }

  const handlePreviewAttachment = async (commentId: string, att: CommentAttachmentRef) => {
    try {
      const grant = await createCommentAttachmentPreviewSession(
        spaceId,
        node.nodeId,
        commentId,
        att.blobHash,
      )
      setPreviewAttachment({
        filename: att.filename,
        mimeType: att.mimeType,
        url: resolveApiUrl(grant.url),
      })
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleDownloadAttachment = async (commentId: string, att: CommentAttachmentRef) => {
    try {
      const grant = await createCommentAttachmentDownloadSession(
        spaceId,
        node.nodeId,
        commentId,
        att.blobHash,
      )
      window.open(resolveApiUrl(grant.url), '_blank', 'noopener,noreferrer')
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const renderCommentCard = (comment: NodeComment, isReply = false) => {
    const authorCard = getUser(comment.authorAccountId)
    const authorName = getDisplayName(comment.authorAccountId)
    const isAuthor = Boolean(currentAccountId && comment.authorAccountId === currentAccountId)
    const isResolved = comment.status === 'resolved'
    const isHighlighted = highlightCommentId === comment.commentId
    const isEditing = editingId === comment.commentId

    return (
      <div
        key={comment.commentId}
        ref={(el) => {
          commentRefs.current[comment.commentId] = el
        }}
        data-testid={`comment-item-${comment.commentId}`}
        className={cn(
          'rounded-lg border p-2.5 text-xs transition-colors',
          isReply ? 'border-border/60 bg-muted/25' : 'bg-card',
          isResolved && !isReply && 'opacity-75',
          isHighlighted && 'border-primary ring-2 ring-primary/30 bg-primary/[0.04]',
        )}
      >
        <div className="flex items-start justify-between gap-2">
          <div className="flex min-w-0 items-center gap-2">
            <Avatar className="size-6 shrink-0">
              {authorCard?.avatar && (
                <AvatarImage src={resolveApiUrl(authorCard.avatar)} alt={authorName} />
              )}
              <AvatarFallback className="text-[10px]">
                {authorName[0]?.toUpperCase() || '?'}
              </AvatarFallback>
            </Avatar>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="truncate font-medium text-foreground">{authorName}</span>
                {comment.versionNo ? (
                  <span className="tabular-nums rounded bg-muted px-1.5 py-0.2 text-[10px] text-muted-foreground">
                    v{comment.versionNo}
                  </span>
                ) : null}
                {isResolved && !isReply && (
                  <span className="inline-flex items-center gap-0.5 rounded-full bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-300">
                    <CheckCircle2 className="size-2.5" />
                    {t('comments.statusResolved')}
                  </span>
                )}
              </div>
              <p
                className="text-[10px] text-muted-foreground"
                title={formatDateTime(comment.createdAt, i18n.language)}
              >
                {formatRelativeTime(comment.createdAt, i18n.language)}
              </p>
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-0.5">
            {!isReply && canComment && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="size-6 text-muted-foreground hover:text-foreground"
                disabled={togglingId === comment.commentId}
                onClick={() => void handleToggleResolve(comment)}
                title={isResolved ? t('comments.reopenAction') : t('comments.resolveAction')}
                aria-label={isResolved ? t('comments.reopenAction') : t('comments.resolveAction')}
              >
                {isResolved ? (
                  <RotateCcw className="size-3.5" />
                ) : (
                  <CheckCircle2 className="size-3.5 text-emerald-600" />
                )}
              </Button>
            )}
            {isAuthor && !isEditing && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="size-6 text-muted-foreground hover:text-foreground"
                onClick={() => {
                  setEditingId(comment.commentId)
                  setEditBody(comment.body)
                }}
                aria-label={t('comments.editAction')}
              >
                <Pencil className="size-3" />
              </Button>
            )}
            {(isAuthor || canManageAcl) && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="size-6 text-muted-foreground hover:text-destructive"
                onClick={() => setDeleteTarget(comment)}
                aria-label={t('comments.deleteAction')}
              >
                <Trash2 className="size-3" />
              </Button>
            )}
          </div>
        </div>

        {/* Anchor quote */}
        {comment.anchorRef && !isReply && (
          <blockquote className="mt-2 flex items-start gap-1.5 rounded border-l-2 border-primary/50 bg-muted/40 px-2 py-1 text-[11px] italic text-muted-foreground">
            <Quote className="mt-0.5 size-3 shrink-0 text-primary/70" />
            <span className="line-clamp-3">{comment.anchorRef}</span>
          </blockquote>
        )}

        {/* Body or Inline Editor */}
        {isEditing ? (
          <div className="mt-2 space-y-2">
            <MentionTextarea
              value={editBody}
              onChange={setEditBody}
              rows={2}
              autoFocus
              onSubmitShortcut={() => void handleSaveEdit(comment.commentId)}
            />
            <div className="flex justify-end gap-1.5">
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-6 px-2 text-xs"
                onClick={() => setEditingId(null)}
              >
                {t('common.cancel')}
              </Button>
              <Button
                type="button"
                size="sm"
                className="h-6 px-2 text-xs"
                disabled={editSubmitting || !editBody.trim()}
                onClick={() => void handleSaveEdit(comment.commentId)}
              >
                {editSubmitting && <Loader2 className="mr-1 size-3 animate-spin" />}
                {t('common.save')}
              </Button>
            </div>
          </div>
        ) : (
          <p className="mt-2 whitespace-pre-wrap break-words leading-relaxed text-foreground">
            {renderCommentBody(comment.body)}
          </p>
        )}

        {/* Attachments */}
        {comment.attachments && comment.attachments.length > 0 && (
          <div className="mt-2 space-y-1">
            {comment.attachments.map((att) => {
              const isImg = att.mimeType?.startsWith('image/')
              return (
                <div
                  key={att.blobHash}
                  className="flex items-center justify-between gap-2 rounded-md border bg-muted/30 px-2 py-1 text-[11px]"
                >
                  <div className="flex min-w-0 items-center gap-1.5">
                    {isImg ? (
                      <ImageIcon className="size-3.5 shrink-0 text-teal-600" />
                    ) : (
                      <FileText className="size-3.5 shrink-0 text-muted-foreground" />
                    )}
                    <span className="truncate font-medium">{att.filename}</span>
                    <span className="tabular-nums shrink-0 text-[10px] text-muted-foreground">
                      {formatBytes(att.sizeBytes)}
                    </span>
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="h-5 gap-1 px-1.5 text-[10px]"
                      onClick={() => void handlePreviewAttachment(comment.commentId, att)}
                    >
                      <Eye className="size-3" />
                      <span>{t('comments.previewAttachment')}</span>
                    </Button>
                    {canDownload && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-5 gap-1 px-1.5 text-[10px]"
                        onClick={() => void handleDownloadAttachment(comment.commentId, att)}
                      >
                        <Download className="size-3" />
                      </Button>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}

        {/* Reply trigger on root */}
        {!isReply && canComment && (
          <div className="mt-2 flex items-center justify-end">
            <button
              type="button"
              onClick={() => {
                setReplyingToId(replyingToId === comment.commentId ? null : comment.commentId)
                setReplyBody('')
                setReplyAttachments([])
              }}
              className="inline-flex items-center gap-1 text-[11px] text-muted-foreground transition-colors hover:text-primary"
            >
              <Reply className="size-3" />
              <span>{t('comments.replyAction')}</span>
            </button>
          </div>
        )}
      </div>
    )
  }

  return (
    <div className="flex h-full flex-col" data-testid="comments-panel">
      {/* Filter Bar */}
      <div className="flex items-center justify-between gap-2 border-b px-3.5 py-2.5">
        <div className="flex items-center gap-1 rounded-lg bg-muted p-0.5 text-xs">
          {(['all', 'open', 'resolved'] as const).map((st) => (
            <button
              key={st}
              type="button"
              onClick={() => setStatusFilter(st)}
              data-testid={`comments-filter-${st}`}
              className={cn(
                'rounded-md px-2 py-1 text-[11px] font-medium transition-colors',
                statusFilter === st
                  ? 'bg-background text-foreground shadow-xs'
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
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="size-7"
          onClick={() => void commentsQ.refetch()}
          aria-label={t('common.refresh')}
        >
          <RefreshCw className={cn('size-3.5', commentsQ.isFetching && 'animate-spin')} />
        </Button>
      </div>

      {/* Threads List */}
      <div className="flex-1 space-y-3 overflow-y-auto p-3.5">
        {commentsQ.isLoading ? (
          <div className="flex justify-center py-10">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        ) : threads.length === 0 ? (
          <div className="flex flex-col items-center justify-center rounded-xl border border-dashed py-10 text-center text-xs text-muted-foreground">
            <MessageSquare className="mb-2 size-6 opacity-40" />
            <p>{t('comments.emptyState')}</p>
          </div>
        ) : (
          threads.map(({ root, replies }) => (
            <div key={root.commentId} className="space-y-1.5">
              {renderCommentCard(root, false)}

              {replies.length > 0 && (
                <div className="ml-4 space-y-1.5 border-l-2 border-border/60 pl-2.5">
                  {replies.map((rep) => renderCommentCard(rep, true))}
                </div>
              )}

              {replyingToId === root.commentId && (
                <div className="ml-4 space-y-2 rounded-lg border bg-muted/20 p-2.5">
                  <MentionTextarea
                    value={replyBody}
                    onChange={setReplyBody}
                    placeholder={t('comments.replyPlaceholder')}
                    rows={2}
                    autoFocus
                    onSubmitShortcut={() => void handleCreateReply(root.commentId)}
                    onPasteFiles={(files) => void uploadFiles(files, 'reply')}
                    testId="comment-reply-textarea"
                  />
                  {replyAttachments.length > 0 && (
                    <div className="flex flex-wrap gap-1">
                      {replyAttachments.map((a) => (
                        <span
                          key={a.blobHash}
                          className="inline-flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-[10px]"
                        >
                          <span className="max-w-[120px] truncate">{a.filename}</span>
                          <button
                            type="button"
                            onClick={() =>
                              setReplyAttachments((prev) =>
                                prev.filter((x) => x.blobHash !== a.blobHash),
                              )
                            }
                          >
                            <X className="size-2.5" />
                          </button>
                        </span>
                      ))}
                    </div>
                  )}
                  <div className="flex items-center justify-between gap-2">
                    <div>
                      {allowAttachments && (
                        <>
                          <input
                            ref={replyFileInputRef}
                            type="file"
                            multiple
                            className="hidden"
                            onChange={(e) => {
                              const picked = Array.from(e.target.files ?? [])
                              e.target.value = ''
                              void uploadFiles(picked, 'reply')
                            }}
                          />
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-6 gap-1 px-1.5 text-[11px] text-muted-foreground"
                            disabled={uploading}
                            onClick={() => replyFileInputRef.current?.click()}
                          >
                            <Paperclip className="size-3" />
                            <span>{t('comments.attachFile')}</span>
                          </Button>
                        </>
                      )}
                    </div>
                    <div className="flex items-center gap-1.5">
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-6 px-2 text-[11px]"
                        onClick={() => setReplyingToId(null)}
                      >
                        {t('common.cancel')}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        className="h-6 gap-1 px-2 text-[11px]"
                        disabled={
                          replySubmitting ||
                          uploading ||
                          (!replyBody.trim() && replyAttachments.length === 0)
                        }
                        onClick={() => void handleCreateReply(root.commentId)}
                      >
                        {replySubmitting ? (
                          <Loader2 className="size-3 animate-spin" />
                        ) : (
                          <Send className="size-3" />
                        )}
                        <span>{t('comments.postReply')}</span>
                      </Button>
                    </div>
                  </div>
                </div>
              )}
            </div>
          ))
        )}
      </div>

      {/* Root Comment Composer */}
      {canComment && (
        <div
          className={cn(
            'space-y-2 border-t bg-muted/15 p-3 transition-colors',
            dragOver && 'bg-primary/5 ring-2 ring-inset ring-primary/40',
          )}
          onDragOver={(e) => {
            if (!allowAttachments) return
            e.preventDefault()
            setDragOver(true)
          }}
          onDragLeave={() => setDragOver(false)}
          onDrop={(e) => {
            if (!allowAttachments) return
            e.preventDefault()
            setDragOver(false)
            const dropped = Array.from(e.dataTransfer.files ?? [])
            void uploadFiles(dropped, 'new')
          }}
        >
          {quoteAnchor && (
            <div className="flex items-start justify-between gap-2 rounded-md border border-primary/25 bg-primary/[0.04] px-2.5 py-1.5 text-[11px]">
              <div className="flex min-w-0 items-start gap-1.5">
                <Quote className="mt-0.5 size-3 shrink-0 text-primary" />
                <span className="line-clamp-2 text-muted-foreground">{quoteAnchor}</span>
              </div>
              <button
                type="button"
                onClick={() => setQuoteAnchor('')}
                className="rounded p-0.5 text-muted-foreground hover:text-foreground"
                aria-label={t('common.remove')}
              >
                <X className="size-3" />
              </button>
            </div>
          )}

          <MentionTextarea
            value={newBody}
            onChange={setNewBody}
            placeholder={t('comments.composerPlaceholder')}
            rows={3}
            disabled={submitting}
            onSubmitShortcut={() => void handleCreateRoot()}
            onPasteFiles={(files) => void uploadFiles(files, 'new')}
            testId="comment-composer-textarea"
          />

          {newAttachments.length > 0 && (
            <div className="flex flex-wrap gap-1">
              {newAttachments.map((a) => (
                <span
                  key={a.blobHash}
                  className="inline-flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-[11px]"
                >
                  <Paperclip className="size-2.5 opacity-70" />
                  <span className="max-w-[140px] truncate">{a.filename}</span>
                  <button
                    type="button"
                    onClick={() =>
                      setNewAttachments((prev) => prev.filter((x) => x.blobHash !== a.blobHash))
                    }
                    aria-label={t('common.remove')}
                  >
                    <X className="size-2.5" />
                  </button>
                </span>
              ))}
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              {allowAttachments && (
                <>
                  <input
                    ref={fileInputRef}
                    type="file"
                    multiple
                    className="hidden"
                    onChange={(e) => {
                      const picked = Array.from(e.target.files ?? [])
                      e.target.value = ''
                      void uploadFiles(picked, 'new')
                    }}
                  />
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 gap-1 px-2 text-xs text-muted-foreground"
                    disabled={uploading}
                    onClick={() => fileInputRef.current?.click()}
                  >
                    {uploading ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Paperclip className="size-3.5" />
                    )}
                    <span>
                      {uploading ? t('comments.uploadingAttachment') : t('comments.attachFile')}
                    </span>
                  </Button>
                </>
              )}

              {currentVersionNo ? (
                <label className="flex cursor-pointer items-center gap-1.5 text-[11px] text-muted-foreground">
                  <input
                    type="checkbox"
                    checked={pinToVersion}
                    onChange={(e) => setPinToVersion(e.target.checked)}
                    className="accent-primary"
                  />
                  <span>{t('comments.pinToVersion', { version: currentVersionNo })}</span>
                </label>
              ) : null}
            </div>

            <Button
              type="button"
              size="sm"
              className="h-7 gap-1.5 text-xs"
              disabled={
                submitting || uploading || (!newBody.trim() && newAttachments.length === 0)
              }
              onClick={() => void handleCreateRoot()}
              data-testid="comment-submit-btn"
            >
              {submitting ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Send className="size-3.5" />
              )}
              <span>{t('comments.postComment')}</span>
            </Button>
          </div>
          <p className="text-[10px] text-muted-foreground">
            {t('comments.mentionHint')}
            {allowAttachments ? ` · ${t('comments.dropOrPasteHint')}` : ''}
          </p>
        </div>
      )}

      {/* Delete Confirmation */}
      <AlertDialog open={Boolean(deleteTarget)} onOpenChange={(o) => !o && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('comments.deleteConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('comments.deleteConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              disabled={deleting}
              onClick={() => void handleConfirmDelete()}
            >
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Attachment Preview Modal */}
      <Dialog open={Boolean(previewAttachment)} onOpenChange={(o) => !o && setPreviewAttachment(null)}>
        <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle className="truncate">{previewAttachment?.filename}</DialogTitle>
          </DialogHeader>
          {previewAttachment &&
            (previewAttachment.mimeType.startsWith('image/') ? (
              <div className="flex justify-center rounded-lg bg-muted/30 p-2">
                <img
                  src={previewAttachment.url}
                  alt={previewAttachment.filename}
                  className="max-h-[65vh] rounded object-contain"
                />
              </div>
            ) : previewAttachment.mimeType === 'application/pdf' ? (
              <iframe
                src={previewAttachment.url}
                title={previewAttachment.filename}
                className="h-[68vh] w-full rounded-lg border"
              />
            ) : (
              <div className="space-y-3 py-8 text-center text-sm text-muted-foreground">
                <p>{t('share.previewUnavailable')}</p>
                {canDownload && (
                  <Button asChild size="sm">
                    <a href={previewAttachment.url} target="_blank" rel="noopener noreferrer">
                      <Download className="mr-1.5 size-4" />
                      {t('common.download')}
                    </a>
                  </Button>
                )}
              </div>
            ))}
        </DialogContent>
      </Dialog>
    </div>
  )
}
