import { useStepUpStore } from '@/stores/stepUp'
import { markLocalSpaceMutation, useRealtimeStore } from '@/stores/realtime'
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
import { SubmitApprovalModal } from '@/features/approvals/SubmitApprovalModal'
import { RequestAccessInlineButton } from '@/features/access/RequestAccessInlinePopover'
import { MarginCommentRail } from '@/features/comments/MarginCommentRail'
import { CollabPresenceBar } from '@/features/collab/CollabPresenceBar'
import { LockBadgeBar } from '@/features/collab/LockBadgeBar'
import type { CollabStatusSnapshot, KanriYjsProvider } from '@/features/collab/yjsProvider'
import {
  extractCollabDocumentContent,
  readCollabPageFrontmatter,
  resolveCollabDocumentMode,
  serializeCollabPageDoc,
} from './collabDocumentMode'
import { ConflictMergeModal } from '@/features/editor/ConflictMergeModal'
import {
  resolveAvailableEditModes,
  resolveDefaultEditView,
  resolveStructuredConfigFormat,
  resolveVisualEditorFamily,
  supportsSplitPreview,
} from '@/features/editor/editorCapabilities'
import { EditorSessionBar } from '@/features/editor/EditorSessionBar'
import { resolveEditorLanguage } from '@/features/editor/languageRegistry'
import type { MarkdownEditorRef } from '@/features/editor/MarkdownEditor'
import { useExternalUnloadBlocker } from '@/features/editor/useExternalUnloadBlocker'
import type { VisualEditorHandle } from '@/features/editor/visualEditorTypes'
import { BacklinksPanel } from '@/features/links/BacklinksPanel'
import { extractTocEntries, type TocEntry } from '@/features/preview/extractTocEntries'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { DocumentReactionsBar } from '@/features/interactions/DocumentReactionsBar'
import { TrackChangesSuggestionsPanel } from '@/features/interactions/TrackChangesSuggestionsPanel'
import { MindNotesView } from '@/features/preview/MindNotesView'
import { syncDocTasks } from '@/lib/api/tasks'
import { exportMarkdownToDocxBlob } from '@/lib/office/docxConverter'
import { StructuredTextPreview, type StructuredTextPreviewHandle } from '@/features/preview/StructuredTextPreview'
import { extractStructuredOutline } from '@/features/preview/extractStructuredOutline'
import { TocSidePanel } from '@/features/preview/TocSidePanel'
import { useHeadingsSection } from '@/features/preview/useHeadingsSection'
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
import { classifyFileTaxonomy } from '@/lib/fileTaxonomy'
import { formatBytes } from '@/lib/config'
import { toContentWidth } from '@/lib/contentWidth'
import { ROOT_KEY } from '@/stores/tree'
import { buildWikiTitleIndex, preprocessWikilinks } from '@/lib/preprocessWikilinks'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import { clearLocalDraft, loadLocalDraft, saveLocalDraft, type LocalDraftRecord } from '@/lib/draftStorage'
import { scrollToSearchQuery } from '@/lib/scrollToSearchQuery'
import {
  computeReadingStats,
  formatWikiDisplayTitle,
  parseWikiFrontmatter,
} from '@/lib/wikiFrontmatter'
import * as aiAPI from '@/lib/api/ai'
import { KanriApiError, resolveApiUrl } from '@/lib/api/client'
import * as commentsAPI from '@/lib/api/comments'
import {
  isApprovalRequiredError,
  isConflictError,
  isStepUpRequiredError,
  mapApiError,
} from '@/lib/api/errors'
import * as linksAPI from '@/lib/api/links'
import * as nodesAPI from '@/lib/api/nodes'
import * as recentAPI from '@/lib/api/recent'
import * as offlineCache from '@/lib/offlineCache'
import type { BreadcrumbItem, NodeLink, Space, SpaceNode, TextContentPayload } from '@kanri/contracts-sdk'
import { hasCapability, isMarkdownFile } from '@/lib/capabilities'
import {
  exportDocumentPdf,
  exportPureMarkdown,
  exportStandaloneHtml,
  printDocument,
} from '@/lib/documentExport'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { sanitizeFilename } from '@/lib/windowsFilename'
import { useDrawersStore } from '@/stores/drawers'
import { useEditorStore } from '@/stores/editor'
import { useFavoritesStore } from '@/stores/favorites'
import { useLayoutPortalsStore } from '@/stores/layoutPortals'
import { isLockActive, useLocksStore } from '@/stores/locks'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useTreeStore } from '@/stores/tree'
import { useUserSettingsStore, type EditorMode } from '@/stores/userSettings'
import { useDebounce } from '@/lib/useDebounce'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  CheckSquare,
  Clock,
  Download,
  Edit3,
  FileCode2,
  FileDown,
  FileText,
  History,
  ListTree,
  Loader2,
  MessageSquare,
  MessageSquarePlus,
  MoreHorizontal,
  Plus,
  Printer,
  Share2,
  Shield,
  Star,
  Tag,
  Trash2,
  WifiOff,
  X,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { BreadcrumbsBar } from './BreadcrumbsBar'
import { DocumentMetadataBar } from './DocumentMetadataBar'

const MarkdownEditor = lazy(() => import('@/features/editor/MarkdownEditor'))
const WysiwygMarkdownEditor = lazy(() => import('@/features/editor/WysiwygMarkdownEditor'))
const TabularVisualEditor = lazy(() => import('@/features/editor/tabular/TabularVisualEditor'))
const StructuredConfigVisualEditor = lazy(
  () => import('@/features/editor/config/StructuredConfigVisualEditor'),
)
const IgnoreRulesVisualEditor = lazy(
  () => import('@/features/editor/ignore/IgnoreRulesVisualEditor'),
)

const EMPTY_LINKS: NodeLink[] = []
const EMPTY_SIBLINGS: SpaceNode[] = []

function DocumentTocDesktopPanel({ entries }: { entries: TocEntry[] }) {
  const headingsSection = useHeadingsSection(entries)
  const sections = useMemo(() => [headingsSection], [headingsSection])
  return <TocSidePanel sections={sections} />
}

function DocumentMobileTocDrawerPanel({
  entries,
  onSelect,
}: {
  entries: TocEntry[]
  onSelect: () => void
}) {
  const headingsSection = useHeadingsSection(entries)
  const sections = useMemo(() => [headingsSection], [headingsSection])
  return <TocSidePanel sections={sections} forceExpanded onItemSelect={onSelect} />
}

interface DocumentViewProps {
  space: Space
  node: SpaceNode
  breadcrumbs: BreadcrumbItem[]
  onNodeUpdated: (updated: SpaceNode) => void
}

