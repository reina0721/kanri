import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Bug,
  CheckCircle2,
  Loader2,
  Play,
  RefreshCw,
  Save,
  ShieldCheck,
  Trash2,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
import { QueryErrorTableRow } from '@/components/query-error-state'

interface AntivirusTabProps {
  canWrite: boolean
  dlpConfig?: adminAPI.RuntimeConfigNamespaceView
  dlpReady?: boolean
}

export function AntivirusTab({
  canWrite,
  dlpConfig,
  dlpReady = Boolean(dlpConfig),
}: AntivirusTabProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [draft, setDraft] = useState<Record<string, unknown> | null>(null)
  const [timeoutDraft, setTimeoutDraft] = useState<string | null>(null)
  const [maxMbDraft, setMaxMbDraft] = useState<string | null>(null)
  const [probeResult, setProbeResult] = useState<adminAPI.DlpAvProbeResult | null>(null)
  const [confirmAction, setConfirmAction] = useState<
    null | { kind: 'release' | 'purge'; sha256: string }
  >(null)

  const quarantineQ = useQuery({
    queryKey: ['admin-dlp-quarantine'],
    queryFn: () => adminAPI.listDlpQuarantine(50),
  })

  const effective = useMemo(
    () => ({ ...(dlpConfig?.values ?? {}), ...(draft ?? {}) }),
    [dlpConfig?.values, draft],
  )

  const saveMut = useMutation({
    mutationFn: () => {
      if (!dlpReady) {
        return Promise.reject(new Error(t('common.loadError')))
      }
      const rawTimeout =
        timeoutDraft !== null ? Number(timeoutDraft) : Number(effective.avTimeoutSeconds ?? 30)
      const clampedTimeout = Number.isFinite(rawTimeout)
        ? Math.min(120, Math.max(5, Math.trunc(rawTimeout)))
        : 30
      const rawMb =
        maxMbDraft !== null
          ? Number(maxMbDraft)
          : Math.round(Number(effective.avMaxBytes ?? 104857600) / (1024 * 1024))
      const clampedMb = Number.isFinite(rawMb)
        ? Math.min(512, Math.max(1, Math.trunc(rawMb)))
        : 100
      return adminAPI.putRuntimeConfigNamespace(
        'security.dlp',
        {
          ...effective,
          avTimeoutSeconds: clampedTimeout,
          avMaxBytes: clampedMb * 1024 * 1024,
        },
        t('dlp.antivirus.changeNote'),
      )
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'security.dlp'], saved)
      setDraft(null)
      setTimeoutDraft(null)
      setMaxMbDraft(null)
      toast.success(t('dlp.policySavedToast'))
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'security.dlp'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const probeMut = useMutation({
    mutationFn: () =>
      adminAPI.probeDlpAntivirus({
        provider: String(effective.avProvider ?? 'clamav'),
        endpoint: String(effective.avEndpoint ?? ''),
      }),
    onSuccess: (res) => {
      setProbeResult(res)
      if (res.ok) {
        toast.success(t('dlp.antivirus.probeOkToast'))
      } else {
        toast.error(
          `${t('dlp.antivirus.probeFailToast')}: ${res.error || t('common.unreachable')}`,
        )
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const releaseMut = useMutation({
    mutationFn: (sha256: string) => adminAPI.releaseDlpQuarantineBlob(sha256),
    onSuccess: () => {
      setConfirmAction(null)
      toast.success(t('dlp.antivirus.releasedToast'))
      void qc.invalidateQueries({ queryKey: ['admin-dlp-quarantine'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const purgeMut = useMutation({
    mutationFn: (sha256: string) => adminAPI.purgeDlpQuarantineBlob(sha256),
    onSuccess: () => {
      setConfirmAction(null)
      toast.success(t('dlp.antivirus.purgedToast'))
      void qc.invalidateQueries({ queryKey: ['admin-dlp-quarantine'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const maxMb = Math.round(Number(effective.avMaxBytes ?? 104857600) / (1024 * 1024))
  const quarantined = quarantineQ.data ?? []

  return (
    <div className='space-y-4'>
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Bug className='size-4 text-primary' />
            <span>{t('dlp.antivirus.title')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>{t('dlp.antivirus.desc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
            <div>
              <Label className='text-xs font-medium'>{t('dlp.antivirus.enabled')}</Label>
              <p className='text-[11px] text-muted-foreground'>{t('dlp.antivirus.enabledHint')}</p>
            </div>
            <Switch
              disabled={!canWrite}
              checked={Boolean(effective.avScanEnabled)}
              onCheckedChange={(v) => setDraft({ ...effective, avScanEnabled: v })}
              data-testid='dlp-switch-av-enabled'
            />
          </div>

          <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('dlp.antivirus.provider')}</Label>
              <select
                disabled={!canWrite}
                value={String(effective.avProvider ?? 'clamav')}
                onChange={(e) => setDraft({ ...effective, avProvider: e.target.value })}
                className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
              >
                <option value='clamav'>ClamAV (INSTREAM)</option>
                <option value='icap'>ICAP (RFC 3507 RESPMOD)</option>
              </select>
            </div>

            <div className='space-y-1 sm:col-span-2'>
              <Label className='text-xs'>{t('dlp.antivirus.endpoint')}</Label>
              <Input
                disabled={!canWrite}
                value={String(effective.avEndpoint ?? 'tcp://clamav:3310')}
                onChange={(e) => setDraft({ ...effective, avEndpoint: e.target.value })}
                placeholder='tcp://clamav:3310'
                className='font-mono text-xs'
                data-testid='dlp-av-endpoint-input'
              />
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('dlp.antivirus.failurePolicy')}</Label>
              <select
                disabled={!canWrite}
                value={String(effective.avFailurePolicy ?? 'fail_closed')}
                onChange={(e) => setDraft({ ...effective, avFailurePolicy: e.target.value })}
                className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
              >
                <option value='fail_closed'>{t('dlp.antivirus.failClosed')}</option>
                <option value='fail_open'>{t('dlp.antivirus.failOpen')}</option>
              </select>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('dlp.antivirus.infectedAction')}</Label>
              <select
                disabled={!canWrite}
                value={String(effective.avInfectedAction ?? 'quarantine')}
                onChange={(e) => setDraft({ ...effective, avInfectedAction: e.target.value })}
                className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
              >
                <option value='quarantine'>{t('dlp.contentScan.modeQuarantine')}</option>
                <option value='block'>{t('dlp.contentScan.modeBlock')}</option>
              </select>
            </div>

            <div className='grid grid-cols-2 gap-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('dlp.antivirus.timeoutSec')}</Label>
                <Input
                  disabled={!canWrite}
                  type='number'
                  min={5}
                  max={120}
                  value={timeoutDraft ?? String(effective.avTimeoutSeconds ?? 30)}
                  onChange={(e) => setTimeoutDraft(e.target.value)}
                  onBlur={() => {
                    if (timeoutDraft === null) return
                    const n = Number(timeoutDraft)
                    const clamped = Number.isFinite(n)
                      ? Math.min(120, Math.max(5, Math.trunc(n)))
                      : 30
                    setDraft({ ...effective, avTimeoutSeconds: clamped })
                    setTimeoutDraft(null)
                  }}
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('dlp.antivirus.maxSizeMb')}</Label>
                <Input
                  disabled={!canWrite}
                  type='number'
                  min={1}
                  max={512}
                  value={maxMbDraft ?? String(maxMb)}
                  onChange={(e) => setMaxMbDraft(e.target.value)}
                  onBlur={() => {
                    if (maxMbDraft === null) return
                    const n = Number(maxMbDraft)
                    const clamped = Number.isFinite(n)
                      ? Math.min(512, Math.max(1, Math.trunc(n)))
                      : 100
                    setDraft({ ...effective, avMaxBytes: clamped * 1024 * 1024 })
                    setMaxMbDraft(null)
                  }}
                  className='font-mono text-xs'
                />
              </div>
            </div>
          </div>

          <div className='flex flex-wrap items-center justify-between gap-2'>
            <Button
              type='button'
              variant='outline'
              disabled={probeMut.isPending}
              onClick={() => probeMut.mutate()}
              data-testid='dlp-av-probe-btn'
            >
              {probeMut.isPending ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <Play className='mr-1.5 size-4' />
              )}
              {t('dlp.antivirus.probeBtn')}
            </Button>

            {canWrite && (
              <Button
                type='button'
                disabled={saveMut.isPending || !dlpReady}
                onClick={() => saveMut.mutate()}
                data-testid='dlp-save-av-btn'
              >
                {saveMut.isPending ? (
                  <Loader2 className='mr-1.5 size-4 animate-spin' />
                ) : (
                  <Save className='mr-1.5 size-4' />
                )}
                {t('common.save')}
              </Button>
            )}
          </div>

          {probeResult && (
            <div
              className={`flex flex-wrap items-center justify-between gap-2 rounded-lg border p-3 text-xs ${
                probeResult.ok
                  ? 'border-emerald-500/40 bg-emerald-500/5'
                  : 'border-destructive/40 bg-destructive/5'
              }`}
              data-testid='dlp-av-probe-result'
            >
              <div className='flex items-center gap-2'>
                {probeResult.ok ? (
                  <CheckCircle2 className='size-4 text-emerald-600' />
                ) : (
                  <XCircle className='size-4 text-destructive' />
                )}
                <span className='font-medium'>
                  {probeResult.ok ? probeResult.version || 'OK' : probeResult.error || 'Failed'}
                </span>
              </div>
              <div className='flex items-center gap-1.5'>
                <Badge variant='outline' className='font-mono text-[10px]'>
                  {probeResult.provider} · {probeResult.endpoint}
                </Badge>
                <Badge variant='secondary' className='font-mono text-[10px]'>
                  {probeResult.latencyMs} ms
                </Badge>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Quarantine Vault */}
      <Card>
        <CardHeader className='flex flex-row items-center justify-between pb-3'>
          <div>
            <CardTitle className='text-base'>{t('dlp.antivirus.quarantineTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('dlp.antivirus.quarantineDesc')}</CardDescription>
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => void quarantineQ.refetch()}
          >
            <RefreshCw className='mr-1.5 size-3.5' />
            {t('common.refresh')}
          </Button>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>SHA-256</TableHead>
                  <TableHead>{t('dlp.antivirus.colMimeSize')}</TableHead>
                  <TableHead>{t('dlp.antivirus.colReason')}</TableHead>
                  <TableHead>{t('dlp.colUpdatedAt')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {quarantineQ.isLoading ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-8 text-center'>
                      <Loader2 className='mx-auto size-5 animate-spin text-muted-foreground' />
                    </TableCell>
                  </TableRow>
                ) : quarantineQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={5}
                    error={quarantineQ.error}
                    onRetry={() => void quarantineQ.refetch()}
                    isRetrying={quarantineQ.isFetching}
                    testId='dlp-quarantine-error'
                  />
                ) : quarantined.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-8 text-center text-xs text-muted-foreground'>
                      {t('dlp.antivirus.quarantineEmpty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  quarantined.map((b) => (
                    <TableRow key={b.sha256} data-testid={`dlp-quarantine-row-${b.sha256}`}>
                      <TableCell className='font-mono text-xs'>{b.sha256.slice(0, 16)}…</TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        {b.mimeType || '—'} · {b.sizeBytes} B
                      </TableCell>
                      <TableCell>
                        <Badge variant='destructive' className='text-[10px]'>
                          {b.reason || 'quarantined'}
                        </Badge>
                      </TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        {new Date(b.createdAt).toLocaleString()}
                      </TableCell>
                      <TableCell className='text-right'>
                        {canWrite && (
                          <div className='flex justify-end gap-1'>
                            <Button
                              type='button'
                              size='sm'
                              variant='outline'
                              className='h-7 text-xs'
                              onClick={() =>
                                setConfirmAction({ kind: 'release', sha256: b.sha256 })
                              }
                              data-testid={`dlp-quarantine-release-${b.sha256}`}
                            >
                              <ShieldCheck className='mr-1 size-3' />
                              {t('dlp.antivirus.releaseBtn')}
                            </Button>
                            <Button
                              type='button'
                              size='sm'
                              variant='destructive'
                              className='h-7 text-xs'
                              onClick={() => setConfirmAction({ kind: 'purge', sha256: b.sha256 })}
                              data-testid={`dlp-quarantine-purge-${b.sha256}`}
                            >
                              <Trash2 className='mr-1 size-3' />
                              {t('dlp.antivirus.purgeBtn')}
                            </Button>
                          </div>
                        )}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <ConfirmDialog
        open={Boolean(confirmAction)}
        onOpenChange={(v) => {
          if (!v) setConfirmAction(null)
        }}
        title={
          confirmAction?.kind === 'release'
            ? t('dlp.antivirus.releaseConfirmTitle')
            : t('dlp.antivirus.purgeConfirmTitle')
        }
        desc={
          confirmAction?.kind === 'release'
            ? t('dlp.antivirus.releaseConfirmDesc', { sha: confirmAction?.sha256.slice(0, 16) })
            : t('dlp.antivirus.purgeConfirmDesc', { sha: confirmAction?.sha256.slice(0, 16) })
        }
        destructive={confirmAction?.kind === 'purge'}
        isLoading={releaseMut.isPending || purgeMut.isPending}
        handleConfirm={() => {
          if (!confirmAction) return
          if (confirmAction.kind === 'release') {
            releaseMut.mutate(confirmAction.sha256)
          } else {
            purgeMut.mutate(confirmAction.sha256)
          }
        }}
      />
    </div>
  )
}
