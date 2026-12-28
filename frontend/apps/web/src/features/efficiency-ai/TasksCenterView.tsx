'use client'

import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import { Link } from '@/lib/navigation'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  closestCorners,
  useDroppable,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragOverEvent,
  type DragStartEvent,
} from '@dnd-kit/core'
import {
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { isBefore, isToday, parseISO, startOfDay } from 'date-fns'
import {
  Calendar,
  CheckCircle2,
  CheckSquare,
  CircleDot,
  Clock,
  ExternalLink,
  FileText,
  GripVertical,
  Kanban,
  List,
  Loader2,
  PanelRightOpen,
  Plus,
  Search,
  Trash2,
  UserPlus,
  Users,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, resolveApiUrl } from '@/lib/api'
import { realtimeClient } from '@/lib/realtime/realtimeClient'
import { cn, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import {
  isSidePeekEnabled,
  openInSidePeekIfEnabled,
} from '@/features/shell-power/sidePeekStore'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import './i18n'
import {
  backendPriorityToUi,
  createCollabTask,
  deleteCollabTask,
  fetchMyTasks,
  resolveDirectoryUsers,
  searchUserDirectory,
  uiPriorityToBackend,
  updateCollabTask,
  type CollabTask,
  type DirectoryUserCard,
  type KanbanColumnId,
  type UiTaskPriority,
} from './api'

type ViewMode = 'list' | 'kanban'
type ListGroupMode = 'status' | 'due'
type TaskScopeFilter = 'all' | 'assigned' | 'created'

const IN_PROGRESS_STORAGE_KEY = 'kanri-tasks-in-progress-ids'
const COLUMNS: KanbanColumnId[] = ['todo', 'in_progress', 'done']

function readInProgressIds(): Set<string> {
  if (typeof window === 'undefined') return new Set()
  try {
    const raw = window.localStorage.getItem(IN_PROGRESS_STORAGE_KEY)
    if (!raw) return new Set()
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) {
      return new Set(parsed.filter((v): v is string => typeof v === 'string'))
    }
  } catch {
    // ignore
  }
  return new Set()
}

function writeInProgressIds(ids: Set<string>): void {
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(IN_PROGRESS_STORAGE_KEY, JSON.stringify(Array.from(ids)))
  } catch {
    // ignore
  }
}

function deriveColumn(task: CollabTask, inProgressIds: Set<string>): KanbanColumnId {
  if (task.status === 'done') return 'done'
  if (inProgressIds.has(task.taskId)) return 'in_progress'
  return 'todo'
}

function priorityBadgeStyle(p: UiTaskPriority): string {
  switch (p) {
    case 'urgent':
      return 'border-rose-500/30 bg-rose-500/12 text-rose-700 dark:text-rose-300'
    case 'high':
      return 'border-amber-500/30 bg-amber-500/12 text-amber-800 dark:text-amber-300'
    case 'medium':
      return 'border-blue-500/30 bg-blue-500/12 text-blue-700 dark:text-blue-300'
    default:
      return 'border-border bg-muted text-muted-foreground'
  }
}

function priorityLabelKey(p: UiTaskPriority): string {
  switch (p) {
    case 'urgent':
      return 'effAi.tasks.priorityUrgent'
    case 'high':
      return 'effAi.tasks.priorityHigh'
    case 'medium':
      return 'effAi.tasks.priorityMedium'
    default:
      return 'effAi.tasks.priorityLow'
  }
}

function columnLabelKey(col: KanbanColumnId): string {
  switch (col) {
    case 'todo':
      return 'effAi.tasks.statusTodo'
    case 'in_progress':
      return 'effAi.tasks.statusInProgress'
    case 'done':
      return 'effAi.tasks.statusDone'
  }
}

function isTaskOverdue(task: CollabTask): boolean {
  if (!task.dueAt || task.status === 'done') return false
  try {
    const due = parseISO(task.dueAt)
    return isBefore(startOfDay(due), startOfDay(new Date()))
  } catch {
    return false
  }
}

function getUserDisplayName(id: string, users: Record<string, DirectoryUserCard>): string {
  const card = users[id]
  if (!card) return id.slice(0, 8)
  return card.nickname || card.username || card.email || id.slice(0, 8)
}

function getUserInitials(id: string, users: Record<string, DirectoryUserCard>): string {
  const name = getUserDisplayName(id, users)
  return name.slice(0, 2).toUpperCase()
}

// ---------------------------------------------------------------------------
// Assignee Picker Popover backed by /api/v1/users/directory
// ---------------------------------------------------------------------------

