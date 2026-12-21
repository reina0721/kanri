import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  FlaskConical,
  Loader2,
  Play,
  RefreshCw,
  RotateCcw,
  Trash2,
  Upload,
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
  const units = ['B', 'KB', 'MB', 'GB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

async function fileToBase64(file: File): Promise<string> {
  const buf = await file.arrayBuffer()
  const bytes = new Uint8Array(buf)
  let binary = ''
  const chunk = 0x8000
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
  }
  return btoa(binary)
}

export function OfficePreviewDiagnosticsExtras({
  previewSt,
  canWriteConfig,
  onRefreshStatus,
}: {
  previewSt?: adminAPI.AdminPreviewStatus
  canWriteConfig: boolean
  onRefreshStatus: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  // LibreOffice CLI & Rasterizer probes
  const [loBin, setLoBin] = useState('')
  const [loProbeResult, setLoProbeResult] =
    useState<adminAPI.AdminPreviewExternalProbeResult | null>(null)

  const [rasterDriver, setRasterDriver] = useState<'pdftoppm_cli' | 'mutool_cli' | 'http'>(
    'pdftoppm_cli',
  )
  const [rasterBin, setRasterBin] = useState('')
  const [rasterEndpoint, setRasterEndpoint] = useState('')
  const [rasterToken, setRasterToken] = useState('')
  const [rasterProbeResult, setRasterProbeResult] =
    useState<adminAPI.AdminPreviewExternalProbeResult | null>(null)

  // Purge confirmation dialog
  const [purgeConfirmScope, setPurgeConfirmScope] = useState<
    'builtin_only' | 'failed_only' | 'all' | null
  >(null)

  // Smoke Test runner
  const [smokeFormat, setSmokeFormat] = useState<'docx' | 'xlsx' | 'pptx'>('docx')
  const [smokeFile, setSmokeFile] = useState<File | null>(null)
  const [smokeResult, setSmokeResult] = useState<adminAPI.AdminPreviewSmokeTestResult | null>(null)

  const failedQ = useQuery({
    queryKey: ['admin-preview-failed'],
    queryFn: () => adminAPI.listAdminPreviewFailed(50),
    retry: false,
  })

  const loProbeMut = useMutation({
    mutationFn: () =>
      adminAPI.probeAdminPreviewLibreOffice({
        libreofficeBinPath: loBin.trim() || undefined,
      }),
    onSuccess: (res) => {
      setLoProbeResult(res)
      if (res.healthy) {
        toast.success(t('system.diagnostics.probeHealthyToast', { latencyMs: res.latencyMs }))
      } else {
        toast.error(res.message || t('system.diagnostics.probeFailedToast'))
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const rasterProbeMut = useMutation({
    mutationFn: () =>
      adminAPI.probeAdminPreviewRasterizer({
        driver: rasterDriver,
        binPath: rasterDriver !== 'http' ? rasterBin.trim() || undefined : undefined,
        endpoint: rasterDriver === 'http' ? rasterEndpoint.trim() || undefined : undefined,
        token: rasterDriver === 'http' ? rasterToken.trim() || undefined : undefined,
      }),
    onSuccess: (res) => {
      setRasterProbeResult(res)
      if (res.healthy) {
        toast.success(t('system.diagnostics.probeHealthyToast', { latencyMs: res.latencyMs }))
      } else {
        toast.error(res.message || t('system.diagnostics.probeFailedToast'))
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const purgeMut = useMutation({
    mutationFn: (scope: 'builtin_only' | 'failed_only' | 'all') =>
      adminAPI.purgeAdminPreviewArtifacts(scope),
    onSuccess: (res) => {
      setPurgeConfirmScope(null)
      toast.success(
        t('system.diagnostics.preview.purgeSuccessToast', { count: res.deletedCount }),
      )
      onRefreshStatus()
      void qc.invalidateQueries({ queryKey: ['admin-preview-failed'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const retryMut = useMutation({
    mutationFn: () => adminAPI.retryAdminPreviewFailed(50),
    onSuccess: (res) => {
      toast.success(
        t('system.diagnostics.preview.retrySuccessToast', { count: res.retriedCount }),
      )
      onRefreshStatus()
      void qc.invalidateQueries({ queryKey: ['admin-preview-failed'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const smokeMut = useMutation({
    mutationFn: async () => {
      if (smokeFile) {
        const dataBase64 = await fileToBase64(smokeFile)
        const ext = smokeFile.name.split('.').pop()?.toLowerCase() || smokeFormat
        return adminAPI.runAdminPreviewSmokeTest({
          format: ext,
          filename: smokeFile.name,
          dataBase64,
        })
      }
      return adminAPI.runAdminPreviewSmokeTest({ format: smokeFormat })
    },
    onSuccess: (res) => {
      setSmokeResult(res)
      if (res.healthy) {
        toast.success(
          t('system.diagnostics.preview.smokeSuccessToast', {
            engine: res.engine,
            latencyMs: res.latencyMs,
          }),
        )
      } else {
        toast.error(res.message || t('system.diagnostics.probeFailedToast'))
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const failedItems = failedQ.data?.items ?? []
  const byEngineEntries = Object.entries(previewSt?.byEngine ?? {})
  const formatMatrix = previewSt?.formatMatrix ?? []

  return (
    <div className='space-y-4'>
      {/* Engine Breakdown & Format Support Matrix */}
      {previewSt && (
        <Card data-testid='diag-preview-matrix-card'>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>
              {t('system.diagnostics.preview.engineBreakdownTitle')}
            </CardTitle>
            <CardDescription className='text-xs'>
              {t('system.diagnostics.preview.engineBreakdownDesc')}
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-3'>
            <div className='flex flex-wrap items-center gap-2'>
              <Badge variant='secondary' className='font-mono text-[11px]'>
                {t('system.officePolicy.conversionStrategy')}:{' '}
                {previewSt.conversionStrategy || 'external_preferred'}
              </Badge>
              <Badge variant='outline' className='font-mono text-[11px]'>
                {t('system.officePolicy.clientViewerMode')}:{' '}
                {previewSt.officeClientViewerMode || 'download_allowed_only'}
              </Badge>
              <Badge variant='outline' className='font-mono text-[11px]'>
                {t('system.officePolicy.secureRasterMode')}: {previewSt.secureRasterMode || 'off'}
              </Badge>
              <Badge variant='outline' className='font-mono text-[11px]'>
                {t('system.officePolicy.rasterizerDriver')}:{' '}
                {previewSt.rasterizerDriver || 'disabled'}
              </Badge>
              <Badge variant='outline' className='font-mono text-[11px]'>
                {t('system.officePolicy.watermarkDeliveryMode')}:{' '}
                {previewSt.watermarkDeliveryMode || 'tiered'}
              </Badge>
              <Badge
                variant={previewSt.cacheEnabled ? 'secondary' : 'outline'}
                className='font-mono text-[11px]'
              >
                {t('system.diagnostics.preview.l1CacheBadge')}:{' '}
                {previewSt.cacheEnabled
                  ? t('webhooks.enabledBadge')
                  : t('webhooks.disabledBadge')}
              </Badge>
              <Badge
                variant={previewSt.linearizerAvailable ? 'secondary' : 'outline'}
                className='font-mono text-[11px]'
              >
                {t('system.diagnostics.preview.linearizerBadge')}:{' '}
                {previewSt.linearizerAvailable
                  ? t('webhooks.enabledBadge')
                  : t('webhooks.disabledBadge')}
              </Badge>
              <Badge variant='outline' className='font-mono text-[11px]'>
                {t('system.diagnostics.preview.sheetSnapshotsBadge')}:{' '}
                {previewSt.sheetSnapshotCount ?? 0}
              </Badge>
              <Badge variant='outline' className='font-mono text-[11px]'>
                {t('system.diagnostics.preview.rasterPagesBadge')}:{' '}
                {previewSt.rasterPageCount ?? 0}
              </Badge>
              {byEngineEntries.map(([eng, cnt]) => (
                <Badge key={eng} variant='secondary' className='font-mono text-[11px]'>
                  {eng}: {cnt}
                </Badge>
              ))}
              {(previewSt.failedCount ?? 0) > 0 && (
                <Badge variant='destructive' className='font-mono text-[11px]'>
                  failed: {previewSt.failedCount}
                </Badge>
              )}
            </div>

            {formatMatrix.length > 0 && (
              <div className='max-h-56 overflow-auto rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className='h-8 text-xs'>
                        {t('system.diagnostics.preview.colFormat')}
                      </TableHead>
                      <TableHead className='h-8 text-xs'>
                        {t('system.diagnostics.preview.colGroup')}
                      </TableHead>
                      <TableHead className='h-8 text-xs'>
                        {t('system.diagnostics.preview.colStatus')}
                      </TableHead>
                      <TableHead className='h-8 text-xs'>
                        {t('system.diagnostics.preview.colEngines')}
                      </TableHead>
                      <TableHead className='h-8 text-xs'>
                        {t('system.diagnostics.preview.colCapabilities')}
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {formatMatrix.map((entry) => (
                      <TableRow key={entry.extension}>
                        <TableCell className='py-1.5 font-mono text-xs'>
                          .{entry.extension}
                        </TableCell>
                        <TableCell className='py-1.5 text-xs'>{entry.group}</TableCell>
                        <TableCell className='py-1.5'>
                          <Badge
                            variant={entry.enabled ? 'secondary' : 'destructive'}
                            className='text-[10px]'
                          >
                            {entry.enabled
                              ? t('webhooks.enabledBadge')
                              : t('webhooks.disabledBadge')}
                          </Badge>
                        </TableCell>
                        <TableCell className='py-1.5 font-mono text-[11px]'>
                          {(entry.engines ?? []).join(', ') || '—'}
                        </TableCell>
                        <TableCell className='py-1.5'>
                          <div className='flex flex-wrap gap-1'>
                            {entry.extractText && (
                              <Badge variant='outline' className='text-[10px]'>
                                text
                              </Badge>
                            )}
                            {entry.structuredViewer && (
                              <Badge variant='outline' className='text-[10px]'>
                                structured
                              </Badge>
                            )}
                            {entry.clientNative && (
                              <Badge variant='outline' className='text-[10px]'>
                                native
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {/* LibreOffice CLI & PDF Rasterizer Probes */}
      <div className='grid gap-4 lg:grid-cols-2'>
        <Card data-testid='diag-preview-libreoffice-card'>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>
              {t('system.diagnostics.preview.libreofficeProbeTitle')}
            </CardTitle>
            <CardDescription className='text-xs'>
              {t('system.diagnostics.preview.libreofficeProbeDesc')}
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-3'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.officePolicy.libreofficeBinPath')}</Label>
              <Input
                value={loBin}
                onChange={(e) => setLoBin(e.target.value)}
                placeholder='soffice'
                className='font-mono text-xs'
                data-testid='diag-lo-bin-input'
              />
            </div>
            <Button
              type='button'
              size='sm'
              disabled={loProbeMut.isPending || !canWriteConfig}
              onClick={() => loProbeMut.mutate()}
              data-testid='diag-lo-probe-btn'
            >
              {loProbeMut.isPending ? (
                <Loader2 className='mr-1.5 size-3.5 animate-spin' />
              ) : (
                <Play className='mr-1.5 size-3.5' />
              )}
              {t('system.diagnostics.runProbeBtn')}
            </Button>
            {loProbeResult && (
              <div
                className={`rounded-lg border p-3 text-xs ${
                  loProbeResult.healthy
                    ? 'border-emerald-500/40 bg-emerald-500/5'
                    : 'border-destructive/40 bg-destructive/5'
                }`}
                data-testid='diag-lo-probe-result'
              >
                <div className='flex items-center gap-2 font-medium'>
                  {loProbeResult.healthy ? (
                    <CheckCircle2 className='size-4 text-emerald-600' />
                  ) : (
                    <XCircle className='size-4 text-destructive' />
                  )}
                  <span>{loProbeResult.latencyMs} ms</span>
                  {loProbeResult.version && (
                    <Badge variant='outline' className='font-mono text-[10px]'>
                      {loProbeResult.version}
                    </Badge>
                  )}
                </div>
                {loProbeResult.message && (
                  <p className='mt-1 text-muted-foreground'>{loProbeResult.message}</p>
                )}
              </div>
            )}
          </CardContent>
        </Card>

        <Card data-testid='diag-preview-rasterizer-card'>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>
              {t('system.diagnostics.preview.rasterizerProbeTitle')}
            </CardTitle>
            <CardDescription className='text-xs'>
              {t('system.diagnostics.preview.rasterizerProbeDesc')}
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-3'>
            <div className='grid gap-2.5 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('system.officePolicy.rasterizerDriver')}</Label>
                <select
                  value={rasterDriver}
                  onChange={(e) =>
                    setRasterDriver(e.target.value as 'pdftoppm_cli' | 'mutool_cli' | 'http')
                  }
                  className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                  data-testid='diag-raster-driver-select'
                >
                  <option value='pdftoppm_cli'>pdftoppm_cli</option>
                  <option value='mutool_cli'>mutool_cli</option>
                  <option value='http'>http</option>
                </select>
              </div>
              {rasterDriver !== 'http' ? (
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('system.diagnostics.preview.binPathLabel')}</Label>
                  <Input
                    value={rasterBin}
                    onChange={(e) => setRasterBin(e.target.value)}
                    placeholder={rasterDriver === 'mutool_cli' ? 'mutool' : 'pdftoppm'}
                    className='font-mono text-xs'
                  />
                </div>
              ) : (
                <>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('system.diagnostics.endpointLabel')}</Label>
                    <Input
                      value={rasterEndpoint}
                      onChange={(e) => setRasterEndpoint(e.target.value)}
                      placeholder='http://rasterizer:8080'
                      className='font-mono text-xs'
                    />
                  </div>
                  <div className='space-y-1 sm:col-span-2'>
                    <Label className='text-xs'>{t('system.diagnostics.apiKeyLabel')}</Label>
                    <Input
                      type='password'
                      value={rasterToken}
                      onChange={(e) => setRasterToken(e.target.value)}
                      className='font-mono text-xs'
                    />
                  </div>
                </>
              )}
            </div>
            <Button
              type='button'
              size='sm'
              disabled={rasterProbeMut.isPending || !canWriteConfig}
              onClick={() => rasterProbeMut.mutate()}
              data-testid='diag-raster-probe-btn'
            >
              {rasterProbeMut.isPending ? (
                <Loader2 className='mr-1.5 size-3.5 animate-spin' />
              ) : (
                <Play className='mr-1.5 size-3.5' />
              )}
              {t('system.diagnostics.runProbeBtn')}
            </Button>
            {rasterProbeResult && (
              <div
                className={`rounded-lg border p-3 text-xs ${
                  rasterProbeResult.healthy
                    ? 'border-emerald-500/40 bg-emerald-500/5'
                    : 'border-destructive/40 bg-destructive/5'
                }`}
                data-testid='diag-raster-probe-result'
              >
                <div className='flex items-center gap-2 font-medium'>
                  {rasterProbeResult.healthy ? (
                    <CheckCircle2 className='size-4 text-emerald-600' />
                  ) : (
                    <XCircle className='size-4 text-destructive' />
                  )}
                  <span>{rasterProbeResult.latencyMs} ms</span>
                  {rasterProbeResult.version && (
                    <Badge variant='outline' className='font-mono text-[10px]'>
                      {rasterProbeResult.version}
                    </Badge>
                  )}
                </div>
                {rasterProbeResult.message && (
                  <p className='mt-1 text-muted-foreground'>{rasterProbeResult.message}</p>
                )}
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Interactive Conversion Smoke Test Runner */}
      <Card data-testid='diag-preview-smoke-card'>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <FlaskConical className='size-4 text-primary' />
            <span>{t('system.diagnostics.preview.smokeTitle')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>
            {t('system.diagnostics.preview.smokeDesc')}
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-3'>
          <div className='flex flex-wrap items-end gap-3'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.diagnostics.preview.smokeSampleLabel')}</Label>
              <select
                value={smokeFormat}
                onChange={(e) => setSmokeFormat(e.target.value as 'docx' | 'xlsx' | 'pptx')}
                className='flex h-9 rounded-md border border-input bg-background px-3 text-sm'
                data-testid='diag-smoke-format-select'
              >
                <option value='docx'>Word (.docx CJK + Table)</option>
                <option value='xlsx'>Excel (.xlsx Multi-column)</option>
                <option value='pptx'>PowerPoint (.pptx 16:9 + Notes)</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.diagnostics.preview.smokeUploadLabel')}</Label>
              <label className='flex h-9 cursor-pointer items-center gap-1.5 rounded-md border border-input px-3 text-xs hover:bg-muted'>
                <Upload className='size-3.5' />
                <span className='max-w-44 truncate'>
                  {smokeFile ? smokeFile.name : t('system.diagnostics.preview.smokeOptionalFile')}
                </span>
                <input
                  type='file'
                  className='hidden'
                  accept='.docx,.xlsx,.pptx,.doc,.xls,.ppt,.odt,.ods,.odp,.rtf'
                  onChange={(e) => setSmokeFile(e.target.files?.[0] ?? null)}
                />
              </label>
            </div>
            {smokeFile && (
              <Button type='button' size='sm' variant='ghost' onClick={() => setSmokeFile(null)}>
                {t('common.clear')}
              </Button>
            )}
            <Button
              type='button'
              size='sm'
              disabled={smokeMut.isPending || !canWriteConfig}
              onClick={() => smokeMut.mutate()}
              data-testid='diag-smoke-run-btn'
            >
              {smokeMut.isPending ? (
                <Loader2 className='mr-1.5 size-3.5 animate-spin' />
              ) : (
                <Play className='mr-1.5 size-3.5' />
              )}
              {t('system.diagnostics.preview.smokeRunBtn')}
            </Button>
          </div>

          {smokeResult && (
            <div
              className={`grid gap-3 rounded-lg border p-3 text-xs lg:grid-cols-12 ${
                smokeResult.healthy
                  ? 'border-emerald-500/40 bg-emerald-500/5'
                  : 'border-destructive/40 bg-destructive/5'
              }`}
              data-testid='diag-smoke-result'
            >
              <div className='space-y-2 lg:col-span-7'>
                <div className='flex flex-wrap items-center gap-2 font-medium'>
                  {smokeResult.healthy ? (
                    <CheckCircle2 className='size-4 text-emerald-600' />
                  ) : (
                    <XCircle className='size-4 text-destructive' />
                  )}
                  <span className='font-mono'>{smokeResult.filename}</span>
                  <Badge variant='secondary' className='font-mono text-[10px]'>
                    {smokeResult.engine}
                    {smokeResult.engineVersion ? ` (${smokeResult.engineVersion})` : ''}
                  </Badge>
                  <Badge variant='outline' className='font-mono text-[10px]'>
                    {smokeResult.latencyMs} ms
                  </Badge>
                  <Badge variant='outline' className='font-mono text-[10px]'>
                    {smokeResult.pageCount} p · {formatBytes(smokeResult.pdfSizeBytes)}
                  </Badge>
                </div>
                {smokeResult.warnings && smokeResult.warnings.length > 0 && (
                  <div className='flex items-start gap-1.5 rounded border border-amber-500/40 bg-amber-500/10 p-2 text-[11px] text-amber-800 dark:text-amber-200'>
                    <AlertTriangle className='mt-0.5 size-3.5 shrink-0' />
                    <span>{smokeResult.warnings.join(' · ')}</span>
                  </div>
                )}
                {smokeResult.extractedTextSnippet && (
                  <pre className='max-h-28 overflow-auto whitespace-pre-wrap rounded border bg-background/70 p-2 font-mono text-[11px]'>
                    {smokeResult.extractedTextSnippet}
                  </pre>
                )}
                {smokeResult.errorCode && (
                  <p className='text-destructive'>
                    [{smokeResult.errorCode}] {smokeResult.message}
                  </p>
                )}
              </div>
              {smokeResult.previewDataBase64 && (
                <div className='flex items-center justify-center rounded border bg-background p-2 lg:col-span-5'>
                  <img
                    src={`data:image/png;base64,${smokeResult.previewDataBase64}`}
                    alt={smokeResult.filename}
                    className='max-h-44 rounded border shadow-sm'
                  />
                </div>
              )}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Failed Conversions & Cache Governance */}
      <Card data-testid='diag-preview-cache-card'>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
          <div>
            <CardTitle className='text-base'>
              {t('system.diagnostics.preview.cacheGovernanceTitle')}
            </CardTitle>
            <CardDescription className='text-xs'>
              {t('system.diagnostics.preview.cacheGovernanceDesc')}
            </CardDescription>
          </div>
          <div className='flex flex-wrap gap-2'>
            <Button
              type='button'
              size='sm'
              variant='outline'
              onClick={() => void failedQ.refetch()}
            >
              <RefreshCw className='mr-1.5 size-3.5' />
              {t('common.refresh')}
            </Button>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={!canWriteConfig || retryMut.isPending || failedItems.length === 0}
              onClick={() => retryMut.mutate()}
              data-testid='diag-preview-retry-btn'
            >
              <RotateCcw className='mr-1.5 size-3.5' />
              {t('system.diagnostics.preview.retryFailedBtn')}
            </Button>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={!canWriteConfig || purgeMut.isPending}
              onClick={() => setPurgeConfirmScope('builtin_only')}
              data-testid='diag-preview-purge-builtin-btn'
            >
              <Trash2 className='mr-1.5 size-3.5' />
              {t('system.diagnostics.preview.purgeBuiltinBtn')}
            </Button>
            <Button
              type='button'
              size='sm'
              variant='destructive'
              disabled={!canWriteConfig || purgeMut.isPending}
              onClick={() => setPurgeConfirmScope('all')}
              data-testid='diag-preview-purge-all-btn'
            >
              <Trash2 className='mr-1.5 size-3.5' />
              {t('system.diagnostics.preview.purgeAllBtn')}
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          {failedQ.isLoading ? (
            <Loader2 className='mx-auto my-4 size-5 animate-spin text-muted-foreground' />
          ) : failedItems.length === 0 ? (
            <p className='text-xs text-muted-foreground'>
              {t('system.diagnostics.preview.noFailedArtifacts')}
            </p>
          ) : (
            <div className='max-h-56 overflow-auto rounded-md border'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className='h-8 text-xs'>
                      {t('system.diagnostics.preview.colFile')}
                    </TableHead>
                    <TableHead className='h-8 text-xs'>
                      {t('system.diagnostics.preview.colErrorCode')}
                    </TableHead>
                    <TableHead className='h-8 text-xs'>
                      {t('system.diagnostics.preview.colDetail')}
                    </TableHead>
                    <TableHead className='h-8 text-xs'>
                      {t('system.diagnostics.preview.colUpdatedAt')}
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {failedItems.map((item) => (
                    <TableRow key={item.sourceSha256}>
                      <TableCell className='py-1.5 font-mono text-xs'>
                        <div>{item.sourceFilename || item.sourceSha256.slice(0, 12)}</div>
                      </TableCell>
                      <TableCell className='py-1.5'>
                        <Badge variant='destructive' className='font-mono text-[10px]'>
                          {item.errorCode || 'conversion_failed'}
                        </Badge>
                      </TableCell>
                      <TableCell
                        className='max-w-md break-words py-1.5 text-xs text-muted-foreground'
                        title={item.errorDetail || undefined}
                      >
                        {item.errorDetail || '—'}
                      </TableCell>
                      <TableCell className='py-1.5 font-mono text-[11px] text-muted-foreground'>
                        {item.updatedAt ? new Date(item.updatedAt).toLocaleString() : '—'}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <ConfirmDialog
        open={purgeConfirmScope !== null}
        onOpenChange={(open) => {
          if (!open) setPurgeConfirmScope(null)
        }}
        title={t('system.diagnostics.preview.purgeConfirmTitle')}
        desc={
          purgeConfirmScope === 'all'
            ? t('system.diagnostics.preview.purgeAllConfirmDesc')
            : t('system.diagnostics.preview.purgeBuiltinConfirmDesc')
        }
        destructive={purgeConfirmScope === 'all'}
        isLoading={purgeMut.isPending}
        handleConfirm={() => {
          if (purgeConfirmScope) purgeMut.mutate(purgeConfirmScope)
        }}
      />
    </div>
  )
}
