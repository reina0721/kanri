import { useState } from 'react'
import { CheckCircle2, Circle, Loader2, ShieldAlert, UserMinus, XCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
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

interface OffboardDialogProps {
  user: adminAPI.UserProfile | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onCompleted: () => void
}

type StepStatus = 'idle' | 'running' | 'done' | 'error'

interface StepState {
  key: 'ban' | 'teams' | 'sync' | 'pats' | 'acl'
  status: StepStatus
  detail?: string
}

const INITIAL_STEPS: StepState[] = [
  { key: 'ban', status: 'idle' },
  { key: 'teams', status: 'idle' },
  { key: 'sync', status: 'idle' },
  { key: 'pats', status: 'idle' },
  { key: 'acl', status: 'idle' },
]

export function OffboardDialog({
  user,
  open,
  onOpenChange,
  onCompleted,
}: OffboardDialogProps) {
  const { t } = useTranslation()
  const [reason, setReason] = useState('Employee offboarding')
  const [remoteWipe, setRemoteWipe] = useState(false)
  const [running, setRunning] = useState(false)
  const [finished, setFinished] = useState(false)
  const [steps, setSteps] = useState<StepState[]>(INITIAL_STEPS)

  const updateStep = (key: StepState['key'], status: StepStatus, detail?: string) => {
    setSteps((prev) => prev.map((s) => (s.key === key ? { ...s, status, detail } : s)))
  }

  const handleRun = async () => {
    if (!user) return
    setRunning(true)
    setFinished(false)
    setSteps(INITIAL_STEPS)

    let revokedClients = 0
    let revokedRules = 0
    let hasError = false

    // Step 1: Ban account & revoke all sessions
    updateStep('ban', 'running')
    try {
      await adminAPI.setUserRestriction(user.uid, {
        state: 'banned',
        reason: reason.trim() || 'Employee offboarding',
      })
      await adminAPI.adminLogoutAllUserSessions(user.uid)
      updateStep('ban', 'done', t('users.offboardWizard.banDone'))
    } catch (err) {
      hasError = true
      updateStep('ban', 'error', parseAdminError(err).message)
    }

    // Step 2: Remove from all teams
    updateStep('teams', 'running')
    try {
      const res = await adminAPI.adminRemoveAllUserTeams(user.accountId)
      updateStep('teams', 'done', t('users.offboardWizard.teamsDone', { count: res.removedCount }))
    } catch (err) {
      hasError = true
      updateStep('teams', 'error', parseAdminError(err).message)
    }

    // Step 3: Revoke desktop sync clients (and optional remote wipe) across all pages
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

    // Step 4: Revoke all PATs
    updateStep('pats', 'running')
    try {
      const res = await adminAPI.adminRevokeAllUserTokens(user.accountId)
      updateStep('pats', 'done', t('users.offboardWizard.patsDone', { count: res.revokedCount }))
    } catch (err) {
      hasError = true
      updateStep('pats', 'error', parseAdminError(err).message)
    }

    // Step 5: Purge all cross-space direct ACL rules
    updateStep('acl', 'running')
    try {
      const res = await adminAPI.revokeAllUserDirectACL(user.accountId)
      revokedRules = res.revokedCount
      updateStep('acl', 'done', t('users.offboardWizard.aclDone', { count: res.revokedCount }))
    } catch (err) {
      hasError = true
      updateStep('acl', 'error', parseAdminError(err).message)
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

  const displayName = user ? user.nickname || user.username : ''

  return (
    <Dialog open={open} onOpenChange={(o) => !running && onOpenChange(o)}>
      <DialogContent className='sm:max-w-lg' data-testid='offboard-dialog'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2 text-destructive'>
            <UserMinus className='size-5' />
            <span>{t('users.offboardWizard.title', { name: displayName })}</span>
          </DialogTitle>
          <DialogDescription>{t('users.offboardWizard.desc')}</DialogDescription>
        </DialogHeader>

        <div className='space-y-4'>
          {!running && !finished && (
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
            </div>
          )}

          <ol className='space-y-2'>
            {steps.map((st, idx) => (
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
        </div>

        <DialogFooter>
          {finished ? (
            <Button onClick={() => onOpenChange(false)}>{t('common.confirm')}</Button>
          ) : (
            <>
              <Button variant='outline' disabled={running} onClick={() => onOpenChange(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                variant='destructive'
                disabled={running}
                onClick={() => void handleRun()}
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
