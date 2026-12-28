import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronLeft,
  ChevronRight,
  Clock,
  Database,
  HardDrive,
  Layers,
  Loader2,
  Play,
  RefreshCw,
  RotateCcw,
  Scale,
  Square,
  Trash2,
} from 'lucide-react'
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Legend,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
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
import { ConfirmDialog } from '@/components/confirm-dialog'
import { QueryErrorBanner, QueryErrorTableRow } from '@/components/query-error-state'

function formatBytes(bytes?: number): string {
  if (bytes === undefined || bytes === null || !Number.isFinite(bytes)) return '—'
  if (bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

function formatInterval(ms: number): string {
  if (!ms || ms <= 0) return '—'
  const sec = Math.round(ms / 1000)
  if (sec < 60) return `${sec}s`
  const mins = Math.round(sec / 60)
  if (mins < 60) return `${mins}m`
  const hrs = (mins / 60).toFixed(mins % 60 === 0 ? 0 : 1)
  return `${hrs}h`
}

function summarizeJobResult(result?: Record<string, unknown>): string {
  if (!result || Object.keys(result).length === 0) return '—'
  const parts: string[] = []
  for (const [k, v] of Object.entries(result)) {
    if (k.toLowerCase().includes('bytes') && typeof v === 'number') {
      parts.push(`${k}: ${formatBytes(v)}`)
    } else {
      parts.push(`${k}: ${String(v)}`)
    }
  }
  return parts.join(' · ')
}

export function CapacityGcPanel() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWriteStorage = useAuthStore((s) => s.hasPermission('admin.storage.write'))
  const canWriteJobs = useAuthStore((s) =>
    s.hasPermission('admin.storage.write', 'admin.jobs.write'),
  )
  const [jobKindFilter, setJobKindFilter] = useState('')
  const [jobsPage, setJobsPage] = useState(1)
  const jobsPageSize = 20
  const [historyDays, setHistoryDays] = useState<7 | 30 | 90>(30)
  const [triggeringId, setTriggeringId] = useState<string | null>(null)
  const [mutatingJobId, setMutatingJobId] = useState<string | null>(null)
  const [reconcileConfirmOpen, setReconcileConfirmOpen] = useState(false)
  const [triggerConfirmSchedule, setTriggerConfirmSchedule] =
    useState<adminAPI.JobScheduleRecord | null>(null)
  const [cancelConfirmJob, setCancelConfirmJob] = useState<adminAPI.AdminJobRecord | null>(null)

  const globalQ = useQuery({
    queryKey: ['admin-storage-usage-global'],
    queryFn: () => adminAPI.getGlobalStorageUsage(),
  })

  const historyQ = useQuery({
    queryKey: ['admin-storage-usage-history', historyDays],
    queryFn: () => adminAPI.getStorageUsageHistory(historyDays),
    staleTime: 30_000,
    retry: false,
  })

  const deptQ = useQuery({
    queryKey: ['admin-storage-usage-depts'],
    queryFn: () => adminAPI.getDepartmentStorageUsage(),
  })

  const gcStatsQ = useQuery({
    queryKey: ['admin-storage-gc-stats'],
    queryFn: () => adminAPI.getStorageGCStats(),
    staleTime: 10_000,
  })

  const spacesQ = useQuery({
    queryKey: ['admin-spaces', { includeArchived: true }],
    queryFn: () => adminAPI.adminListSpaces(true),
  })

  const schedulesQ = useQuery({
    queryKey: ['admin-job-schedules'],
    queryFn: () => adminAPI.listJobSchedules(),
    staleTime: 10_000,
  })

  const jobsQ = useQuery({
    queryKey: ['admin-jobs', jobKindFilter, jobsPage, jobsPageSize],
    queryFn: () =>
      adminAPI.listAdminJobs({
        kind: jobKindFilter || undefined,
        page: jobsPage,
        pageSize: jobsPageSize,
      }),
    staleTime: 10_000,
  })

  const reconcileMut = useMutation({
    mutationFn: () => adminAPI.reconcileStorageUsage(),
    onSuccess: (res) => {
      toast.success(t('storage.capacity.reconcileDone', { count: res.reconciledSpaces }))
      setReconcileConfirmOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-global'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
      void qc.invalidateQueries({ queryKey: ['admin-spaces'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleCancelJob = async (jobId: string) => {
    setMutatingJobId(jobId)
    try {
      await adminAPI.cancelAdminJob(jobId)
      toast.success(t('storage.capacity.jobCanceled'))
      setCancelConfirmJob(null)
      void qc.invalidateQueries({ queryKey: ['admin-jobs'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setMutatingJobId(null)
    }
  }

  const handleRetryJob = async (jobId: string) => {
    setMutatingJobId(jobId)
    try {
      await adminAPI.retryAdminJob(jobId, true)
      toast.success(t('storage.capacity.jobRetried'))
      void qc.invalidateQueries({ queryKey: ['admin-jobs'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setMutatingJobId(null)
    }
  }

  const handleTriggerSchedule = async (scheduleId: string) => {
    setTriggeringId(scheduleId)
    try {
      const res = await adminAPI.triggerJobSchedule(scheduleId)
      toast.success(t('storage.capacity.jobTriggered', { id: res.scheduleId }))
      setTriggerConfirmSchedule(null)
      void qc.invalidateQueries({ queryKey: ['admin-job-schedules'] })
      void qc.invalidateQueries({ queryKey: ['admin-jobs'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-gc-stats'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTriggeringId(null)
    }
  }

  const global = globalQ.data
  const gc = gcStatsQ.data
  const spaces = spacesQ.data ?? []
  const schedules = schedulesQ.data ?? []
  const jobs = jobsQ.data?.items ?? []
  const jobsPageMeta = jobsQ.data?.page

  const historyChartData = useMemo(
    () =>
      (historyQ.data ?? []).map((pt) => ({
        date: pt.date.slice(5),
        logicalMB: Number((pt.logicalUsedBytes / (1024 * 1024)).toFixed(2)),
        physicalMB: Number((pt.uniquePhysicalBytes / (1024 * 1024)).toFixed(2)),
      })),
    [historyQ.data],
  )

  const deptChartData = useMemo(() => {
    const depts = deptQ.data ?? []
    return depts
      .filter((d) => d.subtreeLogicalBytes > 0 || d.subtreeUniquePhysicalBytes > 0)
      .sort((a, b) => b.subtreeLogicalBytes - a.subtreeLogicalBytes)
      .slice(0, 10)
      .map((d) => ({
        name: d.name,
        logicalMB: Number((d.subtreeLogicalBytes / (1024 * 1024)).toFixed(2)),
        physicalMB: Number((d.subtreeUniquePhysicalBytes / (1024 * 1024)).toFixed(2)),
      }))
  }, [deptQ.data])

  const totalLogical =
    (global?.logicalUsedBytes ?? 0) +
    (global?.trashUsedBytes ?? 0) +
    (global?.historyUsedBytes ?? 0)

  return (
    <div className='space-y-6' data-testid='storage-capacity-gc-panel'>
      {/* Global Capacity & GC KPI Row */}
      <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
        <Card>
          <CardContent className='pt-6'>
            <div className='flex items-center justify-between'>
              <span className='text-xs text-muted-foreground'>
                {t('storage.capacity.physicalUsed')}
              </span>
              <HardDrive className='size-4 text-primary' />
            </div>
            <p className='mt-2 text-2xl font-bold tabular-nums' data-testid='capacity-physical-bytes'>
              {globalQ.isLoading || globalQ.isError || !global
                ? '—'
                : formatBytes(global.uniquePhysicalBytes)}
            </p>
            <p className='mt-1 text-xs text-muted-foreground tabular-nums'>
              {globalQ.isLoading || globalQ.isError || !global
                ? '—'
                : t('storage.capacity.blobCountMeta', { count: global.blobCount })}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardContent className='pt-6'>
            <div className='flex items-center justify-between'>
              <span className='text-xs text-muted-foreground'>
                {t('storage.capacity.logicalUsed')}
              </span>
              <Layers className='size-4 text-blue-600' />
            </div>
            <p className='mt-2 text-2xl font-bold tabular-nums'>
              {globalQ.isLoading || globalQ.isError || !global ? '—' : formatBytes(totalLogical)}
            </p>
            <p className='mt-1 text-xs text-muted-foreground tabular-nums'>
              {globalQ.isLoading || globalQ.isError || !global
                ? '—'
                : t('storage.capacity.trashHistoryMeta', {
                    trash: formatBytes(global.trashUsedBytes),
                    history: formatBytes(global.historyUsedBytes),
                  })}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardContent className='pt-6'>
            <div className='flex items-center justify-between'>
              <span className='text-xs text-muted-foreground'>
                {t('storage.capacity.dedupRatio')}
              </span>
              <Database className='size-4 text-emerald-600' />
            </div>
            <p className='mt-2 text-2xl font-bold tabular-nums'>
              {globalQ.isLoading || globalQ.isError || !global
                ? '—'
                : global.deduplicationRatio
                  ? `${global.deduplicationRatio.toFixed(2)}x`
                  : '1.00x'}
            </p>
            <p className='mt-1 text-xs text-muted-foreground tabular-nums'>
              {globalQ.isLoading || globalQ.isError || !global
                ? '—'
                : global.globalQuotaBytes
                  ? `${global.usagePercent.toFixed(1)}% / ${formatBytes(global.globalQuotaBytes)}`
                  : t('storage.capacity.noGlobalQuota')}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardContent className='pt-6'>
            <div className='flex items-center justify-between'>
              <span className='text-xs text-muted-foreground'>
                {t('storage.capacity.pendingGc')}
              </span>
              <Trash2 className='size-4 text-amber-600' />
            </div>
            <p className='mt-2 text-2xl font-bold tabular-nums' data-testid='capacity-gc-pending'>
              {gcStatsQ.isLoading || gcStatsQ.isError || !gc ? '—' : gc.pendingGcCount}
            </p>
            <p className='mt-1 text-xs text-muted-foreground tabular-nums'>
              {gcStatsQ.isLoading || gcStatsQ.isError || !gc
                ? '—'
                : `${formatBytes(gc.pendingGcBytes)} · ${t('storage.capacity.gcGraceMeta', {
                    grace: gc.gcGraceHours,
                    interval: gc.gcSweepIntervalHours,
                  })}`}
            </p>
          </CardContent>
        </Card>
      </div>

      {/* Daily Capacity Growth AreaChart */}
      <Card data-testid='storage-capacity-history-card'>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-2'>
          <div>
            <CardTitle className='text-base'>{t('storage.capacity.historyChartTitle')}</CardTitle>
            <CardDescription className='text-xs'>
              {t('storage.capacity.historyChartDesc')}
            </CardDescription>
          </div>
          <div className='flex items-center gap-1 rounded-md border bg-background p-0.5'>
            {([7, 30, 90] as const).map((d) => (
              <Button
                key={d}
                type='button'
                size='sm'
                variant={historyDays === d ? 'secondary' : 'ghost'}
                className='h-7 px-2.5 text-xs'
                onClick={() => setHistoryDays(d)}
                data-testid={`storage-history-range-${d}d`}
              >
                {t('dashboard.rangeDays', { days: d })}
              </Button>
            ))}
          </div>
        </CardHeader>
        <CardContent>
          {historyQ.isError ? (
            <QueryErrorBanner
              error={historyQ.error}
              onRetry={() => void historyQ.refetch()}
              isRetrying={historyQ.isFetching}
            />
          ) : historyChartData.length === 0 ? (
            <p className='py-8 text-center text-xs text-muted-foreground'>
              {t('storage.capacity.historyChartEmpty')}
            </p>
          ) : (
            <div className='h-60 w-full'>
              <ResponsiveContainer width='100%' height='100%'>
                <AreaChart
                  data={historyChartData}
                  margin={{ top: 8, right: 16, left: 0, bottom: 8 }}
                >
                  <CartesianGrid strokeDasharray='3 3' className='stroke-muted' />
                  <XAxis dataKey='date' tick={{ fontSize: 11 }} />
                  <YAxis tick={{ fontSize: 11 }} unit=' MB' />
                  <Tooltip
                    contentStyle={{
                      backgroundColor: 'var(--popover)',
                      borderColor: 'var(--border)',
                      color: 'var(--popover-foreground)',
                      borderRadius: '0.5rem',
                    }}
                  />
                  <Legend wrapperStyle={{ fontSize: 12 }} />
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

      {/* Department Storage BarChart */}
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-2'>
          <div>
            <CardTitle className='text-base'>{t('storage.capacity.deptChartTitle')}</CardTitle>
            <CardDescription className='text-xs'>
              {t('storage.capacity.deptChartDesc')}
            </CardDescription>
          </div>
          {canWriteStorage && (
            <Button
              size='sm'
              variant='outline'
              disabled={reconcileMut.isPending}
              onClick={() => setReconcileConfirmOpen(true)}
              data-testid='storage-reconcile-btn'
            >
              {reconcileMut.isPending ? (
                <Loader2 className='mr-1.5 size-3.5 animate-spin' />
              ) : (
                <Scale className='mr-1.5 size-3.5' />
              )}
              {t('storage.capacity.reconcileBtn')}
            </Button>
          )}
        </CardHeader>
        <CardContent>
          {deptQ.isError ? (
            <QueryErrorBanner
              error={deptQ.error}
              onRetry={() => void deptQ.refetch()}
              isRetrying={deptQ.isFetching}
            />
          ) : deptChartData.length === 0 ? (
            <p className='py-8 text-center text-xs text-muted-foreground'>
              {t('storage.capacity.deptChartEmpty')}
            </p>
          ) : (
            <div className='h-64 w-full'>
              <ResponsiveContainer width='100%' height='100%'>
                <BarChart data={deptChartData} margin={{ top: 8, right: 16, left: 0, bottom: 8 }}>
                  <CartesianGrid strokeDasharray='3 3' className='stroke-muted' />
                  <XAxis dataKey='name' tick={{ fontSize: 11 }} />
                  <YAxis tick={{ fontSize: 11 }} unit=' MB' />
                  <Tooltip
                    contentStyle={{
                      backgroundColor: 'var(--popover)',
                      borderColor: 'var(--border)',
                      color: 'var(--popover-foreground)',
                      borderRadius: '0.5rem',
                    }}
                  />
                  <Legend wrapperStyle={{ fontSize: 12 }} />
                  <Bar
                    dataKey='logicalMB'
                    name={t('storage.capacity.chartLogical')}
                    fill='#3b82f6'
                    radius={[4, 4, 0, 0]}
                  />
                  <Bar
                    dataKey='physicalMB'
                    name={t('storage.capacity.chartPhysical')}
                    fill='#10b981'
                    radius={[4, 4, 0, 0]}
                  />
                </BarChart>
              </ResponsiveContainer>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Space Usage Breakdown Table */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='text-base'>{t('storage.capacity.spacesTableTitle')}</CardTitle>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('spaces.name')}</TableHead>
                  <TableHead>{t('storage.capacity.colLogical')}</TableHead>
                  <TableHead>{t('storage.capacity.colTrash')}</TableHead>
                  <TableHead>{t('storage.capacity.colHistory')}</TableHead>
                  <TableHead>{t('storage.capacity.colPhysical')}</TableHead>
                  <TableHead>{t('storage.capacity.colQuota')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {spacesQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={6}
                    error={spacesQ.error}
                    onRetry={() => void spacesQ.refetch()}
                    isRetrying={spacesQ.isFetching}
                  />
                ) : spaces.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className='py-6 text-center text-xs text-muted-foreground'>
                      {spacesQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  spaces.map((sp) => (
                    <TableRow key={sp.spaceId}>
                      <TableCell className='text-xs font-medium'>
                        <div>{sp.name}</div>
                        <div className='font-mono text-[10px] text-muted-foreground'>/{sp.slug}</div>
                      </TableCell>
                      <TableCell className='font-mono text-xs tabular-nums'>
                        {formatBytes(sp.logicalUsedBytes)}
                      </TableCell>
                      <TableCell className='font-mono text-xs tabular-nums'>
                        {formatBytes(sp.trashUsedBytes)}
                      </TableCell>
                      <TableCell className='font-mono text-xs tabular-nums'>
                        {formatBytes(sp.historyUsedBytes)}
                      </TableCell>
                      <TableCell className='font-mono text-xs tabular-nums'>
                        {formatBytes(sp.uniquePhysicalBytes)}
                      </TableCell>
                      <TableCell className='font-mono text-xs tabular-nums'>
                        {sp.quotaBytes && sp.quotaBytes > 0 ? formatBytes(sp.quotaBytes) : '∞'}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* Scheduled Background Jobs & Manual Trigger */}
      <Card>
        <CardHeader className='flex flex-row items-center justify-between pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <Clock className='size-4 text-primary' />
              <span>{t('storage.capacity.schedulesTitle')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>
              {t('storage.capacity.schedulesDesc')}
            </CardDescription>
          </div>
          <Button
            size='sm'
            variant='outline'
            onClick={() => {
              void schedulesQ.refetch()
              void jobsQ.refetch()
              void gcStatsQ.refetch()
            }}
          >
            <RefreshCw className='mr-1.5 size-3.5' />
            {t('common.refresh')}
          </Button>
        </CardHeader>
        <CardContent className='space-y-4'>
          {schedulesQ.isError ? (
            <QueryErrorBanner
              error={schedulesQ.error}
              onRetry={() => void schedulesQ.refetch()}
              isRetrying={schedulesQ.isFetching}
            />
          ) : schedules.length === 0 ? (
            <p className='py-4 text-center text-xs text-muted-foreground'>{t('common.empty')}</p>
          ) : (
            <div className='grid gap-3 md:grid-cols-3'>
              {schedules.map((sch) => (
                <div
                  key={sch.scheduleId}
                  className='flex flex-col justify-between gap-2 rounded-lg border p-3 text-xs'
                  data-testid={`job-schedule-card-${sch.scheduleId}`}
                >
                  <div className='space-y-1'>
                    <div className='flex items-center justify-between gap-2'>
                      <span className='font-mono font-semibold'>{sch.scheduleId}</span>
                      <Badge variant='outline' className='font-mono text-[10px]'>
                        {formatInterval(sch.intervalMs)}
                      </Badge>
                    </div>
                    <p className='font-mono text-[11px] text-muted-foreground'>{sch.kind}</p>
                    <p className='text-[11px] text-muted-foreground'>
                      {t('storage.capacity.lastRun')}:{' '}
                      {sch.lastRunAt ? new Date(sch.lastRunAt).toLocaleString() : '—'}
                    </p>
                    <p className='text-[11px] text-muted-foreground'>
                      {t('storage.capacity.nextRun')}:{' '}
                      {sch.nextRunAt ? new Date(sch.nextRunAt).toLocaleString() : '—'}
                    </p>
                  </div>
                  {canWriteJobs && (
                    <Button
                      size='sm'
                      variant='secondary'
                      className='h-7 w-full text-xs'
                      disabled={triggeringId === sch.scheduleId}
                      onClick={() => setTriggerConfirmSchedule(sch)}
                      data-testid={`trigger-schedule-${sch.scheduleId}`}
                    >
                      {triggeringId === sch.scheduleId ? (
                        <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                      ) : (
                        <Play className='mr-1.5 size-3.5' />
                      )}
                      {t('storage.capacity.runNowBtn')}
                    </Button>
                  )}
                </div>
              ))}
            </div>
          )}

          {/* Execution History */}
          <div className='space-y-2 border-t pt-4'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <h4 className='text-sm font-semibold'>{t('storage.capacity.jobHistoryTitle')}</h4>
              <select
                value={jobKindFilter}
                onChange={(e) => {
                  setJobKindFilter(e.target.value)
                  setJobsPage(1)
                }}
                className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
              >
                <option value=''>{t('storage.capacity.allJobKinds')}</option>
                {Array.from(new Set(schedules.map((s) => s.kind))).map((k) => (
                  <option key={k} value={k}>
                    {k}
                  </option>
                ))}
              </select>
            </div>
            <div className='rounded-md border'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('storage.capacity.jobKindCol')}</TableHead>
                    <TableHead>{t('common.status')}</TableHead>
                    <TableHead>{t('storage.capacity.jobResultCol')}</TableHead>
                    <TableHead>{t('storage.capacity.jobTimeCol')}</TableHead>
                    <TableHead className='text-right'>{t('common.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {jobsQ.isError ? (
                    <QueryErrorTableRow
                      colSpan={5}
                      error={jobsQ.error}
                      onRetry={() => void jobsQ.refetch()}
                      isRetrying={jobsQ.isFetching}
                    />
                  ) : jobs.length === 0 ? (
                    <TableRow>
                      <TableCell
                        colSpan={5}
                        className='py-6 text-center text-xs text-muted-foreground'
                      >
                        {jobsQ.isLoading ? t('common.loading') : t('common.empty')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    jobs.map((job) => {
                      const canCancel = job.state === 'pending' || job.state === 'running'
                      const canRetry =
                        job.state === 'failed' ||
                        job.state === 'manual' ||
                        job.state === 'canceled'
                      return (
                        <TableRow key={job.id}>
                          <TableCell className='font-mono text-xs'>
                            <div>{job.kind}</div>
                            <div className='text-[10px] text-muted-foreground'>{job.queue}</div>
                          </TableCell>
                          <TableCell>
                            <Badge
                              variant={
                                job.state === 'failed'
                                  ? 'destructive'
                                  : job.state === 'succeeded'
                                    ? 'secondary'
                                    : 'outline'
                              }
                              className='text-[10px]'
                            >
                              {job.state}
                            </Badge>
                          </TableCell>
                          <TableCell className='max-w-xs text-xs'>
                            {job.lastError ? (
                              <span className='text-destructive'>{job.lastError}</span>
                            ) : (
                              <span className='font-mono text-[11px] text-muted-foreground'>
                                {summarizeJobResult(job.result)}
                              </span>
                            )}
                          </TableCell>
                          <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                            {new Date(job.finishedAt || job.updatedAt || job.createdAt).toLocaleString()}
                          </TableCell>
                          <TableCell className='text-right'>
                            <div className='flex justify-end gap-1'>
                              {canWriteJobs && canCancel && (
                                <Button
                                  size='sm'
                                  variant='outline'
                                  className='h-7 px-2 text-xs text-destructive'
                                  disabled={mutatingJobId === job.id}
                                  onClick={() => setCancelConfirmJob(job)}
                                  data-testid={`job-cancel-${job.id}`}
                                >
                                  {mutatingJobId === job.id ? (
                                    <Loader2 className='mr-1 size-3 animate-spin' />
                                  ) : (
                                    <Square className='mr-1 size-3' />
                                  )}
                                  {t('storage.capacity.cancelJobBtn')}
                                </Button>
                              )}
                              {canWriteJobs && canRetry && (
                                <Button
                                  size='sm'
                                  variant='outline'
                                  className='h-7 px-2 text-xs'
                                  disabled={mutatingJobId === job.id}
                                  onClick={() => void handleRetryJob(job.id)}
                                  data-testid={`job-retry-${job.id}`}
                                >
                                  {mutatingJobId === job.id ? (
                                    <Loader2 className='mr-1 size-3 animate-spin' />
                                  ) : (
                                    <RotateCcw className='mr-1 size-3' />
                                  )}
                                  {t('storage.capacity.retryJobBtn')}
                                </Button>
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
            {jobsPageMeta && jobsPageMeta.total > jobsPageSize && (
              <div
                className='flex items-center justify-between text-xs text-muted-foreground'
                data-testid='storage-jobs-pagination'
              >
                <span>
                  {t('common.paginationSummary', {
                    page: jobsPageMeta.page,
                    total: jobsPageMeta.total,
                  })}
                </span>
                <div className='flex items-center gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={jobsPage <= 1}
                    onClick={() => setJobsPage((p) => Math.max(1, p - 1))}
                  >
                    <ChevronLeft className='mr-1 size-3.5' />
                    {t('common.prevPage')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={
                      !jobsPageMeta.hasMore && jobsPage * jobsPageSize >= jobsPageMeta.total
                    }
                    onClick={() => setJobsPage((p) => p + 1)}
                  >
                    {t('common.nextPage')}
                    <ChevronRight className='ml-1 size-3.5' />
                  </Button>
                </div>
              </div>
            )}
          </div>
        </CardContent>
      </Card>

      <ConfirmDialog
        open={reconcileConfirmOpen}
        onOpenChange={setReconcileConfirmOpen}
        title={t('storage.capacity.reconcileConfirmTitle')}
        desc={t('storage.capacity.reconcileConfirmDesc')}
        confirmText={t('storage.capacity.reconcileBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={reconcileMut.isPending}
        handleConfirm={() => reconcileMut.mutate()}
      />

      <ConfirmDialog
        open={triggerConfirmSchedule !== null}
        onOpenChange={(o) => !o && setTriggerConfirmSchedule(null)}
        title={t('storage.capacity.triggerConfirmTitle')}
        desc={t('storage.capacity.triggerConfirmDesc', {
          id: triggerConfirmSchedule?.scheduleId ?? '',
          kind: triggerConfirmSchedule?.kind ?? '',
        })}
        confirmText={t('storage.capacity.runNowBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={triggeringId !== null}
        handleConfirm={() =>
          triggerConfirmSchedule && void handleTriggerSchedule(triggerConfirmSchedule.scheduleId)
        }
      />

      <ConfirmDialog
        open={cancelConfirmJob !== null}
        onOpenChange={(o) => !o && setCancelConfirmJob(null)}
        destructive
        title={t('storage.capacity.cancelJobConfirmTitle')}
        desc={t('storage.capacity.cancelJobConfirmDesc', {
          id: cancelConfirmJob?.id ?? '',
          kind: cancelConfirmJob?.kind ?? '',
        })}
        confirmText={t('storage.capacity.cancelJobBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={mutatingJobId !== null}
        handleConfirm={() => cancelConfirmJob && void handleCancelJob(cancelConfirmJob.id)}
      />
    </div>
  )
}
