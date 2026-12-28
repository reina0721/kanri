'use client'

import { useMemo, useState, type FormEvent } from 'react'
import { Link } from '@/lib/navigation'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  addDays,
  addMonths,
  addWeeks,
  endOfWeek,
  format,
  isSameMonth,
  isToday,
  startOfMonth,
  startOfWeek,
  subMonths,
  subWeeks,
} from 'date-fns'
import { enUS, ja, ko, zhCN, zhTW, type Locale } from 'date-fns/locale'
import {
  AlertCircle,
  Calendar as CalendarIcon,
  CalendarClock,
  CheckCircle2,
  CheckSquare,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  ListTodo,
  Loader2,
  Plus,
  RefreshCw,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError } from '@/lib/api'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
import { Skeleton } from '@/components/ui/skeleton'
import './i18n'
import {
  backendPriorityToUi,
  createCollabTask,
  fetchCalendarEvents,
  fetchEnrichedSpaces,
  fetchMyDueReviews,
  fetchMyTasks,
  markDocumentReviewed,
  uiPriorityToBackend,
  updateCollabTask,
  type CollabTask,
  type ReviewDueItem,
  type UiTaskPriority,
  type WorkspaceCalendarEvent,
} from './api'

type CalendarViewMode = 'month' | 'week' | 'agenda'
type CalendarSource = 'event' | 'task' | 'review'

interface UnifiedCalendarItem {
  id: string
  source: CalendarSource
  dateKey: string // YYYY-MM-DD
  title: string
  spaceId?: string
  spaceName?: string
  nodeId?: string
  startAt: string
  endAt?: string
  status?: string
  overdue?: boolean
  priority?: UiTaskPriority
  rawEvent?: WorkspaceCalendarEvent
  rawTask?: CollabTask
  rawReview?: ReviewDueItem
}

function getDateFnsLocale(lang?: string): Locale {
  const lower = (lang || 'zh-Hans').toLowerCase()
  if (lower.startsWith('zh-hant') || lower.startsWith('zh-tw') || lower.startsWith('zh-hk')) {
    return zhTW
  }
  if (lower.startsWith('zh')) return zhCN
  if (lower.startsWith('ja')) return ja
  if (lower.startsWith('ko')) return ko
  return enUS
}

function toDateKey(raw?: string | null): string | null {
  if (!raw) return null
  if (/^\d{4}-\d{2}-\d{2}/.test(raw)) return raw.slice(0, 10)
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return null
  return format(d, 'yyyy-MM-dd')
}

function pillTone(item: UnifiedCalendarItem): string {
  if (item.source === 'task') {
    if (item.status === 'done') {
      return 'bg-emerald-500/12 text-emerald-700 line-through dark:text-emerald-300'
    }
    if (item.priority === 'urgent') {
      return 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
    }
    return 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
  }
  if (item.source === 'review') {
    return item.overdue
      ? 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
      : 'bg-violet-500/15 text-violet-700 dark:text-violet-300'
  }
  return 'bg-primary/12 text-primary'
}

