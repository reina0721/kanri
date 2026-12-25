import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { QRCodeSVG } from 'qrcode.react'
import { toast } from 'sonner'
import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import * as auth from '@/lib/api/auth'
import { mapApiError } from '@/lib/api/errors'

interface Props {
  emailAvailable: boolean
  enrollmentToken?: string
  onComplete: (method: 'email' | 'totp') => void
}

export function FactorEnrollment({
  emailAvailable,
  enrollmentToken,
  onComplete,
}: Props) {
  const { t, i18n } = useTranslation('kanri')
  const [step, setStep] = useState<
    'choose' | 'password' | 'email' | 'totp' | 'saved'
  >('choose')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [uri, setUri] = useState('')
  const [recovery, setRecovery] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [resendAt, setResendAt] = useState(0)
  const [expiresAt, setExpiresAt] = useState(0)

  useEffect(() => {
    if (!resendAt) return
    const timer = window.setTimeout(
      () => setResendAt(0),
      Math.max(0, resendAt - Date.now()),
    )
    return () => window.clearTimeout(timer)
  }, [resendAt])

  function formatTime(at: number) {
    return new Date(at).toLocaleTimeString(i18n.language)
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    try {
      if (step === 'password') {
        const delivery = await auth.prepareEmail2FA(password, enrollmentToken)
        setPassword('')
        const sentAt = Date.now()
        setResendAt(sentAt + delivery.cooldownSeconds * 1000)
        setExpiresAt(sentAt + delivery.expiresInSeconds * 1000)
        setStep('email')
        toast.success(t('stepUp.emailSent'))
      } else if (step === 'email') {
        await auth.confirmEmail2FA(code.trim(), enrollmentToken)
        onComplete('email')
      } else if (step === 'totp') {
        const result = await auth.confirmTOTP(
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

  async function startTotp() {
    setBusy(true)
    try {
      const result = await auth.provisionTOTP(enrollmentToken)
      setUri(result.otpAuth)
      setStep('totp')
    } catch (error) {
      toast.error(mapApiError(error).message)
    } finally {
      setBusy(false)
    }
  }

  if (step === 'choose')
    return (
      <div className="space-y-2">
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            disabled={busy}
            onClick={() => void startTotp()}
          >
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
          <p className="text-muted-foreground text-sm">
            {t('factorRecovery.mailUnavailable')}
          </p>
        )}
      </div>
    )

  if (step === 'saved')
    return (
      <div className="space-y-3">
        <p>{t('settings.totpBackupHint')}</p>
        <ul className="grid grid-cols-2 gap-2 font-mono">
          {recovery.map((value) => (
            <li key={value}>{value}</li>
          ))}
        </ul>
        <Button type="button" onClick={() => onComplete('totp')}>
          {t('settings.totpBackupSaved')}
        </Button>
      </div>
    )

  return (
    <form className="space-y-3 rounded-xl border p-4" onSubmit={submit}>
      {step === 'totp' && (
        <>
          <p>{t('settings.totpScanHint')}</p>
          <div className="w-fit bg-white p-3">
            <QRCodeSVG value={uri} size={156} />
          </div>
        </>
      )}
      {step === 'password' ? (
        <label className="block">
          {t('settings.oldPassword')}
          <Input
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
      ) : (
        <label className="block">
          {step === 'totp'
            ? t('settings.totpConfirmCode')
            : t('stepUp.emailCodeLabel')}
          <Input
            autoComplete="one-time-code"
            inputMode="numeric"
            pattern="[0-9]{6}"
            required
            value={code}
            onChange={(e) => setCode(e.target.value)}
          />
        </label>
      )}
      {step === 'email' && (
        <div className="space-y-1 text-sm">
          <p>
            {t('factorRecovery.expiresAt', { time: formatTime(expiresAt) })}
          </p>
          {resendAt > 0 && (
            <p>
              {t('factorRecovery.resendAt', { time: formatTime(resendAt) })}
            </p>
          )}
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
          {step === 'password'
            ? t('auth.sendEmailCode')
            : t('settings.totpConfirmButton')}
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
