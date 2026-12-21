import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  Database,
  Loader2,
  Lock,
  RefreshCw,
  ShieldAlert,
  Sparkles,
  XCircle,
  Zap,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import type {
  BindingApplyResult,
  DomainBinding,
  RoleBindings,
} from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { cleanDomainBindings } from './store-utils'

interface SwitchPreviewDialogProps {
  open: boolean
  roles: RoleBindings
  bindings: Record<string, DomainBinding>
  onOpenChange: (open: boolean) => void
  onApplied: (result: BindingApplyResult) => void
}

export function SwitchPreviewDialog({
  open,
  roles,
  bindings,
  onOpenChange,
  onApplied,
}: SwitchPreviewDialogProps) {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const [applying, setApplying] = useState(false)

  const cleanedBindings = useMemo(() => cleanDomainBindings(bindings), [bindings])
  const hasBearer = Boolean(bearerToken.trim())

  const previewQ = useQuery({
    queryKey: ['admin-storage-bindings-preview', roles, cleanedBindings, hasBearer],
    queryFn: () => {
      const tok = useAuthStore.getState().bearerToken.trim()
      return adminAPI.previewAdminStorageBindings(tok, {
        roles,
        bindings: cleanedBindings,
      })
    },
    enabled: open && hasBearer,
    gcTime: 0,
    staleTime: 0,
    retry: false,
  })

  const preview = previewQ.data ?? null
  const loading = previewQ.isPending || previewQ.isFetching
  const errorMsg = !hasBearer
    ? t('elevated.unlockRequired')
    : previewQ.isError
      ? parseAdminError(previewQ.error).message
      : null

  const handleConfirmApply = async () => {
    const tok = useAuthStore.getState().bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setApplying(true)
    try {
      const res = await adminAPI.applyAdminStorageBindings(tok, {
        roles,
        bindings: cleanedBindings,
      })
      if (res.requiresRestart) {
        toast.success(t('storage.preview.appliedRestartToast'))
      } else {
        toast.success(
          t('storage.preview.appliedHotSwapToast', {
            count: res.switchedOwners?.length ?? 0,
          }),
        )
      }
      onApplied(res)
      onOpenChange(false)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setApplying(false)
    }
  }

  const impacts = preview?.impacts ?? []
  const blockedReasons = preview?.blockedReasons ?? []

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className='max-h-[88vh] overflow-y-auto sm:max-w-2xl'
        data-testid='switch-preview-dialog'
      >
        <DialogHeader>
          <DialogTitle>{t('storage.preview.title')}</DialogTitle>
          <DialogDescription>{t('storage.preview.desc')}</DialogDescription>
        </DialogHeader>

        <div className='space-y-4'>
          {loading && (
            <div className='flex items-center justify-center gap-2 py-10 text-sm text-muted-foreground'>
              <Loader2 className='size-4 animate-spin' />
              <span>{t('storage.preview.loading')}</span>
            </div>
          )}

          {!loading && errorMsg && (
            <div className='space-y-3 rounded-lg border border-destructive/30 bg-destructive/10 p-4 text-xs text-destructive'>
              <div className='flex items-start gap-2'>
                <XCircle className='mt-0.5 size-4 shrink-0' />
                <p>{errorMsg}</p>
              </div>
              {hasBearer && (
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  onClick={() => void previewQ.refetch()}
                >
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('common.refresh')}
                </Button>
              )}
            </div>
          )}

          {!loading && preview && (
            <>
              {/* Blocked reasons */}
              {(!preview.allowed || blockedReasons.length > 0) && (
                <div
                  className='space-y-2 rounded-lg border border-destructive/40 bg-destructive/10 p-3.5 text-xs text-destructive'
                  data-testid='preview-blocked-banner'
                >
                  <div className='flex items-center gap-2 font-semibold'>
                    <ShieldAlert className='size-4 shrink-0' />
                    <span>{t('storage.preview.blockedHeading')}</span>
                  </div>
                  <ul className='list-disc space-y-1 pl-5'>
                    {blockedReasons.map((reason, idx) => (
                      <li key={idx} className='font-mono text-[11px]'>
                        {reason}
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              {/* Execution mode banner */}
              {preview.allowed && (
                <div
                  className={cn(
                    'flex items-start gap-2.5 rounded-lg border px-3.5 py-3 text-xs',
                    preview.requiresRestart
                      ? 'border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-200'
                      : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200',
                  )}
                  data-testid='preview-mode-banner'
                >
                  {preview.requiresRestart ? (
                    <AlertTriangle className='mt-0.5 size-4 shrink-0' />
                  ) : (
                    <Zap className='mt-0.5 size-4 shrink-0' />
                  )}
                  <div className='space-y-0.5'>
                    <p className='font-semibold'>
                      {preview.requiresRestart
                        ? t('storage.preview.modeRestartTitle')
                        : t('storage.preview.modeHotSwapTitle')}
                    </p>
                    <p className='opacity-90'>
                      {preview.requiresRestart
                        ? t('storage.preview.modeRestartDesc')
                        : t('storage.preview.modeHotSwapDesc')}
                    </p>
                  </div>
                </div>
              )}

              {/* Impact rows */}
              {impacts.length === 0 ? (
                <div className='rounded-lg border border-dashed px-4 py-6 text-center text-xs text-muted-foreground'>
                  {t('storage.preview.noDomainImpacts')}
                </div>
              ) : (
                <div className='space-y-3'>
                  <div className='text-xs font-semibold text-muted-foreground'>
                    {t('storage.preview.impactsCount', { count: impacts.length })}
                  </div>
                  {impacts.map((imp) => {
                    const acidDowngrade =
                      imp.consistencyBefore === 'native_acid' &&
                      imp.consistencyAfter === 'split_saga'
                    const acidUpgrade =
                      imp.consistencyBefore === 'split_saga' &&
                      imp.consistencyAfter === 'native_acid'

                    return (
                      <div
                        key={`${imp.ownerId}:${imp.kind}`}
                        className={cn(
                          'space-y-2.5 rounded-lg border p-3.5 text-xs',
                          imp.locked || !imp.targetProbe.ok
                            ? 'border-destructive/40 bg-destructive/5'
                            : 'bg-card',
                        )}
                        data-testid={`preview-impact-${imp.ownerId}-${imp.kind}`}
                      >
                        <div className='flex flex-wrap items-center justify-between gap-2'>
                          <div className='flex flex-wrap items-center gap-2'>
                            <span className='font-mono font-semibold'>{imp.ownerId}</span>
                            <Badge variant='outline' className='text-[10px]'>
                              {t(`storage.kinds.${imp.kind}`)}
                            </Badge>
                          </div>

                          <div className='flex flex-wrap items-center gap-1.5'>
                            {imp.locked && (
                              <Badge variant='destructive' className='gap-1 text-[10px]'>
                                <Lock className='size-3' />
                                {imp.lockReason || t('storage.lockedBadge')}
                              </Badge>
                            )}
                            <Badge
                              variant='outline'
                              className={cn(
                                'text-[10px]',
                                imp.requiresRestart
                                  ? 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300'
                                  : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
                              )}
                            >
                              {imp.requiresRestart
                                ? t('storage.preview.requiresRestartBadge')
                                : t('storage.preview.hotSwapBadge')}
                            </Badge>
                          </div>
                        </div>

                        {/* From -> To */}
                        <div className='flex flex-wrap items-center gap-2 font-mono text-[11px]'>
                          <Badge variant='secondary'>{imp.fromStoreId || '—'}</Badge>
                          <ArrowRight className='size-3.5 text-muted-foreground' />
                          <Badge variant='default'>{imp.toStoreId}</Badge>
                        </div>

                        {/* Target probe */}
                        <div
                          className={cn(
                            'flex items-center gap-2 rounded-md border px-2.5 py-1.5 text-[11px]',
                            imp.targetProbe.ok
                              ? 'border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-300'
                              : 'border-destructive/30 bg-destructive/10 text-destructive',
                          )}
                        >
                          {imp.targetProbe.ok ? (
                            <CheckCircle2 className='size-3.5 shrink-0' />
                          ) : (
                            <XCircle className='size-3.5 shrink-0' />
                          )}
                          <span className='font-medium'>
                            {imp.targetProbe.ok
                              ? t('storage.preview.probeOk')
                              : t('storage.preview.probeFail')}
                          </span>
                          <span
                            className='min-w-0 break-words opacity-90'
                            title={imp.targetProbe.message}
                          >
                            {imp.targetProbe.message}
                          </span>
                          <span className='ms-auto shrink-0 font-mono text-[10px] opacity-80'>
                            {imp.targetProbe.latencyMs}ms
                            {imp.targetProbe.engineVersion
                              ? ` · ${imp.targetProbe.engineVersion}`
                              : ''}
                          </span>
                        </div>

                        {/* Target collections stat */}
                        {imp.targetCollections && imp.targetCollections.length > 0 && (
                          <div
                            className={cn(
                              'space-y-1.5 rounded-md border px-2.5 py-2 text-[11px]',
                              imp.targetHasData
                                ? 'border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-200'
                                : 'border-border bg-muted/40 text-muted-foreground',
                            )}
                            data-testid={`preview-collections-${imp.ownerId}`}
                          >
                            <div className='flex items-center gap-1.5 font-medium'>
                              {imp.targetHasData ? (
                                <AlertTriangle className='size-3.5 shrink-0' />
                              ) : (
                                <Database className='size-3.5 shrink-0' />
                              )}
                              <span>
                                {imp.targetHasData
                                  ? t('storage.preview.targetPopulatedWarning')
                                  : t('storage.preview.targetEmptyInfo')}
                              </span>
                            </div>
                            <div className='flex flex-wrap gap-1.5'>
                              {imp.targetCollections.map((col) => (
                                <Badge
                                  key={col.name}
                                  variant={col.estimatedCount > 0 ? 'secondary' : 'outline'}
                                  className='font-mono text-[10px]'
                                >
                                  {col.name}: {col.estimatedCount}
                                </Badge>
                              ))}
                            </div>
                          </div>
                        )}

                        {/* Consistency transition */}
                        {acidDowngrade && (
                          <div
                            className='flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-2.5 py-2 text-[11px] text-amber-800 dark:text-amber-200'
                            data-testid={`preview-saga-warning-${imp.ownerId}`}
                          >
                            <AlertTriangle className='mt-0.5 size-3.5 shrink-0' />
                            <div className='space-y-0.5'>
                              <p className='font-semibold'>
                                {t('storage.preview.acidToSagaWarning')}
                              </p>
                              {imp.splitPartners && imp.splitPartners.length > 0 && (
                                <p className='font-mono text-[10px] opacity-90'>
                                  {t('storage.consistency.splitPartnersList', {
                                    partners: imp.splitPartners.join(', '),
                                  })}
                                </p>
                              )}
                            </div>
                          </div>
                        )}

                        {acidUpgrade && (
                          <div className='flex items-center gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1.5 text-[11px] text-emerald-700 dark:text-emerald-300'>
                            <Sparkles className='size-3.5 shrink-0' />
                            <span>{t('storage.preview.sagaToAcidNotice')}</span>
                          </div>
                        )}
                      </div>
                    )
                  })}
                </div>
              )}
            </>
          )}
        </div>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={applying}
          >
            {t('common.cancel')}
          </Button>
          <Button
            type='button'
            disabled={loading || applying || !preview || !preview.allowed}
            onClick={() => void handleConfirmApply()}
            data-testid='confirm-apply-bindings-btn'
          >
            {applying && <Loader2 className='mr-1.5 size-4 animate-spin' />}
            {preview?.requiresRestart
              ? t('storage.preview.confirmRestartBtn')
              : t('storage.preview.confirmApplyBtn')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
