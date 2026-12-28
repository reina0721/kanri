import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  CheckCircle2,
  Eye,
  EyeOff,
  Info,
  KeyRound,
  Loader2,
  Lock,
  RefreshCw,
  RotateCw,
  Search,
  ShieldCheck,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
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
import { QueryErrorBanner } from '@/components/query-error-state'

export function SecretsPanel() {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const canWriteSecrets = useAuthStore((s) => s.hasPermission('admin.secrets.write'))

  const [resource, setResource] = useState('')
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<adminAPI.AdminSecretPayload | null>(null)
  const [revealedKeys, setRevealedKeys] = useState<Record<string, boolean>>({})
  const [rotateConfirmOpen, setRotateConfirmOpen] = useState(false)
  const [rotationResult, setRotationResult] = useState<adminAPI.RotateEnvelopesResult | null>(null)

  const hasBearer = Boolean(bearerToken.trim())

  const overviewQ = useQuery({
    queryKey: ['admin-secrets-overview', hasBearer],
    queryFn: () => adminAPI.getAdminSecretsOverview(useAuthStore.getState().bearerToken.trim()),
    enabled: hasBearer,
    retry: false,
  })
  const overview = hasBearer ? (overviewQ.data ?? null) : null
  const activeResult = hasBearer ? result : null
  const encryption = overview?.encryption

  const rotateMut = useMutation({
    mutationFn: () => {
      const tok = bearerToken.trim()
      if (!tok) return Promise.reject(new Error(t('elevated.unlockRequired')))
      return adminAPI.rotateAdminSecretEnvelopes(tok)
    },
    onSuccess: (res) => {
      setRotationResult(res)
      setRotateConfirmOpen(false)
      if (res.totalFailed > 0) {
        toast.warning(
          t('system.secrets.rotatePartialToast', {
            rotated: res.totalRotated,
            failed: res.totalFailed,
          }),
        )
      } else {
        toast.success(t('system.secrets.rotateSuccessToast', { rotated: res.totalRotated }))
      }
      void overviewQ.refetch()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleInspect = async (
    e?: React.FormEvent,
    overrideToken?: string,
    targetOverride?: string,
  ) => {
    e?.preventDefault()
    const target = (targetOverride ?? resource).trim()
    if (!target) return
    if (targetOverride) setResource(targetOverride)
    const tok = (overrideToken ?? bearerToken).trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setLoading(true)
    setRevealedKeys({})
    try {
      const payload = await adminAPI.getAdminSecret(tok, target)
      setResult(payload)
    } catch (err) {
      setResult(null)
      toast.error(parseAdminError(err).message)
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className='space-y-4' data-testid='system-secrets-panel'>
      <ElevatedBearerBar
        description={t('system.secrets.elevatedDesc')}
        onUnlocked={(tok) => {
          if (resource.trim()) void handleInspect(undefined, tok)
        }}
      />

      {overviewQ.isError && (
        <QueryErrorBanner
          error={overviewQ.error}
          onRetry={() => void overviewQ.refetch()}
          isRetrying={overviewQ.isFetching}
          testId='secrets-overview-error'
        />
      )}

      {overview && (
        <Card data-testid='secrets-encryption-card'>
          <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
            <div>
              <CardTitle className='flex items-center gap-2 text-base'>
                <Lock className='size-4 text-primary' />
                <span>{t('system.secrets.encryptionTitle')}</span>
                <Badge variant={encryption?.enabled ? 'secondary' : 'outline'}>
                  {encryption?.enabled
                    ? t('system.secrets.encryptionEnabledBadge')
                    : t('system.secrets.encryptionDisabledBadge')}
                </Badge>
              </CardTitle>
              <CardDescription className='text-xs'>
                {t('system.secrets.encryptionDesc')}
              </CardDescription>
            </div>
            {canWriteSecrets && (
              <Button
                type='button'
                size='sm'
                variant='destructive'
                disabled={!encryption?.enabled || !bearerToken.trim() || rotateMut.isPending}
                onClick={() => setRotateConfirmOpen(true)}
                data-testid='secrets-rotate-envelopes-btn'
              >
                {rotateMut.isPending ? (
                  <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                ) : (
                  <RotateCw className='mr-1.5 size-3.5' />
                )}
                {t('system.secrets.rotateBtn')}
              </Button>
            )}
          </CardHeader>
          <CardContent className='space-y-4'>
            <div className='grid gap-3 text-xs sm:grid-cols-2 lg:grid-cols-4'>
              <div className='rounded-lg border p-2.5'>
                <p className='text-muted-foreground'>{t('system.secrets.activeKeyIdLabel')}</p>
                <p className='mt-1 font-mono text-sm font-semibold' data-testid='secrets-active-key-id'>
                  {encryption?.activeKeyId || '—'}
                </p>
              </div>
              <div className='rounded-lg border p-2.5'>
                <p className='text-muted-foreground'>{t('system.secrets.keyringCountLabel')}</p>
                <p className='mt-1 font-mono text-sm font-semibold'>
                  {encryption?.keyCount ?? 0}
                </p>
              </div>
              <div className='rounded-lg border p-2.5'>
                <p className='text-muted-foreground'>{t('system.secrets.keyringSourceLabel')}</p>
                <p className='mt-1 font-mono text-sm font-semibold'>
                  {encryption?.source || 'none'}
                </p>
              </div>
              <div className='rounded-lg border p-2.5'>
                <p className='text-muted-foreground'>{t('system.secrets.providerLabel')}</p>
                <p className='mt-1 font-mono text-sm font-semibold'>
                  {overview.provider || 'local'}
                </p>
              </div>
            </div>

            {(encryption?.rotators?.length ?? 0) > 0 && (
              <div className='flex flex-wrap items-center gap-1.5 text-xs'>
                <span className='text-muted-foreground'>{t('system.secrets.registeredDomains')}:</span>
                {encryption!.rotators.map((rot) => (
                  <Badge key={rot} variant='outline' className='font-mono text-[10px]'>
                    {rot}
                  </Badge>
                ))}
              </div>
            )}

            {rotationResult && (
              <div
                className='space-y-3 rounded-lg border bg-muted/20 p-3'
                data-testid='secrets-rotation-result'
              >
                <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
                  <span className='font-semibold'>
                    {t('system.secrets.rotationResultTitle', {
                      keyId: rotationResult.activeKeyId,
                    })}
                  </span>
                  <div className='flex flex-wrap gap-1.5 font-mono text-[11px]'>
                    <Badge variant='secondary'>
                      {t('system.secrets.rotatedCount', { count: rotationResult.totalRotated })}
                    </Badge>
                    <Badge variant='outline'>
                      {t('system.secrets.skippedCount', {
                        count: Math.max(
                          0,
                          rotationResult.totalScanned -
                            rotationResult.totalRotated -
                            rotationResult.totalFailed,
                        ),
                      })}
                    </Badge>
                    {rotationResult.totalFailed > 0 && (
                      <Badge variant='destructive'>
                        {t('system.secrets.failedCount', { count: rotationResult.totalFailed })}
                      </Badge>
                    )}
                  </div>
                </div>
                <div className='rounded-md border bg-background'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className='text-xs'>{t('system.secrets.colTarget')}</TableHead>
                        <TableHead className='text-right text-xs'>
                          {t('system.secrets.colScanned')}
                        </TableHead>
                        <TableHead className='text-right text-xs'>
                          {t('system.secrets.colRotated')}
                        </TableHead>
                        <TableHead className='text-right text-xs'>
                          {t('system.secrets.colSkipped')}
                        </TableHead>
                        <TableHead className='text-right text-xs'>
                          {t('system.secrets.colFailed')}
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {rotationResult.results.map((row) => {
                        const skipped = Math.max(0, row.scanned - row.rotated - row.failed)
                        return (
                          <TableRow key={row.target}>
                            <TableCell className='font-mono text-xs'>
                              <div>{row.target}</div>
                              {row.error && (
                                <div className='text-[11px] text-destructive'>{row.error}</div>
                              )}
                            </TableCell>
                            <TableCell className='text-right font-mono text-xs'>
                              {row.scanned}
                            </TableCell>
                            <TableCell className='text-right font-mono text-xs font-medium text-emerald-700 dark:text-emerald-300'>
                              {row.rotated}
                            </TableCell>
                            <TableCell className='text-right font-mono text-xs text-muted-foreground'>
                              {skipped}
                            </TableCell>
                            <TableCell className='text-right font-mono text-xs text-destructive'>
                              {row.failed}
                            </TableCell>
                          </TableRow>
                        )
                      })}
                    </TableBody>
                  </Table>
                </div>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {overview && (
        <Card>
          <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
            <div>
              <CardTitle className='flex items-center gap-2 text-base'>
                <ShieldCheck className='size-4 text-primary' />
                <span>{t('system.secrets.overviewTitle')}</span>
                <Badge variant={overview.configured ? 'secondary' : 'outline'}>
                  {overview.provider || 'local'}
                </Badge>
              </CardTitle>
              <CardDescription className='text-xs'>
                {t('system.secrets.overviewDesc')}
              </CardDescription>
            </div>
            <Button
              size='sm'
              variant='outline'
              disabled={overviewQ.isFetching}
              onClick={() => void overviewQ.refetch()}
            >
              <RefreshCw
                className={`mr-1.5 size-3.5 ${overviewQ.isFetching ? 'animate-spin' : ''}`}
              />
              {t('common.refresh')}
            </Button>
          </CardHeader>
          <CardContent className='space-y-4'>
            <div className='flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-muted/20 px-3.5 py-2.5 text-xs'>
              <div className='flex items-center gap-2'>
                <CheckCircle2
                  className={`size-4 ${
                    overview.localSigningSecret?.configured
                      ? 'text-emerald-600'
                      : 'text-amber-600'
                  }`}
                />
                <span className='font-medium'>{t('system.secrets.localSigningSecretLabel')}</span>
                <span className='font-mono text-muted-foreground'>
                  ({overview.localSigningSecret?.source || 'STORAGE_SIGNING_SECRET'})
                </span>
              </div>
              <Badge
                variant={overview.localSigningSecret?.configured ? 'secondary' : 'destructive'}
              >
                {overview.localSigningSecret?.configured
                  ? t('system.secrets.configuredBadge')
                  : t('system.secrets.missingBadge')}
              </Badge>
            </div>

            {!overview.configured ? (
              <div
                className='flex items-start gap-2.5 rounded-lg border border-blue-500/30 bg-blue-500/5 px-3.5 py-3 text-xs text-blue-900 dark:text-blue-200'
                data-testid='secrets-local-mode-notice'
              >
                <Info className='mt-0.5 size-4 shrink-0' />
                <p>{t('system.secrets.localModeNotice')}</p>
              </div>
            ) : (
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('system.secrets.colResource')}</TableHead>
                      <TableHead>{t('common.status')}</TableHead>
                      <TableHead>{t('system.secrets.colRotation')}</TableHead>
                      <TableHead>{t('system.secrets.colLastRotated')}</TableHead>
                      <TableHead>{t('system.secrets.colVersions')}</TableHead>
                      <TableHead className='text-right'>{t('common.actions')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(overview.resources ?? []).length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={6}
                          className='py-6 text-center text-xs text-muted-foreground'
                        >
                          {t('common.empty')}
                        </TableCell>
                      </TableRow>
                    ) : (
                      overview.resources.map((res) => (
                        <TableRow key={res.resource}>
                          <TableCell className='font-mono text-xs font-medium'>
                            {res.resource}
                          </TableCell>
                          <TableCell>
                            <Badge
                              variant={res.status === 'ok' ? 'secondary' : 'destructive'}
                              className='text-[10px]'
                            >
                              {res.status}
                            </Badge>
                          </TableCell>
                          <TableCell className='text-xs'>
                            {res.rotationEnabled
                              ? t('system.secrets.rotationOn')
                              : t('system.secrets.rotationOff')}
                          </TableCell>
                          <TableCell className='text-xs text-muted-foreground'>
                            {res.lastRotatedAt
                              ? new Date(res.lastRotatedAt).toLocaleString()
                              : '—'}
                          </TableCell>
                          <TableCell className='font-mono text-xs'>{res.versionCount}</TableCell>
                          <TableCell className='text-right'>
                            <Button
                              size='sm'
                              variant='outline'
                              className='h-7 text-xs'
                              onClick={() => void handleInspect(undefined, undefined, res.resource)}
                            >
                              {t('system.secrets.inspectBtn')}
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <KeyRound className='size-4 text-primary' />
            <span>{t('system.secrets.title')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>{t('system.secrets.desc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          <form onSubmit={(e) => void handleInspect(e)} className='flex flex-wrap gap-2'>
            <Input
              value={resource}
              onChange={(e) => setResource(e.target.value)}
              placeholder={t('system.secrets.resourcePlaceholder')}
              className='max-w-sm font-mono text-sm'
              required
            />
            <Button type='submit' size='sm' disabled={loading}>
              {loading ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <Search className='mr-1.5 size-4' />
              )}
              {t('system.secrets.inspectBtn')}
            </Button>
          </form>

          {activeResult && (
            <div className='space-y-2 rounded-lg border p-3 text-xs'>
              <div className='flex items-center justify-between'>
                <span className='font-mono font-semibold'>{activeResult.resource}</span>
                <Badge variant='secondary'>
                  {t('system.secrets.keyCount', { count: Object.keys(activeResult.values ?? {}).length })}
                </Badge>
              </div>
              <div className='space-y-1.5'>
                {Object.entries(activeResult.values ?? {}).map(([k, v]) => {
                  const revealed = Boolean(revealedKeys[k])
                  return (
                    <div
                      key={k}
                      className='flex items-center justify-between gap-2 rounded bg-muted/40 px-2.5 py-1.5'
                    >
                      <div className='min-w-0'>
                        <span className='font-mono font-medium'>{k}: </span>
                        <span className='font-mono text-muted-foreground'>
                          {revealed ? JSON.stringify(v) : '••••••••••••'}
                        </span>
                      </div>
                      <Button
                        type='button'
                        size='icon'
                        variant='ghost'
                        className='h-6 w-6 shrink-0'
                        aria-label={
                          revealed ? t('system.secrets.hideValue') : t('system.secrets.revealValue')
                        }
                        title={
                          revealed ? t('system.secrets.hideValue') : t('system.secrets.revealValue')
                        }
                        onClick={() =>
                          setRevealedKeys((prev) => ({ ...prev, [k]: !prev[k] }))
                        }
                      >
                        {revealed ? <EyeOff className='size-3.5' /> : <Eye className='size-3.5' />}
                      </Button>
                    </div>
                  )
                })}
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <ConfirmDialog
        open={rotateConfirmOpen}
        onOpenChange={setRotateConfirmOpen}
        destructive
        title={t('system.secrets.rotateConfirmTitle')}
        desc={t('system.secrets.rotateConfirmDesc', {
          keyId: encryption?.activeKeyId || 'active',
        })}
        confirmText={t('system.secrets.rotateBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={rotateMut.isPending}
        handleConfirm={() => rotateMut.mutate()}
      />
    </div>
  )
}
