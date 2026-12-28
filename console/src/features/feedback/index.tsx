import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  Filter,
  Inbox,
  Loader2,
  MessageSquarePlus,
  RefreshCw,
  Search,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { useAuthStore } from '@/stores/auth-store'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { FeedbackDetailSheet } from './feedback-detail-sheet'

const STATUS_BADGE: Record<string, string> = {
  open: 'bg-blue-500/15 text-blue-700 dark:text-blue-300',
  triaging: 'bg-violet-500/15 text-violet-700 dark:text-violet-300',
  in_progress: 'bg-amber-500/15 text-amber-800 dark:text-amber-300',
  resolved: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
  closed: 'bg-muted text-muted-foreground',
  wont_fix: 'bg-muted text-muted-foreground',
}

const PRIORITY_BADGE: Record<string, string> = {
  urgent: 'bg-destructive/15 text-destructive',
  high: 'bg-orange-500/15 text-orange-700 dark:text-orange-300',
  medium: 'bg-secondary text-secondary-foreground',
  low: 'bg-muted text-muted-foreground',
}

interface FeedbackPageProps {
  initialStatus?: string
  initialCategory?: string
  initialPriority?: string
  initialSearch?: string
  initialFeedbackId?: string
  onUrlStateChange?: (patch: {
    status?: string
    category?: string
    priority?: string
    q?: string
    feedbackId?: string
  }) => void
}

