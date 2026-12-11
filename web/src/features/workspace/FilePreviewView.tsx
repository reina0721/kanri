import { useStepUpStore } from '@/stores/stepUp'
import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ImageLightbox, type LightboxGalleryItem } from '@/features/preview/ImageLightbox'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import { resolveApiUrl } from '@/lib/api/client'
import { isStepUpRequiredError, mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import * as previewAPI from '@/lib/api/preview'
import * as recentAPI from '@/lib/api/recent'
import type {
  BreadcrumbItem,
  PreviewArtifactStatus,
  PreviewSessionPayload,
  Space,
  SpaceNode,
} from '@/lib/api/types'
import {
  hasCapability,
  isAudioFile,
  isImageFile,
  isOfficeFile,
  isPdfFile,
  isVideoFile,
  isZipFile,
} from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { useDrawersStore } from '@/stores/drawers'
import { useFavoritesStore } from '@/stores/favorites'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import {
  Download,
  File as FileIcon,
  History,
  Loader2,
  RefreshCw,
  Share2,
  Shield,
  Star,
  Tag,
  X,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { BreadcrumbsBar } from './BreadcrumbsBar'
import { DocumentMetadataBar } from './DocumentMetadataBar'

const PdfCanvasViewer = lazy(() =>
  import('@/features/preview/PdfCanvasViewer').then((m) => ({ default: m.PdfCanvasViewer })),
)
const ZipPreviewViewer = lazy(() =>
  import('@/features/preview/ZipPreviewViewer').then((m) => ({ default: m.ZipPreviewViewer })),
)

const EMPTY_SIBLINGS: SpaceNode[] = []

interface MediaStreamPlayerProps {
  kind: 'audio' | 'video'
  initialUrl: string
  initialExpiresAt: string
  canDownload: boolean
  renewSession: () => Promise<PreviewSessionPayload>
}

function MediaStreamPlayer({
  kind,
  initialUrl,
  initialExpiresAt,
  canDownload,
  renewSession,
}: MediaStreamPlayerProps) {
  const mediaRef = useRef<HTMLAudioElement | HTMLVideoElement | null>(null)
  const pendingResumeRef = useRef<{ time: number; shouldPlay: boolean } | null>(null)
  const renewingRef = useRef(false)
  const errorAttemptsRef = useRef(0)

  const [streamUrl, setStreamUrl] = useState(initialUrl)
  const [expiresAt, setExpiresAt] = useState(initialExpiresAt)

  useEffect(() => {
    setStreamUrl(initialUrl)
    setExpiresAt(initialExpiresAt)
    errorAttemptsRef.current = 0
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
      setStreamUrl(resolveApiUrl(next.streamUrl))
      setExpiresAt(next.expiresAt)
    } catch {
      pendingResumeRef.current = null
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
    if (errorAttemptsRef.current >= 2) return
    errorAttemptsRef.current += 1
    void performRenewal()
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
  const openAcl = useDrawersStore((s) => s.openAcl)
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openShare = useDrawersStore((s) => s.openShare)
  const isBookmarked = useFavoritesStore((s) => s.isBookmarked(space.spaceId, node.nodeId))
  const toggleBookmark = useFavoritesStore((s) => s.toggleBookmark)
  const previewCfg = useSiteConfigStore((s) => s.config.preview)
  const promptStepUp = useStepUpStore((s) => s.promptStepUp)
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const parentKey = node.parentId || ROOT_KEY
  const siblingNodes = useTreeStore((s) => s.childrenByParent[parentKey] ?? EMPTY_SIBLINGS)
  const retention = useSpaceRetentionStatus(space.spaceId)

  const [loading, setLoading] = useState(true)
  const [session, setSession] = useState<PreviewSessionPayload | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [officeArtifact, setOfficeArtifact] = useState<PreviewArtifactStatus | null>(null)
  const [officeLoading, setOfficeLoading] = useState(false)
  const [officeTimedOut, setOfficeTimedOut] = useState(false)
  const [officeError, setOfficeError] = useState<string | null>(null)
  const pollStartedAtRef = useRef<number>(0)
  const officeAbortRef = useRef<AbortController | null>(null)

  const [tags, setTags] = useState<string[]>(node.tags ?? [])
  const [tagDraft, setTagDraft] = useState('')
  const [savingTags, setSavingTags] = useState(false)

  const canHistory = hasCapability(node.effectiveCapabilities, 'history_view')
  const canShare = hasCapability(node.effectiveCapabilities, 'share')
  const canManageAcl = hasCapability(node.effectiveCapabilities, 'manage_acl')
  const canEditTags = hasCapability(node.effectiveCapabilities, 'edit')

  useEffect(() => {
    setTags(node.tags ?? [])
  }, [node.nodeId, node.tags])

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    setOfficeArtifact(null)
    setOfficeTimedOut(false)
    setOfficeError(null)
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

  const isOffice = Boolean(
    session && isOfficeFile(node.name, session.mimeType, session.previewKind),
  )

  const checkOrTriggerOfficePreview = useCallback(
    async (force = false) => {
      if (!isOffice || !previewCfg.enabled) return
      officeAbortRef.current?.abort()
      const controller = new AbortController()
      officeAbortRef.current = controller
      pollStartedAtRef.current = Date.now()
      setOfficeLoading(true)
      setOfficeTimedOut(false)
      setOfficeError(null)
      try {
        const status = await previewAPI.triggerNodePreviewRender(
          space.spaceId,
          node.nodeId,
          force,
          controller.signal,
        )
        if (!controller.signal.aborted) {
          setOfficeArtifact(status)
        }
      } catch (err) {
        if (!controller.signal.aborted) {
          setOfficeError(mapApiError(err, t('viewer.officeRenderFailed')).message)
          setOfficeArtifact({ sourceSha256: '', status: 'failed', pageCount: 0 })
        }
      } finally {
        if (!controller.signal.aborted) {
          setOfficeLoading(false)
        }
      }
    },
    [isOffice, previewCfg.enabled, space.spaceId, node.nodeId, t],
  )

  useEffect(() => {
    if (!isOffice || !previewCfg.enabled) return
    void checkOrTriggerOfficePreview(false)
    return () => {
      officeAbortRef.current?.abort()
    }
  }, [isOffice, previewCfg.enabled, checkOrTriggerOfficePreview])

  // Poll while Office preview is pending/processing with dynamic timeout cap and AbortController
  useEffect(() => {
    if (
      !officeArtifact ||
      (officeArtifact.status !== 'pending' && officeArtifact.status !== 'processing')
    ) {
      return
    }
    const timeoutMs = Math.max(5, previewCfg.pollTimeoutSeconds || 120) * 1000
    const elapsed = Date.now() - (pollStartedAtRef.current || Date.now())
    if (elapsed >= timeoutMs) {
      setOfficeTimedOut(true)
      setOfficeArtifact((prev) =>
        prev ? { ...prev, status: 'failed', errorCode: 'timeout' } : prev,
      )
      return
    }

    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      const nowElapsed = Date.now() - (pollStartedAtRef.current || Date.now())
      if (nowElapsed >= timeoutMs) {
        setOfficeTimedOut(true)
        setOfficeArtifact((prev) =>
          prev ? { ...prev, status: 'failed', errorCode: 'timeout' } : prev,
        )
        return
      }
      void previewAPI
        .getNodePreviewStatus(space.spaceId, node.nodeId, controller.signal)
        .then((nextStatus) => {
          if (!controller.signal.aborted) {
            setOfficeArtifact(nextStatus)
          }
        })
        .catch((err) => {
          if (!controller.signal.aborted) {
            setOfficeError(mapApiError(err, t('viewer.officeRenderFailed')).message)
            setOfficeArtifact({ sourceSha256: '', status: 'failed', pageCount: 0 })
          }
        })
    }, 2000)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [officeArtifact, space.spaceId, node.nodeId, previewCfg.pollTimeoutSeconds, t])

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
          {(tags.length > 0 || canEditTags) && (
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
                  {canEditTags && (
                    <button
                      type="button"
                      disabled={savingTags}
                      onClick={() => void persistTags(tags.filter((x) => x !== tag))}
                      className="text-muted-foreground hover:text-destructive"
                      aria-label={`Remove ${tag}`}
                    >
                      <X className="size-3" />
                    </button>
                  )}
                </span>
              ))}
              {canEditTags && (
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
            onClick={() => void toggleBookmark(space.spaceId, node.nodeId, node.name, node.kind)}
          >
            <Star
              className={`size-4 ${isBookmarked ? 'fill-amber-400 text-amber-400' : ''}`}
            />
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
        </div>
      </div>

      <DocumentMetadataBar
        spaceId={space.spaceId}
        node={node}
        canEdit={canEditTags}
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
                />
              </Suspense>
            ) : isOffice ? (
              previewCfg.enabled ? (
                officeArtifact?.status === 'ready' && officeArtifact.pageCount > 0 ? (
                  <Suspense
                    fallback={
                      <div className="flex justify-center py-14">
                        <Loader2 className="size-5 animate-spin text-muted-foreground" />
                      </div>
                    }
                  >
                    <PdfCanvasViewer
                      title={node.name}
                      totalPagesOverride={officeArtifact.pageCount}
                      disableTextSelection={!session.canDownload}
                      getPageUrl={(page) =>
                        previewAPI.getNodePreviewPageUrl(space.spaceId, node.nodeId, page)
                      }
                    />
                  </Suspense>
                ) : officeLoading ||
                  officeArtifact?.status === 'pending' ||
                  officeArtifact?.status === 'processing' ? (
                  <div className="flex flex-col items-center justify-center gap-3 py-16 text-muted-foreground">
                    <Loader2 className="size-6 animate-spin text-primary" />
                    <p className="text-sm">{t('viewer.officeConverting')}</p>
                  </div>
                ) : (
                  <div
                    className="flex flex-col items-center justify-center gap-3 py-16 text-center"
                    data-testid="office-preview-failed"
                  >
                    <FileIcon className="size-12 text-muted-foreground/50" />
                    <p className="text-sm font-medium">
                      {officeTimedOut
                        ? t('viewer.officeTimeout')
                        : officeError || t('viewer.officeRenderFailed')}
                    </p>
                    <div className="flex gap-2">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => void checkOrTriggerOfficePreview(true)}
                        className="gap-1.5"
                        data-testid="office-preview-retry-btn"
                      >
                        <RefreshCw className="size-3.5" />
                        {t('viewer.officeRetryRender')}
                      </Button>
                      {session.canDownload && (
                        <Button
                          size="sm"
                          onClick={() => void handleDownload()}
                          className="gap-1.5"
                        >
                          <Download className="size-4" />
                          <span>{t('viewer.download')}</span>
                        </Button>
                      )}
                    </div>
                  </div>
                )
              ) : (
                <div className="flex flex-col items-center justify-center gap-3 py-16 text-center">
                  <FileIcon className="size-12 text-muted-foreground/50" />
                  <p className="text-sm font-medium">{t('viewer.officeUnavailable')}</p>
                  {session.canDownload && (
                    <Button size="sm" onClick={() => void handleDownload()} className="gap-1.5">
                      <Download className="size-4" />
                      <span>{t('viewer.download')}</span>
                    </Button>
                  )}
                </div>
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
              />
            ) : isVideoFile(node.name, session.mimeType, session.previewKind) ? (
              <MediaStreamPlayer
                kind="video"
                initialUrl={streamUrl}
                initialExpiresAt={session.expiresAt}
                canDownload={session.canDownload}
                renewSession={renewCurrentSession}
              />
            ) : (
              <div className="flex flex-col items-center justify-center gap-3 py-16 text-center">
                <FileIcon className="size-12 text-muted-foreground/50" />
                <p className="text-sm font-medium">{t('viewer.binaryPreviewHint')}</p>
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
    </div>
  )
}
