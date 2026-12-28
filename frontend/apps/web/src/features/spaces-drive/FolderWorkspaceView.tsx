'use client'

import './i18n'
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type DragEvent,
  type FormEvent,
  type MouseEvent as ReactMouseEvent,
} from 'react'
import { Link, useAppRouter as useRouter } from '@/lib/navigation'
import {
  DndContext,
  DragOverlay,
  PointerSensor,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from '@dnd-kit/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  BookOpen,
  ChevronDown,
  ChevronRight,
  Copy,
  FileArchive,
  FilePlus2,
  FileSpreadsheet,
  FileText,
  Folder,
  FolderPlus,
  FolderUp,
  GitFork,
  GripVertical,
  Import,
  LayoutGrid,
  Link2,
  List,
  ListChecks,
  Loader2,
  Lock,
  MoreHorizontal,
  Move,
  Pencil,
  PenTool,
  Pin,
  Plus,
  Search,
  Send,
  Share2,
  Shield,
  Sparkles,
  Table2,
  Tag,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  mapApiError,
  nodesAPI,
  resolveApiUrl,
  spacesAPI,
  type BreadcrumbItem,
  type Space,
  type SpaceNode,
} from '@/lib/api'
import {
  useIntentPreload,
  type NodePreloadHandlers,
} from '@/lib/navigation/useIntentPreload'
import { nodeQueries, spaceQueries } from '@/lib/queries/workspaceQueries'
import { localSearchIndex } from '@/lib/search/localSearchIndex'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import {
  cn,
  formatBytes,
  formatRelativeTime,
  validateWindowsFilename,
} from '@/lib/utils'
import { ShareModal } from '@/features/collaboration'
import { isAudioFile, isImageFile, isVideoFile } from '@/features/preview/fileCapabilities'
import {
  MediaLightboxOverlay,
  type MediaLightboxNodeItem,
} from '@/features/preview/MediaLightboxOverlay'
import { useWorkspaceTabsStore } from '@/features/shell-power/tabsStore'
import { FileSuiteIcon, stripSuiteExtension } from '@/components/shell/FileSuiteIcon'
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
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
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
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import {
  batchCopyNodes,
  batchDeleteNodes,
  batchMoveNodes,
  batchUpdateTags,
  createShortcut,
  createZipArchiveSession,
  getNodeThumbnailUrl,
  listSpaceTags,
  transferNodeToSpace,
} from './api'
import {
  getNodeVersionNo,
  hasCapability,
  isNodePinned,
  isThumbnailCandidate,
  type SpaceNodeExtended,
} from './types'
import {
  buildUploadIgnoreMatcher,
  detectSecretRisk,
  normalizeUploadIgnoreConfig,
} from './upload/ignoreRules'
import { extractClipboardFiles, hasExternalFiles } from './upload/fileDropPaste'
import {
  extractDroppedEntriesWithPrune,
  extractInputEntries,
  extractLocalIgnoreFiles,
  useUploadQueueStore,
  type DroppedFileEntry,
  type PrunedDirectoryEntry,
} from './upload/uploadManager'
import {
  UploadPreflightDialog,
  type UploadPreflightPayload,
} from './upload/UploadPreflightDialog'
import { BatchTagsDialog, type BatchTagsSubmission } from './components/BatchTagsDialog'
import { FolderPickerDialog } from './components/FolderPickerDialog'
import { ImportWizardDialog } from './components/ImportWizardDialog'
import { ManageTemplatesDialog } from './components/ManageTemplatesDialog'
import { NewFromTemplateModal } from './components/NewFromTemplateModal'
import { RetentionBadges, useSpaceRetentionStatus } from './components/RetentionBadges'

export interface FolderWorkspaceViewProps {
  spaceId: string
  folderId?: string
  space?: Space
  isPersonalDrive?: boolean
  onOpenShare?: (node: SpaceNode) => void
  onOpenAcl?: (node?: SpaceNode) => void
}

type FolderSortField = 'name' | 'sizeBytes' | 'versionNo' | 'updatedAt'
type FolderSortDir = 'asc' | 'desc'
type CreateSuiteKind = 'folder' | 'doc' | 'sheet' | 'bitable' | 'form' | 'whiteboard' | 'mindnote'

const BATCH_DELETE_CHUNK_SIZE = 200
const VIEW_MODE_STORAGE_KEY = 'kanri-folder-view-mode'

function isLightboxMediaNode(item: SpaceNodeExtended): boolean {
  if (item.kind !== 'file' || item.traverseOnly) return false
  return (
    isImageFile(item.name, item.mimeType) ||
    isVideoFile(item.name, item.mimeType) ||
    isAudioFile(item.name, item.mimeType)
  )
}

const SUITE_SPECS: Record<
  Exclude<CreateSuiteKind, 'folder'>,
  { ext: string; mimeType: string; buildContent: (baseName: string) => string }
> = {
  doc: {
    ext: '.md',
    mimeType: 'text/markdown',
    buildContent: (base) => `# ${base}\n\n`,
  },
  sheet: {
    ext: '.ksheet',
    mimeType: 'application/vnd.kanri.sheet+json',
    buildContent: () =>
      JSON.stringify(
        { version: 1, sheets: [{ id: 'sheet-1', name: 'Sheet 1', cellData: {} }] },
        null,
        2,
      ),
  },
  bitable: {
    ext: '.kbase',
    mimeType: 'application/vnd.kanri.bitable+json',
    buildContent: (base) => JSON.stringify({ version: 1, name: base, tables: [] }, null, 2),
  },
  form: {
    ext: '.kform',
    mimeType: 'application/vnd.kanri.form+json',
    buildContent: (base) => JSON.stringify({ version: 1, title: base, fields: [] }, null, 2),
  },
  whiteboard: {
    ext: '.kboard',
    mimeType: 'application/vnd.kanri.whiteboard+json',
    buildContent: () =>
      JSON.stringify({ type: 'excalidraw', version: 2, elements: [], appState: {} }, null, 2),
  },
  mindnote: {
    ext: '.kmind',
    mimeType: 'application/vnd.kanri.mindnote+json',
    buildContent: (base) =>
      JSON.stringify({ version: 1, root: { id: 'root', text: base, children: [] } }, null, 2),
  },
}

