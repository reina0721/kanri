import { useStepUpStore } from '@/stores/stepUp'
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
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { SubmitApprovalModal } from '@/features/approvals/SubmitApprovalModal'
import { CollabPresenceBar } from '@/features/collab/CollabPresenceBar'
import { LockBadgeBar } from '@/features/collab/LockBadgeBar'
import type { KanriYjsProvider } from '@/features/collab/yjsProvider'
import type { Extension } from '@codemirror/state'
import { ConflictMergeModal } from '@/features/editor/ConflictMergeModal'
import { resolveEditorLanguage } from '@/features/editor/languageRegistry'
import type { MarkdownEditorRef } from '@/features/editor/MarkdownEditor'
import { useExternalUnloadBlocker } from '@/features/editor/useExternalUnloadBlocker'
import { BacklinksPanel } from '@/features/links/BacklinksPanel'
import { extractTocEntries, type TocEntry } from '@/features/preview/extractTocEntries'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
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
import { resolveApiUrl } from '@/lib/api/client'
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
import type { BreadcrumbItem, NodeLink, Space, SpaceNode, TextContentPayload } from '@/lib/api/types'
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
import { isLockActive, useLocksStore } from '@/stores/locks'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useTreeStore } from '@/stores/tree'
import { useUserSettingsStore } from '@/stores/userSettings'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  BookOpen,
  CheckSquare,
  Clock,
  Columns2,
  Download,
  Edit3,
  FileCode2,
  FileDown,
  FileText,
  GitPullRequestDraft,
  History,
  ListTree,
  Loader2,
  MessageSquare,
  MessageSquarePlus,
  MoreHorizontal,
  Printer,
  Radio,
  Save,
  Share2,
  Shield,
  Sparkles,
  Star,
  Tag,
  Trash2,
  Users,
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

  const [loading, setLoading] = useState(true)
  const [doc, setDoc] = useState<TextContentPayload | null>(null)
  const [draft, setDraft] = useState('')
  const [changeNote, setChangeNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [servedOffline, setServedOffline] = useState(false)
  const [mobileTocDrawerOpen, setMobileTocDrawerOpen] = useState(false)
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
  const [savingTags, setSavingTags] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)

  // Floating text-selection annotation popover
  const [selectionQuote, setSelectionQuote] = useState<{
    text: string
    top: number
    left: number
  } | null>(null)

  // Collaborative editing state (Yjs - dynamically imported on demand)
  const [collabMode, setCollabMode] = useState(false)
  const [collabProvider, setCollabProvider] = useState<KanriYjsProvider | null>(null)
  const [collabSynced, setCollabSynced] = useState(false)
  const [collabExtension, setCollabExtension] = useState<Extension | null>(null)

  const autoSaveEnabled = useUserSettingsStore((s) => s.autoSave)
  const setAutoSaveStatus = useEditorStore((s) => s.setAutoSaveStatus)
  const preferredEditorMode = useUserSettingsStore((s) => s.editorMode)
  const setPreferredEditorMode = useUserSettingsStore((s) => s.setEditorMode)
  const contentWidth = useUserSettingsStore((s) => s.contentWidth)
  const widthByCategory = useUserSettingsStore((s) => s.widthByCategory)
  const setCategoryContentWidth = useUserSettingsStore((s) => s.setCategoryContentWidth)
  const parentKey = node.parentId || ROOT_KEY
  const siblingNodes = useTreeStore((s) => s.childrenByParent[parentKey] ?? EMPTY_SIBLINGS)
  const structuredPreviewRef = useRef<StructuredTextPreviewHandle | null>(null)
  const [activeEditView, setActiveEditView] = useState<'wysiwyg' | 'split' | 'markdown'>(
    () => preferredEditorMode,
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

  // Manage Yjs collaborative editing provider lifecycle (lazy-loaded to keep read bundle lean)
  useEffect(() => {
    if (!isEditing || !canEdit || !collabEnabled || !collabMode || isExclusivelyLockedByOther) {
      setCollabProvider(null)
      setCollabSynced(false)
      setCollabExtension(null)
      return
    }
    let cancelled = false
    let activeProvider: KanriYjsProvider | null = null
    let unsub: (() => void) | null = null
    void Promise.all([
      import('@/features/collab/yjsProvider'),
      import('y-codemirror.next'),
    ]).then(([{ KanriYjsProvider: ProviderCtor }, { yCollab: yCollabFn }]) => {
      if (cancelled) return
      const provider = new ProviderCtor({
        spaceId: space.spaceId,
        nodeId: node.nodeId,
        user: {
          accountId: profile?.accountId,
          name: profile?.nickname?.trim() || profile?.username || 'Editor',
          avatar: profile?.avatar,
        },
      })
      activeProvider = provider
      setCollabProvider(provider)
      unsub = provider.subscribeStatus((snap) => {
        if (cancelled) return
        setCollabSynced(snap.synced)
        if (snap.synced) {
          setDraft(provider.getText())
          setCollabExtension(
            yCollabFn(provider.ytext, provider.awareness, {
              undoManager: provider.undoManager,
            }),
          )
        }
      })
    })
    return () => {
      cancelled = true
      unsub?.()
      activeProvider?.destroy()
      setCollabProvider(null)
      setCollabSynced(false)
      setCollabExtension(null)
    }
  }, [
    isEditing,
    canEdit,
    collabEnabled,
    collabMode,
    isExclusivelyLockedByOther,
    space.spaceId,
    node.nodeId,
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
  useExternalUnloadBlocker(isDirty)

  useEffect(() => {
    setTags(node.tags ?? [])
  }, [node.nodeId, node.tags])

  const loadContent = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true)
      setLoadError(null)
      setServedOffline(false)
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
        if (mobileOfflineCacheEnabled && !space.watermarkEnabled) {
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
            setServedOffline(true)
            return
          }
        }
        setLoadError(mapApiError(err, t('common.unknownError')).message)
      } finally {
        if (!signal?.aborted) {
          setLoading(false)
        }
      }
    },
    [space.spaceId, space.watermarkEnabled, node.nodeId, node.name, mobileOfflineCacheEnabled, t],
  )

  const handleEditorAiAssist = async (action: aiAPI.AiAssistAction) => {
    const content = collabProvider ? collabProvider.getText() : draft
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
        setDraft(nextText)
        setEditorResetRev((r) => r + 1)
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

  const handleSave = useCallback(
    async (forceOverwrite = false, overrideContent?: string) => {
      if (!doc) return
      const contentToSave = overrideContent ?? draft
      setSaving(true)
      try {
        let baseVersionNo = doc.versionNo
        if (forceOverwrite) {
          const fresh = await nodesAPI.getNode(space.spaceId, node.nodeId)
          baseVersionNo = fresh.currentVersionNo ?? doc.versionNo
        }
        const updated = await nodesAPI.updateFileContent(space.spaceId, node.nodeId, {
          baseVersionNo,
          content: contentToSave,
          mimeType: doc.mimeType,
          changeNote: changeNote.trim() || undefined,
        })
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
        setSearchParams({})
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
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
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

  const handleCreateMissingPage = useCallback(
    async (rawTitle: string) => {
      const cleanTitle = rawTitle.trim()
      if (!cleanTitle) return
      const filename = sanitizeFilename(
        cleanTitle.includes('.') ? cleanTitle : `${cleanTitle}.md`,
      )
      try {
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

  // Ctrl+S / Cmd+S shortcut while editing
  useEffect(() => {
    if (!isEditing || !canEdit) return
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault()
        if (!saving) {
          void handleSave(false)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [isEditing, canEdit, saving, handleSave])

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
      await toggleBookmark(space.spaceId, node.nodeId, node.name, node.kind)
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
  const isMd = doc ? isMarkdownFile(node.name, doc.mimeType) : false
  const parsedMeta = useMemo(
    () => (doc && isMd ? parseWikiFrontmatter(doc.content) : { frontmatter: { raw: {} }, body: '' }),
    [doc, isMd],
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
    if (isMd || isEditing || !doc) return []
    return extractStructuredOutline(node.name, doc.content, doc.mimeType)
  }, [isMd, isEditing, doc, node.name])
  const structuredRailItems = useMemo<WikiRightRailOutlineItem[]>(
    () =>
      structuredOutline.map((item) => ({
        id: item.id,
        label: item.label,
        level: item.level,
        badge: item.badge,
        onSelect: () => {
          if (item.colIndex !== undefined) {
            structuredPreviewRef.current?.scrollToColumn(item.colIndex)
          } else if (item.line !== undefined) {
            structuredPreviewRef.current?.scrollToLine(item.line)
          }
        },
      })),
    [structuredOutline],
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
    if (doc?.content !== undefined && !isMd) {
      specs.push({
        label: t('viewer.docInfoLines'),
        value: String(doc.content.split(/\r?\n/).length),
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
  }, [t, fileTaxonomy.badge, doc, node.mimeType, node.sizeBytes, node.blobHash, isMd])
  const tocEntries = useMemo(() => {
    if (!isMd || isEditing || !doc) return []
    const resolvedMd = preprocessWikilinks(
      doc.content,
      (title) => wikiTitleIndex.get(title.toLowerCase()) ?? [],
      outgoingLinks,
    )
    return extractTocEntries(resolvedMd)
  }, [isMd, isEditing, doc, wikiTitleIndex, outgoingLinks])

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
    const useWysiwyg = isMd && !collabMode && activeEditView === 'wysiwyg'
    return (
      <div className="flex h-[calc(100dvh-55px)] flex-col">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-background px-4 py-2">
          <div className="flex min-w-0 items-center gap-2">
            <span className="truncate font-semibold" title={node.name}>
              {displayTitle}
            </span>
            <span className="rounded bg-muted-surface px-1.5 py-0.5 text-xs tabular-nums text-muted-foreground">
              {t('viewer.versionTag', { version: doc.versionNo })}
            </span>
            {isDirty && !collabMode && (
              <span className="h-2 w-2 rounded-full bg-amber-500" title="Unsaved changes" />
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {isMd && !collabMode && (
              <div
                className="inline-flex items-center rounded-lg border bg-muted/40 p-0.5 text-xs"
                role="group"
                aria-label={t('settings.editorModeLabel')}
                data-testid="editor-mode-switcher"
              >
                {(
                  [
                    { id: 'wysiwyg', icon: BookOpen, label: t('settings.editorModeWysiwyg') },
                    { id: 'split', icon: Columns2, label: t('settings.editorModeSplit') },
                    { id: 'markdown', icon: FileCode2, label: t('settings.editorModeMarkdown') },
                  ] as const
                ).map((opt) => {
                  const Icon = opt.icon
                  const active = activeEditView === opt.id
                  return (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => {
                        setActiveEditView(opt.id)
                        setPreferredEditorMode(opt.id, false)
                        setEditorResetRev((r) => r + 1)
                      }}
                      data-testid={`editor-mode-${opt.id}`}
                      className={`inline-flex items-center gap-1 rounded-md px-2 py-1 font-medium transition-colors ${
                        active
                          ? 'bg-background text-foreground shadow-xs'
                          : 'text-muted-foreground hover:text-foreground'
                      }`}
                    >
                      <Icon className="size-3.5" />
                      <span className="hidden md:inline">{opt.label}</span>
                    </button>
                  )
                })}
              </div>
            )}
            {collabEnabled && !isExclusivelyLockedByOther && (
              <Button
                type="button"
                size="sm"
                variant={collabMode ? 'default' : 'outline'}
                onClick={() => setCollabMode((v) => !v)}
                className="gap-1.5"
                data-testid="editor-collab-toggle"
              >
                {collabMode ? (
                  <Radio className="size-3.5 animate-pulse" />
                ) : (
                  <Users className="size-3.5" />
                )}
                <span>
                  {collabMode ? t('collab.leaveLiveBtn') : t('collab.startLiveBtn')}
                </span>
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
              <Input
              value={changeNote}
              onChange={(e) => setChangeNote(e.target.value)}
              placeholder={t('viewer.changeNotePlaceholder')}
              aria-label={t('viewer.changeNotePlaceholder')}
              className="h-8 w-52 text-xs sm:w-64"
              data-testid="editor-change-note"
            />
            {editorAiEnabled && (
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={aiAssisting}
                    className="gap-1.5"
                    data-testid="editor-ai-assist-btn"
                  >
                    {aiAssisting ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Sparkles className="size-3.5 text-primary" />
                    )}
                    <span className="hidden sm:inline">{t('ai.editorAssistLabel')}</span>
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem
                    className="cursor-pointer"
                    onClick={() => void handleEditorAiAssist('summarize')}
                    data-testid="editor-ai-summarize"
                  >
                    {t('ai.assistSummarize')}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    className="cursor-pointer"
                    onClick={() => void handleEditorAiAssist('polish')}
                    data-testid="editor-ai-polish"
                  >
                    {t('ai.assistPolish')}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    className="cursor-pointer"
                    onClick={() => void handleEditorAiAssist('suggest_tags')}
                    data-testid="editor-ai-tags"
                  >
                    {t('ai.assistSuggestTags')}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            )}
            {!collabMode && (
              <Button
                size="sm"
                onClick={() => void handleSave(false)}
                disabled={saving}
                className="gap-1.5"
                data-testid="editor-save-btn"
              >
                <Save className="size-3.5" />
                <span>{saving ? t('common.saving') : t('viewer.saveDoc')}</span>
              </Button>
            )}
            {approvalsEnabled && (
              <Button
                size="sm"
                variant="outline"
                disabled={saving}
                onClick={() => {
                  setApprovalProposedContent(collabProvider ? collabProvider.getText() : draft)
                  setApprovalTriggeredByPolicy(false)
                  setApprovalModalOpen(true)
                }}
                className="gap-1.5"
                data-testid="editor-submit-approval-btn"
              >
                <GitPullRequestDraft className="size-3.5" />
                <span>{t('approvals.submitForReviewBtn')}</span>
              </Button>
            )}
            <Button
              size="sm"
              variant="outline"
              onClick={requestExitEdit}
              className="gap-1"
              data-testid="editor-exit-btn"
            >
              <X className="size-3.5" />
              <span>{t('viewer.exitEdit')}</span>
            </Button>
          </div>
        </div>

        {servedOffline && (
        <div
          role="status"
          data-testid="doc-offline-readonly-banner"
          className="flex items-center gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200"
        >
          <WifiOff className="size-3.5 shrink-0" />
          <span>{t('pwa.offlineReadOnlyBanner')}</span>
        </div>
      )}

      {locksEnabled && activeLock && (
          <div className="border-b px-4 py-1.5">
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
              const latestText = collabProvider.getText()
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
            }}
          />
        )}

        {recoverableDraft && !collabMode && (
          <div
            className="flex flex-wrap items-center justify-between gap-2 border-b bg-amber-500/10 px-4 py-2 text-xs text-amber-900 dark:text-amber-200"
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

        <div className="min-h-0 flex-1 overflow-hidden">
          {collabMode && !collabSynced ? (
            <div className="flex h-full flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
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
              {useWysiwyg ? (
                <WysiwygMarkdownEditor
                  key={`wysiwyg-${node.nodeId}-${doc.versionNo}-${editorResetRev}`}
                  initialValue={draft}
                  onChange={setDraft}
                  spaceId={space.spaceId}
                  nodeId={node.nodeId}
                  parentId={node.parentId}
                  spaceFileLimit={space.maxFileSizeBytes}
                  canUpload={canCreateSibling}
                />
              ) : (
                <MarkdownEditor
                  ref={editorRef}
                  key={`${node.nodeId}-${doc.versionNo}-${editorResetRev}-${activeEditView}-${collabMode ? 'collab' : 'local'}`}
                  initialValue={collabMode && collabProvider ? collabProvider.getText() : draft}
                  onChange={collabMode ? ignoreCollabDraftChange : setDraft}
                  spaceId={space.spaceId}
                  nodeId={node.nodeId}
                  parentId={node.parentId}
                  spaceFileLimit={space.maxFileSizeBytes}
                  path={`s/${space.spaceId}/node/${node.nodeId}`}
                  mode={isMd ? 'markdown' : 'code'}
                  language={editorLanguage}
                  mimeType={doc.mimeType}
                  collabExtension={collabExtension}
                  canUpload={canCreateSibling}
                  outgoingLinks={outgoingLinks}
                />
              )}
            </Suspense>
          )}
        </div>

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
                className="text-2xl font-bold tracking-tight text-foreground sm:text-[32px] break-all"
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
              {!canDownload && (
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
                {canEdit && (
                  <Input
                    value={tagDraft}
                    onChange={(e) => setTagDraft(e.target.value)}
                    onKeyDown={handleAddTag}
                    placeholder={t('viewer.addTagPlaceholder')}
                    disabled={savingTags}
                    className="h-6 w-36 px-2 text-xs"
                  />
                )}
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
            {canEdit && (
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

      {servedOffline && (
        <div
          role="status"
          data-testid="doc-offline-readonly-banner"
          className="flex items-center gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200"
        >
          <WifiOff className="size-3.5 shrink-0" />
          <span>{t('pwa.offlineReadOnlyBanner')}</span>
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
              className="absolute z-20"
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
            </div>
          )}
          {isMd ? (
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
