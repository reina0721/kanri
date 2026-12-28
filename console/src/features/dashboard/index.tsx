import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ClipboardCheck,
  FileText,
  FolderKanban,
  HardDrive,
  Laptop,
  Link2,
  Loader2,
  Lock,
  MessageSquarePlus,
  MonitorSmartphone,
  Network,
  RefreshCw,
  Scale,
  Server,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  TrendingUp,
  Users,
  XCircle,
} from 'lucide-react'
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { KanriAdminError, parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConsoleHeader } from '@/components/console-header'
import { hasRouteAccess } from '@/components/layout/data/sidebar-data'
import { Main } from '@/components/layout/main'
import { QueryErrorBanner, QueryErrorTableRow } from '@/components/query-error-state'
import { ActiveSessionsSheet } from './active-sessions-sheet'

function formatBytes(bytes?: number): string {
  if (bytes === undefined || bytes === null || !Number.isFinite(bytes)) return '—'
  if (bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

function formatDurationMs(ms?: number): string {
  if (!ms || ms <= 0) return '—'
  const mins = Math.round(ms / 60_000)
  if (mins < 60) return `${mins}m`
  const hrs = mins / 60
  if (hrs < 48) return `${hrs.toFixed(1)}h`
  return `${(hrs / 24).toFixed(1)}d`
}

async function loadDashboardSummary(): Promise<adminAPI.DashboardSummary> {
  try {
    return await adminAPI.getDashboardSummary()
  } catch (err) {
    if (!(err instanceof KanriAdminError && err.status === 404)) {
      throw err
    }
    // Graceful fallback when console runs ahead of an older backend binary without BFF summary route.
    const [users, teams, spaces, clients, healthOk, readyOk, storage, cluster] =
      await Promise.all([
        adminAPI.listAdminUsers({ page: 1, pageSize: 10 }).catch(() => null),
        adminAPI.listTeams().catch(() => null),
        adminAPI.adminListSpaces(true).catch(() => null),
        adminAPI.adminListSyncClients({ page: 1, pageSize: 10 }).catch(() => null),
        adminAPI.checkHealthz().then(() => true).catch(() => false),
        adminAPI.checkReadyz().then(() => true).catch(() => false),
        adminAPI.getGlobalStorageUsage().catch(() => null),
        adminAPI.listClusterNodes().catch(() => null),
      ])
    return {
      usersCount: users ? (users.page?.total ?? users.items.length) : undefined,
      teamsCount: teams ? teams.length : undefined,
      spacesCount: spaces ? spaces.length : undefined,
      syncClientsCount: clients ? (clients.page?.total ?? clients.items.length) : undefined,
      storage: storage
        ? {
            totalSpaces: storage.totalSpaces,
            uniquePhysicalBytes: storage.uniquePhysicalBytes,
            logicalUsedBytes: storage.logicalUsedBytes,
            trashUsedBytes: storage.trashUsedBytes,
            historyUsedBytes: storage.historyUsedBytes,
            blobCount: storage.blobCount,
            deduplicationRatio: storage.deduplicationRatio,
            globalQuotaBytes: storage.globalQuotaBytes,
            usagePercent: storage.usagePercent,
            warningPercent: storage.warningPercent,
            warningTriggered: storage.warningTriggered,
          }
        : undefined,
      cluster: cluster
        ? {
            onlineCount: cluster.onlineCount,
            staleCount: cluster.staleCount,
            offlineCount: cluster.offlineCount,
            totalCount: cluster.totalCount,
          }
        : undefined,
      health: {
        live: healthOk,
        ready: readyOk,
        checkedAt: new Date().toISOString(),
      },
    }
  }
}

export function Dashboard() {
  const { t } = useTranslation()
  const permissions = useAuthStore((s) => s.permissions)
  const isSuperAdmin = useAuthStore((s) => s.isSuperAdmin)
  const canAccess = (path: string) => hasRouteAccess(path, permissions, isSuperAdmin)
  const canReadStorage = useAuthStore((s) => s.hasPermission('admin.storage.read'))
  const canReadUsers = useAuthStore((s) => s.hasPermission('admin.users.read'))
  const canReadSpaces = useAuthStore((s) => s.hasPermission('admin.spaces.read'))
  const canReadRetention = useAuthStore((s) =>
    s.hasPermission('admin.retention.read', 'admin.retention.write'),
  )
  const canReadFeedback = useAuthStore((s) =>
    s.hasPermission('admin.feedback.read', 'admin.feedback.write'),
  )

  const [days, setDays] = useState<7 | 30 | 90>(30)
  const [sessionsOpen, setSessionsOpen] = useState(false)

  const summaryQ = useQuery({
    queryKey: ['admin-dashboard-summary'],
    queryFn: loadDashboardSummary,
    staleTime: 10_000,
  })
  const summary = summaryQ.data
  const isLoading = summaryQ.isPending
  const isError = summaryQ.isError
  const errorInfo = isError ? parseAdminError(summaryQ.error) : null

  const secondaryReady = Boolean(summary) && !isError

  const storageHistoryQ = useQuery({
    queryKey: ['admin-storage-usage-history', days],
    queryFn: () => adminAPI.getStorageUsageHistory(days),
    enabled: secondaryReady && canReadStorage,
    staleTime: 30_000,
    retry: false,
  })

  const activityQ = useQuery({
    queryKey: ['admin-analytics-activity', days],
    queryFn: () => adminAPI.getActivityAnalytics(days),
    enabled: secondaryReady && canReadUsers,
    staleTime: 30_000,
    retry: false,
  })

  const postureQ = useQuery({
    queryKey: ['admin-security-posture', days],
    queryFn: () => adminAPI.getSecurityPosture(days),
    enabled: secondaryReady && canReadUsers,
    staleTime: 30_000,
    retry: false,
  })

  const topSpacesQ = useQuery({
    queryKey: ['admin-analytics-spaces-top', days],
    queryFn: () => adminAPI.getTopSpaceAnalytics(days, 10),
    enabled: secondaryReady && canReadSpaces,
    staleTime: 30_000,
    retry: false,
  })

  const approvalsQ = useQuery({
    queryKey: ['admin-approvals-summary'],
    queryFn: () => adminAPI.getApprovalSummary(),
    enabled: secondaryReady && canReadSpaces,
    staleTime: 30_000,
    retry: false,
  })

  const storageChartData = useMemo(
    () =>
      (storageHistoryQ.data ?? []).map((pt) => ({
        date: pt.date.slice(5),
        logicalMB: Number((pt.logicalUsedBytes / (1024 * 1024)).toFixed(2)),
        physicalMB: Number((pt.uniquePhysicalBytes / (1024 * 1024)).toFixed(2)),
      })),
    [storageHistoryQ.data],
  )

  const activityChartData = useMemo(
    () =>
      (activityQ.data?.series ?? []).map((pt) => ({
        date: pt.date.slice(5),
        dau: pt.dau,
        mau: pt.mauRolling30d,
      })),
    [activityQ.data],
  )

  const postureChartData = useMemo(
    () =>
      (postureQ.data?.dailyMetrics ?? []).map((pt) => ({
        date: pt.date.slice(5),
        failures: pt.loginFailures,
        lockouts: pt.lockoutsTriggered,
      })),
    [postureQ.data],
  )

  const stats = [
    {
      title: t('dashboard.usersCard'),
      value: summary?.usersCount ?? '—',
      icon: Users,
      to: '/users' as const,
      testId: 'kpi-users',
    },
    {
      title: t('dashboard.teamsCard'),
      value: summary?.teamsCount ?? '—',
      icon: Network,
      to: '/teams' as const,
      testId: 'kpi-teams',
    },
    {
      title: t('dashboard.spacesCard'),
      value: summary?.spacesCount ?? '—',
      icon: FolderKanban,
      to: '/spaces' as const,
      testId: 'kpi-spaces',
    },
    {
      title: t('dashboard.clientsCard'),
      value: summary?.syncClientsCount ?? '—',
      icon: Laptop,
      to: '/sync-clients' as const,
      testId: 'kpi-clients',
    },
  ]

  const storage = summary?.storage
  const cluster = summary?.cluster
  const approvals = approvalsQ.data
  const posture = postureQ.data
  const activity = activityQ.data
  const mfaPct = summary?.mfaCoveragePercent ?? posture?.mfaCoveragePercent

  const renderProbeBadge = (ok?: boolean) => {
    if (isLoading) {
      return (
        <Badge variant='outline' className='gap-1 text-muted-foreground' data-testid='probe-loading'>
          <Loader2 className='size-3.5 animate-spin' />
          {t('common.loading')}
        </Badge>
      )
    }
    if (isError || ok === undefined) {
      return (
        <Badge variant='outline' className='gap-1 text-muted-foreground' data-testid='probe-unknown'>
          —
        </Badge>
      )
    }
    if (ok) {
      return (
        <Badge
          variant='secondary'
          className='gap-1 text-emerald-700 dark:text-emerald-300'
        >
          <CheckCircle2 className='size-3.5' />
          {t('dashboard.healthy')}
        </Badge>
      )
    }
    return (
      <Badge variant='destructive' className='gap-1'>
        <XCircle className='size-3.5' />
        {t('dashboard.unhealthy')}
      </Badge>
    )
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('dashboard.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('dashboard.subtitle')}</p>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <div className='flex items-center gap-1 rounded-md border bg-background p-0.5'>
              {([7, 30, 90] as const).map((d) => (
                <Button
                  key={d}
                  type='button'
                  size='sm'
                  variant={days === d ? 'secondary' : 'ghost'}
                  className='h-7 px-2.5 text-xs'
                  onClick={() => setDays(d)}
                  data-testid={`dashboard-range-${d}d`}
                >
                  {t('dashboard.rangeDays', { days: d })}
                </Button>
              ))}
            </div>
            {canReadUsers && (
              <Button
                type='button'
                size='sm'
                variant='outline'
                className='gap-1.5'
                onClick={() => setSessionsOpen(true)}
                data-testid='dashboard-open-sessions-btn'
              >
                <MonitorSmartphone className='size-4' />
                <span>{t('dashboard.sessions.openBtn')}</span>
              </Button>
            )}
          </div>
        </div>

        {errorInfo && (
          <div
            className='flex flex-wrap items-center justify-between gap-3 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm text-amber-950 dark:text-amber-200'
            data-testid='dashboard-error-banner'
          >
            <div className='flex items-center gap-2'>
              <AlertTriangle className='size-4 shrink-0 text-amber-600 dark:text-amber-400' />
              <span>{errorInfo.message}</span>
            </div>
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='gap-1.5'
              onClick={() => void summaryQ.refetch()}
            >
              <RefreshCw className='size-3.5' />
              {t('common.refresh')}
            </Button>
          </div>
        )}

        {/* Primary KPI Row */}
        <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
          {stats.map((item) => {
            const Icon = item.icon
            return (
              <Link key={item.title} to={item.to}>
                <Card className='transition-colors hover:border-primary/40'>
                  <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                    <CardTitle className='text-sm font-medium'>{item.title}</CardTitle>
                    <Icon className='size-4 text-muted-foreground' />
                  </CardHeader>
                  <CardContent>
                    <div className='text-2xl font-bold tabular-nums' data-testid={item.testId}>
                      {item.value}
                    </div>
                  </CardContent>
                </Card>
              </Link>
            )
          })}
        </div>

        {/* Enriched Security & Governance KPI Row */}
        <div
          className={`grid gap-4 sm:grid-cols-2 ${canReadFeedback ? 'lg:grid-cols-6' : 'lg:grid-cols-5'}`}
        >
          {canReadFeedback && (
            <Link to='/feedback' search={{ status: 'open' }}>
              <Card className='h-full transition-colors hover:border-primary/40'>
                <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                  <CardTitle className='text-xs font-medium text-muted-foreground'>
                    {t('dashboard.openFeedbackCard')}
                  </CardTitle>
                  <MessageSquarePlus className='size-4 text-primary' />
                </CardHeader>
                <CardContent>
                  <div
                    className={`text-2xl font-bold tabular-nums ${
                      (summary?.openFeedbackCount ?? 0) > 0 ? 'text-primary' : ''
                    }`}
                    data-testid='kpi-open-feedback'
                  >
                    {summary?.openFeedbackCount ?? '—'}
                  </div>
                </CardContent>
              </Card>
            </Link>
          )}
          <Link to='/shares'>
            <Card className='h-full transition-colors hover:border-primary/40'>
              <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                <CardTitle className='text-xs font-medium text-muted-foreground'>
                  {t('dashboard.publicSharesCard')}
                </CardTitle>
                <Link2 className='size-4 text-muted-foreground' />
              </CardHeader>
              <CardContent>
                <div className='text-2xl font-bold tabular-nums' data-testid='kpi-public-shares'>
                  {summary?.publicSharesCount ?? '—'}
                </div>
              </CardContent>
            </Card>
          </Link>

          <Link to='/users'>
            <Card className='h-full transition-colors hover:border-primary/40'>
              <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                <CardTitle className='text-xs font-medium text-muted-foreground'>
                  {t('dashboard.mfaCoverageCard')}
                </CardTitle>
                <ShieldCheck className='size-4 text-emerald-600' />
              </CardHeader>
              <CardContent>
                <div className='text-2xl font-bold tabular-nums' data-testid='kpi-mfa-coverage'>
                  {mfaPct !== undefined ? `${mfaPct.toFixed(1)}%` : '—'}
                </div>
                {posture && (
                  <p className='mt-1 text-[11px] text-muted-foreground tabular-nums'>
                    {t('dashboard.mfaBreakdown', {
                      totp: posture.mfaTotpCount,
                      email: posture.mfaEmailCount,
                    })}
                  </p>
                )}
              </CardContent>
            </Card>
          </Link>

          <Card
            className={
              canReadUsers ? 'cursor-pointer transition-colors hover:border-primary/40' : ''
            }
            onClick={() => canReadUsers && setSessionsOpen(true)}
            data-testid='dashboard-active-sessions-card'
          >
            <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
              <CardTitle className='text-xs font-medium text-muted-foreground'>
                {t('dashboard.activeSessionsCard')}
              </CardTitle>
              <MonitorSmartphone className='size-4 text-blue-600' />
            </CardHeader>
            <CardContent>
              <div className='text-2xl font-bold tabular-nums' data-testid='kpi-active-sessions'>
                {summary?.activeSessionsCount ?? activity?.activeSessionsCount ?? '—'}
              </div>
              {canReadUsers && (
                <p className='mt-1 text-[11px] text-primary'>
                  {t('dashboard.sessions.inspectHint')}
                </p>
              )}
            </CardContent>
          </Card>

          <Link to='/users'>
            <Card className='h-full transition-colors hover:border-primary/40'>
              <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                <CardTitle className='text-xs font-medium text-muted-foreground'>
                  {t('dashboard.lockedAccountsCard')}
                </CardTitle>
                <Lock className='size-4 text-amber-600' />
              </CardHeader>
              <CardContent>
                <div
                  className={`text-2xl font-bold tabular-nums ${
                    (summary?.lockedAccountsCount ?? 0) > 0 ? 'text-amber-600 dark:text-amber-400' : ''
                  }`}
                  data-testid='kpi-locked-accounts'
                >
                  {summary?.lockedAccountsCount ?? posture?.currentlyLockedCount ?? '—'}
                </div>
              </CardContent>
            </Card>
          </Link>

          <Link to='/governance'>
            <Card
              className='h-full transition-colors hover:border-primary/40'
              data-testid='kpi-approvals-card'
            >
              <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                <CardTitle className='text-xs font-medium text-muted-foreground'>
                  {t('dashboard.approvalsCard')}
                </CardTitle>
                <ClipboardCheck className='size-4 text-primary' />
              </CardHeader>
              <CardContent>
                <div className='flex items-baseline gap-2'>
                  <span className='text-2xl font-bold tabular-nums' data-testid='kpi-approvals-pending'>
                    {approvals ? approvals.pendingCount : '—'}
                  </span>
                  {approvals && approvals.escalatedPendingCount > 0 && (
                    <Badge variant='destructive' className='text-[10px] tabular-nums'>
                      {t('dashboard.approvalsEscalated', {
                        count: approvals.escalatedPendingCount,
                      })}
                    </Badge>
                  )}
                </div>
                {approvals && (
                  <p className='mt-1 text-[11px] text-muted-foreground tabular-nums'>
                    {t('dashboard.approvalsMeta', {
                      overdue: approvals.overduePendingCount,
                      avg: formatDurationMs(approvals.avgTurnaroundMs),
                    })}
                  </p>
                )}
              </CardContent>
            </Card>
          </Link>
        </div>

        {/* Analytics & Security Posture Charts */}
        {(canReadStorage || canReadUsers) && (
          <div className='grid gap-4 lg:grid-cols-3'>
            {canReadStorage && (
              <Card data-testid='dashboard-chart-storage-history'>
                <CardHeader className='pb-2'>
                  <CardTitle className='flex items-center gap-2 text-sm font-semibold'>
                    <HardDrive className='size-4 text-primary' />
                    <span>{t('dashboard.charts.storageHistoryTitle')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>
                    {t('dashboard.charts.storageHistoryDesc')}
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {storageHistoryQ.isError ? (
                    <QueryErrorBanner
                      error={storageHistoryQ.error}
                      onRetry={() => void storageHistoryQ.refetch()}
                      isRetrying={storageHistoryQ.isFetching}
                    />
                  ) : storageChartData.length === 0 ? (
                    <p className='py-12 text-center text-xs text-muted-foreground'>
                      {t('dashboard.charts.noData')}
                    </p>
                  ) : (
                    <div className='h-56 w-full'>
                      <ResponsiveContainer width='100%' height='100%'>
                        <AreaChart
                          data={storageChartData}
                          margin={{ top: 8, right: 8, left: -12, bottom: 0 }}
                        >
                          <CartesianGrid strokeDasharray='3 3' className='stroke-muted' />
                          <XAxis dataKey='date' tick={{ fontSize: 10 }} />
                          <YAxis tick={{ fontSize: 10 }} unit=' MB' />
                          <Tooltip
                            contentStyle={{
                              backgroundColor: 'var(--popover)',
                              borderColor: 'var(--border)',
                              color: 'var(--popover-foreground)',
                              borderRadius: '0.5rem',
                            }}
                          />
                          <Legend wrapperStyle={{ fontSize: 11 }} />
                          <Area
                            type='monotone'
                            dataKey='logicalMB'
                            name={t('storage.capacity.chartLogical')}
                            stroke='#3b82f6'
                            fill='#3b82f6'
                            fillOpacity={0.18}
                          />
                          <Area
                            type='monotone'
                            dataKey='physicalMB'
                            name={t('storage.capacity.chartPhysical')}
                            stroke='#10b981'
                            fill='#10b981'
                            fillOpacity={0.22}
                          />
                        </AreaChart>
                      </ResponsiveContainer>
                    </div>
                  )}
                </CardContent>
              </Card>
            )}

            {canReadUsers && (
              <Card data-testid='dashboard-chart-activity'>
                <CardHeader className='pb-2'>
                  <div className='flex items-center justify-between gap-2'>
                    <CardTitle className='flex items-center gap-2 text-sm font-semibold'>
                      <TrendingUp className='size-4 text-primary' />
                      <span>{t('dashboard.charts.activityTitle')}</span>
                    </CardTitle>
                    {activity && (
                      <div className='flex items-center gap-1'>
                        <Badge variant='outline' className='font-mono text-[10px]'>
                          DAU {activity.todayDau}
                        </Badge>
                        <Badge variant='secondary' className='font-mono text-[10px]'>
                          MAU {activity.mau30d}
                        </Badge>
                      </div>
                    )}
                  </div>
                  <CardDescription className='text-xs'>
                    {t('dashboard.charts.activityDesc')}
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {activityQ.isError ? (
                    <QueryErrorBanner
                      error={activityQ.error}
                      onRetry={() => void activityQ.refetch()}
                      isRetrying={activityQ.isFetching}
                    />
                  ) : activityChartData.length === 0 ? (
                    <p className='py-12 text-center text-xs text-muted-foreground'>
                      {t('dashboard.charts.noData')}
                    </p>
                  ) : (
                    <div className='h-56 w-full'>
                      <ResponsiveContainer width='100%' height='100%'>
                        <LineChart
                          data={activityChartData}
                          margin={{ top: 8, right: 8, left: -16, bottom: 0 }}
                        >
                          <CartesianGrid strokeDasharray='3 3' className='stroke-muted' />
                          <XAxis dataKey='date' tick={{ fontSize: 10 }} />
                          <YAxis allowDecimals={false} tick={{ fontSize: 10 }} />
                          <Tooltip
                            contentStyle={{
                              backgroundColor: 'var(--popover)',
                              borderColor: 'var(--border)',
                              color: 'var(--popover-foreground)',
                              borderRadius: '0.5rem',
                            }}
                          />
                          <Legend wrapperStyle={{ fontSize: 11 }} />
                          <Line
                            type='monotone'
                            dataKey='dau'
                            name={t('dashboard.charts.dauSeries')}
                            stroke='#6366f1'
                            strokeWidth={2}
                            dot={false}
                          />
                          <Line
                            type='monotone'
                            dataKey='mau'
                            name={t('dashboard.charts.mauSeries')}
                            stroke='#0ea5e9'
                            strokeWidth={2}
                            dot={false}
                          />
                        </LineChart>
                      </ResponsiveContainer>
                    </div>
                  )}
                </CardContent>
              </Card>
            )}

            {canReadUsers && (
              <Card data-testid='dashboard-chart-security-posture'>
                <CardHeader className='pb-2'>
                  <div className='flex items-center justify-between gap-2'>
                    <CardTitle className='flex items-center gap-2 text-sm font-semibold'>
                      <ShieldAlert className='size-4 text-amber-600' />
                      <span>{t('dashboard.charts.securityPostureTitle')}</span>
                    </CardTitle>
                    {posture && (
                      <Badge
                        variant={posture.mfaCoveragePercent >= 80 ? 'secondary' : 'outline'}
                        className='font-mono text-[10px]'
                        data-testid='dashboard-mfa-compliance-badge'
                      >
                        {t('dashboard.charts.mfaBadge', {
                          pct: posture.mfaCoveragePercent.toFixed(0),
                        })}
                      </Badge>
                    )}
                  </div>
                  <CardDescription className='text-xs'>
                    {t('dashboard.charts.securityPostureDesc')}
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {postureQ.isError ? (
                    <QueryErrorBanner
                      error={postureQ.error}
                      onRetry={() => void postureQ.refetch()}
                      isRetrying={postureQ.isFetching}
                    />
                  ) : postureChartData.length === 0 ? (
                    <p className='py-12 text-center text-xs text-muted-foreground'>
                      {t('dashboard.charts.noData')}
                    </p>
                  ) : (
                    <div className='h-56 w-full'>
                      <ResponsiveContainer width='100%' height='100%'>
                        <BarChart
                          data={postureChartData}
                          margin={{ top: 8, right: 8, left: -16, bottom: 0 }}
                        >
                          <CartesianGrid strokeDasharray='3 3' className='stroke-muted' />
                          <XAxis dataKey='date' tick={{ fontSize: 10 }} />
                          <YAxis allowDecimals={false} tick={{ fontSize: 10 }} />
                          <Tooltip
                            contentStyle={{
                              backgroundColor: 'var(--popover)',
                              borderColor: 'var(--border)',
                              color: 'var(--popover-foreground)',
                              borderRadius: '0.5rem',
                            }}
                          />
                          <Legend wrapperStyle={{ fontSize: 11 }} />
                          <Bar
                            dataKey='failures'
                            name={t('dashboard.charts.loginFailures')}
                            fill='#f59e0b'
                            radius={[3, 3, 0, 0]}
                          />
                          <Bar
                            dataKey='lockouts'
                            name={t('dashboard.charts.lockouts')}
                            fill='#ef4444'
                            radius={[3, 3, 0, 0]}
                          />
                        </BarChart>
                      </ResponsiveContainer>
                    </div>
                  )}
                </CardContent>
              </Card>
            )}
          </div>
        )}

        {/* Top Spaces & Top Documents Ranking */}
        {canReadSpaces && (
          <Card data-testid='dashboard-top-analytics-card'>
            <CardHeader className='pb-3'>
              <CardTitle className='flex items-center gap-2 text-base'>
                <FileText className='size-4 text-primary' />
                <span>{t('dashboard.topAnalytics.title')}</span>
              </CardTitle>
              <CardDescription className='text-xs'>
                {t('dashboard.topAnalytics.desc', { days })}
              </CardDescription>
            </CardHeader>
            <CardContent>
              <Tabs defaultValue='spaces' className='space-y-3'>
                <TabsList>
                  <TabsTrigger value='spaces' data-testid='top-tab-spaces' className='tabular-nums'>
                    {t('dashboard.topAnalytics.spacesTab')} (
                    {topSpacesQ.isSuccess ? (topSpacesQ.data?.spaces.length ?? 0) : '—'})
                  </TabsTrigger>
                  <TabsTrigger value='docs' data-testid='top-tab-docs' className='tabular-nums'>
                    {t('dashboard.topAnalytics.docsTab')} (
                    {topSpacesQ.isSuccess ? (topSpacesQ.data?.nodes.length ?? 0) : '—'})
                  </TabsTrigger>
                </TabsList>

                <TabsContent value='spaces'>
                  <div className='rounded-md border'>
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t('spaces.name')}</TableHead>
                          <TableHead className='text-right'>
                            {t('dashboard.topAnalytics.colViews')}
                          </TableHead>
                          <TableHead className='text-right'>
                            {t('dashboard.topAnalytics.colDownloads')}
                          </TableHead>
                          <TableHead className='text-right'>
                            {t('dashboard.topAnalytics.colEdits')}
                          </TableHead>
                          <TableHead className='text-right'>
                            {t('dashboard.topAnalytics.colTotal')}
                          </TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {topSpacesQ.isError ? (
                          <QueryErrorTableRow
                            colSpan={5}
                            error={topSpacesQ.error}
                            onRetry={() => void topSpacesQ.refetch()}
                            isRetrying={topSpacesQ.isFetching}
                          />
                        ) : (topSpacesQ.data?.spaces ?? []).length === 0 ? (
                          <TableRow>
                            <TableCell
                              colSpan={5}
                              className='py-6 text-center text-xs text-muted-foreground'
                            >
                              {topSpacesQ.isLoading ? t('common.loading') : t('common.empty')}
                            </TableCell>
                          </TableRow>
                        ) : (
                          (topSpacesQ.data?.spaces ?? []).map((sp) => (
                            <TableRow key={sp.spaceId}>
                              <TableCell className='text-xs font-medium'>{sp.spaceName}</TableCell>
                              <TableCell className='text-right font-mono text-xs tabular-nums'>
                                {sp.views}
                              </TableCell>
                              <TableCell className='text-right font-mono text-xs tabular-nums'>
                                {sp.downloads}
                              </TableCell>
                              <TableCell className='text-right font-mono text-xs tabular-nums'>
                                {sp.edits}
                              </TableCell>
                              <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
                                {sp.totalHits}
                              </TableCell>
                            </TableRow>
                          ))
                        )}
                      </TableBody>
                    </Table>
                  </div>
                </TabsContent>

                <TabsContent value='docs'>
                  <div className='rounded-md border'>
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t('dashboard.topAnalytics.colDocument')}</TableHead>
                          <TableHead>{t('spaces.name')}</TableHead>
                          <TableHead className='text-right'>
                            {t('dashboard.topAnalytics.colViews')}
                          </TableHead>
                          <TableHead className='text-right'>
                            {t('dashboard.topAnalytics.colDownloads')}
                          </TableHead>
                          <TableHead className='text-right'>
                            {t('dashboard.topAnalytics.colEdits')}
                          </TableHead>
                          <TableHead className='text-right'>
                            {t('dashboard.topAnalytics.colTotal')}
                          </TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {topSpacesQ.isError ? (
                          <QueryErrorTableRow
                            colSpan={6}
                            error={topSpacesQ.error}
                            onRetry={() => void topSpacesQ.refetch()}
                            isRetrying={topSpacesQ.isFetching}
                          />
                        ) : (topSpacesQ.data?.nodes ?? []).length === 0 ? (
                          <TableRow>
                            <TableCell
                              colSpan={6}
                              className='py-6 text-center text-xs text-muted-foreground'
                            >
                              {topSpacesQ.isLoading ? t('common.loading') : t('common.empty')}
                            </TableCell>
                          </TableRow>
                        ) : (
                          (topSpacesQ.data?.nodes ?? []).map((nd) => (
                            <TableRow key={`${nd.spaceId}-${nd.nodeId}`}>
                              <TableCell className='text-xs font-medium'>{nd.nodeName}</TableCell>
                              <TableCell className='text-xs text-muted-foreground'>
                                {nd.spaceName}
                              </TableCell>
                              <TableCell className='text-right font-mono text-xs tabular-nums'>
                                {nd.views}
                              </TableCell>
                              <TableCell className='text-right font-mono text-xs tabular-nums'>
                                {nd.downloads}
                              </TableCell>
                              <TableCell className='text-right font-mono text-xs tabular-nums'>
                                {nd.edits}
                              </TableCell>
                              <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
                                {nd.totalHits}
                              </TableCell>
                            </TableRow>
                          ))
                        )}
                      </TableBody>
                    </Table>
                  </div>
                </TabsContent>
              </Tabs>
            </CardContent>
          </Card>
        )}

        <div className='grid gap-4 lg:grid-cols-2'>
          <Card>
            <CardHeader>
              <CardTitle className='flex items-center justify-between text-base'>
                <span className='flex items-center gap-2'>
                  <Activity className='size-4 text-primary' />
                  <span>{t('dashboard.serviceHealth')}</span>
                </span>
                {cluster && (
                  <Badge variant='outline' className='gap-1 font-mono text-xs'>
                    <Server className='size-3' />
                    {t('dashboard.clusterNodesSummary', {
                      online: cluster.onlineCount,
                      total: cluster.totalCount,
                    })}
                  </Badge>
                )}
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-3 text-sm'>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                <span>{t('dashboard.liveness')}</span>
                {renderProbeBadge(summary?.health.live)}
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                <span>{t('dashboard.readiness')}</span>
                {renderProbeBadge(summary?.health.ready)}
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className='flex items-center justify-between text-base'>
                <span className='flex items-center gap-2'>
                  <HardDrive className='size-4 text-primary' />
                  <span>{t('dashboard.storageSummaryTitle')}</span>
                </span>
                {canAccess('/storage') && (
                  <Button asChild variant='ghost' size='sm' className='h-7 text-xs'>
                    <Link to='/storage'>{t('nav.storage')}</Link>
                  </Button>
                )}
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-3 text-sm'>
              <div className='grid grid-cols-3 gap-2 text-xs'>
                <div className='rounded-lg border p-2.5'>
                  <p className='text-muted-foreground'>{t('storage.capacity.physicalUsed')}</p>
                  <p className='mt-1 text-base font-bold tabular-nums'>
                    {storage ? formatBytes(storage.uniquePhysicalBytes) : '—'}
                  </p>
                </div>
                <div className='rounded-lg border p-2.5'>
                  <p className='text-muted-foreground'>{t('storage.capacity.logicalUsed')}</p>
                  <p className='mt-1 text-base font-bold tabular-nums'>
                    {storage ? formatBytes(storage.logicalUsedBytes) : '—'}
                  </p>
                </div>
                <div className='rounded-lg border p-2.5'>
                  <p className='text-muted-foreground'>{t('storage.capacity.dedupRatio')}</p>
                  <p className='mt-1 text-base font-bold tabular-nums'>
                    {storage ? `${storage.deduplicationRatio.toFixed(2)}x` : '—'}
                  </p>
                </div>
              </div>
              <div className='flex flex-wrap gap-2 pt-1'>
                {canAccess('/users') && (
                  <Button asChild variant='outline' size='sm'>
                    <Link to='/users'>{t('users.createUser')}</Link>
                  </Button>
                )}
                {canAccess('/teams') && (
                  <Button asChild variant='outline' size='sm'>
                    <Link to='/teams'>{t('teams.createTeam')}</Link>
                  </Button>
                )}
                {canAccess('/spaces') && (
                  <Button asChild variant='outline' size='sm'>
                    <Link to='/spaces'>{t('spaces.createSpace')}</Link>
                  </Button>
                )}
                {canAccess('/acl') && (
                  <Button asChild variant='outline' size='sm'>
                    <Link to='/acl'>{t('nav.acl')}</Link>
                  </Button>
                )}
                {canAccess('/audit-logs') && (
                  <Button asChild variant='outline' size='sm'>
                    <Link to='/audit-logs'>{t('nav.auditLogs')}</Link>
                  </Button>
                )}
              </div>
            </CardContent>
          </Card>
        </div>

        <Card>
          <CardHeader>
            <CardTitle className='flex items-center gap-2 text-base'>
              <ShieldCheck className='size-4 text-primary' />
              <span>{t('dashboard.quickLinks')}</span>
            </CardTitle>
          </CardHeader>
          <CardContent className='flex flex-wrap gap-2'>
            {canAccess('/storage') && (
              <Button asChild variant='outline' size='sm'>
                <Link to='/storage'>{t('nav.storage')}</Link>
              </Button>
            )}
            {canAccess('/system') && (
              <Button asChild variant='outline' size='sm'>
                <Link to='/system'>{t('nav.system')}</Link>
              </Button>
            )}
            {canAccess('/system') && (
              <Button
                asChild
                variant='outline'
                size='sm'
                className='gap-1.5'
                data-testid='dashboard-quick-workspace-policies'
              >
                <Link to='/system' search={{ tab: 'runtime', namespace: 'site.portal' }}>
                  <SlidersHorizontal className='size-3.5 text-primary' />
                  <span>{t('dashboard.workspacePoliciesQuickAction')}</span>
                </Link>
              </Button>
            )}
            {canAccess('/rbac') && (
              <Button asChild variant='outline' size='sm'>
                <Link to='/rbac'>{t('nav.rbac')}</Link>
              </Button>
            )}
            {canAccess('/sync-clients') && (
              <Button asChild variant='outline' size='sm'>
                <Link to='/sync-clients'>{t('nav.syncClients')}</Link>
              </Button>
            )}
            {(canReadRetention || canAccess('/compliance')) && (
              <Button asChild variant='outline' size='sm' className='gap-1.5'>
                <Link to='/compliance'>
                  <Scale className='size-3.5' />
                  <span>{t('nav.compliance')}</span>
                </Link>
              </Button>
            )}
          </CardContent>
        </Card>
      </Main>

      <ActiveSessionsSheet open={sessionsOpen} onOpenChange={setSessionsOpen} />
    </>
  )
}