export function DocumentView({
  space,
  node,
  breadcrumbs,
  onNodeUpdated,
}: DocumentViewProps) {
  const { t } = useTranslation('kanri')
  const { t: tCommon } = useTranslation('common')
  const { t: tEditor } = useTranslation('editor')
  const [searchParams, setSearchParams] = useSearchParams()
  const navigate = useNavigate()
  const editorRef = useRef<MarkdownEditorRef | null>(null)

  const upsertNode = useTreeStore((s) => s.upsertNode)
  const removeNode = useTreeStore((s) => s.removeNode)
  const openAcl = useDrawersStore((s) => s.openAcl)
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openShare = useDrawersStore((s) => s.openShare)
  const openApprovals = useDrawersStore((s) => s.openApprovals)
  const openComments = useDrawersStore((s) => s.openComments)
  const isBookmarked = useFavoritesStore((s) => s.isBookmarked(space.spaceId, node.nodeId))
  const toggleBookmark = useFavoritesStore((s) => s.toggleBookmark)
  const promptStepUp = useStepUpStore((s) => s.promptStepUp)
  const profile = useSessionStore((s) => s.profile)
  const authenticated = Boolean(profile?.accountId)
  const setEditorLayoutKind = useLayoutPortalsStore((s) => s.setEditorLayoutKind)
  const approvalsEnabled = useSiteConfigStore((s) => s.config.features.approvalsEnabled)
  const commentsEnabled = useSiteConfigStore((s) => s.config.features.commentsEnabled)
  const locksEnabled = useSiteConfigStore((s) => s.config.features.locksEnabled)
  const collabEnabled = useSiteConfigStore((s) => s.config.features.collabEnabled)
  const mobileOfflineCacheEnabled = useSiteConfigStore((s) =>
    Boolean(s.config.features.mobileOfflineCacheEnabled),
  )
  const editorAiEnabled = useSiteConfigStore(
    (s) => Boolean(s.config.ai?.enabled && s.config.ai?.editorAssistEnabled),
  )
  const rawNodeLock = useLocksStore(
    (s) => s.locksBySpace[space.spaceId]?.[node.nodeId] ?? null,
  )
  const activeLock = locksEnabled && isLockActive(rawNodeLock) ? rawNodeLock : null
  const isExclusivelyLockedByOther = Boolean(
    activeLock &&
      activeLock.kind === 'exclusive' &&
      activeLock.holderId &&
      activeLock.holderId !== profile?.accountId,
  )
  const retention = useSpaceRetentionStatus(space.spaceId)
  const queryClient = useQueryClient()
  const previewContainerRef = useRef<HTMLDivElement | null>(null)
  const handledCommentLinkRef = useRef<string | null>(null)
  const lastLocallySavedVersionRef = useRef<{ nodeId: string; versionNo: number } | null>(null)
  const mountedNodeKeyRef = useRef<string>(`${space.spaceId}:${node.nodeId}`)

  useEffect(() => {
    mountedNodeKeyRef.current = `${space.spaceId}:${node.nodeId}`
    return () => {
      mountedNodeKeyRef.current = ''
    }
  }, [space.spaceId, node.nodeId])

  const [loading, setLoading] = useState(true)
  const [doc, setDoc] = useState<TextContentPayload | null>(null)
  const [draft, setDraft] = useState('')
  const [changeNote, setChangeNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [cacheFallback, setCacheFallback] = useState<
    | null
    | { reason: 'offline'; errorMessage?: string }
    | { reason: 'server_error'; errorMessage: string }
  >(null)
  const servedOffline = cacheFallback !== null
  const [mobileTocDrawerOpen, setMobileTocDrawerOpen] = useState(false)
  const [mindNotesMode, setMindNotesMode] = useState(false)
  const [suggestionsOpen, setSuggestionsOpen] = useState(false)
  const [suggestionQuote, setSuggestionQuote] = useState('')

  const handleSyncDocCheckboxesToTasks = useCallback(async () => {
    if (!doc) return
    const lines = doc.content.replace(/\r\n/g, '\n').split('\n')
    const items: Array<{ blockRef: string; title: string; checked: boolean }> = []
    lines.forEach((line, idx) => {
      const m = /^\s*[-*+]\s+\[([ xX])\]\s+(.+)$/.exec(line)
      if (m) {
        items.push({
          blockRef: `line:${idx + 1}`,
          title: m[2]!.trim(),
          checked: m[1]!.toLowerCase() === 'x',
        })
      }
    })
    if (items.length === 0) {
      toast.info(t('feishuTasks.noCheckboxesFound'))
      return
    }
    try {
      const synced = await syncDocTasks(space.spaceId, node.nodeId, items)
      toast.success(t('feishuTasks.syncedCheckboxesToast', { count: synced.length }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }, [doc, space.spaceId, node.nodeId, t])

  const handleExportDocx = useCallback(async () => {
    if (!doc) return
    try {
      const docTitle = node.name.replace(/\.(md|markdown|mdx)$/i, '')
      const blob = await exportMarkdownToDocxBlob(doc.content, docTitle)
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `${docTitle}.docx`
      a.click()
      URL.revokeObjectURL(url)
      toast.success(t('feishuDoc.exportedDocxToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }, [doc, node.name, t])
  const [aiAssisting, setAiAssisting] = useState(false)

  // Approval submission state (triggered manually or by spaces.approval_required)
  const [approvalModalOpen, setApprovalModalOpen] = useState(false)
  const [approvalTriggeredByPolicy, setApprovalTriggeredByPolicy] = useState(false)
  const [approvalProposedContent, setApprovalProposedContent] = useState('')

  // Conflict state
  const [conflictOpen, setConflictOpen] = useState(false)
  const [serverConflictContent, setServerConflictContent] = useState('')
  const [serverConflictVersion, setServerConflictVersion] = useState(1)

  // Unsaved leave guard & local draft recovery
  const [exitGuardOpen, setExitGuardOpen] = useState(false)
  const [recoverableDraft, setRecoverableDraft] = useState<LocalDraftRecord | null>(null)
  const [editorResetRev, setEditorResetRev] = useState(0)

  // Inline tags
  const [tags, setTags] = useState<string[]>(node.tags ?? [])
  const [tagDraft, setTagDraft] = useState('')
  const [tagInputOpen, setTagInputOpen] = useState(false)
  const [savingTags, setSavingTags] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)

  // Floating text-selection annotation popover
  const [selectionQuote, setSelectionQuote] = useState<{
    text: string
    top: number
    left: number
  } | null>(null)

  // Mode-aware Yjs collaborative editing state (lazy-loaded on demand)
  const [collabMode, setCollabMode] = useState(false)
  const [collabProvider, setCollabProvider] = useState<KanriYjsProvider | null>(null)
  const [collabStatus, setCollabStatus] = useState<CollabStatusSnapshot | null>(null)
  const [collabSynced, setCollabSynced] = useState(false)
  const [collabOutlineMarkdown, setCollabOutlineMarkdown] = useState<string | null>(null)
  const [collabDirtyDialogOpen, setCollabDirtyDialogOpen] = useState(false)
  const preCollabEditViewRef = useRef<EditorMode>('wysiwyg')
  const collabPageMarkdownRef = useRef<string | null>(null)
  const [saveOptionsOpen, setSaveOptionsOpen] = useState(false)

  const autoSaveEnabled = useUserSettingsStore((s) => s.autoSave)
  const toggleAutoSave = useUserSettingsStore((s) => s.toggleAutoSave)
  const autoSaveStatus = useEditorStore((s) => s.autoSaveStatus)
  const setAutoSaveStatus = useEditorStore((s) => s.setAutoSaveStatus)
  const preferredEditorMode = useUserSettingsStore((s) => s.editorMode)
  const setPreferredEditorMode = useUserSettingsStore((s) => s.setEditorMode)
  const contentWidth = useUserSettingsStore((s) => s.contentWidth)
  const widthByCategory = useUserSettingsStore((s) => s.widthByCategory)
  const setCategoryContentWidth = useUserSettingsStore((s) => s.setCategoryContentWidth)
  const parentKey = node.parentId || ROOT_KEY
  const siblingNodes = useTreeStore((s) => s.childrenByParent[parentKey] ?? EMPTY_SIBLINGS)
  const structuredPreviewRef = useRef<StructuredTextPreviewHandle | null>(null)
  const visualEditorRef = useRef<VisualEditorHandle | null>(null)
  const [activeEditView, setActiveEditView] = useState<EditorMode>(() =>
    resolveDefaultEditView(node.name, node.mimeType, preferredEditorMode),
  )

  const isEditing = searchParams.get('mode') === 'edit'
  const deepLinkCommentId = searchParams.get('commentId')
  const searchQueryParam = searchParams.get('q')?.trim() ?? ''
  const canEdit =
    doc !== null ? doc.canEdit : hasCapability(node.effectiveCapabilities, 'edit')
  const canDownload =
    doc !== null ? doc.canDownload : hasCapability(node.effectiveCapabilities, 'download')
  const canHistory = hasCapability(node.effectiveCapabilities, 'history_view')
  const canShare = hasCapability(node.effectiveCapabilities, 'share')
  const canManageAcl = hasCapability(node.effectiveCapabilities, 'manage_acl')
  const canDelete = hasCapability(node.effectiveCapabilities, 'delete')
  const parentFolderCaps = useTreeStore((s) =>
    node.parentId ? s.nodesById[node.parentId]?.effectiveCapabilities : undefined,
  )
  const canCreateSibling = hasCapability(
    parentFolderCaps ?? space.effectiveCapabilities,
    'create',
  )

  const backlinksQ = useQuery({
    queryKey: ['node-backlinks', space.spaceId, node.nodeId],
    queryFn: ({ signal }) => linksAPI.listNodeBacklinks(space.spaceId, node.nodeId, signal),
    enabled: Boolean(space.spaceId && node.nodeId),
    staleTime: 30_000,
    retry: false,
  })

  const outgoingLinksQ = useQuery({
    queryKey: ['node-outgoing-links', space.spaceId, node.nodeId],
    queryFn: ({ signal }) => linksAPI.listNodeOutgoingLinks(space.spaceId, node.nodeId, signal),
    enabled: Boolean(space.spaceId && node.nodeId),
    staleTime: 30_000,
    retry: false,
  })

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

  const backlinks = backlinksQ.data ?? EMPTY_LINKS
  const outgoingLinks = outgoingLinksQ.data ?? EMPTY_LINKS
  const openCommentsCount = openCommentsQ.data?.total ?? 0

  // Keep open comment count synced with live comment events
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

  // Auto-open CommentsDrawer when deep-linked with ?commentId=...
  useEffect(() => {
    if (!commentsEnabled || !deepLinkCommentId) return
    if (handledCommentLinkRef.current === deepLinkCommentId) return
    handledCommentLinkRef.current = deepLinkCommentId
    openComments(space.spaceId, node, {
      highlightCommentId: deepLinkCommentId,
      initialVersionNo: doc?.versionNo ?? node.currentVersionNo,
    })
  }, [commentsEnabled, deepLinkCommentId, openComments, space.spaceId, node, doc?.versionNo])

  const collabDocMode = useMemo(
    () =>
      resolveCollabDocumentMode(
        node.name,
        doc?.mimeType ?? node.mimeType,
        doc?.previewKind ?? node.previewKind,
      ),
    [node.name, doc?.mimeType, node.mimeType, doc?.previewKind, node.previewKind],
  )
  const activeCollabMode = collabMode ? (collabStatus?.mode ?? collabDocMode) : collabDocMode

  // Manage mode-aware Yjs collaborative editing provider lifecycle (lazy-loaded to keep read bundle lean).
  // CRDT room admission and write-fencing are enforced server-side by domains/collab/engine
  // (SyncStep1 -> SyncStep2 + live acl_updated/acl_revoked), decoupled from client checkout lock state.
  useEffect(() => {
    if (!isEditing || !canEdit || !collabEnabled || !collabMode) {
      setCollabProvider(null)
      setCollabStatus(null)
      setCollabSynced(false)
      setCollabOutlineMarkdown(null)
      collabPageMarkdownRef.current = null
      return
    }
    let cancelled = false
    let activeProvider: KanriYjsProvider | null = null
    let unsubStatus: (() => void) | null = null
    let unsubBlocks: (() => void) | null = null
    let unsubPageMeta: (() => void) | null = null

    void import('@/features/collab/yjsProvider').then(({ KanriYjsProvider: ProviderCtor }) => {
      if (cancelled) return
      const provider = new ProviderCtor({
        spaceId: space.spaceId,
        nodeId: node.nodeId,
        mode: collabDocMode,
        allowOfflineCache: hasCapability(node.effectiveCapabilities, 'download'),
        user: {
          accountId: profile?.accountId,
          name: profile?.nickname?.trim() || profile?.username || 'Editor',
          avatar: profile?.avatar,
        },
        onViewportFollow: (vp) => {
          if (typeof vp.scrollTopRatio === 'number') {
            const docEl = document.documentElement
            const maxScroll = Math.max(0, docEl.scrollHeight - docEl.clientHeight)
            window.scrollTo({ top: Math.round(vp.scrollTopRatio * maxScroll), behavior: 'smooth' })
          }
        },
        onExternalVersion: (versionNo) => {
          if (cancelled) return
          lastLocallySavedVersionRef.current = { nodeId: node.nodeId, versionNo }
          setDoc((prev) => (prev && versionNo > prev.versionNo ? { ...prev, versionNo } : prev))
        },
      })
      activeProvider = provider
      setCollabProvider(provider)

      const ensurePageObservers = () => {
        if (unsubBlocks || unsubPageMeta || provider.mode !== 'page') return
        const syncPageOutline = () => {
          if (cancelled || !provider.getStatus().synced) return
          setCollabOutlineMarkdown(serializeCollabPageDoc(provider.blocks, provider.pageMeta))
        }
        provider.blocks.observeDeep(syncPageOutline)
        provider.pageMeta.observe(syncPageOutline)
        unsubBlocks = () => provider.blocks.unobserveDeep(syncPageOutline)
        unsubPageMeta = () => provider.pageMeta.unobserve(syncPageOutline)
      }
      ensurePageObservers()

      let codeDraftSeeded = false
      let initialSyncCompleted = false

      unsubStatus = provider.subscribeStatus((snap) => {
        if (cancelled) return
        setCollabStatus(snap)
        if (snap.synced) {
          initialSyncCompleted = true
          setCollabSynced(true)
        }
        if (!initialSyncCompleted) return

        if (provider.mode === 'page') {
          ensurePageObservers()
          if (snap.synced) {
            setCollabOutlineMarkdown(serializeCollabPageDoc(provider.blocks, provider.pageMeta))
          }
          return
        }

        if (provider.mode === 'code' && !codeDraftSeeded) {
          codeDraftSeeded = true
          setDraft(extractCollabDocumentContent(provider, { fallback: '' }))
        }
      })
    })
    return () => {
      cancelled = true
      unsubStatus?.()
      unsubBlocks?.()
      unsubPageMeta?.()
      activeProvider?.destroy()
      setCollabProvider(null)
      setCollabStatus(null)
      setCollabSynced(false)
      setCollabOutlineMarkdown(null)
      collabPageMarkdownRef.current = null
    }
  }, [
    isEditing,
    canEdit,
    collabEnabled,
    collabMode,
    collabDocMode,
    space.spaceId,
    node.nodeId,
    node.effectiveCapabilities,
    profile?.accountId,
    profile?.nickname,
    profile?.username,
    profile?.avatar,
  ])

  // Highlight and scroll to ?q= search term in read mode
  useEffect(() => {
    if (isEditing || !doc || !searchQueryParam) return
    return scrollToSearchQuery(searchQueryParam)
  }, [isEditing, doc, searchQueryParam])

  const isDirty = Boolean(isEditing && doc && draft !== doc.content)
  useExternalUnloadBlocker(isDirty && !collabMode)

  useEffect(() => {
    setTags(node.tags ?? [])
  }, [node.nodeId, node.tags])

  const loadContent = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true)
      setLoadError(null)
      setCacheFallback(null)
      try {
        const data = await nodesAPI.readNodeTextContent(space.spaceId, node.nodeId, { signal })
        if (signal?.aborted) return
        setDoc(data)
        setDraft(data.content)
        void recentAPI.recordMyRecent(space.spaceId, node.nodeId, 'view').catch(() => {})
        void offlineCache.saveOfflineDocument(
          {
            spaceId: space.spaceId,
            nodeId: node.nodeId,
            name: node.name,
            content: data.content,
            mimeType: data.mimeType || 'text/markdown',
            versionNo: data.versionNo,
          },
          {
            mobileOfflineCacheEnabled,
            watermarkEnabled: Boolean(data.watermarkEnabled || space.watermarkEnabled),
            disableDownload: !data.canDownload,
            canDownload: data.canDownload,
          },
        )
        const saved = await loadLocalDraft(space.spaceId, node.nodeId)
        if (!signal?.aborted) {
          if (saved && saved.content !== data.content) {
            setRecoverableDraft(saved)
          } else {
            setRecoverableDraft(null)
          }
        }
      } catch (err) {
        if (signal?.aborted) return
        const mapped = mapApiError(err, t('common.unknownError'))
        const isApiErr = err instanceof KanriApiError
        const isClient4xx = isApiErr && err.status >= 400 && err.status < 500
        const isBrowserOffline =
          typeof navigator !== 'undefined' && navigator.onLine === false
        const isNetworkFailure =
          isBrowserOffline || (!isApiErr && err instanceof TypeError)
        const isServer5xx = isApiErr && err.status >= 500

        // Only fall back to local read-only cache on real network offline or transient 5xx server outage.
        // Never mask 4xx permission/not-found/size errors with stale cached content.
        if (
          mobileOfflineCacheEnabled &&
          !space.watermarkEnabled &&
          !isClient4xx &&
          (isNetworkFailure || isServer5xx)
        ) {
          const cached = await offlineCache.getOfflineDocument(space.spaceId, node.nodeId)
          if (cached && !signal?.aborted) {
            setDoc({
              nodeId: node.nodeId,
              name: cached.name,
              versionNo: cached.versionNo ?? 1,
              mimeType: cached.mimeType,
              previewKind: 'text',
              content: cached.content,
              sizeBytes: cached.content.length,
              canEdit: false,
              canDownload: false,
              watermarkEnabled: false,
            })
            setDraft(cached.content)
            setCacheFallback(
              isNetworkFailure
                ? { reason: 'offline' }
                : { reason: 'server_error', errorMessage: mapped.message },
            )
            return
          }
        }
        setLoadError(mapped.message)
      } finally {
        if (!signal?.aborted) {
          setLoading(false)
        }
      }
    },
    [space.spaceId, space.watermarkEnabled, node.nodeId, node.name, mobileOfflineCacheEnabled, t],
  )

  const handleRecoverFromCacheFallback = useCallback(() => {
    void loadContent()
    void queryClient.invalidateQueries({ queryKey: ['node-attachment'] })
    void queryClient.invalidateQueries({ queryKey: ['wysiwyg-node-attachment'] })
  }, [loadContent, queryClient])

  useEffect(() => {
    if (!cacheFallback) return
    const onOnline = () => {
      handleRecoverFromCacheFallback()
    }
    window.addEventListener('online', onOnline)
    return () => window.removeEventListener('online', onOnline)
  }, [cacheFallback, handleRecoverFromCacheFallback])

  const handleEditorAiAssist = async (action: aiAPI.AiAssistAction) => {
    const content = collabMode
      ? extractCollabDocumentContent(collabProvider, {
          livePageMarkdown: collabPageMarkdownRef.current,
          fallback: draft,
        })
      : draft
    if (!content.trim()) return
    setAiAssisting(true)
    try {
      const res = await aiAPI.aiEditorAssist({ action, content })
      if (action === 'suggest_tags' && res.tags && res.tags.length > 0) {
        const merged = Array.from(new Set([...tags, ...res.tags]))
        await persistTags(merged)
        toast.success(t('ai.tagsAppliedToast', { count: res.tags.length }))
      } else if (res.result) {
        const nextText =
          action === 'summarize'
            ? `> **${t('ai.summaryHeading')}**\n> ${res.result.replace(/\n/g, '\n> ')}\n\n${content}`
            : res.result
        if (collabMode && collabProvider) {
          if (collabStatus?.readOnly || collabStatus?.revoked || collabProvider.mode !== 'code') {
            return
          }
          collabProvider.doc.transact(() => {
            if (collabProvider.ytext.length > 0) {
              collabProvider.ytext.delete(0, collabProvider.ytext.length)
            }
            collabProvider.ytext.insert(0, nextText)
          }, 'ai-assist')
        } else {
          setDraft(nextText)
          setEditorResetRev((r) => r + 1)
        }
        toast.success(t('ai.assistDoneToast'))
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setAiAssisting(false)
    }
  }

  useEffect(() => {
    const saved = lastLocallySavedVersionRef.current
    if (saved && saved.nodeId === node.nodeId && saved.versionNo === node.currentVersionNo) {
      lastLocallySavedVersionRef.current = null
      return
    }
    const controller = new AbortController()
    void loadContent(controller.signal)
    return () => controller.abort()
  }, [loadContent, node.nodeId, node.currentVersionNo])

  const enterEdit = () => {
    if (!canEdit || isExclusivelyLockedByOther) return
    setSearchParams({ mode: 'edit' })
  }

  const requestExitEdit = () => {
    if (isDirty && !collabMode) {
      setExitGuardOpen(true)
      return
    }
    setCollabMode(false)
    setSearchParams({})
  }

  // Autosave dirty draft locally to IndexedDB (with localStorage fallback), respecting user autoSave preference
  useEffect(() => {
    if (!isEditing || collabMode || !doc) {
      setAutoSaveStatus('idle')
      return
    }
    if (!autoSaveEnabled) {
      setAutoSaveStatus('paused')
      return
    }
    if (draft === doc.content) {
      setAutoSaveStatus('idle')
      return
    }
    setAutoSaveStatus('saving')
    const timer = window.setTimeout(() => {
      void saveLocalDraft(space.spaceId, node.nodeId, doc.versionNo, draft).finally(() => {
        setAutoSaveStatus('idle')
      })
    }, 1000)
    return () => window.clearTimeout(timer)
  }, [isEditing, collabMode, doc, draft, space.spaceId, node.nodeId, autoSaveEnabled, setAutoSaveStatus])

  const ignoreCollabDraftChange = useCallback(() => {}, [])
  const handleCollabPageMarkdownChange = useCallback((nextMarkdown: string) => {
    collabPageMarkdownRef.current = nextMarkdown
    setCollabOutlineMarkdown(nextMarkdown)
  }, [])

  const restoreRecoveredDraft = () => {
    if (!recoverableDraft) return
    setDraft(recoverableDraft.content)
    setRecoverableDraft(null)
    setEditorResetRev((r) => r + 1)
    toast.success(t('viewer.draftRestored'))
  }

  const discardRecoveredDraft = () => {
    setRecoverableDraft(null)
    void clearLocalDraft(space.spaceId, node.nodeId)
  }

  const confirmExitEdit = () => {
    setExitGuardOpen(false)
    setCollabMode(false)
    if (doc) setDraft(doc.content)
    setRecoverableDraft(null)
    void clearLocalDraft(space.spaceId, node.nodeId)
    setSearchParams({})
  }

  const handleSaveRef = useRef<
    | ((
        forceOverwrite?: boolean,
        overrideContent?: string,
        options?: { stayEditing?: boolean },
      ) => Promise<boolean>)
    | null
  >(null)

  const handleSave = useCallback(
    async (
      forceOverwrite = false,
      overrideContent?: string,
      options?: { stayEditing?: boolean },
    ): Promise<boolean> => {
      if (!doc) return false
      const contentToSave = overrideContent ?? draft
      setSaving(true)
      try {
        let baseVersionNo = doc.versionNo
        if (forceOverwrite) {
          const fresh = await nodesAPI.getNode(space.spaceId, node.nodeId)
          baseVersionNo = fresh.currentVersionNo ?? doc.versionNo
        }
        markLocalSpaceMutation(space.spaceId, node.nodeId)
        const updated = await nodesAPI.updateFileContent(space.spaceId, node.nodeId, {
          baseVersionNo,
          content: contentToSave,
          mimeType: doc.mimeType,
          changeNote: changeNote.trim() || undefined,
        })
        markLocalSpaceMutation(space.spaceId, node.nodeId)
        useRealtimeStore.getState().dismissContentNoticeForSpace(space.spaceId)
        const nextVersionNo = updated.currentVersionNo ?? doc.versionNo + 1
        lastLocallySavedVersionRef.current = { nodeId: node.nodeId, versionNo: nextVersionNo }
        upsertNode(updated)
        onNodeUpdated(updated)
        setDoc((prev) =>
          prev
            ? {
                ...prev,
                content: contentToSave,
                versionNo: nextVersionNo,
              }
            : prev,
        )
        setDraft(contentToSave)
        setChangeNote('')
        setConflictOpen(false)
        setRecoverableDraft(null)
        void clearLocalDraft(space.spaceId, node.nodeId)
        void recentAPI.recordMyRecent(space.spaceId, node.nodeId, 'edit').catch(() => {})
        void queryClient.invalidateQueries({ queryKey: ['node-backlinks', space.spaceId] })
        void queryClient.invalidateQueries({
          queryKey: ['node-outgoing-links', space.spaceId, node.nodeId],
        })
        toast.success(
          t('viewer.savedToast', { version: updated.currentVersionNo ?? doc.versionNo + 1 }),
        )
        if (!options?.stayEditing) {
          setSearchParams({})
        }
        return true
      } catch (err) {
        if (isApprovalRequiredError(err)) {
          setApprovalProposedContent(contentToSave)
          setApprovalTriggeredByPolicy(true)
          setApprovalModalOpen(true)
          toast.info(mapApiError(err, t('errors.approvalRequired')).message)
        } else if (isConflictError(err)) {
          try {
            const latest = await nodesAPI.readNodeTextContent(space.spaceId, node.nodeId)
            setServerConflictContent(latest.content)
            setServerConflictVersion(latest.versionNo)
          } catch {
            setServerConflictContent(doc.content)
            setServerConflictVersion(doc.versionNo)
          }
          setConflictOpen(true)
        } else {
          // Persist edits locally immediately on any save error so user work is never lost
          void saveLocalDraft(space.spaceId, node.nodeId, doc.versionNo, contentToSave)
          toast.error(mapApiError(err, t('common.unknownError')).message, {
            action: {
              label: t('upload.retry'),
              onClick: () => {
                void handleSaveRef.current?.(forceOverwrite, contentToSave, options)
              },
            },
          })
        }
        return false
      } finally {
        setSaving(false)
      }
    },
    [
      doc,
      draft,
      space.spaceId,
      node.nodeId,
      changeNote,
      upsertNode,
      onNodeUpdated,
      setSearchParams,
      queryClient,
      t,
    ],
  )

  useEffect(() => {
    handleSaveRef.current = handleSave
  }, [handleSave])

  const handleCreateMissingPage = useCallback(
    async (rawTitle: string) => {
      const cleanTitle = rawTitle.trim()
      if (!cleanTitle) return
      const filename = sanitizeFilename(
        cleanTitle.includes('.') ? cleanTitle : `${cleanTitle}.md`,
      )
      try {
        markLocalSpaceMutation(space.spaceId)
        const created = await nodesAPI.createFile(space.spaceId, {
          parentId: node.parentId || undefined,
          name: filename,
          content: `# ${cleanTitle}\n\n`,
          mimeType: 'text/markdown',
          changeNote: `Created from wikilink in ${node.name}`,
        })
        upsertNode(created)
        void queryClient.invalidateQueries({
          queryKey: ['node-outgoing-links', space.spaceId, node.nodeId],
        })
        toast.success(t('links.createdMissingPageToast', { name: created.name }))
        navigate(`/s/${space.spaceId}/node/${created.nodeId}?mode=edit`)
      } catch (err) {
        toast.error(mapApiError(err, t('common.unknownError')).message)
      }
    },
    [space.spaceId, node.parentId, node.name, node.nodeId, upsertNode, queryClient, navigate, t],
  )

  const handleSaveAsNewFile = async (newName: string, content: string) => {
    try {
      markLocalSpaceMutation(space.spaceId)
      const created = await nodesAPI.createFile(space.spaceId, {
        parentId: node.parentId || undefined,
        name: newName,
        content,
        mimeType: doc?.mimeType,
        changeNote: changeNote.trim() || undefined,
      })
      upsertNode(created)
      toast.success(t('viewer.conflictSaveAsSuccess', { name: created.name }))
      navigate(`/s/${space.spaceId}/node/${created.nodeId}`)
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  // Ctrl+S / Cmd+S (and Ctrl/Cmd+Shift+S for Save Options popover) while editing
  useEffect(() => {
    if (!isEditing || !canEdit) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault()
        if (e.shiftKey) {
          if (!collabMode) {
            setSaveOptionsOpen((prev) => !prev)
          }
          return
        }
        if (!saving && !collabMode) {
          void handleSave(false)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [isEditing, canEdit, saving, collabMode, handleSave])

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

  const handleDeleteDoc = async () => {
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

  const handleToggleStar = async () => {
    try {
      await toggleBookmark(
        space.spaceId,
        node.nodeId,
        node.name,
        node.kind === 'folder' ? 'folder' : 'file',
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const persistTags = async (nextTags: string[]) => {
    setSavingTags(true)
    try {
      const updated = await nodesAPI.updateNode(space.spaceId, node.nodeId, { tags: nextTags })
      setTags(updated.tags ?? nextTags)
      upsertNode(updated)
      onNodeUpdated(updated)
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

  const treeById = useTreeStore((s) => s.byId)
  const wikiTitleIndex = useMemo(() => buildWikiTitleIndex(treeById ?? {}), [treeById])
  const isMd = doc ? isMarkdownFile(node.name, doc.mimeType) : isMarkdownFile(node.name, node.mimeType)
  const visualFamily = useMemo(
    () => resolveVisualEditorFamily(node.name, doc?.mimeType ?? node.mimeType),
    [node.name, doc?.mimeType, node.mimeType],
  )
  const availableEditModes = useMemo(
    () => resolveAvailableEditModes(node.name, doc?.mimeType ?? node.mimeType),
    [node.name, doc?.mimeType, node.mimeType],
  )
  const canSplitPreview = useMemo(
    () => supportsSplitPreview(node.name, doc?.mimeType ?? node.mimeType),
    [node.name, doc?.mimeType, node.mimeType],
  )

  // Keep activeEditView aligned with the current file family when switching nodes
  useEffect(() => {
    setActiveEditView(resolveDefaultEditView(node.name, doc?.mimeType ?? node.mimeType, preferredEditorMode))
  }, [node.nodeId, node.name, doc?.mimeType, node.mimeType, preferredEditorMode])

  const liveEditorSource =
    collabMode && activeCollabMode === 'page' && collabOutlineMarkdown !== null
      ? collabOutlineMarkdown
      : draft
  const debouncedLiveDraft = useDebounce(liveEditorSource, 150)
  const activeSourceContent = isEditing ? debouncedLiveDraft : (doc?.content ?? '')
  const parsedMeta = useMemo(
    () => (isMd && activeSourceContent ? parseWikiFrontmatter(activeSourceContent) : { frontmatter: { raw: {} }, body: '' }),
    [isMd, activeSourceContent],
  )
  const readingStats = useMemo(
    () => (doc && isMd ? computeReadingStats(doc.content) : null),
    [doc, isMd],
  )
  const displayTitle = useMemo(
    () => (isMd ? formatWikiDisplayTitle(node.name, parsedMeta.frontmatter.title) : node.name),
    [isMd, node.name, parsedMeta.frontmatter.title],
  )
  const fileTaxonomy = useMemo(
    () => classifyFileTaxonomy(node.name, doc?.mimeType ?? node.mimeType, doc?.previewKind ?? node.previewKind),
    [node.name, doc?.mimeType, node.mimeType, doc?.previewKind, node.previewKind],
  )
  const effectiveContentWidth = useMemo(() => {
    if (isMd && parsedMeta.frontmatter.width) {
      return toContentWidth(parsedMeta.frontmatter.width)
    }
    const stored = widthByCategory[fileTaxonomy.category]
    if (stored) return toContentWidth(stored)
    if (isMd) return toContentWidth(contentWidth)
    return fileTaxonomy.defaultWidth
  }, [isMd, parsedMeta.frontmatter.width, widthByCategory, fileTaxonomy.category, fileTaxonomy.defaultWidth, contentWidth])
  const structuredOutline = useMemo(() => {
    if (isMd || !activeSourceContent) return []
    return extractStructuredOutline(node.name, activeSourceContent, doc?.mimeType ?? node.mimeType)
  }, [isMd, activeSourceContent, doc?.mimeType, node.mimeType, node.name])
  const structuredRailItems = useMemo<WikiRightRailOutlineItem[]>(
    () =>
      structuredOutline.map((item) => ({
        id: item.id,
        label: item.label,
        level: item.level,
        badge: item.badge,
        onSelect: () => {
          if (isEditing) {
            if (item.colIndex !== undefined) {
              visualEditorRef.current?.scrollToColumn?.(item.colIndex)
            } else if (item.line !== undefined) {
              visualEditorRef.current?.scrollToLine?.(item.line)
            }
            return
          }
          if (item.colIndex !== undefined) {
            structuredPreviewRef.current?.scrollToColumn(item.colIndex)
          } else if (item.line !== undefined) {
            structuredPreviewRef.current?.scrollToLine(item.line)
          }
        },
      })),
    [structuredOutline, isEditing],
  )
  const docInspectorSpecs = useMemo<WikiInspectorSpec[]>(() => {
    const specs: WikiInspectorSpec[] = [
      { label: t('viewer.docInfoFormat'), value: fileTaxonomy.badge, mono: true },
      {
        label: t('viewer.docInfoMime'),
        value: doc?.mimeType || node.mimeType || 'text/plain',
        mono: true,
      },
    ]
    if (doc?.sizeBytes !== undefined || node.sizeBytes !== undefined) {
      specs.push({
        label: t('viewer.docInfoSize'),
        value: formatBytes(doc?.sizeBytes ?? node.sizeBytes ?? 0),
        mono: true,
      })
    }
    if (activeSourceContent && !isMd) {
      specs.push({
        label: t('viewer.docInfoLines'),
        value: String(activeSourceContent.split(/\r?\n/).length),
        mono: true,
      })
    }
    if (node.blobHash) {
      specs.push({
        label: 'SHA-256',
        value: `${node.blobHash.slice(0, 12)}…`,
        mono: true,
        copyValue: node.blobHash,
      })
    }
    return specs
  }, [t, fileTaxonomy.badge, doc, node.mimeType, node.sizeBytes, node.blobHash, isMd, activeSourceContent])
  const tocEntries = useMemo(() => {
    if (!isMd || !activeSourceContent) return []
    const resolvedMd = preprocessWikilinks(
      activeSourceContent,
      (title) => wikiTitleIndex.get(title.toLowerCase()) ?? [],
      outgoingLinks,
    )
    return extractTocEntries(resolvedMd)
  }, [isMd, activeSourceContent, wikiTitleIndex, outgoingLinks])

  const liveMdEditOutlineItems = useMemo<WikiRightRailOutlineItem[]>(
    () =>
      tocEntries.map((entry, idx) => ({
        id: `${entry.id}-${idx}`,
        label: entry.text,
        level: Math.min(3, Math.max(1, entry.level)) as 1 | 2 | 3,
        onSelect: () => {
          visualEditorRef.current?.scrollToHeadingIndex?.(idx)
        },
      })),
    [tocEntries],
  )

  const isVisualStageEdit = Boolean(
    isEditing &&
      canEdit &&
      (collabMode
        ? activeCollabMode === 'page'
        : visualFamily !== 'none' && activeEditView === 'wysiwyg'),
  )

  useEffect(() => {
    if (!isEditing || !canEdit) {
      setEditorLayoutKind('none')
    } else if (isVisualStageEdit) {
      setEditorLayoutKind('stage')
    } else {
      setEditorLayoutKind('viewport')
    }
    return () => {
      setEditorLayoutKind('none')
    }
  }, [isEditing, canEdit, isVisualStageEdit, setEditorLayoutKind])

  const enterCollabRoom = useCallback(() => {
    preCollabEditViewRef.current = activeEditView
    collabPageMarkdownRef.current = null
    setCollabOutlineMarkdown(null)
    if (collabDocMode === 'page') {
      if (activeEditView !== 'wysiwyg') {
        setActiveEditView('wysiwyg')
      }
    } else if (activeEditView === 'wysiwyg') {
      setActiveEditView(canSplitPreview ? 'split' : 'markdown')
    }
    setCollabMode(true)
  }, [activeEditView, canSplitPreview, collabDocMode])

  const handleRequestToggleCollab = useCallback(() => {
    if (collabMode) {
      if (collabProvider) {
        const latestContent = extractCollabDocumentContent(collabProvider, {
          livePageMarkdown: collabPageMarkdownRef.current,
          fallback: draft,
        })
        setDraft(latestContent)
      }
      collabPageMarkdownRef.current = null
      setCollabOutlineMarkdown(null)
      setCollabMode(false)
      const prevView = preCollabEditViewRef.current
      if (availableEditModes.includes(prevView)) {
        setActiveEditView(prevView)
      }
      setEditorResetRev((r) => r + 1)
      return
    }
    if (isDirty) {
      setCollabDirtyDialogOpen(true)
      return
    }
    enterCollabRoom()
  }, [collabMode, collabProvider, draft, availableEditModes, isDirty, enterCollabRoom])

  const handleSelectEditView = useCallback(
    (mode: EditorMode) => {
      if (collabMode && activeCollabMode === 'page' && mode !== 'wysiwyg') {
        return
      }
      if (collabMode && activeCollabMode === 'code' && mode === 'wysiwyg') {
        return
      }
      setActiveEditView(mode)
      setPreferredEditorMode(mode, Boolean(authenticated))
      setEditorResetRev((r) => r + 1)
    },
    [collabMode, activeCollabMode, setPreferredEditorMode, authenticated],
  )

  const onCreateMissingPage = useMemo(
    () => (canCreateSibling ? (title: string) => void handleCreateMissingPage(title) : undefined),
    [canCreateSibling, handleCreateMissingPage],
  )

  const handlePreviewSelection = useCallback(() => {
    if (!commentsEnabled) {
      setSelectionQuote(null)
      return
    }
    const container = previewContainerRef.current
    const sel = window.getSelection()
    if (!container || !sel || sel.isCollapsed || sel.rangeCount === 0) {
      setSelectionQuote(null)
      return
    }
    const text = sel.toString().trim()
    if (text.length < 2 || text.length > 500) {
      setSelectionQuote(null)
      return
    }
    const range = sel.getRangeAt(0)
    if (!container.contains(range.commonAncestorContainer)) {
      setSelectionQuote(null)
      return
    }
    const rangeRect = range.getBoundingClientRect()
    const containerRect = container.getBoundingClientRect()
    setSelectionQuote({
      text,
      top: Math.max(8, rangeRect.top - containerRect.top - 36),
      left: Math.max(
        8,
        Math.min(
          containerRect.width - 170,
          rangeRect.left - containerRect.left + rangeRect.width / 2 - 75,
        ),
      ),
    })
  }, [commentsEnabled])

  if (loading) {
    return (
      <div className="flex items-center justify-center py-20 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  if (loadError || !doc) {
    return (
      <div className="mx-auto max-w-2xl space-y-4 px-6 py-16 text-center">
        <p className="text-sm text-destructive">{loadError || t('common.unknownError')}</p>
        <div className="flex flex-wrap items-center justify-center gap-2">
          <Button variant="outline" size="sm" onClick={() => void loadContent()}>
            {t('common.refresh')}
          </Button>
          {canDownload && (
            <Button size="sm" onClick={() => void handleDownload()} className="gap-1.5">
              <Download className="size-4" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
        </div>
      </div>
    )
  }

  const editorLanguage = resolveEditorLanguage(node.name, doc.mimeType)

  if (isEditing && canEdit) {
    const useWysiwyg = isVisualStageEdit
    const showStructuredSplit = !isMd && canSplitPreview && activeEditView === 'split'
    const splitPreviewKind: 'markdown' | 'structured' | 'none' = isMd
      ? activeEditView === 'split'
        ? 'markdown'
        : 'none'
      : showStructuredSplit
        ? 'structured'
        : 'none'

    const sessionBarNode = (
      <EditorSessionBar
        spaceId={space.spaceId}
        nodeId={node.nodeId}
        filename={node.name}
        displayTitle={displayTitle}
        mimeType={doc.mimeType ?? node.mimeType}
        previewKind={doc.previewKind ?? node.previewKind}
        versionNo={doc.versionNo}
        isDirty={isDirty}
        saving={saving}
        autoSaveEnabled={autoSaveEnabled}
        autoSaveStatus={autoSaveStatus}
        onToggleAutoSave={toggleAutoSave}
        availableModes={collabMode && activeCollabMode === 'page' ? ['wysiwyg'] : availableEditModes}
        activeEditView={activeEditView}
        onSelectEditView={handleSelectEditView}
        showWidthToggle={useWysiwyg}
        contentWidth={effectiveContentWidth}
        onContentWidthChange={(next) => setCategoryContentWidth(fileTaxonomy.category, next)}
        collabEnabled={collabEnabled}
        collabMode={collabMode}
        onToggleCollab={handleRequestToggleCollab}
        locksEnabled={locksEnabled}
        hasActiveLock={Boolean(activeLock)}
        canEdit={canEdit}
        canManageAcl={canManageAcl}
        editorAiEnabled={
          editorAiEnabled &&
          !(collabMode && (activeCollabMode === 'page' || collabStatus?.readOnly || collabStatus?.revoked))
        }
        aiAssisting={aiAssisting}
        onAiAssist={(action) => void handleEditorAiAssist(action)}
        approvalsEnabled={approvalsEnabled}
        onOpenSubmitApproval={() => {
          setApprovalProposedContent(
            collabMode
              ? extractCollabDocumentContent(collabProvider, {
                  livePageMarkdown: collabPageMarkdownRef.current,
                  fallback: draft,
                })
              : draft,
          )
          setApprovalTriggeredByPolicy(false)
          setApprovalModalOpen(true)
        }}
        changeNote={changeNote}
        onChangeNoteChange={setChangeNote}
        onSave={() => void handleSave(false)}
        onRequestExit={requestExitEdit}
        saveOptionsOpen={saveOptionsOpen}
        onSaveOptionsOpenChange={setSaveOptionsOpen}
      />
    )

    const statusBanners = (
      <>
        {servedOffline && cacheFallback && (
          <div
            role="status"
            data-testid="doc-offline-readonly-banner"
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200"
          >
            <div className="flex min-w-0 items-center gap-2">
              <WifiOff className="size-3.5 shrink-0" />
              <span>
                {cacheFallback.reason === 'server_error'
                  ? t('pwa.serverErrorCacheBanner', { reason: cacheFallback.errorMessage })
                  : t('pwa.offlineReadOnlyBanner')}
              </span>
            </div>
            <Button
              type="button"
              size="sm"
              variant="secondary"
              className="h-7 shrink-0 px-2.5 text-xs"
              onClick={handleRecoverFromCacheFallback}
              data-testid="doc-offline-retry-btn"
            >
              {t('pwa.reloadLatestBtn')}
            </Button>
          </div>
        )}

        {locksEnabled && activeLock && (
          <div className="border-b border-border/60 px-4 py-1.5">
            <LockBadgeBar
              spaceId={space.spaceId}
              nodeId={node.nodeId}
              canEdit={canEdit}
              canManageAcl={canManageAcl}
              compact
            />
          </div>
        )}

        {collabMode && collabProvider && (
          <CollabPresenceBar
            provider={collabProvider}
            spaceId={space.spaceId}
            nodeId={node.nodeId}
            changeNote={changeNote}
            onArchived={(res) => {
              const latestText = extractCollabDocumentContent(collabProvider, {
                livePageMarkdown: collabPageMarkdownRef.current,
                fallback: draft,
              })
              lastLocallySavedVersionRef.current = {
                nodeId: node.nodeId,
                versionNo: res.versionNo,
              }
              setDoc((prev) =>
                prev ? { ...prev, content: latestText, versionNo: res.versionNo } : prev,
              )
              setDraft(latestText)
              setChangeNote('')
              const updatedNode: SpaceNode = {
                ...node,
                currentVersionNo: res.versionNo,
                sizeBytes: res.sizeBytes,
                blobHash: res.blobHash,
                updatedAt: new Date().toISOString(),
              }
              upsertNode(updatedNode)
              onNodeUpdated(updatedNode)

              // Reconcile local baseline silently with server-materialized archive bytes
              // without interrupting the live CRDT room.
              if (collabProvider.mode === 'page') {
                const targetKey = `${space.spaceId}:${node.nodeId}`
                void nodesAPI
                  .readNodeTextContent(space.spaceId, node.nodeId)
                  .then((fresh) => {
                    if (mountedNodeKeyRef.current !== targetKey) return
                    if (fresh.versionNo >= res.versionNo) {
                      setDoc((prev) =>
                        prev && prev.versionNo <= fresh.versionNo
                          ? { ...prev, content: fresh.content, versionNo: fresh.versionNo }
                          : prev,
                      )
                    }
                  })
                  .catch(() => {})
              }
            }}
          />
        )}

        {recoverableDraft && !collabMode && (
          <div
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-4 py-2 text-xs text-amber-900 dark:text-amber-200"
            data-testid="editor-draft-recovery-banner"
          >
            <span>{t('viewer.draftFoundBanner')}</span>
            <div className="flex items-center gap-1.5">
              <Button size="sm" variant="secondary" className="h-7 text-xs" onClick={restoreRecoveredDraft}>
                {t('viewer.draftRestoreBtn')}
              </Button>
              <Button size="sm" variant="ghost" className="h-7 text-xs" onClick={discardRecoveredDraft}>
                {t('viewer.draftDiscardBtn')}
              </Button>
            </div>
          </div>
        )}
      </>
    )

    const editModals = (
      <>
        <ConflictMergeModal
          open={conflictOpen}
          onOpenChange={setConflictOpen}
          filename={node.name}
          localDraft={draft}
          serverContent={serverConflictContent}
          serverVersionNo={serverConflictVersion}
          saving={saving}
          onDiscardAndReload={() => {
            setConflictOpen(false)
            void loadContent()
          }}
          onSaveMerged={async (mergedContent) => {
            await handleSave(true, mergedContent)
          }}
          onSaveAsNewFile={handleSaveAsNewFile}
        />

        <AlertDialog open={exitGuardOpen} onOpenChange={setExitGuardOpen}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{tCommon('unsavedChangesDialog.title')}</AlertDialogTitle>
              <AlertDialogDescription>
                {tCommon('unsavedChangesDialog.description')}
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{tCommon('unsavedChangesDialog.cancelButton')}</AlertDialogCancel>
              <AlertDialogAction onClick={confirmExitEdit}>
                {tCommon('unsavedChangesDialog.leaveAnywayButton')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>

        <AlertDialog open={collabDirtyDialogOpen} onOpenChange={setCollabDirtyDialogOpen}>
          <AlertDialogContent data-testid="collab-dirty-confirm-dialog">
            <AlertDialogHeader>
              <AlertDialogTitle>{tEditor('collabGuard.title')}</AlertDialogTitle>
              <AlertDialogDescription>{tEditor('collabGuard.description')}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter className="flex-wrap gap-2">
              <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setCollabDirtyDialogOpen(false)
                  enterCollabRoom()
                }}
                data-testid="collab-discard-and-join-btn"
              >
                {tEditor('collabGuard.discardAndJoin')}
              </Button>
              <AlertDialogAction
                onClick={() => {
                  setCollabDirtyDialogOpen(false)
                  void handleSave(false, undefined, { stayEditing: true }).then((ok) => {
                    if (ok) enterCollabRoom()
                  })
                }}
                data-testid="collab-save-and-join-btn"
              >
                {tEditor('collabGuard.saveAndJoin')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>

        <SubmitApprovalModal
          open={approvalModalOpen}
          onOpenChange={setApprovalModalOpen}
          spaceId={space.spaceId}
          nodeId={node.nodeId}
          parentId={node.parentId}
          targetName={node.name}
          baseVersionNo={doc.versionNo}
          mimeType={doc.mimeType}
          proposedContent={approvalProposedContent || draft}
          initialChangeNote={changeNote}
          triggeredByPolicy={approvalTriggeredByPolicy}
          onSubmitted={() => {
            setChangeNote('')
            setRecoverableDraft(null)
            void clearLocalDraft(space.spaceId, node.nodeId)
            setSearchParams({})
          }}
        />
      </>
    )

    if (useWysiwyg) {
      const configFormat = resolveStructuredConfigFormat(node.name, doc.mimeType ?? node.mimeType)
      return (
        <>
          {sessionBarNode}
          <WikiStageContainer width={effectiveContentWidth} className="py-5">
            <WikiRightRailPortal
              spaceId={space.spaceId}
              outlineTitle={isMd ? t('viewer.onThisPage') : t('viewer.structureOutline')}
              outlineItems={isMd ? liveMdEditOutlineItems : structuredRailItems}
              inspectorSpecs={isMd ? [] : docInspectorSpecs}
              backlinks={backlinks}
              outgoingLinks={outgoingLinks}
              backlinksLoading={backlinksQ.isLoading}
              onCreateMissingPage={onCreateMissingPage}
            />
            {statusBanners}
            <div className="flex items-start gap-5">
              <div className="min-w-0 flex-1">
            <Suspense
              fallback={
                <div className="flex min-h-[320px] items-center justify-center text-muted-foreground">
                  <Loader2 className="size-6 animate-spin" />
                </div>
              }
            >
              {visualFamily === 'markdown' || (collabMode && activeCollabMode === 'page') ? (
                collabMode && collabStatus?.revoked && !collabSynced ? (
                  <div
                    className="flex min-h-[320px] flex-col items-center justify-center gap-3 rounded-xl border border-destructive/30 bg-destructive/5 p-8 text-center text-sm"
                    data-testid="collab-page-revoked"
                  >
                    <p className="text-destructive">
                      {t('collab.statusRevoked')}
                    </p>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={handleRequestToggleCollab}
                      data-testid="collab-error-leave-btn"
                    >
                      {t('collab.leaveLiveBtn')}
                    </Button>
                  </div>
                ) : collabMode && (!collabProvider || !collabSynced) ? (
                  <div
                    className="flex min-h-[320px] flex-col items-center justify-center gap-2 text-xs text-muted-foreground"
                    data-testid="collab-page-syncing"
                  >
                    <Loader2 className="size-5 animate-spin" />
                    <span>{t('collab.statusSyncing')}</span>
                  </div>
                ) : (
                  <WysiwygMarkdownEditor
                    ref={visualEditorRef}
                    key={
                      collabMode
                        ? `wysiwyg-${node.nodeId}-collab-page`
                        : `wysiwyg-${node.nodeId}-${doc.versionNo}-${editorResetRev}-local`
                    }
                    initialValue={
                      collabMode && collabProvider
                        ? readCollabPageFrontmatter(collabProvider.pageMeta)
                        : draft
                    }
                    onChange={collabMode ? handleCollabPageMarkdownChange : setDraft}
                    spaceId={space.spaceId}
                    nodeId={node.nodeId}
                    parentId={node.parentId}
                    spaceFileLimit={space.maxFileSizeBytes}
                    canUpload={canCreateSibling}
                    collabProvider={collabMode ? collabProvider : null}
                  />
                )
              ) : visualFamily === 'tabular' ? (
                <TabularVisualEditor
                  ref={visualEditorRef}
                  key={`tabular-${node.nodeId}-${doc.versionNo}-${editorResetRev}`}
                  initialValue={draft}
                  filename={node.name}
                  mimeType={doc.mimeType ?? node.mimeType}
                  onChange={setDraft}
                  onSwitchToSource={() => handleSelectEditView('markdown')}
                />
              ) : visualFamily === 'ignore_rules' ? (
                <IgnoreRulesVisualEditor
                  ref={visualEditorRef}
                  key={`ignore-${node.nodeId}-${doc.versionNo}-${editorResetRev}`}
                  initialValue={draft}
                  filename={node.name}
                  onChange={setDraft}
                />
              ) : configFormat ? (
                <StructuredConfigVisualEditor
                  ref={visualEditorRef}
                  key={`config-${node.nodeId}-${doc.versionNo}-${editorResetRev}`}
                  initialValue={draft}
                  format={configFormat}
                  onChange={setDraft}
                  onSwitchToSource={() => handleSelectEditView('markdown')}
                />
              ) : null}
            </Suspense>
              </div>
              {commentsEnabled && (
                <MarginCommentRail
                  spaceId={space.spaceId}
                  nodeId={node.nodeId}
                  onOpenFullDrawer={(commentId) =>
                    openComments(space.spaceId, node, {
                      highlightCommentId: commentId,
                      initialVersionNo: doc.versionNo,
                    })
                  }
                />
              )}
            </div>
            {editModals}
          </WikiStageContainer>
        </>
      )
    }

    return (
      <div className="flex h-full min-h-0 flex-col">
        {sessionBarNode}
        {statusBanners}

        <div className="min-h-0 flex-1 overflow-hidden">
          {collabMode && collabStatus?.revoked && !collabSynced ? (
            <div
              className="flex h-full flex-col items-center justify-center gap-3 p-8 text-center text-sm"
              data-testid="collab-code-revoked"
            >
              <p className="text-destructive">
                {collabStatus.error || t('collab.statusOffline')}
              </p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={handleRequestToggleCollab}
                data-testid="collab-error-leave-btn"
              >
                {t('collab.leaveLiveBtn')}
              </Button>
            </div>
          ) : collabMode && (!collabProvider || !collabSynced) ? (
            <div
              className="flex h-full flex-col items-center justify-center gap-2 text-xs text-muted-foreground"
              data-testid="collab-code-syncing"
            >
              <Loader2 className="size-5 animate-spin" />
              <span>{t('collab.statusSyncing')}</span>
            </div>
          ) : (
            <Suspense
              fallback={
                <div className="flex h-full items-center justify-center text-muted-foreground">
                  <Loader2 className="size-6 animate-spin" />
                </div>
              }
            >
              <MarkdownEditor
                ref={editorRef}
                key={
                  collabMode
                    ? `${node.nodeId}-collab-code`
                    : `${node.nodeId}-${doc.versionNo}-${editorResetRev}-${activeEditView}-local`
                }
                initialValue={
                  collabMode && collabProvider
                    ? extractCollabDocumentContent(collabProvider, { fallback: draft })
                    : draft
                }
                onChange={collabMode ? ignoreCollabDraftChange : setDraft}
                spaceId={space.spaceId}
                nodeId={node.nodeId}
                parentId={node.parentId}
                spaceFileLimit={space.maxFileSizeBytes}
                path={`s/${space.spaceId}/node/${node.nodeId}`}
                filename={node.name}
                mode={isMd ? 'markdown' : 'code'}
                splitPreviewKind={splitPreviewKind}
                forceShowPreview={splitPreviewKind !== 'none'}
                language={editorLanguage}
                mimeType={doc.mimeType}
                collabProvider={collabMode ? collabProvider : null}
                canUpload={canCreateSibling}
                outgoingLinks={outgoingLinks}
              />
            </Suspense>
          )}
        </div>
        {editModals}
      </div>
    )
  }

  return (
    <WikiStageContainer width={effectiveContentWidth}>
      <WikiRightRailPortal
        spaceId={space.spaceId}
        outlineTitle={isMd ? undefined : t('viewer.structureOutline')}
        outlineItems={isMd ? [] : structuredRailItems}
        customOutlineNode={
          isMd && tocEntries.length > 0 ? <DocumentTocDesktopPanel entries={tocEntries} /> : undefined
        }
        inspectorSpecs={isMd ? [] : docInspectorSpecs}
        backlinks={backlinks}
        outgoingLinks={outgoingLinks}
        backlinksLoading={backlinksQ.isLoading}
        onCreateMissingPage={onCreateMissingPage}
      />

      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

      {isMd && parsedMeta.frontmatter.cover && (
        <div
          className="h-36 w-full overflow-hidden rounded-xl border border-border/50 bg-muted/40 sm:h-44"
          style={
            parsedMeta.frontmatter.cover.startsWith('linear-gradient(')
              ? { background: parsedMeta.frontmatter.cover }
              : undefined
          }
          data-testid="doc-cover-banner"
        >
          {!parsedMeta.frontmatter.cover.startsWith('linear-gradient(') && (
            <img
              src={parsedMeta.frontmatter.cover}
              alt=""
              className="h-full w-full object-cover"
            />
          )}
        </div>
      )}

      <header className="space-y-3 border-b border-border/60 pb-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 flex-1 space-y-2">
            <div className="flex flex-wrap items-center gap-2.5">
              {isMd && parsedMeta.frontmatter.icon ? (
                <span className="text-3xl leading-none select-none" aria-hidden="true">
                  {parsedMeta.frontmatter.icon}
                </span>
              ) : !isMd ? (
                <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-border/70 bg-muted/40">
                  <FileTypeIcon
                    name={node.name}
                    mimeType={doc.mimeType}
                    previewKind={doc.previewKind}
                    className="size-5"
                  />
                </span>
              ) : null}
              <h1
                className="text-2xl font-bold tracking-tight text-foreground sm:text-[32px] break-words"
                data-testid="doc-title"
                title={node.name}
              >
                {displayTitle}
              </h1>
              {!isMd && (
                <FileCategoryBadge
                  name={node.name}
                  mimeType={doc.mimeType}
                  previewKind={doc.previewKind}
                />
              )}
            </div>
            {isMd && parsedMeta.frontmatter.subtitle && (
              <p className="text-base leading-relaxed text-muted-foreground">
                {parsedMeta.frontmatter.subtitle}
              </p>
            )}
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <span className="rounded-full bg-muted-surface px-2 py-0.5 font-medium tabular-nums">
                {t('viewer.versionTag', { version: doc.versionNo })}
              </span>
              {readingStats && (
                <span className="inline-flex items-center gap-1 tabular-nums">
                  <Clock className="size-3.5" />
                  <span>
                    {readingStats.minutes} min · {readingStats.words}
                  </span>
                </span>
              )}
              {!canDownload && !servedOffline && (
                <span
                  className="rounded-full bg-amber-500/15 px-2 py-0.5 font-medium text-amber-800 dark:text-amber-200"
                  data-testid="preview-only-badge"
                >
                  {t('viewer.previewOnlyBadge')}
                </span>
              )}
              <RetentionBadges status={retention.status} />
            </div>
            {(tags.length > 0 || canEdit) && (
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
                        aria-label={`Remove ${tag}`}
                      >
                        <X className="size-3" />
                      </button>
                    )}
                  </span>
                ))}
                {canEdit &&
                  (tagInputOpen ? (
                    <Input
                      autoFocus
                      value={tagDraft}
                      onChange={(e) => setTagDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Escape') {
                          setTagDraft('')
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
                      className="h-6 w-36 px-2 text-xs"
                    />
                  ) : (
                    <button
                      type="button"
                      onClick={() => setTagInputOpen(true)}
                      className="inline-flex h-6 items-center gap-1 rounded-full border border-dashed border-border/80 px-2 text-xs text-muted-foreground transition-colors hover:border-foreground/30 hover:text-foreground"
                    >
                      <Plus className="size-3" />
                      <span>{t('viewer.addTagPlaceholder')}</span>
                    </button>
                  ))}
              </div>
            )}
          </div>

          {/* Primary Actions + Clean Overflow Menu */}
          <div className="flex shrink-0 flex-wrap items-center gap-1.5 print:hidden">
            <Button
              size="sm"
              variant="ghost"
              onClick={() => void handleToggleStar()}
              title={isBookmarked ? t('viewer.unstar') : t('viewer.star')}
              aria-label={isBookmarked ? t('viewer.unstar') : t('viewer.star')}
              data-testid="doc-star-btn"
            >
              <Star
                className={`size-4 ${isBookmarked ? 'fill-amber-400 text-amber-400' : ''}`}
              />
            </Button>
            <WikiWidthToggle
              width={effectiveContentWidth}
              onChange={(next) => setCategoryContentWidth(fileTaxonomy.category, next)}
            />
            {isMd && (
              <Button
                size="sm"
                variant={mindNotesMode ? 'secondary' : 'outline'}
                onClick={() => setMindNotesMode((v) => !v)}
                className="gap-1.5"
                data-testid="doc-mindnotes-toggle-btn"
              >
                <ListTree className="size-3.5" />
                <span className="hidden sm:inline">
                  {mindNotesMode ? t('feishuDoc.backToDocView') : t('feishuDoc.mindNotesView')}
                </span>
              </Button>
            )}
            {canEdit ? (
              <Button
                size="sm"
                onClick={enterEdit}
                disabled={isExclusivelyLockedByOther}
                title={
                  isExclusivelyLockedByOther
                    ? t('locks.editBlockedByExclusiveLock')
                    : undefined
                }
                className="gap-1.5"
                data-testid="doc-edit-btn"
              >
                <Edit3 className="size-3.5" />
                <span>{t('viewer.editDoc')}</span>
              </Button>
            ) : (
              authenticated && (
                <RequestAccessInlineButton
                  spaceId={space.spaceId}
                  nodeId={node.nodeId}
                  targetName={node.name}
                  defaultTier="editor"
                  testId="doc-request-edit-btn"
                />
              )
            )}
            {locksEnabled && !activeLock && (
              <LockBadgeBar
                spaceId={space.spaceId}
                nodeId={node.nodeId}
                canEdit={canEdit}
                canManageAcl={canManageAcl}
              />
            )}
            {commentsEnabled && (
              <Button
                size="sm"
                variant="outline"
                onClick={() =>
                  openComments(space.spaceId, node, { initialVersionNo: doc.versionNo })
                }
                className="gap-1.5"
                data-testid="doc-comments-btn"
              >
                <MessageSquare className="size-3.5" />
                <span className="hidden sm:inline">{t('comments.buttonLabel')}</span>
                {openCommentsCount > 0 && (
                  <span
                    className="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-primary/15 px-1 text-[10px] font-semibold tabular-nums text-primary"
                    data-testid="doc-comments-badge"
                  >
                    {openCommentsCount > 99 ? '99+' : openCommentsCount}
                  </span>
                )}
              </Button>
            )}
            {canShare && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => openShare(space.spaceId, node)}
                className="gap-1.5"
                data-testid="doc-share-btn"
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
                  data-testid="doc-more-actions-btn"
                >
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-52">
                {isMd && (
                  <>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => void handleExportDocx()}
                      data-testid="doc-export-docx-btn"
                    >
                      <Download className="size-3.5" />
                      <span>{t('feishuDoc.exportDocx')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => setSuggestionsOpen(true)}
                      data-testid="doc-suggestions-btn"
                    >
                      <MessageSquarePlus className="size-3.5" />
                      <span>{t('feishuCollab.suggestionsTitle')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => void handleSyncDocCheckboxesToTasks()}
                      data-testid="doc-sync-tasks-btn"
                    >
                      <ListTree className="size-3.5" />
                      <span>{t('feishuTasks.syncCheckboxesAction')}</span>
                    </DropdownMenuItem>
                  </>
                )}
                {canHistory && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openHistory(space.spaceId, node, 'versions')}
                    data-testid="doc-history-btn"
                  >
                    <History className="size-3.5" />
                    <span>{t('tree.history')}</span>
                  </DropdownMenuItem>
                )}
                {canManageAcl && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openAcl(space.spaceId, node)}
                    data-testid="doc-acl-btn"
                  >
                    <Shield className="size-3.5" />
                    <span>{t('tree.permissions')}</span>
                  </DropdownMenuItem>
                )}
                {approvalsEnabled && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openApprovals(space.spaceId, 'space')}
                    data-testid="doc-approvals-btn"
                  >
                    <CheckSquare className="size-3.5" />
                    <span>{t('nav.approvals')}</span>
                  </DropdownMenuItem>
                )}
                {canDownload && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => void handleDownload()}
                      data-testid="doc-download-btn"
                    >
                      <Download className="size-3.5" />
                      <span>{t('viewer.download')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => printDocument()}
                      data-testid="doc-print-btn"
                    >
                      <Printer className="size-3.5" />
                      <span>{t('viewer.print')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      data-testid="doc-export-pdf"
                      onClick={() =>
                        void exportDocumentPdf({
                          watermarkOnDownload: Boolean(space.watermarkOnDownload),
                          downloadServerPdf: space.watermarkOnDownload ? handleDownload : undefined,
                        })
                      }
                    >
                      <FileDown className="size-3.5" />
                      <span>{t('viewer.exportPdf')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      data-testid="doc-export-md"
                      onClick={() => exportPureMarkdown(node.name, doc.content)}
                    >
                      <FileText className="size-3.5" />
                      <span>{t('viewer.exportMarkdown')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      data-testid="doc-export-html"
                      onClick={() =>
                        exportStandaloneHtml(
                          node.name,
                          displayTitle,
                          previewContainerRef.current?.querySelector('.page-viewer__content') ??
                            previewContainerRef.current,
                          doc.content,
                        )
                      }
                    >
                      <FileCode2 className="size-3.5" />
                      <span>{t('viewer.exportHtml')}</span>
                    </DropdownMenuItem>
                  </>
                )}
                {canDelete && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      className="cursor-pointer gap-2 text-destructive focus:text-destructive"
                      disabled={deleting || retention.isDeleteProtected}
                      onClick={() => setDeleteOpen(true)}
                      data-testid="doc-delete-btn"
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

      {servedOffline && cacheFallback && (
        <div
          role="status"
          data-testid="doc-offline-readonly-banner"
          className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200"
        >
          <div className="flex min-w-0 items-center gap-2">
            <WifiOff className="size-3.5 shrink-0" />
            <span>
              {cacheFallback.reason === 'server_error'
                ? t('pwa.serverErrorCacheBanner', { reason: cacheFallback.errorMessage })
                : t('pwa.offlineReadOnlyBanner')}
            </span>
          </div>
          <Button
            type="button"
            size="sm"
            variant="secondary"
            className="h-7 shrink-0 px-2.5 text-xs"
            onClick={handleRecoverFromCacheFallback}
            data-testid="doc-offline-retry-btn"
          >
            {t('pwa.reloadLatestBtn')}
          </Button>
        </div>
      )}

      {locksEnabled && activeLock && (
        <LockBadgeBar
          spaceId={space.spaceId}
          nodeId={node.nodeId}
          canEdit={canEdit}
          canManageAcl={canManageAcl}
        />
      )}

      <WikiContextBar
        space={space}
        node={node}
        siblings={siblingNodes}
        specs={isMd ? [] : docInspectorSpecs}
        metadataContent={
          <DocumentMetadataBar
            spaceId={space.spaceId}
            node={node}
            canEdit={canEdit}
            onNodeUpdated={onNodeUpdated}
          />
        }
      />

      <WatermarkShield
        enabled={Boolean(doc.watermarkEnabled)}
        watermarkText={doc.watermarkText}
        disableDownload={!canDownload}
      >
        <div
          ref={previewContainerRef}
          className="relative"
          onMouseUp={handlePreviewSelection}
          onMouseDown={() => {
            if (selectionQuote) setSelectionQuote(null)
          }}
        >
          {selectionQuote && commentsEnabled && (
            <div
              className="absolute z-20 flex items-center gap-1"
              style={{ top: selectionQuote.top, left: selectionQuote.left }}
              onMouseDown={(e) => e.stopPropagation()}
            >
              <Button
                type="button"
                size="sm"
                className="h-7 gap-1.5 rounded-full px-3 text-xs shadow-md"
                data-testid="annotate-selection-btn"
                onClick={() => {
                  const quote = selectionQuote.text
                  setSelectionQuote(null)
                  window.getSelection()?.removeAllRanges()
                  openComments(space.spaceId, node, {
                    initialQuote: quote,
                    initialVersionNo: doc.versionNo,
                  })
                }}
              >
                <MessageSquarePlus className="size-3.5" />
                <span>{t('comments.annotateSelection')}</span>
              </Button>
              {isMd && (
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  className="h-7 rounded-full px-2.5 text-xs shadow-md"
                  onClick={() => {
                    const quote = selectionQuote.text
                    setSelectionQuote(null)
                    window.getSelection()?.removeAllRanges()
                    setSuggestionQuote(quote)
                    setSuggestionsOpen(true)
                  }}
                >
                  {t('feishuCollab.suggestEditShort')}
                </Button>
              )}
            </div>
          )}
          {isMd ? (
            mindNotesMode ? (
              <MindNotesView markdown={doc.content} title={displayTitle} />
            ) : (
              <article className="page-viewer__content min-h-[300px] py-2">
                <MarkdownPreview
                  content={doc.content}
                  path={`s/${space.spaceId}/node/${node.nodeId}`}
                  showToc={false}
                  enableHeadlineLinks={true}
                  outgoingLinks={outgoingLinks}
                  onCreateMissingPage={onCreateMissingPage}
                />
              </article>
            )
          ) : (
            <StructuredTextPreview
              ref={structuredPreviewRef}
              name={node.name}
              mimeType={doc.mimeType}
              content={doc.content}
            />
          )}
        </div>
      </WatermarkShield>

      {isMd && <DocumentReactionsBar spaceId={space.spaceId} nodeId={node.nodeId} />}

      {isMd && (
        <TrackChangesSuggestionsPanel
          open={suggestionsOpen}
          onOpenChange={setSuggestionsOpen}
          spaceId={space.spaceId}
          nodeId={node.nodeId}
          canEdit={canEdit}
          initialQuote={suggestionQuote}
          onAcceptReplace={(quote, proposed) => {
            if (!doc || !quote || !doc.content.includes(quote)) return
            const nextContent = doc.content.replace(quote, proposed)
            void nodesAPI
              .updateFileContent(space.spaceId, node.nodeId, {
                baseVersionNo: doc.versionNo,
                content: nextContent,
                mimeType: doc.mimeType,
                changeNote: 'Accepted track changes suggestion',
              })
              .then(() => void loadContent())
              .catch(() => {})
          }}
        />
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
        outgoingLinks={outgoingLinks}
        loading={backlinksQ.isLoading}
        onCreateMissingPage={onCreateMissingPage}
      />

      {/* Accessible Mobile / Tablet (<1280px) TOC button & Radix Dialog */}
      {isMd && tocEntries.length > 0 && (
        <>
          <Button
            type="button"
            size="icon"
            variant="secondary"
            onClick={() => setMobileTocDrawerOpen(true)}
            aria-label={t('a11y.openToc')}
            data-testid="doc-floating-toc-btn"
            className="fixed bottom-6 right-6 z-40 h-11 w-11 rounded-full shadow-lg xl:hidden print:hidden"
          >
            <ListTree className="size-5" />
          </Button>
          <Dialog open={mobileTocDrawerOpen} onOpenChange={setMobileTocDrawerOpen}>
            <DialogContent
              className="max-h-[80vh] max-w-sm overflow-y-auto xl:hidden"
              data-testid="doc-mobile-toc-drawer"
            >
              <DialogHeader>
                <DialogTitle>{t('a11y.openToc')}</DialogTitle>
              </DialogHeader>
              <DocumentMobileTocDrawerPanel
                entries={tocEntries}
                onSelect={() => setMobileTocDrawerOpen(false)}
              />
            </DialogContent>
          </Dialog>
        </>
      )}

      {/* Delete Document Confirmation */}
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
              onClick={() => void handleDeleteDoc()}
              data-testid="doc-delete-confirm"
            >
              {t('tree.moveToTrash')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </WikiStageContainer>
  )
}
