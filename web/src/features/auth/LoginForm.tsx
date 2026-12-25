import { SiteFooter } from '@/components/SiteFooter'
import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kanri/design-system/office'
import DesignToggle from '@/features/designtoggle/DesignToggle'
import * as authAPI from '@/lib/api/auth'
import { resolveApiUrl } from '@/lib/api/client'
import * as passkeysAPI from '@/lib/api/passkeys'
import { FactorEnrollment } from './FactorEnrollment'
import { isPasswordPolicySatisfied } from './passwordPolicy'
import { PasswordPolicyChecklist } from './PasswordPolicyChecklist'
import { KanriApiError } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import {
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
  shouldWarnInsecureHttpSession,
} from '@/lib/sessionTransport'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { BookOpenCheck, Building2, CheckCircle2, Fingerprint, Loader2, Mail, ShieldAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'

const WEB_AUTH_ROUTE_PREFIXES = ['/login', '/register', '/forgot-password', '/reset-password']

function safeRedirectPath(raw: string | null | undefined): string {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//') || raw.includes('\\')) return '/'
  try {
    const parsed = new URL(raw, 'http://localhost')
    if (parsed.origin !== 'http://localhost') return '/'
    const normalizedPath = parsed.pathname.replace(/\/+$/, '') || '/'
    if (
      WEB_AUTH_ROUTE_PREFIXES.some(
        (prefix) => normalizedPath === prefix || normalizedPath.startsWith(`${prefix}/`),
      )
    ) {
      return '/'
    }
    return `${parsed.pathname}${parsed.search}${parsed.hash}`
  } catch {
    return '/'
  }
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
  const [pwdChangeToken, setPwdChangeToken] = useState('')
  const [forceNewPassword, setForceNewPassword] = useState('')
  const [forceConfirmPassword, setForceConfirmPassword] = useState('')
  const [changingPassword, setChangingPassword] = useState(false)
  const [authTab, setAuthTab] = useState<'password' | 'magic' | 'ldap'>('password')
  const [showFallbackForm, setShowFallbackForm] = useState(false)
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [ldapUsername, setLdapUsername] = useState('')
  const [ldapPassword, setLdapPassword] = useState('')
  const [ldapLoading, setLdapLoading] = useState(false)
  const [passkeyLoading, setPasskeyLoading] = useState(false)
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
  const ssoEnabled = Boolean(siteConfig.auth.ssoEnabled)
  const forceSsoLogin = Boolean(ssoEnabled && siteConfig.auth.forceSsoLogin)
  const ldapEnabled = Boolean(ssoEnabled && siteConfig.auth.ldapEnabled)
  const ssoInteractiveProviders = (siteConfig.auth.ssoProviders ?? []).filter(
    (p) => p.kind !== 'ldap',
  )
  const passkeysEnabled = Boolean(siteConfig.auth.passkeysEnabled)

  const handlePasskeyLogin = async () => {
    setPasskeyLoading(true)
    try {
      await passkeysAPI.loginWithPasskey(identifier.includes('@') ? identifier.trim() : undefined)
      await refreshMe()
      navigate(redirectTo, { replace: true })
    } catch (err) {
      toast.error(mapApiError(err, t('passkeys.loginFailed')).message)
    } finally {
      setPasskeyLoading(false)
    }
  }

  const handleLdapSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setLdapLoading(true)
    try {
      await passkeysAPI.loginWithLdap({
        username: ldapUsername.trim(),
        password: ldapPassword,
      })
      await refreshMe()
      navigate(redirectTo, { replace: true })
    } catch (err) {
      toast.error(mapApiError(err, t('auth.loginFailed')).message)
    } finally {
      setLdapLoading(false)
    }
  }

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
      if (err instanceof KanriApiError && err.code === 'accounts.password_change_required' && typeof err.params?.changeToken === 'string') {
        setPwdChangeToken(err.params.changeToken)
        setPassword('')
        setForceNewPassword('')
        setForceConfirmPassword('')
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

  const handleForcedPasswordChange = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!isPasswordPolicySatisfied(forceNewPassword, siteConfig.auth)) {
      toast.error(t('errors.passwordPolicyFailed'))
      return
    }
    if (forceNewPassword !== forceConfirmPassword) {
      toast.error(t('auth.passwordChangeRequired.mismatch'))
      return
    }
    setChangingPassword(true)
    try {
      await authAPI.completeForcedPasswordChange({
        changeToken: pwdChangeToken,
        newPassword: forceNewPassword,
      })
      toast.success(t('auth.passwordChangeRequired.success'))
      setPwdChangeToken('')
      setForceNewPassword('')
      setForceConfirmPassword('')
      setPassword('')
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setChangingPassword(false)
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
        ) : pwdChangeToken ? (
          <form
            onSubmit={(e) => void handleForcedPasswordChange(e)}
            className="space-y-4"
            data-testid="web-force-pwd-change-form"
          >
            <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-800 dark:text-amber-300">
              <p className="font-semibold">{t('auth.passwordChangeRequired.title')}</p>
              <p className="mt-1 text-muted-foreground">{t('auth.passwordChangeRequired.desc')}</p>
            </div>
            <div className="space-y-1.5">
              <label htmlFor="web-force-new-pwd" className="text-sm font-medium">
                {t('auth.passwordChangeRequired.newPassword')}
              </label>
              <Input
                id="web-force-new-pwd"
                type="password"
                autoComplete="new-password"
                value={forceNewPassword}
                onChange={(e) => setForceNewPassword(e.target.value)}
                minLength={siteConfig.auth.passwordMinLength || 8}
                required
                autoFocus
                data-testid="web-force-new-password"
              />
              <PasswordPolicyChecklist password={forceNewPassword} />
            </div>
            <div className="space-y-1.5">
              <label htmlFor="web-force-confirm-pwd" className="text-sm font-medium">
                {t('auth.passwordChangeRequired.confirmPassword')}
              </label>
              <Input
                id="web-force-confirm-pwd"
                type="password"
                autoComplete="new-password"
                value={forceConfirmPassword}
                onChange={(e) => setForceConfirmPassword(e.target.value)}
                minLength={siteConfig.auth.passwordMinLength || 8}
                required
                data-testid="web-force-confirm-password"
              />
              {forceConfirmPassword.length > 0 && forceNewPassword !== forceConfirmPassword && (
                <p className="text-[11px] text-destructive">
                  {t('auth.passwordChangeRequired.mismatch')}
                </p>
              )}
            </div>
            <div className="flex flex-col gap-2">
              <Button
                type="submit"
                className="w-full"
                disabled={changingPassword}
                data-testid="web-force-pwd-submit"
              >
                {changingPassword && <Loader2 className="mr-2 size-4 animate-spin" />}
                {t('auth.passwordChangeRequired.submit')}
              </Button>
              <Button
                type="button"
                variant="ghost"
                onClick={() => {
                  setPwdChangeToken('')
                  setForceNewPassword('')
                  setForceConfirmPassword('')
                }}
              >
                {t('common.cancel')}
              </Button>
            </div>
          </form>
        ) : (
          <div className="space-y-4">
            {/* Enterprise SSO & Passkey buttons */}
            {(ssoInteractiveProviders.length > 0 || passkeysEnabled) && (
              <div className="space-y-2" data-testid="login-federated-section">
                {ssoInteractiveProviders.map((provider) => (
                  <Button
                    key={provider.providerId}
                    type="button"
                    variant="outline"
                    className="w-full gap-2"
                    asChild
                    data-testid={`login-sso-${provider.providerId}`}
                  >
                    <a href={passkeysAPI.buildSsoStartUrl(provider.providerId, redirectTo)}>
                      <Building2 className="size-4" />
                      <span>{t('sso.signInWithProvider', { name: provider.name })}</span>
                    </a>
                  </Button>
                ))}
                {passkeysEnabled && passkeysAPI.isPasskeySupported() && (
                  <Button
                    type="button"
                    variant="outline"
                    className="w-full gap-2"
                    disabled={passkeyLoading}
                    onClick={() => void handlePasskeyLogin()}
                    data-testid="login-passkey-btn"
                  >
                    {passkeyLoading ? (
                      <Loader2 className="size-4 animate-spin" />
                    ) : (
                      <Fingerprint className="size-4" />
                    )}
                    <span>{t('passkeys.signInButton')}</span>
                  </Button>
                )}
              </div>
            )}

            {forceSsoLogin && !showFallbackForm ? (
              <div
                className="space-y-2 rounded-lg border bg-muted/30 p-3 text-center text-xs"
                data-testid="login-force-sso-banner"
              >
                <p className="text-muted-foreground">{t('sso.forceSsoNotice')}</p>
                <button
                  type="button"
                  onClick={() => setShowFallbackForm(true)}
                  className="text-primary hover:underline"
                  data-testid="login-show-fallback-btn"
                >
                  {t('sso.adminFallbackToggle')}
                </button>
              </div>
            ) : (
              <Tabs
                value={
                  authTab === 'magic' && !allowMagicLink
                    ? 'password'
                    : authTab === 'ldap' && !ldapEnabled
                      ? 'password'
                      : authTab
                }
                onValueChange={(v) => {
                  setAuthTab(v as 'password' | 'magic' | 'ldap')
                  setMagicSent(false)
                }}
              >
                {(allowMagicLink || ldapEnabled) && (
                  <TabsList
                    className={`grid w-full mb-4 ${
                      allowMagicLink && ldapEnabled ? 'grid-cols-3' : 'grid-cols-2'
                    }`}
                  >
                    <TabsTrigger value="password">{t('auth.passwordTab')}</TabsTrigger>
                    {allowMagicLink && (
                      <TabsTrigger value="magic">{t('auth.magicLinkTab')}</TabsTrigger>
                    )}
                    {ldapEnabled && (
                      <TabsTrigger value="ldap" data-testid="login-ldap-tab">
                        {t('sso.ldapTab')}
                      </TabsTrigger>
                    )}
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

          {ldapEnabled && (
            <TabsContent value="ldap">
              <form onSubmit={(e) => void handleLdapSubmit(e)} className="space-y-4">
                <div className="space-y-3">
                  <Input
                    type="text"
                    placeholder={t('sso.ldapUsernamePlaceholder')}
                    value={ldapUsername}
                    onChange={(e) => setLdapUsername(e.target.value)}
                    required
                    autoComplete="username"
                    data-testid="login-ldap-username"
                  />
                  <Input
                    type="password"
                    placeholder={t('auth.passwordPlaceholder')}
                    value={ldapPassword}
                    onChange={(e) => setLdapPassword(e.target.value)}
                    required
                    autoComplete="current-password"
                    data-testid="login-ldap-password"
                  />
                </div>
                <Button
                  type="submit"
                  className="w-full"
                  disabled={ldapLoading}
                  data-testid="login-ldap-submit"
                >
                  {ldapLoading ? t('auth.loggingIn') : t('sso.ldapSignInBtn')}
                </Button>
              </form>
            </TabsContent>
          )}
        </Tabs>
            )}
          </div>
        )}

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
