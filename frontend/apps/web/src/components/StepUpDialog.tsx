'use client'

import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Fingerprint, KeyRound, Loader2, Mail, ShieldCheck } from 'lucide-react'
import { toast } from 'sonner'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { authAPI, mapApiError } from '@/lib/api'

interface StepUpDialogProps {
  open: boolean
  reason?: string
  passkeysEnabled?: boolean
  onResolve: (verified: boolean) => void
}

export function StepUpDialog({
  open,
  reason,
  passkeysEnabled = true,
  onResolve,
}: StepUpDialogProps) {
  const { t } = useTranslation('kanri')
  const [tab, setTab] = useState<'totp' | 'email'>('totp')
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [sendingEmail, setSendingEmail] = useState(false)
  const [passkeyBusy, setPasskeyBusy] = useState(false)
  const [passkeySupported, setPasskeySupported] = useState(false)

  useEffect(() => {
    setPasskeySupported(authAPI.isPasskeySupported())
  }, [])

  useEffect(() => {
    if (!open) {
      setCode('')
      setBusy(false)
      setPasskeyBusy(false)
    }
  }, [open])

  const handleSendEmail = async () => {
    setSendingEmail(true)
    try {
      await authAPI.sendStepUpEmailCode()
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSendingEmail(false)
    }
  }

  const handleVerifyCode = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!code.trim()) return
    setBusy(true)
    try {
      await authAPI.verifyStepUpChallenge({
        method: tab,
        code: code.trim(),
      })
      toast.success(t('stepUp.verified'))
      onResolve(true)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setBusy(false)
    }
  }

  const handlePasskey = async () => {
    setPasskeyBusy(true)
    try {
      await authAPI.verifyStepUpWithPasskey()
      toast.success(t('stepUp.verified'))
      onResolve(true)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setPasskeyBusy(false)
    }
  }

  const canUsePasskey = passkeysEnabled && passkeySupported

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onResolve(false)
      }}
    >
      <DialogContent className="sm:max-w-md" data-testid="step-up-dialog">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <ShieldCheck className="size-5 text-primary" />
            <span>{t('stepUp.title')}</span>
          </DialogTitle>
          <DialogDescription>
            {reason === 'acl' ? t('stepUp.descAcl') : t('stepUp.descDownload')}
          </DialogDescription>
        </DialogHeader>

        {canUsePasskey && (
          <div className="space-y-2 border-b pb-4">
            <Button
              type="button"
              variant="outline"
              className="w-full"
              disabled={passkeyBusy || busy}
              onClick={() => void handlePasskey()}
              data-testid="step-up-passkey-btn"
            >
              {passkeyBusy ? (
                <Loader2 className="size-4 animate-spin" />
              ) : (
                <Fingerprint className="size-4 text-primary" />
              )}
              <span>{t('passkeys.stepUpVerifyBtn')}</span>
            </Button>
          </div>
        )}

        <Tabs value={tab} onValueChange={(v) => setTab(v as 'totp' | 'email')}>
          <TabsList className="grid w-full grid-cols-2">
            <TabsTrigger value="totp">
              <KeyRound className="mr-1.5 size-3.5" />
              {t('stepUp.totpTab')}
            </TabsTrigger>
            <TabsTrigger value="email">
              <Mail className="mr-1.5 size-3.5" />
              {t('stepUp.emailTab')}
            </TabsTrigger>
          </TabsList>

          <form onSubmit={(e) => void handleVerifyCode(e)} className="mt-4 space-y-4">
            <TabsContent value="totp" className="mt-0 space-y-2">
              <Label htmlFor="stepup-totp">{t('stepUp.totpLabel')}</Label>
              <Input
                id="stepup-totp"
                value={code}
                onChange={(e) => setCode(e.target.value)}
                placeholder={t('stepUp.codePlaceholder')}
                inputMode="numeric"
                autoComplete="one-time-code"
                required
              />
            </TabsContent>

            <TabsContent value="email" className="mt-0 space-y-3">
              <p className="text-xs text-muted-foreground">{t('stepUp.emailHint')}</p>
              <div className="space-y-2">
                <Label htmlFor="stepup-email">{t('stepUp.emailCodeLabel')}</Label>
                <div className="flex gap-2">
                  <Input
                    id="stepup-email"
                    value={code}
                    onChange={(e) => setCode(e.target.value)}
                    placeholder={t('stepUp.codePlaceholder')}
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    required
                  />
                  <Button
                    type="button"
                    variant="outline"
                    disabled={sendingEmail}
                    onClick={() => void handleSendEmail()}
                  >
                    {sendingEmail && <Loader2 className="size-3.5 animate-spin" />}
                    {t('stepUp.sendCode')}
                  </Button>
                </div>
              </div>
            </TabsContent>

            <div className="flex justify-end gap-2 pt-1">
              <Button type="button" variant="outline" onClick={() => onResolve(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={busy || !code.trim()}>
                {busy && <Loader2 className="size-3.5 animate-spin" />}
                {t('stepUp.verifyButton')}
              </Button>
            </div>
          </form>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
