import { FileCategoryBadge, FileTypeIcon } from '@/components/FileTypeIcon'
import { FolderPickerDialog } from '@/components/FolderPickerDialog'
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
} from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import { Checkbox } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogFooter,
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
import { ImportWizardDialog } from '@/features/imports/ImportWizardDialog'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import { ManageTemplatesDialog } from '@/features/templates/ManageTemplatesDialog'
import { NewFromTemplateModal } from '@/features/templates/NewFromTemplateModal'
import { resolveApiUrl } from '@/lib/api/client'
import { isStepUpRequiredError, mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import * as previewAPI from '@/lib/api/preview'
import type { BreadcrumbItem, Space, SpaceNode, TextContentPayload } from '@kanri/contracts-sdk'
import {
  hasCapability,
  isImageFile,
  isOfficeFile,
  isPdfFile,
} from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { extractClipboardFiles } from '@/lib/upload/fileDropPaste'
import {
  extractDroppedEntriesWithPrune,
  extractInputEntries,
  extractLocalIgnoreFiles,
  useUploadQueueStore,
  type DroppedFileEntry,
  type PrunedDirectoryEntry,
} from '@/lib/upload/uploadManager'
import { buildUploadIgnoreMatcher, detectSecretRisk } from '@/lib/upload/ignoreRules'
import { validateWindowsFilename } from '@/lib/windowsFilename'
import { useDrawersStore } from '@/stores/drawers'
import { isLockActive, useLocksStore } from '@/stores/locks'
import { useRealtimeStore } from '@/stores/realtime'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useStepUpStore } from '@/stores/stepUp'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { useUserSettingsStore } from '@/stores/userSettings'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  BookOpen,
  ChevronDown,
  Copy,
  FileArchive,
  FilePlus2,
  FileSpreadsheet,
  Folder,
  FolderPlus,
  FolderUp,
  History,
  LayoutGrid,
  Link2,
  List,
  Loader2,
  Lock,
  LockKeyhole,
  MoreHorizontal,
  Move,
  Pencil,
  Pin,
  Plus,
  Search,
  Send,
  Settings,
  Share2,
  Shield,
  Sparkles,
  Table2,
  Tag,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { BatchTagsDialog, type BatchTagsSubmission } from './BatchTagsDialog'
import { BreadcrumbsBar } from './BreadcrumbsBar'
import { CreateShortcutModal } from './CreateShortcutModal'
import { SpaceOverviewPortal } from './SpaceOverviewPortal'
import { TransferToSpaceModal } from './TransferToSpaceModal'
import {
  UploadPreflightDialog,
  type UploadPreflightPayload,
} from './UploadPreflightDialog'

const EMPTY_NODES: SpaceNode[] = []
const BATCH_DELETE_CHUNK_SIZE = 200

type FolderSortField = 'name' | 'size' | 'version' | 'updated'
type FolderSortDir = 'asc' | 'desc'

function isThumbnailCandidate(item: SpaceNode): boolean {
  if (item.kind !== 'file' || item.traverseOnly) return false
  if (!hasCapability(item.effectiveCapabilities, 'preview')) return false
  return (
    isImageFile(item.name, item.mimeType, item.previewKind) ||
    isPdfFile(item.name, item.mimeType, item.previewKind) ||
    isOfficeFile(item.name, item.mimeType, item.previewKind)
  )
}

function GridCardThumbnail({ spaceId, item }: { spaceId: string; item: SpaceNode }) {
  const [failed, setFailed] = useState(false)
  const canThumb = isThumbnailCandidate(item) && !failed

  if (!canThumb) {
    return null
  }

  return (
    <div className="relative h-28 w-full overflow-hidden rounded-lg border border-border/60 bg-muted/30">
      <img
        src={previewAPI.getNodeThumbnailUrl(spaceId, item.nodeId)}
        alt={item.name}
        loading="lazy"
        crossOrigin="use-credentials"
        onError={() => setFailed(true)}
        data-testid={`folder-thumb-${item.nodeId}`}
        className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.02]"
      />
    </div>
  )
}

interface FolderViewProps {
  space: Space
  folder: SpaceNode | null // null => space root
  breadcrumbs: BreadcrumbItem[]
}

