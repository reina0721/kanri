import { useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  ArrowRightLeft,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  GitBranch,
  Loader2,
  Pause,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Square,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import type {
  BlobGroupMode,
  BlobGroupSpec,
  MobilityJobKind,
  MobilityPreviewResult,
  StorageKind,
  TopologySnapshot,
} from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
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
import { ConfirmDialog } from '@/components/confirm-dialog'
import { isValidStoreId } from './store-utils'

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

const JOB_KINDS: Array<{ kind: MobilityJobKind; storeKind: StorageKind; needsTarget: boolean }> = [
  { kind: 'blob_delta_clone', storeKind: 'blob', needsTarget: true },
  { kind: 'blob_online_migrate', storeKind: 'blob', needsTarget: true },
  { kind: 'blob_replica_sync', storeKind: 'blob', needsTarget: true },
  { kind: 'blob_bitrot_scrub', storeKind: 'blob', needsTarget: false },
  { kind: 'blob_tier_rebalance', storeKind: 'blob', needsTarget: true },
  { kind: 'datastore_snapshot_clone', storeKind: 'datastore', needsTarget: true },
  { kind: 'datastore_online_migrate', storeKind: 'datastore', needsTarget: true },
  { kind: 'cache_switch', storeKind: 'cache', needsTarget: true },
  { kind: 'pubsub_switch', storeKind: 'pubsub', needsTarget: true },
]

interface MobilityPanelProps {
  snapshot: TopologySnapshot
}

export function MobilityPanel({ snapshot }: MobilityPanelProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  // Blob Groups dialog state
  const [groupDialogOpen, setGroupDialogOpen] = useState(false)
  const [groupId, setGroupId] = useState('')
  const [groupMode, setGroupMode] = useState<BlobGroupMode>('active_standby')
  const [groupPrimary, setGroupPrimary] = useState('')
  const [groupReplicas, setGroupReplicas] = useState<string[]>([])
  const [groupFailover, setGroupFailover] = useState(true)
  const [groupSyncWrite, setGroupSyncWrite] = useState(false)
  const [savingGroup, setSavingGroup] = useState(false)

  // Mobility Wizard state
  const [jobKind, setJobKind] = useState<MobilityJobKind>('blob_delta_clone')
  const [sourceStoreId, setSourceStoreId] = useState('')
  const [targetStoreId, setTargetStoreId] = useState('')
  const [redactPii, setRedactPii] = useState(true)
  const [allowSplitTx, setAllowSplitTx] = useState(false)
  const [autoCutover, setAutoCutover] = useState(false)
  const [deleteSourceAfter, setDeleteSourceAfter] = useState(false)
  const [maxMBps, setMaxMBps] = useState('')
  const [coldDays, setColdDays] = useState('')
  const [previewing, setPreviewing] = useState(false)
  const [previewRes, setPreviewRes] = useState<MobilityPreviewResult | null>(null)
  const [creatingJob, setCreatingJob] = useState(false)
  const [mutatingJobId, setMutatingJobId] = useState<string | null>(null)
  const [jobsPage, setJobsPage] = useState(1)
  const jobsPageSize = 20
  const [deleteGroupTarget, setDeleteGroupTarget] = useState<string | null>(null)
  const [deletingGroup, setDeletingGroup] = useState(false)
  const [confirmJobAction, setConfirmJobAction] = useState<{
    job: adminAPI.MobilityJobRecord
    action: 'cutover' | 'rollback' | 'cancel'
  } | null>(null)

  const blobStores = useMemo(
    () => snapshot.stores.filter((s) => s.kind === 'blob'),
    [snapshot.stores],
  )
  const blobGroups = useMemo(() => Object.entries(snapshot.blobGroups ?? {}), [snapshot.blobGroups])

  const kindMeta = JOB_KINDS.find((k) => k.kind === jobKind) ?? JOB_KINDS[0]
  const matchingStores = useMemo(
    () => snapshot.stores.filter((s) => s.kind === kindMeta.storeKind),
    [snapshot.stores, kindMeta.storeKind],
  )

  const effectiveSource =
    matchingStores.some((s) => s.id === sourceStoreId) ? sourceStoreId : (matchingStores[0]?.id ?? '')
  const targetCandidates = matchingStores.filter((s) => s.id !== effectiveSource)
  const effectiveTarget =
    kindMeta.needsTarget
      ? (targetCandidates.some((s) => s.id === targetStoreId)
          ? targetStoreId
          : (targetCandidates[0]?.id ?? ''))
      : ''

  const jobsQ = useQuery({
    queryKey: ['admin-storage-mobility-jobs', jobsPage, jobsPageSize],
    queryFn: () =>
      adminAPI.listAdminStorageMobilityJobs({ page: jobsPage, pageSize: jobsPageSize }),
    refetchInterval: (q) => {
      const items = q.state.data?.items ?? []
      const hasActive = items.some((j) =>
        ['pending', 'preflight', 'running', 'verifying'].includes(j.status),
      )
      return hasActive ? 4000 : false
    },
  })

  const jobs = jobsQ.data?.items ?? []
  const jobsTotal = jobsQ.data?.total ?? jobs.length

  const requireToken = () => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return null
    }
    return tok
  }

  const openCreateGroup = () => {
    setGroupId('')
    setGroupMode('active_standby')
    setGroupPrimary(blobStores[0]?.id ?? '')
    setGroupReplicas(blobStores[1] ? [blobStores[1].id] : [])
    setGroupFailover(true)
    setGroupSyncWrite(false)
    setGroupDialogOpen(true)
  }

  const openEditGroup = (id: string, spec: BlobGroupSpec) => {
    setGroupId(id)
    setGroupMode(spec.mode)
    setGroupPrimary(spec.primary)
    setGroupReplicas(spec.replicas ?? [])
    setGroupFailover(Boolean(spec.failoverEnabled))
    setGroupSyncWrite(Boolean(spec.syncWrite))
    setGroupDialogOpen(true)
  }

  const handleSaveGroup = async (e: React.FormEvent) => {
    e.preventDefault()
    const tok = requireToken()
    if (!tok) return
    const id = groupId.trim()
    if (!isValidStoreId(id)) {
      toast.error(t('storage.stores.invalidStoreId'))
      return
    }
    setSavingGroup(true)
    try {
      const snap = await adminAPI.upsertAdminStorageBlobGroup(tok, id, {
        mode: groupMode,
        primary: groupPrimary,
        replicas: groupReplicas.filter((r) => r !== groupPrimary),
        failoverEnabled: groupFailover,
        syncWrite: groupSyncWrite,
        readStrategy: groupFailover ? 'failover' : 'primary_only',
      })
      qc.setQueryData(['admin-storage-topology'], snap)
      toast.success(t('storage.blobGroups.savedToast', { id }))
      setGroupDialogOpen(false)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSavingGroup(false)
    }
  }

  const handleDeleteGroup = async (id: string) => {
    const tok = requireToken()
    if (!tok) return
    setDeletingGroup(true)
    try {
      const snap = await adminAPI.deleteAdminStorageBlobGroup(tok, id)
      qc.setQueryData(['admin-storage-topology'], snap)
      setDeleteGroupTarget(null)
      toast.success(t('storage.blobGroups.deletedToast', { id }))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setDeletingGroup(false)
    }
  }

  const buildJobPayload = (): adminAPI.CreateMobilityJobInput => ({
    kind: jobKind,
    sourceStoreId: effectiveSource,
    targetStoreId: kindMeta.needsTarget ? effectiveTarget : undefined,
    options: {
      redactPii: jobKind === 'datastore_snapshot_clone' ? redactPii : undefined,
      allowSplitTxPartners: allowSplitTx || undefined,
      autoCutover: autoCutover || undefined,
      deleteSourceAfter: deleteSourceAfter || undefined,
      maxMBps: maxMBps ? Number(maxMBps) || undefined : undefined,
      coldThresholdDays: coldDays ? Number(coldDays) || undefined : undefined,
    },
  })

  const handlePreview = async () => {
    const tok = requireToken()
    if (!tok) return
    setPreviewing(true)
    try {
      const res = await adminAPI.previewAdminStorageMobility(tok, buildJobPayload())
      setPreviewRes(res)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setPreviewing(false)
    }
  }

  const handleStartJob = async () => {
    const tok = requireToken()
    if (!tok) return
    setCreatingJob(true)
    try {
      const rec = await adminAPI.createAdminStorageMobilityJob(tok, buildJobPayload())
      toast.success(t('storage.mobility.startedToast', { id: rec.jobId }))
      setPreviewRes(null)
      void qc.invalidateQueries({ queryKey: ['admin-storage-mobility-jobs'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-topology'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setCreatingJob(false)
    }
  }

  const handleJobAction = async (
    jobId: string,
    action: 'pause' | 'resume' | 'cancel' | 'cutover' | 'rollback',
  ) => {
    const tok = requireToken()
    if (!tok) return
    setMutatingJobId(jobId)
    try {
      if (action === 'pause') await adminAPI.pauseAdminStorageMobilityJob(tok, jobId)
      else if (action === 'resume') await adminAPI.resumeAdminStorageMobilityJob(tok, jobId)
      else if (action === 'cancel') await adminAPI.cancelAdminStorageMobilityJob(tok, jobId)
      else if (action === 'cutover') await adminAPI.cutoverAdminStorageMobilityJob(tok, jobId)
      else await adminAPI.rollbackAdminStorageMobilityJob(tok, jobId)
      toast.success(t('common.success'))
      setConfirmJobAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-storage-mobility-jobs'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-topology'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setMutatingJobId(null)
    }
  }

  return (
    <div className='space-y-6' data-testid='storage-mobility-panel'>
      {/* Multi-Pool Blob Groups */}
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <GitBranch className='size-4 text-primary' />
              <span>{t('storage.blobGroups.title')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>{t('storage.blobGroups.desc')}</CardDescription>
          </div>
          <Button
            type='button'
            size='sm'
            onClick={openCreateGroup}
            disabled={blobStores.length === 0}
            data-testid='blob-group-add-btn'
          >
            <Plus className='mr-1.5 size-3.5' />
            {t('storage.blobGroups.addBtn')}
          </Button>
        </CardHeader>
        <CardContent>
          {blobGroups.length === 0 ? (
            <p className='py-4 text-center text-xs text-muted-foreground'>
              {t('storage.blobGroups.empty')}
            </p>
          ) : (
            <div className='grid gap-3 md:grid-cols-2'>
              {blobGroups.map(([id, spec]) => (
                <div
                  key={id}
                  className='flex flex-col justify-between gap-2 rounded-lg border p-3 text-xs'
                  data-testid={`blob-group-card-${id}`}
                >
                  <div className='space-y-1.5'>
                    <div className='flex flex-wrap items-center justify-between gap-1.5'>
                      <span className='font-mono font-semibold'>{id}</span>
                      <Badge variant='secondary' className='text-[10px]'>
                        {t(`storage.blobGroups.modes.${spec.mode}`, { defaultValue: spec.mode })}
                      </Badge>
                    </div>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <Badge variant='outline' className='font-mono text-[10px]'>
                        primary: {spec.primary}
                      </Badge>
                      {(spec.replicas ?? []).map((r) => (
                        <Badge key={r} variant='outline' className='font-mono text-[10px]'>
                          replica: {r}
                        </Badge>
                      ))}
                      {spec.failoverEnabled && (
                        <Badge variant='outline' className='text-[10px]'>
                          failover
                        </Badge>
                      )}
                      {spec.syncWrite && (
                        <Badge variant='outline' className='text-[10px]'>
                          sync-write
                        </Badge>
                      )}
                    </div>
                  </div>
                  <div className='flex justify-end gap-1 border-t pt-2'>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      className='h-7 text-xs'
                      onClick={() => openEditGroup(id, spec)}
                    >
                      {t('common.edit')}
                    </Button>
                    <Button
                      type='button'
                      size='sm'
                      variant='ghost'
                      className='h-7 text-xs text-destructive'
                      onClick={() => setDeleteGroupTarget(id)}
                      data-testid={`blob-group-delete-${id}`}
                    >
                      <Trash2 className='size-3.5' />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Unified Data Mobility Wizard */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <ArrowRightLeft className='size-4 text-primary' />
            <span>{t('storage.mobility.wizardTitle')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>{t('storage.mobility.wizardDesc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          <div className='grid gap-3 sm:grid-cols-3'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('storage.mobility.kindLabel')}</Label>
              <select
                value={jobKind}
                onChange={(e) => {
                  setJobKind(e.target.value as MobilityJobKind)
                  setPreviewRes(null)
                }}
                className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                data-testid='mobility-kind-select'
              >
                {JOB_KINDS.map((k) => (
                  <option key={k.kind} value={k.kind}>
                    {t(`storage.mobility.kinds.${k.kind}`, { defaultValue: k.kind })}
                  </option>
                ))}
              </select>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('storage.mobility.sourceLabel')}</Label>
              <select
                value={effectiveSource}
                onChange={(e) => {
                  setSourceStoreId(e.target.value)
                  setPreviewRes(null)
                }}
                className='h-9 w-full rounded-md border border-input bg-background px-2.5 font-mono text-xs'
                data-testid='mobility-source-select'
              >
                {matchingStores.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.id} ({s.driver})
                  </option>
                ))}
              </select>
            </div>

            {kindMeta.needsTarget && (
              <div className='space-y-1'>
                <Label className='text-xs'>{t('storage.mobility.targetLabel')}</Label>
                <select
                  value={effectiveTarget}
                  onChange={(e) => {
                    setTargetStoreId(e.target.value)
                    setPreviewRes(null)
                  }}
                  className='h-9 w-full rounded-md border border-input bg-background px-2.5 font-mono text-xs'
                  data-testid='mobility-target-select'
                >
                  {targetCandidates.length === 0 ? (
                    <option value=''>{t('storage.mobility.noTargetCandidate')}</option>
                  ) : (
                    targetCandidates.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.id} ({s.driver})
                      </option>
                    ))
                  )}
                </select>
              </div>
            )}
          </div>

          <div className='flex flex-wrap items-center gap-4 rounded-lg border bg-muted/20 p-3 text-xs'>
            <div className='flex items-center gap-2'>
              <Label className='text-xs'>{t('storage.mobility.maxMBpsLabel')}</Label>
              <Input
                type='number'
                min={0}
                value={maxMBps}
                onChange={(e) => setMaxMBps(e.target.value)}
                placeholder='auto'
                className='h-7 w-20 font-mono text-xs'
              />
            </div>
            {jobKind === 'blob_tier_rebalance' && (
              <div className='flex items-center gap-2'>
                <Label className='text-xs'>{t('storage.mobility.coldDaysLabel')}</Label>
                <Input
                  type='number'
                  min={1}
                  value={coldDays}
                  onChange={(e) => setColdDays(e.target.value)}
                  placeholder='30'
                  className='h-7 w-20 font-mono text-xs'
                />
              </div>
            )}
            {jobKind === 'datastore_snapshot_clone' && (
              <label className='flex cursor-pointer items-center gap-2'>
                <Switch checked={redactPii} onCheckedChange={setRedactPii} />
                <span>{t('storage.mobility.redactPii')}</span>
              </label>
            )}
            {kindMeta.storeKind === 'datastore' && (
              <label className='flex cursor-pointer items-center gap-2'>
                <Switch checked={allowSplitTx} onCheckedChange={setAllowSplitTx} />
                <span>{t('storage.mobility.allowSplitTx')}</span>
              </label>
            )}
            {(jobKind === 'blob_online_migrate' || jobKind === 'datastore_online_migrate') && (
              <label className='flex cursor-pointer items-center gap-2'>
                <Switch checked={autoCutover} onCheckedChange={setAutoCutover} />
                <span>{t('storage.mobility.autoCutover')}</span>
              </label>
            )}
            {jobKind === 'blob_online_migrate' && (
              <label className='flex cursor-pointer items-center gap-2'>
                <Switch checked={deleteSourceAfter} onCheckedChange={setDeleteSourceAfter} />
                <span>{t('storage.mobility.deleteSourceAfter')}</span>
              </label>
            )}
          </div>

          <div className='flex flex-wrap gap-2'>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={
                previewing ||
                !effectiveSource ||
                (kindMeta.needsTarget && !effectiveTarget) ||
                !bearerToken.trim()
              }
              onClick={() => void handlePreview()}
              data-testid='mobility-preview-btn'
            >
              {previewing && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
              {t('storage.mobility.previewBtn')}
            </Button>
            <Button
              type='button'
              size='sm'
              disabled={
                creatingJob ||
                !effectiveSource ||
                (kindMeta.needsTarget && !effectiveTarget) ||
                !bearerToken.trim() ||
                (previewRes !== null && !previewRes.allowed)
              }
              onClick={() => void handleStartJob()}
              data-testid='mobility-start-btn'
            >
              {creatingJob ? (
                <Loader2 className='mr-1.5 size-3.5 animate-spin' />
              ) : (
                <Play className='mr-1.5 size-3.5' />
              )}
              {t('storage.mobility.startBtn')}
            </Button>
          </div>

          {previewRes && (
            <div
              className='space-y-2 rounded-lg border bg-muted/30 p-3 text-xs'
              data-testid='mobility-preview-result'
            >
              <div className='flex flex-wrap items-center gap-2'>
                {previewRes.allowed ? (
                  <Badge variant='secondary' className='gap-1'>
                    <CheckCircle2 className='size-3' />
                    {t('storage.mobility.previewAllowed')}
                  </Badge>
                ) : (
                  <Badge variant='destructive' className='gap-1'>
                    <AlertTriangle className='size-3' />
                    {t('storage.mobility.previewBlocked')}
                  </Badge>
                )}
                <span className='font-mono text-muted-foreground'>
                  ~{previewRes.estimatedItems} items · {formatBytes(previewRes.estimatedBytes)}
                </span>
                {previewRes.recommendedMode && (
                  <Badge variant='outline' className='font-mono text-[10px]'>
                    {previewRes.recommendedMode}
                  </Badge>
                )}
              </div>
              {(previewRes.blockedReasons?.length ?? 0) > 0 && (
                <ul className='list-disc space-y-0.5 pl-4 text-destructive'>
                  {previewRes.blockedReasons?.map((r) => (
                    <li key={r}>{r}</li>
                  ))}
                </ul>
              )}
              {(previewRes.txPartnerWarnings?.length ?? 0) > 0 && (
                <ul className='list-disc space-y-0.5 pl-4 text-amber-700 dark:text-amber-300'>
                  {previewRes.txPartnerWarnings?.map((w) => (
                    <li key={w}>{w}</li>
                  ))}
                </ul>
              )}
              {(previewRes.warnings?.length ?? 0) > 0 && (
                <ul className='list-disc space-y-0.5 pl-4 text-muted-foreground'>
                  {previewRes.warnings?.map((w) => (
                    <li key={w}>{w}</li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Mobility Jobs Table */}
      <Card>
        <CardHeader className='flex flex-row items-center justify-between pb-3'>
          <div>
            <CardTitle className='text-base'>{t('storage.mobility.jobsTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('storage.mobility.jobsDesc')}</CardDescription>
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={jobsQ.isFetching}
            onClick={() => void jobsQ.refetch()}
          >
            <RefreshCw
              className={`mr-1.5 size-3.5 ${jobsQ.isFetching ? 'animate-spin' : ''}`}
            />
            {t('common.refresh')}
          </Button>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('storage.mobility.colJob')}</TableHead>
                  <TableHead>{t('storage.mobility.colRoute')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead>{t('storage.mobility.colProgress')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {jobs.length === 0 ? (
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
                    const pct =
                      job.progress.totalItems > 0
                        ? Math.round((job.progress.processedItems * 100) / job.progress.totalItems)
                        : job.status === 'completed'
                          ? 100
                          : 0
                    const busy = mutatingJobId === job.jobId
                    return (
                      <TableRow key={job.jobId} data-testid={`mobility-job-row-${job.jobId}`}>
                        <TableCell className='text-xs'>
                          <div className='font-medium'>
                            {t(`storage.mobility.kinds.${job.kind}`, { defaultValue: job.kind })}
                          </div>
                          <div className='font-mono text-[10px] text-muted-foreground'>
                            {job.jobId}
                          </div>
                        </TableCell>
                        <TableCell className='font-mono text-xs'>
                          {job.sourceStoreId}
                          {job.targetStoreId ? ` → ${job.targetStoreId}` : ''}
                        </TableCell>
                        <TableCell>
                          <Badge
                            variant={
                              job.status === 'failed'
                                ? 'destructive'
                                : job.status === 'completed'
                                  ? 'secondary'
                                  : 'outline'
                            }
                            className='text-[10px]'
                          >
                            {job.status}
                          </Badge>
                          {job.errorMessage && (
                            <p className='mt-0.5 max-w-[200px] truncate text-[10px] text-destructive'>
                              {job.errorMessage}
                            </p>
                          )}
                        </TableCell>
                        <TableCell className='text-xs'>
                          <div className='font-mono text-[11px]'>
                            {job.progress.processedItems}/{job.progress.totalItems} ({pct}%) ·{' '}
                            {formatBytes(job.progress.processedBytes)}
                          </div>
                          <div className='text-[10px] text-muted-foreground'>
                            {job.progress.currentPhase || '—'}
                            {job.progress.healedItems
                              ? ` · healed=${job.progress.healedItems}`
                              : ''}
                            {(job.progress.corruptKeys?.length ?? 0) > 0
                              ? ` · corrupt=${job.progress.corruptKeys?.length}`
                              : ''}
                          </div>
                        </TableCell>
                        <TableCell className='text-right'>
                          <div className='flex flex-wrap justify-end gap-1'>
                            {job.status === 'running' && (
                              <Button
                                size='sm'
                                variant='outline'
                                className='h-7 px-2 text-xs'
                                disabled={busy || !bearerToken.trim()}
                                onClick={() => void handleJobAction(job.jobId, 'pause')}
                              >
                                <Pause className='mr-1 size-3' />
                                {t('storage.mobility.pauseBtn')}
                              </Button>
                            )}
                            {(job.status === 'paused' || job.status === 'failed') && (
                              <Button
                                size='sm'
                                variant='outline'
                                className='h-7 px-2 text-xs'
                                disabled={busy || !bearerToken.trim()}
                                onClick={() => void handleJobAction(job.jobId, 'resume')}
                              >
                                <Play className='mr-1 size-3' />
                                {t('storage.mobility.resumeBtn')}
                              </Button>
                            )}
                            {job.status === 'awaiting_cutover' && (
                              <Button
                                size='sm'
                                className='h-7 px-2 text-xs'
                                disabled={busy || !bearerToken.trim()}
                                onClick={() => setConfirmJobAction({ job, action: 'cutover' })}
                                data-testid={`mobility-cutover-${job.jobId}`}
                              >
                                <ShieldCheck className='mr-1 size-3' />
                                {t('storage.mobility.cutoverBtn')}
                              </Button>
                            )}
                            {job.status === 'completed' && (
                              <Button
                                size='sm'
                                variant='outline'
                                className='h-7 px-2 text-xs'
                                disabled={busy || !bearerToken.trim()}
                                onClick={() => setConfirmJobAction({ job, action: 'rollback' })}
                                data-testid={`mobility-rollback-${job.jobId}`}
                              >
                                <RotateCcw className='mr-1 size-3' />
                                {t('storage.mobility.rollbackBtn')}
                              </Button>
                            )}
                            {['pending', 'running', 'paused', 'awaiting_cutover'].includes(
                              job.status,
                            ) && (
                              <Button
                                size='sm'
                                variant='ghost'
                                className='h-7 px-2 text-xs text-destructive'
                                disabled={busy || !bearerToken.trim()}
                                onClick={() => setConfirmJobAction({ job, action: 'cancel' })}
                                data-testid={`mobility-cancel-${job.jobId}`}
                              >
                                <Square className='mr-1 size-3' />
                                {t('common.cancel')}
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
          {jobsTotal > jobsPageSize && (
            <div
              className='mt-3 flex items-center justify-between text-xs text-muted-foreground'
              data-testid='storage-mobility-jobs-pagination'
            >
              <span>
                {t('common.paginationSummary', { page: jobsPage, total: jobsTotal })}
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
                  disabled={jobsPage * jobsPageSize >= jobsTotal}
                  onClick={() => setJobsPage((p) => p + 1)}
                >
                  {t('common.nextPage')}
                  <ChevronRight className='ml-1 size-3.5' />
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Blob Group Dialog */}
      <Dialog open={groupDialogOpen} onOpenChange={setGroupDialogOpen}>
        <DialogContent className='sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>{t('storage.blobGroups.dialogTitle')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleSaveGroup(e)} className='space-y-3'>
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('storage.blobGroups.groupIdLabel')}</Label>
                <Input
                  value={groupId}
                  onChange={(e) => setGroupId(e.target.value.toLowerCase())}
                  placeholder='blob-ha-primary'
                  required
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('storage.blobGroups.modeLabel')}</Label>
                <select
                  value={groupMode}
                  onChange={(e) => setGroupMode(e.target.value as BlobGroupMode)}
                  className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                >
                  <option value='single_active'>
                    {t('storage.blobGroups.modes.single_active')}
                  </option>
                  <option value='active_standby'>
                    {t('storage.blobGroups.modes.active_standby')}
                  </option>
                  <option value='read_fallback'>
                    {t('storage.blobGroups.modes.read_fallback')}
                  </option>
                </select>
              </div>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('storage.blobGroups.primaryLabel')}</Label>
              <select
                value={groupPrimary}
                onChange={(e) => setGroupPrimary(e.target.value)}
                className='h-9 w-full rounded-md border border-input bg-background px-2.5 font-mono text-xs'
              >
                {blobStores.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.id} ({s.driver})
                  </option>
                ))}
              </select>
            </div>

            {groupMode !== 'single_active' && (
              <div className='space-y-1.5'>
                <Label className='text-xs'>{t('storage.blobGroups.replicasLabel')}</Label>
                <div className='grid gap-1.5 sm:grid-cols-2'>
                  {blobStores
                    .filter((s) => s.id !== groupPrimary)
                    .map((s) => {
                      const checked = groupReplicas.includes(s.id)
                      return (
                        <label
                          key={s.id}
                          className='flex cursor-pointer items-center gap-2 rounded border px-2.5 py-1.5 font-mono text-xs'
                        >
                          <input
                            type='checkbox'
                            checked={checked}
                            onChange={() =>
                              setGroupReplicas((prev) =>
                                checked ? prev.filter((x) => x !== s.id) : [...prev, s.id],
                              )
                            }
                          />
                          <span>{s.id}</span>
                        </label>
                      )
                    })}
                </div>
              </div>
            )}

            <div className='flex flex-wrap gap-4 pt-1 text-xs'>
              <label className='flex cursor-pointer items-center gap-2'>
                <Switch checked={groupFailover} onCheckedChange={setGroupFailover} />
                <span>{t('storage.blobGroups.failoverLabel')}</span>
              </label>
              <label className='flex cursor-pointer items-center gap-2'>
                <Switch checked={groupSyncWrite} onCheckedChange={setGroupSyncWrite} />
                <span>{t('storage.blobGroups.syncWriteLabel')}</span>
              </label>
            </div>

            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setGroupDialogOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type='submit' disabled={savingGroup || !bearerToken.trim()}>
                {savingGroup && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
                {t('common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteGroupTarget !== null}
        onOpenChange={(o) => !o && setDeleteGroupTarget(null)}
        destructive
        title={t('storage.blobGroups.deleteConfirmTitle')}
        desc={t('storage.blobGroups.deleteConfirmDesc', { id: deleteGroupTarget ?? '' })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        isLoading={deletingGroup}
        handleConfirm={() => deleteGroupTarget && void handleDeleteGroup(deleteGroupTarget)}
      />

      <ConfirmDialog
        open={confirmJobAction !== null}
        onOpenChange={(o) => !o && setConfirmJobAction(null)}
        destructive={confirmJobAction?.action !== 'cutover'}
        title={
          confirmJobAction?.action === 'cutover'
            ? t('storage.mobility.cutoverConfirmTitle')
            : confirmJobAction?.action === 'rollback'
              ? t('storage.mobility.rollbackConfirmTitle')
              : t('storage.mobility.cancelConfirmTitle')
        }
        desc={
          confirmJobAction?.action === 'cutover'
            ? t('storage.mobility.cutoverConfirmDesc', {
                jobId: confirmJobAction.job.jobId,
                source: confirmJobAction.job.sourceStoreId,
                target: confirmJobAction.job.targetStoreId || '',
              })
            : confirmJobAction?.action === 'rollback'
              ? t('storage.mobility.rollbackConfirmDesc', {
                  jobId: confirmJobAction.job.jobId,
                })
              : t('storage.mobility.cancelConfirmDesc', {
                  jobId: confirmJobAction?.job.jobId ?? '',
                })
        }
        confirmText={
          confirmJobAction?.action === 'cutover'
            ? t('storage.mobility.cutoverBtn')
            : confirmJobAction?.action === 'rollback'
              ? t('storage.mobility.rollbackBtn')
              : t('common.confirm')
        }
        cancelBtnText={t('common.cancel')}
        isLoading={mutatingJobId !== null}
        handleConfirm={() =>
          confirmJobAction &&
          void handleJobAction(confirmJobAction.job.jobId, confirmJobAction.action)
        }
      />
    </div>
  )
}
