import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  ArrowDownToLine,
  CheckCircle2,
  History,
  Info,
  Loader2,
  RefreshCw,
  RotateCcw,
  Save,
  ShieldCheck,
  UploadCloud,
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
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'

interface UpdateSourceFormProps {
  initial?: adminAPI.SystemUpdateSource
  bearerToken: string
  onSaved: () => void
}

function UpdateSourceForm({ initial, bearerToken, onSaved }: UpdateSourceFormProps) {
  const { t } = useTranslation()
  const [sourceMode, setSourceMode] = useState<'default' | 'custom' | 'disabled'>(() =>
    initial?.mode === 'custom' || initial?.mode === 'disabled' ? initial.mode : 'default',
  )
  const [customFeedUrl, setCustomFeedUrl] = useState(() => initial?.customFeedUrl || '')
  const [channel, setChannel] = useState(() => initial?.channel || 'stable')
  const [authMode, setAuthMode] = useState<'none' | 'bearer' | 'secret_ref'>(() =>
    initial?.authMode === 'bearer' || initial?.authMode === 'secret_ref'
      ? initial.authMode
      : 'none',
  )
  const [sourceBearerToken, setSourceBearerToken] = useState('')
  const [secretResource, setSecretResource] = useState(() => initial?.secretResource || '')
  const [savingSource, setSavingSource] = useState(false)
  const [verifyingSource, setVerifyingSource] = useState(false)
  const [verifyResult, setVerifyResult] = useState<adminAPI.VerifySystemUpdateSourceResult | null>(
    null,
  )

  const buildSourcePayload = (): adminAPI.SaveSystemUpdateSourceInput => ({
    mode: sourceMode,
    customFeedUrl: sourceMode === 'custom' ? customFeedUrl.trim() : undefined,
    channel: channel.trim() || 'stable',
    authMode,
    bearerToken:
      authMode === 'bearer' && sourceBearerToken.trim() ? sourceBearerToken.trim() : undefined,
    secretResource: authMode === 'secret_ref' ? secretResource.trim() : undefined,
  })

  const requireElevatedToken = (): string | null => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return null
    }
    return tok
  }

  const handleVerifySource = async () => {
    const tok = requireElevatedToken()
    if (!tok) return
    setVerifyingSource(true)
    setVerifyResult(null)
    try {
      const res = await adminAPI.verifySystemUpdateSource(tok, buildSourcePayload())
      setVerifyResult(res)
      toast.success(t('system.update.verifySuccess', { version: res.latestVersion }))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setVerifyingSource(false)
    }
  }

  const handleSaveSource = async (e: React.FormEvent) => {
    e.preventDefault()
    const tok = requireElevatedToken()
    if (!tok) return
    setSavingSource(true)
    try {
      await adminAPI.saveSystemUpdateSource(tok, buildSourcePayload())
      setSourceBearerToken('')
      toast.success(t('common.success'))
      onSaved()
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSavingSource(false)
    }
  }

  return (
    <form onSubmit={(e) => void handleSaveSource(e)} className='space-y-4'>
      <div className='grid gap-3 sm:grid-cols-3'>
        <div className='space-y-1.5'>
          <Label>{t('system.update.sourceModeLabel')}</Label>
          <select
            value={sourceMode}
            onChange={(e) =>
              setSourceMode(e.target.value as 'default' | 'custom' | 'disabled')
            }
            className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
            data-testid='update-source-mode'
          >
            <option value='default'>{t('system.update.sourceModes.default')}</option>
            <option value='custom'>{t('system.update.sourceModes.custom')}</option>
            <option value='disabled'>{t('system.update.sourceModes.disabled')}</option>
          </select>
        </div>
        <div className='space-y-1.5'>
          <Label>{t('system.update.channelLabel')}</Label>
          <Input
            value={channel}
            onChange={(e) => setChannel(e.target.value)}
            placeholder='stable'
            className='font-mono text-sm'
            required
          />
        </div>
        <div className='space-y-1.5'>
          <Label>{t('system.update.authModeLabel')}</Label>
          <select
            value={authMode}
            onChange={(e) =>
              setAuthMode(e.target.value as 'none' | 'bearer' | 'secret_ref')
            }
            className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
          >
            <option value='none'>{t('system.update.authModes.none')}</option>
            <option value='bearer'>{t('system.update.authModes.bearer')}</option>
            <option value='secret_ref'>{t('system.update.authModes.secret_ref')}</option>
          </select>
        </div>
      </div>

      {sourceMode === 'custom' && (
        <div className='space-y-1.5'>
          <Label>{t('system.update.customUrlLabel')}</Label>
          <Input
            value={customFeedUrl}
            onChange={(e) => setCustomFeedUrl(e.target.value)}
            placeholder='https://updates.example.com/kanri/feed.json'
            className='font-mono text-sm'
            required
          />
        </div>
      )}

      {authMode === 'bearer' && (
        <div className='space-y-1.5'>
          <Label>{t('system.update.bearerTokenLabel')}</Label>
          <Input
            type='password'
            value={sourceBearerToken}
            onChange={(e) => setSourceBearerToken(e.target.value)}
            placeholder={
              initial?.hasCredentials
                ? t('system.update.credentialsPreservedHint')
                : t('system.update.bearerTokenPlaceholder')
            }
            className='font-mono text-sm'
          />
        </div>
      )}

      {authMode === 'secret_ref' && (
        <div className='space-y-1.5'>
          <Label>{t('system.update.secretResourceLabel')}</Label>
          <Input
            value={secretResource}
            onChange={(e) => setSecretResource(e.target.value)}
            placeholder='update_feed_token'
            className='font-mono text-sm'
            required
          />
        </div>
      )}

      {initial?.effectiveUrl && (
        <p className='text-xs text-muted-foreground'>
          {t('system.update.effectiveUrl')}:{' '}
          <code className='rounded bg-muted px-1.5 py-0.5 font-mono'>{initial.effectiveUrl}</code>
        </p>
      )}

      <div className='flex flex-wrap gap-2'>
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={verifyingSource}
          onClick={() => void handleVerifySource()}
        >
          {verifyingSource ? (
            <Loader2 className='mr-1.5 size-3.5 animate-spin' />
          ) : (
            <ShieldCheck className='mr-1.5 size-3.5' />
          )}
          {t('system.update.verifyBtn')}
        </Button>
        <Button type='submit' size='sm' disabled={savingSource}>
          {savingSource ? (
            <Loader2 className='mr-1.5 size-3.5 animate-spin' />
          ) : (
            <Save className='mr-1.5 size-3.5' />
          )}
          {t('system.update.saveSourceBtn')}
        </Button>
      </div>

      {verifyResult && (
        <div className='flex flex-wrap items-center gap-3 rounded-lg border border-emerald-500/30 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-800 dark:text-emerald-200'>
          <CheckCircle2 className='size-4 shrink-0' />
          <span>
            {t('system.update.verifySummary', {
              version: verifyResult.latestVersion,
              count: verifyResult.releaseCount,
              platform: verifyResult.targetPlatform,
              keyId: verifyResult.matchedKeyId,
            })}
          </span>
          <Badge variant={verifyResult.targetPresent ? 'secondary' : 'destructive'}>
            {verifyResult.targetPresent
              ? t('system.update.platformReady')
              : t('system.update.platformMissing')}
          </Badge>
        </div>
      )}
    </form>
  )
}