export function FolderView({ space, folder, breadcrumbs }: FolderViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const folderInputRef = useRef<HTMLInputElement | null>(null)
  const dragDepthRef = useRef(0)

  const defaultViewMode = useUserSettingsStore((s) => s.defaultViewMode)
  const setDefaultViewMode = useUserSettingsStore((s) => s.setDefaultViewMode)
  const refreshNonce = useRealtimeStore((s) => s.refreshNonce)

  const parentKey = folder?.nodeId || ROOT_KEY
  const children = useTreeStore((s) => s.childrenByParent[parentKey] ?? EMPTY_NODES)
  const nodesById = useTreeStore((s) => s.nodesById)
  const hasMore = useTreeStore((s) => Boolean(s.hasMoreByParent[parentKey]))
  const loading = useTreeStore((s) => Boolean(s.loadingParents[parentKey]))
  const loadChildren = useTreeStore((s) => s.loadChildren)
  const loadMoreChildren = useTreeStore((s) => s.loadMoreChildren)
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const removeNode = useTreeStore((s) => s.removeNode)
  const reloadAllLoaded = useTreeStore((s) => s.reloadAllLoaded)

  const openAcl = useDrawersStore((s) => s.openAcl)
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openShare = useDrawersStore((s) => s.openShare)
  const enqueueFiles = useUploadQueueStore((s) => s.enqueueFiles)
  const uploadPanelOpen = useUploadQueueStore((s) => s.open && s.tasks.length > 0)
  const promptStepUp = useStepUpStore((s) => s.promptStepUp)
  const retention = useSpaceRetentionStatus(space.spaceId)
  const locksEnabled = useSiteConfigStore((s) => s.config.features.locksEnabled)
  const importEnabled = useSiteConfigStore((s) => Boolean(s.config.features.importEnabled))
  const spaceLocks = useLocksStore((s) => s.locksBySpace[space.spaceId])
  const loadSpaceLocks = useLocksStore((s) => s.loadSpaceLocks)
  const usersById = useUserDirectoryStore((s) => s.usersById)

  const [readme, setReadme] = useState<TextContentPayload | null>(null)
  const [dragActive, setDragActive] = useState(false)
  const [sortBy, setSortBy] = useState<FolderSortField>('name')
  const [sortDir, setSortDir] = useState<FolderSortDir>('asc')
  const [quickFilter, setQuickFilter] = useState('')
  const [draggedNodeId, setDraggedNodeId] = useState<string | null>(null)
  const [dragOverFolderId, setDragOverFolderId] = useState<string | null>(null)

  const [createKind, setCreateKind] = useState<'folder' | 'doc' | 'bitable' | 'sheet' | null>(null)
  const [createName, setCreateName] = useState('')
  const [creating, setCreating] = useState(false)

  const [renameTarget, setRenameTarget] = useState<SpaceNode | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [moveTarget, setMoveTarget] = useState<SpaceNode | null>(null)
  const [copyTarget, setCopyTarget] = useState<SpaceNode | null>(null)
  const [shortcutTarget, setShortcutTarget] = useState<SpaceNode | null>(null)
  const [transferTarget, setTransferTarget] = useState<SpaceNode | null>(null)

  // Batch selection & dialogs
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set())
  const [batchMoveOpen, setBatchMoveOpen] = useState(false)
  const [batchCopyOpen, setBatchCopyOpen] = useState(false)
  const [importWizardOpen, setImportWizardOpen] = useState(false)
  const [batchTagsOpen, setBatchTagsOpen] = useState(false)
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false)
  const [deleteCurrentFolderOpen, setDeleteCurrentFolderOpen] = useState(false)
  const [deletingCurrentFolder, setDeletingCurrentFolder] = useState(false)
  const [batchBusy, setBatchBusy] = useState(false)
  const [templateCreateOpen, setTemplateCreateOpen] = useState(false)
  const [templateManageOpen, setTemplateManageOpen] = useState(false)
  const [preflightPayload, setPreflightPayload] = useState<UploadPreflightPayload | null>(null)
  const [preflightOpen, setPreflightOpen] = useState(false)

  useEffect(() => {
    setSelectedIds(new Set())
    setQuickFilter('')
    setDraggedNodeId(null)
    setDragOverFolderId(null)
  }, [space.spaceId, folder?.nodeId])

  const isTraverseOnly = Boolean(folder?.traverseOnly)
  const caps = folder ? folder.effectiveCapabilities : space.effectiveCapabilities
  const canCreateFolder = !isTraverseOnly && hasCapability(caps, 'create')
  const canUpload = !isTraverseOnly && hasCapability(caps, 'create')
  const canOverwrite = !isTraverseOnly && hasCapability(caps, 'edit')
  const canShareFolder = Boolean(folder && !isTraverseOnly && hasCapability(caps, 'share'))
  const canDeleteCurrentFolder = Boolean(folder && !isTraverseOnly && hasCapability(caps, 'delete'))
  const canManageAcl = !isTraverseOnly && hasCapability(caps, 'manage_acl')
  const canOpenSpaceSettings = hasCapability(space.effectiveCapabilities, 'manage_acl')

  const toggleSort = useCallback((field: FolderSortField) => {
    setSortBy((prevField) => {
      if (prevField === field) {
        setSortDir((prevDir) => (prevDir === 'asc' ? 'desc' : 'asc'))
        return prevField
      }
      setSortDir(field === 'name' ? 'asc' : 'desc')
      return field
    })
  }, [])

  const visibleChildren = useMemo(() => {
    const q = quickFilter.trim().toLowerCase()
    const tagQuery = q.startsWith('#') ? q.slice(1) : q
    const filtered = q
      ? children.filter((item) => {
          if (item.name.toLowerCase().includes(q)) return true
          if (item.tags?.some((tg) => tg.toLowerCase().includes(tagQuery))) return true
          return false
        })
      : children

    const dir = sortDir === 'asc' ? 1 : -1
    return [...filtered].sort((a, b) => {
      // Keep folders grouped first cleanly regardless of sort field/direction
      if (a.kind !== b.kind) {
        return a.kind === 'folder' ? -1 : 1
      }
      let cmp = 0
      if (sortBy === 'name') {
        cmp = a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })
      } else if (sortBy === 'size') {
        cmp = (a.sizeBytes ?? 0) - (b.sizeBytes ?? 0)
      } else if (sortBy === 'version') {
        cmp = (a.currentVersionNo ?? 0) - (b.currentVersionNo ?? 0)
      } else if (sortBy === 'updated') {
        cmp = (Date.parse(a.updatedAt) || 0) - (Date.parse(b.updatedAt) || 0)
      }
      if (cmp !== 0) return cmp * dir
      return a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })
    })
  }, [children, quickFilter, sortBy, sortDir])

  const resolveNodeById = useCallback(
    (nodeId: string): SpaceNode | undefined =>
      nodesById[nodeId] ?? children.find((c) => c.nodeId === nodeId),
    [nodesById, children],
  )

  const canDropIntoFolderNode = useCallback(
    (sourceNodeId: string | null, destFolder: SpaceNode): boolean => {
      if (!sourceNodeId) return false
      if (destFolder.kind !== 'folder' || destFolder.traverseOnly) return false
      if (destFolder.nodeId === sourceNodeId) return false
      if (destFolder.ancestorIds?.includes(sourceNodeId)) return false
      const src = resolveNodeById(sourceNodeId)
      if (src) {
        if (!hasCapability(src.effectiveCapabilities, 'rename_move') || src.traverseOnly) {
          return false
        }
        if ((src.parentId || '') === destFolder.nodeId) return false
      }
      return (
        hasCapability(destFolder.effectiveCapabilities, 'create') ||
        hasCapability(destFolder.effectiveCapabilities, 'rename_move')
      )
    },
    [resolveNodeById],
  )

  const canDropIntoBreadcrumb = useCallback(
    (sourceNodeId: string, targetParentId: string): boolean => {
      if (!sourceNodeId || sourceNodeId === targetParentId) return false
      const src = resolveNodeById(sourceNodeId)
      if (!src) return false
      if (src.traverseOnly || !hasCapability(src.effectiveCapabilities, 'rename_move')) return false
      if ((src.parentId || '') === targetParentId) return false
      if (targetParentId === '') {
        return (
          hasCapability(space.effectiveCapabilities, 'create') ||
          hasCapability(space.effectiveCapabilities, 'rename_move')
        )
      }
      const targetNode = nodesById[targetParentId]
      if (targetNode) {
        if (targetNode.traverseOnly || targetNode.ancestorIds?.includes(sourceNodeId)) return false
      }
      return true
    },
    [resolveNodeById, space.effectiveCapabilities, nodesById],
  )

  const handleInternalNodeDrop = useCallback(
    async (sourceNodeId: string, targetParentId: string) => {
      if (!sourceNodeId || sourceNodeId === targetParentId) return
      const src = resolveNodeById(sourceNodeId)
      if (src && (src.parentId || '') === targetParentId) return
      try {
        await nodesAPI.updateNode(space.spaceId, sourceNodeId, {
          parentId: targetParentId,
        })
        await reloadAllLoaded(space.spaceId)
        toast.success(t('common.move'))
      } catch (err) {
        toast.error(mapApiError(err, t('common.unknownError')).message)
      }
    },
    [resolveNodeById, space.spaceId, reloadAllLoaded, t],
  )

  const renderSortIcon = (field: FolderSortField) => {
    if (sortBy !== field) {
      return <ArrowUpDown className="size-3 opacity-45" />
    }
    return sortDir === 'asc' ? (
      <ArrowUp className="size-3 text-primary" />
    ) : (
      <ArrowDown className="size-3 text-primary" />
    )
  }

  useEffect(() => {
    useTreeStore.getState().setSpace(space.spaceId)
    void loadChildren(space.spaceId, folder?.nodeId)
    if (locksEnabled) {
      void loadSpaceLocks(space.spaceId)
    }
  }, [space.spaceId, folder?.nodeId, refreshNonce, loadChildren, locksEnabled, loadSpaceLocks])

  const readmeNode = useMemo(
    () =>
      children.find(
        (c) =>
          c.kind === 'file' &&
          !c.traverseOnly &&
          c.name.toLowerCase() === 'readme.md' &&
          hasCapability(c.effectiveCapabilities, 'preview'),
      ) ?? null,
    [children],
  )

  useEffect(() => {
    if (!readmeNode) {
      setReadme(null)
      return
    }
    const ctrl = new AbortController()
    nodesAPI
      .readNodeTextContent(space.spaceId, readmeNode.nodeId, { signal: ctrl.signal })
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setReadme(res)
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setReadme(null)
      })
    return () => ctrl.abort()
  }, [space.spaceId, readmeNode])

  const handleEnqueueUpload = useCallback(
    async (entries: DroppedFileEntry[]) => {
      if (entries.length === 0) return
      await enqueueFiles({
        spaceId: space.spaceId,
        parentId: folder?.nodeId,
        entries,
        maxFileSizeBytes: space.maxFileSizeBytes,
        canOverwrite,
      })
    },
    [enqueueFiles, space.spaceId, space.maxFileSizeBytes, folder?.nodeId, canOverwrite],
  )

  const resolveSpaceIgnoreFileText = useCallback(async (): Promise<string | undefined> => {
    const userCfg = useUserSettingsStore.getState().uploadIgnore
    if (!userCfg.respectSpaceIgnore) return undefined
    const rootChildren = useTreeStore.getState().childrenByParent[ROOT_KEY] ?? []
    const ignoreNode = rootChildren.find(
      (n) =>
        n.kind === 'file' &&
        !n.traverseOnly &&
        (n.name.toLowerCase() === '.kanriignore' || n.name.toLowerCase() === '.gitignore'),
    )
    if (!ignoreNode) return undefined
    try {
      const text = await nodesAPI.readNodeTextContent(space.spaceId, ignoreNode.nodeId)
      return text.content
    } catch {
      return undefined
    }
  }, [space.spaceId])

  const handlePrepareUpload = useCallback(
    async (scan: {
      entries: DroppedFileEntry[]
      prunedDirs?: PrunedDirectoryEntry[]
      hasDirectory?: boolean
    }) => {
      const prunedDirs = scan.prunedDirs ?? []
      if (scan.entries.length === 0 && prunedDirs.length === 0) return

      const userCfg = useUserSettingsStore.getState().uploadIgnore
      const hasDirectory =
        Boolean(scan.hasDirectory) ||
        prunedDirs.length > 0 ||
        scan.entries.some((e) => Boolean(e.relativeDir))

      const [localIgnoreFiles, spaceIgnoreFileText] = await Promise.all([
        extractLocalIgnoreFiles(scan.entries),
        resolveSpaceIgnoreFileText(),
      ])

      const matcher = buildUploadIgnoreMatcher({
        userConfig: userCfg,
        spaceId: space.spaceId,
        spaceSharedPatterns: space.uploadIgnorePatterns,
        spaceSharedPresets: space.uploadIgnorePresets,
        spaceEnforced: Boolean(space.uploadIgnoreEnforced),
        spaceIgnoreFileText,
        localIgnoreFiles,
        labels: {
          preset: (id) => t(`uploadRules.presets.${id}.title`),
          global: t('uploadRules.layerGlobal'),
          spaceShared: t('uploadRules.layerSpaceShared'),
          spacePersonal: t('uploadRules.layerSpacePersonal'),
          spaceFile: '.kanriignore',
          localFile: (p) => t('uploadRules.layerLocalFile', { path: p }),
        },
      })

      let anyIgnored = prunedDirs.length > 0
      let anySecret = false
      const allowedEntries: DroppedFileEntry[] = []
      for (const entry of scan.entries) {
        const relPath = entry.relativeDir
          ? `${entry.relativeDir}/${entry.file.name}`
          : entry.file.name
        const res = matcher.evaluate(relPath, false)
        if (res.ignored) {
          anyIgnored = true
        } else {
          allowedEntries.push(entry)
          if (detectSecretRisk(relPath)) anySecret = true
        }
        if (res.riskLevel === 'secret' || detectSecretRisk(relPath)) {
          anySecret = true
        }
      }

      const shouldOpenPreflight =
        userCfg.preflightMode === 'always' ||
        (userCfg.preflightMode === 'silent'
          ? anySecret
          : hasDirectory || anyIgnored || anySecret)

      if (shouldOpenPreflight) {
        setPreflightPayload({
          entries: scan.entries,
          prunedDirs,
          localIgnoreFiles,
          spaceIgnoreFileText,
          hasDirectory,
        })
        setPreflightOpen(true)
        return
      }

      if (allowedEntries.length > 0) {
        await handleEnqueueUpload(allowedEntries)
      }
    },
    [
      handleEnqueueUpload,
      resolveSpaceIgnoreFileText,
      space.spaceId,
      space.uploadIgnorePatterns,
      space.uploadIgnorePresets,
      space.uploadIgnoreEnforced,
      t,
    ],
  )

  // Reset drag overlay on window blur / dragend and support Ctrl+V paste upload in folder view
  useEffect(() => {
    const clearDrag = () => {
      dragDepthRef.current = 0
      setDragActive(false)
    }
    const handleGlobalPaste = (e: ClipboardEvent) => {
      if (!canUpload) return
      const active = document.activeElement as HTMLElement | null
      if (
        active &&
        (active.tagName === 'INPUT' ||
          active.tagName === 'TEXTAREA' ||
          active.isContentEditable ||
          active.closest('[role="dialog"], [role="alertdialog"]'))
      ) {
        return
      }
      const files = extractClipboardFiles(e.clipboardData)
      if (files.length === 0) return
      e.preventDefault()
      void handleEnqueueUpload(files.map((file) => ({ file, relativeDir: '' })))
    }
    window.addEventListener('blur', clearDrag)
    window.addEventListener('dragend', clearDrag)
    document.addEventListener('paste', handleGlobalPaste)
    return () => {
      window.removeEventListener('blur', clearDrag)
      window.removeEventListener('dragend', clearDrag)
      document.removeEventListener('paste', handleGlobalPaste)
    }
  }, [canUpload, handleEnqueueUpload])

  const createCandidate = (() => {
    const trimmed = createName.trim()
    if (!trimmed) return ''
    if (createKind === 'doc' && !trimmed.includes('.')) return `${trimmed}.md`
    if (createKind === 'bitable' && !trimmed.toLowerCase().endsWith('.kbase')) return `${trimmed}.kbase`
    if (createKind === 'sheet' && !trimmed.toLowerCase().endsWith('.ksheet')) return `${trimmed}.ksheet`
    return trimmed
  })()
  const createNameErr = createName.length > 0 ? validateWindowsFilename(createCandidate) : null
  const renameErr = renameValue.length > 0 ? validateWindowsFilename(renameValue.trim()) : null

  const handleCreateSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!createKind) return
    const errCode = validateWindowsFilename(createCandidate)
    if (errCode) {
      toast.error(t(`tree.filenameError.${errCode}`))
      return
    }
    setCreating(true)
    try {
      if (createKind === 'folder') {
        const created = await nodesAPI.createFolder(space.spaceId, {
          parentId: folder?.nodeId,
          name: createCandidate,
        })
        upsertNode(created)
        setCreateKind(null)
        setCreateName('')
        navigate(`/s/${space.spaceId}/node/${created.nodeId}`)
      } else if (createKind === 'bitable') {
        const created = await nodesAPI.createFile(space.spaceId, {
          parentId: folder?.nodeId,
          name: createCandidate,
          content: JSON.stringify({ format: 'kanri.bitable.v1', name: createCandidate.replace(/\.kbase$/i, '') }),
          mimeType: 'application/vnd.kanri.bitable+json',
          changeNote: 'Created Kanri Base',
        })
        upsertNode(created)
        setCreateKind(null)
        setCreateName('')
        navigate(`/s/${space.spaceId}/node/${created.nodeId}`)
      } else if (createKind === 'sheet') {
        const created = await nodesAPI.createFile(space.spaceId, {
          parentId: folder?.nodeId,
          name: createCandidate,
          content: JSON.stringify({
            format: 'kanri.sheet.v1',
            sheets: [{ id: 'sheet1', name: 'Sheet1', rows: [['', '', '', ''], ['', '', '', ''], ['', '', '', '']] }],
          }),
          mimeType: 'application/vnd.kanri.sheet+json',
          changeNote: 'Created online spreadsheet',
        })
        upsertNode(created)
        setCreateKind(null)
        setCreateName('')
        navigate(`/s/${space.spaceId}/node/${created.nodeId}`)
      } else {
        const heading = createCandidate.replace(/\.(md|markdown|txt)$/i, '')
        const created = await nodesAPI.createFile(space.spaceId, {
          parentId: folder?.nodeId,
          name: createCandidate,
          content: `# ${heading}\n\n`,
          mimeType: createCandidate.toLowerCase().endsWith('.md') ? 'text/markdown' : 'text/plain',
          changeNote: 'Created document',
        })
        upsertNode(created)
        setCreateKind(null)
        setCreateName('')
        navigate(`/s/${space.spaceId}/node/${created.nodeId}?mode=edit`)
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  const handleRenameSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!renameTarget) return
    const candidate = renameValue.trim()
    const errCode = validateWindowsFilename(candidate)
    if (errCode) {
      toast.error(t(`tree.filenameError.${errCode}`))
      return
    }
    setCreating(true)
    try {
      const updated = await nodesAPI.updateNode(space.spaceId, renameTarget.nodeId, {
        name: candidate,
      })
      upsertNode(updated)
      setRenameTarget(null)
      toast.success(t('common.rename'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setCreating(false)
    }
  }

  const selectableChildren = useMemo(
    () => visibleChildren.filter((c) => !c.traverseOnly),
    [visibleChildren],
  )
  const selectedNodes = useMemo(
    () => selectableChildren.filter((c) => selectedIds.has(c.nodeId)),
    [selectableChildren, selectedIds],
  )
  const allSelected =
    selectableChildren.length > 0 && selectedNodes.length === selectableChildren.length
  const someSelected =
    selectedNodes.length > 0 && selectedNodes.length < selectableChildren.length

  const toggleSelectAll = () => {
    if (allSelected) {
      setSelectedIds(new Set())
    } else {
      setSelectedIds(new Set(selectableChildren.map((c) => c.nodeId)))
    }
  }

  const toggleSelectNode = (nodeId: string) => {
    setSelectedIds((prev) => {
      const next = new Set(prev)
      if (next.has(nodeId)) next.delete(nodeId)
      else next.add(nodeId)
      return next
    })
  }

  const canBatchMove =
    selectedNodes.length > 0 &&
    selectedNodes.every((n) => hasCapability(n.effectiveCapabilities, 'rename_move'))
  const canBatchCopy =
    selectedNodes.length > 0 &&
    selectedNodes.every(
      (n) => n.kind === 'file' && hasCapability(n.effectiveCapabilities, 'create'),
    )
  const canBatchEditTags =
    selectedNodes.length > 0 &&
    selectedNodes.every((n) => hasCapability(n.effectiveCapabilities, 'edit'))
  const canBatchDelete =
    selectedNodes.length > 0 &&
    selectedNodes.every((n) => hasCapability(n.effectiveCapabilities, 'delete'))
  const hasAnyDeletableSelected =
    selectedNodes.length > 0 &&
    selectedNodes.some((n) => hasCapability(n.effectiveCapabilities, 'delete'))
  const canBatchZip =
    selectedNodes.length > 0 &&
    selectedNodes.some(
      (n) => n.kind === 'folder' || hasCapability(n.effectiveCapabilities, 'download'),
    )

  const handleBatchMoveConfirm = async (targetParentId: string) => {
    const nodeIds = selectedNodes.map((n) => n.nodeId)
    if (nodeIds.length === 0) return
    setBatchBusy(true)
    try {
      const res = await nodesAPI.batchMoveNodes(space.spaceId, {
        nodeIds,
        targetParentId: targetParentId || undefined,
        moveToRoot: !targetParentId,
      })
      setSelectedIds(new Set())
      await reloadAllLoaded(space.spaceId)
      toast.success(t('batch.movedToast', { count: res.processed || nodeIds.length }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  const handleBatchCopyConfirm = async (targetParentId: string) => {
    const nodeIds = selectedNodes.map((n) => n.nodeId)
    if (nodeIds.length === 0) return
    setBatchBusy(true)
    try {
      const res = await nodesAPI.batchCopyNodes(space.spaceId, {
        nodeIds,
        targetParentId: targetParentId || undefined,
      })
      setSelectedIds(new Set())
      await reloadAllLoaded(space.spaceId)
      toast.success(t('batch.copiedToast', { count: res.processed || nodeIds.length }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  const handleBatchTagsSubmit = async (payload: BatchTagsSubmission) => {
    const nodeIds = selectedNodes.map((n) => n.nodeId)
    if (nodeIds.length === 0) return
    setBatchBusy(true)
    try {
      const res = await nodesAPI.batchUpdateTags(space.spaceId, {
        nodeIds,
        addTags: payload.addTags,
        removeTags: payload.removeTags,
        tags: payload.tags,
      })
      setSelectedIds(new Set())
      await reloadAllLoaded(space.spaceId)
      toast.success(t('batch.tagsUpdatedToast', { count: res.processed || nodeIds.length }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  const refillIfPageEmptied = useCallback(async () => {
    const state = useTreeStore.getState()
    const remaining = state.childrenByParent[parentKey] ?? EMPTY_NODES
    const stillHasMore = Boolean(state.hasMoreByParent[parentKey])
    if (remaining.length === 0 && stillHasMore) {
      await loadMoreChildren(space.spaceId, folder?.nodeId)
    }
  }, [parentKey, loadMoreChildren, space.spaceId, folder?.nodeId])

  const executeDeleteCurrentFolder = async () => {
    if (!folder) return
    setDeleteCurrentFolderOpen(false)
    setDeletingCurrentFolder(true)
    try {
      await nodesAPI.deleteNodeToTrash(space.spaceId, folder.nodeId)
      removeNode(folder.nodeId)
      toast.success(
        t('viewer.deletedWithRetention', {
          name: folder.name,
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
        folder.parentId
          ? `/s/${space.spaceId}/node/${folder.parentId}`
          : `/s/${space.spaceId}`,
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDeletingCurrentFolder(false)
    }
  }

  const executeBatchDelete = async () => {
    const nodeIds = selectedNodes.map((n) => n.nodeId)
    setBatchDeleteOpen(false)
    if (nodeIds.length === 0) return
    setBatchBusy(true)
    let totalProcessed = 0
    try {
      for (let i = 0; i < nodeIds.length; i += BATCH_DELETE_CHUNK_SIZE) {
        const chunk = nodeIds.slice(i, i + BATCH_DELETE_CHUNK_SIZE)
        const res = await nodesAPI.batchDeleteNodes(space.spaceId, chunk)
        const removed = res.nodeIds.length > 0 ? res.nodeIds : chunk
        for (const id of removed) {
          removeNode(id)
        }
        totalProcessed += res.processed || removed.length
      }
      setSelectedIds(new Set())
      await refillIfPageEmptied()
      toast.success(t('batch.deletedToast', { count: totalProcessed || nodeIds.length }), {
        action: {
          label: t('viewer.viewTrash'),
          onClick: () => navigate(`/s/${space.spaceId}/trash`),
        },
      })
    } catch (err) {
      if (totalProcessed > 0) {
        setSelectedIds(new Set())
        await refillIfPageEmptied()
      }
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  const triggerZipDownload = async () => {
    const nodeIds = selectedNodes.map((n) => n.nodeId)
    if (nodeIds.length === 0) return
    const archiveName = folder ? `${folder.name}.zip` : `${space.name}.zip`
    setBatchBusy(true)
    try {
      const session = await nodesAPI.createZipArchiveSession(space.spaceId, {
        nodeIds,
        archiveName,
      })
      window.open(resolveApiUrl(session.downloadUrl), '_blank', 'noopener,noreferrer')
      if (session.skippedCount > 0) {
        toast.warning(
          t('batch.zipSkippedWarning', {
            skipped: session.skippedCount,
            included: session.estimatedFiles,
          }),
        )
      } else {
        toast.success(t('batch.zipStartedToast', { count: session.estimatedFiles }))
      }
    } catch (err) {
      if (isStepUpRequiredError(err)) {
        const verified = await promptStepUp('download', nodeIds[0])
        if (verified) {
          try {
            const session = await nodesAPI.createZipArchiveSession(space.spaceId, {
              nodeIds,
              archiveName,
            })
            window.open(resolveApiUrl(session.downloadUrl), '_blank', 'noopener,noreferrer')
            if (session.skippedCount > 0) {
              toast.warning(
                t('batch.zipSkippedWarning', {
                  skipped: session.skippedCount,
                  included: session.estimatedFiles,
                }),
              )
            }
          } catch (retryErr) {
            toast.error(mapApiError(retryErr).message)
          }
        }
        return
      }
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  const handleDeleteRow = async (item: SpaceNode) => {
    try {
      await nodesAPI.deleteNodeToTrash(space.spaceId, item.nodeId)
      removeNode(item.nodeId)
      setSelectedIds((prev) => {
        if (!prev.has(item.nodeId)) return prev
        const next = new Set(prev)
        next.delete(item.nodeId)
        return next
      })
      await refillIfPageEmptied()
      toast.success(
        t('viewer.deletedWithRetention', {
          name: item.name,
          days: space.trashRetentionDays || 30,
        }),
        {
          action: {
            label: t('viewer.viewTrash'),
            onClick: () => navigate(`/s/${space.spaceId}/trash`),
          },
        },
      )
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleTogglePin = async (item: SpaceNode) => {
    try {
      const updated = item.pinnedAt
        ? await nodesAPI.unpinNode(space.spaceId, item.nodeId)
        : await nodesAPI.pinNode(space.spaceId, item.nodeId)
      upsertNode(updated)
      toast.success(item.pinnedAt ? t('feishu.unpinnedToast') : t('feishu.pinnedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const renderItemActions = (item: SpaceNode) => {
    const ic = item.effectiveCapabilities
    const isShortcut = item.kind === 'shortcut'
    const canRenameMove = !item.traverseOnly && hasCapability(ic, 'rename_move')
    const canCopy = item.kind === 'file' && !item.traverseOnly && hasCapability(ic, 'create')
    const canHistory = item.kind === 'file' && !item.traverseOnly && hasCapability(ic, 'history_view')
    const canShare = !isShortcut && !item.traverseOnly && hasCapability(ic, 'share')
    const canAcl = !isShortcut && !item.traverseOnly && hasCapability(ic, 'manage_acl')
    const canPin = !item.traverseOnly && hasCapability(ic, 'edit')
    const canShortcutOrTransfer = !isShortcut && !item.traverseOnly
    const canDelete = !item.traverseOnly && hasCapability(ic, 'delete')
    if (
      !canRenameMove &&
      !canCopy &&
      !canHistory &&
      !canShare &&
      !canAcl &&
      !canPin &&
      !canShortcutOrTransfer &&
      !canDelete
    ) {
      return null
    }
    return (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            data-sub-action="true"
            className="relative z-10 h-7 w-7"
            onClick={(e) => e.stopPropagation()}
            aria-label={t('common.actions')}
          >
            <MoreHorizontal className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" onClick={(e) => e.stopPropagation()}>
          {canRenameMove && (
            <>
              <DropdownMenuItem
                className="cursor-pointer gap-2"
                onClick={() => {
                  setRenameTarget(item)
                  setRenameValue(item.name)
                }}
              >
                <Pencil className="size-3.5" />
                {t('tree.renameNode')}
              </DropdownMenuItem>
              <DropdownMenuItem
                className="cursor-pointer gap-2"
                onClick={() => setMoveTarget(item)}
              >
                <Move className="size-3.5" />
                {t('tree.moveNode')}
              </DropdownMenuItem>
            </>
          )}
          {canCopy && (
            <DropdownMenuItem
              className="cursor-pointer gap-2"
              onClick={() => setCopyTarget(item)}
            >
              <Copy className="size-3.5" />
              {t('tree.copyNode')}
            </DropdownMenuItem>
          )}
          {canShortcutOrTransfer && (
            <>
              <DropdownMenuItem
                className="cursor-pointer gap-2"
                onClick={() => setShortcutTarget(item)}
              >
                <Link2 className="size-3.5" />
                {t('feishu.createShortcutAction')}
              </DropdownMenuItem>
              <DropdownMenuItem
                className="cursor-pointer gap-2"
                onClick={() => setTransferTarget(item)}
              >
                <Send className="size-3.5" />
                {t('feishu.publishToTeamAction')}
              </DropdownMenuItem>
            </>
          )}
          {canPin && (
            <DropdownMenuItem
              className="cursor-pointer gap-2"
              onClick={() => void handleTogglePin(item)}
            >
              <Pin className="size-3.5" />
              {item.pinnedAt ? t('feishu.unpin') : t('feishu.pin')}
            </DropdownMenuItem>
          )}
          {canHistory && (
            <DropdownMenuItem
              className="cursor-pointer gap-2"
              onClick={() => openHistory(space.spaceId, item, 'versions')}
            >
              <History className="size-3.5" />
              {t('tree.history')}
            </DropdownMenuItem>
          )}
          {canShare && (
            <DropdownMenuItem
              className="cursor-pointer gap-2"
              onClick={() => openShare(space.spaceId, item)}
            >
              <Share2 className="size-3.5" />
              {t('tree.share')}
            </DropdownMenuItem>
          )}
          {canAcl && (
            <DropdownMenuItem
              className="cursor-pointer gap-2"
              onClick={() => openAcl(space.spaceId, item)}
            >
              <Shield className="size-3.5" />
              {t('tree.permissions')}
            </DropdownMenuItem>
          )}
          {canDelete && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                disabled={retention.isDeleteProtected}
                title={retention.isDeleteProtected ? t('retention.deleteDisabledTip') : undefined}
                className="cursor-pointer gap-2 text-destructive focus:text-destructive"
                onClick={() => void handleDeleteRow(item)}
              >
                <Trash2 className="size-3.5" />
                {t('tree.moveToTrash')}
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    )
  }

  const renderLockIndicator = (item: SpaceNode) => {
    if (!locksEnabled || item.kind !== 'file' || !spaceLocks) return null
    const lock = spaceLocks[item.nodeId]
    if (!isLockActive(lock) || !lock) return null
    const holder = lock.holderId ? usersById[lock.holderId] : undefined
    const holderName =
      holder?.nickname?.trim() || holder?.username?.trim() || lock.holderId.slice(0, 8)
    const tip = t('locks.indicatorTooltip', {
      kind:
        lock.kind === 'exclusive'
          ? t('locks.kindExclusive')
          : t('locks.kindAdvisory'),
      name: holderName,
      expiresAt: formatDateTime(lock.expiresAt, i18n.language),
    })
    return (
      <TooltipWrapper label={tip}>
        <span
          data-testid={`folder-node-lock-${item.nodeId}`}
          className={`inline-flex shrink-0 items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] font-medium ${
            lock.kind === 'exclusive'
              ? 'bg-destructive/15 text-destructive'
              : 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
          }`}
        >
          <LockKeyhole className="size-2.5" />
          <span>{holderName}</span>
        </span>
      </TooltipWrapper>
    )
  }

  return (
    <div
      className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8"
      onDragEnter={(e) => {
        if (!canUpload) return
        if (e.dataTransfer.types.includes('Files')) {
          e.preventDefault()
          dragDepthRef.current += 1
          setDragActive(true)
        }
      }}
      onDragOver={(e) => {
        if (!canUpload) return
        if (e.dataTransfer.types.includes('Files')) {
          e.preventDefault()
        }
      }}
      onDragLeave={() => {
        if (!canUpload) return
        dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
        if (dragDepthRef.current === 0) setDragActive(false)
      }}
      onDrop={(e) => {
        dragDepthRef.current = 0
        setDragActive(false)
        if (!canUpload) return
        if (!e.dataTransfer.types.includes('Files')) return
        if (e.dataTransfer.items?.length || e.dataTransfer.files?.length) {
          e.preventDefault()
          const userCfg = useUserSettingsStore.getState().uploadIgnore
          const pruneMatcher = buildUploadIgnoreMatcher({
            userConfig: userCfg,
            spaceId: space.spaceId,
            spaceSharedPatterns: space.uploadIgnorePatterns,
            spaceSharedPresets: space.uploadIgnorePresets,
            spaceEnforced: Boolean(space.uploadIgnoreEnforced),
            labels: {
              preset: (id) => t(`uploadRules.presets.${id}.title`),
              global: t('uploadRules.layerGlobal'),
              spaceShared: t('uploadRules.layerSpaceShared'),
              spacePersonal: t('uploadRules.layerSpacePersonal'),
              spaceFile: '.kanriignore',
              localFile: (p) => t('uploadRules.layerLocalFile', { path: p }),
            },
          })
          void extractDroppedEntriesWithPrune(e.dataTransfer, (relDir) =>
            pruneMatcher.canPruneDirectory(relDir),
          ).then((scan) => handlePrepareUpload(scan))
        }
      }}
    >
      <BreadcrumbsBar
        space={space}
        breadcrumbs={breadcrumbs}
        draggedNodeId={draggedNodeId}
        canDropNode={canDropIntoBreadcrumb}
        onDropNode={handleInternalNodeDrop}
      />

      <div className="flex flex-wrap items-start justify-between gap-4 border-b pb-4">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-2xl font-semibold tracking-tight">
              {folder ? folder.name : space.name}
            </h1>
            {isTraverseOnly && (
              <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                <Lock className="size-3" />
                {t('tree.traverseOnlyBadge')}
              </span>
            )}
            <RetentionBadges status={retention.status} />
          </div>
          {!folder && space.description && (
            <p className="text-sm text-muted-foreground">{space.description}</p>
          )}
          <p className="text-xs text-muted-foreground">
            {t('folder.itemsCount', { count: children.length })}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {(canUpload || canCreateFolder) && (
            <>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    size="sm"
                    className="gap-1.5"
                    data-testid="folder-new-menu-btn"
                  >
                    <Plus className="size-4" />
                    <span>{t('feishu.newMenuLabel')}</span>
                    <ChevronDown className="size-3.5 opacity-80" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-52">
                  {canUpload && (
                    <>
                      <DropdownMenuItem
                        className="cursor-pointer gap-2"
                        onClick={() => {
                          setCreateName('')
                          setCreateKind('doc')
                        }}
                        data-testid="folder-new-doc-btn"
                      >
                        <FilePlus2 className="size-4 text-primary" />
                        <span>{t('tree.newDoc')}</span>
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        className="cursor-pointer gap-2"
                        onClick={() => {
                          setCreateName('')
                          setCreateKind('bitable')
                        }}
                        data-testid="folder-new-bitable-btn"
                      >
                        <Table2 className="size-4 text-indigo-600 dark:text-indigo-400" />
                        <span>{t('feishu.newBitable')}</span>
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        className="cursor-pointer gap-2"
                        onClick={() => {
                          setCreateName('')
                          setCreateKind('sheet')
                        }}
                        data-testid="folder-new-sheet-btn"
                      >
                        <FileSpreadsheet className="size-4 text-emerald-600 dark:text-emerald-400" />
                        <span>{t('feishu.newOnlineSheet')}</span>
                      </DropdownMenuItem>
                    </>
                  )}
                  {canCreateFolder && (
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => {
                        setCreateName('')
                        setCreateKind('folder')
                      }}
                      data-testid="folder-new-folder-btn"
                    >
                      <FolderPlus className="size-4 text-amber-500" />
                      <span>{t('tree.newFolder')}</span>
                    </DropdownMenuItem>
                  )}
                  {canUpload && (
                    <>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem
                        className="cursor-pointer gap-2"
                        onClick={() => setTemplateCreateOpen(true)}
                        data-testid="folder-new-from-template-btn"
                      >
                        <Sparkles className="size-4 text-primary" />
                        <span>{t('templates.newFromTemplateButton')}</span>
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem
                        className="cursor-pointer gap-2"
                        onClick={() => fileInputRef.current?.click()}
                        data-testid="folder-upload-btn"
                      >
                        <Upload className="size-4" />
                        <span>{t('tree.uploadFiles')}</span>
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        className="cursor-pointer gap-2"
                        onClick={() => folderInputRef.current?.click()}
                        data-testid="folder-upload-dir-btn"
                      >
                        <FolderUp className="size-4" />
                        <span>{t('upload.uploadFolder')}</span>
                      </DropdownMenuItem>
                      {importEnabled && (
                        <DropdownMenuItem
                          className="cursor-pointer gap-2"
                          onClick={() => setImportWizardOpen(true)}
                          data-testid="folder-import-kb-btn"
                        >
                          <FileArchive className="size-4" />
                          <span>{t('imports.openWizardBtn')}</span>
                        </DropdownMenuItem>
                      )}
                    </>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
              <input
                ref={fileInputRef}
                type="file"
                multiple
                className="hidden"
                onChange={(e) => {
                  if (e.target.files) {
                    void handlePrepareUpload({
                      entries: extractInputEntries(e.target.files),
                      hasDirectory: false,
                    })
                    e.target.value = ''
                  }
                }}
              />
              <input
                ref={folderInputRef}
                type="file"
                multiple
                webkitdirectory=""
                className="hidden"
                onChange={(e) => {
                  if (e.target.files) {
                    void handlePrepareUpload({
                      entries: extractInputEntries(e.target.files),
                      hasDirectory: true,
                    })
                    e.target.value = ''
                  }
                }}
              />
            </>
          )}
          {canShareFolder && folder && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openShare(space.spaceId, folder)}
              className="gap-1.5"
              data-testid="folder-share-btn"
            >
              <Share2 className="size-4" />
              <span>{t('tree.share')}</span>
            </Button>
          )}
          {(canManageAcl || (canOpenSpaceSettings && !folder) || (canDeleteCurrentFolder && folder)) && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  size="sm"
                  variant="outline"
                  className="h-8 w-8 p-0"
                  aria-label={t('common.actions')}
                  data-testid="folder-overflow-menu-btn"
                >
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-48">
                {canManageAcl && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openAcl(space.spaceId, folder)}
                    data-testid="folder-acl-btn"
                  >
                    <Shield className="size-4" />
                    <span>{t('tree.permissions')}</span>
                  </DropdownMenuItem>
                )}
                {canOpenSpaceSettings && !folder && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => navigate(`/s/${space.spaceId}/settings`)}
                    data-testid="folder-space-settings-btn"
                  >
                    <Settings className="size-4" />
                    <span>{t('nav.spaceSettings')}</span>
                  </DropdownMenuItem>
                )}
                {canDeleteCurrentFolder && folder && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      disabled={deletingCurrentFolder || retention.isDeleteProtected}
                      onClick={() => setDeleteCurrentFolderOpen(true)}
                      className="cursor-pointer gap-2 text-destructive focus:text-destructive"
                      data-testid="folder-delete-current-btn"
                    >
                      <Trash2 className="size-4" />
                      <span>{t('folder.deleteCurrentFolder')}</span>
                    </DropdownMenuItem>
                  </>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          <div className="flex items-center rounded-md border bg-muted-surface/40 p-0.5">
            <Button
              type="button"
              variant={defaultViewMode === 'list' ? 'secondary' : 'ghost'}
              size="icon"
              className="h-7 w-7"
              title={t('folder.listView')}
              aria-label={t('folder.listView')}
              onClick={() => setDefaultViewMode('list')}
            >
              <List className="size-3.5" />
            </Button>
            <Button
              type="button"
              variant={defaultViewMode === 'grid' ? 'secondary' : 'ghost'}
              size="icon"
              className="h-7 w-7"
              title={t('folder.gridView')}
              aria-label={t('folder.gridView')}
              onClick={() => setDefaultViewMode('grid')}
            >
              <LayoutGrid className="size-3.5" />
            </Button>
          </div>
        </div>
      </div>

      {!folder && (
        <SpaceOverviewPortal
          space={space}
          pinnedNodes={children.filter((c) => Boolean(c.pinnedAt))}
          onUnpin={(n) => void handleTogglePin(n)}
        />
      )}

      {isTraverseOnly && (
        <div
          className="flex items-start gap-2.5 rounded-xl border border-border/80 bg-muted/40 px-4 py-3 text-xs text-muted-foreground"
          data-testid="traverse-only-banner"
        >
          <Lock className="size-4 shrink-0 mt-0.5" />
          <div className="space-y-0.5">
            <p className="font-medium text-foreground">{t('folder.traverseBannerTitle')}</p>
            <p>{t('folder.traverseBannerDesc')}</p>
          </div>
        </div>
      )}

      {dragActive && canUpload && (
        <div className="flex flex-col items-center justify-center rounded-xl border-2 border-dashed border-primary bg-primary/5 p-8 text-center">
          <Upload className="mb-2 size-7 text-primary" />
          <p className="text-sm font-medium">{t('folder.dropZoneTitle')}</p>
          <p className="text-xs text-muted-foreground">{t('folder.dropZoneHint')}</p>
        </div>
      )}

      {readme !== null && (
        <WatermarkShield
          enabled={Boolean(readme.watermarkEnabled)}
          watermarkText={readme.watermarkText}
          disableDownload={!readme.canDownload}
        >
          <section className="page-viewer__content rounded-xl border bg-card/60 p-6">
            <div className="mb-3 flex items-center gap-2 text-xs font-medium uppercase tracking-wider text-muted-foreground">
              <BookOpen className="size-3.5 text-primary" />
              <span>{t('folder.readmeTitle')}</span>
            </div>
            <MarkdownPreview content={readme.content} enableHeadlineLinks={false} />
          </section>
        </WatermarkShield>
      )}

      {loading && children.length === 0 ? (
        <div className="py-12 text-center text-sm text-muted-foreground">
          {t('common.loading')}
        </div>
      ) : children.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed py-14 text-center">
          <Folder className="size-9 text-muted-foreground/40" />
          <p className="text-sm font-medium text-muted-foreground">{t('tree.emptyFolder')}</p>
          {canUpload && (
            <p className="max-w-md text-xs text-muted-foreground">{t('folder.dropZoneHint')}</p>
          )}
        </div>
      ) : (
        <div className="space-y-3">
          {/* Quick filter & grid sort bar */}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="relative w-full max-w-xs">
              <Search className="pointer-events-none absolute left-2.5 top-2.5 size-3.5 text-muted-foreground" />
              <Input
                value={quickFilter}
                onChange={(e) => setQuickFilter(e.target.value)}
                placeholder={t('folder.quickFilterPlaceholder')}
                className="h-8 pl-8 pr-7 text-xs"
                aria-label={t('folder.quickFilterPlaceholder')}
                data-testid="folder-quick-filter"
              />
              {quickFilter && (
                <button
                  type="button"
                  onClick={() => setQuickFilter('')}
                  aria-label={t('search.clearFilters')}
                  className="absolute right-2 top-2 text-muted-foreground hover:text-foreground"
                >
                  <X className="size-3.5" />
                </button>
              )}
            </div>

            {defaultViewMode === 'grid' && (
              <div className="flex items-center gap-1.5 text-xs">
                <span className="text-muted-foreground">{t('folder.sortByLabel')}</span>
                <select
                  value={sortBy}
                  onChange={(e) => setSortBy(e.target.value as FolderSortField)}
                  aria-label={t('folder.sortByLabel')}
                  data-testid="folder-grid-sort-select"
                  className="h-8 rounded-md border border-input bg-background px-2 text-xs"
                >
                  <option value="name">{t('folder.nameCol')}</option>
                  <option value="size">{t('folder.sizeCol')}</option>
                  <option value="version">{t('folder.versionCol')}</option>
                  <option value="updated">{t('folder.updatedCol')}</option>
                </select>
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  className="h-8 w-8"
                  onClick={() => setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'))}
                  title={sortDir === 'asc' ? t('folder.sortAsc') : t('folder.sortDesc')}
                  aria-label={sortDir === 'asc' ? t('folder.sortAsc') : t('folder.sortDesc')}
                  data-testid="folder-grid-sort-dir"
                >
                  {sortDir === 'asc' ? (
                    <ArrowUp className="size-3.5" />
                  ) : (
                    <ArrowDown className="size-3.5" />
                  )}
                </Button>
              </div>
            )}
          </div>

          {visibleChildren.length === 0 ? (
            <div
              className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed py-12 text-center"
              data-testid="folder-filter-empty"
            >
              <Search className="size-7 text-muted-foreground/40" />
              <p className="text-sm text-muted-foreground">{t('folder.filterNoMatches')}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => setQuickFilter('')}
              >
                {t('search.clearFilters')}
              </Button>
            </div>
          ) : defaultViewMode === 'grid' ? (
            <div className="space-y-3">
              {selectableChildren.length > 0 && (
                <div className="flex items-center gap-2 text-xs text-muted-foreground">
                  <Checkbox
                    checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                    onCheckedChange={toggleSelectAll}
                    aria-label={t('batch.selectAll')}
                    data-testid="folder-select-all-grid"
                  />
                  <span>{t('batch.selectAll')}</span>
                </div>
              )}
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {visibleChildren.map((item) => {
                  const isSelected = selectedIds.has(item.nodeId)
                  const isShortcut = item.kind === 'shortcut'
                  const cardHref =
                    isShortcut && !item.targetMissing && item.targetSpaceId && item.targetNodeId
                      ? `/s/${item.targetSpaceId}/node/${item.targetNodeId}`
                      : `/s/${space.spaceId}/node/${item.nodeId}`
                  const canDrag =
                    !item.traverseOnly && hasCapability(item.effectiveCapabilities, 'rename_move')
                  const isDropTarget = dragOverFolderId === item.nodeId
                  return (
                    <article
                      key={item.nodeId}
                      draggable={canDrag}
                      onDragStart={(e) => {
                        if (!canDrag) return
                        setDraggedNodeId(item.nodeId)
                        e.dataTransfer.setData('text/plain', item.nodeId)
                        e.dataTransfer.effectAllowed = 'move'
                      }}
                      onDragEnd={() => {
                        setDraggedNodeId(null)
                        setDragOverFolderId(null)
                      }}
                      onDragOver={(e) => {
                        if (e.dataTransfer.types.includes('Files')) return
                        const srcId = draggedNodeId || e.dataTransfer.getData('text/plain')
                        if (!canDropIntoFolderNode(srcId, item)) return
                        e.preventDefault()
                        e.stopPropagation()
                        e.dataTransfer.dropEffect = 'move'
                        setDragOverFolderId(item.nodeId)
                      }}
                      onDragLeave={() => {
                        if (dragOverFolderId === item.nodeId) setDragOverFolderId(null)
                      }}
                      onDrop={(e) => {
                        if (e.dataTransfer.types.includes('Files')) return
                        const srcId = draggedNodeId || e.dataTransfer.getData('text/plain')
                        setDraggedNodeId(null)
                        setDragOverFolderId(null)
                        if (!canDropIntoFolderNode(srcId, item)) return
                        e.preventDefault()
                        e.stopPropagation()
                        void handleInternalNodeDrop(srcId, item.nodeId)
                      }}
                      className={`group relative flex flex-col gap-2 rounded-xl border bg-card p-4 text-left transition-all hover:border-primary/40 hover:shadow-xs [&:has([data-sub-action]:hover)]:border-border [&:has([data-sub-action]:hover)]:shadow-none ${
                        isSelected ? 'border-primary bg-primary/5' : ''
                      } ${isDropTarget ? 'ring-2 ring-primary/60 bg-primary/5' : ''} ${
                        item.targetMissing ? 'opacity-65' : ''
                      }`}
                      data-testid={`folder-card-${item.name}`}
                    >
                      <GridCardThumbnail spaceId={space.spaceId} item={item} />
                      <div className="flex items-center gap-2">
                        {!item.traverseOnly && (
                          <div
                            data-sub-action="true"
                            className="relative z-10"
                            onClick={(e) => e.stopPropagation()}
                            onKeyDown={(e) => e.stopPropagation()}
                          >
                            <Checkbox
                              checked={isSelected}
                              onCheckedChange={() => toggleSelectNode(item.nodeId)}
                              aria-label={item.name}
                              data-testid={`folder-select-${item.name}`}
                            />
                          </div>
                        )}
                        {isShortcut ? (
                          <Link2 className="size-5 shrink-0 text-primary" />
                        ) : item.kind === 'folder' ? (
                          <Folder className="size-5 shrink-0 text-amber-500" />
                        ) : (
                          <FileTypeIcon
                            name={item.name}
                            mimeType={item.mimeType}
                            previewKind={item.previewKind}
                            className="size-5"
                          />
                        )}
                        <Link
                          to={cardHref}
                          className="truncate font-medium flex-1 text-foreground after:absolute after:inset-0 after:z-0 focus-visible:outline-none group-hover:text-primary"
                        >
                          {item.name}
                        </Link>
                        {item.pinnedAt && <Pin className="size-3.5 shrink-0 text-primary/70" />}
                        {item.kind === 'file' && (
                          <FileCategoryBadge
                            name={item.name}
                            mimeType={item.mimeType}
                            previewKind={item.previewKind}
                            className="hidden sm:inline-flex"
                          />
                        )}
                        {renderLockIndicator(item)}
                        {item.traverseOnly && (
                          <Lock className="size-3.5 shrink-0 text-muted-foreground" />
                        )}
                        {renderItemActions(item)}
                      </div>
                      {item.tags && item.tags.length > 0 && (
                        <div className="flex flex-wrap gap-1">
                          {item.tags.slice(0, 3).map((tag) => (
                            <button
                              key={tag}
                              type="button"
                              data-sub-action="true"
                              onClick={(e) => {
                                e.stopPropagation()
                                navigate(`/tags?tag=${encodeURIComponent(tag)}`)
                              }}
                              className="relative z-10 rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground hover:bg-primary/15 hover:text-primary transition-colors"
                            >
                              #{tag}
                            </button>
                          ))}
                        </div>
                      )}
                      <div className="flex items-center justify-between text-xs text-muted-foreground mt-auto">
                        <span>
                          {isShortcut
                            ? item.targetMissing
                              ? t('feishu.shortcutTargetMissing')
                              : t('feishu.shortcutLabel')
                            : item.kind === 'file' && item.sizeBytes !== undefined
                              ? formatBytes(item.sizeBytes)
                              : ''}
                        </span>
                        <span>{formatRelativeTime(item.updatedAt, i18n.language)}</span>
                      </div>
                    </article>
                  )
                })}
              </div>
            </div>
          ) : (
            <div className="overflow-hidden rounded-xl border bg-card">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b bg-muted-surface/40 text-left text-xs text-muted-foreground">
                    {selectableChildren.length > 0 && (
                      <th className="w-10 px-3 py-2.5">
                        <Checkbox
                          checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                          onCheckedChange={toggleSelectAll}
                          aria-label={t('batch.selectAll')}
                          data-testid="folder-select-all"
                        />
                      </th>
                    )}
                    <th
                      className="px-4 py-2.5 font-medium"
                      aria-sort={
                        sortBy === 'name' ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'
                      }
                    >
                      <button
                        type="button"
                        onClick={() => toggleSort('name')}
                        data-testid="folder-sort-name"
                        className="inline-flex items-center gap-1 hover:text-foreground"
                      >
                        <span>{t('folder.nameCol')}</span>
                        {renderSortIcon('name')}
                      </button>
                    </th>
                    <th
                      className="hidden px-4 py-2.5 font-medium sm:table-cell"
                      aria-sort={
                        sortBy === 'size' ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'
                      }
                    >
                      <button
                        type="button"
                        onClick={() => toggleSort('size')}
                        data-testid="folder-sort-size"
                        className="inline-flex items-center gap-1 hover:text-foreground"
                      >
                        <span>{t('folder.sizeCol')}</span>
                        {renderSortIcon('size')}
                      </button>
                    </th>
                    <th
                      className="hidden px-4 py-2.5 font-medium md:table-cell"
                      aria-sort={
                        sortBy === 'version'
                          ? sortDir === 'asc'
                            ? 'ascending'
                            : 'descending'
                          : 'none'
                      }
                    >
                      <button
                        type="button"
                        onClick={() => toggleSort('version')}
                        data-testid="folder-sort-version"
                        className="inline-flex items-center gap-1 hover:text-foreground"
                      >
                        <span>{t('folder.versionCol')}</span>
                        {renderSortIcon('version')}
                      </button>
                    </th>
                    <th
                      className="px-4 py-2.5 text-right font-medium"
                      aria-sort={
                        sortBy === 'updated'
                          ? sortDir === 'asc'
                            ? 'ascending'
                            : 'descending'
                          : 'none'
                      }
                    >
                      <button
                        type="button"
                        onClick={() => toggleSort('updated')}
                        data-testid="folder-sort-updated"
                        className="inline-flex items-center gap-1 hover:text-foreground ml-auto"
                      >
                        <span>{t('folder.updatedCol')}</span>
                        {renderSortIcon('updated')}
                      </button>
                    </th>
                    <th className="w-10 px-2 py-2.5" />
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {visibleChildren.map((item) => {
                    const isSelected = selectedIds.has(item.nodeId)
                    const canDrag =
                      !item.traverseOnly && hasCapability(item.effectiveCapabilities, 'rename_move')
                    const isDropTarget = dragOverFolderId === item.nodeId
                    return (
                      <tr
                        key={item.nodeId}
                        tabIndex={0}
                        draggable={canDrag}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter' || e.key === ' ') {
                            if ((e.target as HTMLElement)?.closest('button,input,a,[role="checkbox"]')) {
                              return
                            }
                            e.preventDefault()
                            navigate(`/s/${space.spaceId}/node/${item.nodeId}`)
                          }
                        }}
                        onDragStart={(e) => {
                          if (!canDrag) return
                          setDraggedNodeId(item.nodeId)
                          e.dataTransfer.setData('text/plain', item.nodeId)
                          e.dataTransfer.effectAllowed = 'move'
                        }}
                        onDragEnd={() => {
                          setDraggedNodeId(null)
                          setDragOverFolderId(null)
                        }}
                        onDragOver={(e) => {
                          if (e.dataTransfer.types.includes('Files')) return
                          const srcId = draggedNodeId || e.dataTransfer.getData('text/plain')
                          if (!canDropIntoFolderNode(srcId, item)) return
                          e.preventDefault()
                          e.stopPropagation()
                          e.dataTransfer.dropEffect = 'move'
                          setDragOverFolderId(item.nodeId)
                        }}
                        onDragLeave={() => {
                          if (dragOverFolderId === item.nodeId) setDragOverFolderId(null)
                        }}
                        onDrop={(e) => {
                          if (e.dataTransfer.types.includes('Files')) return
                          const srcId = draggedNodeId || e.dataTransfer.getData('text/plain')
                          setDraggedNodeId(null)
                          setDragOverFolderId(null)
                          if (!canDropIntoFolderNode(srcId, item)) return
                          e.preventDefault()
                          e.stopPropagation()
                          void handleInternalNodeDrop(srcId, item.nodeId)
                        }}
                        onClick={() => navigate(`/s/${space.spaceId}/node/${item.nodeId}`)}
                        className={`cursor-pointer transition-colors hover:bg-muted-surface/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring ${
                          isSelected ? 'bg-primary/5' : ''
                        } ${isDropTarget ? 'ring-2 ring-inset ring-primary/60 bg-primary/10' : ''}`}
                        data-testid={`folder-row-${item.name}`}
                      >
                        {selectableChildren.length > 0 && (
                          <td
                            className="px-3 py-2.5"
                            onClick={(e) => e.stopPropagation()}
                          >
                            {!item.traverseOnly && (
                              <Checkbox
                                checked={isSelected}
                                onCheckedChange={() => toggleSelectNode(item.nodeId)}
                                aria-label={item.name}
                                data-testid={`folder-select-${item.name}`}
                              />
                            )}
                          </td>
                        )}
                        <td className="px-4 py-2.5">
                          <div className="flex flex-wrap items-center gap-2">
                            {item.kind === 'folder' ? (
                              <Folder className="size-4 shrink-0 text-amber-500" />
                            ) : (
                              <FileTypeIcon
                                name={item.name}
                                mimeType={item.mimeType}
                                previewKind={item.previewKind}
                                className="size-4"
                              />
                            )}
                            <span className="font-medium">{item.name}</span>
                            {item.kind === 'file' && (
                              <FileCategoryBadge
                                name={item.name}
                                mimeType={item.mimeType}
                                previewKind={item.previewKind}
                              />
                            )}
                            {renderLockIndicator(item)}
                            {item.traverseOnly && (
                              <span className="inline-flex items-center gap-0.5 rounded bg-muted-surface px-1.5 py-0.5 text-[10px] text-muted-foreground">
                                <Lock className="size-2.5" />
                                {t('tree.traverseOnlyBadge')}
                              </span>
                            )}
                            {item.tags?.slice(0, 3).map((tag) => (
                              <button
                                key={tag}
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  navigate(`/tags?tag=${encodeURIComponent(tag)}`)
                                }}
                                className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground hover:bg-primary/15 hover:text-primary transition-colors"
                              >
                                #{tag}
                              </button>
                            ))}
                          </div>
                        </td>
                        <td className="hidden px-4 py-2.5 text-xs text-muted-foreground sm:table-cell">
                          {item.kind === 'file' && item.sizeBytes !== undefined
                            ? formatBytes(item.sizeBytes)
                            : '—'}
                        </td>
                        <td className="hidden px-4 py-2.5 text-xs text-muted-foreground md:table-cell">
                          {item.kind === 'file' && item.currentVersionNo
                            ? t('viewer.versionTag', { version: item.currentVersionNo })
                            : '—'}
                        </td>
                        <td className="px-4 py-2.5 text-right text-xs text-muted-foreground">
                          {formatRelativeTime(item.updatedAt, i18n.language) || '—'}
                        </td>
                        <td className="px-2 py-2.5 text-right">{renderItemActions(item)}</td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {hasMore && (
        <div className="flex justify-center">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={loading}
            onClick={() => void loadMoreChildren(space.spaceId, folder?.nodeId)}
          >
            {loading && <Loader2 className="size-3.5 animate-spin mr-1.5" />}
            {t('folder.loadMore')}
          </Button>
        </div>
      )}

      {/* Create Folder / Doc Dialog */}
      <Dialog open={createKind !== null} onOpenChange={(o) => !o && setCreateKind(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>
              {createKind === 'folder'
                ? t('tree.newFolder')
                : createKind === 'bitable'
                  ? t('feishu.newBitable')
                  : createKind === 'sheet'
                    ? t('feishu.newOnlineSheet')
                    : t('tree.newDoc')}
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleCreateSubmit(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Input
                value={createName}
                onChange={(e) => setCreateName(e.target.value)}
                placeholder={
                  createKind === 'doc'
                    ? t('tree.docNamePlaceholder')
                    : t('tree.folderNamePlaceholder')
                }
                autoFocus
                required
                data-testid="folder-create-input"
              />
              {createNameErr && (
                <p className="text-xs text-destructive">
                  {t(`tree.filenameError.${createNameErr}`)}
                </p>
              )}
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateKind(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                type="submit"
                disabled={creating || Boolean(createNameErr) || !createName.trim()}
                data-testid="folder-create-submit"
              >
                {creating ? t('common.saving') : t('common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Rename Dialog */}
      <Dialog open={renameTarget !== null} onOpenChange={(o) => !o && setRenameTarget(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('tree.renameNode')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleRenameSubmit(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Input
                value={renameValue}
                onChange={(e) => setRenameValue(e.target.value)}
                autoFocus
                required
              />
              {renameErr && (
                <p className="text-xs text-destructive">
                  {t(`tree.filenameError.${renameErr}`)}
                </p>
              )}
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setRenameTarget(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                type="submit"
                disabled={creating || Boolean(renameErr) || !renameValue.trim()}
              >
                {creating ? t('common.saving') : t('common.confirm')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Move Folder Picker */}
      {moveTarget && (
        <FolderPickerDialog
          open
          onOpenChange={(o) => !o && setMoveTarget(null)}
          spaceId={space.spaceId}
          spaceName={space.name}
          title={t('tree.moveNode')}
          confirmLabel={t('common.move')}
          excludeNodeId={moveTarget.nodeId}
          initialTargetParentId={moveTarget.parentId || ''}
          onConfirm={async (targetParentId) => {
            try {
              await nodesAPI.updateNode(space.spaceId, moveTarget.nodeId, {
                parentId: targetParentId,
              })
              await reloadAllLoaded(space.spaceId)
              toast.success(t('common.move'))
            } catch (err) {
              toast.error(mapApiError(err).message)
            }
          }}
        />
      )}

      {/* Copy Folder Picker with custom filename */}
      {copyTarget && (
        <FolderPickerDialog
          open
          onOpenChange={(o) => !o && setCopyTarget(null)}
          spaceId={space.spaceId}
          spaceName={space.name}
          title={t('tree.copyNode')}
          confirmLabel={t('common.copy')}
          initialTargetParentId={copyTarget.parentId || ''}
          showNameInput
          initialName={
            copyTarget.name.lastIndexOf('.') > 0
              ? `${copyTarget.name.slice(0, copyTarget.name.lastIndexOf('.'))}-copy${copyTarget.name.slice(copyTarget.name.lastIndexOf('.'))}`
              : `${copyTarget.name}-copy`
          }
          onConfirm={async (targetParentId, customName) => {
            try {
              const copied = await nodesAPI.copyFileNode(space.spaceId, copyTarget.nodeId, {
                targetParentId: targetParentId || undefined,
                name: customName,
              })
              upsertNode(copied)
              toast.success(t('common.copy'))
            } catch (err) {
              toast.error(mapApiError(err).message)
            }
          }}
        />
      )}

      {/* Floating Bottom Batch Action Bar */}
      {selectedNodes.length > 0 && (
        <div
          className={`fixed z-40 flex max-w-[calc(100vw-2rem)] flex-wrap items-center gap-1.5 rounded-2xl border bg-background/95 px-3 py-2 shadow-lg backdrop-blur-md transition-all ${
            uploadPanelOpen
              ? 'bottom-20 left-4 sm:bottom-5 sm:left-6'
              : 'bottom-5 left-1/2 -translate-x-1/2'
          }`}
          role="region"
          aria-label={t('batch.actionBarLabel')}
          data-testid="folder-batch-bar"
        >
          <span className="px-2 text-xs font-semibold text-foreground">
            {t('batch.selectedCount', { count: selectedNodes.length })}
          </span>
          <div className="h-4 w-px bg-border" />
          {canBatchMove && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={batchBusy}
              onClick={() => setBatchMoveOpen(true)}
              className="h-8 gap-1.5 px-2.5 text-xs"
              data-testid="batch-move-btn"
            >
              <Move className="size-3.5" />
              <span>{t('common.move')}</span>
            </Button>
          )}
          {selectedNodes.some((n) => hasCapability(n.effectiveCapabilities, 'create')) && (
            <TooltipWrapper
              label={!canBatchCopy ? t('batch.copyFilesOnlyHint') : ''}
            >
              <span className="inline-flex">
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={batchBusy || !canBatchCopy}
                  onClick={() => setBatchCopyOpen(true)}
                  className="h-8 gap-1.5 px-2.5 text-xs"
                  data-testid="batch-copy-btn"
                >
                  <Copy className="size-3.5" />
                  <span>{t('common.copy')}</span>
                </Button>
              </span>
            </TooltipWrapper>
          )}
          {canBatchEditTags && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={batchBusy}
              onClick={() => setBatchTagsOpen(true)}
              className="h-8 gap-1.5 px-2.5 text-xs"
              data-testid="batch-tags-btn"
            >
              <Tag className="size-3.5" />
              <span>{t('batch.tagsButton')}</span>
            </Button>
          )}
          {canBatchZip && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={batchBusy}
              onClick={() => void triggerZipDownload()}
              className="h-8 gap-1.5 px-2.5 text-xs"
              data-testid="batch-zip-btn"
            >
              {batchBusy ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <FileArchive className="size-3.5" />
              )}
              <span>{t('batch.downloadZip')}</span>
            </Button>
          )}
          {hasAnyDeletableSelected && (
            <TooltipWrapper
              label={
                retention.isDeleteProtected
                  ? t('retention.deleteDisabledTip')
                  : !canBatchDelete
                    ? t('batch.deleteMixedPermissionHint')
                    : ''
              }
            >
              <span className="inline-flex">
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={batchBusy || retention.isDeleteProtected || !canBatchDelete}
                  onClick={() => setBatchDeleteOpen(true)}
                  className="h-8 gap-1.5 px-2.5 text-xs text-destructive hover:text-destructive"
                  data-testid="batch-delete-btn"
                >
                  <Trash2 className="size-3.5" />
                  <span>{t('common.delete')}</span>
                </Button>
              </span>
            </TooltipWrapper>
          )}
          <div className="h-4 w-px bg-border" />
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-7 w-7"
            onClick={() => setSelectedIds(new Set())}
            aria-label={t('batch.clearSelection')}
            data-testid="batch-clear-btn"
          >
            <X className="size-3.5" />
          </Button>
        </div>
      )}

      {/* Batch Move Picker */}
      {batchMoveOpen && (
        <FolderPickerDialog
          open
          onOpenChange={setBatchMoveOpen}
          spaceId={space.spaceId}
          spaceName={space.name}
          title={t('batch.moveTitle', { count: selectedNodes.length })}
          confirmLabel={t('common.move')}
          excludeNodeIds={selectedNodes.map((n) => n.nodeId)}
          initialTargetParentId={folder?.nodeId || ''}
          onConfirm={handleBatchMoveConfirm}
        />
      )}

      {/* Batch Copy Picker */}
      {batchCopyOpen && (
        <FolderPickerDialog
          open
          onOpenChange={setBatchCopyOpen}
          spaceId={space.spaceId}
          spaceName={space.name}
          title={t('batch.copyTitle', { count: selectedNodes.length })}
          confirmLabel={t('common.copy')}
          initialTargetParentId={folder?.nodeId || ''}
          onConfirm={handleBatchCopyConfirm}
        />
      )}

      {/* Batch Tags Dialog */}
      <BatchTagsDialog
        open={batchTagsOpen}
        onOpenChange={setBatchTagsOpen}
        selectedCount={selectedNodes.length}
        onSubmit={handleBatchTagsSubmit}
      />

      {/* Batch Delete Confirmation */}
      <AlertDialog open={batchDeleteOpen} onOpenChange={setBatchDeleteOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('batch.deleteConfirmTitle', { count: selectedNodes.length })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t('batch.deleteConfirmDesc', { days: space.trashRetentionDays || 30 })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => void executeBatchDelete()}
              data-testid="batch-delete-confirm"
            >
              {t('tree.moveToTrash')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Delete Current Folder Confirmation */}
      {folder && (
        <AlertDialog
          open={deleteCurrentFolderOpen}
          onOpenChange={setDeleteCurrentFolderOpen}
        >
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>
                {t('folder.deleteCurrentFolderConfirmTitle', { name: folder.name })}
              </AlertDialogTitle>
              <AlertDialogDescription>
                {t('folder.deleteCurrentFolderConfirmDesc', {
                  days: space.trashRetentionDays || 30,
                })}
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
              <AlertDialogAction
                className="bg-destructive text-white hover:bg-destructive/90"
                onClick={() => void executeDeleteCurrentFolder()}
                data-testid="folder-delete-current-confirm"
              >
                {t('tree.moveToTrash')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}

      {/* Upload Preflight & .gitignore Rules Studio */}
      <UploadPreflightDialog
        open={preflightOpen}
        onOpenChange={setPreflightOpen}
        space={space}
        payload={preflightPayload}
        onConfirmUpload={(selected) => void handleEnqueueUpload(selected)}
      />

      {/* New From Template & Manage Space Templates */}
      <NewFromTemplateModal
        open={templateCreateOpen}
        onOpenChange={setTemplateCreateOpen}
        spaceId={space.spaceId}
        spaceName={space.name}
        parentId={folder?.nodeId}
        canManageTemplates={canManageAcl}
        onOpenManage={() => setTemplateManageOpen(true)}
      />
      {canManageAcl && (
        <ManageTemplatesDialog
          open={templateManageOpen}
          onOpenChange={setTemplateManageOpen}
          spaceId={space.spaceId}
        />
      )}
      {importEnabled && (
        <ImportWizardDialog
          open={importWizardOpen}
          onOpenChange={setImportWizardOpen}
          spaceId={space.spaceId}
          parentId={folder?.nodeId}
          onCompleted={() => void reloadAllLoaded(space.spaceId)}
        />
      )}
      <CreateShortcutModal
        open={shortcutTarget !== null}
        onOpenChange={(o) => !o && setShortcutTarget(null)}
        sourceSpaceId={space.spaceId}
        node={shortcutTarget}
      />
      <TransferToSpaceModal
        open={transferTarget !== null}
        onOpenChange={(o) => !o && setTransferTarget(null)}
        sourceSpaceId={space.spaceId}
        node={transferTarget}
        onTransferred={() => void reloadAllLoaded(space.spaceId)}
      />
    </div>
  )
}
