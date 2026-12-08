import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  CheckCircle2,
  ClipboardCheck,
  Download,
  Eye,
  FileSearch,
  Hammer,
  Loader2,
  RefreshCw,
  ShieldAlert,
  Wrench,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'

function downloadReportJson(report: adminAPI.MaintenanceReportRecord) {
  const blob = new Blob([JSON.stringify(report, null, 2)], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `maintenance-${report.mode}-${report.reportId}.json`
  a.click()
  URL.revokeObjectURL(url)
}

export function MaintenancePanel() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [selectedRepair, setSelectedRepair] = useState('')
  const [selectedRetention, setSelectedRetention] = useState('')
  const [modeFilter, setModeFilter] = useState('')
  const [sourceFilter, setSourceFilter] = useState('')

  const [runningMode, setRunningMode] = useState<string | null>(null)
  const [latestReport, setLatestReport] = useState<adminAPI.MaintenanceReportRecord | null>(null)
  const [viewingReport, setViewingReport] = useState<adminAPI.MaintenanceReportRecord | null>(null)
  const [confirmApplyOpen, setConfirmApplyOpen] = useState(false)

  const targetsQ = useQuery({
    queryKey: ['admin-maintenance-targets'],
    queryFn: () => adminAPI.listMaintenanceTargets(),
  })

  const reportsQ = useQuery({
    queryKey: ['admin-maintenance-reports', modeFilter, sourceFilter],
    queryFn: () =>
      adminAPI.listMaintenanceReports({
        mode: modeFilter || undefined,
        source: sourceFilter || undefined,
        page: 1,
        pageSize: 20,
      }),
  })

  const handleRun = async (mode: 'inspect' | 'plan' | 'apply' | 'verify' | 'retention') => {
    if (mode === 'apply' && !bearerToken.trim()) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setRunningMode(mode)
    try {
      const body =
        mode === 'retention'
          ? { report: selectedRetention || undefined }
          : mode === 'plan' || mode === 'apply' || mode === 'verify'
            ? { repair: selectedRepair || undefined }
            : {}
      const report = await adminAPI.runMaintenanceAction(
        mode,
        body,
        mode === 'apply' ? bearerToken.trim() : undefined,
      )
      setLatestReport(report)
      setConfirmApplyOpen(false)
      toast.success(t('system.maintenance.runDone', { mode, ms: report.durationMs }))
      void qc.invalidateQueries({ queryKey: ['admin-maintenance-reports'] })
      void qc.invalidateQueries({ queryKey: ['admin-maintenance-targets'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setRunningMode(null)
    }
  }

  const handleViewReport = async (reportId: string) => {
    try {
      const full = await adminAPI.getMaintenanceReport(reportId)
      setViewingReport(full)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const targets = targetsQ.data
  const repairs = targets?.repairs ?? []
  const retentions = targets?.retentions ?? []
  const checkpoints = targets?.checkpoints ?? []
  const reports = reportsQ.data?.items ?? []

  return (
    <div className='space-y-5' data-testid='system-maintenance-panel'>
      {/* 4-Step Guided Maintenance Bar */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Wrench className='size-4 text-primary' />
            <span>{t('system.maintenance.workflowTitle')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>
            {t('system.maintenance.workflowDesc')}
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.maintenance.repairTargetLabel')}</Label>
              <select
                value={selectedRepair}
                onChange={(e) => setSelectedRepair(e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                data-testid='maintenance-repair-select'
              >
                <option value=''>{t('system.maintenance.allTargets')}</option>
                {repairs.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.id} (v{r.version})
                  </option>
                ))}
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.maintenance.retentionTargetLabel')}</Label>
              <select
                value={selectedRetention}
                onChange={(e) => setSelectedRetention(e.target.value)}
                className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
              >
                <option value=''>{t('system.maintenance.allTargets')}</option>
                {retentions.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.id} (v{r.version})
                  </option>
                ))}
              </select>
            </div>
          </div>

          <div className='grid gap-2.5 sm:grid-cols-5'>
            <Button
              type='button'
              variant='outline'
              disabled={runningMode !== null}
              onClick={() => void handleRun('inspect')}
              data-testid='maintenance-run-inspect'
            >
              {runningMode === 'inspect' ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <FileSearch className='mr-1.5 size-4' />
              )}
              1. {t('system.maintenance.stepInspect')}
            </Button>

            <Button
              type='button'
              variant='outline'
              disabled={runningMode !== null}
              onClick={() => void handleRun('plan')}
              data-testid='maintenance-run-plan'
            >
              {runningMode === 'plan' ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <ClipboardCheck className='mr-1.5 size-4' />
              )}
              2. {t('system.maintenance.stepPlan')}
            </Button>

            <Button
              type='button'
              variant='destructive'
              disabled={runningMode !== null || !bearerToken.trim()}
              onClick={() => setConfirmApplyOpen(true)}
              data-testid='maintenance-run-apply'
            >
              {runningMode === 'apply' ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <Hammer className='mr-1.5 size-4' />
              )}
              3. {t('system.maintenance.stepApply')}
            </Button>

            <Button
              type='button'
              variant='outline'
              disabled={runningMode !== null}
              onClick={() => void handleRun('verify')}
              data-testid='maintenance-run-verify'
            >
              {runningMode === 'verify' ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <CheckCircle2 className='mr-1.5 size-4' />
              )}
              4. {t('system.maintenance.stepVerify')}
            </Button>

            <Button
              type='button'
              variant='secondary'
              disabled={runningMode !== null}
              onClick={() => void handleRun('retention')}
              data-testid='maintenance-run-retention'
            >
              {runningMode === 'retention' && <Loader2 className='mr-1.5 size-4 animate-spin' />}
              {t('system.maintenance.stepRetention')}
            </Button>
          </div>

          <ElevatedBearerBar description={t('system.maintenance.applyElevatedDesc')} />

          {latestReport && (
            <div
              className='space-y-2 rounded-lg border bg-muted/20 p-3 text-xs'
              data-testid='maintenance-latest-report'
            >
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='flex items-center gap-2'>
                  <Badge>{latestReport.mode}</Badge>
                  <span className='font-mono'>{latestReport.reportId}</span>
                  <span className='text-muted-foreground'>{latestReport.durationMs} ms</span>
                </div>
                <div className='flex gap-1.5'>
                  <Button
                    size='sm'
                    variant='outline'
                    className='h-7 text-xs'
                    onClick={() => setViewingReport(latestReport)}
                  >
                    <Eye className='mr-1 size-3.5' />
                    {t('system.maintenance.viewDetail')}
                  </Button>
                  <Button
                    size='sm'
                    variant='outline'
                    className='h-7 text-xs'
                    onClick={() => downloadReportJson(latestReport)}
                  >
                    <Download className='mr-1 size-3.5' />
                    JSON
                  </Button>
                </div>
              </div>
              {latestReport.failure && (
                <p className='flex items-center gap-1 text-destructive'>
                  <ShieldAlert className='size-3.5' />
                  {latestReport.failure}
                </p>
              )}
              {(latestReport.repairs?.length ?? 0) > 0 && (
                <div className='flex flex-wrap gap-2'>
                  {latestReport.repairs?.map((rep) => (
                    <Badge key={rep.id} variant='outline' className='font-mono text-[10px]'>
                      {rep.id}: checked={rep.checked} pending={rep.pending} changed={rep.changed}{' '}
                      invalid={rep.invalid}
                    </Badge>
                  ))}
                </div>
              )}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Checkpoints & Leases */}
      {checkpoints.length > 0 && (
        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>{t('system.maintenance.checkpointsTitle')}</CardTitle>
          </CardHeader>
          <CardContent>
            <div className='rounded-md border'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>ID</TableHead>
                    <TableHead>{t('common.status')}</TableHead>
                    <TableHead>Checked / Pending / Changed / Invalid</TableHead>
                    <TableHead>{t('system.maintenance.leaseUntil')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {checkpoints.map((cp) => (
                    <TableRow key={`${cp.id}-${cp.version}`}>
                      <TableCell className='font-mono text-xs'>
                        {cp.id} (v{cp.version})
                      </TableCell>
                      <TableCell>
                        <Badge variant='outline' className='text-[10px]'>
                          {cp.status}
                        </Badge>
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        {cp.checked} / {cp.pending} / {cp.changed} / {cp.invalid}
                      </TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        {cp.leaseUntil ? new Date(cp.leaseUntil).toLocaleString() : '—'}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>
      )}

      {/* Unified CLI & Console Diagnostic Report History */}
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
          <div>
            <CardTitle className='text-base'>{t('system.maintenance.reportsHistoryTitle')}</CardTitle>
            <CardDescription className='text-xs'>
              {t('system.maintenance.reportsHistoryDesc')}
            </CardDescription>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <select
              value={modeFilter}
              onChange={(e) => setModeFilter(e.target.value)}
              className='h-8 rounded-md border border-input bg-background px-2 text-xs'
            >
              <option value=''>{t('system.maintenance.allModes')}</option>
              <option value='inspect'>inspect</option>
              <option value='plan'>plan</option>
              <option value='apply'>apply</option>
              <option value='verify'>verify</option>
              <option value='retention'>retention</option>
            </select>
            <select
              value={sourceFilter}
              onChange={(e) => setSourceFilter(e.target.value)}
              className='h-8 rounded-md border border-input bg-background px-2 text-xs'
            >
              <option value=''>{t('system.maintenance.allSources')}</option>
              <option value='console'>Console</option>
              <option value='cli'>CLI</option>
            </select>
            <Button
              size='sm'
              variant='outline'
              onClick={() => void reportsQ.refetch()}
              disabled={reportsQ.isFetching}
            >
              <RefreshCw
                className={`mr-1.5 size-3.5 ${reportsQ.isFetching ? 'animate-spin' : ''}`}
              />
              {t('common.refresh')}
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('system.maintenance.colMode')}</TableHead>
                  <TableHead>{t('system.maintenance.colSource')}</TableHead>
                  <TableHead>{t('system.maintenance.colTarget')}</TableHead>
                  <TableHead>{t('system.maintenance.colDuration')}</TableHead>
                  <TableHead>{t('auditLogs.colTime')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {reports.length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={6}
                      className='py-8 text-center text-xs text-muted-foreground'
                    >
                      {reportsQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  reports.map((rep) => (
                    <TableRow key={rep.reportId}>
                      <TableCell>
                        <Badge
                          variant={rep.failure ? 'destructive' : 'secondary'}
                          className='font-mono text-[10px]'
                        >
                          {rep.mode}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <Badge variant='outline' className='text-[10px]'>
                          {rep.source}
                        </Badge>
                      </TableCell>
                      <TableCell className='font-mono text-xs text-muted-foreground'>
                        {rep.target || '*'}
                      </TableCell>
                      <TableCell className='font-mono text-xs'>{rep.durationMs} ms</TableCell>
                      <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                        {new Date(rep.createdAt).toLocaleString()}
                      </TableCell>
                      <TableCell className='text-right'>
                        <div className='flex justify-end gap-1'>
                          <Button
                            size='sm'
                            variant='ghost'
                            className='h-7 text-xs'
                            onClick={() => void handleViewReport(rep.reportId)}
                          >
                            <Eye className='size-3.5' />
                          </Button>
                          <Button
                            size='sm'
                            variant='ghost'
                            className='h-7 text-xs'
                            onClick={() => downloadReportJson(rep)}
                          >
                            <Download className='size-3.5' />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <Dialog open={viewingReport !== null} onOpenChange={(o) => !o && setViewingReport(null)}>
        <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-2xl'>
          <DialogHeader>
            <DialogTitle className='flex items-center justify-between gap-2 pr-6 font-mono text-sm'>
              <span>
                [{viewingReport?.mode}] {viewingReport?.reportId}
              </span>
              {viewingReport && (
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => downloadReportJson(viewingReport)}
                >
                  <Download className='mr-1.5 size-3.5' />
                  JSON
                </Button>
              )}
            </DialogTitle>
          </DialogHeader>
          {viewingReport && (
            <pre className='max-h-[60vh] overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs'>
              {JSON.stringify(viewingReport, null, 2)}
            </pre>
          )}
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={confirmApplyOpen}
        onOpenChange={setConfirmApplyOpen}
        destructive
        title={t('system.maintenance.confirmApplyTitle')}
        desc={t('system.maintenance.confirmApplyDesc', {
          target: selectedRepair || t('system.maintenance.allTargets'),
        })}
        confirmText={t('system.maintenance.stepApply')}
        cancelBtnText={t('common.cancel')}
        isLoading={runningMode === 'apply'}
        handleConfirm={() => void handleRun('apply')}
      />
    </div>
  )
}
