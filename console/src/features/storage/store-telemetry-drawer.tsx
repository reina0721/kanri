import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  AlertTriangle,
  Database,
  HardDrive,
  Loader2,
  RefreshCw,
  ScanSearch,
  Sparkles,
} from 'lucide-react'
import {
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

interface StoreTelemetryDrawerProps {
  store: adminAPI.RedactedStoreSpec | null
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function StoreTelemetryDrawer({ store, open, onOpenChange }: StoreTelemetryDrawerProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const canWrite = useAuthStore((s) => s.hasPermission('admin.storage.write'))

  const [scanning, setScanning] = useState(false)
  const [cleaning, setCleaning] = useState(false)
  const [cleanupConfirmOpen, setCleanupConfirmOpen] = useState(false)

  const telQ = useQuery({
    queryKey: ['admin-storage-store-telemetry', store?.id],
    queryFn: () => adminAPI.getAdminStorageStoreTelemetry(store!.id),
    enabled: open && Boolean(store?.id),
    staleTime: 5_000,
  })

  const tel = telQ.data

  const handleScan = async (sync: boolean) => {
    if (!store) return
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setScanning(true)
    try {
      const res = await adminAPI.triggerAdminStorageInventoryScan(tok, store.id, sync)
      toast.success(
        res.queued
          ? t('storage.telemetry.scanQueuedToast', { jobId: res.jobId ?? '' })
          : t('storage.telemetry.scanDoneToast'),
      )
      void qc.invalidateQueries({ queryKey: ['admin-storage-store-telemetry', store.id] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setScanning(false)
    }
  }

  const handleCleanupOrphans = async () => {
    if (!store) return
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setCleaning(true)
    try {
      const res = await adminAPI.cleanupAdminStorageStoreOrphans(tok, store.id)
      toast.success(
        t('storage.telemetry.orphansCleanedToast', {
          deleted: res.deletedObjects,
          bytes: formatBytes(res.reclaimedBytes),
        }),
      )
      setCleanupConfirmOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-storage-store-telemetry', store.id] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setCleaning(false)
    }
  }

  const compositionData = tel?.composition
    ? [
        {
          name: t('storage.telemetry.layerCas'),
          mb: Number((tel.composition.casBytes / (1024 * 1024)).toFixed(2)),
          count: tel.composition.casCount,
          color: '#3b82f6',
        },
        {
          name: t('storage.telemetry.layerStaging'),
          mb: Number((tel.composition.stagingBytes / (1024 * 1024)).toFixed(2)),
          count: tel.composition.stagingCount,
          color: '#8b5cf6',
        },
        {
          name: t('storage.telemetry.layerAvatars'),
          mb: Number((tel.composition.avatarBytes / (1024 * 1024)).toFixed(2)),
          count: tel.composition.avatarCount,
          color: '#10b981',
        },
        {
          name: t('storage.telemetry.layerPreviews'),
          mb: Number((tel.composition.previewBytes / (1024 * 1024)).toFixed(2)),
          count: tel.composition.previewCount,
          color: '#06b6d4',
        },
        {
          name: t('storage.telemetry.layerOrphans'),
          mb: Number((tel.composition.orphanBytes / (1024 * 1024)).toFixed(2)),
          count: tel.composition.orphanCount,
          color: '#f59e0b',
        },
      ]
    : []

  const utilPct = tel?.utilizationPct ?? 0
  const warnPct = tel?.warnThresholdPct ?? 80
  const critPct = tel?.critThresholdPct ?? 92
  const capacityTotal = tel?.volume?.totalBytes || tel?.budgetBytes || 0

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        className='flex w-full flex-col overflow-hidden px-6 pb-6 sm:max-w-2xl'
        data-testid='store-telemetry-drawer'
      >
        <SheetHeader className='border-b px-0 pb-4'>
          <div className='flex items-center justify-between gap-2 pr-6'>
            <SheetTitle className='flex items-center gap-2 font-mono text-base'>
              <Activity className='size-4 text-primary' />
              <span>{store?.id ?? ''}</span>
            </SheetTitle>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={telQ.isFetching}
              onClick={() => void telQ.refetch()}
            >
              <RefreshCw
                className={cn('mr-1.5 size-3.5', telQ.isFetching && 'animate-spin')}
              />
              {t('common.refresh')}
            </Button>
          </div>
          {store && (
            <SheetDescription className='flex flex-wrap items-center gap-1.5 text-xs'>
              <Badge variant='secondary' className='text-[10px]'>
                {store.kind} · {store.driver}
              </Badge>
              {tel?.lifecycle && (
                <Badge variant='outline' className='text-[10px]'>
                  {t(`storage.lifecycle.${tel.lifecycle}`, { defaultValue: tel.lifecycle })}
                </Badge>
              )}
              {tel?.collectedAt && (
                <span className='font-mono text-[11px] text-muted-foreground'>
                  {new Date(tel.collectedAt).toLocaleTimeString()}
                </span>
              )}
            </SheetDescription>
          )}
        </SheetHeader>

        <div className='flex-1 space-y-5 overflow-y-auto py-4 pr-1'>
          {telQ.isLoading ? (
            <div className='flex justify-center py-12'>
              <Loader2 className='size-6 animate-spin text-muted-foreground' />
            </div>
          ) : telQ.isError || !tel ? (
            <div className='rounded-lg border border-destructive/30 bg-destructive/10 p-4 text-xs text-destructive'>
              {parseAdminError(telQ.error).message}
            </div>
          ) : (
            <>
              {/* Capacity & Thresholds */}
              <div className='space-y-2.5 rounded-lg border p-3.5'>
                <div className='flex items-center justify-between text-xs'>
                  <span className='flex items-center gap-1.5 font-semibold'>
                    <HardDrive className='size-3.5 text-primary' />
                    {t('storage.telemetry.capacityTitle')}
                  </span>
                  <span className='font-mono'>
                    {formatBytes(tel.usedBytes)}
                    {capacityTotal > 0 ? ` / ${formatBytes(capacityTotal)} (${utilPct.toFixed(1)}%)` : ''}
                  </span>
                </div>
                {capacityTotal > 0 && (
                  <div className='h-2 w-full overflow-hidden rounded-full bg-muted'>
                    <div
                      className={cn(
                        'h-full transition-all',
                        utilPct >= critPct
                          ? 'bg-destructive'
                          : utilPct >= warnPct
                            ? 'bg-amber-500'
                            : 'bg-emerald-500',
                      )}
                      style={{ width: `${Math.min(100, Math.max(2, utilPct))}%` }}
                    />
                  </div>
                )}
                {tel.volume && (
                  <p className='font-mono text-[11px] text-muted-foreground'>
                    {t('storage.telemetry.volumeFree', {
                      free: formatBytes(tel.volume.freeBytes),
                      total: formatBytes(tel.volume.totalBytes),
                    })}
                  </p>
                )}
              </div>

              {/* Atomic Live I/O Traffic */}
              {tel.traffic && (
                <div className='space-y-2 rounded-lg border p-3.5'>
                  <div className='flex items-center justify-between'>
                    <span className='text-xs font-semibold'>
                      {t('storage.telemetry.liveTrafficTitle')}
                    </span>
                    {tel.traffic.circuitState && (
                      <Badge
                        variant={tel.traffic.circuitState === 'open' ? 'destructive' : 'secondary'}
                        className='font-mono text-[10px]'
                      >
                        {t('storage.telemetry.circuitLabel')}: {tel.traffic.circuitState}
                      </Badge>
                    )}
                  </div>
                  <div className='grid grid-cols-2 gap-2 sm:grid-cols-4'>
                    <div className='rounded-md bg-muted/40 p-2 text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.ingress')}
                      </div>
                      <div className='font-mono font-semibold'>
                        {formatBytes(tel.traffic.ingressBytesTotal)}
                      </div>
                    </div>
                    <div className='rounded-md bg-muted/40 p-2 text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.egress')}
                      </div>
                      <div className='font-mono font-semibold'>
                        {formatBytes(tel.traffic.egressBytesTotal)}
                      </div>
                    </div>
                    <div className='rounded-md bg-muted/40 p-2 text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.opsReadWrite')}
                      </div>
                      <div className='font-mono font-semibold'>
                        {tel.traffic.readOpsTotal} / {tel.traffic.writeOpsTotal}
                      </div>
                    </div>
                    <div className='rounded-md bg-muted/40 p-2 text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.ewmaErrors')}
                      </div>
                      <div className='font-mono font-semibold'>
                        {tel.traffic.ewmaLatencyMs}ms · {tel.traffic.errorTotal} err
                      </div>
                    </div>
                  </div>
                </div>
              )}

              {/* Blob 5-Layer Composition & Orphan Governance */}
              {tel.kind === 'blob' && (
                <div className='space-y-3 rounded-lg border p-3.5'>
                  <div className='flex flex-wrap items-center justify-between gap-2'>
                    <div>
                      <p className='text-xs font-semibold'>
                        {t('storage.telemetry.blobCompositionTitle')}
                      </p>
                      {tel.lastScannedAt && (
                        <p className='text-[11px] text-muted-foreground'>
                          {t('storage.telemetry.lastScanned')}:{' '}
                          {new Date(tel.lastScannedAt).toLocaleString()}
                        </p>
                      )}
                    </div>
                    {canWrite && (
                      <div className='flex flex-wrap gap-1.5'>
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          className='h-7 text-xs'
                          disabled={scanning || !bearerToken.trim()}
                          title={!bearerToken.trim() ? t('elevated.unlockRequired') : undefined}
                          onClick={() => void handleScan(true)}
                          data-testid='telemetry-scan-now-btn'
                        >
                          {scanning ? (
                            <Loader2 className='mr-1 size-3 animate-spin' />
                          ) : (
                            <ScanSearch className='mr-1 size-3' />
                          )}
                          {t('storage.telemetry.scanNowBtn')}
                        </Button>
                        <Button
                          type='button'
                          size='sm'
                          variant='secondary'
                          className='h-7 text-xs'
                          disabled={cleaning || !bearerToken.trim()}
                          title={!bearerToken.trim() ? t('elevated.unlockRequired') : undefined}
                          onClick={() => setCleanupConfirmOpen(true)}
                          data-testid='telemetry-cleanup-orphans-btn'
                        >
                          {cleaning ? (
                            <Loader2 className='mr-1 size-3 animate-spin' />
                          ) : (
                            <Sparkles className='mr-1 size-3' />
                          )}
                          {t('storage.telemetry.cleanupOrphansBtn')}
                        </Button>
                      </div>
                    )}
                  </div>

                  {tel.composition ? (
                    <>
                      <div className='h-48 w-full'>
                        <ResponsiveContainer width='100%' height='100%'>
                          <BarChart data={compositionData} margin={{ top: 8, right: 8, left: 0, bottom: 4 }}>
                            <CartesianGrid strokeDasharray='3 3' className='stroke-muted' />
                            <XAxis dataKey='name' tick={{ fontSize: 10 }} />
                            <YAxis tick={{ fontSize: 10 }} unit=' MB' />
                            <Tooltip
                              contentStyle={{
                                backgroundColor: 'var(--popover)',
                                borderColor: 'var(--border)',
                                color: 'var(--popover-foreground)',
                                borderRadius: '0.5rem',
                              }}
                            />
                            <Bar dataKey='mb' radius={[4, 4, 0, 0]}>
                              {compositionData.map((entry) => (
                                <Cell key={entry.name} fill={entry.color} />
                              ))}
                            </Bar>
                          </BarChart>
                        </ResponsiveContainer>
                      </div>
                      {(tel.composition.orphanCount > 0 || tel.composition.incompleteMultiparts > 0) && (
                        <div className='flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200'>
                          <AlertTriangle className='mt-0.5 size-3.5 shrink-0' />
                          <span>
                            {t('storage.telemetry.orphanSummary', {
                              orphans: tel.composition.orphanCount,
                              bytes: formatBytes(tel.composition.orphanBytes),
                              multiparts: tel.composition.incompleteMultiparts,
                            })}
                          </span>
                        </div>
                      )}
                    </>
                  ) : (
                    <p className='py-4 text-center text-xs text-muted-foreground'>
                      {t('storage.telemetry.noInventorySnapshot')}
                    </p>
                  )}
                </div>
              )}

              {/* Datastore Engine Stats */}
              {tel.engine && (
                <div className='space-y-3 rounded-lg border p-3.5'>
                  <div className='flex items-center gap-1.5 text-xs font-semibold'>
                    <Database className='size-3.5 text-primary' />
                    <span>{t('storage.telemetry.datastoreEngineTitle')}</span>
                  </div>
                  <div className='grid grid-cols-2 gap-2 sm:grid-cols-4'>
                    <div className='rounded-md bg-muted/40 p-2 text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.engineTotal')}
                      </div>
                      <div className='font-mono font-semibold'>{formatBytes(tel.engine.totalBytes)}</div>
                    </div>
                    <div className='rounded-md bg-muted/40 p-2 text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.engineData')}
                      </div>
                      <div className='font-mono font-semibold'>{formatBytes(tel.engine.dataBytes)}</div>
                    </div>
                    <div className='rounded-md bg-muted/40 p-2 text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.engineIndex')}
                      </div>
                      <div className='font-mono font-semibold'>{formatBytes(tel.engine.indexBytes)}</div>
                    </div>
                    <div className='rounded-md bg-muted/40 p-2 text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.engineConnections')}
                      </div>
                      <div className='font-mono font-semibold'>
                        {tel.engine.activeConns ?? 0}
                        {tel.engine.maxConns ? ` / ${tel.engine.maxConns}` : ''}
                      </div>
                      {tel.engine.idleConns !== undefined && (
                        <div className='font-mono text-[10px] text-muted-foreground'>
                          {t('storage.telemetry.engineIdleConns', { count: tel.engine.idleConns })}
                        </div>
                      )}
                    </div>
                  </div>
                  {tel.engine.collectionBytes &&
                    Object.keys(tel.engine.collectionBytes).length > 0 && (
                      <div className='max-h-56 overflow-y-auto rounded-md border'>
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead>{t('storage.telemetry.colCollection')}</TableHead>
                              <TableHead className='text-right'>
                                {t('storage.telemetry.colSize')}
                              </TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {Object.entries(tel.engine.collectionBytes)
                              .sort((a, b) => b[1] - a[1])
                              .map(([colName, bytes]) => (
                                <TableRow key={colName}>
                                  <TableCell className='font-mono text-xs'>{colName}</TableCell>
                                  <TableCell className='text-right font-mono text-xs'>
                                    {formatBytes(bytes)}
                                  </TableCell>
                                </TableRow>
                              ))}
                          </TableBody>
                        </Table>
                      </div>
                    )}
                </div>
              )}

              {/* Cache Stats */}
              {tel.cacheStats && (() => {
                const hits = tel.cacheStats.hits ?? 0
                const misses = tel.cacheStats.misses ?? 0
                const totalLookups = hits + misses
                const hitRateText =
                  totalLookups > 0 ? `${((hits * 100) / totalLookups).toFixed(1)}%` : '—'
                return (
                  <div className='grid grid-cols-2 gap-2 rounded-lg border p-3.5 sm:grid-cols-4'>
                    <div className='text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.cacheMemory')}
                      </div>
                      <div className='font-mono font-semibold'>
                        {formatBytes(tel.cacheStats.usedMemoryBytes)}
                      </div>
                    </div>
                    <div className='text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.cacheKeys')}
                      </div>
                      <div className='font-mono font-semibold'>{tel.cacheStats.keyCount}</div>
                    </div>
                    <div className='text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.cacheHitRate')}
                      </div>
                      <div className='font-mono font-semibold' data-testid='telemetry-cache-hit-rate'>
                        {hitRateText}
                      </div>
                    </div>
                    <div className='text-xs'>
                      <div className='text-[10px] text-muted-foreground'>
                        {t('storage.telemetry.cacheEvictions')}
                      </div>
                      <div className='font-mono font-semibold'>{tel.cacheStats.evictions ?? 0}</div>
                    </div>
                  </div>
                )
              })()}

              {/* PubSub Broker Stats */}
              {tel.brokerStats && (
                <div className='grid grid-cols-2 gap-2 rounded-lg border p-3.5 sm:grid-cols-5'>
                  <div className='text-xs'>
                    <div className='text-[10px] text-muted-foreground'>
                      {t('storage.telemetry.brokerSubscribers')}
                    </div>
                    <div className='font-mono font-semibold'>{tel.brokerStats.activeSubscribers}</div>
                  </div>
                  <div className='text-xs'>
                    <div className='text-[10px] text-muted-foreground'>
                      {t('storage.telemetry.brokerChannels')}
                    </div>
                    <div className='font-mono font-semibold'>{tel.brokerStats.activeChannels}</div>
                  </div>
                  <div className='text-xs'>
                    <div className='text-[10px] text-muted-foreground'>
                      {t('storage.telemetry.brokerPublished')}
                    </div>
                    <div className='font-mono font-semibold'>{tel.brokerStats.publishedTotal}</div>
                  </div>
                  <div className='text-xs'>
                    <div className='text-[10px] text-muted-foreground'>
                      {t('storage.telemetry.brokerDelivered')}
                    </div>
                    <div className='font-mono font-semibold'>{tel.brokerStats.deliveredTotal}</div>
                  </div>
                  <div className='text-xs'>
                    <div className='text-[10px] text-muted-foreground'>
                      {t('storage.telemetry.brokerDropped')}
                    </div>
                    <div className='font-mono font-semibold'>{tel.brokerStats.droppedTotal ?? 0}</div>
                  </div>
                </div>
              )}
            </>
          )}
        </div>
      </SheetContent>
      <ConfirmDialog
        open={cleanupConfirmOpen}
        onOpenChange={setCleanupConfirmOpen}
        destructive
        title={t('storage.telemetry.cleanupConfirmTitle')}
        desc={t('storage.telemetry.cleanupConfirmDesc', { storeId: store?.id ?? '' })}
        confirmText={t('storage.telemetry.cleanupOrphansBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={cleaning}
        handleConfirm={() => void handleCleanupOrphans()}
      />
    </Sheet>
  )
}