function AssigneePicker({
  selectedIds,
  onChange,
  usersMap,
}: {
  selectedIds: string[]
  onChange: (nextIds: string[]) => void
  usersMap: Record<string, DirectoryUserCard>
}) {
  const { t } = useTranslation('kanri')
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')

  const dirQ = useQuery({
    queryKey: ['users', 'directory', query],
    queryFn: ({ signal }) => searchUserDirectory({ q: query, pageSize: 20, signal }),
    enabled: open,
    staleTime: 30_000,
  })

  const candidates = dirQ.data ?? []

  const toggleId = (accountId: string) => {
    if (selectedIds.includes(accountId)) {
      onChange(selectedIds.filter((id) => id !== accountId))
    } else {
      onChange([...selectedIds, accountId])
    }
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm" className="h-9 gap-1.5 text-xs">
          <UserPlus className="size-3.5" />
          <span>
            {selectedIds.length > 0
              ? `${selectedIds.length}`
              : t('effAi.tasks.assigneeNone')}
          </span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 p-2.5">
        <div className="space-y-2">
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('effAi.tasks.assigneeSearchPlaceholder')}
            className="h-8 text-xs"
          />
          <div className="max-h-52 space-y-1 overflow-y-auto">
            {dirQ.isLoading ? (
              <div className="flex justify-center py-4">
                <Loader2 className="size-4 animate-spin text-muted-foreground" />
              </div>
            ) : candidates.length === 0 ? (
              <p className="py-4 text-center text-xs text-muted-foreground">
                {t('effAi.tasks.assigneeEmpty')}
              </p>
            ) : (
              candidates.map((u) => {
                const checked = selectedIds.includes(u.accountId)
                return (
                  <button
                    key={u.accountId}
                    type="button"
                    onClick={() => toggleId(u.accountId)}
                    className={cn(
                      'flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs transition-colors hover:bg-muted cursor-pointer',
                      checked && 'bg-primary/10 text-primary',
                    )}
                  >
                    <Avatar className="size-6">
                      {u.avatar && (
                        <AvatarImage src={resolveApiUrl(u.avatar)} alt={u.nickname || u.username || ''} />
                      )}
                      <AvatarFallback className="text-[10px]">
                        {(u.nickname || u.username || u.accountId).slice(0, 2).toUpperCase()}
                      </AvatarFallback>
                    </Avatar>
                    <div className="min-w-0 flex-1">
                      <p className="truncate font-medium">
                        {u.nickname || u.username || u.accountId}
                      </p>
                      {u.department && (
                        <p className="truncate text-[10px] text-muted-foreground">
                          {u.department}
                        </p>
                      )}
                    </div>
                    {checked && <CheckCircle2 className="size-3.5 shrink-0 text-primary" />}
                  </button>
                )
              })
            )}
          </div>
          {selectedIds.length > 0 && (
            <div className="flex flex-wrap gap-1 border-t pt-2">
              {selectedIds.map((id) => (
                <Badge key={id} variant="secondary" className="gap-1 pr-1 text-[10px]">
                  <span>{getUserDisplayName(id, usersMap)}</span>
                  <button
                    type="button"
                    onClick={() => toggleId(id)}
                    className="rounded hover:bg-muted-foreground/20 cursor-pointer"
                    aria-label={t('common.remove')}
                  >
                    <X className="size-2.5" />
                  </button>
                </Badge>
              ))}
            </div>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}

// ---------------------------------------------------------------------------
// Draggable Kanban Card & Droppable Column
// ---------------------------------------------------------------------------

function TaskCardContent({
  task,
  usersMap,
  onToggleDone,
  onOpenDetail,
  onOpenSourcePeek,
  preferSidePeek = false,
  isOverlay = false,
}: {
  task: CollabTask
  usersMap: Record<string, DirectoryUserCard>
  onToggleDone?: (task: CollabTask) => void
  onOpenDetail?: (task: CollabTask) => void
  onOpenSourcePeek?: (task: CollabTask) => void
  preferSidePeek?: boolean
  isOverlay?: boolean
}) {
  const { t } = useTranslation('kanri')
  const uiPriority = backendPriorityToUi(task.priority)
  const overdue = isTaskOverdue(task)

  return (
    <div
      className={cn(
        'group rounded-xl border bg-card p-3 transition-all',
        isOverlay
          ? 'rotate-1 border-primary/50 shadow-lg ring-2 ring-primary/20'
          : 'hover:border-primary/35 hover:shadow-xs',
      )}
    >
      <div className="flex items-start gap-2">
        {!isOverlay && onToggleDone && (
          <div className="pt-0.5" onClick={(e) => e.stopPropagation()}>
            <Checkbox
              checked={task.status === 'done'}
              onCheckedChange={() => onToggleDone(task)}
              aria-label={task.title}
            />
          </div>
        )}
        <button
          type="button"
          onClick={() => onOpenDetail?.(task)}
          className="min-w-0 flex-1 text-left cursor-pointer"
        >
          <p
            className={cn(
              'text-sm font-medium leading-snug',
              task.status === 'done' && 'line-through text-muted-foreground',
            )}
          >
            {task.title}
          </p>
          {task.description && (
            <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">{task.description}</p>
          )}
        </button>
        <GripVertical className="mt-0.5 size-4 shrink-0 text-muted-foreground/40 group-hover:text-muted-foreground" />
      </div>

      <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span
            className={cn(
              'inline-flex items-center rounded-md border px-1.5 py-0.5 text-[10px] font-medium',
              priorityBadgeStyle(uiPriority),
            )}
          >
            {t(priorityLabelKey(uiPriority))}
          </span>
          {task.dueAt && (
            <span
              className={cn(
                'inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[10px] font-medium tabular-nums',
                overdue
                  ? 'bg-rose-500/12 text-rose-700 dark:text-rose-300'
                  : 'bg-muted text-muted-foreground',
              )}
            >
              <Calendar className="size-3" />
              {task.dueAt.slice(0, 10)}
            </span>
          )}
          {task.sourceSpaceId && task.sourceNodeId && (
            <span className="inline-flex items-center gap-0.5">
              <Link
                href={`/s/${encodeURIComponent(task.sourceSpaceId)}/${encodeURIComponent(task.sourceNodeId)}`}
                onClick={(e) => {
                  e.stopPropagation()
                  if (onOpenSourcePeek && (e.shiftKey || preferSidePeek)) {
                    e.preventDefault()
                    onOpenSourcePeek(task)
                  }
                }}
                className="inline-flex items-center gap-1 rounded-md bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary hover:bg-primary/20"
              >
                <FileText className="size-3" />
                {t('effAi.tasks.openSourceDoc')}
              </Link>
              {onOpenSourcePeek && !isOverlay && (
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation()
                    onOpenSourcePeek(task)
                  }}
                  title={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                  aria-label={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                  className="inline-flex size-5 items-center justify-center rounded-md bg-primary/10 text-primary hover:bg-primary/20 cursor-pointer"
                >
                  <PanelRightOpen className="size-3" />
                </button>
              )}
            </span>
          )}
        </div>

        {task.assigneeIds.length > 0 && (
          <div className="flex -space-x-1.5">
            {task.assigneeIds.slice(0, 3).map((aid) => (
              <Avatar
                key={aid}
                className="size-5 ring-2 ring-card"
                title={getUserDisplayName(aid, usersMap)}
              >
                {usersMap[aid]?.avatar && (
                  <AvatarImage
                    src={resolveApiUrl(usersMap[aid].avatar)}
                    alt={getUserDisplayName(aid, usersMap)}
                  />
                )}
                <AvatarFallback className="text-[9px]">
                  {getUserInitials(aid, usersMap)}
                </AvatarFallback>
              </Avatar>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

function SortableKanbanCard({
  task,
  usersMap,
  onToggleDone,
  onOpenDetail,
  onOpenSourcePeek,
  preferSidePeek,
}: {
  task: CollabTask
  usersMap: Record<string, DirectoryUserCard>
  onToggleDone: (task: CollabTask) => void
  onOpenDetail: (task: CollabTask) => void
  onOpenSourcePeek?: (task: CollabTask) => void
  preferSidePeek?: boolean
}) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: task.taskId,
    data: { taskId: task.taskId },
  })

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
  }

  return (
    <div
      ref={setNodeRef}
      style={style}
      {...attributes}
      {...listeners}
      className={cn('touch-none', isDragging && 'opacity-35')}
      data-testid={`kanban-card-${task.taskId}`}
    >
      <TaskCardContent
        task={task}
        usersMap={usersMap}
        onToggleDone={onToggleDone}
        onOpenDetail={onOpenDetail}
        onOpenSourcePeek={onOpenSourcePeek}
        preferSidePeek={preferSidePeek}
      />
    </div>
  )
}

function KanbanColumn({
  columnId,
  tasks,
  usersMap,
  onToggleDone,
  onOpenDetail,
  onOpenSourcePeek,
  preferSidePeek,
  onQuickAddInColumn,
}: {
  columnId: KanbanColumnId
  tasks: CollabTask[]
  usersMap: Record<string, DirectoryUserCard>
  onToggleDone: (task: CollabTask) => void
  onOpenDetail: (task: CollabTask) => void
  onOpenSourcePeek?: (task: CollabTask) => void
  preferSidePeek?: boolean
  onQuickAddInColumn: (columnId: KanbanColumnId, title: string) => Promise<void>
}) {
  const { t } = useTranslation('kanri')
  const { setNodeRef, isOver } = useDroppable({ id: `col:${columnId}` })
  const [adding, setAdding] = useState(false)
  const [draftTitle, setDraftTitle] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const clean = draftTitle.trim()
    if (!clean || submitting) return
    setSubmitting(true)
    try {
      await onQuickAddInColumn(columnId, clean)
      setDraftTitle('')
      setAdding(false)
    } finally {
      setSubmitting(false)
    }
  }

  const headerDot =
    columnId === 'done'
      ? 'bg-emerald-500'
      : columnId === 'in_progress'
        ? 'bg-blue-500'
        : 'bg-amber-500'

  return (
    <div
      ref={setNodeRef}
      data-testid={`kanban-col-${columnId}`}
      className={cn(
        'flex min-h-[420px] flex-col rounded-2xl border bg-muted/30 p-3 transition-colors',
        isOver && 'border-primary/60 bg-primary/[0.04] ring-1 ring-primary/25',
      )}
    >
      <div className="mb-3 flex items-center justify-between gap-2 px-1">
        <div className="flex items-center gap-2">
          <span className={cn('size-2.5 rounded-full', headerDot)} />
          <h2 className="text-sm font-semibold text-foreground">{t(columnLabelKey(columnId))}</h2>
          <span className="rounded-full bg-background px-2 py-0.5 text-xs font-medium text-muted-foreground tabular-nums">
            {tasks.length}
          </span>
        </div>
        <Button
          variant="ghost"
          size="icon-sm"
          className="size-7"
          onClick={() => setAdding((v) => !v)}
          aria-label={t('effAi.tasks.createBtn')}
        >
          <Plus className="size-4" />
        </Button>
      </div>

      {adding && (
        <form onSubmit={(e) => void handleSubmit(e)} className="mb-2.5 space-y-1.5">
          <Input
            value={draftTitle}
            onChange={(e) => setDraftTitle(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Escape') setAdding(false)
            }}
            placeholder={t('effAi.tasks.quickAddColumnPlaceholder', {
              column: t(columnLabelKey(columnId)),
            })}
            className="h-8 bg-background text-xs"
            autoFocus
          />
          <div className="flex justify-end gap-1.5">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 px-2 text-xs"
              onClick={() => setAdding(false)}
            >
              {t('common.cancel')}
            </Button>
            <Button
              type="submit"
              size="sm"
              className="h-7 px-2.5 text-xs"
              disabled={submitting || !draftTitle.trim()}
            >
              {submitting && <Loader2 className="size-3 animate-spin" />}
              {t('common.create')}
            </Button>
          </div>
        </form>
      )}

      <SortableContext items={tasks.map((tk) => tk.taskId)} strategy={verticalListSortingStrategy}>
        <div className="flex flex-1 flex-col gap-2">
          {tasks.length === 0 ? (
            <div className="flex flex-1 items-center justify-center rounded-xl border border-dashed border-border/70 p-6 text-center text-xs text-muted-foreground">
              {t('effAi.tasks.columnEmpty')}
            </div>
          ) : (
            tasks.map((task) => (
              <SortableKanbanCard
                key={task.taskId}
                task={task}
                usersMap={usersMap}
                onToggleDone={onToggleDone}
                onOpenDetail={onOpenDetail}
                onOpenSourcePeek={onOpenSourcePeek}
                preferSidePeek={preferSidePeek}
              />
            ))
          )}
        </div>
      </SortableContext>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Main TasksCenterView
// ---------------------------------------------------------------------------

export function TasksCenterView() {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { settings, siteConfig } = useBootstrap()
  const sidePeekEnabled = isSidePeekEnabled(siteConfig)
  const preferSidePeek = Boolean((settings as { openInSidePeek?: boolean } | null)?.openInSidePeek)

  const handleOpenTaskSourcePeek = useCallback(
    (task: CollabTask) => {
      if (!task.sourceSpaceId || !task.sourceNodeId) return
      openInSidePeekIfEnabled({
        spaceId: task.sourceSpaceId,
        nodeId: task.sourceNodeId,
        title: task.title,
        siteConfig,
      })
    },
    [siteConfig],
  )

  const [viewMode, setViewMode] = useState<ViewMode>('list')
  const [groupMode, setGroupMode] = useState<ListGroupMode>('status')
  const [scope, setScope] = useState<TaskScopeFilter>('all')
  const [priorityFilter, setPriorityFilter] = useState<string>('all')
  const [searchText, setSearchText] = useState('')

  // Quick-add bar state
  const [newTitle, setNewTitle] = useState('')
  const [newPriority, setNewPriority] = useState<UiTaskPriority>('medium')
  const [newDueDate, setNewDueDate] = useState('')
  const [newAssignees, setNewAssignees] = useState<string[]>([])

  // Local persistence for open -> in_progress distinction (backend stores status: open | done)
  const [inProgressIds, setInProgressIds] = useState<Set<string>>(() => new Set())
  useEffect(() => {
    setInProgressIds(readInProgressIds())
  }, [])

  const updateInProgressSet = useCallback((updater: (prev: Set<string>) => Set<string>) => {
    setInProgressIds((prev) => {
      const next = updater(prev)
      writeInProgressIds(next)
      return next
    })
  }, [])

  // Detail Sheet editing state
  const [editingTask, setEditingTask] = useState<CollabTask | null>(null)
  const [editTitle, setEditTitle] = useState('')
  const [editDesc, setEditDesc] = useState('')
  const [editColumn, setEditColumn] = useState<KanbanColumnId>('todo')
  const [editPriority, setEditPriority] = useState<UiTaskPriority>('medium')
  const [editDueDate, setEditDueDate] = useState('')
  const [editAssignees, setEditAssignees] = useState<string[]>([])

  // Active dragged card
  const [activeDragId, setActiveDragId] = useState<string | null>(null)

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )

  const tasksQueryKey = useMemo(() => ['me', 'tasks', scope], [scope])

  const tasksQ = useQuery({
    queryKey: tasksQueryKey,
    queryFn: ({ signal }) => fetchMyTasks({ scope, status: 'all', signal }),
  })

  // Listen for live Cloud Doc checkbox sync events
  useEffect(() => {
    return realtimeClient.subscribe((msg) => {
      if (msg.type.toLowerCase().includes('task')) {
        void queryClient.invalidateQueries({ queryKey: ['me', 'tasks'] })
      }
    })
  }, [queryClient])

  const tasks = tasksQ.data ?? []

  // Resolve all assignee & creator names in one batch
  const allUserIds = useMemo(() => {
    const ids = new Set<string>(newAssignees)
    for (const tk of tasks) {
      if (tk.creatorAccountId) ids.add(tk.creatorAccountId)
      for (const a of tk.assigneeIds) ids.add(a)
    }
    for (const a of editAssignees) ids.add(a)
    return Array.from(ids).sort()
  }, [tasks, newAssignees, editAssignees])

  const usersQ = useQuery({
    queryKey: ['users', 'resolve', allUserIds],
    queryFn: ({ signal }) => resolveDirectoryUsers(allUserIds, signal),
    enabled: allUserIds.length > 0,
    staleTime: 120_000,
  })
  const usersMap = usersQ.data ?? {}

  const filteredTasks = useMemo(() => {
    const q = searchText.trim().toLowerCase()
    return tasks.filter((tk) => {
      if (priorityFilter !== 'all' && backendPriorityToUi(tk.priority) !== priorityFilter) {
        return false
      }
      if (q) {
        const hay = `${tk.title} ${tk.description || ''}`.toLowerCase()
        if (!hay.includes(q)) return false
      }
      return true
    })
  }, [tasks, priorityFilter, searchText])

  const byColumn = useMemo<Record<KanbanColumnId, CollabTask[]>>(() => {
    const buckets: Record<KanbanColumnId, CollabTask[]> = {
      todo: [],
      in_progress: [],
      done: [],
    }
    for (const tk of filteredTasks) {
      buckets[deriveColumn(tk, inProgressIds)].push(tk)
    }
    return buckets
  }, [filteredTasks, inProgressIds])

  const byDueGroups = useMemo(() => {
    const overdueItems: CollabTask[] = []
    const todayItems: CollabTask[] = []
    const upcomingItems: CollabTask[] = []
    const noneItems: CollabTask[] = []
    const doneItems: CollabTask[] = []
    const todayStart = startOfDay(new Date())

    for (const tk of filteredTasks) {
      if (tk.status === 'done') {
        doneItems.push(tk)
      } else if (!tk.dueAt) {
        noneItems.push(tk)
      } else {
        try {
          const d = parseISO(tk.dueAt)
          if (isToday(d)) todayItems.push(tk)
          else if (isBefore(startOfDay(d), todayStart)) overdueItems.push(tk)
          else upcomingItems.push(tk)
        } catch {
          noneItems.push(tk)
        }
      }
    }

    const groups: Array<{ id: string; label: string; tone?: string; items: CollabTask[] }> = [
      { id: 'overdue', label: t('effAi.tasks.dueOverdue'), tone: 'text-rose-600', items: overdueItems },
      { id: 'today', label: t('effAi.tasks.dueToday'), tone: 'text-amber-600', items: todayItems },
      { id: 'upcoming', label: t('effAi.tasks.dueUpcoming'), items: upcomingItems },
      { id: 'none', label: t('effAi.tasks.dueNone'), items: noneItems },
      { id: 'done', label: t('effAi.tasks.statusDone'), tone: 'text-emerald-600', items: doneItems },
    ]
    return groups.filter((g) => g.items.length > 0)
  }, [filteredTasks, t])

  // Mutations
  const createMut = useMutation({
    mutationFn: (payload: {
      title: string
      priority?: UiTaskPriority
      dueAt?: string
      assigneeIds?: string[]
      targetColumn?: KanbanColumnId
    }) =>
      createCollabTask({
        title: payload.title,
        priority: uiPriorityToBackend(payload.priority ?? 'medium'),
        dueAt: payload.dueAt || undefined,
        assigneeIds: payload.assigneeIds && payload.assigneeIds.length > 0 ? payload.assigneeIds : undefined,
      }),
    onSuccess: async (created, vars) => {
      if (vars.targetColumn === 'in_progress') {
        updateInProgressSet((prev) => {
          const next = new Set(prev)
          next.add(created.taskId)
          return next
        })
      } else if (vars.targetColumn === 'done') {
        try {
          await updateCollabTask(created.taskId, { status: 'done' })
        } catch {
          // ignore secondary status patch error
        }
      }
      toast.success(t('effAi.tasks.createdToast'))
      void queryClient.invalidateQueries({ queryKey: ['me', 'tasks'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const moveColumnOptimistic = useCallback(
    async (task: CollabTask, targetColumn: KanbanColumnId) => {
      const currentCol = deriveColumn(task, inProgressIds)
      if (currentCol === targetColumn) return

      const prevTasks = queryClient.getQueryData<CollabTask[]>(tasksQueryKey)
      const prevInProgress = new Set(inProgressIds)
      const nextBackendStatus = targetColumn === 'done' ? 'done' : 'open'
      const needsBackendPatch = task.status !== nextBackendStatus

      // Optimistic local state + React Query cache update
      updateInProgressSet((prev) => {
        const next = new Set(prev)
        if (targetColumn === 'in_progress') next.add(task.taskId)
        else next.delete(task.taskId)
        return next
      })

      if (needsBackendPatch) {
        queryClient.setQueryData<CollabTask[]>(tasksQueryKey, (old) =>
          (old ?? []).map((item) =>
            item.taskId === task.taskId ? { ...item, status: nextBackendStatus } : item,
          ),
        )
        try {
          await updateCollabTask(task.taskId, { status: nextBackendStatus })
          toast.success(
            nextBackendStatus === 'done'
              ? t('effAi.tasks.completedToast')
              : t('effAi.tasks.movedToast', { column: t(columnLabelKey(targetColumn)) }),
          )
          void queryClient.invalidateQueries({ queryKey: ['me', 'tasks'] })
        } catch (err) {
          // Rollback on failure
          if (prevTasks) queryClient.setQueryData(tasksQueryKey, prevTasks)
          updateInProgressSet(() => prevInProgress)
          toast.error(mapApiError(err).message)
        }
      } else {
        toast.success(t('effAi.tasks.movedToast', { column: t(columnLabelKey(targetColumn)) }))
      }
    },
    [inProgressIds, queryClient, t, tasksQueryKey, updateInProgressSet],
  )

  const handleToggleDone = useCallback(
    (task: CollabTask) => {
      const targetCol: KanbanColumnId = task.status === 'done' ? 'todo' : 'done'
      void moveColumnOptimistic(task, targetCol)
    },
    [moveColumnOptimistic],
  )

  const openDetailSheet = useCallback(
    (task: CollabTask) => {
      setEditingTask(task)
      setEditTitle(task.title)
      setEditDesc(task.description ?? '')
      setEditColumn(deriveColumn(task, inProgressIds))
      setEditPriority(backendPriorityToUi(task.priority))
      setEditDueDate(task.dueAt ? task.dueAt.slice(0, 10) : '')
      setEditAssignees(task.assigneeIds ?? [])
    },
    [inProgressIds],
  )

  const saveEditMut = useMutation({
    mutationFn: async () => {
      if (!editingTask) return
      const nextStatus = editColumn === 'done' ? 'done' : 'open'
      return updateCollabTask(editingTask.taskId, {
        title: editTitle.trim(),
        description: editDesc.trim(),
        status: nextStatus,
        priority: uiPriorityToBackend(editPriority),
        dueAt: editDueDate,
        assigneeIds: editAssignees,
      })
    },
    onSuccess: () => {
      if (editingTask) {
        updateInProgressSet((prev) => {
          const next = new Set(prev)
          if (editColumn === 'in_progress') next.add(editingTask.taskId)
          else next.delete(editingTask.taskId)
          return next
        })
      }
      toast.success(t('effAi.tasks.updatedToast'))
      setEditingTask(null)
      void queryClient.invalidateQueries({ queryKey: ['me', 'tasks'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const deleteMut = useMutation({
    mutationFn: (taskId: string) => deleteCollabTask(taskId),
    onSuccess: (_data, taskId) => {
      updateInProgressSet((prev) => {
        const next = new Set(prev)
        next.delete(taskId)
        return next
      })
      if (editingTask?.taskId === taskId) setEditingTask(null)
      toast.success(t('effAi.tasks.deletedToast'))
      void queryClient.invalidateQueries({ queryKey: ['me', 'tasks'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const handleQuickCreate = (e: FormEvent) => {
    e.preventDefault()
    const clean = newTitle.trim()
    if (!clean || createMut.isPending) return
    createMut.mutate(
      {
        title: clean,
        priority: newPriority,
        dueAt: newDueDate || undefined,
        assigneeIds: newAssignees,
      },
      {
        onSuccess: () => {
          setNewTitle('')
          setNewDueDate('')
          setNewAssignees([])
        },
      },
    )
  }

  // DnD Handlers
  const resolveTargetColumn = (overId: string): KanbanColumnId | null => {
    if (overId.startsWith('col:')) {
      const col = overId.slice(4) as KanbanColumnId
      return COLUMNS.includes(col) ? col : null
    }
    const targetTask = tasks.find((tk) => tk.taskId === overId)
    return targetTask ? deriveColumn(targetTask, inProgressIds) : null
  }

  const handleDragStart = (event: DragStartEvent) => {
    setActiveDragId(String(event.active.id))
  }

  const handleDragOver = (_event: DragOverEvent) => {
    // Visual highlight handled by useDroppable isOver state
  }

  const handleDragEnd = (event: DragEndEvent) => {
    setActiveDragId(null)
    const { active, over } = event
    if (!over) return
    const draggedTask = tasks.find((tk) => tk.taskId === String(active.id))
    if (!draggedTask) return
    const targetColumn = resolveTargetColumn(String(over.id))
    if (!targetColumn) return
    void moveColumnOptimistic(draggedTask, targetColumn)
  }

  const activeDragTask = activeDragId ? tasks.find((tk) => tk.taskId === activeDragId) ?? null : null

  const renderListRow = (task: CollabTask) => {
    const uiPrio = backendPriorityToUi(task.priority)
    const col = deriveColumn(task, inProgressIds)
    const overdue = isTaskOverdue(task)

    return (
      <div
        key={task.taskId}
        className="group flex flex-wrap items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/35"
        data-testid={`task-row-${task.taskId}`}
      >
        <Checkbox
          checked={task.status === 'done'}
          onCheckedChange={() => handleToggleDone(task)}
          aria-label={task.title}
        />

        <button
          type="button"
          onClick={() => openDetailSheet(task)}
          className="min-w-0 flex-1 text-left cursor-pointer"
        >
          <p
            className={cn(
              'truncate text-sm font-medium',
              task.status === 'done' && 'line-through text-muted-foreground',
            )}
          >
            {task.title}
          </p>
          <div className="mt-0.5 flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
            {col === 'in_progress' && (
              <span className="inline-flex items-center gap-1 font-medium text-blue-600 dark:text-blue-400">
                <CircleDot className="size-3" />
                {t('effAi.tasks.statusInProgress')}
              </span>
            )}
            {task.description && <span className="line-clamp-1 max-w-md">{task.description}</span>}
            <span>{formatRelativeTime(task.updatedAt, i18n.language)}</span>
          </div>
        </button>

        <div className="flex shrink-0 flex-wrap items-center gap-2">
          {task.sourceSpaceId && task.sourceNodeId && (
            <span className="inline-flex items-center gap-1">
              <Link
                href={`/s/${encodeURIComponent(task.sourceSpaceId)}/${encodeURIComponent(task.sourceNodeId)}`}
                onClick={(e) => {
                  if (sidePeekEnabled && (e.shiftKey || preferSidePeek)) {
                    e.preventDefault()
                    handleOpenTaskSourcePeek(task)
                  }
                }}
                className="inline-flex h-6 items-center gap-1 rounded-md border border-primary/25 bg-primary/8 px-2 text-[11px] font-medium text-primary hover:bg-primary/15"
              >
                <FileText className="size-3" />
                <span>{t('effAi.tasks.openSourceDoc')}</span>
              </Link>
              {sidePeekEnabled && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  className="size-6 text-primary hover:bg-primary/12"
                  title={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                  aria-label={t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}
                  onClick={() => handleOpenTaskSourcePeek(task)}
                >
                  <PanelRightOpen className="size-3.5" />
                </Button>
              )}
            </span>
          )}

          <span
            className={cn(
              'inline-flex h-6 items-center rounded-md border px-2 text-[11px] font-medium',
              priorityBadgeStyle(uiPrio),
            )}
          >
            {t(priorityLabelKey(uiPrio))}
          </span>

          {task.dueAt && (
            <span
              className={cn(
                'inline-flex h-6 items-center gap-1 rounded-md px-2 text-[11px] tabular-nums',
                overdue
                  ? 'bg-rose-500/12 font-medium text-rose-700 dark:text-rose-300'
                  : 'bg-muted text-muted-foreground',
              )}
            >
              <Calendar className="size-3" />
              {task.dueAt.slice(0, 10)}
            </span>
          )}

          {task.assigneeIds.length > 0 && (
            <div className="flex -space-x-1.5">
              {task.assigneeIds.slice(0, 3).map((aid) => (
                <Avatar
                  key={aid}
                  className="size-6 ring-2 ring-card"
                  title={getUserDisplayName(aid, usersMap)}
                >
                  {usersMap[aid]?.avatar && (
                    <AvatarImage src={usersMap[aid].avatar} alt={getUserDisplayName(aid, usersMap)} />
                  )}
                  <AvatarFallback className="text-[10px]">
                    {getUserInitials(aid, usersMap)}
                  </AvatarFallback>
                </Avatar>
              ))}
            </div>
          )}

          <Button
            variant="ghost"
            size="icon-sm"
            className="size-7 text-muted-foreground opacity-0 transition-opacity hover:text-destructive group-hover:opacity-100 focus-visible:opacity-100"
            onClick={() => deleteMut.mutate(task.taskId)}
            aria-label={t('common.delete')}
          >
            <Trash2 className="size-3.5" />
          </Button>
        </div>
      </div>
    )
  }

  return (
    <div
      className="mx-auto flex max-w-7xl flex-col gap-5 px-4 py-5 sm:px-6 lg:px-8"
      data-testid="tasks-page"
    >
      {/* Header + View Switcher */}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
            <CheckSquare className="size-5 text-primary" />
            <span>{t('effAi.tasks.title')}</span>
          </h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('effAi.tasks.subtitle')}</p>
        </div>

        <div className="inline-flex rounded-xl border bg-muted/50 p-1">
          <button
            type="button"
            onClick={() => setViewMode('list')}
            data-testid="tasks-view-list"
            className={cn(
              'inline-flex h-7 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition-all cursor-pointer',
              viewMode === 'list'
                ? 'bg-background text-foreground shadow-xs'
                : 'text-muted-foreground hover:text-foreground',
            )}
          >
            <List className="size-3.5" />
            <span>{t('effAi.tasks.viewList')}</span>
          </button>
          <button
            type="button"
            onClick={() => setViewMode('kanban')}
            data-testid="tasks-view-kanban"
            className={cn(
              'inline-flex h-7 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition-all cursor-pointer',
              viewMode === 'kanban'
                ? 'bg-background text-foreground shadow-xs'
                : 'text-muted-foreground hover:text-foreground',
            )}
          >
            <Kanban className="size-3.5" />
            <span>{t('effAi.tasks.viewKanban')}</span>
          </button>
        </div>
      </div>

      {/* Quick Create Bar */}
      <form
        onSubmit={handleQuickCreate}
        className="flex flex-wrap items-center gap-2 rounded-2xl border bg-card p-3 shadow-xs"
        data-testid="tasks-quick-create-form"
      >
        <Input
          value={newTitle}
          onChange={(e) => setNewTitle(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return
          }}
          placeholder={t('effAi.tasks.quickAddPlaceholder')}
          className="h-9 min-w-[220px] flex-1"
          data-testid="tasks-quick-add-input"
        />

        <Select value={newPriority} onValueChange={(v) => setNewPriority(v as UiTaskPriority)}>
          <SelectTrigger className="h-9 w-28 text-xs" aria-label={t('effAi.tasks.fieldPriority')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="urgent">{t('effAi.tasks.priorityUrgent')}</SelectItem>
            <SelectItem value="high">{t('effAi.tasks.priorityHigh')}</SelectItem>
            <SelectItem value="medium">{t('effAi.tasks.priorityMedium')}</SelectItem>
            <SelectItem value="low">{t('effAi.tasks.priorityLow')}</SelectItem>
          </SelectContent>
        </Select>

        <Input
          type="date"
          value={newDueDate}
          onChange={(e) => setNewDueDate(e.target.value)}
          aria-label={t('effAi.tasks.fieldDueDate')}
          className="h-9 w-36 text-xs"
        />

        <AssigneePicker
          selectedIds={newAssignees}
          onChange={setNewAssignees}
          usersMap={usersMap}
        />

        <Button
          type="submit"
          size="sm"
          className="h-9 gap-1.5"
          disabled={createMut.isPending || !newTitle.trim()}
          data-testid="tasks-quick-add-submit"
        >
          {createMut.isPending ? (
            <Loader2 className="size-3.5 animate-spin" />
          ) : (
            <Plus className="size-3.5" />
          )}
          <span>{t('effAi.tasks.createBtn')}</span>
        </Button>
      </form>

      {/* Filter & Grouping Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-1.5">
          {(['all', 'assigned', 'created'] as TaskScopeFilter[]).map((sc) => (
            <button
              key={sc}
              type="button"
              onClick={() => setScope(sc)}
              className={cn(
                'h-8 rounded-lg px-3 text-xs font-medium transition-colors cursor-pointer',
                scope === sc
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted/60 text-muted-foreground hover:text-foreground',
              )}
            >
              {sc === 'all'
                ? t('effAi.tasks.scopeAll')
                : sc === 'assigned'
                  ? t('effAi.tasks.scopeAssigned')
                  : t('effAi.tasks.scopeCreated')}
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={searchText}
              onChange={(e) => setSearchText(e.target.value)}
              placeholder={t('effAi.tasks.searchPlaceholder')}
              className="h-8 w-44 pl-8 text-xs"
            />
          </div>

          <Select value={priorityFilter} onValueChange={setPriorityFilter}>
            <SelectTrigger className="h-8 w-32 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('effAi.tasks.filterAllPriorities')}</SelectItem>
              <SelectItem value="urgent">{t('effAi.tasks.priorityUrgent')}</SelectItem>
              <SelectItem value="high">{t('effAi.tasks.priorityHigh')}</SelectItem>
              <SelectItem value="medium">{t('effAi.tasks.priorityMedium')}</SelectItem>
              <SelectItem value="low">{t('effAi.tasks.priorityLow')}</SelectItem>
            </SelectContent>
          </Select>

          {viewMode === 'list' && (
            <Select value={groupMode} onValueChange={(v) => setGroupMode(v as ListGroupMode)}>
              <SelectTrigger className="h-8 w-36 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="status">{t('effAi.tasks.groupByStatus')}</SelectItem>
                <SelectItem value="due">{t('effAi.tasks.groupByDue')}</SelectItem>
              </SelectContent>
            </Select>
          )}
        </div>
      </div>

      {/* Main Content */}
      {tasksQ.isLoading ? (
        <div className="space-y-3">
          <Skeleton className="h-14 w-full rounded-xl" />
          <Skeleton className="h-14 w-full rounded-xl" />
          <Skeleton className="h-14 w-full rounded-xl" />
        </div>
      ) : viewMode === 'kanban' ? (
        <div className="space-y-2">
          <p className="text-xs text-muted-foreground">{t('effAi.tasks.dragHint')}</p>
          <DndContext
            sensors={sensors}
            collisionDetection={closestCorners}
            onDragStart={handleDragStart}
            onDragOver={handleDragOver}
            onDragEnd={handleDragEnd}
          >
            <div className="grid gap-4 lg:grid-cols-3" data-testid="tasks-kanban-board">
              {COLUMNS.map((col) => (
                <KanbanColumn
                  key={col}
                  columnId={col}
                  tasks={byColumn[col]}
                  usersMap={usersMap}
                  onToggleDone={handleToggleDone}
                  onOpenDetail={openDetailSheet}
                  onOpenSourcePeek={sidePeekEnabled ? handleOpenTaskSourcePeek : undefined}
                  preferSidePeek={preferSidePeek}
                  onQuickAddInColumn={async (columnId, title) => {
                    await createMut.mutateAsync({ title, targetColumn: columnId })
                  }}
                />
              ))}
            </div>
            <DragOverlay>
              {activeDragTask ? (
                <TaskCardContent task={activeDragTask} usersMap={usersMap} isOverlay />
              ) : null}
            </DragOverlay>
          </DndContext>
        </div>
      ) : filteredTasks.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-2.5 rounded-2xl border border-dashed py-16 text-center">
          <CheckCircle2 className="size-10 text-primary/40" />
          <p className="text-sm font-semibold text-foreground">{t('effAi.tasks.emptyTitle')}</p>
          <p className="max-w-sm text-xs text-muted-foreground">{t('effAi.tasks.emptyDesc')}</p>
        </div>
      ) : groupMode === 'status' ? (
        <div className="space-y-5" data-testid="tasks-list-view">
          {COLUMNS.map((col) => {
            const items = byColumn[col]
            if (items.length === 0) return null
            return (
              <section key={col} className="space-y-2">
                <div className="flex items-center gap-2 px-1">
                  <span
                    className={cn(
                      'size-2 rounded-full',
                      col === 'done'
                        ? 'bg-emerald-500'
                        : col === 'in_progress'
                          ? 'bg-blue-500'
                          : 'bg-amber-500',
                    )}
                  />
                  <h2 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                    {t(columnLabelKey(col))}
                  </h2>
                  <span className="text-xs text-muted-foreground tabular-nums">
                    ({items.length})
                  </span>
                </div>
                <div className="divide-y rounded-xl border bg-card">
                  {items.map(renderListRow)}
                </div>
              </section>
            )
          })}
        </div>
      ) : (
        <div className="space-y-5" data-testid="tasks-list-view-due">
          {byDueGroups.map((grp) => (
            <section key={grp.id} className="space-y-2">
              <div className="flex items-center gap-2 px-1">
                <Clock className={cn('size-3.5 text-muted-foreground', grp.tone)} />
                <h2 className={cn('text-xs font-semibold uppercase tracking-wide text-muted-foreground', grp.tone)}>
                  {grp.label}
                </h2>
                <span className="text-xs text-muted-foreground tabular-nums">
                  ({grp.items.length})
                </span>
              </div>
              <div className="divide-y rounded-xl border bg-card">
                {grp.items.map(renderListRow)}
              </div>
            </section>
          ))}
        </div>
      )}

      {/* Task Detail Edit Sheet */}
      <Sheet open={editingTask !== null} onOpenChange={(open) => !open && setEditingTask(null)}>
        <SheetContent side="right" className="p-0" data-testid="task-detail-sheet">
          <SheetHeader>
            <SheetTitle>{t('effAi.tasks.detailTitle')}</SheetTitle>
            <SheetDescription>{t('effAi.tasks.detailDesc')}</SheetDescription>
          </SheetHeader>

          {editingTask && (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                if (!editTitle.trim()) return
                saveEditMut.mutate()
              }}
              className="flex flex-1 flex-col overflow-y-auto"
            >
              <div className="flex-1 space-y-4 p-5">
                <div className="space-y-1.5">
                  <Label htmlFor="edit-task-title">{t('effAi.tasks.fieldTitle')}</Label>
                  <Input
                    id="edit-task-title"
                    value={editTitle}
                    onChange={(e) => setEditTitle(e.target.value)}
                    required
                  />
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="edit-task-desc">{t('effAi.tasks.fieldDescription')}</Label>
                  <Textarea
                    id="edit-task-desc"
                    value={editDesc}
                    onChange={(e) => setEditDesc(e.target.value)}
                    rows={4}
                    placeholder={t('effAi.tasks.fieldDescriptionPlaceholder')}
                  />
                </div>

                <div className="grid grid-cols-2 gap-3">
                  <div className="space-y-1.5">
                    <Label>{t('effAi.tasks.fieldStatus')}</Label>
                    <Select
                      value={editColumn}
                      onValueChange={(v) => setEditColumn(v as KanbanColumnId)}
                    >
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="todo">{t('effAi.tasks.statusTodo')}</SelectItem>
                        <SelectItem value="in_progress">
                          {t('effAi.tasks.statusInProgress')}
                        </SelectItem>
                        <SelectItem value="done">{t('effAi.tasks.statusDone')}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>

                  <div className="space-y-1.5">
                    <Label>{t('effAi.tasks.fieldPriority')}</Label>
                    <Select
                      value={editPriority}
                      onValueChange={(v) => setEditPriority(v as UiTaskPriority)}
                    >
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="urgent">{t('effAi.tasks.priorityUrgent')}</SelectItem>
                        <SelectItem value="high">{t('effAi.tasks.priorityHigh')}</SelectItem>
                        <SelectItem value="medium">{t('effAi.tasks.priorityMedium')}</SelectItem>
                        <SelectItem value="low">{t('effAi.tasks.priorityLow')}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="edit-task-due">{t('effAi.tasks.fieldDueDate')}</Label>
                    {editDueDate && (
                      <button
                        type="button"
                        onClick={() => setEditDueDate('')}
                        className="text-xs text-muted-foreground hover:text-foreground cursor-pointer"
                      >
                        {t('effAi.tasks.fieldClearDue')}
                      </button>
                    )}
                  </div>
                  <Input
                    id="edit-task-due"
                    type="date"
                    value={editDueDate}
                    onChange={(e) => setEditDueDate(e.target.value)}
                  />
                </div>

                <div className="space-y-2">
                  <div className="flex items-center justify-between">
                    <Label className="flex items-center gap-1.5">
                      <Users className="size-3.5" />
                      {t('effAi.tasks.fieldAssignees')}
                    </Label>
                    <AssigneePicker
                      selectedIds={editAssignees}
                      onChange={setEditAssignees}
                      usersMap={usersMap}
                    />
                  </div>
                  {editAssignees.length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {editAssignees.map((aid) => (
                        <Badge key={aid} variant="secondary" className="gap-1.5 py-1 pr-1.5">
                          <span>{getUserDisplayName(aid, usersMap)}</span>
                          <button
                            type="button"
                            onClick={() =>
                              setEditAssignees((prev) => prev.filter((id) => id !== aid))
                            }
                            className="rounded hover:bg-muted-foreground/20 cursor-pointer"
                            aria-label={t('common.remove')}
                          >
                            <X className="size-3" />
                          </button>
                        </Badge>
                      ))}
                    </div>
                  )}
                </div>

                {editingTask.sourceSpaceId && editingTask.sourceNodeId && (
                  <div className="rounded-xl border bg-muted/35 p-3">
                    <p className="text-[11px] font-medium text-muted-foreground">
                      {t('effAi.tasks.sourceDocLabel')}
                    </p>
                    <div className="mt-1.5 flex flex-wrap items-center gap-2">
                      {sidePeekEnabled && (
                        <Button
                          type="button"
                          variant="secondary"
                          size="sm"
                          className="h-7 gap-1.5 text-xs"
                          data-testid="task-detail-side-peek"
                          onClick={() => handleOpenTaskSourcePeek(editingTask)}
                        >
                          <PanelRightOpen className="size-3.5" />
                          <span>{t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}</span>
                        </Button>
                      )}
                      <Button variant="link" size="sm" asChild className="h-auto p-0 text-xs">
                        <Link
                          href={`/s/${encodeURIComponent(editingTask.sourceSpaceId)}/${encodeURIComponent(editingTask.sourceNodeId)}`}
                          onClick={(e) => {
                            if (sidePeekEnabled && (e.shiftKey || preferSidePeek)) {
                              e.preventDefault()
                              handleOpenTaskSourcePeek(editingTask)
                            }
                          }}
                        >
                          <FileText className="size-3.5" />
                          <span>{t('effAi.common.openDoc')}</span>
                          <ExternalLink className="size-3" />
                        </Link>
                      </Button>
                    </div>
                  </div>
                )}
              </div>

              <div className="flex items-center justify-between border-t bg-muted/20 px-5 py-3.5">
                <Button
                  type="button"
                  variant="destructive"
                  size="sm"
                  disabled={deleteMut.isPending}
                  onClick={() => deleteMut.mutate(editingTask.taskId)}
                >
                  <Trash2 className="size-3.5" />
                  <span>{t('effAi.tasks.deleteTask')}</span>
                </Button>
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setEditingTask(null)}
                  >
                    {t('common.cancel')}
                  </Button>
                  <Button type="submit" size="sm" disabled={saveEditMut.isPending || !editTitle.trim()}>
                    {saveEditMut.isPending && <Loader2 className="size-3.5 animate-spin" />}
                    <span>{t('effAi.tasks.saveChanges')}</span>
                  </Button>
                </div>
              </div>
            </form>
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}
