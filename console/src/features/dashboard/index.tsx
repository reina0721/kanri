import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  FolderKanban,
  HardDrive,
  Laptop,
  Loader2,
  Network,
  RefreshCw,
  Server,
  ShieldCheck,
  Users,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { KanriAdminError, parseAdminError } from '@/lib/api-client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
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

  const summaryQ = useQuery({
    queryKey: ['admin-dashboard-summary'],
    queryFn: loadDashboardSummary,
    staleTime: 10_000,
  })
  const summary = summaryQ.data
  const isLoading = summaryQ.isPending
  const isError = summaryQ.isError
  const errorInfo = isError ? parseAdminError(summaryQ.error) : null

  const stats = [
    {
      title: t('dashboard.usersCard'),
      value: summary?.usersCount ?? '—',
      icon: Users,
      to: '/users' as const,
    },
    {
      title: t('dashboard.teamsCard'),
      value: summary?.teamsCount ?? '—',
      icon: Network,
      to: '/teams' as const,
    },
    {
      title: t('dashboard.spacesCard'),
      value: summary?.spacesCount ?? '—',
      icon: FolderKanban,
      to: '/spaces' as const,
    },
    {
      title: t('dashboard.clientsCard'),
      value: summary?.syncClientsCount ?? '—',
      icon: Laptop,
      to: '/sync-clients' as const,
    },
  ]

  const storage = summary?.storage
  const cluster = summary?.cluster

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
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('dashboard.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('dashboard.subtitle')}</p>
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
                    <div className='text-2xl font-bold'>{item.value}</div>
                  </CardContent>
                </Card>
              </Link>
            )
          })}
        </div>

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
                <Button asChild variant='ghost' size='sm' className='h-7 text-xs'>
                  <Link to='/storage'>{t('nav.storage')}</Link>
                </Button>
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-3 text-sm'>
              <div className='grid grid-cols-3 gap-2 text-xs'>
                <div className='rounded-lg border p-2.5'>
                  <p className='text-muted-foreground'>{t('storage.capacity.physicalUsed')}</p>
                  <p className='mt-1 text-base font-bold'>
                    {storage ? formatBytes(storage.uniquePhysicalBytes) : '—'}
                  </p>
                </div>
                <div className='rounded-lg border p-2.5'>
                  <p className='text-muted-foreground'>{t('storage.capacity.logicalUsed')}</p>
                  <p className='mt-1 text-base font-bold'>
                    {storage ? formatBytes(storage.logicalUsedBytes) : '—'}
                  </p>
                </div>
                <div className='rounded-lg border p-2.5'>
                  <p className='text-muted-foreground'>{t('storage.capacity.dedupRatio')}</p>
                  <p className='mt-1 text-base font-bold'>
                    {storage ? `${storage.deduplicationRatio.toFixed(2)}x` : '—'}
                  </p>
                </div>
              </div>
              <div className='flex flex-wrap gap-2 pt-1'>
                <Button asChild variant='outline' size='sm'>
                  <Link to='/users'>{t('users.createUser')}</Link>
                </Button>
                <Button asChild variant='outline' size='sm'>
                  <Link to='/teams'>{t('teams.createTeam')}</Link>
                </Button>
                <Button asChild variant='outline' size='sm'>
                  <Link to='/spaces'>{t('spaces.createSpace')}</Link>
                </Button>
                <Button asChild variant='outline' size='sm'>
                  <Link to='/acl'>{t('nav.acl')}</Link>
                </Button>
                <Button asChild variant='outline' size='sm'>
                  <Link to='/audit-logs'>{t('nav.auditLogs')}</Link>
                </Button>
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
            <Button asChild variant='outline' size='sm'>
              <Link to='/storage'>{t('nav.storage')}</Link>
            </Button>
            <Button asChild variant='outline' size='sm'>
              <Link to='/system'>{t('nav.system')}</Link>
            </Button>
            <Button asChild variant='outline' size='sm'>
              <Link to='/rbac'>{t('nav.rbac')}</Link>
            </Button>
            <Button asChild variant='outline' size='sm'>
              <Link to='/sync-clients'>{t('nav.syncClients')}</Link>
            </Button>
          </CardContent>
        </Card>
      </Main>
    </>
  )
}
