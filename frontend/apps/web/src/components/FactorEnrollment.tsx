'use client'

import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { QRCodeSVG } from 'qrcode.react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { authAPI, mapApiError } from '@/lib/api'

interface FactorEnrollmentProps {
  enrollmentToken?: string
  emailAvailable: boolean
  onComplete: (method: 'totp' | 'email') => void
}

export function FactorEnrollment({
  enrollmentToken,
  emailAvailable,
  onComplete,
}: FactorEnrollmentProps) {
  const { t, i18n } = useTranslation('kanri')
  const [step, setStep] = useState<'choose' | 'totp' | 'password' | 'email' | 'saved'>('choose')
  const [uri, setUri] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [recovery, setRecovery] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [resendAt, setResendAt] = useState(0)
  const [expiresAt, setExpiresAt] = useState(0)

  useEffect(() => {
    if (resendAt <= 0) return
    const wait = resendAt - Date.now()
    if (wait <= 0) {
      setResendAt(0)
      return
    }
    const timer = window.setTimeout(() => setResendAt(0), wait)
    return () => window.clearTimeout(timer)
  }, [resendAt])

  const formatTime = (at: number) => new Date(at).toLocaleTimeString(i18n.language)

  const startTotp = async () => {
    setBusy(true)
    try {
      const result = await authAPI.provisionTOTP(enrollmentToken)
      setUri(result.otpAuth)
      setStep('totp')
    } catch (error) {
      toast.error(mapApiError(error).message)
    } finally {
      setBusy(false)
    }
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      if (step === 'password') {
        const delivery = await authAPI.prepareEmail2FA(password, enrollmentToken)
        setPassword('')
        const sentAt = Date.now()
        setResendAt(sentAt + delivery.cooldownSeconds * 1000)
        setExpiresAt(sentAt + delivery.expiresInSeconds * 1000)
        setStep('email')
        toast.success(t('stepUp.emailSent'))
      } else if (step === 'email') {
        await authAPI.confirmEmail2FA(code.trim(), enrollmentToken)
        onComplete('email')
      } else if (step === 'totp') {
        const result = await authAPI.confirmTOTP(
          { otpAuth: uri, totpCode: code.trim() },
          enrollmentToken,
        )
        setUri('')
        setRecovery([...result.backupCodes, result.recoveryCode])
        setStep('saved')
      }
    } catch (error) {
      toast.error(mapApiError(error).message)
    } finally {
      setBusy(false)
    }
  }

  if (step === 'choose') {
    return (
      <div className="space-y-2">
        <div className="flex flex-wrap gap-2">
          <Button type="button" size="sm" disabled={busy} onClick={() => void startTotp()}>
            {t('settings.enableTotp')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy || !emailAvailable}
            onClick={() => setStep('password')}
          >
            {t('settings.enableEmail2fa')}
          </Button>
        </div>
        {!emailAvailable && (
          <p className="text-xs text-muted-foreground">{t('factorRecovery.mailUnavailable')}</p>
        )}
      </div>
    )
  }

  if (step === 'saved') {
    return (
      <div className="space-y-3 rounded-xl border bg-muted/30 p-4">
        <p className="text-sm font-medium">{t('settings.totpBackupHint')}</p>
        <ul className="grid grid-cols-2 gap-2 rounded-lg bg-background p-3 font-mono text-xs">
          {recovery.map((value) => (
            <li key={value}>{value}</li>
          ))}
        </ul>
        <Button type="button" size="sm" onClick={() => onComplete('totp')}>
          {t('settings.totpBackupSaved')}
        </Button>
      </div>
    )
  }

  return (
    <form className="space-y-3 rounded-xl border p-4" onSubmit={(e) => void handleSubmit(e)}>
      {step === 'totp' && (
        <>
          <p className="text-sm text-muted-foreground">{t('settings.totpScanHint')}</p>
          <div className="w-fit rounded-lg bg-white p-3 shadow-xs">
            <QRCodeSVG value={uri} size={156} />
          </div>
        </>
      )}

      {step === 'password' ? (
        <div className="space-y-1.5">
          <Label>{t('settings.oldPassword')}</Label>
          <Input
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </div>
      ) : (
        <div className="space-y-1.5">
          <Label>
            {step === 'totp' ? t('settings.totpConfirmCode') : t('stepUp.emailCodeLabel')}
          </Label>
          <Input
            autoComplete="one-time-code"
            inputMode="numeric"
            pattern="[0-9]{6}"
            required
            value={code}
            onChange={(e) => setCode(e.target.value)}
          />
        </div>
      )}

      {step === 'email' && (
        <div className="space-y-1 text-xs text-muted-foreground">
          <p>{t('factorRecovery.expiresAt', { time: formatTime(expiresAt) })}</p>
          {resendAt > 0 && <p>{t('factorRecovery.resendAt', { time: formatTime(resendAt) })}</p>}
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={busy || resendAt > 0}
            onClick={() => {
              setCode('')
              setStep('password')
            }}
          >
            {t('factorRecovery.resend')}
          </Button>
        </div>
      )}

      <div className="flex flex-wrap gap-2">
        <Button size="sm" type="submit" disabled={busy}>
          {step === 'password' ? t('auth.sendEmailCode') : t('settings.totpConfirmButton')}
        </Button>
        <Button
          size="sm"
          type="button"
          variant="outline"
          disabled={busy}
          onClick={() => {
            setPassword('')
            setCode('')
            setUri('')
            setStep('choose')
          }}
        >
          {t('common.cancel')}
        </Button>
      </div>
    </form>
  )
}
