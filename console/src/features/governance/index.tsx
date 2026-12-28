import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  BellRing,
  ClipboardCheck,
  Clock,
  FileDiff,
  Flame,
  Loader2,
  Lock,
  RefreshCw,
  Unlock,
  UserCheck,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { KanriAdminError, parseAdminError } from '@/lib/api-client'
import {
  fetchAdminSpaceOptions,
  fetchAdminUserOptions,
} from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { QueryErrorBanner, QueryErrorTableRow } from '@/components/query-error-state'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

function formatDurationMs(ms?: number): string {
  if (!ms || ms <= 0) return '—'
  const mins = Math.round(ms / 60_000)
  if (mins < 60) return `${mins}m`
  const hrs = mins / 60
  if (hrs < 48) return `${hrs.toFixed(1)}h`
  return `${(hrs / 24).toFixed(1)}d`
}

function getCurrentStage(item: adminAPI.AdminApprovalItem) {
  const stages = item.stages ?? []
  if (stages.length === 0) return null
  const idx = item.currentStageIndex ?? 0
  return stages[idx] ?? stages[0] ?? null
}

function isApprovalOverdue(item: adminAPI.AdminApprovalItem): boolean {
  if (item.status !== 'pending') return false
  const stage = getCurrentStage(item)
  if (!stage?.dueAt) return false
  const dueTs = new Date(stage.dueAt).getTime()
  return Number.isFinite(dueTs) && dueTs < Date.now()
}

function diffLineStyle(op: string): { prefix: string; className: string } {
  const norm = op.toLowerCase()
  if (norm === 'add' || norm === 'insert' || norm === '+') {
    return {
      prefix: '+',
      className: 'bg-emerald-500/15 text-emerald-900 dark:text-emerald-200',
    }
  }
  if (norm === 'del' || norm === 'delete' || norm === 'remove' || norm === '-') {
    return {
      prefix: '-',
      className: 'bg-destructive/15 text-destructive',
    }
  }
  return {
    prefix: ' ',
    className: 'text-muted-foreground',
  }
}

export type GovernanceTab = 'approvals' | 'locks'

export interface GovernanceSearchState {
  tab?: GovernanceTab
  spaceId?: string
  status?: string
  overdue?: boolean
  escalated?: boolean
  lockSpaceId?: string
  lockKind?: '' | 'exclusive' | 'advisory'
}

interface GovernancePageProps {
  initialTab?: GovernanceTab
  onTabChange?: (tab: GovernanceTab) => void
  initialSearch?: GovernanceSearchState
  onSearchChange?: (next: GovernanceSearchState) => void
}

