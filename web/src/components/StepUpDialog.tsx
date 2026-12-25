import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Tabs, TabsList, TabsTrigger } from '@kanri/design-system/office'
import { sendStepUpEmailCode, verifyStepUpChallenge } from '@/lib/api/dlp'
import { mapApiError } from '@/lib/api/errors'
import { isPasskeySupported, verifyStepUpWithPasskey } from '@/lib/api/passkeys'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useStepUpStore } from '@/stores/stepUp'
import { Fingerprint, KeyRound, Loader2, Mail, ShieldCheck } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export function StepUpDialogHost() {
  const { t } = useTranslation('kanri')
  const pending = useStepUpStore((s) => s.pending)
  const close = useStepUpStore((s) => s.close)
  const passkeysEnabled = useSiteConfigStore(
    (s) => Boolean(s.config.auth.passkeysEnabled) && isPasskeySupported(),
  )

  const [method, setMethod] = useState<'totp' | 'email' | 'passkey'>('totp')
  const [code, setCode] = useState('')
  const [sendingEmail, setSendingEmail] = useState(false)
  const [cooldown, setCooldown] = useState(0)
  const [verifying, setVerifying] = useState(false)
  const [errorText, setErrorText] = useState<string | null>(null)

  useEffect(() => {
    if (pending) {
      setCode('')
      setErrorText(null)
    }
  }, [pending])

  useEffect(() => {
    if (cooldown <= 0) return
    const timer = window.setInterval(() => {
      setCooldown((c) => (c > 0 ? c - 1 : 0))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [cooldown])

  if (!pending) return null

  const handleSendEmail = async () => {
    setSendingEmail(true)
    setErrorText(null)
    try {
      await sendStepUpEmailCode()
      setCooldown(60)
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      setErrorText(mapApiError(err).message)
    } finally {
      setSendingEmail(false)
    }
  }

  const handleVerifyPasskey = async () => {
    setVerifying(true)
    setErrorText(null)
    try {
      await verifyStepUpWithPasskey()
      toast.success(t('stepUp.verified'))
      close(true)
    } catch (err) {
      setErrorText(mapApiError(err).message)
    } finally {
      setVerifying(false)
    }
  }

  const handleVerify = async (e: React.FormEvent) => {
    e.preventDefault()
    if (method === 'passkey') {
      await handleVerifyPasskey()
      return
    }
    if (!code.trim()) return
    setVerifying(true)
    setErrorText(null)
    try {
      await verifyStepUpChallenge({
        method,
        code: code.trim(),
        scope: pending.scope,
        targetId: pending.targetId,
      })
      toast.success(t('stepUp.verified'))
      close(true)
    } catch (err) {
      setErrorText(mapApiError(err).message)
    } finally {
      setVerifying(false)
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && close(false)}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <ShieldCheck className="size-4 text-primary" />
            {t('stepUp.title')}
          </DialogTitle>
          <DialogDescription>
            {pending.scope === 'acl_change'
              ? t('stepUp.descAcl')
              : t('stepUp.descDownload')}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleVerify} className="space-y-4">
          <Tabs value={method} onValueChange={(v) => setMethod(v as 'totp' | 'email' | 'passkey')}>
            <TabsList className={`grid w-full ${passkeysEnabled ? 'grid-cols-3' : 'grid-cols-2'}`}>
              <TabsTrigger value="totp" className="gap-1.5">
                <KeyRound className="size-3.5" />
                {t('stepUp.totpTab')}
              </TabsTrigger>
              <TabsTrigger value="email" className="gap-1.5">
                <Mail className="size-3.5" />
                {t('stepUp.emailTab')}
              </TabsTrigger>
              {passkeysEnabled && (
                <TabsTrigger value="passkey" className="gap-1.5" data-testid="stepup-passkey-tab">
                  <Fingerprint className="size-3.5" />
                  {t('passkeys.stepUpTab')}
                </TabsTrigger>
              )}
            </TabsList>
          </Tabs>

          {method === 'email' && (
            <div className="flex items-center justify-between gap-2 rounded-lg border border-border/70 bg-muted/30 px-3 py-2">
              <span className="text-xs text-muted-foreground">
                {t('stepUp.emailHint')}
              </span>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={sendingEmail || cooldown > 0}
                onClick={handleSendEmail}
              >
                {sendingEmail && <Loader2 className="size-3.5 animate-spin mr-1" />}
                {cooldown > 0
                  ? t('auth.resendIn', { seconds: cooldown })
                  : t('stepUp.sendCode')}
              </Button>
            </div>
          )}

          {method === 'passkey' ? (
            <div className="rounded-lg border border-border/70 bg-muted/30 p-3 text-xs text-muted-foreground">
              {t('passkeys.stepUpHint')}
            </div>
          ) : (
            <div className="space-y-1.5">
              <Label htmlFor="stepup-code">
                {method === 'totp' ? t('stepUp.totpLabel') : t('stepUp.emailCodeLabel')}
              </Label>
              <Input
                id="stepup-code"
                inputMode="numeric"
                autoComplete="one-time-code"
                placeholder={t('stepUp.codePlaceholder')}
                value={code}
                onChange={(e) => setCode(e.target.value)}
                autoFocus
              />
            </div>
          )}

          {errorText && (
            <div className="rounded-md bg-destructive/10 px-3 py-2 text-xs text-destructive">
              {errorText}
            </div>
          )}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => close(false)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" disabled={verifying || (method !== 'passkey' && !code.trim())}>
              {verifying && <Loader2 className="size-3.5 animate-spin mr-1" />}
              {method === 'passkey' ? t('passkeys.stepUpVerifyBtn') : t('stepUp.verifyButton')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
