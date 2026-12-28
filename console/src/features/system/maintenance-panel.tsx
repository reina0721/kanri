import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Archive,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  ClipboardCheck,
  Download,
  Eye,
  FileSearch,
  Hammer,
  Loader2,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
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

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

export function MaintenancePanel() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [selectedRepair, setSelectedRepair] = useState('')
  const [selectedRetention, setSelectedRetention] = useState('')
  const [modeFilter, setModeFilter] = useState('')
  const [sourceFilter, setSourceFilter] = useState('')
  const [reportsPage, setReportsPage] = useState(1)
  const reportsPageSize = 20
  const [backupsPage, setBackupsPage] = useState(1)
  const backupsPageSize = 20

  const [runningMode, setRunningMode] = useState<string | null>(null)
  const [latestReport, setLatestReport] = useState<adminAPI.MaintenanceReportRecord | null>(null)
  const [viewingReport, setViewingReport] = useState<adminAPI.MaintenanceReportRecord | null>(null)
  const [confirmApplyOpen, setConfirmApplyOpen] = useState(false)

  // Coordinated backups state
  const [backupTargetStore, setBackupTargetStore] = useState('')
  const [backupIncludeBlobs, setBackupIncludeBlobs] = useState(false)
  const [creatingBackup, setCreatingBackup] = useState(false)
  const [verifyingBackupId, setVerifyingBackupId] = useState<string | null>(null)
  const [verifyResult, setVerifyResult] = useState<adminAPI.BackupVerifyResult | null>(null)

  const targetsQ = useQuery({
    queryKey: ['admin-maintenance-targets'],
    queryFn: () => adminAPI.listMaintenanceTargets(),
  })

  const reportsQ = useQuery({
    queryKey: ['admin-maintenance-reports', modeFilter, sourceFilter, reportsPage, reportsPageSize],
    queryFn: () =>
      adminAPI.listMaintenanceReports({
        mode: modeFilter || undefined,
        source: sourceFilter || undefined,
        page: reportsPage,
        pageSize: reportsPageSize,
      }),
  })

  const backupsQ = useQuery({
    queryKey: ['admin-maintenance-backups', backupsPage, backupsPageSize],
    queryFn: () =>
      adminAPI.listMaintenanceBackups({ page: backupsPage, pageSize: backupsPageSize }),
    retry: false,
  })

  const handleCreateBackup = async () => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setCreatingBackup(true)
    try {
      const rec = await adminAPI.createMaintenanceBackup(tok, {
        targetBlobStoreId: backupTargetStore.trim() || undefined,
        includeBlobs: backupIncludeBlobs,
      })
      toast.success(t('system.maintenance.backups.createdToast', { id: rec.backupId }))
      void qc.invalidateQueries({ queryKey: ['admin-maintenance-backups'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setCreatingBackup(false)
    }
  }

  const handleVerifyBackup = async (backupId: string) => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setVerifyingBackupId(backupId)
    try {
      const res = await adminAPI.verifyMaintenanceRestore(tok, backupId)
      setVerifyResult(res)
      if (res.valid) {
        toast.success(
          t('system.maintenance.backups.verifyValidToast', { artifacts: res.verifiedArtifacts }),
        )
      } else {
        toast.error(t('system.maintenance.backups.verifyFailedToast'))
      }
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setVerifyingBackupId(null)
    }
  }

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
  const reportsPageMeta = reportsQ.data?.page
  const backups = backupsQ.data?.items ?? []
  const backupsTotal = backupsQ.data?.total ?? backups.length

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
                    <TableHead>{t('system.maintenance.colProgressCounts')}</TableHead>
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

      {/* Coordinated Consistent Backups & Restore Verification */}
      <Card data-testid='maintenance-backups-card'>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <Archive className='size-4 text-primary' />
              <span>{t('system.maintenance.backups.title')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>
              {t('system.maintenance.backups.desc')}
            </CardDescription>
          </div>
          <Button
            size='sm'
            variant='outline'
            onClick={() => void backupsQ.refetch()}
            disabled={backupsQ.isFetching}
          >
            <RefreshCw
              className={`mr-1.5 size-3.5 ${backupsQ.isFetching ? 'animate-spin' : ''}`}
            />
            {t('common.refresh')}
          </Button>
        </CardHeader>
        <CardContent className='space-y-4'>
          <div className='flex flex-wrap items-end gap-3 rounded-lg border bg-muted/20 p-3'>
            <div className='min-w-[200px] flex-1 space-y-1'>
              <Label className='text-xs'>{t('system.maintenance.backups.targetStoreLabel')}</Label>
              <Input
                value={backupTargetStore}
                onChange={(e) => setBackupTargetStore(e.target.value)}
                placeholder={t('system.maintenance.backups.targetStorePlaceholder')}
                className='h-8 font-mono text-xs'
              />
            </div>
            <div className='flex items-center gap-2 rounded-md border bg-background px-3 py-1.5'>
              <Switch
                id='backup-include-blobs'
                checked={backupIncludeBlobs}
                onCheckedChange={setBackupIncludeBlobs}
              />
              <Label htmlFor='backup-include-blobs' className='cursor-pointer text-xs'>
                {t('system.maintenance.backups.includeBlobs')}
              </Label>
            </div>
            <Button
              type='button'
              size='sm'
              disabled={creatingBackup || !bearerToken.trim()}
              onClick={() => void handleCreateBackup()}
              data-testid='maintenance-create-backup-btn'
            >
              {creatingBackup ? (
                <Loader2 className='mr-1.5 size-3.5 animate-spin' />
              ) : (
                <Archive className='mr-1.5 size-3.5' />
              )}
              {t('system.maintenance.backups.createBtn')}
            </Button>
          </div>

          {verifyResult && (
            <div
              className={`flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs ${
                verifyResult.valid
                  ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200'
                  : 'border-destructive/30 bg-destructive/10 text-destructive'
              }`}
              data-testid='maintenance-backup-verify-result'
            >
              <div className='flex items-center gap-2'>
                <ShieldCheck className='size-4 shrink-0' />
                <span className='font-mono'>{verifyResult.backupId}</span>
                <span>
                  {verifyResult.valid
                    ? t('system.maintenance.backups.verifyValidToast', {
                        artifacts: verifyResult.verifiedArtifacts,
                      })
                    : t('system.maintenance.backups.verifyFailedToast')}
                </span>
              </div>
              {((verifyResult.missingArtifacts?.length ?? 0) > 0 ||
                (verifyResult.corruptedArtifacts?.length ?? 0) > 0) && (
                <span className='font-mono text-[11px]'>
                  missing={verifyResult.missingArtifacts?.length ?? 0} · corrupt=
                  {verifyResult.corruptedArtifacts?.length ?? 0}
                </span>
              )}
            </div>
          )}

          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>ID</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead>{t('system.maintenance.backups.colArtifacts')}</TableHead>
                  <TableHead>{t('system.maintenance.backups.colSize')}</TableHead>
                  <TableHead>{t('auditLogs.colTime')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {backups.length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={6}
                      className='py-6 text-center text-xs text-muted-foreground'
                    >
                      {backupsQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  backups.map((bk) => (
                    <TableRow key={bk.backupId}>
                      <TableCell className='font-mono text-xs'>
                        <div>{bk.backupId}</div>
                        <div className='text-[10px] text-muted-foreground'>
                          {bk.targetBlobStoreId}
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant={bk.status === 'failed' ? 'destructive' : 'secondary'}
                          className='text-[10px]'
                        >
                          {bk.status}
                        </Badge>
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        {bk.artifacts?.length ?? 0}
                        {bk.includeBlobs ? ' (+blobs)' : ''}
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        {formatBytes(bk.totalBytes)}
                      </TableCell>
                      <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                        {new Date(bk.createdAt).toLocaleString()}
                      </TableCell>
                      <TableCell className='text-right'>
                        <Button
                          size='sm'
                          variant='outline'
                          className='h-7 text-xs'
                          disabled={verifyingBackupId === bk.backupId || !bearerToken.trim()}
                          onClick={() => void handleVerifyBackup(bk.backupId)}
                          data-testid={`maintenance-verify-backup-${bk.backupId}`}
                        >
                          {verifyingBackupId === bk.backupId ? (
                            <Loader2 className='mr-1 size-3 animate-spin' />
                          ) : (
                            <ShieldCheck className='mr-1 size-3' />
                          )}
                          {t('system.maintenance.backups.verifyBtn')}
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
          {backupsTotal > backupsPageSize && (
            <div
              className='flex items-center justify-between text-xs text-muted-foreground'
              data-testid='maintenance-backups-pagination'
            >
              <span>
                {t('common.paginationSummary', { page: backupsPage, total: backupsTotal })}
              </span>
              <div className='flex items-center gap-2'>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  disabled={backupsPage <= 1}
                  onClick={() => setBackupsPage((p) => Math.max(1, p - 1))}
                >
                  <ChevronLeft className='mr-1 size-3.5' />
                  {t('common.prevPage')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  disabled={backupsPage * backupsPageSize >= backupsTotal}
                  onClick={() => setBackupsPage((p) => p + 1)}
                >
                  {t('common.nextPage')}
                  <ChevronRight className='ml-1 size-3.5' />
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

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
              onChange={(e) => {
                setModeFilter(e.target.value)
                setReportsPage(1)
              }}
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
              onChange={(e) => {
                setSourceFilter(e.target.value)
                setReportsPage(1)
              }}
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
          {reportsPageMeta && reportsPageMeta.total > reportsPageSize && (
            <div
              className='mt-3 flex items-center justify-between text-xs text-muted-foreground'
              data-testid='maintenance-reports-pagination'
            >
              <span>
                {t('common.paginationSummary', {
                  page: reportsPageMeta.page,
                  total: reportsPageMeta.total,
                })}
              </span>
              <div className='flex items-center gap-2'>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  disabled={reportsPage <= 1}
                  onClick={() => setReportsPage((p) => Math.max(1, p - 1))}
                >
                  <ChevronLeft className='mr-1 size-3.5' />
                  {t('common.prevPage')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  disabled={
                    !reportsPageMeta.hasMore &&
                    reportsPage * reportsPageSize >= reportsPageMeta.total
                  }
                  onClick={() => setReportsPage((p) => p + 1)}
                >
                  {t('common.nextPage')}
                  <ChevronRight className='ml-1 size-3.5' />
                </Button>
              </div>
            </div>
          )}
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
