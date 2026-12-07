import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  Activity,
  CheckCircle2,
  FolderKanban,
  Laptop,
  Network,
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
              <CardTitle className='flex items-center gap-2 text-base'>
                <Activity className='size-4 text-primary' />
                <span>{t('dashboard.serviceHealth')}</span>
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-3 text-sm'>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                <span>{t('dashboard.liveness')}</span>
                {healthQ.isSuccess ? (
                  <Badge variant='secondary' className='gap-1 text-emerald-700 dark:text-emerald-300'>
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
                  <Badge variant='secondary' className='gap-1 text-emerald-700 dark:text-emerald-300'>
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
              <CardTitle className='flex items-center gap-2 text-base'>
                <ShieldCheck className='size-4 text-primary' />
                <span>{t('dashboard.quickLinks')}</span>
              </CardTitle>
            </CardHeader>
            <CardContent className='flex flex-wrap gap-2'>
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
            </CardContent>
          </Card>
        </div>
      </Main>
    </>
  )
}
