import { useEffect, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { BookOpenCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { queryClient } from '@/lib/query-client'
import {
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
} from '@/lib/session-transport'
import { usePublicSiteConfig } from '@/lib/site-config'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { InsecureHttpSessionAlert } from '@/components/insecure-http-session-alert'
import { LanguageSwitcher } from '@/components/language-switcher'
import { SiteFooter } from '@/components/site-branding'
import { ThemeSwitch } from '@/components/theme-switch'
import { EnrollFactor } from './enroll-factor'

export function SignInPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const initialized = useAuthStore((s) => s.initialized)
  const setupStatus = useAuthStore((s) => s.setupStatus)
  const bootstrapped = useAuthStore((s) => s.bootstrapped)
  const bootstrap = useAuthStore((s) => s.auth.bootstrap)
  const refresh = useAuthStore((s) => s.auth.refresh)

  useEffect(() => {
    if (!initialized) {
      void bootstrap()
    }
  }, [initialized, bootstrap])

  useEffect(() => {
    if (!initialized) return
    if (setupStatus && !setupStatus.configured) {
      void navigate({ to: '/setup', replace: true })
      return
    }
    if (bootstrapped === false) {
      void navigate({ to: '/bootstrap', replace: true })
    }
  }, [initialized, setupStatus, bootstrapped, navigate])

  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [totpCode, setTotpCode] = useState('')
  const [method, setMethod] = useState<'none' | 'totp' | 'email'>('none')
  const [deliveryEmail, setDeliveryEmail] = useState('')
  const [sending, setSending] = useState(false)
  const [enrollment, setEnrollment] = useState('')
  const siteConfig = usePublicSiteConfig()

  async function sendEmailCode() {
    setSending(true)
    try {
      await adminAPI.sendLoginCode(
        (identifier.includes('@') ? identifier : deliveryEmail).trim()
      )
      toast.success(t('factorRecovery.sent'))
    } catch (error) {
      toast.error(parseAdminError(error).message)
    } finally {
      setSending(false)
    }
  }
  const [loading, setLoading] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setLoading(true)
    let loggedIn = false
    try {
      const isEmail = identifier.includes('@')
      await adminAPI.login({
        ...(isEmail
          ? { email: identifier.trim() }
          : { identifier: identifier.trim() }),
        password,
        ...(method === 'totp' ? { totpCode: totpCode.trim() } : {}),
        ...(method === 'email' ? { verificationCode: totpCode.trim() } : {}),
      })
      loggedIn = true
      queryClient.clear()
      await refresh()
      void navigate({ to: '/', replace: true })
    } catch (err) {
      const parsed = parseAdminError(err)
      if (loggedIn && isSessionCookieRejectedError(parsed)) {
        toast.error(
          t(
            isBrowserInsecureForSecureCookie()
              ? 'auth.sessionCookieRejectedInsecureHttp'
              : 'auth.sessionCookieRejected',
          ),
        )
        return
      }
      if (
        parsed.code === 'accounts.mfa_enrollment_required' &&
        typeof parsed.params?.enrollmentToken === 'string'
      ) {
        setEnrollment(parsed.params.enrollmentToken)
        setPassword('')
        return
      }
      if (parsed.code === 'accounts.totp_required') setMethod('totp')
      if (parsed.code === 'accounts.email_code_required') setMethod('email')
      toast.error(parsed.message)
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className='relative flex min-h-screen items-center justify-center bg-background p-4'>
      <div className='absolute top-4 right-4 flex items-center gap-2'>
        <LanguageSwitcher />
        <ThemeSwitch />
      </div>

      <Card className='w-full max-w-md'>
        <CardHeader className='space-y-2 text-center'>
          <div className='mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-primary/10 text-primary'>
            {siteConfig?.logoUrl ? (
              <img
                src={siteConfig.logoUrl}
                alt=''
                className='size-11 object-contain'
              />
            ) : (
              <BookOpenCheck className='size-6' />
            )}
          </div>
          <CardTitle className='text-2xl'>
            {siteConfig?.siteName || t('brand')}
          </CardTitle>
          <CardDescription>
            {t('auth.signInTitle')}
            {siteConfig?.siteTagline && ' · ' + siteConfig.siteTagline}
          </CardDescription>
        </CardHeader>
        {enrollment ? (
          <EnrollFactor
            token={enrollment}
            emailAvailable={Boolean(siteConfig?.auth.mailDeliveryEnabled)}
            onCancel={() => setEnrollment('')}
            onComplete={() => {
              setEnrollment('')
              setMethod('none')
              setTotpCode('')
              toast.success(t('factorRecovery.signInAgain'))
            }}
          />
        ) : (
          <form onSubmit={(e) => void handleSubmit(e)}>
            <CardContent className='space-y-4'>
              <InsecureHttpSessionAlert />
              <div className='space-y-1.5'>
                <Label htmlFor='admin-id'>{t('auth.emailPlaceholder')}</Label>
                <Input
                  id='admin-id'
                  value={identifier}
                  onChange={(e) => {
                    setIdentifier(e.target.value)
                    setMethod('none')
                    setTotpCode('')
                    setDeliveryEmail('')
                  }}
                  placeholder='admin@company.local'
                  required
                  autoFocus
                  data-testid='console-login-identifier'
                />
              </div>
              <div className='space-y-1.5'>
                <Label htmlFor='admin-pwd'>
                  {t('auth.passwordPlaceholder')}
                </Label>
                <Input
                  id='admin-pwd'
                  type='password'
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  data-testid='console-login-password'
                />
              </div>
              {method === 'email' && (
                <div className='space-y-2'>
                  {!identifier.includes('@') && (
                    <Input
                      type='email'
                      aria-label={t('users.email')}
                      placeholder={t('users.email')}
                      value={deliveryEmail}
                      onChange={(e) => setDeliveryEmail(e.target.value)}
                    />
                  )}
                  <Button
                    type='button'
                    variant='outline'
                    onClick={sendEmailCode}
                    disabled={
                      sending ||
                      !(identifier.includes('@') || deliveryEmail.includes('@'))
                    }
                  >
                    {t('factorRecovery.send')}
                  </Button>
                </div>
              )}
              {method !== 'none' && (
                <div className='space-y-1.5'>
                  <Label htmlFor='admin-totp'>{t('auth.twoFactorCode')}</Label>
                  <Input
                    id='admin-totp'
                    value={totpCode}
                    onChange={(e) => setTotpCode(e.target.value)}
                    autoComplete='one-time-code'
                    inputMode='numeric'
                  />
                </div>
              )}
            </CardContent>
            <CardFooter className='flex flex-col gap-3 pt-4'>
              <Button
                type='submit'
                className='w-full'
                disabled={loading}
                data-testid='console-login-submit'
              >
                {loading ? t('auth.signingIn') : t('auth.signInButton')}
              </Button>
              {bootstrapped !== true && (
                <Link
                  to='/bootstrap'
                  className='text-xs text-muted-foreground underline-offset-4 hover:text-primary hover:underline'
                  data-testid='go-to-bootstrap-link'
                >
                  {t('auth.goToBootstrap')}
                </Link>
              )}
            </CardFooter>
          </form>
        )}
        <SiteFooter />
      </Card>
    </div>
  )
}
