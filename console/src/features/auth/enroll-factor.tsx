import { useEffect, useState, type FormEvent } from 'react'
import { QRCodeSVG } from 'qrcode.react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { apiRequest, parseAdminError } from '@/lib/api-client'
import { copyTextToClipboard } from '@/lib/clipboard'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

interface Props {
  token: string
  emailAvailable: boolean
  onComplete: () => void
  onCancel: () => void
}

export function EnrollFactor({
  token,
  emailAvailable,
  onComplete,
  onCancel,
}: Props) {
  const { t, i18n } = useTranslation()
  const [step, setStep] = useState<
    'choose' | 'password' | 'email' | 'totp' | 'saved'
  >('choose')
  const [uri, setUri] = useState('')
  const [recovery, setRecovery] = useState<string[]>([])
  const [value, setValue] = useState('')
  const [busy, setBusy] = useState(false)
  const [resendAt, setResendAt] = useState(0)
  const [expiresAt, setExpiresAt] = useState(0)

  useEffect(() => {
    if (!resendAt) return
    const timer = window.setTimeout(
      () => setResendAt(0),
      Math.max(0, resendAt - Date.now())
    )
    return () => window.clearTimeout(timer)
  }, [resendAt])

  function formatTime(at: number) {
    return new Date(at).toLocaleTimeString(i18n.language)
  }

  function post<T>(url: string, data?: object) {
    return apiRequest<T>({
      method: 'POST',
      url,
      data,
      headers: { Authorization: `Enrollment ${token}` },
    })
  }

  async function startTotp() {
    setBusy(true)
    try {
      const { otpAuth } = await post<{ otpAuth: string }>('/api/v1/me/2fa/totp')
      setUri(otpAuth)
      setStep('totp')
    } catch (error) {
      toast.error(parseAdminError(error).message)
    } finally {
      setBusy(false)
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    try {
      if (step === 'password') {
        const delivery = await post<{
          cooldownSeconds: number
          expiresInSeconds: number
        }>('/api/v1/me/2fa/email/prepare', { password: value })
        const sentAt = Date.now()
        setResendAt(sentAt + delivery.cooldownSeconds * 1000)
        setExpiresAt(sentAt + delivery.expiresInSeconds * 1000)
        setStep('email')
        toast.success(t('factorRecovery.sent'))
      } else if (step === 'email') {
        await post('/api/v1/me/2fa/email/confirm', {
          verificationCode: value.trim(),
        })
        onComplete()
      } else if (step === 'totp') {
        const data = await post<{
          backupCodes: string[]
          recoveryCode: string
        }>('/api/v1/me/2fa/totp/confirm', {
          otpAuth: uri,
          totpCode: value.trim(),
        })
        setUri('')
        setRecovery([...data.backupCodes, data.recoveryCode])
        setStep('saved')
      }
      setValue('')
    } catch (error) {
      toast.error(parseAdminError(error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className='space-y-3 px-6 pb-6'>
      <h2 className='font-semibold'>{t('factorRecovery.required')}</h2>
      {step === 'choose' && (
        <>
          <Button onClick={startTotp} disabled={busy}>
            {t('factorRecovery.useApp')}
          </Button>
          <Button
            variant='outline'
            onClick={() => setStep('password')}
            disabled={busy || !emailAvailable}
          >
            {t('factorRecovery.useEmail')}
          </Button>
          {!emailAvailable && (
            <p className='text-sm text-muted-foreground'>
              {t('factorRecovery.mailUnavailable')}
            </p>
          )}
        </>
      )}
      {step === 'saved' ? (
        <>
          <p>{t('factorRecovery.saveCodes')}</p>
          <ul className='grid grid-cols-2 gap-2 rounded-md border bg-muted/40 p-3 font-mono text-sm'>
            {recovery.map((code) => (
              <li key={code}>{code}</li>
            ))}
          </ul>
          <div className='flex flex-wrap gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={async () => {
                const ok = await copyTextToClipboard(recovery.join('\n'))
                if (ok) toast.success(t('common.copied'))
                else toast.error(t('common.error'))
              }}
            >
              {t('common.copy')}
            </Button>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => {
                const blob = new Blob([recovery.join('\n') + '\n'], {
                  type: 'text/plain;charset=utf-8',
                })
                const url = URL.createObjectURL(blob)
                const a = document.createElement('a')
                a.href = url
                a.download = 'kanri-recovery-codes.txt'
                a.click()
                URL.revokeObjectURL(url)
              }}
            >
              {t('common.download', { defaultValue: 'Download .txt' })}
            </Button>
          </div>
          <Button onClick={onComplete}>{t('common.confirm')}</Button>
        </>
      ) : (
        step !== 'choose' && (
          <form onSubmit={submit} className='space-y-3'>
            {step === 'totp' && uri && (
              <div className='space-y-3'>
                <div className='inline-flex rounded-md border bg-white p-2'>
                  <QRCodeSVG value={uri} size={160} includeMargin />
                </div>
                <p className='text-sm'>
                  {t('factorRecovery.manualKey')}{' '}
                  <code className='rounded bg-muted px-1.5 py-0.5 break-all font-mono text-xs'>
                    {new URL(uri).searchParams.get('secret')}
                  </code>
                </p>
              </div>
            )}
            <label>
              {step === 'password'
                ? t('elevated.passwordLabel')
                : t('factorRecovery.code')}
              <Input
                type={step === 'password' ? 'password' : 'text'}
                inputMode={step === 'password' ? undefined : 'numeric'}
                autoComplete={
                  step === 'password' ? 'current-password' : 'one-time-code'
                }
                value={value}
                pattern={step === 'password' ? undefined : '[0-9]{6}'}
                required
                onChange={(e) => setValue(e.target.value)}
              />
            </label>
            {step === 'email' && (
              <div className='space-y-1 text-sm'>
                <p>
                  {t('factorRecovery.expiresAt', {
                    time: formatTime(expiresAt),
                  })}
                </p>
                {resendAt > 0 && (
                  <p>
                    {t('factorRecovery.resendAt', {
                      time: formatTime(resendAt),
                    })}
                  </p>
                )}
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={busy || resendAt > 0}
                  onClick={() => {
                    setValue('')
                    setStep('password')
                  }}
                >
                  {t('factorRecovery.resend')}
                </Button>
              </div>
            )}
            <Button type='submit' disabled={busy}>
              {step === 'password'
                ? t('factorRecovery.send')
                : t('common.confirm')}
            </Button>
          </form>
        )
      )}
      {step !== 'saved' && (
        <Button
          type='button'
          variant='ghost'
          disabled={busy}
          onClick={onCancel}
        >
          {t('common.cancel')}
        </Button>
      )}
    </section>
  )
}
