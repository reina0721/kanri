import { TooltipWrapper } from '@/components/TooltipWrapper'
import { WatermarkShield } from '@/components/WatermarkShield'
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
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { LockBadgeBar } from '@/features/collab/LockBadgeBar'
import { ImageLightbox, type LightboxGalleryItem } from '@/features/preview/ImageLightbox'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import { resolveApiUrl } from '@/lib/api/client'
import * as commentsAPI from '@/lib/api/comments'
import { diagnoseStreamFailure, isStepUpRequiredError, mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import * as previewAPI from '@/lib/api/preview'
import * as recentAPI from '@/lib/api/recent'
import type {
  BreadcrumbItem,
  DocumentMeta,
  PreviewArtifactStatus,
  PreviewSessionPayload,
  Space,
  SpaceNode,
} from '@/lib/api/types'
import {
  hasCapability,
  isAudioFile,
  isEbookFile,
  isEmailFile,
  isFormatAllowedByPolicy,
  isImageFile,
  isOfficeFile,
  isPdfFile,
  isUnrenderableImageFile,
  isVideoFile,
  isZipFile,
} from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { useDrawersStore } from '@/stores/drawers'
import { useFavoritesStore } from '@/stores/favorites'
import { isLockActive, useLocksStore } from '@/stores/locks'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useStepUpStore } from '@/stores/stepUp'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Download,
  File as FileIcon,
  History,
  Info,
  Loader2,
  Lock,
  MessageSquare,
  Share2,
  Shield,
  Star,
  Tag,
  Trash2,
  X,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { BreadcrumbsBar } from './BreadcrumbsBar'
import { DocumentMetadataBar } from './DocumentMetadataBar'

const PdfCanvasViewer = lazy(() =>
  import('@/features/preview/PdfCanvasViewer').then((m) => ({ default: m.PdfCanvasViewer })),
)
const ZipPreviewViewer = lazy(() =>
  import('@/features/preview/ZipPreviewViewer').then((m) => ({ default: m.ZipPreviewViewer })),
)
const OfficeDocumentViewer = lazy(() =>
  import('@/features/preview/OfficeDocumentViewer').then((m) => ({
    default: m.OfficeDocumentViewer,
  })),
)
const EmailArchiveViewer = lazy(() =>
  import('@/features/preview/EmailArchiveViewer').then((m) => ({
    default: m.EmailArchiveViewer,
  })),
)
const EpubBookViewer = lazy(() =>
  import('@/features/preview/EpubBookViewer').then((m) => ({ default: m.EpubBookViewer })),
)

const EMPTY_SIBLINGS: SpaceNode[] = []

interface MediaStreamPlayerProps {
  kind: 'audio' | 'video'
  initialUrl: string
  initialExpiresAt: string
  canDownload: boolean
  renewSession: () => Promise<PreviewSessionPayload>
  onDownload?: () => void
}

