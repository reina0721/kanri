'use client'

import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type FormEvent,
  type MouseEvent,
} from 'react'
import { useParams, useAppRouter as useRouter } from '@/lib/navigation'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useTranslation } from 'react-i18next'
import {
  ChevronDown,
  ChevronRight,
  Copy,
  FilePlus2,
  FolderPlus,
  Loader2,
  Lock,
  MoreHorizontal,
  Pencil,
  Pin,
  Plus,
  RefreshCw,
  Share2,
  Shield,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, nodesAPI, type SpaceNode } from '@/lib/api'
import { createSuiteNodeInstant } from '@/lib/creation/zeroModalCreate'
import { useIntentPreload } from '@/lib/navigation/useIntentPreload'
import { spaceQueries, type TreeListResult } from '@/lib/queries/workspaceQueries'
import { localSearchIndex } from '@/lib/search/localSearchIndex'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn, validateWindowsFilename } from '@/lib/utils'
import { FileSuiteIcon, inferSuiteKind, stripSuiteExtension } from './FileSuiteIcon'
import { AclPermissionsDrawer, ShareModal } from '@/features/collaboration'
import { handleAltClickLink } from '@/features/shell-power/altClick'
import { isSidePeekEnabled, openInSidePeekIfEnabled } from '@/features/shell-power/sidePeekStore'
import { Button } from '@/components/ui/button'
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
import { Skeleton } from '@/components/ui/skeleton'

type TreeActionModalState =
  | null
  | { kind: 'rename'; node: SpaceNode }
  | { kind: 'create-folder'; parentId?: string }
  | { kind: 'create-doc'; parentId?: string }

type DelegatedMenuState = {
  node: SpaceNode
  x: number
  y: number
} | null

type FlatTreeRow =
  | {
      type: 'node'
      key: string
      node: SpaceNode
      depth: number
      showExpandToggle: boolean
      expanded: boolean
      canHostChildren: boolean
    }
  | {
      type: 'loading'
      key: string
      parentId: string
      depth: number
    }

const collatorCache = new Map<string, Intl.Collator>()

function getTreeCollator(locale?: string): Intl.Collator {
  const key = locale || 'default'
  let collator = collatorCache.get(key)
  if (!collator) {
    collator = new Intl.Collator(locale || undefined, { numeric: true, sensitivity: 'base' })
    collatorCache.set(key, collator)
  }
  return collator
}

function sortTreeNodes(items: SpaceNode[], collator: Intl.Collator): SpaceNode[] {
  return [...items].sort((a, b) => {
    if (Boolean(a.pinned) !== Boolean(b.pinned)) return a.pinned ? -1 : 1
    if (a.kind !== b.kind) return a.kind === 'folder' ? -1 : 1
    return collator.compare(a.name, b.name)
  })
}

function canNodeHostChildren(node: SpaceNode): boolean {
  if (node.kind === 'folder' || Boolean(node.hasChildren)) return true
  const suiteKind = inferSuiteKind(node.name, node.kind, node.mimeType)
  return ['doc', 'form', 'bitable', 'sheet', 'whiteboard', 'mindnote'].includes(suiteKind)
}

/**
 * Isolated dialog subcomponent owning its own input state so typing a filename
 * causes zero TreePanel or virtualized row re-renders.
 */
