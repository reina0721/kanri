'use client'

import {
  Check,
  CheckSquare,
  ChevronDown,
  ChevronRight,
  Code2,
  Columns2,
  Eye,
  GitPullRequestArrow,
  History,
  Info,
  Layers,
  Loader2,
  Lock,
  Pencil,
  Radio,
  Save,
  Sparkles,
  Table2,
} from 'lucide-react'
import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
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
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { mapApiError, nodesAPI, type SpaceNode } from '@/lib/api'
import { isSuiteEnabled } from '@/lib/creation/zeroModalCreate'
import {
  getNodeSaveCoordinator,
  subscribeExternalNodeVersion,
  syncCanonicalNodeCaches,
  type EditorConflictPolicy,
} from '@/lib/sync/saveCoordinator'
import { mergeMarkdown3Way, type MergeConflictItem } from '@/lib/sync/suiteMergers'
import { usePaneSaveShortcut } from '@/lib/sync/usePaneSaveShortcut'
import { cn, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import {
  useHasNodeShellHeaderSlot,
  useRegisterNodeShellHeaderSlot,
} from '@/features/collaboration/NodeShellHeaderSlotContext'
import '../i18n'
import '../styles.css'
import {
  archiveCollab,
  getNodeLock,
  isApprovalRequiredError,
  syncDocTasks,
  uploadCloudDocAttachment,
  type NodeLockInfo,
} from '../api'
import {
  clearLocalDraft,
  loadLocalDraft,
  saveLocalDraft,
  type LocalDraftRecord,
} from '../utils/draftStorage'
import {
  applyFrontmatterPatch,
  computeReadingStats,
  extractDocumentTasks,
  extractTocHeadings,
  parseEditableFrontmatter,
  splitMarkdownFrontmatter,
  type DocStageWidth,
  type FrontmatterUpdatePatch,
  type TocHeadingItem,
} from '../utils/frontmatter'
import { KanriYjsProvider } from '../utils/yjsProvider'
import { SuiteEmbedExtension, type SuiteEmbedKind } from '../extensions/SuiteEmbedExtension'
import { ApprovalSubmitModal } from './ApprovalSubmitModal'
import { ChildSubpagesSection } from './ChildSubpagesSection'
import { CodeMirrorMarkdownEditor } from './CodeMirrorMarkdownEditor'
import { CollabPresenceBar, CollabTopbarStatus } from './CollabPresenceBar'
import { ConflictMergeModal } from './ConflictMergeModal'
import { DocumentReactionsBar } from './DocumentReactionsBar'
import { ExportAndPresentationMenu } from './ExportAndPresentationMenu'
import { MiniTocRail } from './MiniTocRail'
import { PageHeaderBar, type PageHeaderBarHandle } from './PageHeaderBar'
import { PresentationModeOverlay } from './PresentationModeOverlay'
import { TipTapCanvas, type TipTapCanvasHandle } from './TipTapCanvas'
import { TrackChangesDrawer } from './TrackChangesDrawer'
import { WikiReadCanvas } from './WikiReadCanvas'

export interface CloudDocEditorViewProps {
  spaceId: string
  node: SpaceNode
  readOnly?: boolean
  isPrimaryPane?: boolean
  initialSearchQuery?: string
  onNodeSaved?: (updated: SpaceNode) => void
  onApprovalRequired?: (draftContent: string, baseVersionNo?: number) => void
  onRequestCommentSelection?: (anchorText: string) => void
}

type ViewStageMode = 'read' | 'edit' | 'suggest'

type SpaceNodeWithVersion = SpaceNode & { currentVersionNo?: number }

function readNodeVersionNo(node?: SpaceNode | null): number | undefined {
  if (!node) return undefined
  const ext = node as SpaceNodeWithVersion
  return ext.currentVersionNo ?? ext.versionNo
}

function normalizeConflictPolicy(raw?: string): EditorConflictPolicy {
  if (raw === 'prompt_always' || raw === 'auto_branch_copy') return raw
  return 'auto_merge_clean'
}

function hasEditCapability(node: SpaceNode): boolean {
  const caps = node.effectiveCapabilities
  if (!caps || caps.length === 0) return true
  return (
    caps.includes('*') ||
    caps.includes('edit') ||
    caps.includes('write') ||
    caps.includes('upload') ||
    caps.includes('manage')
  )
}

function normalizeStageWidth(raw?: string | null): DocStageWidth | null {
  if (raw === 'reading' || raw === 'wide' || raw === 'full') return raw
  return null
}

function resolveDefaultStageWidth(
  userDefault?: string | null,
  siteDefault?: string | null,
): DocStageWidth {
  return normalizeStageWidth(userDefault) ?? normalizeStageWidth(siteDefault) ?? 'reading'
}

function cleanStandaloneNbspLines(markdown: string): string {
  if (!markdown || (!markdown.includes('&nbsp;') && !markdown.includes('\u00A0'))) {
    return markdown
  }
  const eol = markdown.includes('\r\n') ? '\r\n' : '\n'
  const lines = markdown.split(/\r?\n/)
  let inFence = false
  let changed = false
  const cleaned = lines.map((line) => {
    const trimmed = line.trim()
    if (/^(`{3,}|~{3,})/.test(trimmed)) {
      inFence = !inFence
      return line
    }
    if (!inFence && /^(?:&nbsp;|\u00A0)+$/.test(trimmed)) {
      changed = true
      return ''
    }
    return line
  })
  return changed ? cleaned.join(eol) : markdown
}

const EMBEDDABLE_SUITES: ReadonlyArray<{
  creationSuite: 'bitable' | 'sheet' | 'form' | 'whiteboard' | 'mindnote'
  embedKind: SuiteEmbedKind
}> = [
  { creationSuite: 'bitable', embedKind: 'bitable' },
  { creationSuite: 'sheet', embedKind: 'sheet' },
  { creationSuite: 'form', embedKind: 'form' },
  { creationSuite: 'whiteboard', embedKind: 'board' },
  { creationSuite: 'mindnote', embedKind: 'mindnote' },
]

export function CloudDocEditorView({
  spaceId,
  node,
  readOnly = false,
  isPrimaryPane = true,
  initialSearchQuery,
  onNodeSaved,
  onApprovalRequired,
  onRequestCommentSelection,
}: CloudDocEditorViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig, profile, session, settings } = useBootstrap()
  const hasHeaderSlot = useHasNodeShellHeaderSlot()
  const editorMode = useWorkspaceUiStore((s) => s.editorMode)
  const setEditorMode = useWorkspaceUiStore((s) => s.setEditorMode)

  const userDefaultDocWidth = (settings as { defaultDocWidth?: string } | null)?.defaultDocWidth
  const siteDefaultDocWidth = siteConfig?.portal?.workspaceDefaultDocWidth
  const defaultStageWidth = resolveDefaultStageWidth(userDefaultDocWidth, siteDefaultDocWidth)
  const extraExtensions = useMemo(
    () => [SuiteEmbedExtension.configure({ defaultSpaceId: spaceId })],
    [spaceId],
  )

  const initialVersionNo = readNodeVersionNo(node) ?? 1
  const [loading, setLoading] = useState(true)
  const [serverContent, setServerContent] = useState('')
  const [content, setContent] = useState('')
  const [versionNo, setVersionNo] = useState<number>(initialVersionNo)
  const [updatedAt, setUpdatedAt] = useState<string | undefined>(node.updatedAt)
  const [nodeName, setNodeName] = useState(node.name)

  // Active lock check
  const [lockInfo, setLockInfo] = useState<NodeLockInfo | null>(null)
  const myAccountId = profile?.accountId
  const lockedByOther = Boolean(
    lockInfo &&
      lockInfo.kind === 'exclusive' &&
      lockInfo.holderAccountId &&
      lockInfo.holderAccountId !== myAccountId,
  )

  const canEdit = !readOnly && hasEditCapability(node) && !lockedByOther
  const [viewMode, setViewMode] = useState<ViewStageMode>(() => (canEdit ? 'edit' : 'read'))
  const [stageWidth, setStageWidth] = useState<DocStageWidth>(defaultStageWidth)

  // Save & local draft resilience state
  const [saving, setSaving] = useState(false)
  const [draftSavedHint, setDraftSavedHint] = useState(false)
  const [recoveredDraft, setRecoveredDraft] = useState<LocalDraftRecord | null>(null)
  const [changeNote, setChangeNote] = useState('')
  const [savePopoverOpen, setSavePopoverOpen] = useState(false)

  // Conflict merge & approval fallback state
  const [conflictState, setConflictState] = useState<{
    open: boolean
    serverContent: string
    serverVersionNo: number
    updatedBy?: string
    updatedAt?: string
    sameActor?: boolean
    conflicts?: MergeConflictItem[]
    preMergedContent?: string
  }>({ open: false, serverContent: '', serverVersionNo: 1 })
  const [approvalModalState, setApprovalModalState] = useState<{
    open: boolean
    draft: string
    baseVersion?: number
  }>({ open: false, draft: '' })

  // Yjs Realtime Collaboration state
  const [collabProvider, setCollabProvider] = useState<KanriYjsProvider | null>(null)
  const [joinCollabGuardOpen, setJoinCollabGuardOpen] = useState(false)

  // Suggestions Drawer, Presentation Mode, Active TOC Heading
  const [suggestionsOpen, setSuggestionsOpen] = useState(false)
  const [suggestionQuote, setSuggestionQuote] = useState('')
  const [openSuggestionsCount, setOpenSuggestionsCount] = useState(0)
  const [presentationOpen, setPresentationOpen] = useState(false)
  const [activeHeadingId, setActiveHeadingId] = useState<string | null>(null)

  const containerRef = useRef<HTMLDivElement | null>(null)
  const tiptapRef = useRef<TipTapCanvasHandle | null>(null)
  const pageHeaderRef = useRef<PageHeaderBarHandle | null>(null)
  const stageBodyRef = useRef<HTMLDivElement | null>(null)
  const nodeRef = useRef<SpaceNode>(node)
  nodeRef.current = node
  const mountedRef = useRef(true)
  const isComposingRef = useRef(false)
  const exitingCollabRef = useRef(false)
  const versionNoRef = useRef<number>(initialVersionNo)
  const contentRef = useRef<string>(content)
  contentRef.current = content
  const serverContentRef = useRef<string>(serverContent)
  serverContentRef.current = serverContent
  const lastSavedContentRef = useRef<string>('')
  const changeNoteRef = useRef<string>(changeNote)
  changeNoteRef.current = changeNote
  const viewModeRef = useRef<ViewStageMode>(viewMode)
  viewModeRef.current = viewMode
  const editorModeRef = useRef(editorMode)
  editorModeRef.current = editorMode
  const collabProviderRef = useRef(collabProvider)
  collabProviderRef.current = collabProvider
  const savingRef = useRef(false)
  const isDirtyRef = useRef(false)

  const isCurrentlyComposing = useCallback(() => {
    return isComposingRef.current || Boolean(tiptapRef.current?.getEditor()?.view?.composing)
  }, [])

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  // Sync node metadata updates (e.g. external rename) without reloading document content
  useEffect(() => {
    setNodeName(node.name)
    if (node.updatedAt) setUpdatedAt(node.updatedAt)
  }, [node.name, node.updatedAt])

  const syncNodeCacheVersion = useCallback(
    (nextVer: number, patch?: Partial<SpaceNodeWithVersion>, nextContent?: string) => {
      if (patch) {
        queryClient.setQueryData<SpaceNodeWithVersion | undefined>(
          ['node', spaceId, node.nodeId],
          (prev) => {
            const base = prev ?? (nodeRef.current as SpaceNodeWithVersion)
            if (!base) return prev
            return {
              ...base,
              ...patch,
              currentVersionNo: nextVer,
              versionNo: nextVer,
            }
          },
        )
      }
      syncCanonicalNodeCaches(queryClient, spaceId, node.nodeId, {
        currentVersionNo: nextVer,
        versionNo: nextVer,
        updatedAt: patch?.updatedAt,
        sizeBytes: patch?.sizeBytes,
        blobHash: patch?.blobHash,
        content: nextContent,
      })
    },
    [queryClient, spaceId, node.nodeId],
  )

  const isDirty = content !== serverContent
  isDirtyRef.current = isDirty

  // Force read mode whenever locked by another user or permission revoked
  useEffect(() => {
    if (!canEdit && viewMode !== 'read') {
      setViewMode('read')
    }
  }, [canEdit, viewMode])

  // Load initial document content, lock status, and check local IndexedDB draft
  const loadDocument = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true)
      try {
        const [docRes, lockRes] = await Promise.all([
          nodesAPI.readNodeTextContent(spaceId, node.nodeId, { signal }),
          siteConfig.features.locksEnabled
            ? getNodeLock(spaceId, node.nodeId, signal).catch(() => ({ locked: false, lock: null }))
            : Promise.resolve({ locked: false, lock: null }),
        ])
        if (signal?.aborted) return

        const currentNode = nodeRef.current
        const fetched = docRes.content ?? ''
        const ver = docRes.versionNo ?? readNodeVersionNo(currentNode) ?? 1
        versionNoRef.current = ver
        serverContentRef.current = fetched
        lastSavedContentRef.current = fetched
        contentRef.current = fetched
        getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(ver, fetched)
        setServerContent(fetched)
        setContent(fetched)
        setVersionNo(ver)
        setNodeName(currentNode.name)
        setUpdatedAt(currentNode.updatedAt)
        setLockInfo(lockRes.locked ? lockRes.lock : null)
        syncNodeCacheVersion(ver, { updatedAt: currentNode.updatedAt }, fetched)

        const fm = parseEditableFrontmatter(fetched)
        setStageWidth(fm.width || defaultStageWidth)

        const localDraft = await loadLocalDraft(spaceId, node.nodeId)
        if (localDraft && localDraft.content !== fetched) {
          setRecoveredDraft(localDraft)
        } else {
          setRecoveredDraft(null)
        }
      } catch (err) {
        if (!signal?.aborted) {
          toast.error(mapApiError(err).message)
        }
      } finally {
        if (!signal?.aborted) setLoading(false)
      }
    },
    [
      spaceId,
      node.nodeId,
      siteConfig.features.locksEnabled,
      defaultStageWidth,
      syncNodeCacheVersion,
    ],
  )

  // Silently fast-forward clean editor state when an external version bump occurs (e.g. History Restore)
  const reloadLatestSilently = useCallback(
    async (expectedMinVersion?: number) => {
      if (isDirtyRef.current || savingRef.current || collabProviderRef.current) return
      try {
        const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
        if (!mountedRef.current || isDirtyRef.current || collabProviderRef.current) return
        const latestContent = latest.content ?? ''
        const latestVer = latest.versionNo ?? expectedMinVersion ?? versionNoRef.current
        if (latestVer <= versionNoRef.current && latestContent === serverContentRef.current) {
          return
        }
        if (isCurrentlyComposing()) return
        versionNoRef.current = latestVer
        serverContentRef.current = latestContent
        lastSavedContentRef.current = latestContent
        contentRef.current = latestContent
        getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(latestVer, latestContent)
        setServerContent(latestContent)
        setContent(latestContent)
        setVersionNo(latestVer)
        setRecoveredDraft(null)
        const nextSplit = splitMarkdownFrontmatter(latestContent)
        tiptapRef.current?.setMarkdown(nextSplit.body)
        syncNodeCacheVersion(latestVer, undefined, latestContent)
      } catch {
        // Non-blocking background fast-forward
      }
    },
    [spaceId, node.nodeId, isCurrentlyComposing, syncNodeCacheVersion],
  )

  useEffect(() => {
    return subscribeExternalNodeVersion(spaceId, node.nodeId, (event) => {
      if (
        event.versionNo > versionNoRef.current &&
        !isDirtyRef.current &&
        !collabProviderRef.current
      ) {
        void reloadLatestSilently(event.versionNo)
      }
    })
  }, [spaceId, node.nodeId, reloadLatestSilently])

  const externalNodeVersion = readNodeVersionNo(node)
  useEffect(() => {
    if (
      loading ||
      externalNodeVersion === undefined ||
      externalNodeVersion <= versionNoRef.current ||
      isDirtyRef.current ||
      savingRef.current ||
      collabProviderRef.current
    ) {
      return
    }
    void reloadLatestSilently(externalNodeVersion)
  }, [loading, externalNodeVersion, reloadLatestSilently])

  useEffect(() => {
    const controller = new AbortController()
    void loadDocument(controller.signal)
    return () => {
      controller.abort()
    }
  }, [loadDocument])

  // Reset collab provider when switching documents
  useEffect(() => {
    setCollabProvider(null)
  }, [spaceId, node.nodeId])

  // Destroy previous Yjs provider AFTER React unmounts TipTapCanvas/CodeMirror and detaches plugins
  useEffect(() => {
    if (!collabProvider) return
    return () => {
      collabProvider.destroy()
    }
  }, [collabProvider])

  // Gracefully exit realtime collab when the provider trips its circuit breaker or hits a fatal error
  useEffect(() => {
    if (!collabProvider) return
    let handledFatal = false
    return collabProvider.subscribeStatus((snap) => {
      if (handledFatal || (!snap.circuitOpen && !snap.fatal)) return
      handledFatal = true
      const msg =
        snap.error ||
        t('cloudDocs.collab.fallbackStandardNotice', {
          defaultValue: 'Realtime collaboration unavailable; returned to standard editing mode.',
        })
      toast.error(msg)
      setCollabProvider((cur) => (cur === collabProvider ? null : cur))
    })
  }, [collabProvider, t])

  // Auto-save unsaved edits to local IndexedDB draft (debounced 800ms)
  useEffect(() => {
    if (loading || !isDirty || collabProvider) return
    const timer = window.setTimeout(() => {
      void saveLocalDraft(spaceId, node.nodeId, versionNo, content).then(() => {
        setDraftSavedHint(true)
      })
    }, 800)
    return () => window.clearTimeout(timer)
  }, [loading, isDirty, collabProvider, spaceId, node.nodeId, versionNo, content])

  // Initial search query scroll & brief highlight
  useEffect(() => {
    if (loading || !initialSearchQuery?.trim() || !stageBodyRef.current) return
    const needle = initialSearchQuery.trim().toLowerCase()
    const walker = document.createTreeWalker(stageBodyRef.current, NodeFilter.SHOW_TEXT)
    let currentNode: globalThis.Node | null
    while ((currentNode = walker.nextNode())) {
      const text = currentNode.textContent?.toLowerCase() ?? ''
      if (text.includes(needle) && currentNode.parentElement) {
        currentNode.parentElement.scrollIntoView({ behavior: 'smooth', block: 'center' })
        break
      }
    }
  }, [loading, initialSearchQuery])

  // Parsed document structures
  const split = useMemo(() => splitMarkdownFrontmatter(content), [content])
  const frontmatter = useMemo(() => parseEditableFrontmatter(content), [content])
  const stats = useMemo(() => computeReadingStats(content), [content])
  const tocHeadings = useMemo(() => extractTocHeadings(content), [content])

  // Sync extracted checklist tasks to backend /doc-tasks/sync
  const syncTasksIfAny = useCallback(
    async (markdown: string) => {
      const tasks = extractDocumentTasks(markdown)
      if (tasks.length === 0) return
      try {
        await syncDocTasks(spaceId, node.nodeId, tasks)
      } catch {
        // Non-blocking: task sync is best-effort
      }
    },
    [spaceId, node.nodeId],
  )

  // Capture current live markdown synchronously (works in both standard and collab modes)
  const captureLiveMarkdown = useCallback((activeCollab: KanriYjsProvider | null): string => {
    if (activeCollab) {
      if (activeCollab.mode === 'page') {
        const curSplit = splitMarkdownFrontmatter(contentRef.current)
        const liveBody = tiptapRef.current
          ? cleanStandaloneNbspLines(tiptapRef.current.getMarkdown())
          : cleanStandaloneNbspLines(curSplit.body)
        return curSplit.rawHead + liveBody
      }
      return activeCollab.getText()
    }
    pageHeaderRef.current?.flushTitle()
    if (
      viewModeRef.current !== 'read' &&
      editorModeRef.current === 'wysiwyg' &&
      tiptapRef.current
    ) {
      const liveBody = cleanStandaloneNbspLines(tiptapRef.current.getMarkdown())
      const curSplit = splitMarkdownFrontmatter(contentRef.current)
      const liveFull = curSplit.rawHead + liveBody
      if (liveFull !== contentRef.current) {
        contentRef.current = liveFull
        setContent(liveFull)
      }
      return liveFull
    }
    const payloadSplit = splitMarkdownFrontmatter(contentRef.current)
    return payloadSplit.rawHead + cleanStandaloneNbspLines(payloadSplit.body)
  }, [])

  // Save document content via SaveCoordinator (REST) or archiveCollab (when Live Collab is active)
  const handleSave = useCallback(
    async (
      overrideContent?: string,
      customNote?: string,
      baseVersionOverride?: number,
    ): Promise<boolean> => {
      if (!canEdit) return false

      const noteText = (customNote ?? changeNoteRef.current).trim() || undefined
      const coordinator = getNodeSaveCoordinator<string>(spaceId, node.nodeId)

      // Strict Collab / REST mutual exclusion: NEVER call PUT /content while Yjs collab is active
      const activeCollab = collabProviderRef.current
      if (activeCollab) {
        if (savingRef.current) return false
        savingRef.current = true
        setSaving(true)
        try {
          const archived = await archiveCollab(spaceId, node.nodeId, { changeNote: noteText })
          const liveText = captureLiveMarkdown(activeCollab)
          const nextVer = archived.versionNo
          versionNoRef.current = nextVer
          serverContentRef.current = liveText
          lastSavedContentRef.current = liveText
          coordinator.seedState(nextVer, liveText)
          if (mountedRef.current) {
            setServerContent(liveText)
            setVersionNo(nextVer)
            if (archived.archivedAt) setUpdatedAt(archived.archivedAt)
            setChangeNote('')
            setSavePopoverOpen(false)
          }
          syncNodeCacheVersion(
            nextVer,
            {
              updatedAt: archived.archivedAt ?? nodeRef.current.updatedAt,
              sizeBytes: archived.sizeBytes,
              blobHash: archived.blobHash,
            },
            liveText,
          )
          toast.success(t('cloudDocs.collab.archivedToast', { version: nextVer }))
          onNodeSaved?.({
            ...nodeRef.current,
            versionNo: nextVer,
            updatedAt: archived.archivedAt ?? nodeRef.current.updatedAt,
          })
          return true
        } catch (err) {
          toast.error(mapApiError(err, t('cloudDocs.save.saveError')).message)
          return false
        } finally {
          savingRef.current = false
          if (mountedRef.current) setSaving(false)
        }
      }

      const rawPayload =
        overrideContent !== undefined ? overrideContent : captureLiveMarkdown(null)
      const payloadSplit = splitMarkdownFrontmatter(rawPayload)
      const payloadContent = payloadSplit.rawHead + cleanStandaloneNbspLines(payloadSplit.body)
      const baseVer = baseVersionOverride ?? versionNoRef.current

      // Deduplicate saves: never burn a new version when content is unchanged
      if (
        payloadContent === lastSavedContentRef.current &&
        baseVersionOverride === undefined &&
        !noteText
      ) {
        if (mountedRef.current) {
          setServerContent(payloadContent)
          setDraftSavedHint(false)
          setRecoveredDraft(null)
        }
        return true
      }

      if (baseVersionOverride !== undefined) {
        coordinator.seedState(baseVersionOverride, serverContentRef.current)
      }

      savingRef.current = true
      setSaving(true)
      let lastUpdatedNode: SpaceNode | null = null
      try {
        const outcome = await coordinator.requestSave({
          snapshot: payloadContent,
          baseVersionNo: baseVer,
          baseSnapshot: serverContentRef.current,
          conflictPolicy: normalizeConflictPolicy(siteConfig.portal?.editorConflictPolicy),
          maxTransientRetries: siteConfig.portal?.editorMaxTransientSaveRetries ?? 2,
          merger: (base, local, remote) => mergeMarkdown3Way(base, local, remote, i18n.language),
          readLatestContent: async () => {
            const latest = await nodesAPI.readNodeTextContent(spaceId, node.nodeId)
            return { content: latest.content ?? '', versionNo: latest.versionNo }
          },
          commit: async ({ snapshot, baseVersionNo, idempotencyKey }) => {
            const updated = await nodesAPI.updateFileContent(spaceId, node.nodeId, {
              baseVersionNo,
              content: snapshot,
              mimeType: nodeRef.current.mimeType || 'text/markdown',
              changeNote: noteText,
              idempotencyKey,
            })
            lastUpdatedNode = updated
            const nextVer = readNodeVersionNo(updated) ?? (baseVersionNo ?? baseVer) + 1
            return {
              versionNo: nextVer,
              updatedAt: updated.updatedAt,
              sizeBytes: updated.sizeBytes,
              blobHash: updated.blobHash,
              content: snapshot,
            }
          },
          onSaved: (res, savedSnapshot) => {
            const nextVer = res.versionNo
            versionNoRef.current = nextVer
            serverContentRef.current = savedSnapshot
            lastSavedContentRef.current = savedSnapshot
            if (mountedRef.current) {
              setServerContent(savedSnapshot)
              if (overrideContent !== undefined) {
                contentRef.current = savedSnapshot
                setContent(savedSnapshot)
              }
              setVersionNo(nextVer)
              setUpdatedAt(res.updatedAt ?? new Date().toISOString())
              setChangeNote('')
              setSavePopoverOpen(false)
              if (contentRef.current === savedSnapshot) {
                setDraftSavedHint(false)
                setRecoveredDraft(null)
              }
            }
            syncNodeCacheVersion(
              nextVer,
              lastUpdatedNode ?? {
                updatedAt: res.updatedAt,
                sizeBytes: res.sizeBytes,
                blobHash: res.blobHash,
              },
              savedSnapshot,
            )
            if (contentRef.current === savedSnapshot) {
              void clearLocalDraft(spaceId, node.nodeId)
            }
            toast.success(t('cloudDocs.save.savedToast', { version: nextVer }))
            onNodeSaved?.(
              lastUpdatedNode
                ? { ...lastUpdatedNode, versionNo: nextVer }
                : { ...nodeRef.current, versionNo: nextVer, updatedAt: res.updatedAt ?? nodeRef.current.updatedAt },
            )
            void syncTasksIfAny(savedSnapshot)
          },
          onAutoMerged: (merged, newVersionNo) => {
            versionNoRef.current = newVersionNo
            serverContentRef.current = merged
            lastSavedContentRef.current = merged
            contentRef.current = merged
            if (mountedRef.current) {
              setServerContent(merged)
              setContent(merged)
              setVersionNo(newVersionNo)
              setUpdatedAt(lastUpdatedNode?.updatedAt ?? new Date().toISOString())
              setChangeNote('')
              setSavePopoverOpen(false)
              setDraftSavedHint(false)
              setRecoveredDraft(null)
              if (!isCurrentlyComposing()) {
                const nextSplit = splitMarkdownFrontmatter(merged)
                tiptapRef.current?.setMarkdown(nextSplit.body)
              }
            }
            syncNodeCacheVersion(newVersionNo, lastUpdatedNode ?? undefined, merged)
            void clearLocalDraft(spaceId, node.nodeId)
            toast.success(t('cloudDocs.save.autoMergedToast', { version: newVersionNo }))
            onNodeSaved?.(
              lastUpdatedNode
                ? { ...lastUpdatedNode, versionNo: newVersionNo }
                : { ...nodeRef.current, versionNo: newVersionNo },
            )
            void syncTasksIfAny(merged)
          },
          onConflict: (payload) => {
            // Never clobber versionNoRef on conflict
            setConflictState({
              open: true,
              serverContent: payload.remoteSnapshot,
              serverVersionNo: payload.remoteVersionNo ?? baseVer + 1,
              updatedBy: payload.updatedBy,
              updatedAt: payload.updatedAt,
              sameActor: payload.sameActor,
              conflicts: payload.mergeResult?.conflicts,
              preMergedContent: payload.mergeResult?.merged,
            })
          },
          onError: (err) => {
            if (isApprovalRequiredError(err)) {
              if (onApprovalRequired) {
                onApprovalRequired(payloadContent, baseVer)
              } else {
                setApprovalModalState({ open: true, draft: payloadContent, baseVersion: baseVer })
              }
              return
            }
            toast.error(mapApiError(err, t('cloudDocs.save.saveError')).message)
          },
        })

        return outcome.status === 'saved' || outcome.status === 'auto_merged'
      } finally {
        savingRef.current = false
        if (mountedRef.current) {
          setSaving(false)
        }
      }
    },
    [
      canEdit,
      spaceId,
      node.nodeId,
      siteConfig.portal?.editorConflictPolicy,
      siteConfig.portal?.editorMaxTransientSaveRetries,
      i18n.language,
      t,
      captureLiveMarkdown,
      isCurrentlyComposing,
      onNodeSaved,
      onApprovalRequired,
      syncTasksIfAny,
      syncNodeCacheVersion,
    ],
  )

  // Focus-scoped Ctrl+S / Cmd+S shortcut (prevents Split View / Side Peek / hidden <Activity> double-fire)
  usePaneSaveShortcut(
    containerRef,
    () => {
      void handleSave()
    },
    canEdit,
    isPrimaryPane,
  )

  // Warn before closing/reloading tab with unsaved local edits
  useEffect(() => {
    if ((!isDirty && !saving) || collabProvider) return
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ''
    }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [isDirty, saving, collabProvider])

  const startCollabSession = useCallback(() => {
    if (collabProvider) return
    const targetMode = editorMode === 'markdown' ? 'code' : 'page'
    const provider = new KanriYjsProvider({
      spaceId,
      nodeId: node.nodeId,
      mode: targetMode,
      realtimeBaseUrl: siteConfig.portal.realtimeBaseUrl,
      user: {
        accountId: profile?.accountId,
        name: profile?.nickname || profile?.username || 'Collaborator',
        avatar: profile?.avatar,
      },
      onViewportFollow: (vp) => {
        if (typeof vp.scrollTopRatio === 'number') {
          const maxScroll = Math.max(1, document.documentElement.scrollHeight - window.innerHeight)
          window.scrollTo({ top: vp.scrollTopRatio * maxScroll, behavior: 'smooth' })
        }
      },
      onCheckpointed: (ver) => {
        const liveText = captureLiveMarkdown(provider)
        versionNoRef.current = ver
        serverContentRef.current = liveText
        lastSavedContentRef.current = liveText
        getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(ver, liveText)
        setVersionNo(ver)
        setServerContent(liveText)
        syncNodeCacheVersion(ver, undefined, liveText)
      },
      onExternalVersion: (ver) => {
        if (ver > versionNoRef.current) {
          versionNoRef.current = ver
          setVersionNo(ver)
          syncNodeCacheVersion(ver)
        }
      },
    })
    setCollabProvider(provider)
    if (canEdit) setViewMode('edit')
  }, [
    collabProvider,
    editorMode,
    spaceId,
    node.nodeId,
    siteConfig.portal.realtimeBaseUrl,
    profile,
    canEdit,
    captureLiveMarkdown,
    syncNodeCacheVersion,
  ])

  const handleToggleCollab = useCallback(async () => {
    if (collabProvider) {
      if (exitingCollabRef.current) return
      exitingCollabRef.current = true
      try {
        const latestText = captureLiveMarkdown(collabProvider)
        const snap = collabProvider.getStatus()
        // Clean Exit Handshake: flush & archive before WS teardown so v(N+1) and serverContent sync cleanly (eliminates RC-1)
        if (
          snap.status === 'connected' &&
          !snap.readOnly &&
          !snap.revoked &&
          latestText !== serverContentRef.current
        ) {
          try {
            const archived = await archiveCollab(spaceId, node.nodeId)
            const nextVer = archived.versionNo
            versionNoRef.current = nextVer
            serverContentRef.current = latestText
            lastSavedContentRef.current = latestText
            getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(nextVer, latestText)
            if (mountedRef.current) {
              setVersionNo(nextVer)
              setServerContent(latestText)
              if (archived.archivedAt) setUpdatedAt(archived.archivedAt)
            }
            syncNodeCacheVersion(
              nextVer,
              {
                updatedAt: archived.archivedAt ?? nodeRef.current.updatedAt,
                sizeBytes: archived.sizeBytes,
                blobHash: archived.blobHash,
              },
              latestText,
            )
          } catch {
            // Gracefully continue teardown even if final archive fails
          }
        }
        setCollabProvider(null)
        if (latestText) {
          contentRef.current = latestText
          setContent(latestText)
        }
      } finally {
        exitingCollabRef.current = false
      }
      return
    }
    if (isDirty) {
      setJoinCollabGuardOpen(true)
      return
    }
    startCollabSession()
  }, [
    collabProvider,
    captureLiveMarkdown,
    spaceId,
    node.nodeId,
    syncNodeCacheVersion,
    isDirty,
    startCollabSession,
  ])

  const handlePatchFrontmatter = (patch: FrontmatterUpdatePatch) => {
    const curSplit = splitMarkdownFrontmatter(contentRef.current)
    const nextHead = applyFrontmatterPatch(curSplit.rawHead, curSplit.eol, patch)
    const nextFull = nextHead + curSplit.body
    contentRef.current = nextFull
    setContent(nextFull)
    if (collabProvider && collabProvider.mode === 'page') {
      collabProvider.pageMeta.set('frontmatter', nextHead)
    }
  }

  const handleBodyChange = useCallback((nextBody: string) => {
    const cleanedBody = cleanStandaloneNbspLines(nextBody)
    const curSplit = splitMarkdownFrontmatter(contentRef.current)
    const nextFull = curSplit.rawHead + cleanedBody
    contentRef.current = nextFull
    setContent(nextFull)
  }, [])

  const handleSwitchEditorMode = useCallback(
    (nextMode: 'wysiwyg' | 'split' | 'markdown') => {
      if (
        (nextMode === 'split' || nextMode === 'markdown') &&
        editorModeRef.current === 'wysiwyg' &&
        !collabProviderRef.current
      ) {
        const curSplit = splitMarkdownFrontmatter(contentRef.current)
        const liveBody = tiptapRef.current ? tiptapRef.current.getMarkdown() : curSplit.body
        const cleanedFull = curSplit.rawHead + cleanStandaloneNbspLines(liveBody)
        if (cleanedFull !== contentRef.current) {
          contentRef.current = cleanedFull
          setContent(cleanedFull)
        }
      }
      setEditorMode(nextMode)
    },
    [setEditorMode],
  )

  const handleTitleCommit = async (nextTitle: string) => {
    handlePatchFrontmatter({ title: nextTitle })
    const ext = nodeName.includes('.') ? nodeName.slice(nodeName.lastIndexOf('.')) : '.md'
    const nextFilename = nextTitle.endsWith(ext) ? nextTitle : `${nextTitle}${ext}`
    if (nextFilename !== nodeName && canEdit) {
      try {
        const updated = await nodesAPI.updateNode(spaceId, node.nodeId, { name: nextFilename })
        setNodeName(updated.name)
        const nextVer = readNodeVersionNo(updated) ?? versionNoRef.current
        syncNodeCacheVersion(nextVer, updated)
        void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
        void queryClient.invalidateQueries({ queryKey: ['node', spaceId, node.nodeId, 'breadcrumbs'] })
        onNodeSaved?.(updated)
      } catch {
        // Keep frontmatter title even if rename is restricted
      }
    }
  }

  const handleUploadCover = async (file: File): Promise<string | null> => {
    try {
      const uploaded = await uploadCloudDocAttachment({
        spaceId,
        parentId: node.parentId ?? undefined,
        file,
        portal: siteConfig.portal,
      })
      return uploaded.uri
    } catch (err) {
      toast.error(mapApiError(err).message)
      return null
    }
  }

  const handleJumpToHeading = (item: TocHeadingItem) => {
    setActiveHeadingId(item.id)
    const container = stageBodyRef.current
    if (!container) return
    const byId = container.querySelector(`#${CSS.escape(item.id)}`)
    if (byId) {
      byId.scrollIntoView({ behavior: 'smooth', block: 'start' })
      return
    }
    const headings = container.querySelectorAll('h1, h2, h3, h4')
    const match = headings[item.index]
    if (match) match.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }

  const isCodeCollab = Boolean(collabProvider && collabProvider.mode === 'code')
  const isSplitMode = viewMode !== 'read' && !collabProvider && editorMode === 'split'
  const isSourceMode =
    viewMode !== 'read' && (isCodeCollab || (!collabProvider && editorMode === 'markdown'))
  const isIdeMode = isSplitMode || isSourceMode
  const isVisualEditMode =
    viewMode !== 'read' && canEdit && editorMode === 'wysiwyg' && !isCodeCollab

  const enabledSuites = siteConfig?.portal?.workspaceEnabledSuites
  const defaultEmbedKind = useMemo<SuiteEmbedKind | null>(() => {
    const first = EMBEDDABLE_SUITES.find((s) => isSuiteEnabled(s.creationSuite, enabledSuites))
    return first ? first.embedKind : null
  }, [enabledSuites])

  const sourceLineCount = useMemo(() => (content ? content.split(/\r?\n/).length : 0), [content])

  const handleCodeMirrorUploadFiles = async (files: File[]) => {
    for (const f of files) {
      const uri = await handleUploadCover(f)
      if (uri) {
        setContent((prev) => `${prev}\n\n![${f.name}](${uri})\n`)
      }
    }
  }

  const handleQuickInsertBlock = useCallback(
    (blockId: 'callout' | 'toggle' | 'code' | 'columns2' | 'table' | 'taskList' | 'suiteEmbed') => {
      const editor = tiptapRef.current?.getEditor()
      if (!editor || !editor.isEditable) return

      switch (blockId) {
        case 'callout':
          editor
            .chain()
            .focus()
            .insertContent({
              type: 'callout',
              attrs: { kind: 'note', title: '' },
              content: [{ type: 'paragraph' }],
            })
            .run()
          break
        case 'toggle':
          editor
            .chain()
            .focus()
            .insertContent({
              type: 'toggleDetails',
              attrs: { summary: '', open: true },
              content: [{ type: 'paragraph' }],
            })
            .run()
          break
        case 'code':
          if (editor.isActive('codeBlock')) {
            editor.chain().focus('end').insertContent({ type: 'codeBlock' }).run()
          } else {
            editor.chain().focus().toggleCodeBlock().run()
          }
          break
        case 'columns2':
          if (editor.schema.nodes.columnList && editor.schema.nodes.column) {
            if (typeof editor.commands.insertColumns === 'function') {
              editor.chain().focus().insertColumns(2).run()
            } else {
              editor
                .chain()
                .focus()
                .insertContent({
                  type: 'columnList',
                  attrs: { cols: 2 },
                  content: [
                    { type: 'column', content: [{ type: 'paragraph' }] },
                    { type: 'column', content: [{ type: 'paragraph' }] },
                  ],
                })
                .run()
            }
          } else {
            editor.chain().focus().insertTable({ rows: 1, cols: 2, withHeaderRow: false }).run()
          }
          break
        case 'table':
          editor.chain().focus().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()
          break
        case 'taskList':
          editor.chain().focus().toggleTaskList().run()
          break
        case 'suiteEmbed':
          if (defaultEmbedKind && editor.schema.nodes.suiteEmbed) {
            editor
              .chain()
              .focus()
              .insertContent({
                type: 'suiteEmbed',
                attrs: {
                  spaceId,
                  nodeId: '',
                  embedKind: defaultEmbedKind,
                  title: '',
                  height: 420,
                },
              })
              .run()
          }
          break
      }
    },
    [defaultEmbedKind, spaceId],
  )

  const stageContainerClass = isIdeMode
    ? 'max-w-none w-full px-3 sm:px-5'
    : stageWidth === 'full'
      ? 'max-w-none px-4 sm:px-8'
      : stageWidth === 'wide'
        ? 'max-w-[980px] px-4 sm:px-8'
        : 'max-w-[760px] px-4 sm:px-8'

  const effectiveTitle = frontmatter.title || nodeName.replace(/\.(md|markdown|kdoc)$/i, '')
  const aiEnabled = Boolean(siteConfig.ai?.enabled && siteConfig.ai?.editorAssistEnabled !== false)

  const projectedStageStatus = useMemo(() => {
    if (!hasHeaderSlot || loading) return null
    if (collabProvider) {
      return <CollabTopbarStatus provider={collabProvider} />
    }
    if (!canEdit) return null
    const label = saving
      ? t('cloudDocs.save.saving')
      : isDirty
        ? draftSavedHint
          ? t('cloudDocs.save.draftSaved')
          : t('cloudDocs.save.unsaved')
        : `${t('cloudDocs.save.upToDate')} v${versionNo}`
    return (
      <span className="truncate text-[11px] tabular-nums text-muted-foreground">
        {label}
      </span>
    )
  }, [hasHeaderSlot, loading, collabProvider, canEdit, saving, isDirty, draftSavedHint, versionNo, t])

  const projectedStageActions = useMemo(() => {
    if (!hasHeaderSlot || loading) return null
    return (
      <div className="flex items-center gap-1">
        {canEdit && (
          <div className="inline-flex items-center rounded-md border border-border/70 bg-muted/40 p-0.5 text-[11px]">
            <button
              type="button"
              onClick={() => setViewMode('read')}
              title={t('cloudDocs.mode.read')}
              className={cn(
                'inline-flex h-6 items-center gap-1 rounded px-2 font-medium transition-colors cursor-pointer',
                viewMode === 'read'
                  ? 'bg-background text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Eye className="size-3" />
              <span className="hidden xl:inline">{t('cloudDocs.mode.read')}</span>
            </button>
            <button
              type="button"
              onClick={() => setViewMode('edit')}
              title={t('cloudDocs.mode.edit')}
              className={cn(
                'inline-flex h-6 items-center gap-1 rounded px-2 font-medium transition-colors cursor-pointer',
                viewMode === 'edit'
                  ? 'bg-background text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Pencil className="size-3" />
              <span className="hidden xl:inline">{t('cloudDocs.mode.edit')}</span>
            </button>
            <button
              type="button"
              onClick={() => setViewMode('suggest')}
              title={t('cloudDocs.mode.suggest')}
              className={cn(
                'inline-flex h-6 items-center gap-1 rounded px-2 font-medium transition-colors cursor-pointer',
                viewMode === 'suggest'
                  ? 'bg-background text-primary shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <GitPullRequestArrow className="size-3" />
              <span className="hidden xl:inline">{t('cloudDocs.mode.suggest')}</span>
            </button>
          </div>
        )}

        {viewMode !== 'read' && !collabProvider && (
          <div className="hidden items-center rounded-md border border-border/70 bg-muted/40 p-0.5 text-[11px] md:inline-flex">
            <button
              type="button"
              onClick={() => handleSwitchEditorMode('wysiwyg')}
              title={t('cloudDocs.mode.wysiwyg')}
              className={cn(
                'inline-flex h-6 items-center gap-1 rounded px-1.5 transition-colors cursor-pointer',
                editorMode === 'wysiwyg'
                  ? 'bg-background font-medium text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Sparkles className="size-3" />
            </button>
            <button
              type="button"
              onClick={() => handleSwitchEditorMode('split')}
              title={t('cloudDocs.mode.split')}
              className={cn(
                'inline-flex h-6 items-center gap-1 rounded px-1.5 transition-colors cursor-pointer',
                editorMode === 'split'
                  ? 'bg-background font-medium text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Columns2 className="size-3" />
            </button>
            <button
              type="button"
              onClick={() => handleSwitchEditorMode('markdown')}
              title={t('cloudDocs.mode.markdown')}
              className={cn(
                'inline-flex h-6 items-center gap-1 rounded px-1.5 transition-colors cursor-pointer',
                editorMode === 'markdown'
                  ? 'bg-background font-medium text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Code2 className="size-3" />
            </button>
          </div>
        )}

        {canEdit && !lockedByOther && siteConfig.features.collabEnabled && (
          <Button
            type="button"
            size="sm"
            variant={collabProvider ? 'secondary' : 'outline'}
            onClick={() => void handleToggleCollab()}
            className={cn(
              'h-7 gap-1 px-2 text-xs',
              collabProvider && 'border-primary/40 text-primary',
            )}
          >
            <Radio className={cn('size-3.5', collabProvider && 'animate-pulse')} />
            <span className="hidden lg:inline">
              {collabProvider ? t('cloudDocs.collab.leave') : t('cloudDocs.collab.join')}
            </span>
          </Button>
        )}

        {openSuggestionsCount > 0 && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => setSuggestionsOpen(true)}
            className="h-7 gap-1 px-2 text-xs"
            title={t('cloudDocs.suggestions.title')}
          >
            <GitPullRequestArrow className="size-3.5" />
            <Badge variant="secondary" className="h-4 px-1 tabular-nums text-[10px]">
              {openSuggestionsCount}
            </Badge>
          </Button>
        )}

        {canEdit && !collabProvider && (viewMode !== 'read' || isDirty) && (
          <div className="flex items-center">
            <Button
              type="button"
              size="sm"
              disabled={saving || !isDirty}
              onClick={() => void handleSave()}
              className="h-7 gap-1 rounded-r-none px-2.5 text-xs"
              data-testid="cloud-doc-save-btn"
            >
              {saving ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : isDirty ? (
                <Save className="size-3.5" />
              ) : (
                <Check className="size-3.5" />
              )}
              <span>{t('cloudDocs.save.save')}</span>
            </Button>
            <Popover open={savePopoverOpen} onOpenChange={setSavePopoverOpen}>
              <PopoverTrigger asChild>
                <Button
                  type="button"
                  size="sm"
                  disabled={saving}
                  className="h-7 rounded-l-none border-l border-primary-foreground/20 px-1.5"
                >
                  <ChevronDown className="size-3" />
                </Button>
              </PopoverTrigger>
              <PopoverContent align="end" className="w-72 space-y-2.5 p-3">
                <Input
                  value={changeNote}
                  onChange={(e) => setChangeNote(e.target.value)}
                  placeholder={t('cloudDocs.save.changeNotePlaceholder')}
                  className="h-8 text-xs"
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing || e.keyCode === 229) return
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      void handleSave(undefined, changeNote)
                    }
                  }}
                />
                <Button
                  type="button"
                  size="sm"
                  disabled={saving || !isDirty}
                  className="h-8 w-full text-xs"
                  onClick={() => void handleSave(undefined, changeNote)}
                >
                  {t('cloudDocs.save.saveWithNote')}
                </Button>
              </PopoverContent>
            </Popover>
          </div>
        )}

        <ExportAndPresentationMenu
          filename={nodeName}
          title={effectiveTitle}
          markdown={content}
          canEdit={canEdit}
          contentElementRef={stageBodyRef}
          onOpenPresentation={() => setPresentationOpen(true)}
          onImportMarkdown={(imported) => {
            const nextFull = split.rawHead + imported
            setContent(nextFull)
            tiptapRef.current?.setMarkdown(imported)
            if (canEdit) setViewMode('edit')
          }}
          onUploadDocxImage={handleUploadCover}
        />
      </div>
    )
  }, [
    hasHeaderSlot,
    loading,
    canEdit,
    viewMode,
    collabProvider,
    editorMode,
    lockedByOther,
    siteConfig.features.collabEnabled,
    handleToggleCollab,
    handleSwitchEditorMode,
    openSuggestionsCount,
    saving,
    isDirty,
    handleSave,
    savePopoverOpen,
    changeNote,
    nodeName,
    effectiveTitle,
    content,
    split.rawHead,
    t,
  ])

  useRegisterNodeShellHeaderSlot(projectedStageActions, projectedStageStatus)

  if (loading) {
    return (
      <div className="flex min-h-[420px] items-center justify-center">
        <Loader2 className="size-6 animate-spin text-muted-foreground" />
      </div>
    )
  }

  return (
    <div
      ref={containerRef}
      onCompositionStart={() => {
        isComposingRef.current = true
      }}
      onCompositionEnd={() => {
        isComposingRef.current = false
      }}
      className={cn('relative w-full', isIdeMode ? 'pb-8' : 'pb-20')}
      data-testid="cloud-doc-editor-view"
    >
      {/* Standalone fallback bar ONLY when rendered outside NodeCollaborationShell */}
      {!hasHeaderSlot && (
        <div className="sticky top-0 z-30 border-b border-border/50 bg-background/85 backdrop-blur-md print:hidden">
        <div
          className={cn(
            'mx-auto flex flex-wrap items-center justify-between gap-2 py-2',
            isIdeMode ? 'max-w-none px-3 sm:px-5' : 'max-w-7xl px-4 sm:px-6',
          )}
        >
          {/* Left: Reading / Editing / Suggesting + Editor Mode (WYSIWYG / Split / Markdown) */}
          <div className="flex flex-wrap items-center gap-1.5">
            {canEdit ? (
              <div className="inline-flex items-center rounded-lg border bg-muted/40 p-0.5 text-xs">
                <button
                  type="button"
                  onClick={() => setViewMode('read')}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md px-2.5 font-medium transition-colors',
                    viewMode === 'read'
                      ? 'bg-background text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <Eye className="size-3.5" />
                  <span>{t('cloudDocs.mode.read')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setViewMode('edit')}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md px-2.5 font-medium transition-colors',
                    viewMode === 'edit'
                      ? 'bg-background text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <Pencil className="size-3.5" />
                  <span>{t('cloudDocs.mode.edit')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setViewMode('suggest')}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md px-2.5 font-medium transition-colors',
                    viewMode === 'suggest'
                      ? 'bg-background text-primary shadow-xs'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <GitPullRequestArrow className="size-3.5" />
                  <span>{t('cloudDocs.mode.suggest')}</span>
                </button>
              </div>
            ) : (
              <Badge variant="secondary" className="h-7 gap-1 px-2.5 text-xs">
                <Lock className="size-3" />
                <span>
                  {lockedByOther
                    ? t('cloudDocs.mode.readOnlyLocked')
                    : t('cloudDocs.mode.readOnlyPermission')}
                </span>
              </Badge>
            )}

            {/* WYSIWYG / Split / Markdown mode switcher when editing */}
            {viewMode !== 'read' && !collabProvider && (
              <div className="inline-flex items-center rounded-lg border bg-muted/40 p-0.5 text-xs">
                <button
                  type="button"
                  onClick={() => handleSwitchEditorMode('wysiwyg')}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md px-2 transition-colors',
                    editorMode === 'wysiwyg'
                      ? 'bg-background font-medium text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <Sparkles className="size-3.5" />
                  <span className="hidden sm:inline">{t('cloudDocs.mode.wysiwyg')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => handleSwitchEditorMode('split')}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md px-2 transition-colors',
                    editorMode === 'split'
                      ? 'bg-background font-medium text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <Columns2 className="size-3.5" />
                  <span className="hidden sm:inline">{t('cloudDocs.mode.split')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => handleSwitchEditorMode('markdown')}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md px-2 transition-colors',
                    editorMode === 'markdown'
                      ? 'bg-background font-medium text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <Code2 className="size-3.5" />
                  <span className="hidden sm:inline">{t('cloudDocs.mode.markdown')}</span>
                </button>
              </div>
            )}
          </div>

          {/* Right: Collab toggle, Suggestions drawer trigger, Save controls, Export & Present */}
          <div className="flex flex-wrap items-center gap-1.5">
            {canEdit && !lockedByOther && siteConfig.features.collabEnabled && (
              <Button
                type="button"
                size="sm"
                variant={collabProvider ? 'secondary' : 'outline'}
                onClick={() => void handleToggleCollab()}
                className={cn(
                  'h-8 gap-1.5 px-2.5 text-xs',
                  collabProvider && 'border-primary/40 text-primary',
                )}
              >
                <Radio className={cn('size-3.5', collabProvider && 'animate-pulse')} />
                <span>
                  {collabProvider ? t('cloudDocs.collab.leave') : t('cloudDocs.collab.join')}
                </span>
              </Button>
            )}

            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => setSuggestionsOpen(true)}
              className="h-8 gap-1.5 px-2.5 text-xs"
            >
              <GitPullRequestArrow className="size-3.5" />
              <span className="hidden lg:inline">{t('cloudDocs.suggestions.title')}</span>
              {openSuggestionsCount > 0 && (
                <Badge variant="secondary" className="h-4 px-1.5 tabular-nums text-[10px]">
                  {openSuggestionsCount}
                </Badge>
              )}
            </Button>

            {canEdit && !collabProvider && (viewMode !== 'read' || isDirty) && (
              <div className="flex items-center">
                <span className="mr-2 hidden text-[11px] text-muted-foreground md:inline">
                  {saving
                    ? t('cloudDocs.save.saving')
                    : isDirty
                      ? draftSavedHint
                        ? t('cloudDocs.save.draftSaved')
                        : t('cloudDocs.save.unsaved')
                      : t('cloudDocs.save.upToDate')}
                </span>
                <Button
                  type="button"
                  size="sm"
                  disabled={saving || !isDirty}
                  onClick={() => void handleSave()}
                  className="h-8 gap-1.5 rounded-r-none px-3 text-xs"
                  data-testid="cloud-doc-save-btn"
                >
                  {saving ? (
                    <Loader2 className="size-3.5 animate-spin" />
                  ) : isDirty ? (
                    <Save className="size-3.5" />
                  ) : (
                    <Check className="size-3.5" />
                  )}
                  <span>{t('cloudDocs.save.save')}</span>
                </Button>
                <Popover open={savePopoverOpen} onOpenChange={setSavePopoverOpen}>
                  <PopoverTrigger asChild>
                    <Button
                      type="button"
                      size="sm"
                      disabled={saving}
                      className="h-8 rounded-l-none border-l border-primary-foreground/20 px-1.5"
                    >
                      <ChevronDown className="size-3.5" />
                    </Button>
                  </PopoverTrigger>
                  <PopoverContent align="end" className="w-72 space-y-2.5 p-3">
                    <Input
                      value={changeNote}
                      onChange={(e) => setChangeNote(e.target.value)}
                      placeholder={t('cloudDocs.save.changeNotePlaceholder')}
                      className="h-8 text-xs"
                      onKeyDown={(e) => {
                        if (e.nativeEvent.isComposing || e.keyCode === 229) return
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          void handleSave(undefined, changeNote)
                        }
                      }}
                    />
                    <Button
                      type="button"
                      size="sm"
                      disabled={saving || !isDirty}
                      className="h-8 w-full text-xs"
                      onClick={() => void handleSave(undefined, changeNote)}
                    >
                      {t('cloudDocs.save.saveWithNote')}
                    </Button>
                  </PopoverContent>
                </Popover>
              </div>
            )}

            <ExportAndPresentationMenu
              filename={nodeName}
              title={effectiveTitle}
              markdown={content}
              canEdit={canEdit}
              contentElementRef={stageBodyRef}
              onOpenPresentation={() => setPresentationOpen(true)}
              onImportMarkdown={(imported) => {
                const nextFull = split.rawHead + imported
                setContent(nextFull)
                tiptapRef.current?.setMarkdown(imported)
                if (canEdit) setViewMode('edit')
              }}
              onUploadDocxImage={handleUploadCover}
            />
          </div>
        </div>
      </div>
      )}

      {/* Main Document Stage */}
      <div
        className={cn(
          'mx-auto w-full transition-[max-width] duration-200',
          isIdeMode ? 'pt-3' : viewMode === 'read' ? 'pt-8' : 'pt-6',
          stageContainerClass,
        )}
      >
        {/* Banners: Collab Presence, Track Changes, Local Draft Recovery */}
        {(collabProvider ||
          viewMode === 'suggest' ||
          openSuggestionsCount > 0 ||
          (recoveredDraft && !collabProvider)) && (
          <div className={cn('space-y-2.5', isIdeMode ? 'mb-3' : 'mb-4')}>
            {collabProvider && (
              <CollabPresenceBar
                provider={collabProvider}
                spaceId={spaceId}
                nodeId={node.nodeId}
                changeNote={changeNote}
                onlyShowOnAlert={hasHeaderSlot}
                onArchived={(res) => {
                  const liveText = captureLiveMarkdown(collabProvider)
                  versionNoRef.current = res.versionNo
                  serverContentRef.current = liveText
                  lastSavedContentRef.current = liveText
                  getNodeSaveCoordinator<string>(spaceId, node.nodeId).seedState(
                    res.versionNo,
                    liveText,
                  )
                  setVersionNo(res.versionNo)
                  setServerContent(liveText)
                  if (res.archivedAt) setUpdatedAt(res.archivedAt)
                  syncNodeCacheVersion(
                    res.versionNo,
                    {
                      updatedAt: res.archivedAt ?? nodeRef.current.updatedAt,
                      sizeBytes: res.sizeBytes,
                      blobHash: res.blobHash,
                    },
                    liveText,
                  )
                }}
              />
            )}

            {(viewMode === 'suggest' || openSuggestionsCount > 0) && (
              <div
                className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/25 bg-primary/[0.04] px-3.5 py-2 text-xs print:hidden"
                data-testid="cloud-doc-track-changes-bar"
              >
                <div className="flex items-center gap-2">
                  <GitPullRequestArrow className="size-3.5 text-primary" />
                  <span className="font-medium text-foreground">
                    {t('cloudDocs.suggestions.title')}
                  </span>
                  {openSuggestionsCount > 0 && (
                    <Badge variant="secondary" className="h-5 tabular-nums text-[10px]">
                      {t('cloudDocs.suggestions.badge', { count: openSuggestionsCount })}
                    </Badge>
                  )}
                </div>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 bg-background text-xs"
                  onClick={() => setSuggestionsOpen(true)}
                >
                  {t('cloudDocs.suggestions.proposeTitle')}
                </Button>
              </div>
            )}

            {recoveredDraft && !collabProvider && (
              <div
                className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-900 dark:text-amber-200 print:hidden"
                data-testid="cloud-doc-draft-recovery"
              >
                <div className="flex items-center gap-2">
                  <History className="size-4 shrink-0" />
                  <div>
                    <p className="font-semibold">{t('cloudDocs.draft.recoveryTitle')}</p>
                    <p className="opacity-85">
                      {t('cloudDocs.draft.recoveryDesc', {
                        time: formatRelativeTime(recoveredDraft.updatedAt, i18n.language),
                      })}
                    </p>
                  </div>
                </div>
                <div className="flex items-center gap-1.5">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 bg-background text-xs"
                    onClick={() => {
                      setContent(recoveredDraft.content)
                      const nextSplit = splitMarkdownFrontmatter(recoveredDraft.content)
                      tiptapRef.current?.setMarkdown(nextSplit.body)
                      setRecoveredDraft(null)
                      if (canEdit) setViewMode('edit')
                    }}
                  >
                    {t('cloudDocs.draft.restore')}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 text-xs"
                    onClick={async () => {
                      await clearLocalDraft(spaceId, node.nodeId)
                      setRecoveredDraft(null)
                    }}
                  >
                    {t('cloudDocs.draft.discard')}
                  </Button>
                </div>
              </div>
            )}
          </div>
        )}

        {/* Page Header (Cover, Icon, Inline Title, Width, Frontmatter, CJK Stats) */}
        <PageHeaderBar
          ref={pageHeaderRef}
          title={nodeName}
          frontmatter={frontmatter}
          stats={stats}
          versionNo={versionNo}
          updatedAt={updatedAt}
          stageWidth={stageWidth}
          editable={viewMode !== 'read' && canEdit}
          canUploadCover={canEdit}
          hideCover={isIdeMode}
          compact={isIdeMode}
          onTitleCommit={(next) => void handleTitleCommit(next)}
          onPatchFrontmatter={handlePatchFrontmatter}
          onStageWidthChange={setStageWidth}
          onUploadCoverImage={handleUploadCover}
          onEnterToBody={() => tiptapRef.current?.focus('start')}
        />

        {/* Core Stage: Reading Canvas vs WYSIWYG vs Split IDE vs Source IDE */}
        <div ref={stageBodyRef} className={cn(isIdeMode ? 'mt-3' : viewMode === 'read' ? 'mt-5' : 'mt-4')}>
          {viewMode === 'read' ? (
            <WikiReadCanvas
              markdown={content}
              canEdit={canEdit}
              onStartEditing={() => setViewMode('edit')}
              onRequestComment={onRequestCommentSelection}
              onProposeSuggestion={(quote) => {
                setSuggestionQuote(quote)
                setSuggestionsOpen(true)
              }}
            />
          ) : isSourceMode ? (
            <section
              className="flex h-[calc(100dvh-148px)] min-h-[520px] flex-col overflow-hidden rounded-xl border border-border/75 bg-card/50 shadow-xs"
              data-testid="cloud-doc-source-ide"
            >
              <div className="flex h-9 shrink-0 items-center justify-between border-b border-border/60 bg-muted/40 px-3.5 text-xs">
                <span className="inline-flex items-center gap-1.5 font-medium text-foreground/85">
                  <Code2 className="size-3.5 text-muted-foreground" />
                  {t('cloudDocs.ide.markdownSource', { defaultValue: 'Markdown 源码' })}
                </span>
                <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                  GFM · {sourceLineCount} lines
                </span>
              </div>
              <div className="min-h-0 flex-1 overflow-y-auto [&_[data-testid=cloud-doc-codemirror]]:min-h-full [&_[data-testid=cloud-doc-codemirror]]:rounded-none [&_[data-testid=cloud-doc-codemirror]]:border-0 [&_[data-testid=cloud-doc-codemirror]]:bg-transparent">
                <CodeMirrorMarkdownEditor
                  value={content}
                  readOnly={!canEdit}
                  collabProvider={isCodeCollab ? collabProvider : null}
                  onChange={setContent}
                  onUploadFiles={isCodeCollab ? undefined : handleCodeMirrorUploadFiles}
                />
              </div>
            </section>
          ) : isSplitMode ? (
            <div
              className="grid h-[calc(100dvh-148px)] min-h-[520px] grid-cols-1 gap-4 lg:grid-cols-2"
              data-testid="cloud-doc-split-ide"
            >
              <section className="flex min-h-0 flex-col overflow-hidden rounded-xl border border-border/75 bg-card/50 shadow-xs">
                <div className="flex h-9 shrink-0 items-center justify-between border-b border-border/60 bg-muted/40 px-3.5 text-xs">
                  <span className="inline-flex items-center gap-1.5 font-medium text-foreground/85">
                    <Code2 className="size-3.5 text-muted-foreground" />
                    {t('cloudDocs.ide.markdownSource', { defaultValue: 'Markdown 源码' })}
                  </span>
                  <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                    GFM · {sourceLineCount} lines
                  </span>
                </div>
                <div className="min-h-0 flex-1 overflow-y-auto [&_[data-testid=cloud-doc-codemirror]]:min-h-full [&_[data-testid=cloud-doc-codemirror]]:rounded-none [&_[data-testid=cloud-doc-codemirror]]:border-0 [&_[data-testid=cloud-doc-codemirror]]:bg-transparent">
                  <CodeMirrorMarkdownEditor
                    value={content}
                    readOnly={!canEdit}
                    onChange={setContent}
                    onUploadFiles={handleCodeMirrorUploadFiles}
                  />
                </div>
              </section>

              <section className="flex min-h-0 flex-col overflow-hidden rounded-xl border border-border/75 bg-background shadow-xs">
                <div className="flex h-9 shrink-0 items-center justify-between border-b border-border/60 bg-muted/40 px-3.5 text-xs">
                  <span className="inline-flex items-center gap-1.5 font-medium text-foreground/85">
                    <Eye className="size-3.5 text-muted-foreground" />
                    {t('cloudDocs.ide.livePreview', { defaultValue: '实时阅读预览' })}
                  </span>
                  <span className="tabular-nums text-[11px] text-muted-foreground">
                    {t('cloudDocs.header.words', { count: stats.words })}
                  </span>
                </div>
                <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
                  <WikiReadCanvas
                    markdown={content}
                    onRequestComment={onRequestCommentSelection}
                    onProposeSuggestion={(quote) => {
                      setSuggestionQuote(quote)
                      setSuggestionsOpen(true)
                    }}
                  />
                </div>
              </section>
            </div>
          ) : (
            <>
              <TipTapCanvas
                key={`${spaceId}:${node.nodeId}:${collabProvider ? collabProvider.sessionId : 'standalone'}`}
                ref={tiptapRef}
                spaceId={spaceId}
                nodeId={node.nodeId}
                parentId={node.parentId ?? undefined}
                initialBody={split.body}
                editable={canEdit}
                suggestingMode={viewMode === 'suggest'}
                suggestingAuthor={profile?.nickname || profile?.username || ''}
                aiEnabled={aiEnabled}
                canUpload={canEdit}
                maxFileBytes={siteConfig.storage?.globalMaxFileBytes || 100 * 1024 * 1024}
                portalConfig={siteConfig.portal}
                collabProvider={collabProvider}
                extraExtensions={extraExtensions}
                onBodyChange={handleBodyChange}
                onRequestCommentSelection={onRequestCommentSelection}
                onProposeSuggestion={(quote) => {
                  setSuggestionQuote(quote)
                  setSuggestionsOpen(true)
                }}
                onFrontmatterFromCollab={(rawFm) => {
                  setContent((prev) => {
                    const cur = splitMarkdownFrontmatter(prev)
                    return rawFm + cur.body
                  })
                }}
              />

              {/* Calm single-row starter strip shown only when document body is empty/minimal */}
              {isVisualEditMode && stats.words <= 5 && (
                <div
                  className="mt-6 flex items-center justify-between gap-2 overflow-x-auto rounded-xl border border-border/55 bg-muted/20 px-3 py-2 print:hidden"
                  data-testid="cloud-doc-quick-insert-bar"
                >
                  <div className="flex shrink-0 items-center gap-1.5 whitespace-nowrap">
                    <span className="mr-1 text-[11px] font-medium text-muted-foreground">
                      {t('cloudDocs.quickInsert.label')}
                    </span>
                    <button
                      type="button"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => handleQuickInsertBlock('callout')}
                      className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full border border-border/70 bg-background px-2.5 text-[11px] font-medium text-foreground/85 transition-colors hover:border-primary/40 hover:bg-primary/5 hover:text-foreground"
                    >
                      <Info className="size-3 text-sky-600 dark:text-sky-400" />
                      <span>{t('cloudDocs.quickInsert.callout')}</span>
                    </button>
                    <button
                      type="button"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => handleQuickInsertBlock('toggle')}
                      className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full border border-border/70 bg-background px-2.5 text-[11px] font-medium text-foreground/85 transition-colors hover:border-primary/40 hover:bg-primary/5 hover:text-foreground"
                    >
                      <ChevronRight className="size-3 text-muted-foreground" />
                      <span>{t('cloudDocs.quickInsert.toggle')}</span>
                    </button>
                    <button
                      type="button"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => handleQuickInsertBlock('code')}
                      className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full border border-border/70 bg-background px-2.5 text-[11px] font-medium text-foreground/85 transition-colors hover:border-primary/40 hover:bg-primary/5 hover:text-foreground"
                    >
                      <Code2 className="size-3 text-violet-600 dark:text-violet-400" />
                      <span>{t('cloudDocs.quickInsert.code')}</span>
                    </button>
                    <button
                      type="button"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => handleQuickInsertBlock('columns2')}
                      className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full border border-border/70 bg-background px-2.5 text-[11px] font-medium text-foreground/85 transition-colors hover:border-primary/40 hover:bg-primary/5 hover:text-foreground"
                    >
                      <Columns2 className="size-3 text-emerald-600 dark:text-emerald-400" />
                      <span>{t('cloudDocs.quickInsert.columns2')}</span>
                    </button>
                    <button
                      type="button"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => handleQuickInsertBlock('table')}
                      className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full border border-border/70 bg-background px-2.5 text-[11px] font-medium text-foreground/85 transition-colors hover:border-primary/40 hover:bg-primary/5 hover:text-foreground"
                    >
                      <Table2 className="size-3 text-amber-600 dark:text-amber-400" />
                      <span>{t('cloudDocs.quickInsert.table')}</span>
                    </button>
                    <button
                      type="button"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => handleQuickInsertBlock('taskList')}
                      className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full border border-border/70 bg-background px-2.5 text-[11px] font-medium text-foreground/85 transition-colors hover:border-primary/40 hover:bg-primary/5 hover:text-foreground"
                    >
                      <CheckSquare className="size-3 text-primary" />
                      <span>{t('cloudDocs.quickInsert.taskList')}</span>
                    </button>
                    {defaultEmbedKind && (
                      <button
                        type="button"
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={() => handleQuickInsertBlock('suiteEmbed')}
                        className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full border border-border/70 bg-background px-2.5 text-[11px] font-medium text-foreground/85 transition-colors hover:border-primary/40 hover:bg-primary/5 hover:text-foreground"
                      >
                        <Layers className="size-3 text-indigo-600 dark:text-indigo-400" />
                        <span>{t('cloudDocs.quickInsert.suiteEmbed')}</span>
                      </button>
                    )}
                  </div>

                  <span className="hidden shrink-0 items-center gap-1 whitespace-nowrap text-[11px] text-muted-foreground sm:inline-flex">
                    <span>{t('cloudDocs.quickInsert.slashPrefix')}</span>
                    <kbd className="rounded border border-border/80 bg-background px-1.5 py-0.5 font-mono text-[10px] font-semibold text-foreground shadow-2xs">
                      /
                    </kbd>
                    <span>{t('cloudDocs.quickInsert.slashSuffix')}</span>
                  </span>
                </div>
              )}
            </>
          )}
        </div>

        {/* Inline Child Sub-pages Section (Notion / Feishu Wiki Hierarchy) */}
        <ChildSubpagesSection
          spaceId={spaceId}
          parentNodeId={node.nodeId}
          canCreate={canEdit}
        />

        {/* Bottom Emoji & Kaomoji Reactions Bar */}
        <DocumentReactionsBar
          spaceId={spaceId}
          nodeId={node.nodeId}
          authenticated={session.authenticated}
        />
      </div>

      {/* Right-Edge Hover-Expandable Mini-TOC Outline Rail (hidden in full-width IDE mode) */}
      {!isIdeMode && (
        <MiniTocRail
          headings={tocHeadings}
          activeId={activeHeadingId}
          onJumpToHeading={handleJumpToHeading}
        />
      )}

      {/* Track Changes & Suggestions Drawer */}
      <TrackChangesDrawer
        open={suggestionsOpen}
        onOpenChange={setSuggestionsOpen}
        spaceId={spaceId}
        nodeId={node.nodeId}
        canEdit={canEdit}
        myAccountId={myAccountId}
        initialQuote={suggestionQuote}
        onOpenCountChange={setOpenSuggestionsCount}
        onAcceptReplace={(quote, proposed) => {
          if (!quote || !content.includes(quote)) return
          const next = content.replace(quote, proposed)
          setContent(next)
          const nextSplit = splitMarkdownFrontmatter(next)
          tiptapRef.current?.setMarkdown(nextSplit.body)
          void handleSave(next, 'Accepted track changes suggestion')
        }}
      />

      {/* 409 Conflict Side-by-Side Diff Merge Modal */}
      <ConflictMergeModal
        open={conflictState.open}
        onOpenChange={(open) => setConflictState((s) => ({ ...s, open }))}
        filename={nodeName}
        localDraft={content}
        serverContent={conflictState.serverContent}
        serverVersionNo={conflictState.serverVersionNo}
        updatedBy={conflictState.updatedBy}
        updatedAt={conflictState.updatedAt}
        sameActor={conflictState.sameActor}
        conflicts={conflictState.conflicts}
        preMergedContent={conflictState.preMergedContent}
        saving={saving}
        onDiscardAndReload={async () => {
          await clearLocalDraft(spaceId, node.nodeId)
          setConflictState((s) => ({ ...s, open: false }))
          void loadDocument()
        }}
        onSaveMerged={async (mergedContent) => {
          const targetBaseVer = conflictState.serverVersionNo
          setConflictState((s) => ({ ...s, open: false }))
          const ok = await handleSave(mergedContent, 'Resolved version conflict', targetBaseVer)
          if (ok) {
            const nextSplit = splitMarkdownFrontmatter(mergedContent)
            tiptapRef.current?.setMarkdown(nextSplit.body)
          }
        }}
        onSaveAsNewFile={async (newName, mergedContent) => {
          const created = await nodesAPI.createFile(spaceId, {
            parentId: node.parentId ?? undefined,
            name: newName,
            content: mergedContent,
            mimeType: node.mimeType || 'text/markdown',
          })
          toast.success(
            t('cloudDocs.save.savedToast', { version: readNodeVersionNo(created) ?? 1 }),
          )
          onNodeSaved?.(created)
        }}
      />

      {/* 403 spaces.approval_required Built-in Fallback Dialog */}
      <ApprovalSubmitModal
        open={approvalModalState.open}
        onOpenChange={(open) => setApprovalModalState((s) => ({ ...s, open }))}
        spaceId={spaceId}
        nodeId={node.nodeId}
        draftContent={approvalModalState.draft}
        baseVersionNo={approvalModalState.baseVersion}
        mimeType={node.mimeType || 'text/markdown'}
        onSubmitted={async () => {
          await clearLocalDraft(spaceId, node.nodeId)
          setRecoveredDraft(null)
        }}
      />

      {/* Save-before-joining-collab Guard */}
      <AlertDialog open={joinCollabGuardOpen} onOpenChange={setJoinCollabGuardOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('cloudDocs.collab.saveBeforeJoinTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('cloudDocs.collab.saveBeforeJoinDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel', { defaultValue: 'Cancel' })}</AlertDialogCancel>
            <Button
              type="button"
              variant="outline"
              onClick={async () => {
                await clearLocalDraft(spaceId, node.nodeId)
                setContent(serverContent)
                setJoinCollabGuardOpen(false)
                startCollabSession()
              }}
            >
              {t('cloudDocs.collab.discardAndJoin')}
            </Button>
            <AlertDialogAction
              onClick={async () => {
                const ok = await handleSave()
                setJoinCollabGuardOpen(false)
                if (ok) startCollabSession()
              }}
            >
              {t('cloudDocs.collab.saveAndJoin')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Fullscreen Presentation Mode Overlay */}
      <PresentationModeOverlay
        open={presentationOpen}
        title={effectiveTitle}
        markdown={content}
        onClose={() => setPresentationOpen(false)}
      />
    </div>
  )
}
