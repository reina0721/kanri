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
} from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { LockBadgeBar } from '@/features/collab/LockBadgeBar'
import { BacklinksPanel } from '@/features/links/BacklinksPanel'
import { BinaryFilePassport } from '@/features/preview/BinaryFilePassport'
import type { EpubChapterItem } from '@/features/preview/EpubBookViewer'
import { ImageLightbox, type LightboxGalleryItem } from '@/features/preview/ImageLightbox'
import { MediaStudioPlayer, type MediaMetadataSnapshot } from '@/features/preview/MediaStudioPlayer'
import type { PdfOutlineEntry } from '@/features/preview/PdfCanvasViewer'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import { uploadAsset } from '@/lib/api/assets'
import { resolveApiUrl } from '@/lib/api/client'
import { convertDocxArrayBufferToMarkdown } from '@/lib/office/docxConverter'
import * as bitableAPI from '@/lib/api/bitable'
import * as commentsAPI from '@/lib/api/comments'
import { isStepUpRequiredError, mapApiError } from '@/lib/api/errors'
import * as linksAPI from '@/lib/api/links'
import * as nodesAPI from '@/lib/api/nodes'
import * as previewAPI from '@/lib/api/preview'
import * as recentAPI from '@/lib/api/recent'
import type {
  BreadcrumbItem,
  DocumentMeta,
  NodeLink,
  PreviewArtifactStatus,
  PreviewSessionPayload,
  Space,
  SpaceNode,
} from '@kanri/contracts-sdk'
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
import { toContentWidth } from '@/lib/contentWidth'
import { classifyFileTaxonomy } from '@/lib/fileTaxonomy'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { useDrawersStore } from '@/stores/drawers'
import { useFavoritesStore } from '@/stores/favorites'
import { isLockActive, useLocksStore } from '@/stores/locks'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useStepUpStore } from '@/stores/stepUp'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { useUserSettingsStore } from '@/stores/userSettings'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Download,
  History,
  Info,
  Loader2,
  MessageSquare,
  MoreHorizontal,
  Plus,
  Share2,
  Shield,
  Sparkles,
  Star,
  Table2,
  Tag,
  Trash2,
  X,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { RequestAccessInlineButton } from '@/features/access/RequestAccessInlinePopover'