export function SpaceCalendarView() {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const dfLocale = useMemo(() => getDateFnsLocale(i18n.language), [i18n.language])

  const [viewMode, setViewMode] = useState<CalendarViewMode>('month')
  const [anchorDate, setAnchorDate] = useState<Date>(() => new Date())
  const [spaceFilter, setSpaceFilter] = useState<string>('all')
  const [enabledSources, setEnabledSources] = useState<Record<CalendarSource, boolean>>({
    event: true,
    task: true,
    review: true,
  })

  // Quick-create scheduled task dialog
  const [quickDateKey, setQuickDateKey] = useState<string | null>(null)
  const [quickTitle, setQuickTitle] = useState('')
  const [quickPriority, setQuickPriority] = useState<UiTaskPriority>('medium')

  // Compute exact visible range (always 6x7 = 42 days in month mode)
  const monthGridDays = useMemo(() => {
    const first = startOfMonth(anchorDate)
    const gridStart = startOfWeek(first, { weekStartsOn: 0 })
    return Array.from({ length: 42 }, (_, idx) => addDays(gridStart, idx))
  }, [anchorDate])

  const weekDays = useMemo(() => {
    const start = startOfWeek(anchorDate, { weekStartsOn: 0 })
    return Array.from({ length: 7 }, (_, idx) => addDays(start, idx))
  }, [anchorDate])

  const rangeFrom = useMemo(() => {
    const first = viewMode === 'week' ? weekDays[0] : monthGridDays[0]
    return format(first ?? anchorDate, 'yyyy-MM-dd')
  }, [viewMode, weekDays, monthGridDays, anchorDate])

  const rangeTo = useMemo(() => {
    const last = viewMode === 'week' ? weekDays[6] : monthGridDays[41]
    return format(last ?? anchorDate, 'yyyy-MM-dd')
  }, [viewMode, weekDays, monthGridDays, anchorDate])

  // Fetch accessible spaces for space filter & space names
  const spacesQ = useQuery({
    queryKey: ['spaces', 'enriched'],
    queryFn: ({ signal }) => fetchEnrichedSpaces(signal),
    staleTime: 60_000,
  })
  const spaces = spacesQ.data ?? []
  const spaceNameMap = useMemo(() => {
    const m = new Map<string, string>()
    for (const sp of spaces) m.set(sp.spaceId, sp.name)
    return m
  }, [spaces])

  // Stream 1: Space Calendar Events (Bitable dates / scheduled items)
  const eventsQ = useQuery({
    queryKey: ['calendar', 'events', rangeFrom, rangeTo, spaceFilter],
    queryFn: ({ signal }) =>
      fetchCalendarEvents({
        from: rangeFrom,
        to: rangeTo,
        spaceIds: spaceFilter !== 'all' ? [spaceFilter] : undefined,
        limit: 300,
        signal,
      }),
  })

  // Stream 2: User Tasks with dueAt
  const tasksQ = useQuery({
    queryKey: ['me', 'tasks', 'all'],
    queryFn: ({ signal }) => fetchMyTasks({ scope: 'all', status: 'all', signal }),
  })

  // Stream 3: Document Reviews Due
  const reviewsQ = useQuery({
    queryKey: ['me', 'reviews-due', 90],
    queryFn: ({ signal }) => fetchMyDueReviews(90, signal),
    retry: false,
  })

  // Mutations
  const createTaskMut = useMutation({
    mutationFn: () =>
      createCollabTask({
        title: quickTitle.trim(),
        priority: uiPriorityToBackend(quickPriority),
        dueAt: quickDateKey || undefined,
        sourceSpaceId: spaceFilter !== 'all' ? spaceFilter : undefined,
      }),
    onSuccess: () => {
      toast.success(t('effAi.tasks.createdToast'))
      setQuickTitle('')
      setQuickDateKey(null)
      void queryClient.invalidateQueries({ queryKey: ['me', 'tasks'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const toggleTaskMut = useMutation({
    mutationFn: (task: CollabTask) =>
      updateCollabTask(task.taskId, { status: task.status === 'done' ? 'open' : 'done' }),
    onSuccess: (_data, task) => {
      toast.success(
        task.status === 'done' ? t('effAi.tasks.reopenedToast') : t('effAi.tasks.completedToast'),
      )
      void queryClient.invalidateQueries({ queryKey: ['me', 'tasks'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const markReviewedMut = useMutation({
    mutationFn: (item: ReviewDueItem) => markDocumentReviewed(item.spaceId, item.nodeId),
    onSuccess: (_data, item) => {
      toast.success(t('effAi.calendar.reviewedToast'))
      void queryClient.invalidateQueries({ queryKey: ['me', 'reviews-due'] })
      void queryClient.invalidateQueries({ queryKey: ['node', item.spaceId, item.nodeId] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  // Aggregate & filter all 3 streams
  const unifiedItems = useMemo<UnifiedCalendarItem[]>(() => {
    const out: UnifiedCalendarItem[] = []

    if (enabledSources.event) {
      for (const ev of eventsQ.data ?? []) {
        const dk = toDateKey(ev.startAt)
        if (!dk) continue
        if (spaceFilter !== 'all' && ev.spaceId && ev.spaceId !== spaceFilter) continue
        out.push({
          id: `ev:${ev.eventId}`,
          source: 'event',
          dateKey: dk,
          title: ev.title,
          spaceId: ev.spaceId,
          spaceName: ev.spaceId ? spaceNameMap.get(ev.spaceId) : undefined,
          nodeId: ev.nodeId,
          startAt: ev.startAt,
          endAt: ev.endAt,
          status: ev.status,
          rawEvent: ev,
        })
      }
    }

    if (enabledSources.task) {
      for (const tk of tasksQ.data ?? []) {
        const dk = toDateKey(tk.dueAt)
        if (!dk) continue
        if (spaceFilter !== 'all' && tk.sourceSpaceId !== spaceFilter) continue
        out.push({
          id: `tsk:${tk.taskId}`,
          source: 'task',
          dateKey: dk,
          title: tk.title,
          spaceId: tk.sourceSpaceId,
          spaceName: tk.sourceSpaceId ? spaceNameMap.get(tk.sourceSpaceId) : undefined,
          nodeId: tk.sourceNodeId,
          startAt: tk.dueAt!,
          status: tk.status,
          priority: backendPriorityToUi(tk.priority),
          rawTask: tk,
        })
      }
    }

    if (enabledSources.review) {
      for (const rev of reviewsQ.data ?? []) {
        const dk = toDateKey(rev.nextReviewAt)
        if (!dk) continue
        if (spaceFilter !== 'all' && rev.spaceId !== spaceFilter) continue
        out.push({
          id: `rev:${rev.spaceId}:${rev.nodeId}`,
          source: 'review',
          dateKey: dk,
          title: rev.name,
          spaceId: rev.spaceId,
          spaceName: rev.spaceName || spaceNameMap.get(rev.spaceId),
          nodeId: rev.nodeId,
          startAt: rev.nextReviewAt,
          overdue: rev.overdue,
          rawReview: rev,
        })
      }
    }

    return out.sort((a, b) => a.dateKey.localeCompare(b.dateKey) || a.title.localeCompare(b.title))
  }, [enabledSources, eventsQ.data, tasksQ.data, reviewsQ.data, spaceFilter, spaceNameMap])

  const itemsByDay = useMemo(() => {
    const map = new Map<string, UnifiedCalendarItem[]>()
    for (const item of unifiedItems) {
      const list = map.get(item.dateKey) ?? []
      list.push(item)
      map.set(item.dateKey, list)
    }
    return map
  }, [unifiedItems])

  // Agenda entries grouped chronologically within the active range (plus upcoming)
  const agendaGroups = useMemo(() => {
    const filtered = unifiedItems.filter(
      (it) => it.dateKey >= rangeFrom && it.dateKey <= rangeTo,
    )
    const grouped = new Map<string, UnifiedCalendarItem[]>()
    for (const it of filtered) {
      const list = grouped.get(it.dateKey) ?? []
      list.push(it)
      grouped.set(it.dateKey, list)
    }
    return Array.from(grouped.entries()).sort(([a], [b]) => a.localeCompare(b))
  }, [unifiedItems, rangeFrom, rangeTo])

  const weekdayLabels = useMemo(() => {
    const sunday = new Date(2024, 0, 7) // Known Sunday
    return Array.from({ length: 7 }, (_, i) =>
      format(addDays(sunday, i), 'EEE', { locale: dfLocale }),
    )
  }, [dfLocale])

  const headerTitle = useMemo(() => {
    if (viewMode === 'week') {
      const start = startOfWeek(anchorDate, { weekStartsOn: 0 })
      const end = endOfWeek(anchorDate, { weekStartsOn: 0 })
      return `${format(start, 'yyyy-MM-dd')} – ${format(end, 'MM-dd')}`
    }
    return format(anchorDate, 'yyyy · MMMM', { locale: dfLocale })
  }, [anchorDate, dfLocale, viewMode])

  const handlePrev = () => {
    setAnchorDate((d) => (viewMode === 'week' ? subWeeks(d, 1) : subMonths(d, 1)))
  }
  const handleNext = () => {
    setAnchorDate((d) => (viewMode === 'week' ? addWeeks(d, 1) : addMonths(d, 1)))
  }
  const handleToday = () => setAnchorDate(new Date())

  const toggleSource = (src: CalendarSource) => {
    setEnabledSources((prev) => ({ ...prev, [src]: !prev[src] }))
  }

  const openQuickAdd = (dateKey: string) => {
    setQuickTitle('')
    setQuickPriority('medium')
    setQuickDateKey(dateKey)
  }

  const handleQuickCreateSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!quickTitle.trim() || createTaskMut.isPending) return
    createTaskMut.mutate()
  }

  const renderEventPopover = (item: UnifiedCalendarItem, compact = true) => {
    const docHref =
      item.spaceId && item.nodeId
        ? `/s/${encodeURIComponent(item.spaceId)}/${encodeURIComponent(item.nodeId)}`
        : item.spaceId
          ? `/s/${encodeURIComponent(item.spaceId)}`
          : null

    return (
      <Popover key={item.id}>
        <PopoverTrigger asChild>
          <button
            type="button"
            onClick={(e) => e.stopPropagation()}
            className={cn(
              'flex w-full items-center gap-1 truncate rounded-md px-1.5 text-left font-medium transition-opacity hover:opacity-85 cursor-pointer',
              compact ? 'py-0.5 text-[11px]' : 'py-1.5 text-xs',
              pillTone(item),
            )}
            data-testid={`calendar-pill-${item.id}`}
          >
            {item.source === 'task' ? (
              <CheckSquare className="size-3 shrink-0" />
            ) : item.source === 'review' ? (
              <CalendarClock className="size-3 shrink-0" />
            ) : (
              <CalendarIcon className="size-3 shrink-0" />
            )}
            <span className="truncate">{item.title}</span>
          </button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-80 space-y-3 p-4">
          <div className="space-y-1">
            <div className="flex items-center justify-between gap-2">
              <Badge
                variant={
                  item.source === 'task'
                    ? 'warning'
                    : item.source === 'review'
                      ? item.overdue
                        ? 'destructive'
                        : 'secondary'
                      : 'default'
                }
              >
                {item.source === 'task'
                  ? t('effAi.calendar.kindTask')
                  : item.source === 'review'
                    ? t('effAi.calendar.kindReview')
                    : t('effAi.calendar.kindEvent')}
              </Badge>
              <span className="text-xs text-muted-foreground tabular-nums">{item.dateKey}</span>
            </div>
            <p className="pt-1 text-sm font-semibold leading-snug text-foreground">{item.title}</p>
            {item.spaceName && (
              <p className="text-xs text-muted-foreground">{item.spaceName}</p>
            )}
            {item.overdue && (
              <p className="inline-flex items-center gap-1 text-xs font-medium text-destructive">
                <AlertCircle className="size-3.5" />
                {t('effAi.common.overdue')}
              </p>
            )}
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
            <div className="flex items-center gap-1.5">
              {item.rawTask && (
                <Button
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 text-xs"
                  disabled={toggleTaskMut.isPending}
                  onClick={() => toggleTaskMut.mutate(item.rawTask!)}
                >
                  <CheckCircle2 className="size-3.5 text-emerald-600" />
                  <span>
                    {item.rawTask.status === 'done'
                      ? t('effAi.calendar.reopenTask')
                      : t('effAi.calendar.markTaskDone')}
                  </span>
                </Button>
              )}
              {item.rawReview && (
                <Button
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 text-xs"
                  disabled={markReviewedMut.isPending}
                  onClick={() => markReviewedMut.mutate(item.rawReview!)}
                >
                  <CheckCircle2 className="size-3.5 text-emerald-600" />
                  <span>{t('effAi.calendar.markDocReviewed')}</span>
                </Button>
              )}
            </div>

            {docHref && (
              <Button size="sm" asChild className="h-7 gap-1 text-xs">
                <Link href={docHref}>
                  <span>{t('effAi.calendar.openLinkedDoc')}</span>
                  <ExternalLink className="size-3" />
                </Link>
              </Button>
            )}
          </div>
        </PopoverContent>
      </Popover>
    )
  }

  const isLoading = eventsQ.isLoading && tasksQ.isLoading && reviewsQ.isLoading
  const isFetching = eventsQ.isFetching || tasksQ.isFetching || reviewsQ.isFetching

  return (
    <div
      className="mx-auto flex max-w-7xl flex-col gap-4 px-4 py-5 sm:px-6 lg:px-8"
      data-testid="calendar-page"
    >
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
            <CalendarIcon className="size-5 text-primary" />
            <span>{t('effAi.calendar.title')}</span>
          </h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('effAi.calendar.subtitle')}</p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Select value={spaceFilter} onValueChange={setSpaceFilter}>
            <SelectTrigger className="h-8 w-44 text-xs" aria-label={t('effAi.common.selectSpace')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('effAi.common.allSpaces')}</SelectItem>
              {spaces.map((sp) => (
                <SelectItem key={sp.spaceId} value={sp.spaceId}>
                  {sp.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <div className="inline-flex rounded-xl border bg-muted/50 p-1">
            {(['month', 'week', 'agenda'] as CalendarViewMode[]).map((mode) => (
              <button
                key={mode}
                type="button"
                onClick={() => setViewMode(mode)}
                data-testid={`calendar-view-${mode}`}
                className={cn(
                  'h-7 rounded-lg px-2.5 text-xs font-medium transition-all cursor-pointer',
                  viewMode === mode
                    ? 'bg-background text-foreground shadow-xs'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {mode === 'month'
                  ? t('effAi.calendar.viewMonth')
                  : mode === 'week'
                    ? t('effAi.calendar.viewWeek')
                    : t('effAi.calendar.viewAgenda')}
              </button>
            ))}
          </div>
        </div>
      </div>

      {/* Navigation & Source Filter Strip */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-card px-3.5 py-2.5">
        <div className="flex items-center gap-1.5">
          <Button
            variant="outline"
            size="icon-sm"
            onClick={handlePrev}
            aria-label={t('effAi.calendar.prev')}
          >
            <ChevronLeft className="size-4" />
          </Button>
          <Button variant="outline" size="sm" className="h-8 text-xs" onClick={handleToday}>
            {t('effAi.calendar.today')}
          </Button>
          <Button
            variant="outline"
            size="icon-sm"
            onClick={handleNext}
            aria-label={t('effAi.calendar.next')}
          >
            <ChevronRight className="size-4" />
          </Button>
          <h2 className="ml-2 text-sm font-semibold tabular-nums text-foreground">
            {headerTitle}
          </h2>
          {isFetching && <RefreshCw className="ml-1 size-3.5 animate-spin text-muted-foreground" />}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {(
            [
              { id: 'event', label: t('effAi.calendar.sourceEvent'), dot: 'bg-primary' },
              { id: 'task', label: t('effAi.calendar.sourceTask'), dot: 'bg-amber-500' },
              { id: 'review', label: t('effAi.calendar.sourceReview'), dot: 'bg-violet-500' },
            ] as Array<{ id: CalendarSource; label: string; dot: string }>
          ).map((src) => {
            const on = enabledSources[src.id]
            return (
              <button
                key={src.id}
                type="button"
                onClick={() => toggleSource(src.id)}
                className={cn(
                  'inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium transition-all cursor-pointer',
                  on
                    ? 'border-border bg-background text-foreground shadow-xs'
                    : 'border-transparent bg-muted/50 text-muted-foreground opacity-60',
                )}
              >
                <span className={cn('size-2 rounded-full', src.dot)} />
                <span>{src.label}</span>
              </button>
            )
          })}
        </div>
      </div>

      {/* Main Calendar Canvas */}
      {isLoading ? (
        <Skeleton className="h-[540px] w-full rounded-2xl" />
      ) : viewMode === 'month' ? (
        <div
          className="overflow-hidden rounded-2xl border bg-card shadow-xs"
          data-testid="calendar-month-grid"
        >
          {/* Localized 7-day Weekday Header */}
          <div className="grid grid-cols-7 border-b bg-muted/35 text-center text-xs font-semibold text-muted-foreground">
            {weekdayLabels.map((lbl, idx) => (
              <div key={idx} className="py-2.5">
                {lbl}
              </div>
            ))}
          </div>

          {/* 6x7 Calendar Matrix */}
          <div className="grid grid-cols-7 divide-x divide-y">
            {monthGridDays.map((day) => {
              const dk = format(day, 'yyyy-MM-dd')
              const inMonth = isSameMonth(day, anchorDate)
              const today = isToday(day)
              const dayItems = itemsByDay.get(dk) ?? []

              return (
                <div
                  key={dk}
                  onClick={() => openQuickAdd(dk)}
                  className={cn(
                    'group relative flex min-h-[108px] flex-col p-1.5 transition-colors hover:bg-muted/25 cursor-pointer sm:min-h-[120px] sm:p-2',
                    !inMonth && 'bg-muted/20 text-muted-foreground/60',
                  )}
                  data-testid={`calendar-cell-${dk}`}
                >
                  <div className="mb-1 flex items-center justify-between">
                    <span
                      className={cn(
                        'inline-flex size-6 items-center justify-center rounded-full text-xs font-medium tabular-nums',
                        today
                          ? 'bg-primary font-semibold text-primary-foreground'
                          : inMonth
                            ? 'text-foreground'
                            : 'text-muted-foreground',
                      )}
                    >
                      {format(day, 'd')}
                    </span>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation()
                        openQuickAdd(dk)
                      }}
                      title={t('effAi.calendar.quickAddHint')}
                      aria-label={t('effAi.calendar.quickAddTitle', { date: dk })}
                      className="flex size-5 items-center justify-center rounded text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-foreground group-hover:opacity-100 focus-visible:opacity-100 cursor-pointer"
                    >
                      <Plus className="size-3.5" />
                    </button>
                  </div>

                  <div className="flex flex-1 flex-col gap-1">
                    {dayItems.slice(0, 3).map((item) => renderEventPopover(item, true))}
                    {dayItems.length > 3 && (
                      <Popover>
                        <PopoverTrigger asChild>
                          <button
                            type="button"
                            onClick={(e) => e.stopPropagation()}
                            className="w-fit rounded px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground hover:bg-muted hover:text-foreground cursor-pointer"
                          >
                            {t('effAi.calendar.moreCount', { count: dayItems.length - 3 })}
                          </button>
                        </PopoverTrigger>
                        <PopoverContent align="start" className="w-72 space-y-1.5 p-3">
                          <p className="mb-1 text-xs font-semibold tabular-nums">{dk}</p>
                          {dayItems.map((it) => renderEventPopover(it, false))}
                        </PopoverContent>
                      </Popover>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      ) : viewMode === 'week' ? (
        <div
          className="grid gap-3 md:grid-cols-7"
          data-testid="calendar-week-grid"
        >
          {weekDays.map((day) => {
            const dk = format(day, 'yyyy-MM-dd')
            const today = isToday(day)
            const dayItems = itemsByDay.get(dk) ?? []

            return (
              <div
                key={dk}
                className={cn(
                  'flex min-h-[380px] flex-col rounded-2xl border bg-card p-3',
                  today && 'border-primary/50 ring-1 ring-primary/20',
                )}
              >
                <div className="mb-3 flex items-center justify-between border-b pb-2">
                  <div>
                    <p className="text-[11px] font-medium uppercase text-muted-foreground">
                      {format(day, 'EEE', { locale: dfLocale })}
                    </p>
                    <p
                      className={cn(
                        'text-lg font-semibold tabular-nums',
                        today ? 'text-primary' : 'text-foreground',
                      )}
                    >
                      {format(day, 'd')}
                    </p>
                  </div>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="size-7"
                    onClick={() => openQuickAdd(dk)}
                    aria-label={t('effAi.calendar.quickAddTitle', { date: dk })}
                  >
                    <Plus className="size-4" />
                  </Button>
                </div>

                <div className="flex flex-1 flex-col gap-1.5">
                  {dayItems.length === 0 ? (
                    <p className="py-6 text-center text-[11px] text-muted-foreground">
                      {t('effAi.calendar.noDayItems')}
                    </p>
                  ) : (
                    dayItems.map((item) => renderEventPopover(item, false))
                  )}
                </div>
              </div>
            )
          })}
        </div>
      ) : (
        <div className="space-y-4" data-testid="calendar-agenda-list">
          {agendaGroups.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2 rounded-2xl border border-dashed py-16 text-center">
              <ListTodo className="size-9 text-primary/40" />
              <p className="text-sm font-semibold">{t('effAi.calendar.noAgendaTitle')}</p>
              <p className="max-w-sm text-xs text-muted-foreground">
                {t('effAi.calendar.noAgendaDesc')}
              </p>
            </div>
          ) : (
            agendaGroups.map(([dk, list]) => {
              const dateObj = new Date(`${dk}T00:00:00`)
              const today = isToday(dateObj)
              return (
                <section key={dk} className="overflow-hidden rounded-xl border bg-card">
                  <div
                    className={cn(
                      'flex items-center justify-between border-b px-4 py-2.5',
                      today ? 'bg-primary/[0.06]' : 'bg-muted/30',
                    )}
                  >
                    <div className="flex items-center gap-2">
                      <span className="text-sm font-semibold tabular-nums">{dk}</span>
                      <span className="text-xs text-muted-foreground">
                        {format(dateObj, 'EEEE', { locale: dfLocale })}
                      </span>
                      {today && <Badge variant="default">{t('effAi.calendar.today')}</Badge>}
                    </div>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="h-7 gap-1 text-xs"
                      onClick={() => openQuickAdd(dk)}
                    >
                      <Plus className="size-3.5" />
                      <span>{t('effAi.calendar.quickAddHint')}</span>
                    </Button>
                  </div>
                  <div className="divide-y">
                    {list.map((item) => {
                      const docHref =
                        item.spaceId && item.nodeId
                          ? `/s/${encodeURIComponent(item.spaceId)}/${encodeURIComponent(item.nodeId)}`
                          : null
                      return (
                        <div
                          key={item.id}
                          className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm"
                        >
                          <div className="flex min-w-0 flex-1 items-center gap-2.5">
                            <span
                              className={cn(
                                'inline-flex shrink-0 items-center rounded-md px-2 py-0.5 text-[11px] font-medium',
                                pillTone(item),
                              )}
                            >
                              {item.source === 'task'
                                ? t('effAi.calendar.kindTask')
                                : item.source === 'review'
                                  ? t('effAi.calendar.kindReview')
                                  : t('effAi.calendar.kindEvent')}
                            </span>
                            <div className="min-w-0">
                              <p
                                className={cn(
                                  'truncate font-medium',
                                  item.status === 'done' && 'line-through text-muted-foreground',
                                )}
                              >
                                {item.title}
                              </p>
                              {item.spaceName && (
                                <p className="text-xs text-muted-foreground">{item.spaceName}</p>
                              )}
                            </div>
                          </div>
                          <div className="flex shrink-0 items-center gap-1.5">
                            {item.rawTask && (
                              <Button
                                size="sm"
                                variant="outline"
                                className="h-7 text-xs"
                                disabled={toggleTaskMut.isPending}
                                onClick={() => toggleTaskMut.mutate(item.rawTask!)}
                              >
                                {item.rawTask.status === 'done'
                                  ? t('effAi.calendar.reopenTask')
                                  : t('effAi.calendar.markTaskDone')}
                              </Button>
                            )}
                            {item.rawReview && (
                              <Button
                                size="sm"
                                variant="outline"
                                className="h-7 text-xs"
                                disabled={markReviewedMut.isPending}
                                onClick={() => markReviewedMut.mutate(item.rawReview!)}
                              >
                                {t('effAi.calendar.markDocReviewed')}
                              </Button>
                            )}
                            {docHref && (
                              <Button size="sm" variant="ghost" asChild className="h-7 text-xs">
                                <Link href={docHref}>
                                  <span>{t('effAi.common.openDoc')}</span>
                                  <ExternalLink className="size-3" />
                                </Link>
                              </Button>
                            )}
                          </div>
                        </div>
                      )
                    })}
                  </div>
                </section>
              )
            })
          )}
        </div>
      )}

      {/* Quick-Create Scheduled Task Dialog */}
      <Dialog open={quickDateKey !== null} onOpenChange={(open) => !open && setQuickDateKey(null)}>
        <DialogContent className="sm:max-w-sm" data-testid="calendar-quick-add-dialog">
          <DialogHeader>
            <DialogTitle>
              {t('effAi.calendar.quickAddTitle', { date: quickDateKey ?? '' })}
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={handleQuickCreateSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="cal-quick-title">{t('effAi.tasks.fieldTitle')}</Label>
              <Input
                id="cal-quick-title"
                value={quickTitle}
                onChange={(e) => setQuickTitle(e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return
                }}
                placeholder={t('effAi.calendar.quickAddPlaceholder')}
                autoFocus
                required
              />
            </div>

            <div className="space-y-1.5">
              <Label>{t('effAi.tasks.fieldPriority')}</Label>
              <Select
                value={quickPriority}
                onValueChange={(v) => setQuickPriority(v as UiTaskPriority)}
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

            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setQuickDateKey(null)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={createTaskMut.isPending || !quickTitle.trim()}>
                {createTaskMut.isPending && <Loader2 className="size-3.5 animate-spin" />}
                <span>{t('effAi.calendar.quickAddBtn')}</span>
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