function MediaStreamPlayer({
  kind,
  initialUrl,
  initialExpiresAt,
  canDownload,
  renewSession,
  onDownload,
}: MediaStreamPlayerProps) {
  const { t } = useTranslation('kanri')
  const mediaRef = useRef<HTMLAudioElement | HTMLVideoElement | null>(null)
  const pendingResumeRef = useRef<{ time: number; shouldPlay: boolean } | null>(null)
  const renewingRef = useRef(false)
  const errorAttemptsRef = useRef(0)
  const probeAbortRef = useRef<AbortController | null>(null)

  const [streamUrl, setStreamUrl] = useState(initialUrl)
  const [expiresAt, setExpiresAt] = useState(initialExpiresAt)
  const [loadFailed, setLoadFailed] = useState(false)
  const [errorDetail, setErrorDetail] = useState<string | null>(null)

  useEffect(() => {
    probeAbortRef.current?.abort()
    setStreamUrl(initialUrl)
    setExpiresAt(initialExpiresAt)
    setLoadFailed(false)
    setErrorDetail(null)
    errorAttemptsRef.current = 0
    return () => {
      probeAbortRef.current?.abort()
    }
  }, [initialUrl, initialExpiresAt])

  const performRenewal = useCallback(async () => {
    if (renewingRef.current) return
    renewingRef.current = true
    try {
      const el = mediaRef.current
      if (el) {
        pendingResumeRef.current = {
          time: Number.isFinite(el.currentTime) ? el.currentTime : 0,
          shouldPlay: !el.paused,
        }
      }
      const next = await renewSession()
      setLoadFailed(false)
      setErrorDetail(null)
      setStreamUrl(resolveApiUrl(next.streamUrl))
      setExpiresAt(next.expiresAt)
    } catch (err) {
      pendingResumeRef.current = null
      setLoadFailed(true)
      setErrorDetail(mapApiError(err).message)
    } finally {
      renewingRef.current = false
    }
  }, [renewSession])

  // Proactive renewal 60s before preview session expires
  useEffect(() => {
    const expMs = Date.parse(expiresAt)
    if (!Number.isFinite(expMs)) return
    const delayMs = expMs - Date.now() - 60_000
    if (delayMs <= 0) return
    const timer = window.setTimeout(() => {
      void performRenewal()
    }, delayMs)
    return () => window.clearTimeout(timer)
  }, [expiresAt, performRenewal])

  const handleLoadedMetadata = () => {
    errorAttemptsRef.current = 0
    setLoadFailed(false)
    setErrorDetail(null)
    const pending = pendingResumeRef.current
    const el = mediaRef.current
    if (!pending || !el) return
    pendingResumeRef.current = null
    try {
      if (pending.time > 0) {
        el.currentTime = pending.time
      }
      if (pending.shouldPlay) {
        void el.play().catch(() => {})
      }
    } catch {
      // ignore seek errors on unbuffered streams
    }
  }

  const handleMediaError = () => {
    if (errorAttemptsRef.current < 2) {
      errorAttemptsRef.current += 1
      void performRenewal()
      return
    }
    setLoadFailed(true)
    probeAbortRef.current?.abort()
    const ctrl = new AbortController()
    probeAbortRef.current = ctrl
    void diagnoseStreamFailure(streamUrl, ctrl.signal).then((detail) => {
      if (!ctrl.signal.aborted && detail) {
        setErrorDetail(detail)
      }
    })
  }

  const handleManualRetry = () => {
    errorAttemptsRef.current = 0
    setLoadFailed(false)
    setErrorDetail(null)
    void performRenewal()
  }

  if (loadFailed) {
    return (
      <div
        role="alert"
        className="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center text-sm"
        data-testid={`file-${kind}-error`}
      >
        <p className="font-medium">{t('viewer.previewLoadFailed')}</p>
        {errorDetail && (
          <p className="max-w-md text-xs leading-relaxed text-muted-foreground break-words">
            {errorDetail}
          </p>
        )}
        <div className="flex flex-wrap items-center justify-center gap-2">
          <Button variant="outline" size="sm" onClick={handleManualRetry}>
            {t('upload.retry')}
          </Button>
          {canDownload && onDownload && (
            <Button variant="secondary" size="sm" onClick={onDownload} className="gap-1.5">
              <Download className="size-3.5" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
        </div>
      </div>
    )
  }

  if (kind === 'audio') {
    return (
      <div className="flex justify-center py-12">
        <audio
          ref={(el) => {
            mediaRef.current = el
          }}
          controls
          crossOrigin="use-credentials"
          controlsList={canDownload ? undefined : 'nodownload'}
          src={streamUrl}
          onLoadedMetadata={handleLoadedMetadata}
          onError={handleMediaError}
          className="w-full max-w-lg"
          data-testid="file-audio-player"
        />
      </div>
    )
  }

  return (
    <div className="flex justify-center bg-black/90 p-2">
      <video
        ref={(el) => {
          mediaRef.current = el
        }}
        controls
        crossOrigin="use-credentials"
        controlsList={canDownload ? undefined : 'nodownload'}
        src={streamUrl}
        onLoadedMetadata={handleLoadedMetadata}
        onError={handleMediaError}
        className="max-h-[72vh] max-w-full rounded"
        data-testid="file-video-player"
      />
    </div>
  )
}

interface FilePreviewViewProps {
  space: Space
  node: SpaceNode
  breadcrumbs: BreadcrumbItem[]
  onNodeUpdated?: (node: SpaceNode) => void
}

export function FilePreviewView({
  space,
  node,
  breadcrumbs,
  onNodeUpdated,
}: FilePreviewViewProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const queryClient = useQueryClient()
  const openAcl = useDrawersStore((s) => s.openAcl)
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openShare = useDrawersStore((s) => s.openShare)
  const openComments = useDrawersStore((s) => s.openComments)
  const isBookmarked = useFavoritesStore((s) => s.isBookmarked(space.spaceId, node.nodeId))
  const toggleBookmark = useFavoritesStore((s) => s.toggleBookmark)
  const previewCfg = useSiteConfigStore((s) => s.config.preview)
  const commentsEnabled = useSiteConfigStore((s) => s.config.features.commentsEnabled)
  const locksEnabled = useSiteConfigStore((s) => s.config.features.locksEnabled)
  const promptStepUp = useStepUpStore((s) => s.promptStepUp)
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const removeNode = useTreeStore((s) => s.removeNode)
  const parentKey = node.parentId || ROOT_KEY
  const siblingNodes = useTreeStore((s) => s.childrenByParent[parentKey] ?? EMPTY_SIBLINGS)
  const retention = useSpaceRetentionStatus(space.spaceId)
  const rawNodeLock = useLocksStore(
    (s) => s.locksBySpace[space.spaceId]?.[node.nodeId] ?? null,
  )
  const activeLock = locksEnabled && isLockActive(rawNodeLock) ? rawNodeLock : null

  const [loading, setLoading] = useState(true)
  const [session, setSession] = useState<PreviewSessionPayload | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [officeArtifact, setOfficeArtifact] = useState<PreviewArtifactStatus | null>(null)
  const [exportingPdf, setExportingPdf] = useState(false)

  // Document Info Modal
  const [docInfoOpen, setDocInfoOpen] = useState(false)
  const [docMetaLoading, setDocMetaLoading] = useState(false)
  const [docMeta, setDocMeta] = useState<DocumentMeta | null>(null)

  const [tags, setTags] = useState<string[]>(node.tags ?? [])
  const [tagDraft, setTagDraft] = useState('')
  const [savingTags, setSavingTags] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const handledCommentLinkRef = useRef<string | null>(null)

  const initialSearchQuery = searchParams.get('q') || ''
  const deepLinkCommentId = searchParams.get('commentId')

  const canHistory = hasCapability(node.effectiveCapabilities, 'history_view')
  const canShare = hasCapability(node.effectiveCapabilities, 'share')
  const canManageAcl = hasCapability(node.effectiveCapabilities, 'manage_acl')
  const canEdit = hasCapability(node.effectiveCapabilities, 'edit')
  const canDelete = hasCapability(node.effectiveCapabilities, 'delete')

  const openCommentsQ = useQuery({
    queryKey: ['node-comments-open-count', space.spaceId, node.nodeId],
    queryFn: ({ signal }) =>
      commentsAPI.listNodeComments(space.spaceId, node.nodeId, {
        status: 'open',
        page: 1,
        pageSize: 1,
        signal,
      }),
    enabled: Boolean(commentsEnabled && space.spaceId && node.nodeId),
    staleTime: 30_000,
    retry: false,
  })
  const openCommentsCount = openCommentsQ.data?.total ?? 0

  useEffect(() => {
    if (!commentsEnabled) return
    return subscribeRealtimeEventType(/^comment\./i, (evt) => {
      if (evt.spaceId === space.spaceId && evt.nodeId === node.nodeId) {
        void queryClient.invalidateQueries({
          queryKey: ['node-comments-open-count', space.spaceId, node.nodeId],
        })
      }
    })
  }, [commentsEnabled, space.spaceId, node.nodeId, queryClient])

  useEffect(() => {
    if (!commentsEnabled || !deepLinkCommentId) return
    if (handledCommentLinkRef.current === deepLinkCommentId) return
    handledCommentLinkRef.current = deepLinkCommentId
    openComments(space.spaceId, node, {
      highlightCommentId: deepLinkCommentId,
      initialVersionNo: session?.versionNo ?? node.currentVersionNo,
    })
  }, [commentsEnabled, deepLinkCommentId, openComments, space.spaceId, node, session?.versionNo])

  useEffect(() => {
    setTags(node.tags ?? [])
  }, [node.nodeId, node.tags])

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    setOfficeArtifact(null)
    setDocMeta(null)
    nodesAPI
      .createPreviewSession(space.spaceId, node.nodeId, { signal: controller.signal })
      .then((res) => {
        if (!controller.signal.aborted) {
          setSession(res)
          setLoading(false)
          void recentAPI.recordMyRecent(space.spaceId, node.nodeId, 'view').catch(() => {})
        }
      })
      .catch((err) => {
        if (!controller.signal.aborted) {
          setError(mapApiError(err, t('common.unknownError')).message)
          setLoading(false)
        }
      })
    return () => controller.abort()
  }, [space.spaceId, node.nodeId, node.currentVersionNo, t])

  const handleDeleteNode = async () => {
    setDeleteOpen(false)
    setDeleting(true)
    try {
      await nodesAPI.deleteNodeToTrash(space.spaceId, node.nodeId)
      removeNode(node.nodeId)
      toast.success(
        t('viewer.deletedWithRetention', {
          name: node.name,
          days: space.trashRetentionDays || 30,
        }),
        {
          action: {
            label: t('viewer.viewTrash'),
            onClick: () => navigate(`/s/${space.spaceId}/trash`),
          },
        },
      )
      navigate(
        node.parentId
          ? `/s/${space.spaceId}/node/${node.parentId}`
          : `/s/${space.spaceId}`,
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDeleting(false)
    }
  }

  const handleDownload = async () => {
    try {
      const dl = await nodesAPI.createDownloadSession(space.spaceId, node.nodeId)
      window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
    } catch (err) {
      if (isStepUpRequiredError(err)) {
        const verified = await promptStepUp('download', node.nodeId)
        if (verified) {
          try {
            const dl = await nodesAPI.createDownloadSession(space.spaceId, node.nodeId)
            window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
          } catch (retryErr) {
            toast.error(mapApiError(retryErr).message)
          }
        }
        return
      }
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleExportPdf = async () => {
    setExportingPdf(true)
    try {
      const dl = await nodesAPI.createPDFExportSession(space.spaceId, node.nodeId)
      window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
    } catch (err) {
      if (isStepUpRequiredError(err)) {
        const verified = await promptStepUp('download', node.nodeId)
        if (verified) {
          try {
            const dl = await nodesAPI.createPDFExportSession(space.spaceId, node.nodeId)
            window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
          } catch (retryErr) {
            toast.error(mapApiError(retryErr).message)
          }
        }
        return
      }
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setExportingPdf(false)
    }
  }

  const handleOpenDocInfo = async () => {
    setDocInfoOpen(true)
    if (docMeta) return
    if (officeArtifact?.docMeta) {
      setDocMeta(officeArtifact.docMeta)
      return
    }
    setDocMetaLoading(true)
    try {
      const meta = await previewAPI.getNodePreviewMeta(space.spaceId, node.nodeId)
      setDocMeta(meta)
    } catch {
      // Fall back to basic node metadata shown in dialog
    } finally {
      setDocMetaLoading(false)
    }
  }

  const persistTags = async (nextTags: string[]) => {
    setSavingTags(true)
    try {
      const updated = await nodesAPI.updateNode(space.spaceId, node.nodeId, { tags: nextTags })
      setTags(updated.tags ?? nextTags)
      upsertNode(updated)
      onNodeUpdated?.(updated)
      toast.success(t('viewer.tagsSaved'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSavingTags(false)
    }
  }

  const handleAddTag = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return
    if (e.key !== 'Enter') return
    e.preventDefault()
    const clean = tagDraft.trim()
    if (!clean || tags.includes(clean)) {
      setTagDraft('')
      return
    }
    setTagDraft('')
    void persistTags([...tags, clean])
  }

  const canDownload = session?.canDownload ?? false
  const streamUrl = session ? resolveApiUrl(session.streamUrl) : ''

  const renewCurrentSession = useCallback(
    () => nodesAPI.createPreviewSession(space.spaceId, node.nodeId),
    [space.spaceId, node.nodeId],
  )

  const getOfficeStatus = useCallback(
    (signal?: AbortSignal) => previewAPI.getNodePreviewStatus(space.spaceId, node.nodeId, signal),
    [space.spaceId, node.nodeId],
  )
  const triggerOfficeRender = useCallback(
    (force?: boolean, signal?: AbortSignal) =>
      previewAPI.triggerNodePreviewRender(space.spaceId, node.nodeId, Boolean(force), signal),
    [space.spaceId, node.nodeId],
  )
  const getOfficeDocumentUrl = useCallback(
    (cacheKey?: string) => previewAPI.getNodePreviewDocumentUrl(space.spaceId, node.nodeId, { cacheKey }),
    [space.spaceId, node.nodeId],
  )
  const getOfficePageUrl = useCallback(
    (page: number) => previewAPI.getNodePreviewPageUrl(space.spaceId, node.nodeId, page),
    [space.spaceId, node.nodeId],
  )
  const loadOfficeSpreadsheetMeta = useCallback(
    (signal?: AbortSignal) =>
      previewAPI.getNodeSpreadsheetMeta(space.spaceId, node.nodeId, { signal }),
    [space.spaceId, node.nodeId],
  )
  const loadOfficeSpreadsheetRows = useCallback(
    (params: {
      sheetIndex: number
      offset: number
      limit: number
      q?: string
      filterCol?: number
      signal?: AbortSignal
    }) =>
      previewAPI.getNodeSpreadsheetRows(space.spaceId, node.nodeId, params.sheetIndex, {
        offset: params.offset,
        limit: params.limit,
        q: params.q,
        filterCol: params.filterCol,
        signal: params.signal,
      }),
    [space.spaceId, node.nodeId],
  )
  const loadOfficeSlidesMeta = useCallback(
    (signal?: AbortSignal) =>
      previewAPI.getNodeSlidesMeta(space.spaceId, node.nodeId, { signal }),
    [space.spaceId, node.nodeId],
  )

  const isOffice = Boolean(
    session && isOfficeFile(node.name, session.mimeType, session.previewKind),
  )
  const isEmail = Boolean(
    session && isEmailFile(node.name, session.mimeType, session.previewKind),
  )
  const isEbook = Boolean(
    session && isEbookFile(node.name, session.mimeType, session.previewKind),
  )
  const formatAllowed = isFormatAllowedByPolicy(
    node.name,
    previewCfg.enabledFormats,
    previewCfg.disabledFormats,
  )

  const siblingGallery = useMemo<{
    items: LightboxGalleryItem[]
    initialIndex: number
  } | null>(() => {
    if (!session || !isImageFile(node.name, session.mimeType, session.previewKind)) {
      return null
    }
    const imageSiblings = siblingNodes.filter(
      (sib) =>
        sib.kind === 'file' &&
        !sib.traverseOnly &&
        hasCapability(sib.effectiveCapabilities, 'preview') &&
        isImageFile(sib.name, sib.mimeType, sib.previewKind),
    )
    if (imageSiblings.length <= 1) return null
    const currentIdx = imageSiblings.findIndex((s) => s.nodeId === node.nodeId)
    if (currentIdx < 0) return null
    const items: LightboxGalleryItem[] = imageSiblings.map((sib) => ({
      src: sib.nodeId === node.nodeId ? streamUrl : '',
      alt: sib.name,
      sizeBytes: sib.sizeBytes,
      renewSource: async () => {
        const res = await nodesAPI.createPreviewSession(space.spaceId, sib.nodeId)
        return resolveApiUrl(res.streamUrl)
      },
    }))
    return { items, initialIndex: currentIdx }
  }, [session, node.name, node.nodeId, siblingNodes, streamUrl, space.spaceId])

  return (
    <div className="mx-auto w-full max-w-5xl space-y-5 px-4 py-6 sm:px-8">
      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

      <div className="flex flex-wrap items-start justify-between gap-3 border-b pb-4">
        <div className="space-y-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-2xl font-semibold tracking-tight">{node.name}</h1>
            {node.currentVersionNo && (
              <span className="rounded-full bg-muted-surface px-2 py-0.5 text-xs font-medium text-muted-foreground">
                {t('viewer.versionTag', { version: node.currentVersionNo })}
              </span>
            )}
            {session && !session.canDownload && (
              <span
                className="rounded-full bg-amber-500/15 px-2 py-0.5 text-xs font-medium text-amber-800 dark:text-amber-200"
                data-testid="preview-only-badge"
              >
                {t('viewer.previewOnlyBadge')}
              </span>
            )}
            <RetentionBadges status={retention.status} />
          </div>
          {node.sizeBytes !== undefined && (
            <p className="text-xs text-muted-foreground">
              {formatBytes(node.sizeBytes)} · {node.mimeType || 'application/octet-stream'}
            </p>
          )}
          {(tags.length > 0 || canEdit) && (
            <div className="flex flex-wrap items-center gap-1.5 pt-1">
              <Tag className="size-3.5 text-muted-foreground" />
              {tags.map((tag) => (
                <span
                  key={tag}
                  className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs"
                >
                  <button
                    type="button"
                    onClick={() => navigate(`/tags?tag=${encodeURIComponent(tag)}`)}
                    className="hover:text-primary transition-colors"
                  >
                    #{tag}
                  </button>
                  {canEdit && (
                    <button
                      type="button"
                      disabled={savingTags}
                      onClick={() => void persistTags(tags.filter((x) => x !== tag))}
                      className="text-muted-foreground hover:text-destructive"
                      aria-label={t('a11y.removeTag', { tag })}
                    >
                      <X className="size-3" />
                    </button>
                  )}
                </span>
              ))}
              {canEdit && (
                <Input
                  value={tagDraft}
                  onChange={(e) => setTagDraft(e.target.value)}
                  onKeyDown={handleAddTag}
                  placeholder={t('viewer.addTagPlaceholder')}
                  disabled={savingTags}
                  className="h-6 w-36 text-xs px-2"
                />
              )}
            </div>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            size="sm"
            variant="ghost"
            title={isBookmarked ? t('viewer.unstar') : t('viewer.star')}
            aria-label={isBookmarked ? t('viewer.unstar') : t('viewer.star')}
            onClick={() => void toggleBookmark(space.spaceId, node.nodeId, node.name, node.kind)}
            data-testid="file-star-btn"
          >
            <Star
              className={`size-4 ${isBookmarked ? 'fill-amber-400 text-amber-400' : ''}`}
            />
          </Button>
          {locksEnabled && !activeLock && (
            <LockBadgeBar
              spaceId={space.spaceId}
              nodeId={node.nodeId}
              canEdit={canEdit}
              canManageAcl={canManageAcl}
              compact
            />
          )}
          {commentsEnabled && (
            <Button
              size="sm"
              variant="outline"
              onClick={() =>
                openComments(space.spaceId, node, {
                  initialVersionNo: session?.versionNo ?? node.currentVersionNo,
                })
              }
              className="gap-1.5"
              data-testid="file-comments-btn"
            >
              <MessageSquare className="size-3.5" />
              <span>{t('comments.buttonLabel')}</span>
              {openCommentsCount > 0 && (
                <span className="rounded-full bg-primary/15 px-1.5 py-0.2 text-[10px] font-semibold text-primary">
                  {openCommentsCount}
                </span>
              )}
            </Button>
          )}
          <Button
            size="sm"
            variant="outline"
            onClick={() => void handleOpenDocInfo()}
            className="gap-1.5"
            data-testid="file-info-btn"
          >
            <Info className="size-3.5" />
            <span className="hidden sm:inline">{t('viewer.docInfo')}</span>
          </Button>
          {canDownload && (
            <Button
              size="sm"
              onClick={() => void handleDownload()}
              className="gap-1.5"
              data-testid="file-download-btn"
            >
              <Download className="size-3.5" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
          {canHistory && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openHistory(space.spaceId, node, 'versions')}
              className="gap-1.5"
            >
              <History className="size-3.5" />
              <span>{t('tree.history')}</span>
            </Button>
          )}
          {canShare && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openShare(space.spaceId, node)}
              className="gap-1.5"
            >
              <Share2 className="size-3.5" />
              <span>{t('tree.share')}</span>
            </Button>
          )}
          {canManageAcl && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openAcl(space.spaceId, node)}
              className="gap-1.5"
            >
              <Shield className="size-3.5" />
              <span>{t('tree.permissions')}</span>
            </Button>
          )}
          {canDelete && (
            <TooltipWrapper
              label={retention.isDeleteProtected ? t('retention.deleteDisabledTip') : ''}
            >
              <span className="inline-flex">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={deleting || retention.isDeleteProtected}
                  onClick={() => setDeleteOpen(true)}
                  className="gap-1.5 text-destructive hover:text-destructive"
                  data-testid="file-delete-btn"
                >
                  <Trash2 className="size-3.5" />
                  <span>{t('common.delete')}</span>
                </Button>
              </span>
            </TooltipWrapper>
          )}
        </div>
      </div>

      {locksEnabled && activeLock && (
        <LockBadgeBar
          spaceId={space.spaceId}
          nodeId={node.nodeId}
          canEdit={canEdit}
          canManageAcl={canManageAcl}
        />
      )}

      <DocumentMetadataBar
        spaceId={space.spaceId}
        node={node}
        canEdit={canEdit}
        onNodeUpdated={(updated) => onNodeUpdated?.(updated)}
      />

      {loading ? (
        <div className="flex items-center justify-center py-20 text-muted-foreground">
          <Loader2 className="size-6 animate-spin" />
        </div>
      ) : error || !session ? (
        <div className="rounded-xl border p-12 text-center text-sm text-destructive">
          {error || t('common.unknownError')}
        </div>
      ) : (
        <WatermarkShield
          enabled={session.watermarkEnabled}
          watermarkText={session.watermarkText}
          disableDownload={!session.canDownload}
        >
          <div className="overflow-hidden rounded-xl border bg-card p-4">
            {isImageFile(node.name, session.mimeType, session.previewKind) ? (
              <ImageLightbox
                src={streamUrl}
                alt={node.name}
                sizeBytes={node.sizeBytes}
                gallery={siblingGallery?.items}
                initialIndex={siblingGallery?.initialIndex}
                renewSource={async () =>
                  resolveApiUrl(
                    (await nodesAPI.createPreviewSession(space.spaceId, node.nodeId)).streamUrl,
                  )
                }
                onDownload={session.canDownload ? () => void handleDownload() : undefined}
              />
            ) : isPdfFile(node.name, session.mimeType, session.previewKind) ? (
              <Suspense
                fallback={
                  <div className="flex justify-center py-14">
                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                  </div>
                }
              >
                <PdfCanvasViewer
                  src={streamUrl}
                  title={node.name}
                  disableTextSelection={!session.canDownload}
                  initialSearchQuery={initialSearchQuery}
                />
              </Suspense>
            ) : isOffice ? (
              <Suspense
                fallback={
                  <div className="flex justify-center py-14">
                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                  </div>
                }
              >
                <OfficeDocumentViewer
                  filename={node.name}
                  mimeType={session.mimeType}
                  sizeBytes={node.sizeBytes ?? session.sizeBytes}
                  canDownload={session.canDownload}
                  watermarkEnabled={session.watermarkEnabled}
                  watermarkText={session.watermarkText}
                  rawStreamUrl={session.rawStreamUrl ? resolveApiUrl(session.rawStreamUrl) : undefined}
                  initialSearchQuery={initialSearchQuery}
                  getStatus={getOfficeStatus}
                  triggerRender={triggerOfficeRender}
                  getDocumentUrl={getOfficeDocumentUrl}
                  getPageUrl={getOfficePageUrl}
                  loadSpreadsheetMeta={loadOfficeSpreadsheetMeta}
                  loadSpreadsheetRows={loadOfficeSpreadsheetRows}
                  loadSlidesMeta={loadOfficeSlidesMeta}
                  onDownload={() => void handleDownload()}
                  onExportPdf={() => void handleExportPdf()}
                  exportingPdf={exportingPdf}
                  onOpenDocInfo={() => void handleOpenDocInfo()}
                  onArtifactChange={setOfficeArtifact}
                />
              </Suspense>
            ) : isEmail ? (
              !formatAllowed ? (
                <div className="flex flex-col items-center justify-center gap-3 py-16 text-center">
                  <Lock className="size-10 text-amber-500/70" />
                  <p className="text-sm font-medium">{t('viewer.officeErrorFormatDisabled')}</p>
                </div>
              ) : (
                <Suspense
                  fallback={
                    <div className="flex justify-center py-14">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <EmailArchiveViewer
                    src={streamUrl}
                    filename={node.name}
                    canDownload={session.canDownload}
                    blockRemoteImages={previewCfg.emailBlockRemoteImages}
                  />
                </Suspense>
              )
            ) : isEbook ? (
              !formatAllowed ? (
                <div className="flex flex-col items-center justify-center gap-3 py-16 text-center">
                  <Lock className="size-10 text-amber-500/70" />
                  <p className="text-sm font-medium">{t('viewer.officeErrorFormatDisabled')}</p>
                </div>
              ) : (
                <Suspense
                  fallback={
                    <div className="flex justify-center py-14">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <EpubBookViewer
                    src={streamUrl}
                    title={node.name}
                    disableTextSelection={!session.canDownload}
                  />
                </Suspense>
              )
            ) : isZipFile(session.mimeType, node.name) ? (
              <Suspense
                fallback={
                  <div className="flex justify-center py-14">
                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                  </div>
                }
              >
                <ZipPreviewViewer
                  src={streamUrl}
                  filename={node.name}
                  sizeBytes={node.sizeBytes ?? session.sizeBytes}
                  canDownload={session.canDownload}
                  onDownload={() => void handleDownload()}
                />
              </Suspense>
            ) : isAudioFile(node.name, session.mimeType, session.previewKind) ? (
              <MediaStreamPlayer
                kind="audio"
                initialUrl={streamUrl}
                initialExpiresAt={session.expiresAt}
                canDownload={session.canDownload}
                renewSession={renewCurrentSession}
                onDownload={session.canDownload ? () => void handleDownload() : undefined}
              />
            ) : isVideoFile(node.name, session.mimeType, session.previewKind) ? (
              <MediaStreamPlayer
                kind="video"
                initialUrl={streamUrl}
                initialExpiresAt={session.expiresAt}
                canDownload={session.canDownload}
                renewSession={renewCurrentSession}
                onDownload={session.canDownload ? () => void handleDownload() : undefined}
              />
            ) : (
              <div className="flex flex-col items-center justify-center gap-3 px-6 py-16 text-center">
                <FileIcon className="size-12 text-muted-foreground/50" />
                <p className="max-w-md text-sm font-medium">
                  {isUnrenderableImageFile(node.name, session.mimeType)
                    ? t('viewer.unrenderableImageHint')
                    : t('viewer.binaryPreviewHint')}
                </p>
                {session.canDownload && (
                  <Button size="sm" onClick={() => void handleDownload()} className="gap-1.5">
                    <Download className="size-4" />
                    <span>{t('viewer.download')}</span>
                  </Button>
                )}
              </div>
            )}
          </div>
        </WatermarkShield>
      )}

      {/* Document Info Modal */}
      <Dialog open={docInfoOpen} onOpenChange={setDocInfoOpen}>
        <DialogContent className="sm:max-w-md" data-testid="doc-info-dialog">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Info className="size-4 text-primary" />
              <span>{t('viewer.docInfo')}</span>
            </DialogTitle>
          </DialogHeader>
          {docMetaLoading ? (
            <div className="flex justify-center py-8">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          ) : (
            <dl className="grid grid-cols-[110px_1fr] gap-x-3 gap-y-2 text-xs">
              <dt className="text-muted-foreground">{t('viewer.docInfoFilename')}</dt>
              <dd className="break-all font-medium">{node.name}</dd>
              {docMeta?.title && (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoTitle')}</dt>
                  <dd className="break-words">{docMeta.title}</dd>
                </>
              )}
              {docMeta?.author && (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoAuthor')}</dt>
                  <dd className="break-words">{docMeta.author}</dd>
                </>
              )}
              {docMeta?.subject && (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoSubject')}</dt>
                  <dd className="break-words">{docMeta.subject}</dd>
                </>
              )}
              <dt className="text-muted-foreground">{t('viewer.docInfoMime')}</dt>
              <dd className="font-mono break-all">
                {session?.mimeType || node.mimeType || 'application/octet-stream'}
              </dd>
              {node.sizeBytes !== undefined && (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoSize')}</dt>
                  <dd>{formatBytes(node.sizeBytes)}</dd>
                </>
              )}
              {node.currentVersionNo && (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoVersion')}</dt>
                  <dd>v{node.currentVersionNo}</dd>
                </>
              )}
              {(docMeta?.pageCount || officeArtifact?.pageCount) ? (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoPages')}</dt>
                  <dd>{docMeta?.pageCount || officeArtifact?.pageCount}</dd>
                </>
              ) : null}
              {docMeta?.sheetCount ? (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoSheets')}</dt>
                  <dd>{docMeta.sheetCount}</dd>
                </>
              ) : null}
              {docMeta?.slideCount ? (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoSlides')}</dt>
                  <dd>{docMeta.slideCount}</dd>
                </>
              ) : null}
              {officeArtifact?.converterEngine && (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoEngine')}</dt>
                  <dd className="font-mono">
                    {officeArtifact.converterEngine}
                    {officeArtifact.engineVersion ? ` (${officeArtifact.engineVersion})` : ''}
                  </dd>
                </>
              )}
              {(officeArtifact?.sourceSha256 || node.blobHash) && (
                <>
                  <dt className="text-muted-foreground">SHA-256</dt>
                  <dd className="font-mono break-all text-[11px]">
                    {officeArtifact?.sourceSha256 || node.blobHash}
                  </dd>
                </>
              )}
            </dl>
          )}
        </DialogContent>
      </Dialog>

      {/* Delete File Confirmation */}
      <AlertDialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('viewer.deleteNodeConfirmTitle', { name: node.name })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t('viewer.deleteNodeConfirmDesc', { days: space.trashRetentionDays || 30 })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => void handleDeleteNode()}
              data-testid="file-delete-confirm"
            >
              {t('tree.moveToTrash')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