import { BreadcrumbsBar } from './BreadcrumbsBar'
import { DocumentMetadataBar } from './DocumentMetadataBar'
import {
  FileCategoryBadge,
  FileTypeIcon,
  WikiContextBar,
  WikiRightRailPortal,
  WikiSiblingFooter,
  WikiStageContainer,
  WikiWidthToggle,
  type WikiInspectorSpec,
  type WikiRightRailOutlineItem,
} from './WikiStageShell'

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
const EMPTY_LINKS: NodeLink[] = []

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
  const authenticated = useSessionStore((s) => Boolean(s.profile?.accountId))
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

  const widthByCategory = useUserSettingsStore((s) => s.widthByCategory)
  const setCategoryContentWidth = useUserSettingsStore((s) => s.setCategoryContentWidth)

  const [loading, setLoading] = useState(true)
  const [session, setSession] = useState<PreviewSessionPayload | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [officeArtifact, setOfficeArtifact] = useState<PreviewArtifactStatus | null>(null)
  const [exportingPdf, setExportingPdf] = useState(false)
  const [tagInputOpen, setTagInputOpen] = useState(false)
  const [convertingToNative, setConvertingToNative] = useState(false)

  // Dynamic outline & live telemetry reported by embedded rich viewers for the right rail
  const [pdfOutline, setPdfOutline] = useState<PdfOutlineEntry[]>([])
  const [pdfPageCount, setPdfPageCount] = useState<number>(0)
  const [epubChapters, setEpubChapters] = useState<EpubChapterItem[]>([])
  const [imageDims, setImageDims] = useState<{ width: number; height: number } | null>(null)
  const [mediaMeta, setMediaMeta] = useState<MediaMetadataSnapshot | null>(null)
  const [zipStats, setZipStats] = useState<{ fileCount: number; totalUncompressed: number } | null>(null)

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

  const backlinksQ = useQuery({
    queryKey: ['node-backlinks', space.spaceId, node.nodeId],
    queryFn: ({ signal }) => linksAPI.listNodeBacklinks(space.spaceId, node.nodeId, signal),
    enabled: Boolean(space.spaceId && node.nodeId),
    staleTime: 30_000,
    retry: false,
  })
  const backlinks = backlinksQ.data ?? EMPTY_LINKS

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
    setPdfOutline([])
    setPdfPageCount(0)
    setEpubChapters([])
    setImageDims(null)
    setMediaMeta(null)
    setZipStats(null)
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
  const rawStreamUrl = session?.rawStreamUrl ? resolveApiUrl(session.rawStreamUrl) : ''
  const effectiveMime = session?.mimeType || node.mimeType || 'application/octet-stream'

  const canCreateSibling = hasCapability(space.effectiveCapabilities, 'create')
  const isDocxUpgradeable = /\.docx$/i.test(node.name) && canCreateSibling && Boolean(streamUrl)
  const isSheetUpgradeable = /\.(xlsx|csv)$/i.test(node.name) && canCreateSibling

  const handleConvertDocxToCloudDoc = async () => {
    const fetchUrl = rawStreamUrl || streamUrl
    if (!fetchUrl) return
    setConvertingToNative(true)
    try {
      const resp = await fetch(fetchUrl, { credentials: 'include' })
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`)
      const buf = await resp.arrayBuffer()
      const markdown = await convertDocxArrayBufferToMarkdown(buf, {
        uploadImage: async (imgFile) => {
          const uploaded = await uploadAsset(
            { spaceId: space.spaceId, parentId: node.parentId },
            imgFile,
          )
          return uploaded.file || null
        },
      })
      const baseName = node.name.replace(/\.docx$/i, '')
      const created = await nodesAPI.createFile(space.spaceId, {
        parentId: node.parentId,
        name: `${baseName}.md`,
        content: markdown,
        mimeType: 'text/markdown',
        changeNote: `Converted from ${node.name}`,
      })
      toast.success(t('feishuDoc.convertedToCloudDocToast'))
      navigate(`/s/${space.spaceId}/node/${created.nodeId}?mode=edit`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setConvertingToNative(false)
    }
  }

  const handleConvertSheetToBitable = async () => {
    setConvertingToNative(true)
    try {
      const baseName = node.name.replace(/\.(xlsx|csv)$/i, '')
      const created = await nodesAPI.createFile(space.spaceId, {
        parentId: node.parentId,
        name: `${baseName}.kbase`,
        content: JSON.stringify({ format: 'kanri.bitable.v1', sourceNodeId: node.nodeId }),
        mimeType: 'application/vnd.kanri.bitable+json',
        changeNote: `Created Kanri Base from ${node.name}`,
      })
      const fetchUrl = rawStreamUrl || streamUrl
      if (fetchUrl) {
        const resp = await fetch(fetchUrl, { credentials: 'include' })
        if (resp.ok) {
          if (/\.xlsx$/i.test(node.name)) {
            const buf = await resp.arrayBuffer()
            const bytes = new Uint8Array(buf)
            let binary = ''
            const chunk = 0x8000
            for (let i = 0; i < bytes.length; i += chunk) {
              binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
            }
            await bitableAPI.importBitableSpreadsheet(space.spaceId, created.nodeId, {
              tableName: baseName,
              fileName: node.name,
              contentBase64: btoa(binary),
            })
          } else {
            await bitableAPI.importBitableSpreadsheet(space.spaceId, created.nodeId, {
              tableName: baseName,
              fileName: node.name,
              csvText: await resp.text(),
            })
          }
        }
      }
      toast.success(t('feishuDoc.convertedToBitableToast'))
      navigate(`/s/${space.spaceId}/node/${created.nodeId}`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setConvertingToNative(false)
    }
  }

  const fileTaxonomy = useMemo(
    () => classifyFileTaxonomy(node.name, effectiveMime, session?.previewKind ?? node.previewKind),
    [node.name, effectiveMime, session?.previewKind, node.previewKind],
  )

  const effectiveWidth = useMemo(() => {
    const stored = widthByCategory[fileTaxonomy.category]
    return stored ? toContentWidth(stored) : fileTaxonomy.defaultWidth
  }, [widthByCategory, fileTaxonomy.category, fileTaxonomy.defaultWidth])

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

  const handlePdfOutlineChange = useCallback((entries: PdfOutlineEntry[], numPages: number) => {
    setPdfOutline(entries)
    setPdfPageCount(numPages)
  }, [])

  const isOffice = Boolean(
    session && isOfficeFile(node.name, session.mimeType, session.previewKind),
  )
  const isPdf = Boolean(
    session && isPdfFile(node.name, session.mimeType, session.previewKind),
  )
  const isImmersiveStage = isOffice || isPdf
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

  // Build dynamic right-rail outline items from active viewer
  const rightRailOutline = useMemo<WikiRightRailOutlineItem[]>(() => {
    if (pdfOutline.length > 0) {
      return pdfOutline.map((item, idx) => ({
        id: `pdf-outline-${idx}`,
        label: item.title,
        level: item.level,
        badge: item.page ? `p.${item.page}` : undefined,
        onSelect: item.onSelect,
      }))
    }
    if (epubChapters.length > 0) {
      return epubChapters.map((ch) => ({
        id: `epub-${ch.id}`,
        label: ch.label,
        level: ch.level,
        active: ch.active,
        onSelect: ch.onSelect,
      }))
    }
    return []
  }, [pdfOutline, epubChapters])

  const inspectorSpecs = useMemo<WikiInspectorSpec[]>(() => {
    const specs: WikiInspectorSpec[] = [
      { label: t('viewer.docInfoFormat'), value: fileTaxonomy.badge, mono: true },
      { label: t('viewer.docInfoMime'), value: effectiveMime, mono: true },
    ]
    if (node.sizeBytes !== undefined) {
      specs.push({
        label: t('viewer.docInfoSize'),
        value: formatBytes(node.sizeBytes),
        mono: true,
      })
    }
    if (node.currentVersionNo) {
      specs.push({
        label: t('viewer.docInfoVersion'),
        value: `v${node.currentVersionNo}`,
        mono: true,
      })
    }
    if (imageDims) {
      specs.push({
        label: t('viewer.docInfoDimensions'),
        value: `${imageDims.width} × ${imageDims.height}`,
        mono: true,
      })
    }
    if (mediaMeta?.videoWidth && mediaMeta?.videoHeight) {
      specs.push({
        label: t('viewer.docInfoDimensions'),
        value: `${mediaMeta.videoWidth} × ${mediaMeta.videoHeight}`,
        mono: true,
      })
    }
    if (mediaMeta?.durationSec && mediaMeta.durationSec > 0) {
      const total = Math.round(mediaMeta.durationSec)
      const mins = Math.floor(total / 60)
      const secs = total % 60
      specs.push({
        label: t('viewer.docInfoDuration'),
        value: `${mins}:${String(secs).padStart(2, '0')}`,
        mono: true,
      })
    }
    const pages = pdfPageCount || officeArtifact?.pageCount || docMeta?.pageCount
    if (pages && pages > 0) {
      specs.push({ label: t('viewer.docInfoPages'), value: String(pages), mono: true })
    }
    if (zipStats) {
      specs.push({
        label: t('viewer.docInfoEntries'),
        value: `${zipStats.fileCount} (${formatBytes(zipStats.totalUncompressed)})`,
        mono: true,
      })
    }
    if (officeArtifact?.converterEngine) {
      specs.push({
        label: t('viewer.docInfoEngine'),
        value: officeArtifact.converterEngine,
        mono: true,
      })
    }
    const sha = officeArtifact?.sourceSha256 || node.blobHash
    if (sha) {
      specs.push({
        label: 'SHA-256',
        value: `${sha.slice(0, 12)}…`,
        mono: true,
        copyValue: sha,
      })
    }
    return specs
  }, [
    t,
    fileTaxonomy.badge,
    effectiveMime,
    node.sizeBytes,
    node.currentVersionNo,
    node.blobHash,
    imageDims,
    mediaMeta,
    pdfPageCount,
    officeArtifact,
    docMeta?.pageCount,
    zipStats,
  ])

  return (
    <WikiStageContainer width={effectiveWidth}>
      <WikiRightRailPortal
        spaceId={space.spaceId}
        outlineTitle={
          epubChapters.length > 0 ? t('viewer.epubChapters') : t('viewer.onThisPage')
        }
        outlineItems={rightRailOutline}
        inspectorSpecs={inspectorSpecs}
        backlinks={backlinks}
        backlinksLoading={backlinksQ.isLoading}
      />

      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

      {/* Unified Calm Editorial Header — sleek compact bar for immersive Office/PDF stages */}
      <header
        className={
          isImmersiveStage
            ? 'space-y-2 border-b border-border/60 pb-3'
            : 'space-y-3 border-b border-border/60 pb-5'
        }
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0 flex-1 space-y-1.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <span
                className={
                  isImmersiveStage
                    ? 'flex h-7 w-7 shrink-0 items-center justify-center rounded-lg border border-border/70 bg-surface'
                    : 'flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-border/70 bg-muted/40'
                }
              >
                <FileTypeIcon
                  name={node.name}
                  mimeType={effectiveMime}
                  previewKind={session?.previewKind ?? node.previewKind}
                  className={isImmersiveStage ? 'size-4' : 'size-5'}
                />
              </span>
              <h1
                className={
                  isImmersiveStage
                    ? 'break-words text-lg font-semibold tracking-tight text-foreground sm:text-xl'
                    : 'break-words text-2xl font-bold tracking-tight text-foreground sm:text-[30px]'
                }
                title={node.name}
              >
                {node.name}
              </h1>
              <FileCategoryBadge
                name={node.name}
                mimeType={effectiveMime}
                previewKind={session?.previewKind ?? node.previewKind}
              />
            </div>

            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground tabular-nums">
              {node.currentVersionNo ? (
                <span className="rounded-full bg-muted-surface px-2 py-0.5 font-medium">
                  {t('viewer.versionTag', { version: node.currentVersionNo })}
                </span>
              ) : null}
              {node.sizeBytes !== undefined && <span>{formatBytes(node.sizeBytes)}</span>}
              {session && !session.canDownload && (
                <span
                  className="rounded-full bg-amber-500/15 px-2 py-0.5 font-medium text-amber-800 dark:text-amber-200"
                  data-testid="preview-only-badge"
                >
                  {t('viewer.previewOnlyBadge')}
                </span>
              )}
              <RetentionBadges status={retention.status} />
            </div>

            {!isImmersiveStage && (tags.length > 0 || canEdit) && (
              <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
                <Tag className="size-3.5 text-muted-foreground" />
                {tags.map((tag) => (
                  <span
                    key={tag}
                    className="inline-flex items-center gap-1 rounded-full bg-muted/70 px-2 py-0.5 text-xs"
                  >
                    <button
                      type="button"
                      onClick={() => navigate(`/tags?tag=${encodeURIComponent(tag)}`)}
                      className="transition-colors hover:text-primary"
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
                {canEdit &&
                  (tagInputOpen ? (
                    <Input
                      value={tagDraft}
                      onChange={(e) => setTagDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Escape') {
                          setTagInputOpen(false)
                          return
                        }
                        handleAddTag(e)
                      }}
                      onBlur={() => {
                        if (!tagDraft.trim()) setTagInputOpen(false)
                      }}
                      placeholder={t('viewer.addTagPlaceholder')}
                      disabled={savingTags}
                      autoFocus
                      className="h-6 w-36 px-2 text-xs"
                    />
                  ) : (
                    <button
                      type="button"
                      onClick={() => setTagInputOpen(true)}
                      className="inline-flex items-center gap-1 rounded-full border border-dashed border-border/80 px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:border-primary/50 hover:text-foreground"
                    >
                      <Plus className="size-3" />
                      <span>{t('viewer.addTagPlaceholder')}</span>
                    </button>
                  ))}
              </div>
            )}
          </div>

          {/* Primary Action + Clean Overflow Menu (matches DocumentView hierarchy) */}
          <div className="flex shrink-0 flex-wrap items-center gap-1.5 print:hidden">
            <Button
              size="sm"
              variant="ghost"
              title={isBookmarked ? t('viewer.unstar') : t('viewer.star')}
              aria-label={isBookmarked ? t('viewer.unstar') : t('viewer.star')}
              onClick={() =>
                void toggleBookmark(
                  space.spaceId,
                  node.nodeId,
                  node.name,
                  node.kind === 'folder' ? 'folder' : 'file',
                )
              }
              data-testid="file-star-btn"
            >
              <Star
                className={`size-4 ${isBookmarked ? 'fill-amber-400 text-amber-400' : ''}`}
              />
            </Button>
            <WikiWidthToggle
              width={effectiveWidth}
              onChange={(next) => setCategoryContentWidth(fileTaxonomy.category, next)}
            />
            {isDocxUpgradeable && (
              <Button
                size="sm"
                variant="outline"
                disabled={convertingToNative}
                onClick={() => void handleConvertDocxToCloudDoc()}
                className="gap-1.5 border-primary/40 text-primary hover:bg-primary/10"
                data-testid="convert-docx-to-cloud-doc-btn"
              >
                {convertingToNative ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Sparkles className="size-3.5" />
                )}
                <span>{t('feishuDoc.convertToCloudDoc')}</span>
              </Button>
            )}
            {isSheetUpgradeable && (
              <Button
                size="sm"
                variant="outline"
                disabled={convertingToNative}
                onClick={() => void handleConvertSheetToBitable()}
                className="gap-1.5 border-indigo-500/40 text-indigo-600 hover:bg-indigo-500/10 dark:text-indigo-400"
                data-testid="convert-sheet-to-bitable-btn"
              >
                {convertingToNative ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Table2 className="size-3.5" />
                )}
                <span>{t('feishuDoc.convertToBitable')}</span>
              </Button>
            )}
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
                <span className="hidden sm:inline">{t('comments.buttonLabel')}</span>
                {openCommentsCount > 0 ? (
                  <span className="rounded-full bg-primary/15 px-1.5 py-0.2 text-[10px] font-semibold tabular-nums text-primary">
                    {openCommentsCount}
                  </span>
                ) : null}
              </Button>
            )}
            {!canDownload && authenticated && (
              <RequestAccessInlineButton
                spaceId={space.spaceId}
                nodeId={node.nodeId}
                targetName={node.name}
                defaultTier="download"
                testId="file-request-download-btn"
              />
            )}
            {canShare && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => openShare(space.spaceId, node)}
                className="gap-1.5"
                data-testid="file-share-btn"
              >
                <Share2 className="size-3.5" />
                <span className="hidden sm:inline">{t('tree.share')}</span>
              </Button>
            )}

            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  size="sm"
                  variant="outline"
                  className="h-8 w-8 p-0"
                  aria-label={t('common.actions')}
                  data-testid="file-more-actions-btn"
                >
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-52">
                <DropdownMenuItem
                  className="cursor-pointer gap-2"
                  onClick={() => void handleOpenDocInfo()}
                  data-testid="file-info-btn"
                >
                  <Info className="size-3.5" />
                  <span>{t('viewer.docInfo')}</span>
                </DropdownMenuItem>
                {canHistory && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openHistory(space.spaceId, node, 'versions')}
                  >
                    <History className="size-3.5" />
                    <span>{t('tree.history')}</span>
                  </DropdownMenuItem>
                )}
                {canManageAcl && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openAcl(space.spaceId, node)}
                  >
                    <Shield className="size-3.5" />
                    <span>{t('tree.permissions')}</span>
                  </DropdownMenuItem>
                )}
                {canDelete && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      disabled={deleting || retention.isDeleteProtected}
                      title={retention.isDeleteProtected ? t('retention.deleteDisabledTip') : undefined}
                      className="cursor-pointer gap-2 text-destructive focus:text-destructive"
                      onClick={() => setDeleteOpen(true)}
                      data-testid="file-delete-btn"
                    >
                      <Trash2 className="size-3.5" />
                      <span>{t('common.delete')}</span>
                    </DropdownMenuItem>
                  </>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
      </header>

      {locksEnabled && activeLock && (
        <LockBadgeBar
          spaceId={space.spaceId}
          nodeId={node.nodeId}
          canEdit={canEdit}
          canManageAcl={canManageAcl}
        />
      )}

      {/* Collapsible Context & Governance Bar (omitted above immersive Office/PDF stages to eliminate chrome stacking) */}
      {!isImmersiveStage && (
        <WikiContextBar
          space={space}
          node={node}
          siblings={siblingNodes}
          specs={inspectorSpecs}
          metadataContent={
            <DocumentMetadataBar
              spaceId={space.spaceId}
              node={node}
              canEdit={canEdit}
              onNodeUpdated={(updated) => onNodeUpdated?.(updated)}
            />
          }
        />
      )}

      {/* Primary Content Stage — zero redundant double-card wrapper */}
      {loading ? (
        <div className="flex min-h-[42vh] items-center justify-center text-muted-foreground">
          <Loader2 className="size-6 animate-spin" />
        </div>
      ) : error || !session ? (
        <div className="rounded-xl border border-destructive/30 bg-destructive/5 p-12 text-center text-sm text-destructive">
          {error || t('common.unknownError')}
        </div>
      ) : (
        <WatermarkShield
          enabled={session.watermarkEnabled}
          watermarkText={session.watermarkText}
          disableDownload={!session.canDownload}
        >
          <div className="w-full" data-testid="file-preview-stage">
            {isImageFile(node.name, session.mimeType, session.previewKind) ? (
              <ImageLightbox
                src={streamUrl}
                alt={node.name}
                sizeBytes={node.sizeBytes}
                gallery={siblingGallery?.items}
                initialIndex={siblingGallery?.initialIndex}
                onDimensionsChange={setImageDims}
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
                  <div className="flex min-h-[42vh] items-center justify-center">
                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                  </div>
                }
              >
                <PdfCanvasViewer
                  src={streamUrl}
                  title={node.name}
                  disableTextSelection={!session.canDownload}
                  initialSearchQuery={initialSearchQuery}
                  defaultViewMode="continuous"
                  onOutlineChange={handlePdfOutlineChange}
                />
              </Suspense>
            ) : isOffice ? (
              <Suspense
                fallback={
                  <div className="flex min-h-[42vh] items-center justify-center">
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
                  rawStreamUrl={
                    session.rawStreamUrl ? resolveApiUrl(session.rawStreamUrl) : undefined
                  }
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
                  onOutlineChange={handlePdfOutlineChange}
                />
              </Suspense>
            ) : isEmail ? (
              !formatAllowed ? (
                <BinaryFilePassport
                  node={node}
                  mimeType={effectiveMime}
                  hintText={t('viewer.officeErrorFormatDisabled')}
                  canDownload={session.canDownload}
                  onDownload={session.canDownload ? () => void handleDownload() : undefined}
                  policyBlocked
                />
              ) : (
                <Suspense
                  fallback={
                    <div className="flex min-h-[42vh] items-center justify-center">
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
                <BinaryFilePassport
                  node={node}
                  mimeType={effectiveMime}
                  hintText={t('viewer.officeErrorFormatDisabled')}
                  canDownload={session.canDownload}
                  onDownload={session.canDownload ? () => void handleDownload() : undefined}
                  policyBlocked
                />
              ) : (
                <Suspense
                  fallback={
                    <div className="flex min-h-[42vh] items-center justify-center">
                      <Loader2 className="size-5 animate-spin text-muted-foreground" />
                    </div>
                  }
                >
                  <EpubBookViewer
                    src={streamUrl}
                    title={node.name}
                    disableTextSelection={!session.canDownload}
                    onChaptersChange={setEpubChapters}
                  />
                </Suspense>
              )
            ) : isZipFile(session.mimeType, node.name) ? (
              <Suspense
                fallback={
                  <div className="flex min-h-[42vh] items-center justify-center">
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
                  onStatsChange={setZipStats}
                />
              </Suspense>
            ) : isAudioFile(node.name, session.mimeType, session.previewKind) ? (
              <MediaStudioPlayer
                kind="audio"
                title={node.name}
                mimeType={effectiveMime}
                sizeBytes={node.sizeBytes ?? session.sizeBytes}
                initialUrl={streamUrl}
                initialExpiresAt={session.expiresAt}
                canDownload={session.canDownload}
                renewSession={renewCurrentSession}
                onDownload={session.canDownload ? () => void handleDownload() : undefined}
                onMetadataLoaded={setMediaMeta}
              />
            ) : isVideoFile(node.name, session.mimeType, session.previewKind) ? (
              <MediaStudioPlayer
                kind="video"
                title={node.name}
                mimeType={effectiveMime}
                sizeBytes={node.sizeBytes ?? session.sizeBytes}
                initialUrl={streamUrl}
                initialExpiresAt={session.expiresAt}
                canDownload={session.canDownload}
                renewSession={renewCurrentSession}
                onDownload={session.canDownload ? () => void handleDownload() : undefined}
                onMetadataLoaded={setMediaMeta}
              />
            ) : (
              <BinaryFilePassport
                node={node}
                mimeType={effectiveMime}
                hintText={
                  isUnrenderableImageFile(node.name, session.mimeType)
                    ? t('viewer.unrenderableImageHint')
                    : t('viewer.binaryPreviewHint')
                }
                canDownload={session.canDownload}
                onDownload={session.canDownload ? () => void handleDownload() : undefined}
              />
            )}
          </div>
        </WatermarkShield>
      )}

      <WikiSiblingFooter
        spaceId={space.spaceId}
        currentNodeId={node.nodeId}
        siblings={siblingNodes}
      />

      <BacklinksPanel
        inline
        currentSpaceId={space.spaceId}
        backlinks={backlinks}
        loading={backlinksQ.isLoading}
      />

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
              <dd className="font-mono break-all">{effectiveMime}</dd>
              {node.sizeBytes !== undefined && (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoSize')}</dt>
                  <dd>{formatBytes(node.sizeBytes)}</dd>
                </>
              )}
              {node.currentVersionNo ? (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoVersion')}</dt>
                  <dd>v{node.currentVersionNo}</dd>
                </>
              ) : null}
              {(docMeta?.pageCount || officeArtifact?.pageCount || pdfPageCount) ? (
                <>
                  <dt className="text-muted-foreground">{t('viewer.docInfoPages')}</dt>
                  <dd>{docMeta?.pageCount || officeArtifact?.pageCount || pdfPageCount}</dd>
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
    </WikiStageContainer>
  )
}
