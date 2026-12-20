import { useCallback, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { CheckCircle2, Circle, Loader2, RefreshCw, ShieldAlert, Trash2, UserMinus, XCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchActiveAdminUserOptions } from '@/lib/entity-pickers'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { Button } from '@/components/ui/button'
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
import { Switch } from '@/components/ui/switch'
import { useAuthStore } from '@/stores/auth-store'
import { DeleteImpactCard } from './delete-impact-card'

interface OffboardDialogProps {
  user: adminAPI.UserProfile | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onCompleted: () => void
}

type StepKey = 'ban' | 'transfer' | 'teams' | 'sync' | 'pats' | 'acl' | 'softDelete'
type StepStatus = 'idle' | 'running' | 'done' | 'error' | 'skipped'

interface StepState {
  key: StepKey
  status: StepStatus
  detail?: string
}

function buildSteps(includeTransfer: boolean, includeSoftDelete: boolean): StepState[] {
  const list: StepState[] = [{ key: 'ban', status: 'idle' }]
  if (includeTransfer) list.push({ key: 'transfer', status: 'idle' })
  list.push(
    { key: 'teams', status: 'idle' },
    { key: 'sync', status: 'idle' },
    { key: 'pats', status: 'idle' },
    { key: 'acl', status: 'idle' },
  )
  if (includeSoftDelete) list.push({ key: 'softDelete', status: 'idle' })
  return list
}

export function OffboardDialog({
  user,
  open,
  onOpenChange,
  onCompleted,
}: OffboardDialogProps) {
  const { t } = useTranslation()
  const canDeleteUsers = useAuthStore((s) => s.hasPermission('admin.users.delete'))
  const canWriteSpaces = useAuthStore((s) => s.hasPermission('admin.spaces.write'))
  const defaultReason = t('users.offboardWizard.defaultReason')

  const [reason, setReason] = useState(defaultReason)
  const [remoteWipe, setRemoteWipe] = useState(false)
  const [transferTargetId, setTransferTargetId] = useState('')
  const [transferTargetLabel, setTransferTargetLabel] = useState('')
  const [transferScope, setTransferScope] = useState<'independent_only' | 'all'>('independent_only')
  const [unmanagedSpaceIds, setUnmanagedSpaceIds] = useState<string[]>([])
  const [alsoSoftDelete, setAlsoSoftDelete] = useState(false)
  const [running, setRunning] = useState(false)
  const [finished, setFinished] = useState(false)
  const [steps, setSteps] = useState<StepState[]>(() => buildSteps(false, false))

  const visibleSteps =
    running || finished ? steps : buildSteps(Boolean(transferTargetId), alsoSoftDelete)

  const handleOpenChange = (nextOpen: boolean) => {
    if (running) return
    if (!nextOpen) {
      setReason(t('users.offboardWizard.defaultReason'))
      setRemoteWipe(false)
      setTransferTargetId('')
      setTransferTargetLabel('')
      setTransferScope('independent_only')
      setUnmanagedSpaceIds([])
      setAlsoSoftDelete(false)
      setFinished(false)
      setSteps(buildSteps(false, false))
    }
    onOpenChange(nextOpen)
  }

  const impactQ = useQuery({
    queryKey: ['admin-user-delete-impact', user?.uid],
    queryFn: () => adminAPI.getUserDeleteImpact(user!.uid),
    enabled: open && Boolean(user),
    retry: false,
  })

  const fetchTargetUsers = useCallback(
    async (params: { q: string; page: number; pageSize: number }) => {
      const res = await fetchActiveAdminUserOptions(params)
      if (!user) return res
      return {
        ...res,
        items: res.items.filter((item) => item.value !== user.accountId),
      }
    },
    [user],
  )

  const updateStep = (key: StepKey, status: StepStatus, detail?: string) => {
    setSteps((prev) => prev.map((s) => (s.key === key ? { ...s, status, detail } : s)))
  }

  const executeSteps = async (onlyFailed: boolean) => {
    if (!user) return
    setRunning(true)
    setFinished(false)
    const activeSteps = onlyFailed
      ? steps
      : buildSteps(Boolean(transferTargetId), alsoSoftDelete)
    if (!onlyFailed) {
      setSteps(activeSteps)
    }

    const shouldRun = (key: StepKey) => {
      const found = activeSteps.find((s) => s.key === key)
      if (!found) return false
      return !onlyFailed || found.status === 'error'
    }

    let revokedClients = 0
    let revokedRules = 0
    let hasError = false
    const effectiveReason = reason.trim() || defaultReason

    if (shouldRun('ban')) {
      updateStep('ban', 'running')
      try {
        await adminAPI.setUserRestriction(user.uid, {
          state: 'banned',
          reason: effectiveReason,
        })
        await adminAPI.adminLogoutAllUserSessions(user.uid)
        updateStep('ban', 'done', t('users.offboardWizard.banDone'))
      } catch (err) {
        hasError = true
        updateStep('ban', 'error', parseAdminError(err).message)
      }
    }

    if (shouldRun('transfer') && transferTargetId) {
      updateStep('transfer', 'running')
      try {
        const res = await adminAPI.transferUserSpaceAssets(user.accountId, {
          targetAccountId: transferTargetId,
          keepPreviousAs: 'none',
          includeNodes: true,
          scope: transferScope,
        })
        updateStep(
          'transfer',
          'done',
          t('users.offboardWizard.transferDone', {
            spaces: res.transferredSpaces,
            nodes: res.transferredNodes,
          }),
        )
      } catch (err) {
        hasError = true
        updateStep('transfer', 'error', parseAdminError(err).message)
      }
    }

    if (shouldRun('teams')) {
      updateStep('teams', 'running')
      try {
        const res = await adminAPI.adminRemoveAllUserTeams(user.accountId)
        updateStep('teams', 'done', t('users.offboardWizard.teamsDone', { count: res.removedCount }))
      } catch (err) {
        hasError = true
        updateStep('teams', 'error', parseAdminError(err).message)
      }
    }

    if (shouldRun('sync')) {
      updateStep('sync', 'running')
      try {
        const allClients: adminAPI.SyncClient[] = []
        let clientPage = 1
        for (;;) {
          const res = await adminAPI.adminListSyncClients({
            accountId: user.accountId,
            page: clientPage,
            pageSize: 50,
          })
          allClients.push(...res.items)
          const hasMore = Boolean(
            res.page?.hasMore ??
              (res.page ? res.page.page * res.page.pageSize < res.page.total : false),
          )
          if (!hasMore || res.items.length === 0) break
          clientPage += 1
        }
        let wiped = 0
        for (const c of allClients) {
          if (!c.revokedAt) {
            await adminAPI.adminRevokeSyncClient(c.clientId)
            revokedClients++
          }
          if (remoteWipe && !c.remoteWipePending) {
            await adminAPI.adminRemoteWipeSyncClient(c.clientId)
            wiped++
          }
        }
        updateStep(
          'sync',
          'done',
          remoteWipe
            ? t('users.offboardWizard.syncWipeDone', { revoked: revokedClients, wiped })
            : t('users.offboardWizard.syncDone', { count: revokedClients }),
        )
      } catch (err) {
        hasError = true
        updateStep('sync', 'error', parseAdminError(err).message)
      }
    }

    if (shouldRun('pats')) {
      updateStep('pats', 'running')
      try {
        const res = await adminAPI.adminRevokeAllUserTokens(user.accountId)
        updateStep('pats', 'done', t('users.offboardWizard.patsDone', { count: res.revokedCount }))
      } catch (err) {
        hasError = true
        updateStep('pats', 'error', parseAdminError(err).message)
      }
    }

    if (shouldRun('acl')) {
      updateStep('acl', 'running')
      try {
        const res = await adminAPI.revokeAllUserDirectACL(user.accountId)
        revokedRules = res.revokedCount
        setUnmanagedSpaceIds(res.unmanagedSpaceIds ?? [])
        updateStep('acl', 'done', t('users.offboardWizard.aclDone', { count: res.revokedCount }))
      } catch (err) {
        hasError = true
        updateStep('acl', 'error', parseAdminError(err).message)
      }
    }

    if (shouldRun('softDelete')) {
      updateStep('softDelete', 'running')
      try {
        await adminAPI.softDeleteUser(user.uid, { reason: effectiveReason })
        updateStep('softDelete', 'done', t('users.offboardWizard.softDeleteDone'))
      } catch (err) {
        hasError = true
        updateStep('softDelete', 'error', parseAdminError(err).message)
      }
    }

    setRunning(false)
    setFinished(true)
    onCompleted()
    if (hasError) {
      toast.warning(t('users.offboardWizard.partialWarning'))
    } else {
      toast.success(t('users.offboardSuccess', { clients: revokedClients, rules: revokedRules }))
    }
  }

  const hasFailedSteps = finished && steps.some((s) => s.status === 'error')
  const displayName = user ? user.nickname || user.username : ''

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-lg' data-testid='offboard-dialog'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2 text-destructive'>
            <UserMinus className='size-5' />
            <span>{t('users.offboardWizard.title', { name: displayName })}</span>
          </DialogTitle>
          <DialogDescription>{t('users.offboardWizard.desc')}</DialogDescription>
        </DialogHeader>

        <div className='space-y-4'>
          {!running && !finished && (
            <>
              <DeleteImpactCard loading={impactQ.isLoading} single={impactQ.data} />
              <div className='space-y-3 rounded-lg border bg-muted/25 p-3'>
                <div className='space-y-1'>
                  <Label htmlFor='offboard-reason'>{t('users.restrictionReason')}</Label>
                  <Input
                    id='offboard-reason'
                    value={reason}
                    onChange={(e) => setReason(e.target.value)}
                    data-testid='offboard-reason-input'
                  />
                </div>
                {canWriteSpaces && (
                  <div className='space-y-2'>
                    <div className='space-y-1'>
                      <Label>{t('users.offboardWizard.transferLabel')}</Label>
                      <RemoteEntityCombobox
                        queryKeyPrefix={`offboard-transfer-${user?.accountId ?? 'none'}`}
                        fetchPage={fetchTargetUsers}
                        value={transferTargetId}
                        selectedLabel={transferTargetLabel}
                        onChange={(val, opt) => {
                          setTransferTargetId(val)
                          setTransferTargetLabel(opt?.label ?? '')
                        }}
                        placeholder={t('users.offboardWizard.transferPlaceholder')}
                        testId='offboard-transfer-target'
                      />
                    </div>
                    {transferTargetId && (
                      <div className='space-y-1'>
                        <Label className='text-xs'>{t('users.offboardWizard.transferScopeLabel')}</Label>
                        <select
                          value={transferScope}
                          onChange={(e) =>
                            setTransferScope(e.target.value as 'independent_only' | 'all')
                          }
                          className='flex h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                          data-testid='offboard-transfer-scope'
                        >
                          <option value='independent_only'>
                            {t('users.offboardWizard.transferScopeIndependent')}
                          </option>
                          <option value='all'>{t('users.offboardWizard.transferScopeAll')}</option>
                        </select>
                      </div>
                    )}
                  </div>
                )}
                <div className='flex items-center justify-between gap-3 rounded-md border border-destructive/20 bg-destructive/5 p-2.5'>
                  <div className='space-y-0.5'>
                    <Label htmlFor='offboard-wipe' className='flex items-center gap-1.5 text-xs font-semibold'>
                      <ShieldAlert className='size-3.5 text-destructive' />
                      {t('users.offboardWizard.remoteWipeLabel')}
                    </Label>
                    <p className='text-[11px] text-muted-foreground'>
                      {t('users.offboardWizard.remoteWipeDesc')}
                    </p>
                  </div>
                  <Switch
                    id='offboard-wipe'
                    checked={remoteWipe}
                    onCheckedChange={setRemoteWipe}
                    data-testid='offboard-wipe-switch'
                  />
                </div>
                {canDeleteUsers && user?.lifecycleState !== 'soft_deleted' && (
                  <div className='flex items-center justify-between gap-3 rounded-md border p-2.5'>
                    <div className='space-y-0.5'>
                      <Label htmlFor='offboard-soft-delete' className='flex items-center gap-1.5 text-xs font-semibold'>
                        <Trash2 className='size-3.5 text-destructive' />
                        {t('users.offboardWizard.softDeleteLabel')}
                      </Label>
                      <p className='text-[11px] text-muted-foreground'>
                        {t('users.offboardWizard.softDeleteDesc')}
                      </p>
                    </div>
                    <Switch
                      id='offboard-soft-delete'
                      checked={alsoSoftDelete}
                      onCheckedChange={setAlsoSoftDelete}
                      data-testid='offboard-soft-delete-switch'
                    />
                  </div>
                )}
              </div>
            </>
          )}

          <ol className='space-y-2'>
            {visibleSteps.map((st, idx) => (
              <li
                key={st.key}
                className='flex items-start justify-between gap-3 rounded-lg border px-3 py-2 text-xs'
                data-testid={`offboard-step-${st.key}`}
              >
                <div className='flex items-start gap-2'>
                  {st.status === 'running' ? (
                    <Loader2 className='mt-0.5 size-4 shrink-0 animate-spin text-primary' />
                  ) : st.status === 'done' ? (
                    <CheckCircle2 className='mt-0.5 size-4 shrink-0 text-emerald-600' />
                  ) : st.status === 'error' ? (
                    <XCircle className='mt-0.5 size-4 shrink-0 text-destructive' />
                  ) : (
                    <Circle className='mt-0.5 size-4 shrink-0 text-muted-foreground/50' />
                  )}
                  <div>
                    <p className='font-medium'>
                      {idx + 1}. {t(`users.offboardWizard.steps.${st.key}`)}
                    </p>
                    {st.detail && (
                      <p
                        className={
                          st.status === 'error' ? 'text-destructive' : 'text-muted-foreground'
                        }
                      >
                        {st.detail}
                      </p>
                    )}
                  </div>
                </div>
              </li>
            ))}
          </ol>

          {finished && unmanagedSpaceIds.length > 0 && (
            <div
              className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/50 bg-amber-500/10 p-3 text-xs text-amber-900 dark:text-amber-200'
              data-testid='offboard-unmanaged-spaces-alert'
            >
              <span>
                {t('users.offboardWizard.unmanagedSpacesWarning', {
                  count: unmanagedSpaceIds.length,
                })}
              </span>
              <Button asChild size='sm' variant='outline' className='h-7 text-xs'>
                <Link
                  to='/spaces'
                  search={{ health: 'needs_attention' } as Record<string, string>}
                  onClick={() => onOpenChange(false)}
                >
                  {t('users.offboardWizard.openNeedsAttentionSpaces')}
                </Link>
              </Button>
            </div>
          )}
        </div>

        <DialogFooter>
          {finished ? (
            <>
              {hasFailedSteps && (
                <Button
                  type='button'
                  variant='outline'
                  disabled={running}
                  onClick={() => void executeSteps(true)}
                  data-testid='offboard-retry-failed-btn'
                >
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('users.offboardWizard.retryFailed')}
                </Button>
              )}
              <Button onClick={() => handleOpenChange(false)}>{t('common.confirm')}</Button>
            </>
          ) : (
            <>
              <Button variant='outline' disabled={running} onClick={() => handleOpenChange(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                variant='destructive'
                disabled={running}
                onClick={() => void executeSteps(false)}
                data-testid='offboard-execute-btn'
              >
                {running && <Loader2 className='mr-1.5 size-4 animate-spin' />}
                {running ? t('users.offboardWizard.executing') : t('users.offboardWizard.executeBtn')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