function GridCardThumbnail({ spaceId, item }: { spaceId: string; item: SpaceNodeExtended }) {
  const [failed, setFailed] = useState(false)
  const canThumb = isThumbnailCandidate(item) && !failed

  if (!canThumb) {
    return (
      <div className="flex h-28 w-full items-center justify-center rounded-lg border border-border/50 bg-muted/25">
        <FileSuiteIcon
          name={item.name}
          kind={item.kind}
          mimeType={item.mimeType}
          className="size-9"
        />
      </div>
    )
  }

  return (
    <div className="relative h-28 w-full overflow-hidden rounded-lg border border-border/60 bg-muted/30">
      <img
        src={getNodeThumbnailUrl(spaceId, item.nodeId)}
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

function DroppableBreadcrumbItem({
  id,
  href,
  label,
  canDrop,
  isCurrent,
}: {
  id: string
  href: string
  label: string
  canDrop: boolean
  isCurrent?: boolean
}) {
  const { isOver, setNodeRef } = useDroppable({
    id,
    disabled: !canDrop,
  })
  return (
    <span
      ref={setNodeRef}
      className={cn(
        'inline-flex items-center rounded-md px-1.5 py-0.5 transition-colors',
        isOver && canDrop && 'bg-primary/15 text-primary ring-1 ring-primary',
      )}
    >
      {isCurrent ? (
        <span className="max-w-[180px] truncate font-medium text-foreground">{label}</span>
      ) : (
        <Link
          href={href}
          className="max-w-[180px] truncate text-muted-foreground transition-colors hover:text-foreground"
        >
          {label}
        </Link>
      )}
    </span>
  )
}

function DraggableDroppableListRow({
  item,
  spaceId,
  selected,
  canDrag,
  canDropHere,
  isLocked,
  onToggleSelect,
  onSelectTag,
  onItemLinkClick,
  actionsSlot,
  preloadHandlers,
  lang,
}: {
  item: SpaceNodeExtended
  spaceId: string
  selected: boolean
  canDrag: boolean
  canDropHere: boolean
  isLocked: boolean
  onToggleSelect: () => void
  onSelectTag: (tag: string) => void
  onItemLinkClick?: (e: ReactMouseEvent<HTMLAnchorElement>) => void
  actionsSlot: React.ReactNode
  preloadHandlers: NodePreloadHandlers
  lang: string
}) {
  const { t } = useTranslation('kanri')
  const { attributes, listeners, setNodeRef: setDragRef, isDragging } = useDraggable({
    id: `drag-node:${item.nodeId}`,
    data: { node: item },
    disabled: !canDrag,
  })
  const { isOver, setNodeRef: setDropRef } = useDroppable({
    id: `drop-folder:${item.nodeId}`,
    data: { folder: item },
    disabled: !canDropHere,
  })

  const setRefs = useCallback(
    (el: HTMLDivElement | null) => {
      setDragRef(el)
      setDropRef(el)
    },
    [setDragRef, setDropRef],
  )

  return (
    <div
      ref={setRefs}
      data-testid={`folder-row-${item.nodeId}`}
      className={cn(
        'group relative flex items-center gap-2.5 px-3 py-2.5 text-sm transition-colors',
        selected ? 'bg-primary/[0.06]' : 'hover:bg-muted/40',
        isDragging && 'opacity-40',
        isOver && canDropHere && 'bg-primary/10 ring-1 ring-inset ring-primary',
      )}
    >
      <div className="relative z-10 flex items-center gap-1.5">
        {!item.traverseOnly ? (
          <Checkbox
            checked={selected}
            onCheckedChange={onToggleSelect}
            aria-label={item.name}
            data-testid={`select-node-${item.nodeId}`}
          />
        ) : (
          <span className="size-4" />
        )}
        {canDrag ? (
          <button
            type="button"
            {...attributes}
            {...listeners}
            aria-label={t('tree.moveNode')}
            className="hidden cursor-grab text-muted-foreground/40 hover:text-muted-foreground active:cursor-grabbing sm:inline-flex"
          >
            <GripVertical className="size-3.5" />
          </button>
        ) : (
          <span className="hidden w-3.5 sm:inline-block" />
        )}
      </div>

      <FileSuiteIcon name={item.name} kind={item.kind} mimeType={item.mimeType} />

      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5">
          <Link
            href={`/s/${spaceId}/${item.nodeId}`}
            onClick={onItemLinkClick}
            {...preloadHandlers}
            className="min-w-0 font-medium text-foreground after:absolute after:inset-0 after:z-0 group-hover:text-primary group-has-[button:hover,[role=checkbox]:hover]:text-foreground"
          >
            <span className="block truncate">{stripSuiteExtension(item.name)}</span>
          </Link>
          {isNodePinned(item) && <Pin className="size-3 shrink-0 text-amber-500" />}
          {isLocked && <Lock className="size-3 shrink-0 text-amber-600" />}
          {item.traverseOnly && (
            <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
              {t('tree.traverseOnlyBadge')}
            </Badge>
          )}
        </div>
        {item.tags && item.tags.length > 0 && (
          <div className="relative z-10 mt-0.5 flex flex-wrap gap-1">
            {item.tags.slice(0, 5).map((tg) => (
              <button
                key={tg}
                type="button"
                onClick={(e) => {
                  e.stopPropagation()
                  onSelectTag(tg)
                }}
                className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground transition-colors hover:bg-primary/15 hover:text-primary cursor-pointer"
              >
                #{tg}
              </button>
            ))}
          </div>
        )}
      </div>

      <span className="hidden w-24 shrink-0 text-right tabular-nums text-xs text-muted-foreground sm:inline">
        {item.kind === 'file' ? formatBytes(item.sizeBytes) : '—'}
      </span>
      <span className="hidden w-16 shrink-0 text-right tabular-nums text-xs text-muted-foreground md:inline">
        {item.kind === 'file' ? `v${getNodeVersionNo(item)}` : '—'}
      </span>
      <span className="hidden w-28 shrink-0 text-right text-xs text-muted-foreground lg:inline">
        {formatRelativeTime(item.updatedAt, lang)}
      </span>

      <div className="relative z-10 flex w-8 shrink-0 justify-end">{actionsSlot}</div>
    </div>
  )
}

function DraggableDroppableGridCard({
  item,
  spaceId,
  selected,
  canDrag,
  canDropHere,
  isLocked,
  onToggleSelect,
  onSelectTag,
  onItemLinkClick,
  actionsSlot,
  preloadHandlers,
  lang,
}: {
  item: SpaceNodeExtended
  spaceId: string
  selected: boolean
  canDrag: boolean
  canDropHere: boolean
  isLocked: boolean
  onToggleSelect: () => void
  onSelectTag: (tag: string) => void
  onItemLinkClick?: (e: ReactMouseEvent<HTMLAnchorElement>) => void
  actionsSlot: React.ReactNode
  preloadHandlers: NodePreloadHandlers
  lang: string
}) {
  const { t } = useTranslation('kanri')
  const { attributes, listeners, setNodeRef: setDragRef, isDragging } = useDraggable({
    id: `drag-node:${item.nodeId}`,
    data: { node: item },
    disabled: !canDrag,
  })
  const { isOver, setNodeRef: setDropRef } = useDroppable({
    id: `drop-folder:${item.nodeId}`,
    data: { folder: item },
    disabled: !canDropHere,
  })

  const setRefs = useCallback(
    (el: HTMLElement | null) => {
      setDragRef(el)
      setDropRef(el)
    },
    [setDragRef, setDropRef],
  )

  return (
    <article
      ref={setRefs}
      data-testid={`folder-card-${item.nodeId}`}
      className={cn(
        'group relative flex flex-col gap-2 rounded-xl border bg-card p-3 transition-all hover:border-primary/40 hover:shadow-xs',
        selected && 'border-primary/60 bg-primary/[0.04]',
        isDragging && 'opacity-40',
        isOver && canDropHere && 'border-primary bg-primary/10 ring-2 ring-primary/40',
      )}
    >
      <div className="relative">
        <GridCardThumbnail spaceId={spaceId} item={item} />
        {!item.traverseOnly && (
          <div className="absolute left-2 top-2 z-10 flex items-center gap-1 rounded-md bg-background/90 p-1 shadow-xs backdrop-blur-xs">
            <Checkbox
              checked={selected}
              onCheckedChange={onToggleSelect}
              aria-label={item.name}
            />
            {canDrag && (
              <button
                type="button"
                {...attributes}
                {...listeners}
                className="cursor-grab text-muted-foreground hover:text-foreground active:cursor-grabbing"
                aria-label={t('spacesDrive.dragToMove')}
              >
                <GripVertical className="size-3.5" />
              </button>
            )}
          </div>
        )}
        <div className="absolute right-1.5 top-1.5 z-10 rounded-md bg-background/90 shadow-xs backdrop-blur-xs">
          {actionsSlot}
        </div>
      </div>

      <div className="min-w-0 space-y-1">
        <div className="flex items-center gap-1.5">
          <FileSuiteIcon
            name={item.name}
            kind={item.kind}
            mimeType={item.mimeType}
            className="size-3.5 shrink-0"
          />
          <Link
            href={`/s/${spaceId}/${item.nodeId}`}
            onClick={onItemLinkClick}
            {...preloadHandlers}
            className="min-w-0 text-sm font-medium text-foreground after:absolute after:inset-0 after:z-0 group-hover:text-primary group-has-[button:hover,[role=checkbox]:hover]:text-foreground"
          >
            <span className="block truncate">{stripSuiteExtension(item.name)}</span>
          </Link>
          {isNodePinned(item) && <Pin className="size-3 shrink-0 text-amber-500" />}
          {isLocked && <Lock className="size-3 shrink-0 text-amber-600" />}
        </div>
        <div className="flex items-center justify-between text-[11px] tabular-nums text-muted-foreground">
          <span>
            {item.kind === 'file'
              ? `${formatBytes(item.sizeBytes)} · v${getNodeVersionNo(item)}`
              : formatRelativeTime(item.updatedAt, lang)}
          </span>
          {item.kind === 'file' && (
            <span className="truncate">{formatRelativeTime(item.updatedAt, lang)}</span>
          )}
        </div>
        {item.tags && item.tags.length > 0 && (
          <div className="relative z-10 flex flex-wrap gap-1 pt-0.5">
            {item.tags.slice(0, 3).map((tg) => (
              <button
                key={tg}
                type="button"
                onClick={(e) => {
                  e.stopPropagation()
                  onSelectTag(tg)
                }}
                className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground hover:bg-primary/15 hover:text-primary cursor-pointer"
              >
                #{tg}
              </button>
            ))}
          </div>
        )}
      </div>
    </article>
  )
}

export function FolderWorkspaceView({
  spaceId,
  folderId,
  space: spaceProp,
  isPersonalDrive = false,
  onOpenShare,
  onOpenAcl,
}: FolderWorkspaceViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { siteConfig, settings } = useBootstrap()
  const { getNodePreloadHandlers } = useIntentPreload()
  const spacesCache = useWorkspaceUiStore((s) => s.spacesCache)

  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const folderInputRef = useRef<HTMLInputElement | null>(null)
  const dragDepthRef = useRef(0)

  const enqueueFiles = useUploadQueueStore((s) => s.enqueueFiles)
  const uploadPanelOpen = useUploadQueueStore((s) => s.open && s.tasks.length > 0)

  const spaceQuery = useQuery({
    queryKey: ['space', spaceId],
    queryFn: ({ signal }) => spacesAPI.getSpace(spaceId, signal),
    enabled: Boolean(spaceId) && !spaceProp,
  })
  const space = spaceProp ?? spaceQuery.data ?? null

  const folderQuery = useQuery({
    ...nodeQueries.detail(spaceId, folderId || '', queryClient),
    enabled: Boolean(spaceId && folderId),
  })
  const folder = (folderQuery.data as SpaceNodeExtended | undefined) ?? null

  const breadcrumbsQuery = useQuery({
    queryKey: ['node', spaceId, folderId, 'breadcrumbs'],
    queryFn: ({ signal }) => nodesAPI.getNodeBreadcrumbs(spaceId, folderId!, signal),
    enabled: Boolean(spaceId && folderId),
  })
  const breadcrumbs: BreadcrumbItem[] = breadcrumbsQuery.data ?? []

  const [page, setPage] = useState(1)
  const [accumulatedItems, setAccumulatedItems] = useState<SpaceNodeExtended[]>([])

  const treeQuery = useQuery({
    ...spaceQueries.tree(spaceId, folderId || 'root', page),
    enabled: Boolean(spaceId),
  })

  useEffect(() => {
    setPage(1)
    setAccumulatedItems([])
  }, [spaceId, folderId])

  useEffect(() => {
    if (!treeQuery.data) return
    const next = treeQuery.data.items as SpaceNodeExtended[]
    if (page === 1) {
      setAccumulatedItems(next)
    } else {
      setAccumulatedItems((prev) => {
        const seen = new Set(prev.map((n) => n.nodeId))
        return [...prev, ...next.filter((n) => !seen.has(n.nodeId))]
      })
    }
  }, [treeQuery.data, page])

  const children = page === 1 ? ((treeQuery.data?.items as SpaceNodeExtended[]) ?? []) : accumulatedItems
  const hasMore = Boolean(treeQuery.data?.page?.hasMore)

  useEffect(() => {
    if (!spaceId || children.length === 0) return
    localSearchIndex.upsertNodes(spaceId, space?.name ?? '', children)
  }, [spaceId, space?.name, children])

  const locksQuery = useQuery({
    ...spaceQueries.locks(spaceId),
    enabled: Boolean(spaceId && siteConfig.features.locksEnabled),
  })
  const lockedIds = useMemo(
    () => new Set((locksQuery.data ?? []).map((l) => l.nodeId)),
    [locksQuery.data],
  )

  const spaceTagsQuery = useQuery({
    queryKey: ['space', spaceId, 'tags'],
    queryFn: ({ signal }) => listSpaceTags(spaceId, { limit: 30, signal }),
    enabled: Boolean(spaceId),
    staleTime: 60_000,
  })

  const retention = useSpaceRetentionStatus(spaceId)

  // View mode, sorting, filtering, tag chips
  const [viewMode, setViewMode] = useState<'list' | 'grid'>('list')
  useEffect(() => {
    try {
      const saved = window.localStorage.getItem(VIEW_MODE_STORAGE_KEY)
      if (saved === 'list' || saved === 'grid') setViewMode(saved)
    } catch {
      // ignore
    }
  }, [])

  const switchViewMode = (mode: 'list' | 'grid') => {
    setViewMode(mode)
    try {
      window.localStorage.setItem(VIEW_MODE_STORAGE_KEY, mode)
    } catch {
      // ignore
    }
  }

  const [sortBy, setSortBy] = useState<FolderSortField>('name')
  const [sortDir, setSortDir] = useState<FolderSortDir>('asc')
  const [quickFilter, setQuickFilter] = useState('')
  const [activeTagFilter, setActiveTagFilter] = useState<string | null>(null)
  const [externalDragActive, setExternalDragActive] = useState(false)
  const [activeDragNode, setActiveDragNode] = useState<SpaceNodeExtended | null>(null)

  // Modals & batch states
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set())
  const [createKind, setCreateKind] = useState<CreateSuiteKind | null>(null)
  const [createName, setCreateName] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const [renameTarget, setRenameTarget] = useState<SpaceNodeExtended | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [moveTarget, setMoveTarget] = useState<SpaceNodeExtended | null>(null)
  const [copyTarget, setCopyTarget] = useState<SpaceNodeExtended | null>(null)
  const [shortcutTarget, setShortcutTarget] = useState<SpaceNodeExtended | null>(null)
  const [transferTarget, setTransferTarget] = useState<SpaceNodeExtended | null>(null)
  const [transferSpaceId, setTransferSpaceId] = useState('')
  const [shareTarget, setShareTarget] = useState<SpaceNodeExtended | null>(null)

  const [batchMoveOpen, setBatchMoveOpen] = useState(false)
  const [batchCopyOpen, setBatchCopyOpen] = useState(false)
  const [batchTagsOpen, setBatchTagsOpen] = useState(false)
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false)
  const [batchBusy, setBatchBusy] = useState(false)

  const [templateCreateOpen, setTemplateCreateOpen] = useState(false)
  const [templateManageOpen, setTemplateManageOpen] = useState(false)
  const [importWizardOpen, setImportWizardOpen] = useState(false)
  const [preflightPayload, setPreflightPayload] = useState<UploadPreflightPayload | null>(null)
  const [preflightOpen, setPreflightOpen] = useState(false)
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null)

  useEffect(() => {
    setSelectedIds(new Set())
    setQuickFilter('')
    setActiveTagFilter(null)
    setLightboxIndex(null)
  }, [spaceId, folderId])

  const invalidateTree = useCallback(async () => {
    setPage(1)
    await queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
    await queryClient.invalidateQueries({ queryKey: ['space', spaceId, 'usage'] })
    await queryClient.invalidateQueries({ queryKey: ['space', spaceId, 'tags'] })
  }, [queryClient, spaceId])

  // README.md inline preview
  const readmeNode = useMemo(
    () =>
      children.find(
        (c) =>
          c.kind === 'file' &&
          !c.traverseOnly &&
          c.name.toLowerCase() === 'readme.md' &&
          (!c.effectiveCapabilities || hasCapability(c.effectiveCapabilities, 'preview')),
      ) ?? null,
    [children],
  )

  const readmeQuery = useQuery({
    ...nodeQueries.content(spaceId, readmeNode?.nodeId || ''),
    enabled: Boolean(spaceId && readmeNode?.nodeId),
  })

  // Capabilities
  const isTraverseOnly = Boolean(folder?.traverseOnly)
  const effectiveCaps = folder ? folder.effectiveCapabilities : space?.effectiveCapabilities
  const canCreate = !isTraverseOnly && (!effectiveCaps || hasCapability(effectiveCaps, 'create'))
  const canOverwrite = !isTraverseOnly && (!effectiveCaps || hasCapability(effectiveCaps, 'edit'))
  const canManageAcl =
    !isTraverseOnly && Boolean(space && hasCapability(space.effectiveCapabilities, 'manage_acl'))
  const importEnabled = Boolean(siteConfig.features.importEnabled)

  // Available tag chips from current items + space tags
  const tagChips = useMemo(() => {
    const counts = new Map<string, number>()
    for (const item of children) {
      for (const tg of item.tags ?? []) {
        counts.set(tg, (counts.get(tg) ?? 0) + 1)
      }
    }
    if (counts.size === 0 && spaceTagsQuery.data) {
      for (const tf of spaceTagsQuery.data.slice(0, 12)) {
        counts.set(tf.tag, tf.count)
      }
    }
    return Array.from(counts.entries())
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .slice(0, 16)
  }, [children, spaceTagsQuery.data])

  const toggleSort = (field: FolderSortField) => {
    if (sortBy === field) {
      setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'))
    } else {
      setSortBy(field)
      setSortDir(field === 'name' ? 'asc' : 'desc')
    }
  }

  const visibleChildren = useMemo(() => {
    const q = quickFilter.trim().toLowerCase()
    const tagQ = q.startsWith('#') ? q.slice(1) : q
    const filtered = children.filter((item) => {
      if (activeTagFilter && !(item.tags ?? []).includes(activeTagFilter)) {
        return false
      }
      if (!q) return true
      if (item.name.toLowerCase().includes(q)) return true
      if (item.tags?.some((tg) => tg.toLowerCase().includes(tagQ))) return true
      return false
    })

    const dir = sortDir === 'asc' ? 1 : -1
    return [...filtered].sort((a, b) => {
      if (a.kind !== b.kind) return a.kind === 'folder' ? -1 : 1
      let cmp = 0
      if (sortBy === 'name') {
        cmp = a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })
      } else if (sortBy === 'sizeBytes') {
        cmp = (a.sizeBytes ?? 0) - (b.sizeBytes ?? 0)
      } else if (sortBy === 'versionNo') {
        cmp = getNodeVersionNo(a) - getNodeVersionNo(b)
      } else if (sortBy === 'updatedAt') {
        cmp = (Date.parse(a.updatedAt ?? '') || 0) - (Date.parse(b.updatedAt ?? '') || 0)
      }
      if (cmp !== 0) return cmp * dir
      return a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })
    })
  }, [children, quickFilter, activeTagFilter, sortBy, sortDir])

  const mediaGalleryNodes = useMemo<MediaLightboxNodeItem[]>(
    () =>
      visibleChildren.filter(isLightboxMediaNode).map((item) => ({
        nodeId: item.nodeId,
        spaceId,
        name: item.name,
        mimeType: item.mimeType,
        sizeBytes: item.sizeBytes,
        canDownload:
          !item.effectiveCapabilities || hasCapability(item.effectiveCapabilities, 'download'),
      })),
    [visibleChildren, spaceId],
  )

  const handleMediaLinkClick = useCallback(
    (item: SpaceNodeExtended, e: ReactMouseEvent<HTMLAnchorElement>) => {
      if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
      if (!isLightboxMediaNode(item)) return
      const idx = mediaGalleryNodes.findIndex((m) => m.nodeId === item.nodeId)
      if (idx < 0) return
      e.preventDefault()
      setLightboxIndex(idx)
    },
    [mediaGalleryNodes],
  )

  // DnD-Kit sensors & cycle prevention
  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: { distance: 8 },
    }),
  )

  const canDropNodeIntoTarget = useCallback(
    (source: SpaceNodeExtended | null, targetFolderId: string, targetNode?: SpaceNodeExtended) => {
      if (!source) return false
      if (source.traverseOnly) return false
      if (source.effectiveCapabilities && !hasCapability(source.effectiveCapabilities, 'rename_move')) {
        return false
      }
      if (source.nodeId === targetFolderId) return false
      if ((source.parentId || '') === targetFolderId) return false
      if (targetFolderId === '') {
        return (
          !space?.effectiveCapabilities ||
          hasCapability(space.effectiveCapabilities, 'create') ||
          hasCapability(space.effectiveCapabilities, 'rename_move')
        )
      }
      if (targetNode) {
        if (targetNode.kind !== 'folder' || targetNode.traverseOnly) return false
        if (targetNode.ancestorIds?.includes(source.nodeId)) return false
        if (
          targetNode.effectiveCapabilities &&
          !hasCapability(targetNode.effectiveCapabilities, 'create') &&
          !hasCapability(targetNode.effectiveCapabilities, 'rename_move')
        ) {
          return false
        }
      }
      return true
    },
    [space?.effectiveCapabilities],
  )

  const handleDragStart = (event: DragStartEvent) => {
    const node = event.active.data.current?.node as SpaceNodeExtended | undefined
    setActiveDragNode(node ?? null)
  }

  const handleDragEnd = async (event: DragEndEvent) => {
    const source = (event.active.data.current?.node as SpaceNodeExtended | undefined) ?? null
    setActiveDragNode(null)
    if (!source || !event.over) return
    const overId = String(event.over.id)
    let targetParentId: string | null = null
    let targetNode: SpaceNodeExtended | undefined

    if (overId.startsWith('drop-folder:')) {
      targetParentId = overId.slice('drop-folder:'.length)
      targetNode = event.over.data.current?.folder as SpaceNodeExtended | undefined
    } else if (overId.startsWith('drop-bc:')) {
      const bcId = overId.slice('drop-bc:'.length)
      targetParentId = bcId === '__root__' ? '' : bcId
    }

    if (targetParentId === null) return
    if (!canDropNodeIntoTarget(source, targetParentId, targetNode)) return

    try {
      await nodesAPI.updateNode(spaceId, source.nodeId, {
        parentId: targetParentId,
      })
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, source.nodeId] })
      await invalidateTree()
      toast.success(t('spacesDrive.moveSuccessToast', { name: source.name }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  // Upload & .kanriignore 4-layer preflight pipeline
  const handleEnqueueUpload = useCallback(
    async (entries: DroppedFileEntry[]) => {
      if (entries.length === 0) return
      await enqueueFiles({
        spaceId,
        parentId: folderId,
        entries,
        maxFileSizeBytes: space?.maxFileSizeBytes,
        canOverwrite,
        siteConfig,
      })
    },
    [enqueueFiles, spaceId, folderId, space?.maxFileSizeBytes, canOverwrite, siteConfig],
  )

  const resolveSpaceIgnoreFileText = useCallback(async (): Promise<string | undefined> => {
    const userCfg = normalizeUploadIgnoreConfig(settings?.uploadIgnore)
    if (!userCfg.respectSpaceIgnore) return undefined
    try {
      const rootRes = await nodesAPI.listTree(spaceId, { page: 1, pageSize: 100 })
      const ignoreNode = rootRes.items.find(
        (n) =>
          n.kind === 'file' &&
          !n.traverseOnly &&
          (n.name.toLowerCase() === '.kanriignore' || n.name.toLowerCase() === '.gitignore'),
      )
      if (!ignoreNode) return undefined
      const text = await nodesAPI.readNodeTextContent(spaceId, ignoreNode.nodeId)
      return text.content
    } catch {
      return undefined
    }
  }, [settings?.uploadIgnore, spaceId])

  const handlePrepareUpload = useCallback(
    async (scan: {
      entries: DroppedFileEntry[]
      prunedDirs?: PrunedDirectoryEntry[]
      hasDirectory?: boolean
    }) => {
      const prunedDirs = scan.prunedDirs ?? []
      if (scan.entries.length === 0 && prunedDirs.length === 0) return

      const userCfg = normalizeUploadIgnoreConfig(settings?.uploadIgnore)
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
        spaceId,
        spaceSharedPatterns: space?.uploadIgnorePatterns,
        spaceSharedPresets: space?.uploadIgnorePresets,
        spaceEnforced: Boolean(space?.uploadIgnoreEnforced),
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
        (userCfg.preflightMode === 'silent' ? anySecret : hasDirectory || anyIgnored || anySecret)

      if (shouldOpenPreflight && space) {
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
      settings?.uploadIgnore,
      resolveSpaceIgnoreFileText,
      spaceId,
      space,
      t,
      handleEnqueueUpload,
    ],
  )

  // Ctrl+V clipboard paste upload + window drag clear
  useEffect(() => {
    const clearDrag = () => {
      dragDepthRef.current = 0
      setExternalDragActive(false)
    }
    const handleGlobalPaste = (e: ClipboardEvent) => {
      if (!canCreate) return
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
      void handlePrepareUpload({
        entries: files.map((file) => ({ file, relativeDir: '' })),
        hasDirectory: false,
      })
    }
    window.addEventListener('blur', clearDrag)
    window.addEventListener('dragend', clearDrag)
    document.addEventListener('paste', handleGlobalPaste)
    return () => {
      window.removeEventListener('blur', clearDrag)
      window.removeEventListener('dragend', clearDrag)
      document.removeEventListener('paste', handleGlobalPaste)
    }
  }, [canCreate, handlePrepareUpload])

  const handleExternalDragEnter = (e: DragEvent) => {
    if (!canCreate || !hasExternalFiles(e.dataTransfer)) return
    e.preventDefault()
    dragDepthRef.current += 1
    setExternalDragActive(true)
  }

  const handleExternalDragOver = (e: DragEvent) => {
    if (!canCreate || !hasExternalFiles(e.dataTransfer)) return
    e.preventDefault()
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
  }

  const handleExternalDragLeave = (e: DragEvent) => {
    if (!canCreate) return
    e.preventDefault()
    dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
    if (dragDepthRef.current === 0) setExternalDragActive(false)
  }

  const handleExternalDrop = async (e: DragEvent) => {
    dragDepthRef.current = 0
    setExternalDragActive(false)
    if (!canCreate || !hasExternalFiles(e.dataTransfer)) return
    e.preventDefault()

    const userCfg = normalizeUploadIgnoreConfig(settings?.uploadIgnore)
    const earlyMatcher = buildUploadIgnoreMatcher({
      userConfig: userCfg,
      spaceId,
      spaceSharedPatterns: space?.uploadIgnorePatterns,
      spaceSharedPresets: space?.uploadIgnorePresets,
      spaceEnforced: Boolean(space?.uploadIgnoreEnforced),
      labels: {
        preset: (id) => t(`uploadRules.presets.${id}.title`),
        global: t('uploadRules.layerGlobal'),
        spaceShared: t('uploadRules.layerSpaceShared'),
        spacePersonal: t('uploadRules.layerSpacePersonal'),
        spaceFile: '.kanriignore',
        localFile: (p) => t('uploadRules.layerLocalFile', { path: p }),
      },
    })
    const scan = await extractDroppedEntriesWithPrune(e.dataTransfer, (relDir) =>
      earlyMatcher.canPruneDirectory(relDir),
    )
    await handlePrepareUpload(scan)
  }

  // Create Suite / Folder
  const createCandidate = useMemo(() => {
    const trimmed = createName.trim()
    if (!trimmed || !createKind) return ''
    if (createKind === 'folder') return trimmed
    const spec = SUITE_SPECS[createKind]
    if (createKind === 'doc') {
      return trimmed.includes('.') ? trimmed : `${trimmed}${spec.ext}`
    }
    return trimmed.toLowerCase().endsWith(spec.ext) ? trimmed : `${trimmed}${spec.ext}`
  }, [createName, createKind])

  const createNameErr = createName.length > 0 ? validateWindowsFilename(createCandidate) : null

  const handleCreateSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!createKind) return
    const errKey = validateWindowsFilename(createCandidate)
    if (errKey) {
      toast.error(t(`tree.filenameError.${errKey}`))
      return
    }
    setSubmitting(true)
    try {
      if (createKind === 'folder') {
        const created = await nodesAPI.createFolder(spaceId, {
          parentId: folderId,
          name: createCandidate,
        })
        await invalidateTree()
        toast.success(t('shell.createMenu.createSuccess', { name: created.name }))
        setCreateKind(null)
        setCreateName('')
        router.push(`/s/${spaceId}/${created.nodeId}`)
      } else {
        const spec = SUITE_SPECS[createKind]
        const baseName = stripSuiteExtension(createCandidate).replace(/\.(md|markdown|txt)$/i, '')
        const created = await nodesAPI.createFile(spaceId, {
          parentId: folderId,
          name: createCandidate,
          content: spec.buildContent(baseName),
          mimeType: spec.mimeType,
          changeNote: `Created ${createCandidate}`,
        })
        await invalidateTree()
        toast.success(t('shell.createMenu.createSuccess', { name: created.name }))
        setCreateKind(null)
        setCreateName('')
        router.push(`/s/${spaceId}/${created.nodeId}`)
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  // Selection & Batch actions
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
  const someSelected = selectedNodes.length > 0 && !allSelected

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
    selectedNodes.every(
      (n) => !n.effectiveCapabilities || hasCapability(n.effectiveCapabilities, 'rename_move'),
    )
  const canBatchCopy =
    selectedNodes.length > 0 &&
    selectedNodes.every(
      (n) =>
        n.kind === 'file' &&
        (!n.effectiveCapabilities || hasCapability(n.effectiveCapabilities, 'create')),
    )
  const canBatchEditTags =
    selectedNodes.length > 0 &&
    selectedNodes.every(
      (n) => !n.effectiveCapabilities || hasCapability(n.effectiveCapabilities, 'edit'),
    )
  const canBatchDelete =
    selectedNodes.length > 0 &&
    selectedNodes.every(
      (n) => !n.effectiveCapabilities || hasCapability(n.effectiveCapabilities, 'delete'),
    )
  const canBatchZip =
    selectedNodes.length > 0 &&
    selectedNodes.some(
      (n) =>
        n.kind === 'folder' ||
        !n.effectiveCapabilities ||
        hasCapability(n.effectiveCapabilities, 'download'),
    )

  const handleBatchMoveConfirm = async (targetParentId: string) => {
    const nodeIds = selectedNodes.map((n) => n.nodeId)
    if (nodeIds.length === 0) return
    setBatchBusy(true)
    try {
      const res = await batchMoveNodes(spaceId, {
        nodeIds,
        targetParentId: targetParentId || undefined,
        moveToRoot: !targetParentId,
      })
      setSelectedIds(new Set())
      for (const id of nodeIds) {
        void queryClient.invalidateQueries({ queryKey: ['node', spaceId, id] })
        void queryClient.invalidateQueries({ queryKey: ['node', spaceId, id, 'breadcrumbs'] })
      }
      await invalidateTree()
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
      const res = await batchCopyNodes(spaceId, {
        nodeIds,
        targetParentId: targetParentId || undefined,
      })
      setSelectedIds(new Set())
      await invalidateTree()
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
      const res = await batchUpdateTags(spaceId, {
        nodeIds,
        addTags: payload.addTags,
        removeTags: payload.removeTags,
        tags: payload.tags,
      })
      setSelectedIds(new Set())
      await invalidateTree()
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
    let totalProcessed = 0
    const deletedIds: string[] = []
    try {
      for (let i = 0; i < nodeIds.length; i += BATCH_DELETE_CHUNK_SIZE) {
        const chunk = nodeIds.slice(i, i + BATCH_DELETE_CHUNK_SIZE)
        const res = await batchDeleteNodes(spaceId, chunk)
        const chunkDeleted = res.nodeIds?.length ? res.nodeIds : chunk
        deletedIds.push(...chunkDeleted)
        totalProcessed += res.processed || chunkDeleted.length
      }
      setSelectedIds(new Set())
      const nextHref = useWorkspaceTabsStore.getState().closeNodeTabs(spaceId, deletedIds)
      for (const id of deletedIds) {
        void queryClient.invalidateQueries({ queryKey: ['node', spaceId, id] })
      }
      void queryClient.invalidateQueries({ queryKey: ['trash', spaceId] })
      void queryClient.invalidateQueries({ queryKey: ['my-bookmarks'] })
      await invalidateTree()
      if (nextHref) router.replace(nextHref)
      toast.success(t('batch.deletedToast', { count: totalProcessed || nodeIds.length }), {
        action: {
          label: t('viewer.viewTrash'),
          onClick: () => router.push(`/s/${spaceId}/trash`),
        },
      })
    } catch (err) {
      if (deletedIds.length > 0) {
        useWorkspaceTabsStore.getState().closeNodeTabs(spaceId, deletedIds)
        await invalidateTree()
      }
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  const handleZipDownload = async () => {
    const nodeIds = selectedNodes.map((n) => n.nodeId)
    if (nodeIds.length === 0) return
    const archiveName = folder ? `${folder.name}.zip` : `${space?.name || 'archive'}.zip`
    setBatchBusy(true)
    try {
      const session = await createZipArchiveSession(spaceId, { nodeIds, archiveName })
      if (session.downloadUrl) {
        window.open(resolveApiUrl(session.downloadUrl), '_blank', 'noopener,noreferrer')
      }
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
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBatchBusy(false)
    }
  }

  // Per-row operations
  const handleRenameSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!renameTarget) return
    const candidate = renameValue.trim()
    const errKey = validateWindowsFilename(candidate)
    if (errKey) {
      toast.error(t(`tree.filenameError.${errKey}`))
      return
    }
    setSubmitting(true)
    try {
      await nodesAPI.updateNode(spaceId, renameTarget.nodeId, { name: candidate })
      useWorkspaceTabsStore
        .getState()
        .renameNodeTab(spaceId, renameTarget.nodeId, candidate, {
          nodeKind: renameTarget.kind,
          mimeType: renameTarget.mimeType,
        })
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, renameTarget.nodeId] })
      void queryClient.invalidateQueries({
        queryKey: ['node', spaceId, renameTarget.nodeId, 'breadcrumbs'],
      })
      void queryClient.invalidateQueries({ queryKey: ['my-bookmarks'] })
      await invalidateTree()
      toast.success(t('spacesDrive.renameSuccessToast', { name: candidate }))
      setRenameTarget(null)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleTogglePin = async (item: SpaceNodeExtended) => {
    try {
      const nextPinned = !isNodePinned(item)
      await nodesAPI.pinNode(spaceId, item.nodeId, nextPinned)
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, item.nodeId] })
      await invalidateTree()
      toast.success(nextPinned ? t('feishu.pinnedToast') : t('feishu.unpinnedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleRowShare = (item: SpaceNodeExtended) => {
    if (onOpenShare) {
      onOpenShare(item)
      return
    }
    setShareTarget(item)
  }

  const handleRowDelete = async (item: SpaceNodeExtended) => {
    try {
      await nodesAPI.deleteNodeToTrash(spaceId, item.nodeId)
      setSelectedIds((prev) => {
        if (!prev.has(item.nodeId)) return prev
        const next = new Set(prev)
        next.delete(item.nodeId)
        return next
      })
      const nextHref = useWorkspaceTabsStore.getState().closeNodeTabs(spaceId, [item.nodeId])
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, item.nodeId] })
      void queryClient.invalidateQueries({ queryKey: ['trash', spaceId] })
      void queryClient.invalidateQueries({ queryKey: ['my-bookmarks'] })
      await invalidateTree()
      if (nextHref) router.replace(nextHref)
      toast.success(
        t('viewer.deletedWithRetention', {
          name: item.name,
          days: space?.trashRetentionDays || 30,
        }),
        {
          action: {
            label: t('viewer.viewTrash'),
            onClick: () => router.push(`/s/${spaceId}/trash`),
          },
        },
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleTransferSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!transferTarget || !transferSpaceId) return
    setSubmitting(true)
    try {
      await transferNodeToSpace(spaceId, transferTarget.nodeId, {
        targetSpaceId: transferSpaceId,
      })
      const nextHref = useWorkspaceTabsStore
        .getState()
        .closeNodeTabs(spaceId, [transferTarget.nodeId])
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, transferTarget.nodeId] })
      await invalidateTree()
      await queryClient.invalidateQueries({ queryKey: ['tree', transferSpaceId] })
      await queryClient.invalidateQueries({ queryKey: ['space', transferSpaceId, 'usage'] })
      if (nextHref) router.replace(nextHref)
      toast.success(t('spacesDrive.transferSuccessToast'))
      setTransferTarget(null)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  const renderSortIcon = (field: FolderSortField) => {
    if (sortBy !== field) return <ArrowUpDown className="size-3 opacity-45" />
    return sortDir === 'asc' ? (
      <ArrowUp className="size-3 text-primary" />
    ) : (
      <ArrowDown className="size-3 text-primary" />
    )
  }

  const renderItemActions = (item: SpaceNodeExtended) => {
    const ic = item.effectiveCapabilities
    const isShortcut = item.kind === 'shortcut'
    const canRenameMove = !item.traverseOnly && (!ic || hasCapability(ic, 'rename_move'))
    const canCopy = item.kind === 'file' && !item.traverseOnly && (!ic || hasCapability(ic, 'create'))
    const canPin = !item.traverseOnly && (!ic || hasCapability(ic, 'edit'))
    const canShare = !isShortcut && !item.traverseOnly && (!ic || hasCapability(ic, 'share'))
    const canAcl = !isShortcut && !item.traverseOnly && (!ic || hasCapability(ic, 'manage_acl'))
    const canDelete = !item.traverseOnly && (!ic || hasCapability(ic, 'delete'))

    if (!canRenameMove && !canCopy && !canPin && !canShare && !canAcl && !canDelete) return null

    return (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="size-7"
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
                onClick={() => {
                  setRenameTarget(item)
                  setRenameValue(item.name)
                }}
              >
                <Pencil className="size-3.5" />
                <span>{t('tree.renameNode')}</span>
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => setMoveTarget(item)}>
                <Move className="size-3.5" />
                <span>{t('tree.moveNode')}</span>
              </DropdownMenuItem>
            </>
          )}
          {canCopy && (
            <DropdownMenuItem onClick={() => setCopyTarget(item)}>
              <Copy className="size-3.5" />
              <span>{t('tree.copyNode')}</span>
            </DropdownMenuItem>
          )}
          {!isShortcut && !item.traverseOnly && (
            <>
              <DropdownMenuItem onClick={() => setShortcutTarget(item)}>
                <Link2 className="size-3.5" />
                <span>{t('feishu.createShortcutAction')}</span>
              </DropdownMenuItem>
              {item.kind === 'file' &&
                spacesCache.filter((s) => s.spaceId !== spaceId && !s.archived).length > 0 && (
                <DropdownMenuItem
                  onClick={() => {
                    const other = spacesCache.find((s) => s.spaceId !== spaceId && !s.archived)
                    setTransferSpaceId(other?.spaceId ?? '')
                    setTransferTarget(item)
                  }}
                >
                  <Send className="size-3.5" />
                  <span>{t('feishu.publishToTeamAction')}</span>
                </DropdownMenuItem>
              )}
            </>
          )}
          {canPin && (
            <DropdownMenuItem onClick={() => void handleTogglePin(item)}>
              <Pin className="size-3.5" />
              <span>{isNodePinned(item) ? t('feishu.unpin') : t('feishu.pin')}</span>
            </DropdownMenuItem>
          )}
          {canShare && (
            <DropdownMenuItem onClick={() => handleRowShare(item)}>
              <Share2 className="size-3.5" />
              <span>{t('tree.share')}</span>
            </DropdownMenuItem>
          )}
          {canAcl && (
            <DropdownMenuItem
              onClick={() =>
                onOpenAcl ? onOpenAcl(item) : router.push(`/s/${spaceId}/settings`)
              }
            >
              <Shield className="size-3.5" />
              <span>{t('tree.permissions')}</span>
            </DropdownMenuItem>
          )}
          {canDelete && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                disabled={retention.isDeleteProtected}
                className="text-destructive focus:text-destructive"
                onClick={() => void handleRowDelete(item)}
              >
                <Trash2 className="size-3.5" />
                <span>{t('tree.moveToTrash')}</span>
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    )
  }

  return (
    <div
      className="relative space-y-4"
      data-testid="folder-workspace-view"
      onDragEnter={handleExternalDragEnter}
      onDragOver={handleExternalDragOver}
      onDragLeave={handleExternalDragLeave}
      onDrop={(e) => void handleExternalDrop(e)}
    >
      {/* Hidden native file & folder pickers */}
      <input
        ref={fileInputRef}
        type="file"
        multiple
        className="hidden"
        onChange={(e) => {
          if (e.target.files?.length) {
            void handlePrepareUpload({
              entries: extractInputEntries(e.target.files),
              hasDirectory: false,
            })
          }
          e.target.value = ''
        }}
      />
      <input
        ref={folderInputRef}
        type="file"
        multiple
        // eslint-disable-next-line @typescript-eslint/ban-ts-comment
        // @ts-ignore webkitdirectory is a non-standard DOM attribute supported by modern browsers
        webkitdirectory=""
        className="hidden"
        onChange={(e) => {
          if (e.target.files?.length) {
            void handlePrepareUpload({
              entries: extractInputEntries(e.target.files),
              hasDirectory: true,
            })
          }
          e.target.value = ''
        }}
      />

      {/* External OS File/Folder Drop Overlay */}
      {externalDragActive && (
        <div
          className="pointer-events-none fixed inset-0 z-50 flex items-center justify-center bg-background/70 backdrop-blur-xs"
          data-testid="folder-drop-overlay"
        >
          <div className="mx-4 max-w-md rounded-2xl border-2 border-dashed border-primary bg-card/95 p-8 text-center shadow-xl">
            <Upload className="mx-auto size-10 text-primary" />
            <p className="mt-3 text-base font-semibold">
              {t('spacesDrive.dropFilesOverlayTitle')}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('spacesDrive.dropFilesOverlayDesc')}
            </p>
          </div>
        </div>
      )}

      <DndContext
        sensors={sensors}
        onDragStart={handleDragStart}
        onDragEnd={(e) => void handleDragEnd(e)}
      >
        {/* Breadcrumbs (Droppable Targets for moving up the tree) */}
        {folderId && (
          <nav
            aria-label={t('spacesDrive.breadcrumbAria')}
            className="flex flex-wrap items-center gap-1 text-xs"
            data-testid="folder-breadcrumbs"
          >
            <DroppableBreadcrumbItem
              id="drop-bc:__root__"
              href={isPersonalDrive ? '/drive' : `/s/${spaceId}`}
              label={space?.name || t('tree.moveToRoot')}
              canDrop={canDropNodeIntoTarget(activeDragNode, '')}
            />
            {breadcrumbs.map((bc, idx) => {
              const isLast = idx === breadcrumbs.length - 1
              return (
                <span key={bc.nodeId} className="inline-flex items-center gap-1">
                  <ChevronRight className="size-3.5 text-muted-foreground/60" />
                  <DroppableBreadcrumbItem
                    id={`drop-bc:${bc.nodeId}`}
                    href={`/s/${spaceId}/${bc.nodeId}`}
                    label={bc.name}
                    isCurrent={isLast}
                    canDrop={!isLast && canDropNodeIntoTarget(activeDragNode, bc.nodeId)}
                  />
                </span>
              )
            })}
          </nav>
        )}

        {/* Traverse-only notice */}
        {isTraverseOnly && (
          <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-900 dark:text-amber-200">
            <p className="font-semibold">{t('folder.traverseBannerTitle')}</p>
            <p className="mt-0.5 opacity-90">{t('folder.traverseBannerDesc')}</p>
          </div>
        )}

        {/* Top Action Toolbar */}
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex flex-wrap items-center gap-1.5">
            {canCreate && (
              <>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button size="sm" className="gap-1.5" data-testid="folder-new-suite-btn">
                      <Plus className="size-4" />
                      <span>{t('shell.createMenu.trigger')}</span>
                      <ChevronDown className="size-3.5 opacity-75" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start" className="w-56">
                    <DropdownMenuItem
                      onClick={() => {
                        setCreateName('')
                        setCreateKind('doc')
                      }}
                    >
                      <FileText className="size-4 text-blue-500" />
                      <span>{t('spacesDrive.suiteDoc')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      onClick={() => {
                        setCreateName('')
                        setCreateKind('sheet')
                      }}
                    >
                      <FileSpreadsheet className="size-4 text-emerald-600" />
                      <span>{t('spacesDrive.suiteSheet')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      onClick={() => {
                        setCreateName('')
                        setCreateKind('bitable')
                      }}
                    >
                      <Table2 className="size-4 text-indigo-500" />
                      <span>{t('spacesDrive.suiteBitable')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      onClick={() => {
                        setCreateName('')
                        setCreateKind('form')
                      }}
                    >
                      <ListChecks className="size-4 text-violet-500" />
                      <span>{t('spacesDrive.suiteForm')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      onClick={() => {
                        setCreateName('')
                        setCreateKind('whiteboard')
                      }}
                    >
                      <PenTool className="size-4 text-pink-500" />
                      <span>{t('spacesDrive.suiteWhiteboard')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      onClick={() => {
                        setCreateName('')
                        setCreateKind('mindnote')
                      }}
                    >
                      <GitFork className="size-4 text-cyan-600" />
                      <span>{t('spacesDrive.suiteMindnote')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      onClick={() => {
                        setCreateName('')
                        setCreateKind('folder')
                      }}
                    >
                      <FolderPlus className="size-4 text-amber-500" />
                      <span>{t('tree.newFolder')}</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem onClick={() => setTemplateCreateOpen(true)}>
                      <Sparkles className="size-4 text-primary" />
                      <span>{t('templates.newFromTemplateButton')}</span>
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>

                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setCreateName('')
                    setCreateKind('folder')
                  }}
                  data-testid="folder-new-folder-btn"
                >
                  <FolderPlus className="size-3.5 text-amber-500" />
                  <span className="hidden sm:inline">{t('tree.newFolder')}</span>
                </Button>

                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => fileInputRef.current?.click()}
                  data-testid="folder-upload-files-btn"
                >
                  <Upload className="size-3.5" />
                  <span>{t('spacesDrive.uploadBtn')}</span>
                </Button>

                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => folderInputRef.current?.click()}
                  data-testid="folder-upload-dir-btn"
                >
                  <FolderUp className="size-3.5" />
                  <span className="hidden md:inline">{t('upload.uploadFolder')}</span>
                </Button>

                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => setTemplateCreateOpen(true)}
                  data-testid="folder-from-template-btn"
                >
                  <Sparkles className="size-3.5 text-primary" />
                  <span className="hidden lg:inline">{t('templates.newFromTemplateButton')}</span>
                </Button>

                {importEnabled && (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => setImportWizardOpen(true)}
                    data-testid="folder-import-kb-btn"
                  >
                    <Import className="size-3.5" />
                    <span className="hidden lg:inline">{t('imports.openWizardBtn')}</span>
                  </Button>
                )}
              </>
            )}

            <RetentionBadges status={retention.status} />
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {/* Quick filter */}
            <div className="relative w-48 sm:w-56">
              <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
              <Input
                value={quickFilter}
                onChange={(e) => setQuickFilter(e.target.value)}
                placeholder={t('folder.quickFilterPlaceholder')}
                className="h-8 pl-8 pr-7 text-xs"
                data-testid="folder-quick-filter"
              />
              {quickFilter && (
                <button
                  type="button"
                  onClick={() => setQuickFilter('')}
                  aria-label={t('search.clearFilters')}
                  className="absolute right-2 top-2 text-muted-foreground hover:text-foreground cursor-pointer"
                >
                  <X className="size-3.5" />
                </button>
              )}
            </div>

            {/* List / Grid View Toggle */}
            <div className="inline-flex h-8 items-center rounded-lg border bg-muted/30 p-0.5">
              <Button
                type="button"
                size="sm"
                variant={viewMode === 'list' ? 'secondary' : 'ghost'}
                className="h-7 gap-1 px-2 text-xs"
                onClick={() => switchViewMode('list')}
                aria-label={t('folder.listView')}
                data-testid="folder-view-list-btn"
              >
                <List className="size-3.5" />
                <span className="hidden sm:inline">{t('spacesDrive.viewList')}</span>
              </Button>
              <Button
                type="button"
                size="sm"
                variant={viewMode === 'grid' ? 'secondary' : 'ghost'}
                className="h-7 gap-1 px-2 text-xs"
                onClick={() => switchViewMode('grid')}
                aria-label={t('folder.gridView')}
                data-testid="folder-view-grid-btn"
              >
                <LayoutGrid className="size-3.5" />
                <span className="hidden sm:inline">{t('spacesDrive.viewGrid')}</span>
              </Button>
            </div>
          </div>
        </div>

        {/* #tag filter chips */}
        {tagChips.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5" data-testid="folder-tag-chips">
            <span className="inline-flex items-center gap-1 text-[11px] text-muted-foreground">
              <Tag className="size-3" />
              <span>{t('spacesDrive.tagFilterLabel')}:</span>
            </span>
            {tagChips.map(([tg, count]) => {
              const active = activeTagFilter === tg
              return (
                <button
                  key={tg}
                  type="button"
                  onClick={() => setActiveTagFilter(active ? null : tg)}
                  className={cn(
                    'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium transition-colors cursor-pointer',
                    active
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-border bg-muted/35 text-foreground hover:border-primary/40 hover:bg-primary/10',
                  )}
                >
                  <span>#{tg}</span>
                  <span className="tabular-nums opacity-75">{count}</span>
                </button>
              )
            })}
            {activeTagFilter && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 px-2 text-[11px]"
                onClick={() => setActiveTagFilter(null)}
              >
                <X className="size-3" />
                <span>{t('spacesDrive.clearTagFilter')}</span>
              </Button>
            )}
          </div>
        )}

        {/* Directory Listing: Skeleton / Empty / List / Grid */}
        {treeQuery.isLoading && children.length === 0 ? (
          <div className="space-y-2 rounded-xl border bg-card p-3">
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
        ) : visibleChildren.length === 0 ? (
          <div className="rounded-xl border border-dashed bg-card/50 px-6 py-14 text-center">
            <Folder className="mx-auto size-10 text-muted-foreground/40" />
            <p className="mt-3 text-sm font-medium text-foreground">
              {quickFilter || activeTagFilter
                ? t('folder.filterNoMatches')
                : t('tree.emptyFolder')}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {quickFilter || activeTagFilter
                ? t('folder.quickFilterPlaceholder')
                : canCreate
                  ? t('spacesDrive.pasteUploadHint')
                  : t('folder.dropZoneHint')}
            </p>
            {canCreate && !quickFilter && !activeTagFilter && (
              <div className="mt-4 flex flex-wrap justify-center gap-2">
                <Button
                  size="sm"
                  onClick={() => {
                    setCreateName('')
                    setCreateKind('doc')
                  }}
                >
                  <FilePlus2 className="size-3.5" />
                  <span>{t('tree.newDoc')}</span>
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => fileInputRef.current?.click()}
                >
                  <Upload className="size-3.5" />
                  <span>{t('spacesDrive.uploadBtn')}</span>
                </Button>
              </div>
            )}
          </div>
        ) : viewMode === 'list' ? (
          <div className="overflow-hidden rounded-xl border bg-card">
            {/* Sortable Header Row */}
            <div className="flex items-center gap-2.5 border-b bg-muted/35 px-3 py-2 text-xs font-medium text-muted-foreground">
              <div className="flex items-center gap-1.5">
                <Checkbox
                  checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                  onCheckedChange={toggleSelectAll}
                  aria-label={t('batch.selectAll')}
                  data-testid="folder-select-all"
                />
                <span className="hidden w-3.5 sm:inline-block" />
              </div>
              <span className="size-4 shrink-0" />
              <button
                type="button"
                onClick={() => toggleSort('name')}
                className="flex min-w-0 flex-1 items-center gap-1 text-left hover:text-foreground cursor-pointer"
                data-testid="sort-by-name"
              >
                <span>{t('folder.nameCol')}</span>
                {renderSortIcon('name')}
              </button>
              <button
                type="button"
                onClick={() => toggleSort('sizeBytes')}
                className="hidden w-24 shrink-0 items-center justify-end gap-1 hover:text-foreground sm:inline-flex cursor-pointer"
                data-testid="sort-by-size"
              >
                <span>{t('folder.sizeCol')}</span>
                {renderSortIcon('sizeBytes')}
              </button>
              <button
                type="button"
                onClick={() => toggleSort('versionNo')}
                className="hidden w-16 shrink-0 items-center justify-end gap-1 hover:text-foreground md:inline-flex cursor-pointer"
                data-testid="sort-by-version"
              >
                <span>{t('folder.versionCol')}</span>
                {renderSortIcon('versionNo')}
              </button>
              <button
                type="button"
                onClick={() => toggleSort('updatedAt')}
                className="hidden w-28 shrink-0 items-center justify-end gap-1 hover:text-foreground lg:inline-flex cursor-pointer"
                data-testid="sort-by-updated"
              >
                <span>{t('folder.updatedCol')}</span>
                {renderSortIcon('updatedAt')}
              </button>
              <span className="w-8 shrink-0" />
            </div>

            <div className="divide-y">
              {visibleChildren.map((item) => {
                const canDrag =
                  !item.traverseOnly &&
                  (!item.effectiveCapabilities ||
                    hasCapability(item.effectiveCapabilities, 'rename_move'))
                const canDropHere =
                  item.kind === 'folder' && canDropNodeIntoTarget(activeDragNode, item.nodeId, item)
                return (
                  <DraggableDroppableListRow
                    key={item.nodeId}
                    item={item}
                    spaceId={spaceId}
                    selected={selectedIds.has(item.nodeId)}
                    canDrag={canDrag}
                    canDropHere={canDropHere}
                    isLocked={lockedIds.has(item.nodeId) || Boolean(item.lockedBy)}
                    onToggleSelect={() => toggleSelectNode(item.nodeId)}
                    onSelectTag={(tg) => setActiveTagFilter(tg)}
                    onItemLinkClick={(e) => handleMediaLinkClick(item, e)}
                    actionsSlot={renderItemActions(item)}
                    preloadHandlers={getNodePreloadHandlers(spaceId, item)}
                    lang={i18n.language}
                  />
                )
              })}
            </div>
          </div>
        ) : (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
              <label className="inline-flex cursor-pointer items-center gap-2">
                <Checkbox
                  checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                  onCheckedChange={toggleSelectAll}
                  aria-label={t('batch.selectAll')}
                />
                <span>{t('batch.selectAll')}</span>
                <span className="tabular-nums">
                  ({t('folder.itemsCount', { count: visibleChildren.length })})
                </span>
              </label>
              <div className="flex items-center gap-1">
                <span>{t('folder.sortByLabel')}:</span>
                {(['name', 'sizeBytes', 'updatedAt'] as FolderSortField[]).map((f) => (
                  <Button
                    key={f}
                    type="button"
                    size="sm"
                    variant={sortBy === f ? 'secondary' : 'ghost'}
                    className="h-7 gap-1 px-2 text-xs"
                    onClick={() => toggleSort(f)}
                  >
                    <span>
                      {f === 'name'
                        ? t('folder.nameCol')
                        : f === 'sizeBytes'
                          ? t('folder.sizeCol')
                          : t('folder.updatedCol')}
                    </span>
                    {renderSortIcon(f)}
                  </Button>
                ))}
              </div>
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
              {visibleChildren.map((item) => {
                const canDrag =
                  !item.traverseOnly &&
                  (!item.effectiveCapabilities ||
                    hasCapability(item.effectiveCapabilities, 'rename_move'))
                const canDropHere =
                  item.kind === 'folder' && canDropNodeIntoTarget(activeDragNode, item.nodeId, item)
                return (
                  <DraggableDroppableGridCard
                    key={item.nodeId}
                    item={item}
                    spaceId={spaceId}
                    selected={selectedIds.has(item.nodeId)}
                    canDrag={canDrag}
                    canDropHere={canDropHere}
                    isLocked={lockedIds.has(item.nodeId) || Boolean(item.lockedBy)}
                    onToggleSelect={() => toggleSelectNode(item.nodeId)}
                    onSelectTag={(tg) => setActiveTagFilter(tg)}
                    onItemLinkClick={(e) => handleMediaLinkClick(item, e)}
                    actionsSlot={renderItemActions(item)}
                    preloadHandlers={getNodePreloadHandlers(spaceId, item)}
                    lang={i18n.language}
                  />
                )
              })}
            </div>
          </div>
        )}

        {/* Pagination Load More */}
        {hasMore && (
          <div className="flex justify-center pt-1">
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={treeQuery.isFetching}
              onClick={() => setPage((p) => p + 1)}
            >
              {treeQuery.isFetching && <Loader2 className="size-3.5 animate-spin" />}
              <span>{t('folder.loadMore')}</span>
            </Button>
          </div>
        )}

        {/* Drag Overlay Ghost */}
        <DragOverlay>
          {activeDragNode ? (
            <div className="flex items-center gap-2 rounded-lg border bg-card px-3 py-2 text-sm font-medium shadow-lg">
              <FileSuiteIcon
                name={activeDragNode.name}
                kind={activeDragNode.kind}
                mimeType={activeDragNode.mimeType}
              />
              <span className="max-w-[240px] truncate">{activeDragNode.name}</span>
            </div>
          ) : null}
        </DragOverlay>
      </DndContext>

      {/* Inline README.md Preview Card */}
      {readmeNode && readmeQuery.data?.content && (
        <section className="rounded-xl border bg-card p-5" data-testid="folder-readme-preview">
          <div className="mb-3 flex items-center justify-between gap-2 border-b pb-2.5">
            <div className="flex items-center gap-2 text-sm font-semibold">
              <BookOpen className="size-4 text-primary" />
              <span>{t('folder.readmeTitle')}</span>
            </div>
            <Button variant="ghost" size="sm" asChild className="h-7 text-xs">
              <Link href={`/s/${spaceId}/${readmeNode.nodeId}`}>{t('common.open')}</Link>
            </Button>
          </div>
          <pre className="max-h-96 overflow-auto whitespace-pre-wrap font-sans text-sm leading-relaxed text-foreground/90">
            {readmeQuery.data.content}
          </pre>
        </section>
      )}

      {/* Subtle footer tip */}
      {canCreate && (
        <p className="text-[11px] text-muted-foreground">
          {t('spacesDrive.pasteUploadHint')} · {t('spacesDrive.dragDropMoveHint')}
        </p>
      )}

      {/* Floating Batch Action Bar */}
      {selectedNodes.length > 0 && (
        <div
          role="region"
          aria-label={t('batch.actionBarLabel')}
          data-testid="folder-batch-action-bar"
          className={cn(
            'fixed left-1/2 z-30 flex -translate-x-1/2 flex-wrap items-center gap-2 rounded-2xl border bg-card/95 px-4 py-2.5 shadow-xl backdrop-blur-md',
            uploadPanelOpen ? 'bottom-20' : 'bottom-5',
          )}
        >
          <span className="tabular-nums text-xs font-semibold">
            {t('batch.selectedCount', { count: selectedNodes.length })}
          </span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs text-muted-foreground"
            onClick={() => setSelectedIds(new Set())}
          >
            <X className="size-3.5" />
            <span>{t('batch.clearSelection')}</span>
          </Button>

          <div className="h-4 w-px bg-border" />

          {canBatchMove && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={batchBusy}
              onClick={() => setBatchMoveOpen(true)}
              className="h-7 gap-1.5 text-xs"
              data-testid="batch-move-btn"
            >
              <Move className="size-3.5" />
              <span>{t('common.move')}</span>
            </Button>
          )}

          <Tooltip>
            <TooltipTrigger asChild>
              <span className="inline-flex">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={batchBusy || !canBatchCopy}
                  onClick={() => setBatchCopyOpen(true)}
                  className="h-7 gap-1.5 text-xs"
                  data-testid="batch-copy-btn"
                >
                  <Copy className="size-3.5" />
                  <span>{t('common.copy')}</span>
                </Button>
              </span>
            </TooltipTrigger>
            {!canBatchCopy && (
              <TooltipContent>{t('spacesDrive.copyFilesDisabledHint')}</TooltipContent>
            )}
          </Tooltip>

          {canBatchEditTags && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={batchBusy}
              onClick={() => setBatchTagsOpen(true)}
              className="h-7 gap-1.5 text-xs"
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
              variant="outline"
              disabled={batchBusy}
              onClick={() => void handleZipDownload()}
              className="h-7 gap-1.5 text-xs"
              data-testid="batch-zip-btn"
            >
              <FileArchive className="size-3.5" />
              <span>{t('batch.downloadZip')}</span>
            </Button>
          )}

          {canBatchDelete && (
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="inline-flex">
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    disabled={batchBusy || retention.isDeleteProtected}
                    onClick={() => setBatchDeleteOpen(true)}
                    className="h-7 gap-1.5 text-xs"
                    data-testid="batch-delete-btn"
                  >
                    <Trash2 className="size-3.5" />
                    <span>{t('common.delete')}</span>
                  </Button>
                </span>
              </TooltipTrigger>
              {retention.isDeleteProtected && (
                <TooltipContent>{t('retention.deleteDisabledTip')}</TooltipContent>
              )}
            </Tooltip>
          )}
        </div>
      )}

      {/* Create Suite / Folder Dialog */}
      <Dialog open={createKind !== null} onOpenChange={(o) => !o && setCreateKind(null)}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>
              {createKind === 'folder'
                ? t('tree.newFolder')
                : createKind === 'doc'
                  ? t('spacesDrive.suiteDoc')
                  : createKind === 'sheet'
                    ? t('spacesDrive.suiteSheet')
                    : createKind === 'bitable'
                      ? t('spacesDrive.suiteBitable')
                      : createKind === 'form'
                        ? t('spacesDrive.suiteForm')
                        : createKind === 'whiteboard'
                          ? t('spacesDrive.suiteWhiteboard')
                          : t('spacesDrive.suiteMindnote')}
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleCreateSubmit(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="fwv-create-name">
                {createKind === 'folder'
                  ? t('tree.folderNamePlaceholder')
                  : t('tree.docNamePlaceholder')}
              </Label>
              <Input
                id="fwv-create-name"
                value={createName}
                onChange={(e) => setCreateName(e.target.value)}
                autoFocus
                required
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
                disabled={submitting || !createName.trim() || Boolean(createNameErr)}
              >
                {submitting && <Loader2 className="size-3.5 animate-spin" />}
                <span>{t('common.create')}</span>
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Rename Dialog */}
      <Dialog open={renameTarget !== null} onOpenChange={(o) => !o && setRenameTarget(null)}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('tree.renameNode')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleRenameSubmit(e)} className="space-y-4">
            <Input
              value={renameValue}
              onChange={(e) => setRenameValue(e.target.value)}
              autoFocus
              required
            />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setRenameTarget(null)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={submitting || !renameValue.trim()}>
                {submitting && <Loader2 className="size-3.5 animate-spin" />}
                <span>{t('common.confirm')}</span>
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Single Move Picker */}
      {moveTarget && (
        <FolderPickerDialog
          open
          onOpenChange={(o) => !o && setMoveTarget(null)}
          spaceId={spaceId}
          spaceName={space?.name}
          title={t('tree.moveNode')}
          confirmLabel={t('common.move')}
          excludeNodeId={moveTarget.nodeId}
          initialTargetParentId={moveTarget.parentId || ''}
          onConfirm={async (targetParentId) => {
            try {
              await nodesAPI.updateNode(spaceId, moveTarget.nodeId, { parentId: targetParentId })
              void queryClient.invalidateQueries({ queryKey: ['node', spaceId, moveTarget.nodeId] })
              await invalidateTree()
              toast.success(t('spacesDrive.moveSuccessToast', { name: moveTarget.name }))
            } catch (err) {
              toast.error(mapApiError(err, t('common.unknownError')).message)
            }
          }}
        />
      )}

      {/* Single Copy Picker */}
      {copyTarget && (
        <FolderPickerDialog
          open
          onOpenChange={(o) => !o && setCopyTarget(null)}
          spaceId={spaceId}
          spaceName={space?.name}
          title={t('tree.copyNode')}
          confirmLabel={t('common.copy')}
          showNameInput
          initialName={copyTarget.name}
          initialTargetParentId={copyTarget.parentId || ''}
          onConfirm={async (targetParentId, newName) => {
            try {
              await nodesAPI.copyNode(spaceId, copyTarget.nodeId, {
                targetParentId: targetParentId || undefined,
                name: newName,
              })
              await invalidateTree()
              toast.success(t('spacesDrive.copySuccessToast', { name: newName || copyTarget.name }))
            } catch (err) {
              toast.error(mapApiError(err, t('common.unknownError')).message)
            }
          }}
        />
      )}

      {/* Shortcut Picker */}
      {shortcutTarget && (
        <FolderPickerDialog
          open
          onOpenChange={(o) => !o && setShortcutTarget(null)}
          spaceId={spaceId}
          spaceName={space?.name}
          title={t('spacesDrive.shortcutDialogTitle')}
          description={t('spacesDrive.shortcutDialogDesc', { name: shortcutTarget.name })}
          confirmLabel={t('common.create')}
          showNameInput
          initialName={`${shortcutTarget.name} (Shortcut)`}
          initialTargetParentId={folderId || ''}
          onConfirm={async (targetParentId, shortcutName) => {
            try {
              await createShortcut(spaceId, {
                parentId: targetParentId || undefined,
                targetSpaceId: spaceId,
                targetNodeId: shortcutTarget.nodeId,
                name: shortcutName,
              })
              await invalidateTree()
              toast.success(t('spacesDrive.shortcutCreatedToast'))
            } catch (err) {
              toast.error(mapApiError(err, t('common.unknownError')).message)
            }
          }}
        />
      )}

      {/* Cross-Space Transfer Modal */}
      <Dialog open={transferTarget !== null} onOpenChange={(o) => !o && setTransferTarget(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('spacesDrive.transferDialogTitle')}</DialogTitle>
            <DialogDescription>
              {t('spacesDrive.transferDialogDesc', { name: transferTarget?.name ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <form onSubmit={(e) => void handleTransferSubmit(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="transfer-space-select">{t('spacesDrive.transferTargetSpace')}</Label>
              <select
                id="transfer-space-select"
                value={transferSpaceId}
                onChange={(e) => setTransferSpaceId(e.target.value)}
                className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
                required
              >
                {spacesCache
                  .filter((sp) => sp.spaceId !== spaceId && !sp.archived)
                  .map((sp) => (
                    <option key={sp.spaceId} value={sp.spaceId}>
                      {sp.name}
                    </option>
                  ))}
              </select>
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setTransferTarget(null)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={submitting || !transferSpaceId}>
                {submitting && <Loader2 className="size-3.5 animate-spin" />}
                <span>{t('common.confirm')}</span>
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Batch Move Picker */}
      <FolderPickerDialog
        open={batchMoveOpen}
        onOpenChange={setBatchMoveOpen}
        spaceId={spaceId}
        spaceName={space?.name}
        title={t('batch.moveTitle', { count: selectedNodes.length })}
        confirmLabel={t('common.move')}
        excludeNodeIds={selectedNodes.map((n) => n.nodeId)}
        onConfirm={handleBatchMoveConfirm}
      />

      {/* Batch Copy Picker */}
      <FolderPickerDialog
        open={batchCopyOpen}
        onOpenChange={setBatchCopyOpen}
        spaceId={spaceId}
        spaceName={space?.name}
        title={t('batch.copyTitle', { count: selectedNodes.length })}
        confirmLabel={t('common.copy')}
        onConfirm={handleBatchCopyConfirm}
      />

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
              {t('batch.deleteConfirmDesc', { days: space?.trashRetentionDays || 30 })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => void executeBatchDelete()}
              data-testid="batch-delete-confirm"
            >
              {t('tree.moveToTrash')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* New From Template + Manage Templates */}
      <NewFromTemplateModal
        open={templateCreateOpen}
        onOpenChange={setTemplateCreateOpen}
        spaceId={spaceId}
        spaceName={space?.name || ''}
        parentId={folderId}
        canManageTemplates={canManageAcl}
        onOpenManage={() => setTemplateManageOpen(true)}
      />
      <ManageTemplatesDialog
        open={templateManageOpen}
        onOpenChange={setTemplateManageOpen}
        spaceId={spaceId}
      />

      {/* External KB Import Wizard */}
      <ImportWizardDialog
        open={importWizardOpen}
        onOpenChange={setImportWizardOpen}
        spaceId={spaceId}
        parentId={folderId}
        onCompleted={() => void invalidateTree()}
      />

      {/* Fallback Share Modal when parent does not provide onOpenShare */}
      {!onOpenShare && (
        <ShareModal
          spaceId={spaceId}
          node={shareTarget}
          open={shareTarget !== null}
          onOpenChange={(o) => !o && setShareTarget(null)}
        />
      )}

      {/* 4-Layer .kanriignore Upload Preflight Dialog */}
      {space && (
        <UploadPreflightDialog
          open={preflightOpen}
          onOpenChange={setPreflightOpen}
          space={space}
          payload={preflightPayload}
          onConfirmUpload={(selectedEntries) => void handleEnqueueUpload(selectedEntries)}
        />
      )}

      {/* Sibling Media Gallery Lightbox */}
      <MediaLightboxOverlay
        open={lightboxIndex !== null}
        onClose={() => setLightboxIndex(null)}
        nodes={mediaGalleryNodes}
        initialIndex={lightboxIndex ?? 0}
      />
    </div>
  )
}