export function SystemUpdatePanel() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const statusQ = useQuery({
    queryKey: ['system-update-status'],
    queryFn: () => adminAPI.getSystemUpdateStatus(),
  })
  const sourceQ = useQuery({
    queryKey: ['system-update-source'],
    queryFn: () => adminAPI.getSystemUpdateSource(),
  })
  const opsQ = useQuery({
    queryKey: ['system-update-operations'],
    queryFn: () => adminAPI.listSystemUpdateOperations(1, 20),
  })

  // Check / Stage / Apply state
  const [checking, setChecking] = useState(false)
  const [checkResult, setCheckResult] = useState<adminAPI.SystemUpdateCheckResult | null>(null)
  const [stagingVersion, setStagingVersion] = useState<string | null>(null)
  const [confirmApply, setConfirmApply] = useState<{
    action: 'upgrade' | 'rollback'
    version: string
    migrationNotice?: string
  } | null>(null)
  const [applying, setApplying] = useState(false)

  const requireElevatedToken = (): string | null => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return null
    }
    return tok
  }

  const handleCheckUpdates = async () => {
    setChecking(true)
    try {
      const res = await adminAPI.checkSystemUpdates()
      setCheckResult(res)
      toast.success(t('system.update.checkDone', { count: res.releases.length }))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setChecking(false)
    }
  }

  const handleStage = async (version: string) => {
    const tok = requireElevatedToken()
    if (!tok) return
    setStagingVersion(version)
    try {
      await adminAPI.stageSystemUpdate(tok, version)
      toast.success(t('system.update.stageDone', { version }))
      void qc.invalidateQueries({ queryKey: ['system-update-status'] })
      if (checkResult) {
        const refreshed = await adminAPI.checkSystemUpdates().catch(() => null)
        if (refreshed) setCheckResult(refreshed)
      }
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setStagingVersion(null)
    }
  }

  const handleApply = async () => {
    if (!confirmApply) return
    const tok = requireElevatedToken()
    if (!tok) return
    setApplying(true)
    try {
      await adminAPI.applySystemUpdate(tok, confirmApply.action, confirmApply.version)
      toast.success(t('system.update.applyQueued', { version: confirmApply.version }))
      setConfirmApply(null)
      void qc.invalidateQueries({ queryKey: ['system-update-status'] })
      void qc.invalidateQueries({ queryKey: ['system-update-operations'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setApplying(false)
    }
  }

  const st = statusQ.data
  const mode = st?.mode || 'advisory'
  const isManaged = mode === 'managed'

  const modeLabel = (m: string) => t(`system.update.modes.${m}`, { defaultValue: m })
  const phaseLabel = (p: string) => t(`system.update.phases.${p}`, { defaultValue: p })
  const actionLabel = (a: string) => t(`system.update.actions.${a}`, { defaultValue: a })
  const opStatusLabel = (s: string) => t(`system.update.opStatuses.${s}`, { defaultValue: s })

  return (
    <div className='space-y-4'>
      <ElevatedBearerBar description={t('system.update.elevatedDesc')} />

      {/* Runtime status & mode guidance */}
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
          <div>
            <CardTitle className='text-base'>{t('system.update.statusTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('system.update.statusDesc')}</CardDescription>
          </div>
          <Button
            size='sm'
            variant='outline'
            onClick={() => {
              void qc.invalidateQueries({ queryKey: ['system-update-status'] })
              void qc.invalidateQueries({ queryKey: ['system-update-source'] })
              void qc.invalidateQueries({ queryKey: ['system-update-operations'] })
            }}
          >
            <RefreshCw className='mr-1.5 size-3.5' />
            {t('common.refresh')}
          </Button>
        </CardHeader>
        <CardContent className='space-y-3 text-sm'>
          {st ? (
            <>
              <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                <div className='rounded-lg border p-3'>
                  <Label className='text-xs text-muted-foreground'>
                    {t('system.update.modeLabel')}
                  </Label>
                  <p className='mt-1 font-medium'>
                    {modeLabel(st.mode)}{' '}
                    <span className='font-mono text-xs text-muted-foreground'>({st.mode})</span>
                  </p>
                </div>
                <div className='rounded-lg border p-3'>
                  <Label className='text-xs text-muted-foreground'>
                    {t('system.update.activeVersionLabel')}
                  </Label>
                  <p className='mt-1 font-mono font-medium'>{st.activeVersion}</p>
                </div>
                <div className='rounded-lg border p-3'>
                  <Label className='text-xs text-muted-foreground'>
                    {t('system.update.phaseLabel')}
                  </Label>
                  <p className='mt-1 font-medium'>
                    {phaseLabel(st.phase)}{' '}
                    <span className='font-mono text-xs text-muted-foreground'>({st.phase})</span>
                  </p>
                </div>
                <div className='rounded-lg border p-3'>
                  <Label className='text-xs text-muted-foreground'>
                    {t('system.update.runtimeLabel')}
                  </Label>
                  <p className='mt-1 font-mono text-xs'>
                    {st.stamp
                      ? `${st.stamp.os}/${st.stamp.arch} (${st.stamp.goVersion})`
                      : '—'}
                  </p>
                </div>
              </div>

              {mode === 'advisory' && (
                <div className='flex items-start gap-2.5 rounded-lg border border-sky-500/30 bg-sky-500/5 px-3.5 py-2.5 text-xs text-sky-900 dark:text-sky-200'>
                  <Info className='mt-0.5 size-4 shrink-0 text-sky-600 dark:text-sky-400' />
                  <p>{t('system.update.advisoryGuide')}</p>
                </div>
              )}

              {mode === 'disabled' && (
                <div className='flex items-start gap-2.5 rounded-lg border border-muted px-3.5 py-2.5 text-xs text-muted-foreground'>
                  <Info className='mt-0.5 size-4 shrink-0' />
                  <p>{t('system.update.disabledGuide')}</p>
                </div>
              )}

              {st.lastFailureReason && (
                <div className='flex items-start gap-2.5 rounded-lg border border-destructive/30 bg-destructive/5 px-3.5 py-2.5 text-xs text-destructive'>
                  <AlertTriangle className='mt-0.5 size-4 shrink-0' />
                  <p>
                    {t('system.update.lastFailure')}: {st.lastFailureReason}
                  </p>
                </div>
              )}

              {st.cachedVersions && st.cachedVersions.length > 0 && (
                <div className='flex flex-wrap items-center gap-1.5 text-xs'>
                  <span className='text-muted-foreground'>
                    {t('system.update.cachedVersions')}:
                  </span>
                  {st.cachedVersions.map((v) => (
                    <Badge key={v} variant='secondary' className='font-mono'>
                      {v}
                    </Badge>
                  ))}
                </div>
              )}
            </>
          ) : (
            <p className='text-xs text-muted-foreground'>{t('common.empty')}</p>
          )}
        </CardContent>
      </Card>

      {/* Custom update source configuration */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='text-base'>{t('system.update.sourceTitle')}</CardTitle>
          <CardDescription className='text-xs'>{t('system.update.sourceDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          <UpdateSourceForm
            key={sourceQ.dataUpdatedAt}
            initial={sourceQ.data}
            bearerToken={bearerToken}
            onSaved={() => void qc.invalidateQueries({ queryKey: ['system-update-source'] })}
          />
        </CardContent>
      </Card>

      {/* Release check, stage, upgrade & rollback */}
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
          <div>
            <CardTitle className='text-base'>{t('system.update.releasesTitle')}</CardTitle>
            <CardDescription className='text-xs'>
              {t('system.update.releasesDesc')}
            </CardDescription>
          </div>
          <Button
            size='sm'
            disabled={checking}
            onClick={() => void handleCheckUpdates()}
            data-testid='update-check-btn'
          >
            {checking ? (
              <Loader2 className='mr-1.5 size-3.5 animate-spin' />
            ) : (
              <RefreshCw className='mr-1.5 size-3.5' />
            )}
            {t('system.update.checkBtn')}
          </Button>
        </CardHeader>
        <CardContent className='space-y-3'>
          {!checkResult ? (
            <p className='py-4 text-center text-xs text-muted-foreground'>
              {t('system.update.checkPrompt')}
            </p>
          ) : checkResult.releases.length === 0 ? (
            <p className='py-4 text-center text-xs text-muted-foreground'>{t('common.empty')}</p>
          ) : (
            <div className='space-y-2.5'>
              {checkResult.releases.map((rel) => {
                const canApplyAction =
                  rel.action === 'upgrade' || rel.action === 'rollback'
                return (
                  <div
                    key={rel.version}
                    className='flex flex-wrap items-start justify-between gap-3 rounded-lg border p-3.5 text-sm'
                  >
                    <div className='min-w-0 space-y-1'>
                      <div className='flex flex-wrap items-center gap-2'>
                        <span className='font-mono font-semibold'>{rel.version}</span>
                        <Badge
                          variant={rel.action === 'current' ? 'default' : 'secondary'}
                        >
                          {actionLabel(rel.action)}
                        </Badge>
                        {rel.locallyCached && (
                          <Badge variant='outline'>{t('system.update.cachedBadge')}</Badge>
                        )}
                        {!rel.allowed && rel.blockReason && (
                          <Badge variant='destructive'>{rel.blockReason}</Badge>
                        )}
                      </div>
                      <p className='text-xs text-muted-foreground'>
                        {new Date(rel.publishedAt).toLocaleString()}
                      </p>
                      {rel.releaseNote && (
                        <p className='text-xs text-foreground/90'>{rel.releaseNote}</p>
                      )}
                      {rel.migrationNotice && (
                        <p className='text-xs text-amber-700 dark:text-amber-300'>
                          {t('system.update.migrationNotice')}: {rel.migrationNotice}
                        </p>
                      )}
                    </div>

                    {canApplyAction && (
                      <div className='flex shrink-0 flex-wrap items-center gap-2'>
                        {!rel.locallyCached && rel.targetAvailable && (
                          <Button
                            size='sm'
                            variant='outline'
                            disabled={stagingVersion === rel.version}
                            onClick={() => void handleStage(rel.version)}
                          >
                            {stagingVersion === rel.version ? (
                              <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                            ) : (
                              <ArrowDownToLine className='mr-1.5 size-3.5' />
                            )}
                            {t('system.update.stageBtn')}
                          </Button>
                        )}
                        <Button
                          size='sm'
                          variant={rel.action === 'rollback' ? 'destructive' : 'default'}
                          disabled={!isManaged || !rel.allowed}
                          title={!isManaged ? t('system.update.advisoryApplyDisabled') : undefined}
                          onClick={() =>
                            setConfirmApply({
                              action: rel.action === 'rollback' ? 'rollback' : 'upgrade',
                              version: rel.version,
                              migrationNotice: rel.migrationNotice,
                            })
                          }
                        >
                          {rel.action === 'rollback' ? (
                            <RotateCcw className='mr-1.5 size-3.5' />
                          ) : (
                            <UploadCloud className='mr-1.5 size-3.5' />
                          )}
                          {rel.action === 'rollback'
                            ? t('system.update.applyRollbackBtn')
                            : t('system.update.applyUpgradeBtn')}
                        </Button>
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Operations history */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <History className='size-4 text-primary' />
            <span>{t('system.update.operationsTitle')}</span>
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className='rounded-lg border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('system.update.opTimeCol')}</TableHead>
                  <TableHead>{t('system.update.opActionCol')}</TableHead>
                  <TableHead>{t('system.update.opVersionsCol')}</TableHead>
                  <TableHead>{t('system.update.opStatusCol')}</TableHead>
                  <TableHead>{t('system.update.opDetailCol')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(opsQ.data?.items ?? []).length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-8 text-center text-xs text-muted-foreground'>
                      {t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  (opsQ.data?.items ?? []).map((op) => (
                    <TableRow key={op.operationId}>
                      <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                        {new Date(op.createdAt).toLocaleString()}
                      </TableCell>
                      <TableCell className='text-xs font-medium'>
                        {actionLabel(op.action)}
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        {op.fromVersion} → {op.targetVersion}
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant={
                            op.status === 'failed' || op.status === 'rolled_back'
                              ? 'destructive'
                              : 'secondary'
                          }
                        >
                          {opStatusLabel(op.status)}
                        </Badge>
                      </TableCell>
                      <TableCell
                        className='max-w-[320px] break-words text-xs text-muted-foreground'
                        title={op.failureReason || undefined}
                      >
                        {op.failureReason || '—'}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <Dialog open={Boolean(confirmApply)} onOpenChange={(v) => !v && setConfirmApply(null)}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>
              {confirmApply?.action === 'rollback'
                ? t('system.update.confirmRollbackTitle')
                : t('system.update.confirmUpgradeTitle')}
            </DialogTitle>
            <DialogDescription>
              {t('system.update.confirmApplyDesc', {
                version: confirmApply?.version ?? '',
              })}
            </DialogDescription>
          </DialogHeader>
          {confirmApply?.migrationNotice && (
            <div className='rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-xs text-amber-800 dark:text-amber-200'>
              {confirmApply.migrationNotice}
            </div>
          )}
          <DialogFooter>
            <Button type='button' variant='outline' onClick={() => setConfirmApply(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              type='button'
              variant={confirmApply?.action === 'rollback' ? 'destructive' : 'default'}
              disabled={applying}
              onClick={() => void handleApply()}
            >
              {applying ? t('common.loading') : t('common.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
