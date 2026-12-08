import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  Activity,
  CheckCircle2,
  FolderKanban,
  HardDrive,
  Laptop,
  Network,
  Server,
  ShieldCheck,
  Users,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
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

export function Dashboard() {
  const { t } = useTranslation()

  const usersQ = useQuery({
    queryKey: ['admin-users-summary'],
    queryFn: () => adminAPI.listAdminUsers({ page: 1, pageSize: 10 }),
  })
  const teamsQ = useQuery({
    queryKey: ['admin-teams-summary'],
    queryFn: () => adminAPI.listTeams(),
  })
  const spacesQ = useQuery({
    queryKey: ['admin-spaces-summary'],
    queryFn: () => adminAPI.adminListSpaces(true),
  })
  const clientsQ = useQuery({
    queryKey: ['admin-clients-summary'],
    queryFn: () => adminAPI.adminListSyncClients({ page: 1, pageSize: 10 }),
  })
  const healthQ = useQuery({
    queryKey: ['probe-healthz'],
    queryFn: () => adminAPI.checkHealthz(),
  })
  const readyQ = useQuery({
    queryKey: ['probe-readyz'],
    queryFn: () => adminAPI.checkReadyz(),
  })
  const storageQ = useQuery({
    queryKey: ['admin-storage-usage-global'],
    queryFn: () => adminAPI.getGlobalStorageUsage(),
    retry: false,
  })
  const clusterNodesQ = useQuery({
    queryKey: ['admin-cluster-nodes'],
    queryFn: () => adminAPI.listClusterNodes(),
    retry: false,
  })

  const stats = [
    {
      title: t('dashboard.usersCard'),
      value: usersQ.data?.page?.total ?? usersQ.data?.items.length ?? '—',
      icon: Users,
      to: '/users' as const,
    },
    {
      title: t('dashboard.teamsCard'),
      value: teamsQ.data?.length ?? '—',
      icon: Network,
      to: '/teams' as const,
    },
    {
      title: t('dashboard.spacesCard'),
      value: spacesQ.data?.length ?? '—',
      icon: FolderKanban,
      to: '/spaces' as const,
    },
    {
      title: t('dashboard.clientsCard'),
      value: clientsQ.data?.page?.total ?? clientsQ.data?.items.length ?? '—',
      icon: Laptop,
      to: '/sync-clients' as const,
    },
  ]

  const storage = storageQ.data
  const cluster = clusterNodesQ.data

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('dashboard.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('dashboard.subtitle')}</p>
        </div>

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
                {healthQ.isSuccess ? (
                  <Badge
                    variant='secondary'
                    className='gap-1 text-emerald-700 dark:text-emerald-300'
                  >
                    <CheckCircle2 className='size-3.5' />
                    {t('dashboard.healthy')}
                  </Badge>
                ) : (
                  <Badge variant='destructive' className='gap-1'>
                    <XCircle className='size-3.5' />
                    {t('dashboard.unhealthy')}
                  </Badge>
                )}
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                <span>{t('dashboard.readiness')}</span>
                {readyQ.isSuccess ? (
                  <Badge
                    variant='secondary'
                    className='gap-1 text-emerald-700 dark:text-emerald-300'
                  >
                    <CheckCircle2 className='size-3.5' />
                    {t('dashboard.healthy')}
                  </Badge>
                ) : (
                  <Badge variant='destructive' className='gap-1'>
                    <XCircle className='size-3.5' />
                    {t('dashboard.unhealthy')}
                  </Badge>
                )}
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
