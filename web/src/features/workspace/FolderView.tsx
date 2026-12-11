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
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogFooter,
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
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import { ManageTemplatesDialog } from '@/features/templates/ManageTemplatesDialog'
import { NewFromTemplateModal } from '@/features/templates/NewFromTemplateModal'
import { resolveApiUrl } from '@/lib/api/client'
import { isStepUpRequiredError, mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import type { BreadcrumbItem, Space, SpaceNode, TextContentPayload } from '@/lib/api/types'
import { hasCapability, isMarkdownFile } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { formatRelativeTime } from '@/lib/dateLocale'
import {
  extractDroppedEntries,
  extractInputEntries,
  useUploadQueueStore,
} from '@/lib/upload/uploadManager'
import { validateWindowsFilename } from '@/lib/windowsFilename'
import { useDrawersStore } from '@/stores/drawers'
import { useRealtimeStore } from '@/stores/realtime'
import { useStepUpStore } from '@/stores/stepUp'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { useUserSettingsStore } from '@/stores/userSettings'
import {
  BookOpen,
  Copy,
  File,
  FileArchive,
  FilePlus2,
  FileText,
  Folder,
  FolderPlus,
  FolderUp,
  History,
  LayoutGrid,
  List,
  Loader2,
  Lock,
  MoreHorizontal,
  Move,
  Pencil,
  Share2,
  Shield,
  Sparkles,
  Tag,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { BatchTagsDialog, type BatchTagsSubmission } from './BatchTagsDialog'
import { BreadcrumbsBar } from './BreadcrumbsBar'

const EMPTY_NODES: SpaceNode[] = []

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
  const promptStepUp = useStepUpStore((s) => s.promptStepUp)
  const retention = useSpaceRetentionStatus(space.spaceId)

  const [readme, setReadme] = useState<TextContentPayload | null>(null)
  const [dragActive, setDragActive] = useState(false)

  const [createKind, setCreateKind] = useState<'folder' | 'doc' | null>(null)
  const [createName, setCreateName] = useState('')
  const [creating, setCreating] = useState(false)

  const [renameTarget, setRenameTarget] = useState<SpaceNode | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [moveTarget, setMoveTarget] = useState<SpaceNode | null>(null)
  const [copyTarget, setCopyTarget] = useState<SpaceNode | null>(null)

  // Batch selection & dialogs
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set())
  const [batchMoveOpen, setBatchMoveOpen] = useState(false)
  const [batchCopyOpen, setBatchCopyOpen] = useState(false)
  const [batchTagsOpen, setBatchTagsOpen] = useState(false)
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false)
  const [batchBusy, setBatchBusy] = useState(false)
  const [templateCreateOpen, setTemplateCreateOpen] = useState(false)
  const [templateManageOpen, setTemplateManageOpen] = useState(false)

  useEffect(() => {
    setSelectedIds(new Set())
  }, [space.spaceId, folder?.nodeId])

  const isTraverseOnly = Boolean(folder?.traverseOnly)
  const caps = folder ? folder.effectiveCapabilities : space.effectiveCapabilities
  const canCreateFolder = !isTraverseOnly && hasCapability(caps, 'create')
  const canUpload = !isTraverseOnly && hasCapability(caps, 'create')
  const canOverwrite = !isTraverseOnly && hasCapability(caps, 'edit')
  const canShareFolder = Boolean(folder && !isTraverseOnly && hasCapability(caps, 'share'))
  const canManageAcl = !isTraverseOnly && hasCapability(caps, 'manage_acl')

  useEffect(() => {
    useTreeStore.getState().setSpace(space.spaceId)
    void loadChildren(space.spaceId, folder?.nodeId)
  }, [space.spaceId, folder?.nodeId, refreshNonce, loadChildren])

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
    async (entries: ReturnType<typeof extractInputEntries>) => {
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

  const createCandidate =
    createKind === 'doc' && createName.trim() && !createName.trim().includes('.')
      ? `${createName.trim()}.md`
      : createName.trim()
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
    () => children.filter((c) => !c.traverseOnly),
    [children],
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

  const executeBatchDelete = async () => {
    const nodeIds = selectedNodes.map((n) => n.nodeId)
    setBatchDeleteOpen(false)
    if (nodeIds.length === 0) return
    setBatchBusy(true)
    try {
      const res = await nodesAPI.batchDeleteNodes(space.spaceId, nodeIds)
      for (const id of res.nodeIds.length > 0 ? res.nodeIds : nodeIds) {
        removeNode(id)
      }
      setSelectedIds(new Set())
      toast.success(t('batch.deletedToast', { count: res.processed || nodeIds.length }), {
        action: {
          label: t('viewer.viewTrash'),
          onClick: () => navigate(`/s/${space.spaceId}/trash`),
        },
      })
    } catch (err) {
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

  const renderItemActions = (item: SpaceNode) => {
    const ic = item.effectiveCapabilities
    const canRenameMove = !item.traverseOnly && hasCapability(ic, 'rename_move')
    const canCopy = item.kind === 'file' && !item.traverseOnly && hasCapability(ic, 'create')
    const canHistory = item.kind === 'file' && !item.traverseOnly && hasCapability(ic, 'history_view')
    const canShare = !item.traverseOnly && hasCapability(ic, 'share')
    const canAcl = !item.traverseOnly && hasCapability(ic, 'manage_acl')
    const canDelete = !item.traverseOnly && hasCapability(ic, 'delete')
    if (!canRenameMove && !canCopy && !canHistory && !canShare && !canAcl && !canDelete) {
      return null
    }
    return (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-7 w-7"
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
        if (e.dataTransfer.items?.length || e.dataTransfer.files?.length) {
          e.preventDefault()
          void extractDroppedEntries(e.dataTransfer).then(handleEnqueueUpload)
        }
      }}
    >
      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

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
          {canUpload && (
            <>
              <Button
                size="sm"
                onClick={() => {
                  setCreateName('')
                  setCreateKind('doc')
                }}
                className="gap-1.5"
                data-testid="folder-new-doc-btn"
              >
                <FilePlus2 className="size-4" />
                <span>{t('tree.newDoc')}</span>
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() => setTemplateCreateOpen(true)}
                className="gap-1.5"
                data-testid="folder-new-from-template-btn"
              >
                <Sparkles className="size-4" />
                <span>{t('templates.newFromTemplateButton')}</span>
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() => fileInputRef.current?.click()}
                className="gap-1.5"
                data-testid="folder-upload-btn"
              >
                <Upload className="size-4" />
                <span>{t('tree.uploadFiles')}</span>
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() => folderInputRef.current?.click()}
                className="gap-1.5"
                data-testid="folder-upload-dir-btn"
              >
                <FolderUp className="size-4" />
                <span>{t('upload.uploadFolder')}</span>
              </Button>
              <input
                ref={fileInputRef}
                type="file"
                multiple
                className="hidden"
                onChange={(e) => {
                  if (e.target.files) {
                    void handleEnqueueUpload(extractInputEntries(e.target.files))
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
                    void handleEnqueueUpload(extractInputEntries(e.target.files))
                    e.target.value = ''
                  }
                }}
              />
            </>
          )}
          {canCreateFolder && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setCreateName('')
                setCreateKind('folder')
              }}
              className="gap-1.5"
              data-testid="folder-new-folder-btn"
            >
              <FolderPlus className="size-4" />
              <span>{t('tree.newFolder')}</span>
            </Button>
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
          {canManageAcl && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openAcl(space.spaceId, folder)}
              className="gap-1.5"
              data-testid="folder-acl-btn"
            >
              <Shield className="size-4" />
              <span>{t('tree.permissions')}</span>
            </Button>
          )}
          <div className="flex items-center rounded-md border bg-muted-surface/40 p-0.5">
            <Button
              type="button"
              variant={defaultViewMode === 'list' ? 'secondary' : 'ghost'}
              size="icon"
              className="h-7 w-7"
              title={t('folder.listView')}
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
              onClick={() => setDefaultViewMode('grid')}
            >
              <LayoutGrid className="size-3.5" />
            </Button>
          </div>
        </div>
      </div>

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
            {children.map((item) => {
              const isSelected = selectedIds.has(item.nodeId)
              return (
                <div
                  key={item.nodeId}
                  role="button"
                  tabIndex={0}
                  onClick={() => navigate(`/s/${space.spaceId}/node/${item.nodeId}`)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      navigate(`/s/${space.spaceId}/node/${item.nodeId}`)
                    }
                  }}
                  className={`flex flex-col gap-2 rounded-xl border bg-card p-4 text-left transition-all hover:border-primary/40 hover:shadow-xs cursor-pointer ${
                    isSelected ? 'border-primary bg-primary/5' : ''
                  }`}
                  data-testid={`folder-card-${item.name}`}
                >
                  <div className="flex items-center gap-2">
                    {!item.traverseOnly && (
                      <div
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
                    {item.kind === 'folder' ? (
                      <Folder className="size-5 shrink-0 text-amber-500" />
                    ) : isMarkdownFile(item.name, item.mimeType) ? (
                      <FileText className="size-5 shrink-0 text-primary" />
                    ) : (
                      <File className="size-5 shrink-0 text-muted-foreground" />
                    )}
                    <span className="truncate font-medium flex-1">{item.name}</span>
                    {item.traverseOnly && (
                      <Lock className="size-3.5 shrink-0 text-muted-foreground" />
                    )}
                    {renderItemActions(item)}
                  </div>
                  {item.tags && item.tags.length > 0 && (
                    <div className="flex flex-wrap gap-1">
                      {item.tags.slice(0, 3).map((tag) => (
                        <span
                          key={tag}
                          className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground"
                        >
                          #{tag}
                        </span>
                      ))}
                    </div>
                  )}
                  <div className="flex items-center justify-between text-xs text-muted-foreground mt-auto">
                    <span>
                      {item.kind === 'file' && item.sizeBytes !== undefined
                        ? formatBytes(item.sizeBytes)
                        : ''}
                    </span>
                    <span>{formatRelativeTime(item.updatedAt, i18n.language)}</span>
                  </div>
                </div>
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
                <th className="px-4 py-2.5 font-medium">{t('folder.nameCol')}</th>
                <th className="hidden px-4 py-2.5 font-medium sm:table-cell">
                  {t('folder.sizeCol')}
                </th>
                <th className="hidden px-4 py-2.5 font-medium md:table-cell">
                  {t('folder.versionCol')}
                </th>
                <th className="px-4 py-2.5 text-right font-medium">{t('folder.updatedCol')}</th>
                <th className="w-10 px-2 py-2.5" />
              </tr>
            </thead>
            <tbody className="divide-y">
              {children.map((item) => {
                const isSelected = selectedIds.has(item.nodeId)
                return (
                  <tr
                    key={item.nodeId}
                    onClick={() => navigate(`/s/${space.spaceId}/node/${item.nodeId}`)}
                    className={`cursor-pointer transition-colors hover:bg-muted-surface/50 ${
                      isSelected ? 'bg-primary/5' : ''
                    }`}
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
                        ) : isMarkdownFile(item.name, item.mimeType) ? (
                          <FileText className="size-4 shrink-0 text-primary" />
                        ) : (
                          <File className="size-4 shrink-0 text-muted-foreground" />
                        )}
                        <span className="font-medium">{item.name}</span>
                        {item.traverseOnly && (
                          <span className="inline-flex items-center gap-0.5 rounded bg-muted-surface px-1.5 py-0.5 text-[10px] text-muted-foreground">
                            <Lock className="size-2.5" />
                            {t('tree.traverseOnlyBadge')}
                          </span>
                        )}
                        {item.tags?.slice(0, 3).map((tag) => (
                          <span
                            key={tag}
                            className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground"
                          >
                            #{tag}
                          </span>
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
              {createKind === 'folder' ? t('tree.newFolder') : t('tree.newDoc')}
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
          className="fixed bottom-5 left-1/2 z-40 flex max-w-[calc(100vw-2rem)] -translate-x-1/2 flex-wrap items-center gap-1.5 rounded-2xl border bg-background/95 px-3 py-2 shadow-lg backdrop-blur-md"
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
          {canBatchDelete && (
            <TooltipWrapper
              label={retention.isDeleteProtected ? t('retention.deleteDisabledTip') : ''}
            >
              <span className="inline-flex">
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={batchBusy || retention.isDeleteProtected}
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
    </div>
  )
}
