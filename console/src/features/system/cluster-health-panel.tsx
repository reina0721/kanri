import { useQuery } from '@tanstack/react-query'
import { Activity, CheckCircle2, Cpu, Loader2, RefreshCw, Server, XCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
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

export function ClusterHealthPanel() {
  const { t } = useTranslation()

  const healthQ = useQuery({
    queryKey: ['admin-cluster-health'],
    queryFn: () => adminAPI.getClusterHealth(),
    staleTime: 10_000,
  })

  const nodesQ = useQuery({
    queryKey: ['admin-cluster-nodes'],
    queryFn: () => adminAPI.listClusterNodes(),
    staleTime: 10_000,
  })

  const health = healthQ.data
  const nodesOverview = nodesQ.data
  const nodes = nodesOverview?.nodes ?? []
  const probes = health?.probes ?? []

  const healthLoading = healthQ.isLoading
  const healthUnavailable = healthQ.isError || !health
  const nodesUnavailable = nodesQ.isLoading || nodesQ.isError || !nodesOverview

  return (
    <div className='space-y-4' data-testid='system-cluster-panel'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2'>
          <Badge
            variant={
              healthLoading || healthUnavailable
                ? 'outline'
                : health.live
                  ? 'secondary'
                  : 'destructive'
            }
            className='gap-1 px-2.5 py-1 text-xs'
          >
            {healthLoading ? (
              <Loader2 className='size-3.5 animate-spin text-muted-foreground' />
            ) : healthUnavailable ? (
              <Activity className='size-3.5 text-muted-foreground' />
            ) : health.live ? (
              <CheckCircle2 className='size-3.5 text-emerald-600' />
            ) : (
              <XCircle className='size-3.5' />
            )}
            {t('dashboard.liveness')}:{' '}
            {healthLoading
              ? t('common.loading')
              : healthUnavailable
                ? '—'
                : health.live
                  ? t('dashboard.healthy')
                  : t('dashboard.unhealthy')}
          </Badge>
          <Badge
            variant={
              healthLoading || healthUnavailable
                ? 'outline'
                : health.ready
                  ? 'secondary'
                  : 'destructive'
            }
            className='gap-1 px-2.5 py-1 text-xs'
          >
            {healthLoading ? (
              <Loader2 className='size-3.5 animate-spin text-muted-foreground' />
            ) : healthUnavailable ? (
              <Activity className='size-3.5 text-muted-foreground' />
            ) : health.ready ? (
              <CheckCircle2 className='size-3.5 text-emerald-600' />
            ) : (
              <XCircle className='size-3.5' />
            )}
            {t('dashboard.readiness')}:{' '}
            {healthLoading
              ? t('common.loading')
              : healthUnavailable
                ? '—'
                : health.ready
                  ? t('dashboard.healthy')
                  : t('dashboard.unhealthy')}
          </Badge>
          {health?.checkedAt && (
            <span className='text-xs text-muted-foreground'>
              {new Date(health.checkedAt).toLocaleTimeString()}
            </span>
          )}
        </div>
        <Button
          size='sm'
          variant='outline'
          onClick={() => {
            void healthQ.refetch()
            void nodesQ.refetch()
          }}
          disabled={healthQ.isFetching || nodesQ.isFetching}
        >
          <RefreshCw
            className={`mr-1.5 size-3.5 ${
              healthQ.isFetching || nodesQ.isFetching ? 'animate-spin' : ''
            }`}
          />
          {t('common.refresh')}
        </Button>
      </div>

      {(healthQ.isError || nodesQ.isError) && (
        <div className='rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive'>
          {parseAdminError(healthQ.error ?? nodesQ.error).message}
        </div>
      )}

      {/* Cluster Node Summary KPIs */}
      <div className='grid gap-4 sm:grid-cols-4'>
        <Card>
          <CardContent className='pt-5'>
            <p className='text-xs text-muted-foreground'>{t('system.cluster.totalNodes')}</p>
            <p className='mt-1 text-2xl font-bold tabular-nums'>
              {nodesUnavailable ? '—' : nodesOverview.totalCount}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className='pt-5'>
            <p className='text-xs text-muted-foreground'>{t('system.cluster.onlineNodes')}</p>
            <p className='mt-1 text-2xl font-bold text-emerald-600 tabular-nums'>
              {nodesUnavailable ? '—' : nodesOverview.onlineCount}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className='pt-5'>
            <p className='text-xs text-muted-foreground'>{t('system.cluster.staleNodes')}</p>
            <p className='mt-1 text-2xl font-bold text-amber-600 tabular-nums'>
              {nodesUnavailable ? '—' : nodesOverview.staleCount}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className='pt-5'>
            <p className='text-xs text-muted-foreground'>{t('system.cluster.offlineNodes')}</p>
            <p className='mt-1 text-2xl font-bold text-destructive tabular-nums'>
              {nodesUnavailable ? '—' : nodesOverview.offlineCount}
            </p>
          </CardContent>
        </Card>
      </div>

      {/* Node Registry Table */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Server className='size-4 text-primary' />
            <span>{t('system.cluster.nodesTitle')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>
            {t('system.cluster.nodesDesc', {
              interval: nodesOverview?.heartbeatIntervalSeconds ?? 15,
              stale: nodesOverview?.staleThresholdSeconds ?? 45,
            })}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('system.cluster.colNodeId')}</TableHead>
                  <TableHead>{t('system.cluster.colRole')}</TableHead>
                  <TableHead>{t('system.cluster.colHost')}</TableHead>
                  <TableHead>{t('system.cluster.colRuntime')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead>{t('system.cluster.colHeartbeat')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {nodes.length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={6}
                      className='py-6 text-center text-xs text-muted-foreground'
                    >
                      {nodesQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  nodes.map((nd) => (
                    <TableRow key={nd.nodeId}>
                      <TableCell className='font-mono text-xs font-medium'>{nd.nodeId}</TableCell>
                      <TableCell>
                        <Badge variant='outline' className='font-mono text-[10px]'>
                          {nd.role}
                        </Badge>
                      </TableCell>
                      <TableCell className='text-xs'>
                        <div>{nd.hostname}</div>
                        <div className='font-mono text-[10px] text-muted-foreground'>
                          PID {nd.pid}
                        </div>
                      </TableCell>
                      <TableCell className='font-mono text-xs text-muted-foreground'>
                        <span className='inline-flex items-center gap-1'>
                          <Cpu className='size-3' />
                          {nd.goVersion} · {nd.os}/{nd.arch}
                        </span>
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant={
                            nd.status === 'online'
                              ? 'secondary'
                              : nd.status === 'offline'
                                ? 'destructive'
                                : 'outline'
                          }
                          className={
                            nd.status === 'online'
                              ? 'text-emerald-700 dark:text-emerald-300'
                              : nd.status === 'stale'
                                ? 'text-amber-700 dark:text-amber-300'
                                : ''
                          }
                        >
                          {nd.status}
                        </Badge>
                      </TableCell>
                      <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                        {new Date(nd.lastHeartbeatAt).toLocaleString()}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* Per-Probe Latency Breakdown */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Activity className='size-4 text-primary' />
            <span>{t('system.cluster.probesTitle')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>{t('system.cluster.probesDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('system.cluster.colProbeId')}</TableHead>
                  <TableHead>{t('system.cluster.colProbeOwner')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead>{t('system.cluster.colLatency')}</TableHead>
                  <TableHead>{t('system.cluster.colDetail')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {probes.length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={5}
                      className='py-6 text-center text-xs text-muted-foreground'
                    >
                      {healthQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  probes.map((pr) => (
                    <TableRow key={pr.id}>
                      <TableCell className='font-mono text-xs font-medium'>{pr.id}</TableCell>
                      <TableCell className='font-mono text-xs text-muted-foreground'>
                        {pr.owner || '—'}
                      </TableCell>
                      <TableCell>
                        <Badge variant={pr.ok ? 'secondary' : 'destructive'} className='text-[10px]'>
                          {pr.ok ? 'OK' : 'FAIL'}
                        </Badge>
                      </TableCell>
                      <TableCell className='font-mono text-xs tabular-nums'>{pr.latencyMs} ms</TableCell>
                      <TableCell
                        className='max-w-md whitespace-pre-wrap break-words text-xs text-destructive'
                        title={pr.error || undefined}
                      >
                        {pr.error || '—'}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