export function FeedbackPage({
  initialStatus = '',
  initialCategory = '',
  initialPriority = '',
  initialSearch = '',
  initialFeedbackId,
  onUrlStateChange,
}: FeedbackPageProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) => s.hasPermission('admin.feedback.write'))

  const [status, setStatusState] = useState(initialStatus)
  const [category, setCategoryState] = useState(initialCategory)
  const [priority, setPriorityState] = useState(initialPriority)
  const [search, setSearchState] = useState(initialSearch)
  const [sortBy, setSortBy] = useState<'createdAt' | 'updatedAt' | 'priority'>('createdAt')
  const [page, setPage] = useState(1)
  const [selectedIds, setSelectedIds] = useState<string[]>([])
  const [activeId, setActiveIdState] = useState<string | null>(initialFeedbackId ?? null)
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false)
  const [prevInitialStatus, setPrevInitialStatus] = useState(initialStatus)
  const [prevInitialCategory, setPrevInitialCategory] = useState(initialCategory)
  const [prevInitialPriority, setPrevInitialPriority] = useState(initialPriority)
  const [prevInitialSearch, setPrevInitialSearch] = useState(initialSearch)
  const [prevInitialFeedbackId, setPrevInitialFeedbackId] = useState(initialFeedbackId)

  if (prevInitialStatus !== initialStatus) {
    setPrevInitialStatus(initialStatus)
    setStatusState(initialStatus)
  }
  if (prevInitialCategory !== initialCategory) {
    setPrevInitialCategory(initialCategory)
    setCategoryState(initialCategory)
  }
  if (prevInitialPriority !== initialPriority) {
    setPrevInitialPriority(initialPriority)
    setPriorityState(initialPriority)
  }
  if (prevInitialSearch !== initialSearch) {
    setPrevInitialSearch(initialSearch)
    setSearchState(initialSearch)
  }
  if (prevInitialFeedbackId !== initialFeedbackId) {
    setPrevInitialFeedbackId(initialFeedbackId)
    setActiveIdState(initialFeedbackId ?? null)
  }

  const setStatus = (next: string) => {
    setStatusState(next)
    setPage(1)
    onUrlStateChange?.({ status: next || undefined })
  }
  const setCategory = (next: string) => {
    setCategoryState(next)
    setPage(1)
    onUrlStateChange?.({ category: next || undefined })
  }
  const setPriority = (next: string) => {
    setPriorityState(next)
    setPage(1)
    onUrlStateChange?.({ priority: next || undefined })
  }
  const setSearch = (next: string) => {
    setSearchState(next)
    setPage(1)
    onUrlStateChange?.({ q: next.trim() || undefined })
  }
  const setActiveId = (next: string | null) => {
    setActiveIdState(next)
    onUrlStateChange?.({ feedbackId: next || undefined })
  }

  const debouncedSearch = useDebouncedValue(search, 250)

  const summaryQ = useQuery({
    queryKey: ['admin-feedback-summary'],
    queryFn: adminAPI.getAdminFeedbackSummary,
  })

  const listQ = useQuery({
    queryKey: ['admin-feedback-list', status, category, priority, debouncedSearch, sortBy, page],
    queryFn: () =>
      adminAPI.listAdminFeedback({
        status: status || undefined,
        category: category || undefined,
        priority: priority || undefined,
        q: debouncedSearch || undefined,
        sortBy,
        sortOrder: 'desc',
        page,
        pageSize: 20,
      }),
  })

  const items = listQ.data?.items ?? []
  const total = listQ.data?.total ?? 0
  const hasMore = Boolean(listQ.data?.page?.hasMore)

  const refreshAll = () => {
    void qc.invalidateQueries({ queryKey: ['admin-feedback-list'] })
    void qc.invalidateQueries({ queryKey: ['admin-feedback-summary'] })
    void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
  }

  const bulkMut = useMutation({
    mutationFn: adminAPI.bulkUpdateAdminFeedback,
    onSuccess: (res) => {
      setSelectedIds([])
      setBulkDeleteOpen(false)
      refreshAll()
      toast.success(t('feedback.bulkUpdatedToast', { count: res.affected }))
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const allSelected = items.length > 0 && items.every((it) => selectedIds.includes(it.feedbackId))

  const toggleSelectAll = () => {
    if (allSelected) {
      setSelectedIds([])
    } else {
      setSelectedIds(items.map((it) => it.feedbackId))
    }
  }

  const toggleOne = (id: string) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  const summary = summaryQ.data

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-5'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div>
            <h1 className='flex items-center gap-2 text-2xl font-bold tracking-tight'>
              <MessageSquarePlus className='size-6 text-primary' />
              <span>{t('feedback.title')}</span>
            </h1>
            <p className='text-sm text-muted-foreground'>{t('feedback.subtitle')}</p>
          </div>
          <Button
            type='button'
            variant='outline'
            size='sm'
            className='gap-1.5'
            onClick={refreshAll}
            data-testid='feedback-refresh-btn'
          >
            <RefreshCw className={`size-3.5 ${listQ.isFetching ? 'animate-spin' : ''}`} />
            <span>{t('common.refresh')}</span>
          </Button>
        </div>

        {/* Summary KPI Strip */}
        <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-5'>
          <Card
            className={`cursor-pointer transition-colors hover:border-primary/50 ${status === 'open' ? 'border-primary ring-1 ring-primary/30' : ''}`}
            onClick={() => setStatus('open')}
            data-testid='feedback-kpi-card-open'
          >
            <CardContent className='flex items-center justify-between p-4'>
              <div>
                <p className='text-xs text-muted-foreground'>{t('feedback.kpiOpen')}</p>
                <p className='text-2xl font-bold tabular-nums' data-testid='feedback-kpi-open'>
                  {summaryQ.isError || summaryQ.isPending ? '—' : (summary?.open ?? '—')}
                </p>
              </div>
              <Inbox className='size-5 text-blue-600' />
            </CardContent>
          </Card>

          <Card
            className={`cursor-pointer transition-colors hover:border-primary/50 ${status === 'triaging' ? 'border-primary ring-1 ring-primary/30' : ''}`}
            onClick={() => setStatus('triaging')}
            data-testid='feedback-kpi-card-triaging'
          >
            <CardContent className='flex items-center justify-between p-4'>
              <div>
                <p className='text-xs text-muted-foreground'>{t('feedback.statuses.triaging')}</p>
                <p className='text-2xl font-bold tabular-nums' data-testid='feedback-kpi-triaging'>
                  {summaryQ.isError || summaryQ.isPending ? '—' : (summary?.triaging ?? '—')}
                </p>
              </div>
              <Filter className='size-5 text-violet-600' />
            </CardContent>
          </Card>

          <Card
            className={`cursor-pointer transition-colors hover:border-primary/50 ${status === 'in_progress' ? 'border-primary ring-1 ring-primary/30' : ''}`}
            onClick={() => setStatus('in_progress')}
            data-testid='feedback-kpi-card-in-progress'
          >
            <CardContent className='flex items-center justify-between p-4'>
              <div>
                <p className='text-xs text-muted-foreground'>{t('feedback.kpiInProgress')}</p>
                <p className='text-2xl font-bold tabular-nums' data-testid='feedback-kpi-in-progress'>
                  {summaryQ.isError || summaryQ.isPending ? '—' : (summary?.inProgress ?? '—')}
                </p>
              </div>
              <Clock className='size-5 text-amber-600' />
            </CardContent>
          </Card>

          <Card
            className={`cursor-pointer transition-colors hover:border-primary/50 ${status === 'resolved' ? 'border-primary ring-1 ring-primary/30' : ''}`}
            onClick={() => setStatus('resolved')}
            data-testid='feedback-kpi-card-resolved'
          >
            <CardContent className='flex items-center justify-between p-4'>
              <div>
                <p className='text-xs text-muted-foreground'>{t('feedback.kpiResolved')}</p>
                <p className='text-2xl font-bold tabular-nums' data-testid='feedback-kpi-resolved'>
                  {summaryQ.isError || summaryQ.isPending ? '—' : (summary?.resolved ?? '—')}
                </p>
              </div>
              <CheckCircle2 className='size-5 text-emerald-600' />
            </CardContent>
          </Card>

          <Card
            className={`cursor-pointer transition-colors hover:border-primary/50 ${status === '' ? 'border-primary ring-1 ring-primary/30' : ''}`}
            onClick={() => setStatus('')}
            data-testid='feedback-kpi-card-total'
          >
            <CardContent className='flex items-center justify-between p-4'>
              <div>
                <p className='text-xs text-muted-foreground'>{t('feedback.kpiTotal')}</p>
                <p className='text-2xl font-bold tabular-nums' data-testid='feedback-kpi-total'>
                  {summaryQ.isError || summaryQ.isPending ? '—' : (summary?.total ?? '—')}
                </p>
              </div>
              <MessageSquarePlus className='size-5 text-primary' />
            </CardContent>
          </Card>
        </div>

        {/* Filter & Search Toolbar */}
        <div className='flex flex-wrap items-center gap-2'>
          <div className='relative min-w-[220px] flex-1'>
            <Search className='pointer-events-none absolute left-2.5 top-2.5 size-4 text-muted-foreground' />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t('feedback.searchPlaceholder')}
              className='h-9 pl-8 text-xs'
              data-testid='feedback-search-input'
            />
          </div>

          <select
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            className='h-9 rounded-md border border-input bg-background px-2.5 text-xs'
            data-testid='feedback-status-filter'
          >
            <option value=''>{t('feedback.allStatuses')}</option>
            {(['open', 'triaging', 'in_progress', 'resolved', 'closed', 'wont_fix'] as const).map(
              (st) => (
                <option key={st} value={st}>
                  {t(`feedback.statuses.${st}`)}
                </option>
              ),
            )}
          </select>

          <select
            value={category}
            onChange={(e) => setCategory(e.target.value)}
            className='h-9 rounded-md border border-input bg-background px-2.5 text-xs'
            data-testid='feedback-category-filter'
          >
            <option value=''>{t('feedback.allCategories')}</option>
            {(['bug', 'feature', 'ux', 'performance', 'security', 'other'] as const).map((cat) => (
              <option key={cat} value={cat}>
                {t(`feedback.categories.${cat}`)}
              </option>
            ))}
          </select>

          <select
            value={priority}
            onChange={(e) => setPriority(e.target.value)}
            className='h-9 rounded-md border border-input bg-background px-2.5 text-xs'
            data-testid='feedback-priority-filter'
          >
            <option value=''>{t('feedback.allPriorities')}</option>
            {(['urgent', 'high', 'medium', 'low'] as const).map((pr) => (
              <option key={pr} value={pr}>
                {t(`feedback.priorities.${pr}`)}
              </option>
            ))}
          </select>

          <select
            value={sortBy}
            onChange={(e) => setSortBy(e.target.value as 'createdAt' | 'updatedAt' | 'priority')}
            className='h-9 rounded-md border border-input bg-background px-2.5 text-xs'
          >
            <option value='createdAt'>{t('feedback.sortCreated')}</option>
            <option value='updatedAt'>{t('feedback.sortUpdated')}</option>
            <option value='priority'>{t('feedback.sortPriority')}</option>
          </select>

          {(status || category || priority || search.trim()) && (
            <Button
              type='button'
              size='sm'
              variant='ghost'
              className='h-9 text-xs'
              onClick={() => {
                setStatusState('')
                setCategoryState('')
                setPriorityState('')
                setSearchState('')
                setPage(1)
                onUrlStateChange?.({
                  status: undefined,
                  category: undefined,
                  priority: undefined,
                  q: undefined,
                })
              }}
              data-testid='feedback-reset-filters-btn'
            >
              {t('shares.resetFilters')}
            </Button>
          )}
        </div>

        {/* Bulk Action Bar */}
        {canWrite && selectedIds.length > 0 && (
          <div
            className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/30 bg-primary/5 px-3 py-2 text-xs'
            data-testid='feedback-bulk-bar'
          >
            <span className='font-medium'>
              {t('feedback.selectedCount', { count: selectedIds.length })}
            </span>
            <div className='flex flex-wrap items-center gap-1.5'>
              <Button
                type='button'
                size='sm'
                variant='outline'
                className='h-7 text-xs'
                disabled={bulkMut.isPending}
                onClick={() =>
                  bulkMut.mutate({
                    feedbackIds: selectedIds,
                    action: 'update',
                    status: 'in_progress',
                  })
                }
              >
                {t('feedback.statuses.in_progress')}
              </Button>
              <Button
                type='button'
                size='sm'
                variant='outline'
                className='h-7 text-xs'
                disabled={bulkMut.isPending}
                onClick={() =>
                  bulkMut.mutate({
                    feedbackIds: selectedIds,
                    action: 'update',
                    status: 'resolved',
                  })
                }
              >
                {t('feedback.statuses.resolved')}
              </Button>
              <Button
                type='button'
                size='sm'
                variant='destructive'
                className='h-7 gap-1 text-xs'
                disabled={bulkMut.isPending}
                onClick={() => setBulkDeleteOpen(true)}
              >
                <Trash2 className='size-3' />
                <span>{t('common.delete')}</span>
              </Button>
            </div>
          </div>
        )}

        {/* Error Banner */}
        {listQ.isError && (
          <div
            className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-4 py-3 text-xs text-destructive'
            data-testid='feedback-list-error'
          >
            <div className='flex items-center gap-2'>
              <AlertTriangle className='size-4 shrink-0' />
              <span>{parseAdminError(listQ.error).message}</span>
            </div>
            <Button
              type='button'
              size='sm'
              variant='outline'
              className='h-7 text-xs'
              onClick={() => void listQ.refetch()}
              data-testid='feedback-list-retry-btn'
            >
              <RefreshCw className='mr-1 size-3' />
              {t('common.refresh')}
            </Button>
          </div>
        )}

        {/* Table */}
        <div className='rounded-lg border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                {canWrite && (
                  <TableHead className='w-10'>
                    <Checkbox
                      checked={allSelected}
                      onCheckedChange={toggleSelectAll}
                      aria-label={t('common.selectAll')}
                    />
                  </TableHead>
                )}
                <TableHead className='w-24'>{t('feedback.colTicket')}</TableHead>
                <TableHead>{t('feedback.colTitle')}</TableHead>
                <TableHead>{t('feedback.colCategory')}</TableHead>
                <TableHead>{t('feedback.colPriority')}</TableHead>
                <TableHead>{t('feedback.colStatus')}</TableHead>
                <TableHead>{t('feedback.colReporter')}</TableHead>
                <TableHead className='text-right'>{t('feedback.colCreated')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {listQ.isPending ? (
                <TableRow>
                  <TableCell colSpan={canWrite ? 8 : 7} className='py-10 text-center'>
                    <Loader2 className='mx-auto size-5 animate-spin text-muted-foreground' />
                  </TableCell>
                </TableRow>
              ) : items.length === 0 ? (
                <TableRow>
                  <TableCell
                    colSpan={canWrite ? 8 : 7}
                    className='py-10 text-center text-xs text-muted-foreground'
                  >
                    {t('feedback.emptyList')}
                  </TableCell>
                </TableRow>
              ) : (
                items.map((item) => {
                  const reporter =
                    item.reporter?.nickname?.trim() ||
                    item.reporter?.username?.trim() ||
                    item.reporterAccountId.slice(0, 8)
                  return (
                    <TableRow
                      key={item.feedbackId}
                      data-testid={`feedback-table-row-${item.feedbackId}`}
                      className='cursor-pointer'
                      onClick={() => setActiveId(item.feedbackId)}
                    >
                      {canWrite && (
                        <TableCell onClick={(e) => e.stopPropagation()}>
                          <Checkbox
                            checked={selectedIds.includes(item.feedbackId)}
                            onCheckedChange={() => toggleOne(item.feedbackId)}
                          />
                        </TableCell>
                      )}
                      <TableCell className='font-mono text-xs font-semibold text-primary'>
                        {item.ticketCode}
                      </TableCell>
                      <TableCell className='max-w-xs'>
                        <p className='truncate text-xs font-medium'>{item.title}</p>
                        <p className='text-[11px] text-muted-foreground'>
                          {t('feedback.repliesAndAttachments', {
                            replies: item.replyCount,
                            attachments: item.attachments?.length ?? 0,
                          })}
                        </p>
                      </TableCell>
                      <TableCell>
                        <Badge variant='outline' className='text-[11px]'>
                          {t(`feedback.categories.${item.category}`, {
                            defaultValue: item.category,
                          })}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <span
                          className={`inline-flex rounded-full px-2 py-0.5 text-[10px] font-medium ${PRIORITY_BADGE[item.priority] ?? 'bg-muted'}`}
                        >
                          {t(`feedback.priorities.${item.priority}`, {
                            defaultValue: item.priority,
                          })}
                        </span>
                      </TableCell>
                      <TableCell>
                        <span
                          className={`inline-flex rounded-full px-2 py-0.5 text-[10px] font-medium ${STATUS_BADGE[item.status] ?? 'bg-muted'}`}
                        >
                          {t(`feedback.statuses.${item.status}`, { defaultValue: item.status })}
                        </span>
                      </TableCell>
                      <TableCell className='text-xs text-muted-foreground'>{reporter}</TableCell>
                      <TableCell className='text-right text-xs text-muted-foreground'>
                        {new Date(item.createdAt).toLocaleDateString()}
                      </TableCell>
                    </TableRow>
                  )
                })
              )}
            </TableBody>
          </Table>
        </div>

        {/* Pagination */}
        <div className='flex items-center justify-between text-xs text-muted-foreground'>
          <span>{t('feedback.totalCount', { total })}</span>
          <div className='flex items-center gap-2'>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={page <= 1}
              onClick={() => setPage((p) => Math.max(1, p - 1))}
            >
              {t('common.prevPage')}
            </Button>
            <span>{page}</span>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={!hasMore}
              onClick={() => setPage((p) => p + 1)}
            >
              {t('common.nextPage')}
            </Button>
          </div>
        </div>
      </Main>

      <FeedbackDetailSheet
        key={activeId ?? 'closed'}
        feedbackId={activeId}
        canWrite={canWrite}
        onClose={() => setActiveId(null)}
        onChanged={refreshAll}
      />

      <ConfirmDialog
        open={bulkDeleteOpen}
        onOpenChange={setBulkDeleteOpen}
        destructive
        title={t('feedback.bulkDeleteTitle')}
        desc={t('feedback.bulkDeleteDesc', { count: selectedIds.length })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        isLoading={bulkMut.isPending}
        handleConfirm={() =>
          bulkMut.mutate({ feedbackIds: selectedIds, action: 'delete' })
        }
      />
    </>
  )
}
