import { useEffect, useState } from 'react'
import { KeyRound, Lock, ShieldCheck, Unlock } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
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
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

interface ElevatedBearerBarProps {
  /** Optional contextual description explaining why high-privilege Bearer auth is required here. */
  description?: string
  /** Optional callback triggered immediately after a new elevated Bearer token is minted. */
  onUnlocked?: (token: string) => void
}

function formatRemaining(
  expiresAt: string | null,
  nowMs: number
): string | null {
  if (!expiresAt) return null
  const diffSec = Math.floor((Date.parse(expiresAt) - nowMs) / 1000)
  if (Number.isNaN(diffSec) || diffSec <= 0) return null
  const mins = Math.floor(diffSec / 60)
  const secs = diffSec % 60
  return `${mins}:${String(secs).padStart(2, '0')}`
}

export function ElevatedBearerBar({
  description,
  onUnlocked,
}: ElevatedBearerBarProps) {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const bearerExpiresAt = useAuthStore((s) => s.bearerExpiresAt)
  const setBearerToken = useAuthStore((s) => s.auth.setBearerToken)
  const clearBearerSession = useAuthStore((s) => s.auth.clearBearerSession)

  const [open, setOpen] = useState(false)
  const [password, setPassword] = useState('')
  const [manualMode, setManualMode] = useState(false)
  const [manualToken, setManualToken] = useState('')
  const [factor, setFactor] = useState('')
  const [code, setCode] = useState('')
  const [sending, setSending] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [nowMs, setNowMs] = useState(() => Date.now())

  useEffect(() => {
    if (!bearerToken || !bearerExpiresAt) return
    const timer = window.setInterval(() => {
      const now = Date.now()
      setNowMs(now)
      if (Date.parse(bearerExpiresAt) <= now) {
        clearBearerSession()
      }
    }, 1000)
    return () => window.clearInterval(timer)
  }, [bearerToken, bearerExpiresAt, clearBearerSession])

  const remaining = formatRemaining(bearerExpiresAt, nowMs)
  const unlocked = Boolean(bearerToken.trim())

  function closeDialog() {
    setOpen(false)
    setPassword('')
    setManualToken('')
    setCode('')
    setFactor('')
  }

  async function sendCode() {
    setSending(true)
    try {
      await adminAPI.sendStepUpCode()
      toast.success(t('factorRecovery.sent'))
    } catch (error) {
      toast.error(parseAdminError(error).message)
    } finally {
      setSending(false)
    }
  }

  const handleUnlock = async (e: React.FormEvent) => {
    e.preventDefault()
    if (manualMode) {
      const trimmed = manualToken.trim()
      if (!trimmed) return
      setBearerToken(trimmed, null)
      closeDialog()
      toast.success(t('elevated.unlockedToast'))
      onUnlocked?.(trimmed)
      return
    }
    if (!password) return
    setSubmitting(true)
    try {
      const res = await adminAPI.issueElevatedBearer(
        password,
        code || undefined
      )
      setBearerToken(res.token, res.expiresAt)
      setNowMs(Date.now())
      closeDialog()
      toast.success(t('elevated.unlockedToast'))
      onUnlocked?.(res.token)
    } catch (err) {
      const issue = parseAdminError(err)
      if (issue.code === 'accounts.mfa_code_required') {
        try {
          setFactor((await adminAPI.getMyFactor()).method)
        } catch (lookupError) {
          toast.error(parseAdminError(lookupError).message)
        }
      }
      toast.error(issue.message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <>
      <div
        className={`flex flex-wrap items-center justify-between gap-3 rounded-lg border px-4 py-3 text-sm ${
          unlocked
            ? 'border-emerald-500/30 bg-emerald-500/5'
            : 'border-amber-500/30 bg-amber-500/5'
        }`}
        data-testid='elevated-bearer-bar'
      >
        <div className='flex min-w-0 items-start gap-2.5'>
          {unlocked ? (
            <ShieldCheck className='mt-0.5 size-4 shrink-0 text-emerald-600 dark:text-emerald-400' />
          ) : (
            <Lock className='mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400' />
          )}
          <div className='min-w-0 space-y-0.5'>
            <div className='flex flex-wrap items-center gap-2'>
              <span className='font-medium'>
                {unlocked
                  ? t('elevated.statusUnlocked')
                  : t('elevated.statusLocked')}
              </span>
              {unlocked && remaining && (
                <Badge variant='secondary' className='font-mono text-[11px]'>
                  {t('elevated.remaining', { time: remaining })}
                </Badge>
              )}
              {unlocked && !remaining && (
                <Badge variant='outline' className='text-[11px]'>
                  {t('elevated.manualBadge')}
                </Badge>
              )}
            </div>
            <p className='text-xs text-muted-foreground'>
              {description || t('elevated.defaultDesc')}
            </p>
          </div>
        </div>

        <div className='flex shrink-0 items-center gap-2'>
          {unlocked ? (
            <>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => {
                  setManualMode(false)
                  setOpen(true)
                }}
              >
                <KeyRound className='mr-1.5 size-3.5' />
                {t('elevated.renewBtn')}
              </Button>
              <Button
                type='button'
                size='sm'
                variant='ghost'
                className='text-destructive'
                onClick={() => {
                  clearBearerSession()
                  toast.success(t('elevated.lockedToast'))
                }}
              >
                <Lock className='mr-1.5 size-3.5' />
                {t('elevated.lockBtn')}
              </Button>
            </>
          ) : (
            <Button
              type='button'
              size='sm'
              onClick={() => {
                setManualMode(false)
                setOpen(true)
              }}
              data-testid='elevated-unlock-trigger'
            >
              <Unlock className='mr-1.5 size-3.5' />
              {t('elevated.unlockBtn')}
            </Button>
          )}
        </div>
      </div>

      <Dialog
        open={open}
        onOpenChange={(value) => (value ? setOpen(true) : closeDialog())}
      >
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle className='flex items-center gap-2'>
              <KeyRound className='size-4 text-primary' />
              <span>{t('elevated.dialogTitle')}</span>
            </DialogTitle>
            <DialogDescription>{t('elevated.dialogDesc')}</DialogDescription>
          </DialogHeader>

          <form onSubmit={(e) => void handleUnlock(e)} className='space-y-4'>
            {!manualMode ? (
              <div className='space-y-1.5'>
                <Label htmlFor='elevated-password'>
                  {t('elevated.passwordLabel')}
                </Label>
                <Input
                  id='elevated-password'
                  type='password'
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder={t('elevated.passwordPlaceholder')}
                  autoFocus
                  required
                  data-testid='elevated-password-input'
                />
              </div>
            ) : (
              <div className='space-y-1.5'>
                <Label htmlFor='elevated-manual-token'>
                  {t('elevated.manualTokenLabel')}
                </Label>
                <Input
                  id='elevated-manual-token'
                  type='password'
                  value={manualToken}
                  onChange={(e) => setManualToken(e.target.value)}
                  placeholder={t('elevated.manualTokenPlaceholder')}
                  className='font-mono text-xs'
                  autoFocus
                  required
                />
              </div>
            )}

            {!manualMode && factor && (
              <div className='space-y-2'>
                <Label htmlFor='elevated-code'>
                  {t('factorRecovery.code')}
                </Label>
                <Input
                  id='elevated-code'
                  autoComplete='one-time-code'
                  value={code}
                  required
                  onChange={(e) => setCode(e.target.value)}
                />
                {factor === 'email' && (
                  <Button
                    type='button'
                    variant='outline'
                    onClick={sendCode}
                    disabled={sending}
                  >
                    {t('factorRecovery.send')}
                  </Button>
                )}
              </div>
            )}

            <div className='flex justify-between text-xs'>
              <button
                type='button'
                className='text-muted-foreground underline hover:text-foreground'
                onClick={() => setManualMode((v) => !v)}
              >
                {manualMode
                  ? t('elevated.usePasswordMode')
                  : t('elevated.useManualMode')}
              </button>
            </div>

            <DialogFooter>
              <Button type='button' variant='outline' onClick={closeDialog}>
                {t('common.cancel')}
              </Button>
              <Button
                type='submit'
                disabled={submitting}
                data-testid='elevated-submit-btn'
              >
                {submitting ? t('common.loading') : t('elevated.confirmUnlock')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