export function GovernancePage({
  initialTab = 'approvals',
  onTabChange,
  initialSearch,
  onSearchChange,
}: GovernancePageProps = {}) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) => s.hasPermission('admin.spaces.write'))
  const canReadUsers = useAuthStore((s) =>
    s.hasPermission('admin.users.read', 'admin.users.write'),
  )
  const resolvedInitialTab = initialSearch?.tab ?? initialTab
  const [activeTab, setActiveTab] = useState<GovernanceTab>(resolvedInitialTab)
  const [prevInitialTab, setPrevInitialTab] = useState<GovernanceTab>(resolvedInitialTab)
  if (prevInitialTab !== resolvedInitialTab) {
    setPrevInitialTab(resolvedInitialTab)
    setActiveTab(resolvedInitialTab)
  }

  // Approval Supervision filters
  const [approvalSpaceId, setApprovalSpaceId] = useState(initialSearch?.spaceId ?? '')
  const [approvalSpaceLabel, setApprovalSpaceLabel] = useState('')
  const [approvalStatus, setApprovalStatus] = useState(initialSearch?.status ?? 'pending')
  const [overdueOnly, setOverdueOnly] = useState(Boolean(initialSearch?.overdue))
  const [escalatedOnly, setEscalatedOnly] = useState(Boolean(initialSearch?.escalated))
  const [approvalPage, setApprovalPage] = useState(1)

  // Approval actions
  const [diffTarget, setDiffTarget] = useState<adminAPI.AdminApprovalItem | null>(null)
  const [remindingId, setRemindingId] = useState<string | null>(null)
  const [delegateTarget, setDelegateTarget] = useState<adminAPI.AdminApprovalItem | null>(null)
  const [delegateFromId, setDelegateFromId] = useState('')
  const [delegateToId, setDelegateToId] = useState('')
  const [delegateToLabel, setDelegateToLabel] = useState('')
  const [delegateReason, setDelegateReason] = useState('')
  const [cachedUserLabels, setCachedUserLabels] = useState<Record<string, string>>({})

  // Document Locks filters & actions
  const [lockSpaceId, setLockSpaceId] = useState(initialSearch?.lockSpaceId ?? '')
  const [lockSpaceLabel, setLockSpaceLabel] = useState('')
  const [lockHolderId, setLockHolderId] = useState('')
  const [lockHolderLabel, setLockHolderLabel] = useState('')
  const [lockKind, setLockKind] = useState<'' | 'exclusive' | 'advisory'>(
    initialSearch?.lockKind ?? '',
  )
  const [lockPage, setLockPage] = useState(1)
  const [unlockTarget, setUnlockTarget] = useState<adminAPI.AdminLockItem | null>(null)
  const [unlockReason, setUnlockReason] = useState('')

  useEffect(() => {
    onSearchChange?.({
      tab: activeTab === 'approvals' ? undefined : activeTab,
      spaceId: approvalSpaceId || undefined,
      status: approvalStatus === 'pending' ? undefined : approvalStatus,
      overdue: overdueOnly || undefined,
      escalated: escalatedOnly || undefined,
      lockSpaceId: lockSpaceId || undefined,
      lockKind: lockKind || undefined,
    })
  }, [
    activeTab,
    approvalSpaceId,
    approvalStatus,
    overdueOnly,
    escalatedOnly,
    lockSpaceId,
    lockKind,
    onSearchChange,
  ])

  const usersLookupQ = useQuery({
    queryKey: ['admin-users-picker-cache', 'governance'],
    queryFn: () => fetchAdminUserOptions({ q: '', page: 1, pageSize: 50 }),
    enabled: canReadUsers,
    staleTime: 60_000,
  })

  const userNameById = useMemo(() => {
    const map: Record<string, string> = { ...cachedUserLabels }
    for (const opt of usersLookupQ.data?.items ?? []) {
      map[opt.value] = opt.label
    }
    return map
  }, [usersLookupQ.data, cachedUserLabels])

  const approvalsQ = useQuery({
    queryKey: [
      'admin-approvals',
      approvalSpaceId,
      approvalStatus,
      overdueOnly,
      escalatedOnly,
      approvalPage,
    ],
    queryFn: () =>
      adminAPI.listAdminApprovals({
        spaceId: approvalSpaceId || undefined,
        status: approvalStatus === 'all' ? undefined : approvalStatus,
        overdueOnly: overdueOnly || undefined,
        escalatedOnly: escalatedOnly || undefined,
        page: approvalPage,
        pageSize: 25,
      }),
    placeholderData: keepPreviousData,
  })

  const diffQ = useQuery({
    queryKey: ['admin-approval-diff', diffTarget?.requestId],
    queryFn: () => adminAPI.getAdminApprovalDiff(diffTarget!.requestId),
    enabled: Boolean(diffTarget),
  })

  const locksQ = useQuery({
    queryKey: ['admin-locks', lockSpaceId, lockHolderId, lockKind, lockPage],
    queryFn: () =>
      adminAPI.listAdminLocks({
        spaceId: lockSpaceId || undefined,
        holderId: lockHolderId || undefined,
        kind: lockKind || undefined,
        page: lockPage,
        pageSize: 25,
      }),
    placeholderData: keepPreviousData,
  })

  const handleRemind = async (item: adminAPI.AdminApprovalItem) => {
    setRemindingId(item.requestId)
    try {
      await adminAPI.remindAdminApproval(item.requestId)
      toast.success(t('governance.approvals.remindedToast'))
      void qc.invalidateQueries({ queryKey: ['admin-approvals'] })
      void qc.invalidateQueries({ queryKey: ['admin-approvals-summary'] })
    } catch (err) {
      const parsed = parseAdminError(err)
      if (parsed instanceof KanriAdminError && parsed.status === 429) {
        const retrySec = Number(parsed.params?.retryAfterSeconds)
        toast.warning(
          Number.isFinite(retrySec) && retrySec > 0
            ? t('governance.approvals.remindCooldownToast', { seconds: retrySec })
            : parsed.message,
        )
      } else {
        toast.error(parsed.message)
      }
    } finally {
      setRemindingId(null)
    }
  }

  const openDelegateDialog = (item: adminAPI.AdminApprovalItem) => {
    const stage = getCurrentStage(item)
    const reviewers = stage?.reviewerAccountIds ?? item.reviewerAccountIds ?? []
    setDelegateTarget(item)
    setDelegateFromId(reviewers[0] ?? '')
    setDelegateToId('')
    setDelegateToLabel('')
    setDelegateReason('')
  }

  const delegateMut = useMutation({
    mutationFn: () =>
      adminAPI.delegateAdminApproval(delegateTarget!.requestId, {
        fromAccountId: delegateFromId || undefined,
        toAccountId: delegateToId,
        reason: delegateReason.trim() || undefined,
      }),
    onSuccess: () => {
      toast.success(t('governance.approvals.delegatedToast'))
      setDelegateTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-approvals'] })
      void qc.invalidateQueries({ queryKey: ['admin-approvals-summary'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const forceUnlockMut = useMutation({
    mutationFn: () =>
      adminAPI.forceUnlockAdminLock(
        unlockTarget!.spaceId,
        unlockTarget!.nodeId,
        unlockReason.trim() || undefined,
      ),
    onSuccess: () => {
      toast.success(t('governance.locks.unlockedToast'))
      setUnlockTarget(null)
      setUnlockReason('')
      void qc.invalidateQueries({ queryKey: ['admin-locks'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const approvals = approvalsQ.data?.items ?? []
  const approvalSummary = approvalsQ.data?.summary
  const approvalTotal = approvalsQ.data?.page?.total ?? approvals.length
  const hasMoreApprovals = Boolean(approvalsQ.data?.page?.hasMore)

  const locks = locksQ.data?.items ?? []
  const locksTotal = locksQ.data?.page?.total ?? locks.length
  const hasMoreLocks = Boolean(locksQ.data?.page?.hasMore)

  const hasApprovalFilters = Boolean(
    approvalSpaceId || approvalStatus !== 'pending' || overdueOnly || escalatedOnly,
  )
  const resetApprovalFilters = () => {
    setApprovalSpaceId('')
    setApprovalSpaceLabel('')
    setApprovalStatus('pending')
    setOverdueOnly(false)
    setEscalatedOnly(false)
    setApprovalPage(1)
  }

  const hasLockFilters = Boolean(lockSpaceId || lockHolderId || lockKind)
  const resetLockFilters = () => {
    setLockSpaceId('')
    setLockSpaceLabel('')
    setLockHolderId('')
    setLockHolderLabel('')
    setLockKind('')
    setLockPage(1)
  }

  const formatApprovalStatus = (statusVal: string) => {
    switch (statusVal) {
      case 'pending':
        return t('governance.approvals.statusPending')
      case 'approved':
        return t('governance.approvals.statusApproved')
      case 'rejected':
        return t('governance.approvals.statusRejected')
      case 'withdrawn':
        return t('governance.approvals.statusWithdrawn')
      case 'expired':
        return t('governance.approvals.statusExpired')
      default:
        return statusVal
    }
  }

  const delegateStageReviewers = useMemo(() => {
    if (!delegateTarget) return []
    const st = getCurrentStage(delegateTarget)
    return st?.reviewerAccountIds ?? delegateTarget.reviewerAccountIds ?? []
  }, [delegateTarget])

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6' data-testid='governance-page'>
        <div>
          <h1 className='flex items-center gap-2 text-2xl font-bold tracking-tight'>
            <ClipboardCheck className='size-6 text-primary' />
            <span>{t('governance.title')}</span>
          </h1>
          <p className='text-sm text-muted-foreground'>{t('governance.subtitle')}</p>
        </div>

        <Tabs
          value={activeTab}
          onValueChange={(v) => {
            const next: GovernanceTab = v === 'locks' ? 'locks' : 'approvals'
            setActiveTab(next)
            onTabChange?.(next)
          }}
          className='space-y-4'
        >
          <TabsList>
            <TabsTrigger value='approvals' data-testid='governance-tab-approvals'>
              {t('governance.tabs.approvals')}
            </TabsTrigger>
            <TabsTrigger value='locks' data-testid='governance-tab-locks'>
              {t('governance.tabs.locks')}
            </TabsTrigger>
          </TabsList>

          {/* Tab 1: Cross-Space Approval Supervision */}
          <TabsContent value='approvals' className='space-y-4'>
            <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
              <Card>
                <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                  <CardTitle className='text-xs font-medium text-muted-foreground'>
                    {t('governance.approvals.kpiPending')}
                  </CardTitle>
                  <ClipboardCheck className='size-4 text-primary' />
                </CardHeader>
                <CardContent>
                  <div className='text-2xl font-bold tabular-nums' data-testid='governance-kpi-pending'>
                    {approvalsQ.isError ? '—' : (approvalSummary?.pendingCount ?? '—')}
                  </div>
                </CardContent>
              </Card>
              <Card>
                <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                  <CardTitle className='text-xs font-medium text-muted-foreground'>
                    {t('governance.approvals.kpiOverdue')}
                  </CardTitle>
                  <AlertTriangle className='size-4 text-amber-600' />
                </CardHeader>
                <CardContent>
                  <div
                    className='text-2xl font-bold text-amber-600 tabular-nums dark:text-amber-400'
                    data-testid='governance-kpi-overdue'
                  >
                    {approvalsQ.isError ? '—' : (approvalSummary?.overduePendingCount ?? '—')}
                  </div>
                </CardContent>
              </Card>
              <Card>
                <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                  <CardTitle className='text-xs font-medium text-muted-foreground'>
                    {t('governance.approvals.kpiEscalated')}
                  </CardTitle>
                  <Flame className='size-4 text-destructive' />
                </CardHeader>
                <CardContent>
                  <div
                    className='text-2xl font-bold text-destructive tabular-nums'
                    data-testid='governance-kpi-escalated'
                  >
                    {approvalsQ.isError ? '—' : (approvalSummary?.escalatedPendingCount ?? '—')}
                  </div>
                </CardContent>
              </Card>
              <Card>
                <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                  <CardTitle className='text-xs font-medium text-muted-foreground'>
                    {t('governance.approvals.kpiAvgTurnaround')}
                  </CardTitle>
                  <Clock className='size-4 text-muted-foreground' />
                </CardHeader>
                <CardContent>
                  <div className='text-2xl font-bold tabular-nums' data-testid='governance-kpi-avg'>
                    {approvalsQ.isError ? '—' : formatDurationMs(approvalSummary?.avgTurnaroundMs)}
                  </div>
                </CardContent>
              </Card>
            </div>

            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
                <div>
                  <CardTitle className='text-base'>{t('governance.approvals.queueTitle')}</CardTitle>
                  <CardDescription className='text-xs'>
                    {t('governance.approvals.queueDesc')}
                  </CardDescription>
                </div>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  onClick={() => void approvalsQ.refetch()}
                >
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('common.refresh')}
                </Button>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='flex flex-wrap items-end gap-3'>
                  <div className='w-60 space-y-1'>
                    <Label className='text-xs'>{t('shares.filterSpace')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='approvals-space'
                      fetchPage={fetchAdminSpaceOptions}
                      value={approvalSpaceId}
                      selectedLabel={approvalSpaceLabel}
                      onChange={(val, opt) => {
                        setApprovalSpaceId(val)
                        setApprovalSpaceLabel(opt?.label ?? '')
                        setApprovalPage(1)
                      }}
                      placeholder={t('shares.allSpaces')}
                      searchPlaceholder={t('combobox.searchSpaces')}
                      testId='approvals-space-filter'
                    />
                  </div>

                  <div className='w-40 space-y-1'>
                    <Label className='text-xs'>{t('common.status')}</Label>
                    <select
                      value={approvalStatus}
                      onChange={(e) => {
                        setApprovalStatus(e.target.value)
                        setApprovalPage(1)
                      }}
                      className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='approvals-status-filter'
                    >
                      <option value='pending'>{t('governance.approvals.statusPending')}</option>
                      <option value='approved'>{t('governance.approvals.statusApproved')}</option>
                      <option value='rejected'>{t('governance.approvals.statusRejected')}</option>
                      <option value='withdrawn'>{t('governance.approvals.statusWithdrawn')}</option>
                      <option value='expired'>{t('governance.approvals.statusExpired')}</option>
                      <option value='all'>{t('governance.approvals.statusAll')}</option>
                    </select>
                  </div>

                  <label className='flex h-9 cursor-pointer items-center gap-2 rounded-md border px-3 text-xs'>
                    <Switch
                      checked={overdueOnly}
                      onCheckedChange={(v) => {
                        setOverdueOnly(v)
                        setApprovalPage(1)
                      }}
                      data-testid='approvals-overdue-switch'
                    />
                    <span>{t('governance.approvals.overdueOnly')}</span>
                  </label>

                  <label className='flex h-9 cursor-pointer items-center gap-2 rounded-md border px-3 text-xs'>
                    <Switch
                      checked={escalatedOnly}
                      onCheckedChange={(v) => {
                        setEscalatedOnly(v)
                        setApprovalPage(1)
                      }}
                      data-testid='approvals-escalated-switch'
                    />
                    <span>{t('governance.approvals.escalatedOnly')}</span>
                  </label>

                  {hasApprovalFilters && (
                    <Button
                      type='button'
                      size='sm'
                      variant='ghost'
                      className='h-9 text-xs'
                      onClick={resetApprovalFilters}
                      data-testid='approvals-reset-filters-btn'
                    >
                      {t('shares.resetFilters')}
                    </Button>
                  )}
                </div>

                <div className='rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('governance.approvals.colDocument')}</TableHead>
                        <TableHead>{t('governance.approvals.colSubmitter')}</TableHead>
                        <TableHead>{t('governance.approvals.colStage')}</TableHead>
                        <TableHead>{t('governance.approvals.colSla')}</TableHead>
                        <TableHead>{t('governance.approvals.colReminds')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody
                      className={cn(
                        'transition-opacity duration-150',
                        approvalsQ.isFetching && !approvalsQ.isLoading && 'opacity-70',
                      )}
                    >
                      {approvalsQ.isLoading ? (
                        <TableRow>
                          <TableCell colSpan={6} className='py-8 text-center'>
                            <Loader2 className='mx-auto size-5 animate-spin text-muted-foreground' />
                          </TableCell>
                        </TableRow>
                      ) : approvalsQ.isError ? (
                        <QueryErrorTableRow
                          colSpan={6}
                          error={approvalsQ.error}
                          onRetry={() => void approvalsQ.refetch()}
                          isRetrying={approvalsQ.isFetching}
                          testId='approvals-error-row'
                        />
                      ) : approvals.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={6}
                            className='py-8 text-center text-xs text-muted-foreground'
                          >
                            <div className='flex flex-col items-center gap-2'>
                              <span>
                                {hasApprovalFilters
                                  ? t('governance.approvals.emptyFiltered')
                                  : t('governance.approvals.empty')}
                              </span>
                              {hasApprovalFilters && (
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='outline'
                                  onClick={resetApprovalFilters}
                                >
                                  {t('shares.resetFilters')}
                                </Button>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      ) : (
                        approvals.map((item) => {
                          const stage = getCurrentStage(item)
                          const overdue = isApprovalOverdue(item)
                          const stageCount = item.stages?.length ?? 1
                          const stageIdx = (item.currentStageIndex ?? 0) + 1
                          const votesCount = stage?.approvals.length ?? item.approvals?.length ?? 0
                          const reqVotes = stage?.requiredApprovals ?? item.requiredApprovals ?? 1
                          const submitterLabel =
                            userNameById[item.submitterAccountId] ||
                            item.submitterAccountId ||
                            t('governance.unknownUser')
                          const isPending = item.status === 'pending'
                          return (
                            <TableRow
                              key={item.requestId}
                              data-testid={`approval-row-${item.requestId}`}
                            >
                              <TableCell>
                                <div className='font-medium'>
                                  {item.nodeName ||
                                    item.targetName ||
                                    item.title ||
                                    t('shares.unnamedResource')}
                                </div>
                                <div className='text-xs text-muted-foreground'>
                                  {item.spaceName || t('shares.unknownSpace')}
                                  {item.changeNote ? ` · ${item.changeNote}` : ''}
                                </div>
                              </TableCell>
                              <TableCell className='text-xs'>{submitterLabel}</TableCell>
                              <TableCell>
                                <div className='flex flex-wrap items-center gap-1'>
                                  <Badge variant='outline' className='font-mono text-[10px]'>
                                    {t('governance.approvals.stageProgress', {
                                      current: stageIdx,
                                      total: stageCount,
                                    })}
                                  </Badge>
                                  <Badge variant='secondary' className='font-mono text-[10px]'>
                                    {votesCount}/{reqVotes}
                                  </Badge>
                                </div>
                                {stage?.name && (
                                  <div className='mt-0.5 text-[11px] text-muted-foreground'>
                                    {stage.name}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell>
                                <div className='flex flex-wrap items-center gap-1'>
                                  {overdue && (
                                    <Badge variant='destructive' className='text-[10px]'>
                                      {t('governance.approvals.overdueBadge')}
                                    </Badge>
                                  )}
                                  {(item.escalationCount ?? 0) > 0 && (
                                    <Badge variant='destructive' className='text-[10px]'>
                                      {t('governance.approvals.escalatedBadge', {
                                        count: item.escalationCount,
                                      })}
                                    </Badge>
                                  )}
                                  {!overdue && !item.escalationCount && (
                                    <Badge variant='secondary' className='text-[10px]'>
                                      {formatApprovalStatus(item.status)}
                                    </Badge>
                                  )}
                                </div>
                                {stage?.dueAt && (
                                  <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                                    {formatTimestamp(stage.dueAt, i18n.language)}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell className='font-mono text-xs tabular-nums'>
                                {item.remindCount ?? 0}
                              </TableCell>
                              <TableCell className='text-right'>
                                <div className='flex justify-end gap-1'>
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='outline'
                                    className='h-7 gap-1 text-xs'
                                    onClick={() => setDiffTarget(item)}
                                    data-testid={`approval-diff-btn-${item.requestId}`}
                                  >
                                    <FileDiff className='size-3.5' />
                                    <span>{t('governance.approvals.inspectDiffBtn')}</span>
                                  </Button>
                                  {canWrite && isPending && (
                                    <>
                                      <Button
                                        type='button'
                                        size='sm'
                                        variant='outline'
                                        className='h-7 gap-1 text-xs'
                                        disabled={remindingId === item.requestId}
                                        onClick={() => void handleRemind(item)}
                                        data-testid={`approval-remind-btn-${item.requestId}`}
                                      >
                                        {remindingId === item.requestId ? (
                                          <Loader2 className='size-3.5 animate-spin' />
                                        ) : (
                                          <BellRing className='size-3.5' />
                                        )}
                                        <span>{t('governance.approvals.remindBtn')}</span>
                                      </Button>
                                      <Button
                                        type='button'
                                        size='sm'
                                        variant='outline'
                                        className='h-7 gap-1 text-xs'
                                        onClick={() => openDelegateDialog(item)}
                                        data-testid={`approval-delegate-btn-${item.requestId}`}
                                      >
                                        <UserCheck className='size-3.5' />
                                        <span>{t('governance.approvals.delegateBtn')}</span>
                                      </Button>
                                    </>
                                  )}
                                </div>
                              </TableCell>
                            </TableRow>
                          )
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>

                <div className='flex items-center justify-between text-xs'>
                  <span className='inline-flex items-center gap-2 text-muted-foreground tabular-nums'>
                    <span>{t('common.paginationSummary', { page: approvalPage, total: approvalTotal })}</span>
                    {approvalsQ.isFetching && !approvalsQ.isLoading && (
                      <Loader2 className='size-3.5 animate-spin' />
                    )}
                  </span>
                  <div className='flex gap-1.5'>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={approvalPage <= 1}
                      onClick={() => setApprovalPage((p) => Math.max(1, p - 1))}
                    >
                      {t('common.prevPage')}
                    </Button>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={!hasMoreApprovals}
                      onClick={() => setApprovalPage((p) => p + 1)}
                    >
                      {t('common.nextPage')}
                    </Button>
                  </div>
                </div>
              </CardContent>
            </Card>
          </TabsContent>

          {/* Tab 2: Active Document Locks */}
          <TabsContent value='locks' className='space-y-4'>
            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
                <div>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <Lock className='size-4 text-primary' />
                    <span>{t('governance.locks.title')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>
                    {t('governance.locks.desc')}
                  </CardDescription>
                </div>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  onClick={() => void locksQ.refetch()}
                >
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('common.refresh')}
                </Button>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='flex flex-wrap items-end gap-3'>
                  <div className='w-60 space-y-1'>
                    <Label className='text-xs'>{t('shares.filterSpace')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='locks-space'
                      fetchPage={fetchAdminSpaceOptions}
                      value={lockSpaceId}
                      selectedLabel={lockSpaceLabel}
                      onChange={(val, opt) => {
                        setLockSpaceId(val)
                        setLockSpaceLabel(opt?.label ?? '')
                        setLockPage(1)
                      }}
                      placeholder={t('shares.allSpaces')}
                      searchPlaceholder={t('combobox.searchSpaces')}
                      testId='locks-space-filter'
                    />
                  </div>

                  <div className='w-60 space-y-1'>
                    <Label className='text-xs'>{t('governance.locks.filterHolder')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='locks-holder'
                      fetchPage={fetchAdminUserOptions}
                      value={lockHolderId}
                      selectedLabel={lockHolderLabel}
                      onChange={(val, opt) => {
                        setLockHolderId(val)
                        setLockHolderLabel(opt?.label ?? '')
                        if (val && opt?.label) {
                          setCachedUserLabels((prev) => ({ ...prev, [val]: opt.label }))
                        }
                        setLockPage(1)
                      }}
                      placeholder={t('governance.locks.allHolders')}
                      searchPlaceholder={t('combobox.searchUsers')}
                      testId='locks-holder-filter'
                    />
                  </div>

                  <div className='w-44 space-y-1'>
                    <Label className='text-xs'>{t('governance.locks.filterKind')}</Label>
                    <select
                      value={lockKind}
                      onChange={(e) => {
                        setLockKind(e.target.value as '' | 'exclusive' | 'advisory')
                        setLockPage(1)
                      }}
                      className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='locks-kind-filter'
                    >
                      <option value=''>{t('governance.locks.kindAll')}</option>
                      <option value='exclusive'>{t('governance.locks.kindExclusive')}</option>
                      <option value='advisory'>{t('governance.locks.kindAdvisory')}</option>
                    </select>
                  </div>

                  {hasLockFilters && (
                    <Button
                      type='button'
                      size='sm'
                      variant='ghost'
                      className='h-9 text-xs'
                      onClick={resetLockFilters}
                      data-testid='locks-reset-filters-btn'
                    >
                      {t('shares.resetFilters')}
                    </Button>
                  )}
                </div>

                <div className='rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('governance.locks.colDocument')}</TableHead>
                        <TableHead>{t('governance.locks.colKind')}</TableHead>
                        <TableHead>{t('governance.locks.colHolder')}</TableHead>
                        <TableHead>{t('governance.locks.colAcquired')}</TableHead>
                        <TableHead>{t('governance.locks.colExpires')}</TableHead>
                        <TableHead>{t('governance.locks.colReason')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody
                      className={cn(
                        'transition-opacity duration-150',
                        locksQ.isFetching && !locksQ.isLoading && 'opacity-70',
                      )}
                    >
                      {locksQ.isLoading ? (
                        <TableRow>
                          <TableCell colSpan={7} className='py-8 text-center'>
                            <Loader2 className='mx-auto size-5 animate-spin text-muted-foreground' />
                          </TableCell>
                        </TableRow>
                      ) : locksQ.isError ? (
                        <QueryErrorTableRow
                          colSpan={7}
                          error={locksQ.error}
                          onRetry={() => void locksQ.refetch()}
                          isRetrying={locksQ.isFetching}
                          testId='locks-error-row'
                        />
                      ) : locks.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={7}
                            className='py-8 text-center text-xs text-muted-foreground'
                          >
                            <div className='flex flex-col items-center gap-2'>
                              <span>
                                {hasLockFilters
                                  ? t('governance.locks.emptyFiltered')
                                  : t('governance.locks.empty')}
                              </span>
                              {hasLockFilters && (
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='outline'
                                  onClick={resetLockFilters}
                                >
                                  {t('shares.resetFilters')}
                                </Button>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      ) : (
                        locks.map((lock) => {
                          const holderLabel =
                            userNameById[lock.holderId] ||
                            lock.holderId ||
                            t('governance.unknownUser')
                          return (
                            <TableRow
                              key={`${lock.spaceId}-${lock.nodeId}`}
                              data-testid={`lock-row-${lock.nodeId}`}
                            >
                              <TableCell>
                                <div className='font-medium'>
                                  {lock.nodeName || t('shares.unnamedResource')}
                                </div>
                                <div className='text-xs text-muted-foreground'>
                                  {lock.spaceName || t('shares.unknownSpace')}
                                </div>
                              </TableCell>
                              <TableCell>
                                <Badge
                                  variant={
                                    lock.kind === 'exclusive' ? 'destructive' : 'secondary'
                                  }
                                >
                                  {lock.kind === 'exclusive'
                                    ? t('governance.locks.kindExclusive')
                                    : t('governance.locks.kindAdvisory')}
                                </Badge>
                              </TableCell>
                              <TableCell className='text-xs'>{holderLabel}</TableCell>
                              <TableCell className='text-xs text-muted-foreground tabular-nums'>
                                {formatTimestamp(lock.acquiredAt, i18n.language)}
                              </TableCell>
                              <TableCell className='text-xs text-muted-foreground tabular-nums'>
                                {formatTimestamp(lock.expiresAt, i18n.language)}
                              </TableCell>
                              <TableCell className='max-w-xs truncate text-xs text-muted-foreground'>
                                {lock.reason || '—'}
                              </TableCell>
                              <TableCell className='text-right'>
                                {canWrite && (
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='destructive'
                                    className='h-7 gap-1 text-xs'
                                    onClick={() => {
                                      setUnlockTarget(lock)
                                      setUnlockReason('')
                                    }}
                                    data-testid={`lock-force-unlock-btn-${lock.nodeId}`}
                                  >
                                    <Unlock className='size-3.5' />
                                    <span>{t('governance.locks.forceUnlockBtn')}</span>
                                  </Button>
                                )}
                              </TableCell>
                            </TableRow>
                          )
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>

                <div className='flex items-center justify-between text-xs'>
                  <span className='inline-flex items-center gap-2 text-muted-foreground tabular-nums'>
                    <span>{t('common.paginationSummary', { page: lockPage, total: locksTotal })}</span>
                    {locksQ.isFetching && !locksQ.isLoading && (
                      <Loader2 className='size-3.5 animate-spin' />
                    )}
                  </span>
                  <div className='flex gap-1.5'>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={lockPage <= 1}
                      onClick={() => setLockPage((p) => Math.max(1, p - 1))}
                    >
                      {t('common.prevPage')}
                    </Button>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={!hasMoreLocks}
                      onClick={() => setLockPage((p) => p + 1)}
                    >
                      {t('common.nextPage')}
                    </Button>
                  </div>
                </div>
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>

        {/* Inspect Approval Diff Dialog */}
        <Dialog open={diffTarget !== null} onOpenChange={(open) => !open && setDiffTarget(null)}>
          <DialogContent className='sm:max-w-3xl' data-testid='approval-diff-dialog'>
            <DialogHeader>
              <DialogTitle>
                {t('governance.approvals.diffDialogTitle', {
                  name:
                    diffTarget?.nodeName ||
                    diffTarget?.targetName ||
                    diffTarget?.title ||
                    t('shares.unnamedResource'),
                })}
              </DialogTitle>
              <DialogDescription className='text-xs'>
                {diffTarget?.spaceName || ''}
                {diffQ.data?.baseVersionNo
                  ? ` · v${diffQ.data.baseVersionNo}`
                  : ''}
              </DialogDescription>
            </DialogHeader>
            <div className='max-h-96 overflow-auto rounded-md border bg-muted/30 font-mono text-xs'>
              {diffQ.isLoading ? (
                <div className='flex justify-center py-10'>
                  <Loader2 className='size-5 animate-spin text-muted-foreground' />
                </div>
              ) : diffQ.isError ? (
                <div className='p-4 font-sans'>
                  <QueryErrorBanner
                    error={diffQ.error}
                    onRetry={() => void diffQ.refetch()}
                    isRetrying={diffQ.isFetching}
                  />
                </div>
              ) : (diffQ.data?.lines ?? []).length === 0 ? (
                <p className='py-8 text-center text-muted-foreground'>
                  {t('governance.approvals.diffEmpty')}
                </p>
              ) : (
                (diffQ.data?.lines ?? []).map((line, i) => {
                  const style = diffLineStyle(line.op)
                  return (
                    <div
                      key={`${i}-${line.oldLine ?? ''}-${line.newLine ?? ''}`}
                      className={`flex gap-3 px-3 py-0.5 whitespace-pre-wrap ${style.className}`}
                    >
                      <span className='w-8 shrink-0 text-right opacity-60'>
                        {line.oldLine ?? ''}
                      </span>
                      <span className='w-8 shrink-0 text-right opacity-60'>
                        {line.newLine ?? ''}
                      </span>
                      <span className='w-3 shrink-0 font-bold'>{style.prefix}</span>
                      <span className='flex-1 break-words'>{line.text}</span>
                    </div>
                  )
                })
              )}
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setDiffTarget(null)}>
                {t('common.cancel')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Delegate / Reassign Dialog */}
        <Dialog
          open={delegateTarget !== null}
          onOpenChange={(open) => !open && setDelegateTarget(null)}
        >
          <DialogContent className='sm:max-w-md' data-testid='approval-delegate-dialog'>
            <DialogHeader>
              <DialogTitle>{t('governance.approvals.delegateDialogTitle')}</DialogTitle>
              <DialogDescription className='text-xs'>
                {t('governance.approvals.delegateDialogDesc', {
                  name:
                    delegateTarget?.nodeName ||
                    delegateTarget?.targetName ||
                    t('shares.unnamedResource'),
                })}
              </DialogDescription>
            </DialogHeader>
            <div className='space-y-4 py-2'>
              {delegateStageReviewers.length > 0 && (
                <div className='space-y-1.5'>
                  <Label className='text-xs'>
                    {t('governance.approvals.delegateFromLabel')}
                  </Label>
                  <select
                    value={delegateFromId}
                    onChange={(e) => setDelegateFromId(e.target.value)}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                    data-testid='approval-delegate-from-select'
                  >
                    {delegateStageReviewers.map((uid) => (
                      <option key={uid} value={uid}>
                        {userNameById[uid] || uid || t('governance.unknownUser')}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div className='space-y-1.5'>
                <Label className='text-xs'>{t('governance.approvals.delegateToLabel')}</Label>
                <RemoteEntityCombobox
                  queryKeyPrefix='approval-delegate-user'
                  fetchPage={fetchAdminUserOptions}
                  value={delegateToId}
                  selectedLabel={delegateToLabel}
                  onChange={(val, opt) => {
                    setDelegateToId(val)
                    setDelegateToLabel(opt?.label ?? '')
                    if (val && opt?.label) {
                      setCachedUserLabels((prev) => ({ ...prev, [val]: opt.label }))
                    }
                  }}
                  placeholder={t('governance.approvals.delegateToPlaceholder')}
                  searchPlaceholder={t('combobox.searchUsers')}
                  testId='approval-delegate-to-combobox'
                />
              </div>

              <div className='space-y-1.5'>
                <Label htmlFor='delegate-reason' className='text-xs'>
                  {t('governance.approvals.delegateReasonLabel')}
                </Label>
                <Input
                  id='delegate-reason'
                  value={delegateReason}
                  onChange={(e) => setDelegateReason(e.target.value)}
                  placeholder={t('governance.approvals.delegateReasonPlaceholder')}
                  data-testid='approval-delegate-reason-input'
                />
              </div>
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setDelegateTarget(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='button'
                disabled={delegateMut.isPending || !delegateToId}
                onClick={() => delegateMut.mutate()}
                data-testid='approval-delegate-submit-btn'
              >
                {delegateMut.isPending && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
                {t('governance.approvals.delegateConfirmBtn')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Admin Force Unlock ConfirmDialog */}
        <ConfirmDialog
          open={unlockTarget !== null}
          onOpenChange={(open) => !open && setUnlockTarget(null)}
          destructive
          title={t('governance.locks.forceUnlockConfirmTitle')}
          desc={t('governance.locks.forceUnlockConfirmDesc', {
            name: unlockTarget?.nodeName || t('shares.unnamedResource'),
          })}
          confirmText={t('governance.locks.forceUnlockBtn')}
          cancelBtnText={t('common.cancel')}
          isLoading={forceUnlockMut.isPending}
          handleConfirm={() => unlockTarget && forceUnlockMut.mutate()}
        >
          <div className='space-y-1.5 py-2'>
            <Label htmlFor='force-unlock-reason' className='text-xs'>
              {t('governance.locks.forceUnlockReasonLabel')}
            </Label>
            <Input
              id='force-unlock-reason'
              value={unlockReason}
              onChange={(e) => setUnlockReason(e.target.value)}
              placeholder={t('governance.locks.forceUnlockReasonPlaceholder')}
              data-testid='lock-force-unlock-reason-input'
            />
          </div>
        </ConfirmDialog>
      </Main>
    </>
  )
}