function TreeActionModal({
  spaceId,
  modal,
  onClose,
  onNavigate,
}: {
  spaceId: string
  modal: TreeActionModalState
  onClose: () => void
  onNavigate?: () => void
}) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const [inputValue, setInputValue] = useState('')
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!modal) {
      setInputValue('')
      return
    }
    setInputValue(modal.kind === 'rename' ? modal.node.name : '')
  }, [modal])

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!spaceId || !modal) return
    const trimmed = inputValue.trim()
    const errKey = validateWindowsFilename(trimmed)
    if (errKey) {
      toast.error(t(`tree.filenameError.${errKey}`))
      return
    }
    setSubmitting(true)
    try {
      if (modal.kind === 'rename') {
        await nodesAPI.updateNode(spaceId, modal.node.nodeId, { name: trimmed })
      } else if (modal.kind === 'create-folder') {
        await nodesAPI.createFolder(spaceId, { parentId: modal.parentId, name: trimmed })
      } else if (modal.kind === 'create-doc') {
        const finalName = trimmed.toLowerCase().endsWith('.md') ? trimmed : `${trimmed}.md`
        const created = await nodesAPI.createFile(spaceId, {
          parentId: modal.parentId,
          name: finalName,
          content: `# ${trimmed.replace(/\.md$/i, '')}\n\n`,
          mimeType: 'text/markdown',
        })
        router.push(`/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(created.nodeId)}`)
        onNavigate?.()
      }
      await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      onClose()
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={modal !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>
            {modal?.kind === 'rename'
              ? t('tree.renameNode')
              : modal?.kind === 'create-folder'
                ? t('tree.newFolder')
                : t('tree.newDoc')}
          </DialogTitle>
        </DialogHeader>
        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
          <Input
            value={inputValue}
            onChange={(e) => setInputValue(e.target.value)}
            placeholder={
              modal?.kind === 'create-folder'
                ? t('tree.folderNamePlaceholder')
                : t('tree.docNamePlaceholder')
            }
            autoFocus
            required
          />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" disabled={submitting || !inputValue.trim()}>
              {submitting && <Loader2 className="size-4 animate-spin" />}
              {t('common.confirm')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function TreePanel({ onNavigate }: { onNavigate?: () => void }) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const { getNodePreloadHandlers } = useIntentPreload()
  const params = useParams<{ spaceId?: string; nodeId?: string }>()
  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)
  const spacesCache = useWorkspaceUiStore((s) => s.spacesCache)
  const expandedNodeIds = useWorkspaceUiStore((s) => s.expandedNodeIds)
  const toggleNodeExpanded = useWorkspaceUiStore((s) => s.toggleNodeExpanded)

  const spaceId = (typeof params?.spaceId === 'string' && params.spaceId) || activeSpaceId
  const activeNodeId = typeof params?.nodeId === 'string' ? params.nodeId : undefined

  const [modal, setModal] = useState<TreeActionModalState>(null)
  const [menuState, setMenuState] = useState<DelegatedMenuState>(null)
  const [creatingInstantDoc, setCreatingInstantDoc] = useState(false)
  const [shareNode, setShareNode] = useState<SpaceNode | null>(null)
  const [aclNode, setAclNode] = useState<SpaceNode | null>(null)

  const listContainerRef = useRef<HTMLDivElement | null>(null)
  const [scrollElement, setScrollElement] = useState<HTMLElement | null>(null)
  const [scrollMargin, setScrollMargin] = useState(0)

  const zeroModalCreation = siteConfig?.portal?.workspaceZeroModalCreation !== false
  const collator = useMemo(() => getTreeCollator(i18n.language), [i18n.language])
  const currentSpaceName = useMemo(
    () => spacesCache.find((s) => s.spaceId === spaceId)?.name ?? '',
    [spaceId, spacesCache],
  )

  const rootQuery = useQuery({
    ...spaceQueries.tree(spaceId || '', 'root'),
    enabled: Boolean(spaceId),
  })

  const locksQuery = useQuery({
    ...spaceQueries.locks(spaceId || ''),
    enabled: Boolean(spaceId && siteConfig.features.locksEnabled),
  })

  const lockedNodeIds = useMemo(
    () => new Set((locksQuery.data ?? []).map((l) => l.nodeId)),
    [locksQuery.data],
  )

  // Discover all reachable expanded folder IDs for this space from root + cached child trees.
  // Computed directly (O(expanded folders)) so nested expanded children are discovered immediately
  // on the render triggered when their parent finishes loading via useQueries.
  const expandedVisibleParentIds: string[] = []
  if (spaceId && rootQuery.data?.items) {
    const visited = new Set<string>()
    const queue: SpaceNode[] = [...rootQuery.data.items]
    while (queue.length > 0) {
      const node = queue.shift()!
      if (visited.has(node.nodeId)) continue
      visited.add(node.nodeId)
      const showExpandToggle = node.kind === 'folder' || Boolean(node.hasChildren)
      if (!showExpandToggle || !expandedNodeIds[node.nodeId]) continue
      expandedVisibleParentIds.push(node.nodeId)
      const cached = queryClient.getQueryData<TreeListResult>(
        spaceQueries.tree(spaceId, node.nodeId).queryKey,
      )
      if (cached?.items) {
        for (const child of cached.items) {
          queue.push(child)
        }
      }
    }
  }

  const childrenQueries = useQueries({
    queries: expandedVisibleParentIds.map((parentId) => ({
      ...spaceQueries.tree(spaceId || '', parentId),
      enabled: Boolean(spaceId),
    })),
  })

  // Map parentId -> { items, isLoading } from live useQueries results
  const childrenMap = useMemo(() => {
    const map = new Map<string, { items: SpaceNode[]; isLoading: boolean }>()
    for (let i = 0; i < expandedVisibleParentIds.length; i++) {
      const pid = expandedVisibleParentIds[i]
      const q = childrenQueries[i]
      if (!pid || !q) continue
      map.set(pid, {
        items: q.data?.items ?? [],
        isLoading: q.isLoading,
      })
    }
    return map
  }, [expandedVisibleParentIds, childrenQueries])

  // Flatten visible tree rows in DFS order with cached Collator sorting
  const { flatRows, allLoadedNodes } = useMemo(() => {
    const rows: FlatTreeRow[] = []
    const loaded: SpaceNode[] = []
    const rootItems = rootQuery.data?.items
    if (!rootItems || rootItems.length === 0) {
      return { flatRows: rows, allLoadedNodes: loaded }
    }

    const visited = new Set<string>()
    const walk = (items: SpaceNode[], depth: number) => {
      const sorted = sortTreeNodes(items, collator)
      for (const node of sorted) {
        if (visited.has(node.nodeId)) continue
        visited.add(node.nodeId)
        loaded.push(node)

        const showExpandToggle = node.kind === 'folder' || Boolean(node.hasChildren)
        const expanded = showExpandToggle && Boolean(expandedNodeIds[node.nodeId])
        rows.push({
          type: 'node',
          key: node.nodeId,
          node,
          depth,
          showExpandToggle,
          expanded,
          canHostChildren: canNodeHostChildren(node),
        })

        if (expanded) {
          const childState = childrenMap.get(node.nodeId)
          if (!childState || childState.isLoading) {
            rows.push({
              type: 'loading',
              key: `loading:${node.nodeId}`,
              parentId: node.nodeId,
              depth: depth + 1,
            })
          } else if (childState.items.length > 0) {
            walk(childState.items, depth + 1)
          }
        }
      }
    }

    walk(rootItems, 0)
    return { flatRows: rows, allLoadedNodes: loaded }
  }, [rootQuery.data?.items, collator, expandedNodeIds, childrenMap])

  // Feed all loaded tree nodes into the 5-locale local search index
  useEffect(() => {
    if (!spaceId || allLoadedNodes.length === 0) return
    localSearchIndex.upsertNodes(spaceId, currentSpaceName, allLoadedNodes)
  }, [spaceId, currentSpaceName, allLoadedNodes])

  // Bind virtualizer to nearest Radix ScrollArea viewport (with scrollMargin) or self
  useLayoutEffect(() => {
    const el = listContainerRef.current
    if (!el) return
    const viewport = el.closest<HTMLElement>('[data-radix-scroll-area-viewport]')
    if (viewport) {
      setScrollElement(viewport)
      const updateMargin = () => {
        const vpRect = viewport.getBoundingClientRect()
        const elRect = el.getBoundingClientRect()
        setScrollMargin(Math.max(0, elRect.top - vpRect.top + viewport.scrollTop))
      }
      updateMargin()
      const ro = new ResizeObserver(updateMargin)
      ro.observe(viewport)
      return () => ro.disconnect()
    }
    setScrollElement(el)
    setScrollMargin(0)
  }, [spaceId, rootQuery.isLoading])

  const rowVirtualizer = useVirtualizer({
    count: flatRows.length,
    getScrollElement: () => scrollElement,
    estimateSize: () => 28,
    overscan: 12,
    scrollMargin,
  })

  const handleQuickCreateDoc = useCallback(
    async (parentId?: string) => {
      if (!spaceId) return
      if (!zeroModalCreation) {
        setModal({ kind: 'create-doc', parentId })
        return
      }
      if (creatingInstantDoc) return
      setCreatingInstantDoc(true)
      try {
        const created = await createSuiteNodeInstant({
          spaceId,
          parentId,
          suiteKind: 'doc',
          locale: i18n.language,
        })
        if (parentId) {
          const ui = useWorkspaceUiStore.getState()
          if (!ui.expandedNodeIds[parentId]) {
            ui.toggleNodeExpanded(parentId)
          }
        }
        await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
        router.push(
          `/s/${encodeURIComponent(created.spaceId)}/${encodeURIComponent(created.nodeId)}?focusTitle=1`,
        )
        onNavigate?.()
      } catch (err) {
        toast.error(mapApiError(err).message)
      } finally {
        setCreatingInstantDoc(false)
      }
    },
    [creatingInstantDoc, i18n.language, onNavigate, queryClient, router, spaceId, zeroModalCreation],
  )

  const handleRowClick = useCallback(
    (e: MouseEvent<HTMLButtonElement>, node: SpaceNode) => {
      if (!spaceId) return
      const displayTitle = stripSuiteExtension(node.name)
      const nodeHref = `/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(node.nodeId)}`

      // Shift+Click -> Universal Side Peek when enabled
      if (
        e.shiftKey &&
        !e.altKey &&
        !e.ctrlKey &&
        !e.metaKey &&
        e.button === 0 &&
        isSidePeekEnabled(siteConfig)
      ) {
        e.preventDefault()
        e.stopPropagation()
        openInSidePeekIfEnabled({
          spaceId,
          nodeId: node.nodeId,
          title: displayTitle,
          siteConfig,
        })
        return
      }

      // Alt+Click -> Right Split View
      if (
        handleAltClickLink(e, nodeHref, {
          title: displayTitle,
          spaceId,
          nodeId: node.nodeId,
          nodeName: node.name,
          nodeKind: node.kind,
          mimeType: node.mimeType,
        })
      ) {
        return
      }

      router.push(nodeHref)
      onNavigate?.()
    },
    [onNavigate, router, siteConfig, spaceId],
  )

  const handleTogglePin = useCallback(
    async (node: SpaceNode) => {
      if (!spaceId) return
      try {
        await nodesAPI.pinNode(spaceId, node.nodeId, !node.pinned)
        await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      } catch (err) {
        toast.error(mapApiError(err).message)
      }
    },
    [queryClient, spaceId],
  )

  const handleCopy = useCallback(
    async (node: SpaceNode) => {
      if (!spaceId) return
      try {
        await nodesAPI.copyNode(spaceId, node.nodeId, {
          targetParentId: node.parentId || undefined,
        })
        await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
        toast.success(t('common.copied'))
      } catch (err) {
        toast.error(mapApiError(err).message)
      }
    },
    [queryClient, spaceId, t],
  )

  const handleDelete = useCallback(
    async (node: SpaceNode) => {
      if (!spaceId) return
      try {
        await nodesAPI.deleteNodeToTrash(spaceId, node.nodeId)
        localSearchIndex.removeNode(spaceId, node.nodeId)
        await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
        toast.success(t('tree.moveToTrash'))
      } catch (err) {
        toast.error(mapApiError(err).message)
      }
    },
    [queryClient, spaceId, t],
  )

  if (!spaceId) {
    return (
      <div className="w-full min-w-0 overflow-x-hidden px-3 py-6 text-center text-xs text-muted-foreground">
        {t('nav.noSpaces')}
      </div>
    )
  }

  const virtualItems = rowVirtualizer.getVirtualItems()
  const menuNode = menuState?.node ?? null
  const menuNodeIsFolder = menuNode?.kind === 'folder'
  const menuNodeCanHostChildren = menuNode ? canNodeHostChildren(menuNode) : false

  return (
    <div
      className="w-full min-w-0 max-w-full space-y-1 overflow-hidden"
      data-testid="sidebar-tree-panel"
    >
      <div className="flex min-w-0 max-w-full items-center justify-between gap-1 overflow-hidden px-2 py-1">
        <span className="min-w-0 truncate text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
          {t('shell.quickLinks.treeTitle')}
        </span>
        <div className="flex shrink-0 items-center gap-0.5">
          <button
            type="button"
            onClick={() => setModal({ kind: 'create-folder' })}
            title={t('tree.newFolder')}
            className="rounded p-1 text-muted-foreground hover:bg-sidebar-accent hover:text-foreground cursor-pointer"
          >
            <FolderPlus className="size-3.5" />
          </button>
          <button
            type="button"
            disabled={creatingInstantDoc}
            onClick={() => void handleQuickCreateDoc()}
            title={t('tree.newDoc')}
            data-testid="tree-header-new-doc-btn"
            className="rounded p-1 text-muted-foreground hover:bg-sidebar-accent hover:text-foreground disabled:opacity-50 cursor-pointer"
          >
            {creatingInstantDoc ? (
              <Loader2 className="size-3.5 animate-spin" />
            ) : (
              <FilePlus2 className="size-3.5" />
            )}
          </button>
          <button
            type="button"
            onClick={() => void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })}
            title={t('common.refresh')}
            className="rounded p-1 text-muted-foreground hover:bg-sidebar-accent hover:text-foreground cursor-pointer"
          >
            <RefreshCw className={cn('size-3.5', rootQuery.isFetching && 'animate-spin')} />
          </button>
        </div>
      </div>

      {rootQuery.isLoading ? (
        <div className="space-y-1.5 px-2">
          <Skeleton className="h-7 w-full" />
          <Skeleton className="h-7 w-5/6" />
          <Skeleton className="h-7 w-4/5" />
        </div>
      ) : flatRows.length === 0 ? (
        <p className="px-3 py-4 text-center text-xs text-muted-foreground">
          {t('tree.emptyFolder')}
        </p>
      ) : (
        <div
          ref={listContainerRef}
          className="relative w-full min-w-0 max-w-full overflow-hidden"
          style={{ height: `${rowVirtualizer.getTotalSize()}px` }}
        >
          {virtualItems.map((virtualRow) => {
            const row = flatRows[virtualRow.index]
            if (!row) return null
            const translateY = virtualRow.start - rowVirtualizer.options.scrollMargin

            if (row.type === 'loading') {
              return (
                <div
                  key={row.key}
                  style={{
                    position: 'absolute',
                    top: 0,
                    left: 0,
                    width: '100%',
                    height: `${virtualRow.size}px`,
                    transform: `translateY(${translateY}px)`,
                    paddingLeft: `${Math.min(row.depth, 8) * 12 + 24}px`,
                  }}
                  className="flex items-center"
                >
                  <Loader2 className="size-3.5 animate-spin text-muted-foreground" />
                </div>
              )
            }

            const { node, depth, showExpandToggle, expanded, canHostChildren } = row
            const isActive = activeNodeId === node.nodeId
            const isLocked = lockedNodeIds.has(node.nodeId) || Boolean(node.lockedBy)
            const displayTitle = stripSuiteExtension(node.name)
            const indentPx = Math.min(depth, 8) * 12 + 6
            const preloadHandlers = getNodePreloadHandlers(spaceId, node)

            return (
              <div
                key={row.key}
                style={{
                  position: 'absolute',
                  top: 0,
                  left: 0,
                  width: '100%',
                  height: `${virtualRow.size}px`,
                  transform: `translateY(${translateY}px)`,
                  paddingLeft: `${indentPx}px`,
                }}
                onContextMenu={(e) => {
                  e.preventDefault()
                  e.stopPropagation()
                  setMenuState({ node, x: e.clientX, y: e.clientY })
                }}
                className={cn(
                  'group flex w-full min-w-0 max-w-full items-center gap-1 overflow-hidden rounded-lg pr-1.5 text-sm transition-colors',
                  isActive
                    ? 'bg-primary/10 font-medium text-primary'
                    : 'text-sidebar-foreground hover:bg-sidebar-accent',
                )}
              >
                {showExpandToggle ? (
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation()
                      toggleNodeExpanded(node.nodeId)
                    }}
                    className="flex size-5 shrink-0 items-center justify-center rounded hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
                    aria-label={t('tree.toggleFolder', 'Toggle')}
                  >
                    {expanded ? (
                      <ChevronDown className="size-3.5 text-muted-foreground" />
                    ) : (
                      <ChevronRight className="size-3.5 text-muted-foreground" />
                    )}
                  </button>
                ) : (
                  <span className="size-5 shrink-0" />
                )}

                <button
                  type="button"
                  title={displayTitle}
                  onClick={(e) => handleRowClick(e, node)}
                  {...preloadHandlers}
                  className="flex min-w-0 max-w-full flex-1 items-center gap-1.5 overflow-hidden text-left cursor-pointer"
                >
                  <FileSuiteIcon
                    name={node.name}
                    kind={node.kind}
                    mimeType={node.mimeType}
                    expanded={expanded}
                    className="shrink-0"
                  />
                  <span className="block min-w-0 flex-1 truncate">{displayTitle}</span>
                </button>

                {node.pinned && (
                  <Pin className="size-3 shrink-0 text-amber-500 transition-opacity group-hover:opacity-0" />
                )}
                {isLocked && (
                  <Lock className="size-3 shrink-0 text-amber-600 transition-opacity group-hover:opacity-0" />
                )}

                <div className="pointer-events-none absolute right-1 top-1/2 flex shrink-0 -translate-y-1/2 items-center gap-0.5 rounded-md bg-sidebar/92 pl-1.5 backdrop-blur-sm opacity-0 transition-opacity group-hover:pointer-events-auto group-hover:opacity-100 focus-within:pointer-events-auto focus-within:opacity-100">
                  {canHostChildren && (
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation()
                        void handleQuickCreateDoc(node.nodeId)
                      }}
                      title={t('tree.newDoc')}
                      className="shrink-0 rounded p-0.5 text-muted-foreground hover:bg-black/5 hover:text-foreground dark:hover:bg-white/10 cursor-pointer"
                    >
                      <Plus className="size-3.5" />
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation()
                      const rect = e.currentTarget.getBoundingClientRect()
                      setMenuState({ node, x: rect.right, y: rect.bottom })
                    }}
                    className="shrink-0 rounded p-0.5 text-muted-foreground hover:bg-black/5 hover:text-foreground dark:hover:bg-white/10 cursor-pointer"
                    aria-label={t('common.actions')}
                  >
                    <MoreHorizontal className="size-3.5" />
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      )}

      {/* Single shared delegated Radix menu for all tree rows (context + actions button) */}
      <DropdownMenu
        open={menuState !== null}
        onOpenChange={(open) => {
          if (!open) setMenuState(null)
        }}
      >
        <DropdownMenuTrigger asChild>
          <span
            aria-hidden="true"
            style={{
              position: 'fixed',
              left: menuState?.x ?? 0,
              top: menuState?.y ?? 0,
              width: 1,
              height: 1,
              pointerEvents: 'none',
            }}
          />
        </DropdownMenuTrigger>
        {menuNode && (
          <DropdownMenuContent align="start" sideOffset={4} className="w-44">
            {menuNodeCanHostChildren && (
              <>
                <DropdownMenuItem
                  onClick={() => {
                    const targetId = menuNode.nodeId
                    setMenuState(null)
                    void handleQuickCreateDoc(targetId)
                  }}
                >
                  <FilePlus2 className="size-3.5" />
                  <span>{t('tree.newDoc')}</span>
                </DropdownMenuItem>
                {menuNodeIsFolder && (
                  <DropdownMenuItem
                    onClick={() => {
                      const targetId = menuNode.nodeId
                      setMenuState(null)
                      setModal({ kind: 'create-folder', parentId: targetId })
                    }}
                  >
                    <FolderPlus className="size-3.5" />
                    <span>{t('tree.newFolder')}</span>
                  </DropdownMenuItem>
                )}
                <DropdownMenuSeparator />
              </>
            )}
            <DropdownMenuItem
              onClick={() => {
                const target = menuNode
                setMenuState(null)
                void handleTogglePin(target)
              }}
            >
              <Pin className="size-3.5" />
              <span>{menuNode.pinned ? t('feishu.unpin', 'Unpin') : t('feishu.pin', 'Pin')}</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={() => {
                const target = menuNode
                setMenuState(null)
                setModal({ kind: 'rename', node: target })
              }}
            >
              <Pencil className="size-3.5" />
              <span>{t('tree.renameNode')}</span>
            </DropdownMenuItem>
            {!menuNodeIsFolder && (
              <DropdownMenuItem
                onClick={() => {
                  const target = menuNode
                  setMenuState(null)
                  void handleCopy(target)
                }}
              >
                <Copy className="size-3.5" />
                <span>{t('common.copy')}</span>
              </DropdownMenuItem>
            )}
            <DropdownMenuItem
              onClick={() => {
                const target = menuNode
                setMenuState(null)
                setShareNode(target)
              }}
            >
              <Share2 className="size-3.5" />
              <span>{t('tree.share')}</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={() => {
                const target = menuNode
                setMenuState(null)
                setAclNode(target)
              }}
            >
              <Shield className="size-3.5" />
              <span>{t('tree.permissions')}</span>
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => {
                const target = menuNode
                setMenuState(null)
                void handleDelete(target)
              }}
              className="text-destructive focus:text-destructive"
            >
              <Trash2 className="size-3.5" />
              <span>{t('tree.moveToTrash')}</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        )}
      </DropdownMenu>

      <TreeActionModal
        spaceId={spaceId}
        modal={modal}
        onClose={() => setModal(null)}
        onNavigate={onNavigate}
      />

      {shareNode && (
        <ShareModal
          spaceId={spaceId}
          node={shareNode}
          open={Boolean(shareNode)}
          onOpenChange={(open) => !open && setShareNode(null)}
        />
      )}

      {aclNode && (
        <AclPermissionsDrawer
          spaceId={spaceId}
          nodeId={aclNode.nodeId}
          targetName={aclNode.name}
          open={Boolean(aclNode)}
          onOpenChange={(open) => !open && setAclNode(null)}
        />
      )}
    </div>
  )
}
