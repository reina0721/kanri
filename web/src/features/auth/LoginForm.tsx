import { SiteFooter } from '@/components/SiteFooter'
import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import DesignToggle from '@/features/designtoggle/DesignToggle'
import * as authAPI from '@/lib/api/auth'
import { resolveApiUrl } from '@/lib/api/client'
import { FactorEnrollment } from './FactorEnrollment'
import { KanriApiError } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import {
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
  shouldWarnInsecureHttpSession,
} from '@/lib/sessionTransport'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { BookOpenCheck, CheckCircle2, Loader2, Mail, ShieldAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'

function safeRedirectPath(raw: string | null | undefined): string {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//')) return '/'
  return raw
}

export default function LoginForm() {
  const { t } = useTranslation('kanri')
  const [searchParams] = useSearchParams()
  const location = useLocation()
  const navigate = useNavigate()

  const profile = useSessionStore((s) => s.profile)
  const sessionCookieSecure = useSessionStore((s) => s.sessionCookieSecure)
  const refreshMe = useSessionStore((s) => s.refreshMe)
  const siteConfig = useSiteConfigStore((s) => s.config)

  const [enrollmentToken, setEnrollmentToken] = useState('')
  const [authTab, setAuthTab] = useState<'password' | 'magic'>('password')
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [twoFactorMethod, setTwoFactorMethod] = useState<'none' | 'totp' | 'email'>('none')
  const [totpCode, setTotpCode] = useState('')
  const [deliveryEmail, setDeliveryEmail] = useState('')
  const [emailCode, setEmailCode] = useState('')
  const [sendingCode, setSendingCode] = useState(false)
  const [cooldown, setCooldown] = useState(0)
  const [loading, setLoading] = useState(false)

  const [magicEmail, setMagicEmail] = useState('')
  const [magicSending, setMagicSending] = useState(false)
  const [magicSent, setMagicSent] = useState(false)

  const redirectTo = safeRedirectPath(
    (location.state as { redirectTo?: string } | null)?.redirectTo ||
      searchParams.get('redirect'),
  )

  useEffect(() => {
    if (cooldown <= 0) return
    const timer = window.setInterval(() => {
      setCooldown((c) => (c > 0 ? c - 1 : 0))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [cooldown])

  if (profile) {
    return <Navigate to={redirectTo} replace />
  }

  const brandName = siteConfig.siteName?.trim() || t('brand')
  const allowMagicLink = siteConfig.auth.allowMagicLinkLogin
  const allowRegistration = Boolean(
    siteConfig.auth.registrationMode && siteConfig.auth.registrationMode !== 'closed',
  )
  const allowPasswordReset = Boolean(siteConfig.auth.allowPasswordReset)

  const checkEmail2FA = async (rawValue: string) => {
    const email = rawValue.trim()
    if (!email.includes('@')) return
    try {
      const status = await authAPI.get2FAStatusByEmail(email)
      if (status.enabled && (status.method === 'totp' || status.method === 'email')) {
        setTwoFactorMethod(status.method)
      }
    } catch {
      // Ignore lookup failures; login endpoint will signal if 2FA is needed
    }
  }

  const handleSendEmailCode = async () => {
    const email = (identifier.includes('@') ? identifier : deliveryEmail).trim()
    if (!email.includes('@')) {
      toast.error(t('auth.magicLinkPlaceholder'))
      return
    }
    setSendingCode(true)
    try {
      const result = await authAPI.sendEmailVerificationCode({ email, purpose: 'login' })
      setCooldown(result.cooldownSeconds ?? 0)
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSendingCode(false)
    }
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setLoading(true)
    let loggedIn = false
    try {
      const trimmed = identifier.trim()
      const isEmail = trimmed.includes('@')
      await authAPI.login({
        ...(isEmail ? { email: trimmed } : { identifier: trimmed }),
        password,
        ...(twoFactorMethod === 'totp' && totpCode.trim()
          ? { totpCode: totpCode.trim() }
          : {}),
        ...(twoFactorMethod === 'email' && emailCode.trim()
          ? { verificationCode: emailCode.trim() }
          : {}),
      })
      loggedIn = true
      await refreshMe()
      navigate(redirectTo, { replace: true })
    } catch (err) {
      if (loggedIn && isSessionCookieRejectedError(err)) {
        toast.error(
          t(
            isBrowserInsecureForSecureCookie()
              ? 'auth.sessionCookieRejectedInsecureHttp'
              : 'auth.sessionCookieRejected',
          ),
        )
        return
      }
      if (err instanceof KanriApiError && err.code === 'accounts.mfa_enrollment_required' && typeof err.params?.enrollmentToken === 'string') {
        setEnrollmentToken(err.params.enrollmentToken)
        setPassword('')
        return
      }
      const mapped = mapApiError(err, t('auth.loginFailed'))
      const codeLower = (mapped.code || '').toLowerCase()
      if (codeLower.includes('email_code') || codeLower.includes('verification_code')) {
        setTwoFactorMethod('email')
      } else if (codeLower.includes('totp') || codeLower.includes('2fa')) {
        if (identifier.includes('@')) {
          try {
            const st = await authAPI.get2FAStatusByEmail(identifier.trim())
            setTwoFactorMethod(st.method === 'email' ? 'email' : 'totp')
          } catch {
            setTwoFactorMethod('totp')
          }
        } else {
          setTwoFactorMethod('totp')
        }
      }
      toast.error(mapped.message)
    } finally {
      setLoading(false)
    }
  }

  const handleMagicLinkSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    const email = magicEmail.trim()
    if (!email) return
    setMagicSending(true)
    try {
      await authAPI.requestMagicLink(email)
      setMagicSent(true)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setMagicSending(false)
    }
  }

  return (
    <div className="relative flex min-h-screen w-full flex-col items-center justify-center bg-background p-4">
      <div className="absolute right-4 top-4 flex items-center gap-2">
        <LanguageSwitcher persistRemote={false} />
        <DesignToggle />
      </div>

      <div className="w-full max-w-md space-y-5 rounded-2xl border bg-card p-8 shadow-sm">
        <div className="space-y-2 text-center">
          {siteConfig.logoUrl ? (
            <img
              src={resolveApiUrl(siteConfig.logoUrl)}
              alt={brandName}
              className="mx-auto h-12 w-12 rounded-xl object-contain"
            />
          ) : (
            <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-xl bg-primary/10 text-primary">
              <BookOpenCheck className="size-6" />
            </div>
          )}
          <h1 className="text-2xl font-semibold tracking-tight">
            {t('auth.title', { brand: brandName })}
          </h1>
          <p className="text-muted-foreground text-sm">
            {siteConfig.siteTagline?.trim() || t('auth.subtitle')}
          </p>
        </div>

        {shouldWarnInsecureHttpSession(sessionCookieSecure) && (
          <div
            role="alert"
            data-testid="insecure-http-session-alert"
            className="flex items-start gap-2.5 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-left text-xs text-destructive"
          >
            <ShieldAlert className="mt-0.5 size-4 shrink-0" />
            <div className="space-y-1">
              <p className="font-medium">{t('auth.insecureHttpBannerTitle')}</p>
              <p className="leading-relaxed opacity-90">{t('auth.insecureHttpBannerDesc')}</p>
            </div>
          </div>
        )}

        {enrollmentToken ? (
          <section className="space-y-3">
            <h2>{t('factorRecovery.required')}</h2>
            <FactorEnrollment emailAvailable={siteConfig.auth.mailDeliveryEnabled} enrollmentToken={enrollmentToken}
              onComplete={method => { setEnrollmentToken(''); setTwoFactorMethod(method); toast.success(t('factorRecovery.signInAgain')) }} />
            <Button type="button" variant="ghost" onClick={() => setEnrollmentToken('')}>{t('common.cancel')}</Button>
          </section>
        ) : <Tabs
          value={allowMagicLink ? authTab : 'password'}
          onValueChange={(v) => {
            setAuthTab(v as 'password' | 'magic')
            setMagicSent(false)
          }}
        >
          {allowMagicLink && (
            <TabsList className="grid w-full grid-cols-2 mb-4">
              <TabsTrigger value="password">{t('auth.passwordTab')}</TabsTrigger>
              <TabsTrigger value="magic">{t('auth.magicLinkTab')}</TabsTrigger>
            </TabsList>
          )}

          <TabsContent value="password">
            <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
              <div className="space-y-3">
                <Input
                  type="text"
                  placeholder={t('auth.identifierPlaceholder')}
                  value={identifier}
                  onChange={(e) => setIdentifier(e.target.value)}
                  onBlur={() => void checkEmail2FA(identifier)}
                  required
                  autoComplete="username"
                  autoFocus
                  data-testid="login-identifier"
                />

                <Input
                  type="password"
                  placeholder={t('auth.passwordPlaceholder')}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  autoComplete="current-password"
                  data-testid="login-password"
                />

                {twoFactorMethod === 'totp' && (
                  <div className="space-y-1.5">
                    <p className="text-xs text-muted-foreground">
                      {t('auth.twoFactorTotpHint')}
                    </p>
                    <Input
                      type="text"
                      inputMode="numeric"
                      placeholder={t('auth.totpPlaceholder')}
                      value={totpCode}
                      onChange={(e) => setTotpCode(e.target.value)}
                      autoComplete="one-time-code"
                      data-testid="login-totp"
                    />
                  </div>
                )}

                {twoFactorMethod === 'email' && (
                  <div className="space-y-2 rounded-lg border border-border/70 bg-muted/30 p-3">
                    <p className="text-xs text-muted-foreground">
                      {t('auth.twoFactorEmailHint')}
                    </p>
                    {!identifier.includes('@') && <Input type="email" aria-label={t('auth.magicLinkPlaceholder')} placeholder={t('auth.magicLinkPlaceholder')} value={deliveryEmail} onChange={e => setDeliveryEmail(e.target.value)} />}
                    <div className="flex gap-2">
                      <Input
                        type="text"
                        inputMode="numeric"
                        placeholder={t('auth.emailCodePlaceholder')}
                        value={emailCode}
                        onChange={(e) => setEmailCode(e.target.value)}
                        autoComplete="one-time-code"
                        data-testid="login-email-code"
                      />
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="shrink-0"
                        disabled={sendingCode || cooldown > 0}
                        onClick={() => void handleSendEmailCode()}
                      >
                        {sendingCode && <Loader2 className="size-3.5 animate-spin mr-1" />}
                        {cooldown > 0
                          ? t('auth.resendIn', { seconds: cooldown })
                          : t('auth.sendEmailCode')}
                      </Button>
                    </div>
                  </div>
                )}
              </div>

              <Button
                type="submit"
                className="w-full"
                disabled={loading}
                data-testid="login-submit"
              >
                {loading ? t('auth.loggingIn') : t('auth.loginButton')}
              </Button>
            </form>
          </TabsContent>

          {allowMagicLink && (
            <TabsContent value="magic">
              {magicSent ? (
                <div className="space-y-3 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-4 text-center">
                  <CheckCircle2 className="mx-auto size-7 text-emerald-600 dark:text-emerald-400" />
                  <p className="text-sm text-foreground">{t('auth.magicLinkSent')}</p>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setMagicSent(false)}
                  >
                    {t('auth.backToLogin')}
                  </Button>
                </div>
              ) : (
                <form onSubmit={(e) => void handleMagicLinkSubmit(e)} className="space-y-4">
                  <Input
                    type="email"
                    placeholder={t('auth.magicLinkPlaceholder')}
                    value={magicEmail}
                    onChange={(e) => setMagicEmail(e.target.value)}
                    required
                    autoComplete="email"
                    data-testid="login-magic-email"
                  />
                  <Button
                    type="submit"
                    className="w-full gap-2"
                    disabled={magicSending}
                    data-testid="login-magic-submit"
                  >
                    {magicSending ? (
                      <Loader2 className="size-4 animate-spin" />
                    ) : (
                      <Mail className="size-4" />
                    )}
                    {t('auth.sendMagicLink')}
                  </Button>
                </form>
              )}
            </TabsContent>
          )}
        </Tabs>}

        {!enrollmentToken && (allowRegistration || allowPasswordReset) && (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-4 text-xs">
            {allowPasswordReset ? (
              <Link
                to="/forgot-password"
                className="text-muted-foreground hover:text-primary hover:underline"
                data-testid="login-forgot-password-link"
              >
                {t('auth.forgotPasswordLink')}
              </Link>
            ) : (
              <span />
            )}
            {allowRegistration && (
              <Link
                to="/register"
                className="font-medium text-primary hover:underline"
                data-testid="login-register-link"
              >
                {t('auth.createAccountLink')}
              </Link>
            )}
          </div>
        )}
      </div>
      <SiteFooter />
    </div>
  )
}
