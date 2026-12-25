import { FileTypeIcon } from '@/components/FileTypeIcon'
import { FolderPickerDialog } from '@/components/FolderPickerDialog'
import { TooltipWrapper } from '@/components/TooltipWrapper'
import { Button } from '@kanri/design-system/office'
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
import { ManageTemplatesDialog } from '@/features/templates/ManageTemplatesDialog'
import { NewFromTemplateModal } from '@/features/templates/NewFromTemplateModal'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import type { SpaceNode } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { formatDateTime } from '@/lib/dateLocale'
import { cn } from '@/lib/utils'
import { validateWindowsFilename } from '@/lib/windowsFilename'
import { useDrawersStore } from '@/stores/drawers'
import { isLockActive, useLocksStore } from '@/stores/locks'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { ROOT_KEY, useTreeStore } from '@/stores/tree'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import {
  ChevronDown,
  ChevronRight,
  Copy,
  FilePlus2,
  Folder,
  FolderOpen,
  FolderPlus,
  History,
  Link2,
  Loader2,
  Lock,
  LockKeyhole,
  MoreHorizontal,
  Move,
  Pencil,
  Pin,
  Plus,
  RefreshCw,
  Share2,
  Shield,
  Sparkles,
  Trash2,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { inferSuiteKind, stripCloudSuffix, useWorkspaceTabsStore } from '@kanri/app-shell'

type ModalAction =
  | null
  | { kind: 'create-folder'; parentId?: string }
  | { kind: 'create-doc'; parentId?: string }
  | { kind: 'rename'; node: SpaceNode }

export function TreePanel() {
  const { t, i18n } = useTranslation('kanri')
  const { nodeId: activeNodeId } = useParams()
  const navigate = useNavigate()

  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const activeSpace = useSpacesStore(
    (s) => s.spaces.find((sp) => sp.spaceId === s.activeSpaceId) ?? null,
  )
  const locksEnabled = useSiteConfigStore((s) => s.config.features.locksEnabled)
  const spaceLocks = useLocksStore((s) =>
    activeSpaceId ? s.locksBySpace[activeSpaceId] : undefined,
  )
  const loadSpaceLocks = useLocksStore((s) => s.loadSpaceLocks)
  const usersById = useUserDirectoryStore((s) => s.usersById)

  const childrenByParent = useTreeStore((s) => s.childrenByParent)
  const hasMoreByParent = useTreeStore((s) => s.hasMoreByParent)
  const nodesById = useTreeStore((s) => s.nodesById)
  const expandedIds = useTreeStore((s) => s.expandedIds)
  const loadingParents = useTreeStore((s) => s.loadingParents)
  const treeError = useTreeStore((s) => s.error)
  const setSpace = useTreeStore((s) => s.setSpace)
  const loadChildren = useTreeStore((s) => s.loadChildren)
  const loadMoreChildren = useTreeStore((s) => s.loadMoreChildren)
  const toggleExpand = useTreeStore((s) => s.toggleExpand)
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const removeNode = useTreeStore((s) => s.removeNode)
  const reloadAllLoaded = useTreeStore((s) => s.reloadAllLoaded)

  const openAcl = useDrawersStore((s) => s.openAcl)
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openShare = useDrawersStore((s) => s.openShare)

  const [modal, setModal] = useState<ModalAction>(null)
  const [moveTarget, setMoveTarget] = useState<SpaceNode | null>(null)
  const [copyTarget, setCopyTarget] = useState<SpaceNode | null>(null)
  const [inputValue, setInputValue] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [draggedNodeId, setDraggedNodeId] = useState<string | null>(null)
  const [dragOverFolderId, setDragOverFolderId] = useState<string | null>(null)
  const [templateParentId, setTemplateParentId] = useState<string | undefined>(undefined)
  const [templateModalOpen, setTemplateModalOpen] = useState(false)
  const [manageTemplatesOpen, setManageTemplatesOpen] = useState(false)

  useEffect(() => {
    if (!activeSpaceId) return
    setSpace(activeSpaceId)
    void loadChildren(activeSpaceId)
    if (locksEnabled) {
      void loadSpaceLocks(activeSpaceId)
    }
  }, [activeSpaceId, setSpace, loadChildren, locksEnabled, loadSpaceLocks])

  if (!activeSpaceId || !activeSpace) {
    return (
      <div className="p-4 text-center text-xs text-muted-foreground">
        {t('nav.noSpaces')}
      </div>
    )
  }

  const rootItems = childrenByParent[ROOT_KEY] ?? []
  const isRootLoading = Boolean(loadingParents[ROOT_KEY])
  const hasMoreRoot = Boolean(hasMoreByParent[ROOT_KEY])

  const canCreateFolderAtRoot = hasCapability(activeSpace.effectiveCapabilities, 'create')
  const canCreateFileAtRoot = hasCapability(activeSpace.effectiveCapabilities, 'create')

  const openCreateModal = (kind: 'create-folder' | 'create-doc', parentId?: string) => {
    setInputValue('')
    setModal({ kind, parentId })
  }

  const openRenameModal = (node: SpaceNode) => {
    setInputValue(node.name)
    setModal({ kind: 'rename', node })
  }

  const handleDeleteNode = async (node: SpaceNode) => {
    try {
      await nodesAPI.deleteNodeToTrash(activeSpaceId, node.nodeId)
      removeNode(node.nodeId)
      toast.success(
        t('viewer.deletedWithRetention', {
          name: node.name,
          days: activeSpace.trashRetentionDays || 30,
        }),
        {
          action: {
            label: t('viewer.viewTrash'),
            onClick: () => navigate(`/s/${activeSpaceId}/trash`),
          },
        },
      )
      if (activeNodeId === node.nodeId) {
        navigate(`/s/${activeSpaceId}`)
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const canHostWikiChildren = (node: SpaceNode): boolean => {
    if (node.kind === 'folder') return true
    if (node.kind !== 'file') return false
    return (
      node.previewKind === 'markdown' ||
      node.previewKind === 'bitable' ||
      node.previewKind === 'sheet' ||
      /\.(md|markdown|mdx|kbase|ksheet)$/i.test(node.name)
    )
  }

  const handleTogglePin = async (node: SpaceNode) => {
    try {
      const updated = node.pinnedAt
        ? await nodesAPI.unpinNode(activeSpaceId, node.nodeId)
        : await nodesAPI.pinNode(activeSpaceId, node.nodeId)
      upsertNode(updated)
      toast.success(node.pinnedAt ? t('feishu.unpinnedToast') : t('feishu.pinnedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const canDropInto = (sourceNodeId: string | null, destFolder: SpaceNode | null): boolean => {
    if (!sourceNodeId) return false
    const src = nodesById[sourceNodeId]
    if (!src) return false
    if (destFolder === null) {
      // Root drop zone
      return Boolean(src.parentId) && canCreateFolderAtRoot
    }
    if (!canHostWikiChildren(destFolder) || destFolder.traverseOnly) return false
    if (destFolder.nodeId === sourceNodeId) return false
    if (destFolder.ancestorIds?.includes(sourceNodeId)) return false
    if (src.parentId === destFolder.nodeId) return false
    return hasCapability(destFolder.effectiveCapabilities, 'create') ||
      hasCapability(destFolder.effectiveCapabilities, 'rename_move')
  }

  const handleDropIntoFolder = async (sourceNodeId: string, destFolderId: string) => {
    if (!sourceNodeId || sourceNodeId === destFolderId) return
    const src = nodesById[sourceNodeId]
    if (!src || (src.parentId || '') === destFolderId) return
    try {
      await nodesAPI.updateNode(activeSpaceId, sourceNodeId, {
        parentId: destFolderId,
      })
      await reloadAllLoaded(activeSpaceId)
      toast.success(t('common.move'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const candidateName =
    modal?.kind === 'create-doc' && inputValue.trim() && !inputValue.trim().includes('.')
      ? `${inputValue.trim()}.md`
      : inputValue.trim()
  const modalNameErr = inputValue.length > 0 ? validateWindowsFilename(candidateName) : null

  const handleModalSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!modal) return
    const errCode = validateWindowsFilename(candidateName)
    if (errCode) {
      toast.error(t(`tree.filenameError.${errCode}`))
      return
    }
    setSubmitting(true)
    try {
      if (modal.kind === 'create-folder') {
        const created = await nodesAPI.createFolder(activeSpaceId, {
          parentId: modal.parentId || undefined,
          name: candidateName,
        })
        upsertNode(created)
        if (modal.parentId && !expandedIds.includes(modal.parentId)) {
          await toggleExpand(activeSpaceId, modal.parentId)
        }
        navigate(`/s/${activeSpaceId}/node/${created.nodeId}`)
      } else if (modal.kind === 'create-doc') {
        const titleHeading = candidateName.replace(/\.(md|markdown|txt)$/i, '')
        const created = await nodesAPI.createFile(activeSpaceId, {
          parentId: modal.parentId || undefined,
          name: candidateName,
          content: `# ${titleHeading}\n\n`,
          mimeType: candidateName.toLowerCase().endsWith('.md') ? 'text/markdown' : 'text/plain',
          changeNote: 'Created document',
        })
        upsertNode(created)
        if (modal.parentId && !expandedIds.includes(modal.parentId)) {
          await toggleExpand(activeSpaceId, modal.parentId)
        }
        navigate(`/s/${activeSpaceId}/node/${created.nodeId}?mode=edit`)
      } else if (modal.kind === 'rename') {
        const updated = await nodesAPI.updateNode(activeSpaceId, modal.node.nodeId, {
          name: candidateName,
        })
        upsertNode(updated)
        toast.success(t('common.rename'))
      }
      setModal(null)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  const renderNode = (node: SpaceNode, depth: number) => {
    const isFolder = node.kind === 'folder'
    const isShortcut = node.kind === 'shortcut'
    const hostable = canHostWikiChildren(node)
    const showExpandChevron = isFolder || Boolean(node.hasChildren) || (childrenByParent[node.nodeId]?.length ?? 0) > 0
    const isExpanded = expandedIds.includes(node.nodeId)
    const isActive = activeNodeId === node.nodeId
    const isLoadingChild = Boolean(loadingParents[node.nodeId])
    const children = childrenByParent[node.nodeId] ?? []

    const caps = node.effectiveCapabilities
    const canCreateChildFolder = isFolder && !node.traverseOnly && hasCapability(caps, 'create')
    const canCreateChildFile = hostable && !node.traverseOnly && hasCapability(caps, 'create')
    const canRenameMove = !node.traverseOnly && hasCapability(caps, 'rename_move')
    const canCopy = node.kind === 'file' && !node.traverseOnly && hasCapability(caps, 'create')
    const canDelete = !node.traverseOnly && hasCapability(caps, 'delete')
    const canHistory = node.kind === 'file' && !node.traverseOnly && hasCapability(caps, 'history_view')
    const canShare = !isShortcut && !node.traverseOnly && hasCapability(caps, 'share')
    const canManageAcl = !isShortcut && !node.traverseOnly && hasCapability(caps, 'manage_acl')
    const canPin = !node.traverseOnly && hasCapability(caps, 'edit')

    const hasAnyMenuAction =
      canCreateChildFolder ||
      canCreateChildFile ||
      canRenameMove ||
      canCopy ||
      canDelete ||
      canHistory ||
      canShare ||
      canManageAcl

    const nodeLock =
      !isFolder && locksEnabled && spaceLocks ? spaceLocks[node.nodeId] ?? null : null
    const activeLock = isLockActive(nodeLock) ? nodeLock : null
    const lockHolder = activeLock?.holderId ? usersById[activeLock.holderId] : undefined
    const lockHolderName =
      lockHolder?.nickname?.trim() ||
      lockHolder?.username?.trim() ||
      activeLock?.holderId?.slice(0, 8) ||
      ''
    const lockTooltip = activeLock
      ? t('locks.indicatorTooltip', {
          kind:
            activeLock.kind === 'exclusive'
              ? t('locks.kindExclusive')
              : t('locks.kindAdvisory'),
          name: lockHolderName,
          expiresAt: formatDateTime(activeLock.expiresAt, i18n.language),
        })
      : ''

    return (
      <div key={node.nodeId}>
        <div
          draggable={canRenameMove}
          onDragStart={(e) => {
            if (!canRenameMove) return
            setDraggedNodeId(node.nodeId)
            e.dataTransfer.setData('text/plain', node.nodeId)
          }}
          onDragEnd={() => {
            setDraggedNodeId(null)
            setDragOverFolderId(null)
          }}
          onDragOver={(e) => {
            if (!canDropInto(draggedNodeId, node)) return
            e.preventDefault()
            setDragOverFolderId(node.nodeId)
          }}
          onDragLeave={() => {
            if (dragOverFolderId === node.nodeId) setDragOverFolderId(null)
          }}
          onDrop={(e) => {
            e.preventDefault()
            const srcId = draggedNodeId || e.dataTransfer.getData('text/plain')
            setDraggedNodeId(null)
            setDragOverFolderId(null)
            if (canDropInto(srcId, node)) {
              void handleDropIntoFolder(srcId, node.nodeId)
            }
          }}
          className={cn(
            'group flex items-center gap-1 rounded-md px-1.5 py-1 text-sm transition-colors',
            isActive
              ? 'bg-primary/10 font-medium text-primary'
              : 'text-foreground/90 hover:bg-muted-surface/70',
            dragOverFolderId === node.nodeId && 'ring-2 ring-primary/60 bg-primary/5',
          )}
          style={{ paddingLeft: `${depth * 14 + 6}px` }}
          data-testid={`tree-node-${node.name}`}
        >
          {showExpandChevron ? (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation()
                void toggleExpand(activeSpaceId, node.nodeId)
              }}
              className="flex h-5 w-5 shrink-0 items-center justify-center rounded hover:bg-muted-surface"
              aria-label="Toggle folder"
            >
              {isLoadingChild ? (
                <Loader2 className="size-3.5 animate-spin text-muted-foreground" />
              ) : isExpanded ? (
                <ChevronDown className="size-3.5 text-muted-foreground" />
              ) : (
                <ChevronRight className="size-3.5 text-muted-foreground" />
              )}
            </button>
          ) : (
            <span className="w-5 shrink-0" />
          )}

          <button
            type="button"
            onMouseDown={(e) => {
              if (e.button === 1 && !isFolder) {
                e.preventDefault()
                const targetPath =
                  isShortcut && !node.targetMissing && node.targetSpaceId && node.targetNodeId
                    ? `/s/${node.targetSpaceId}/node/${node.targetNodeId}`
                    : `/s/${activeSpaceId}/node/${node.nodeId}`
                useWorkspaceTabsStore.getState().openTab(
                  {
                    spaceId: activeSpaceId,
                    nodeId: node.nodeId,
                    title: node.name,
                    icon: node.icon,
                    suiteKind: inferSuiteKind(node.name, node.previewKind),
                    routePath: targetPath,
                  },
                  'new-tab',
                )
              }
            }}
            onClick={(e) => {
              const targetPath =
                isShortcut && !node.targetMissing && node.targetSpaceId && node.targetNodeId
                  ? `/s/${node.targetSpaceId}/node/${node.targetNodeId}`
                  : `/s/${activeSpaceId}/node/${node.nodeId}`
              const tabMode = e.altKey ? 'split' : e.ctrlKey || e.metaKey ? 'new-tab' : 'replace'
              if (!isFolder) {
                useWorkspaceTabsStore.getState().openTab(
                  {
                    spaceId: activeSpaceId,
                    nodeId: node.nodeId,
                    title: node.name,
                    icon: node.icon,
                    suiteKind: inferSuiteKind(node.name, node.previewKind),
                    routePath: targetPath,
                  },
                  tabMode,
                )
              }
              if (e.altKey && !isFolder) {
                return
              }
              if (isFolder && node.traverseOnly && !isExpanded) {
                void toggleExpand(activeSpaceId, node.nodeId)
              }
              navigate(targetPath)
            }}
            className="flex min-w-0 flex-1 items-center gap-1.5 py-0.5 text-left"
          >
            {isShortcut ? (
              <Link2 className={cn('size-4 shrink-0', node.targetMissing ? 'text-muted-foreground/50' : 'text-primary')} />
            ) : isFolder ? (
              isExpanded ? (
                <FolderOpen className="size-4 shrink-0 text-amber-500" />
              ) : (
                <Folder className="size-4 shrink-0 text-amber-500" />
              )
            ) : node.icon ? (
              <span className="text-sm leading-none shrink-0">{node.icon}</span>
            ) : (
              <FileTypeIcon
                name={node.name}
                mimeType={node.mimeType}
                previewKind={node.previewKind}
                className="size-4"
              />
            )}
            <span className={cn('truncate', node.targetMissing && 'line-through opacity-60')}>
              {isFolder ? node.name : stripCloudSuffix(node.name)}
            </span>
            {node.pinnedAt && (
              <Pin className="size-3 shrink-0 text-primary/70" />
            )}
            {activeLock && (
              <TooltipWrapper label={lockTooltip}>
                <span
                  data-testid={`tree-node-lock-${node.nodeId}`}
                  className={cn(
                    'ml-1 inline-flex shrink-0 items-center rounded p-0.5',
                    activeLock.kind === 'exclusive'
                      ? 'bg-destructive/15 text-destructive'
                      : 'bg-amber-500/15 text-amber-700 dark:text-amber-300',
                  )}
                >
                  <LockKeyhole className="size-3" />
                </span>
              </TooltipWrapper>
            )}
            {node.traverseOnly && (
              <TooltipWrapper label={t('tree.traverseOnlyTip')}>
                <span className="ml-1 inline-flex items-center gap-0.5 rounded bg-muted-surface px-1 py-0.5 text-[10px] text-muted-foreground">
                  <Lock className="size-2.5" />
                  {t('tree.traverseOnlyBadge')}
                </span>
              </TooltipWrapper>
            )}
          </button>

          {canCreateChildFile && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation()
                openCreateModal('create-doc', node.nodeId)
              }}
              title={t('feishu.newChildPage')}
              aria-label={t('feishu.newChildPage')}
              className="flex h-6 w-6 shrink-0 items-center justify-center rounded opacity-0 transition-opacity hover:bg-muted-surface group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100"
              data-testid={`tree-node-add-child-${node.name}`}
            >
              <Plus className="size-3.5 text-muted-foreground" />
            </button>
          )}
          {hasAnyMenuAction && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button
                  type="button"
                  onClick={(e) => e.stopPropagation()}
                  aria-label={t('common.actions')}
                  className="flex h-6 w-6 shrink-0 items-center justify-center rounded opacity-0 transition-opacity hover:bg-muted-surface group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:opacity-100 [@media(hover:none)]:opacity-100"
                  data-testid={`tree-node-menu-${node.name}`}
                >
                  <MoreHorizontal className="size-3.5" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-44">
                {canCreateChildFile && (
                  <>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => openCreateModal('create-doc', node.nodeId)}
                    >
                      <FilePlus2 className="size-3.5" />
                      <span>{t('tree.newDoc')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => {
                        setTemplateParentId(node.nodeId)
                        setTemplateModalOpen(true)
                      }}
                    >
                      <Sparkles className="size-3.5" />
                      <span>{t('templates.newFromTemplateButton')}</span>
                    </DropdownMenuItem>
                  </>
                )}
                {canCreateChildFolder && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openCreateModal('create-folder', node.nodeId)}
                  >
                    <FolderPlus className="size-3.5" />
                    <span>{t('tree.newFolder')}</span>
                  </DropdownMenuItem>
                )}
                {(canCreateChildFile || canCreateChildFolder) && <DropdownMenuSeparator />}
                {canRenameMove && (
                  <>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => openRenameModal(node)}
                    >
                      <Pencil className="size-3.5" />
                      <span>{t('tree.renameNode')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="cursor-pointer gap-2"
                      onClick={() => setMoveTarget(node)}
                    >
                      <Move className="size-3.5" />
                      <span>{t('tree.moveNode')}</span>
                    </DropdownMenuItem>
                  </>
                )}
                {canCopy && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => setCopyTarget(node)}
                  >
                    <Copy className="size-3.5" />
                    <span>{t('tree.copyNode')}</span>
                  </DropdownMenuItem>
                )}
                {canHistory && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openHistory(activeSpaceId, node, 'versions')}
                  >
                    <History className="size-3.5" />
                    <span>{t('tree.history')}</span>
                  </DropdownMenuItem>
                )}
                {canShare && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openShare(activeSpaceId, node)}
                  >
                    <Share2 className="size-3.5" />
                    <span>{t('tree.share')}</span>
                  </DropdownMenuItem>
                )}
                {canManageAcl && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => openAcl(activeSpaceId, node)}
                  >
                    <Shield className="size-3.5" />
                    <span>{t('tree.permissions')}</span>
                  </DropdownMenuItem>
                )}
                {canPin && (
                  <DropdownMenuItem
                    className="cursor-pointer gap-2"
                    onClick={() => void handleTogglePin(node)}
                  >
                    <Pin className="size-3.5" />
                    <span>{node.pinnedAt ? t('feishu.unpin') : t('feishu.pin')}</span>
                  </DropdownMenuItem>
                )}
                {canDelete && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      className="cursor-pointer gap-2 text-destructive focus:text-destructive"
                      onClick={() => void handleDeleteNode(node)}
                    >
                      <Trash2 className="size-3.5" />
                      <span>{t('tree.moveToTrash')}</span>
                    </DropdownMenuItem>
                  </>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </div>

        {(isFolder || showExpandChevron) && isExpanded && (
          <div>
            {children.length === 0 && !isLoadingChild ? (
              <div
                className="py-1 text-xs text-muted-foreground"
                style={{ paddingLeft: `${(depth + 1) * 14 + 26}px` }}
              >
                {t('tree.emptyFolder')}
              </div>
            ) : (
              <>
                {children.map((child) => renderNode(child, depth + 1))}
                {Boolean(hasMoreByParent[node.nodeId]) && (
                  <div
                    className="py-1"
                    style={{ paddingLeft: `${(depth + 1) * 14 + 26}px` }}
                  >
                    <button
                      type="button"
                      disabled={isLoadingChild}
                      onClick={() => void loadMoreChildren(activeSpaceId, node.nodeId)}
                      data-testid={`tree-load-more-${node.nodeId}`}
                      className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium text-primary hover:bg-primary/10 disabled:opacity-50"
                    >
                      {isLoadingChild && <Loader2 className="size-3 animate-spin" />}
                      <span>{t('folder.loadMore')}</span>
                    </button>
                  </div>
                )}
              </>
            )}
          </div>
        )}
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-1 p-2">
      <div
        className={cn(
          'mb-1 flex items-center justify-between rounded-md px-1.5 py-1 transition-colors',
          dragOverFolderId === ROOT_KEY && 'ring-2 ring-primary/60 bg-primary/5',
        )}
        onDragOver={(e) => {
          if (!canDropInto(draggedNodeId, null)) return
          e.preventDefault()
          setDragOverFolderId(ROOT_KEY)
        }}
        onDragLeave={() => {
          if (dragOverFolderId === ROOT_KEY) setDragOverFolderId(null)
        }}
        onDrop={(e) => {
          e.preventDefault()
          const srcId = draggedNodeId || e.dataTransfer.getData('text/plain')
          setDraggedNodeId(null)
          setDragOverFolderId(null)
          if (canDropInto(srcId, null)) {
            void handleDropIntoFolder(srcId, '')
          }
        }}
      >
        <button
          type="button"
          onClick={() => navigate(`/s/${activeSpaceId}`)}
          className="text-xs font-semibold uppercase tracking-wider text-muted-foreground hover:text-foreground"
        >
          {t('tree.moveToRoot')}
        </button>
        <div className="flex items-center gap-0.5">
          {canCreateFileAtRoot && (
            <>
              <Button
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                title={t('tree.newDoc')}
                onClick={() => openCreateModal('create-doc')}
                data-testid="tree-new-doc-root"
              >
                <FilePlus2 className="size-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                title={t('templates.newFromTemplateButton')}
                onClick={() => {
                  setTemplateParentId(undefined)
                  setTemplateModalOpen(true)
                }}
                data-testid="tree-new-from-template-root"
              >
                <Sparkles className="size-3.5" />
              </Button>
            </>
          )}
          {canCreateFolderAtRoot && (
            <Button
              variant="ghost"
              size="icon"
              className="h-6 w-6"
              title={t('tree.newFolder')}
              onClick={() => openCreateModal('create-folder')}
              data-testid="tree-new-folder-root"
            >
              <FolderPlus className="size-3.5" />
            </Button>
          )}
          <Button
            variant="ghost"
            size="icon"
            className="h-6 w-6"
            title={t('common.refresh')}
            onClick={() => void reloadAllLoaded(activeSpaceId)}
          >
            <RefreshCw className="size-3.5" />
          </Button>
        </div>
      </div>

      {isRootLoading && rootItems.length === 0 ? (
        <div className="flex items-center justify-center py-8 text-muted-foreground">
          <Loader2 className="size-4 animate-spin" />
        </div>
      ) : treeError && rootItems.length === 0 ? (
        <div className="space-y-2 px-3 py-6 text-center text-xs text-muted-foreground">
          <p className="text-destructive/90">{treeError}</p>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 text-xs"
            onClick={() => void loadChildren(activeSpaceId, undefined, { force: true })}
          >
            {t('common.refresh')}
          </Button>
        </div>
      ) : rootItems.length === 0 ? (
        <div className="px-2 py-6 text-center text-xs text-muted-foreground">
          {t('tree.emptyFolder')}
        </div>
      ) : (
        <div className="space-y-0.5">
          {rootItems.map((node) => renderNode(node, 0))}
          {hasMoreRoot && (
            <div className="pt-1.5 text-center">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={isRootLoading}
                onClick={() => void loadMoreChildren(activeSpaceId)}
                data-testid="tree-load-more-root"
                className="h-7 w-full gap-1.5 text-xs text-primary hover:bg-primary/10"
              >
                {isRootLoading && <Loader2 className="size-3 animate-spin" />}
                <span>{t('folder.loadMore')}</span>
              </Button>
            </div>
          )}
        </div>
      )}

      <Dialog open={modal !== null} onOpenChange={(open) => !open && setModal(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>
              {modal?.kind === 'create-folder' && t('tree.newFolder')}
              {modal?.kind === 'create-doc' && t('tree.newDoc')}
              {modal?.kind === 'rename' && t('tree.renameNode')}
            </DialogTitle>
          </DialogHeader>

          <form onSubmit={(e) => void handleModalSubmit(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Input
                value={inputValue}
                onChange={(e) => setInputValue(e.target.value)}
                placeholder={
                  modal?.kind === 'create-doc'
                    ? t('tree.docNamePlaceholder')
                    : t('tree.folderNamePlaceholder')
                }
                autoFocus
                required
                data-testid="tree-modal-input"
              />
              {modalNameErr && (
                <p className="text-xs text-destructive">
                  {t(`tree.filenameError.${modalNameErr}`)}
                </p>
              )}
            </div>

            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModal(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                type="submit"
                disabled={submitting || Boolean(modalNameErr) || !inputValue.trim()}
                data-testid="tree-modal-submit"
              >
                {submitting ? t('common.saving') : t('common.confirm')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {moveTarget && (
        <FolderPickerDialog
          open
          onOpenChange={(o) => !o && setMoveTarget(null)}
          spaceId={activeSpaceId}
          spaceName={activeSpace.name}
          title={t('tree.moveNode')}
          confirmLabel={t('common.move')}
          excludeNodeId={moveTarget.nodeId}
          initialTargetParentId={moveTarget.parentId || ''}
          onConfirm={async (targetParentId) => {
            try {
              await nodesAPI.updateNode(activeSpaceId, moveTarget.nodeId, {
                parentId: targetParentId,
              })
              await reloadAllLoaded(activeSpaceId)
              toast.success(t('common.move'))
            } catch (err) {
              toast.error(mapApiError(err).message)
            }
          }}
        />
      )}

      {copyTarget && (
        <FolderPickerDialog
          open
          onOpenChange={(o) => !o && setCopyTarget(null)}
          spaceId={activeSpaceId}
          spaceName={activeSpace.name}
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
              const copied = await nodesAPI.copyFileNode(activeSpaceId, copyTarget.nodeId, {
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

      <NewFromTemplateModal
        open={templateModalOpen}
        onOpenChange={setTemplateModalOpen}
        spaceId={activeSpaceId}
        spaceName={activeSpace.name}
        parentId={templateParentId}
        canManageTemplates={hasCapability(activeSpace.effectiveCapabilities, 'manage_acl')}
        onOpenManage={() => setManageTemplatesOpen(true)}
      />
      {hasCapability(activeSpace.effectiveCapabilities, 'manage_acl') && (
        <ManageTemplatesDialog
          open={manageTemplatesOpen}
          onOpenChange={setManageTemplatesOpen}
          spaceId={activeSpaceId}
        />
      )}
    </div>
  )
}
