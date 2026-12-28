import { Suspense, useEffect, useState, type FormEvent } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  Building2,
  CheckCircle2,
  Fingerprint,
  KeyRound,
  Loader2,
  Mail,
  ShieldAlert,
} from 'lucide-react'
import { toast } from 'sonner'
import { Link, useAppRouter as useRouter, useSearchParams } from '@/lib/navigation'
import { useBootstrap } from '@/providers/AppProviders'
import {
  authAPI,
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
  KanriApiError,
  mapApiError,
  shouldWarnInsecureHttpSession,
} from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  isPasswordPolicySatisfied,
  PasswordPolicyChecklist,
} from '@/components/PasswordPolicyChecklist'
import { FactorEnrollment } from '@/components/FactorEnrollment'

const AUTH_ROUTE_PREFIXES = ['/login', '/register', '/forgot-password', '/auth/magic-link']

function safeRedirectPath(raw: string | null | undefined): string {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//') || raw.includes('\\')) return '/'
  try {
    const parsed = new URL(raw, 'http://localhost')
    if (parsed.origin !== 'http://localhost') return '/'
    const normalizedPath = parsed.pathname.replace(/\/+$/, '') || '/'
    if (
      AUTH_ROUTE_PREFIXES.some(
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

function LoginFormInner() {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const searchParams = useSearchParams()
  const { initialized, session, setup, siteConfig, refreshBootstrap } = useBootstrap()

  const redirectTo = safeRedirectPath(searchParams.get('redirect'))

  const [authTab, setAuthTab] = useState<'password' | 'magic' | 'ldap'>('password')
  const [showFallbackForm, setShowFallbackForm] = useState(false)

  // Password login state
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [twoFactorMethod, setTwoFactorMethod] = useState<'none' | 'totp' | 'email'>('none')
  const [totpCode, setTotpCode] = useState('')
  const [deliveryEmail, setDeliveryEmail] = useState('')
  const [emailCode, setEmailCode] = useState('')
  const [sendingCode, setSendingCode] = useState(false)
  const [cooldown, setCooldown] = useState(0)
  const [loading, setLoading] = useState(false)

  // Forced password change state
  const [pwdChangeToken, setPwdChangeToken] = useState('')
  const [forceNewPassword, setForceNewPassword] = useState('')
  const [forceConfirmPassword, setForceConfirmPassword] = useState('')
  const [changingPassword, setChangingPassword] = useState(false)

  // Forced MFA enrollment state
  const [enrollmentToken, setEnrollmentToken] = useState('')

  // Magic link state
  const [magicEmail, setMagicEmail] = useState('')
  const [magicSending, setMagicSending] = useState(false)
  const [magicSent, setMagicSent] = useState(false)

  // LDAP & Passkey state
  const [ldapUsername, setLdapUsername] = useState('')
  const [ldapPassword, setLdapPassword] = useState('')
  const [ldapLoading, setLdapLoading] = useState(false)
  const [passkeyLoading, setPasskeyLoading] = useState(false)
  const [passkeySupported, setPasskeySupported] = useState(false)

  useEffect(() => {
    setPasskeySupported(authAPI.isPasskeySupported())
  }, [])

  useEffect(() => {
    if (initialized && session.authenticated) {
      router.replace(redirectTo)
    }
  }, [initialized, session.authenticated, redirectTo, router])

  useEffect(() => {
    if (cooldown <= 0) return
    const timer = window.setInterval(() => {
      setCooldown((c) => (c > 0 ? c - 1 : 0))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [cooldown])

  const brandName = siteConfig.siteName?.trim() || t('brand')
  const allowMagicLink = Boolean(siteConfig.auth.allowMagicLinkLogin)
  const allowRegistration = Boolean(
    siteConfig.auth.registrationMode && siteConfig.auth.registrationMode !== 'closed',
  )
  const allowPasswordReset = Boolean(siteConfig.auth.allowPasswordReset)
  const ssoEnabled = Boolean(siteConfig.auth.ssoEnabled)
  const forceSsoLogin = Boolean(ssoEnabled && siteConfig.auth.forceSsoLogin)
  const ldapEnabled = Boolean(ssoEnabled && siteConfig.auth.ldapEnabled)
  const ssoProviders = (siteConfig.auth.ssoProviders ?? []).filter((p) => p.kind !== 'ldap')
  const passkeysEnabled = Boolean(siteConfig.auth.passkeysEnabled)
  const sessionCookieSecure = setup?.sessionCookieSecure ?? false
  const insecureHttpWarning = shouldWarnInsecureHttpSession(sessionCookieSecure)

  const checkEmail2FA = async (rawValue: string) => {
    const email = rawValue.trim()
    if (!email.includes('@')) return
    try {
      const status = await authAPI.get2FAStatusByEmail(email)
      if (status.enabled && (status.method === 'totp' || status.method === 'email')) {
        setTwoFactorMethod(status.method)
      }
    } catch {
      // Login endpoint will enforce 2FA if required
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
      const res = await authAPI.sendEmailVerificationCode({ email, purpose: 'login' })
      setCooldown(res.cooldownSeconds ?? 60)
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSendingCode(false)
    }
  }

  const handlePasswordSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!identifier.trim() || !password) return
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
      const snap = await refreshBootstrap()
      if (!snap?.session?.authenticated) {
        toast.error(
          t(
            isBrowserInsecureForSecureCookie()
              ? 'auth.sessionCookieRejectedInsecureHttp'
              : 'auth.sessionCookieRejected',
          ),
        )
        return
      }
      router.replace(redirectTo)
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
      if (
        err instanceof KanriApiError &&
        err.code === 'accounts.mfa_enrollment_required' &&
        typeof err.params?.enrollmentToken === 'string'
      ) {
        setEnrollmentToken(err.params.enrollmentToken)
        setPassword('')
        return
      }
      if (
        err instanceof KanriApiError &&
        err.code === 'accounts.password_change_required' &&
        typeof err.params?.changeToken === 'string'
      ) {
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

  const handleForcedPasswordSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!pwdChangeToken) return
    if (forceNewPassword !== forceConfirmPassword) {
      toast.error(t('auth.passwordMismatch'))
      return
    }
    if (!isPasswordPolicySatisfied(forceNewPassword, siteConfig.auth)) {
      toast.error(t('errors.passwordPolicyFailed'))
      return
    }
    setChangingPassword(true)
    try {
      await authAPI.completeForcedPasswordChange({
        changeToken: pwdChangeToken,
        newPassword: forceNewPassword,
      })
      toast.success(t('auth.resetPasswordSuccess'))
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

  const handleMagicLinkSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!magicEmail.trim()) return
    setMagicSending(true)
    try {
      await authAPI.requestMagicLink(magicEmail.trim())
      setMagicSent(true)
      toast.success(t('auth.magicLinkSent'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setMagicSending(false)
    }
  }

  const handleLdapSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setLdapLoading(true)
    try {
      await authAPI.loginWithLdap({
        username: ldapUsername.trim(),
        password: ldapPassword,
      })
      await refreshBootstrap()
      router.replace(redirectTo)
    } catch (err) {
      toast.error(mapApiError(err, t('auth.loginFailed')).message)
    } finally {
      setLdapLoading(false)
    }
  }

  const handlePasskeyLogin = async () => {
    setPasskeyLoading(true)
    try {
      await authAPI.loginWithPasskey(identifier.includes('@') ? identifier.trim() : undefined)
      await refreshBootstrap()
      router.replace(redirectTo)
    } catch (err) {
      toast.error(mapApiError(err, t('passkeys.loginFailed')).message)
    } finally {
      setPasskeyLoading(false)
    }
  }

  // Inline Forced Password Rotation View
  if (pwdChangeToken) {
    const policyOk = isPasswordPolicySatisfied(forceNewPassword, siteConfig.auth)
    const matches = forceNewPassword.length > 0 && forceNewPassword === forceConfirmPassword
    return (
      <Card data-testid="forced-password-change-card">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <KeyRound className="size-5 text-primary" />
            <span>{t('errors.passwordChangeRequired')}</span>
          </CardTitle>
          <CardDescription>{t('auth.forgotPasswordSubtitle')}</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={(e) => void handleForcedPasswordSubmit(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="force-new-pwd">{t('settings.newPassword')}</Label>
              <Input
                id="force-new-pwd"
                type="password"
                autoComplete="new-password"
                value={forceNewPassword}
                onChange={(e) => setForceNewPassword(e.target.value)}
                required
                data-testid="force-new-password-input"
              />
              <PasswordPolicyChecklist password={forceNewPassword} authCfg={siteConfig.auth} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="force-confirm-pwd">{t('auth.confirmPasswordLabel')}</Label>
              <Input
                id="force-confirm-pwd"
                type="password"
                autoComplete="new-password"
                value={forceConfirmPassword}
                onChange={(e) => setForceConfirmPassword(e.target.value)}
                required
                data-testid="force-confirm-password-input"
              />
              {forceConfirmPassword.length > 0 && !matches && (
                <p className="text-xs text-destructive">{t('auth.passwordMismatch')}</p>
              )}
            </div>
            <div className="flex gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => setPwdChangeToken('')}
                disabled={changingPassword}
              >
                {t('common.cancel')}
              </Button>
              <Button
                type="submit"
                className="flex-1"
                disabled={changingPassword || !policyOk || !matches}
                data-testid="force-password-submit-btn"
              >
                {changingPassword && <Loader2 className="size-4 animate-spin" />}
                {t('common.save')}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    )
  }

  // Inline Forced MFA Enrollment View
  if (enrollmentToken) {
    return (
      <Card data-testid="forced-mfa-enrollment-card">
        <CardHeader>
          <CardTitle>{t('factorRecovery.required')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <FactorEnrollment
            enrollmentToken={enrollmentToken}
            emailAvailable={Boolean(siteConfig.auth.mailDeliveryEnabled)}
            onComplete={() => {
              setEnrollmentToken('')
              toast.success(t('factorRecovery.signInAgain'))
            }}
          />
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setEnrollmentToken('')}
          >
            {t('auth.backToLogin')}
          </Button>
        </CardContent>
      </Card>
    )
  }

  const showMultiTabs = allowMagicLink || ldapEnabled

  return (
    <Card className="shadow-sm" data-testid="login-card">
      <CardHeader className="space-y-1 text-center">
        <CardTitle className="text-xl">{t('auth.title', { brand: brandName })}</CardTitle>
        <CardDescription>{t('auth.subtitle')}</CardDescription>
      </CardHeader>

      <CardContent className="space-y-5">
        {insecureHttpWarning && (
          <div className="flex items-start gap-2.5 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-800 dark:text-amber-300">
            <ShieldAlert className="mt-0.5 size-4 shrink-0" />
            <div className="space-y-1">
              <p className="font-medium">{t('auth.insecureHttpBannerTitle')}</p>
              <p className="opacity-90">{t('auth.insecureHttpBannerDesc')}</p>
            </div>
          </div>
        )}

        {/* SSO Providers */}
        {ssoEnabled && ssoProviders.length > 0 && (
          <div className="space-y-2">
            {ssoProviders.map((prov) => (
              <Button key={prov.providerId} variant="outline" className="w-full" asChild>
                <a href={authAPI.buildSsoStartUrl(prov.providerId, redirectTo)}>
                  <Building2 className="size-4 text-primary" />
                  <span>{prov.buttonText || prov.name}</span>
                </a>
              </Button>
            ))}
            {forceSsoLogin && !showFallbackForm && (
              <div className="pt-1 text-center">
                <button
                  type="button"
                  onClick={() => setShowFallbackForm(true)}
                  className="text-xs text-muted-foreground underline-offset-4 hover:underline"
                >
                  {t('auth.passwordTab')}
                </button>
              </div>
            )}
          </div>
        )}

        {(!forceSsoLogin || showFallbackForm) && (
          <>
            {showMultiTabs ? (
              <Tabs
                value={authTab}
                onValueChange={(v) => setAuthTab(v as 'password' | 'magic' | 'ldap')}
              >
                <TabsList
                  className="grid w-full"
                  style={{
                    gridTemplateColumns: `repeat(${1 + (allowMagicLink ? 1 : 0) + (ldapEnabled ? 1 : 0)}, minmax(0, 1fr))`,
                  }}
                >
                  <TabsTrigger value="password">{t('auth.passwordTab')}</TabsTrigger>
                  {allowMagicLink && <TabsTrigger value="magic">{t('auth.magicLinkTab')}</TabsTrigger>}
                  {ldapEnabled && <TabsTrigger value="ldap">LDAP</TabsTrigger>}
                </TabsList>

                <TabsContent value="password">
                  <PasswordLoginFields
                    identifier={identifier}
                    setIdentifier={setIdentifier}
                    password={password}
                    setPassword={setPassword}
                    twoFactorMethod={twoFactorMethod}
                    totpCode={totpCode}
                    setTotpCode={setTotpCode}
                    deliveryEmail={deliveryEmail}
                    setDeliveryEmail={setDeliveryEmail}
                    emailCode={emailCode}
                    setEmailCode={setEmailCode}
                    sendingCode={sendingCode}
                    cooldown={cooldown}
                    loading={loading}
                    onBlurIdentifier={() => void checkEmail2FA(identifier)}
                    onSendEmailCode={() => void handleSendEmailCode()}
                    onSubmit={handlePasswordSubmit}
                  />
                </TabsContent>

                {allowMagicLink && (
                  <TabsContent value="magic">
                    {magicSent ? (
                      <div className="space-y-3 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-4 text-center text-sm">
                        <CheckCircle2 className="mx-auto size-7 text-emerald-600 dark:text-emerald-400" />
                        <p>{t('auth.magicLinkSent')}</p>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          onClick={() => setMagicSent(false)}
                        >
                          {t('common.back')}
                        </Button>
                      </div>
                    ) : (
                      <form onSubmit={(e) => void handleMagicLinkSubmit(e)} className="space-y-4">
                        <div className="space-y-1.5">
                          <Label htmlFor="magic-email">{t('auth.emailLabel')}</Label>
                          <Input
                            id="magic-email"
                            type="email"
                            value={magicEmail}
                            onChange={(e) => setMagicEmail(e.target.value)}
                            placeholder={t('auth.magicLinkPlaceholder')}
                            required
                            autoComplete="email"
                          />
                        </div>
                        <Button type="submit" className="w-full" disabled={magicSending}>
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
                      <div className="space-y-1.5">
                        <Label htmlFor="ldap-user">{t('auth.identifierPlaceholder')}</Label>
                        <Input
                          id="ldap-user"
                          value={ldapUsername}
                          onChange={(e) => setLdapUsername(e.target.value)}
                          required
                          autoComplete="username"
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor="ldap-pass">{t('auth.passwordPlaceholder')}</Label>
                        <Input
                          id="ldap-pass"
                          type="password"
                          value={ldapPassword}
                          onChange={(e) => setLdapPassword(e.target.value)}
                          required
                          autoComplete="current-password"
                        />
                      </div>
                      <Button type="submit" className="w-full" disabled={ldapLoading}>
                        {ldapLoading && <Loader2 className="size-4 animate-spin" />}
                        {t('auth.loginButton')}
                      </Button>
                    </form>
                  </TabsContent>
                )}
              </Tabs>
            ) : (
              <PasswordLoginFields
                identifier={identifier}
                setIdentifier={setIdentifier}
                password={password}
                setPassword={setPassword}
                twoFactorMethod={twoFactorMethod}
                totpCode={totpCode}
                setTotpCode={setTotpCode}
                deliveryEmail={deliveryEmail}
                setDeliveryEmail={setDeliveryEmail}
                emailCode={emailCode}
                setEmailCode={setEmailCode}
                sendingCode={sendingCode}
                cooldown={cooldown}
                loading={loading}
                onBlurIdentifier={() => void checkEmail2FA(identifier)}
                onSendEmailCode={() => void handleSendEmailCode()}
                onSubmit={handlePasswordSubmit}
              />
            )}

            {passkeysEnabled && passkeySupported && (
              <Button
                type="button"
                variant="outline"
                className="w-full"
                disabled={passkeyLoading || loading}
                onClick={() => void handlePasskeyLogin()}
                data-testid="passkey-login-btn"
              >
                {passkeyLoading ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : (
                  <Fingerprint className="size-4 text-primary" />
                )}
                <span>{t('passkeys.signInButton')}</span>
              </Button>
            )}
          </>
        )}

        {(allowPasswordReset || allowRegistration) && (
          <div className="flex items-center justify-between border-t pt-4 text-xs text-muted-foreground">
            {allowPasswordReset ? (
              <Link href="/forgot-password" className="text-primary hover:underline">
                {t('auth.forgotPasswordLink')}
              </Link>
            ) : (
              <span />
            )}
            {allowRegistration && (
              <Link href="/register" className="text-primary hover:underline">
                {t('auth.createAccountLink')}
              </Link>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function PasswordLoginFields(props: {
  identifier: string
  setIdentifier: (v: string) => void
  password: string
  setPassword: (v: string) => void
  twoFactorMethod: 'none' | 'totp' | 'email'
  totpCode: string
  setTotpCode: (v: string) => void
  deliveryEmail: string
  setDeliveryEmail: (v: string) => void
  emailCode: string
  setEmailCode: (v: string) => void
  sendingCode: boolean
  cooldown: number
  loading: boolean
  onBlurIdentifier: () => void
  onSendEmailCode: () => void
  onSubmit: (e: FormEvent) => Promise<void>
}) {
  const { t } = useTranslation('kanri')

  return (
    <form onSubmit={(e) => void props.onSubmit(e)} className="space-y-4" data-testid="login-form">
      <div className="space-y-1.5">
        <Label htmlFor="login-identifier">{t('auth.identifierPlaceholder')}</Label>
        <Input
          id="login-identifier"
          value={props.identifier}
          onChange={(e) => props.setIdentifier(e.target.value)}
          onBlur={props.onBlurIdentifier}
          placeholder={t('auth.identifierPlaceholder')}
          autoComplete="username"
          required
          data-testid="login-identifier-input"
        />
      </div>

      <div className="space-y-1.5">
        <Label htmlFor="login-password">{t('auth.passwordPlaceholder')}</Label>
        <Input
          id="login-password"
          type="password"
          value={props.password}
          onChange={(e) => props.setPassword(e.target.value)}
          placeholder={t('auth.passwordPlaceholder')}
          autoComplete="current-password"
          required
          data-testid="login-password-input"
        />
      </div>

      {props.twoFactorMethod === 'totp' && (
        <div className="space-y-1.5 rounded-lg border bg-muted/30 p-3">
          <p className="text-xs text-muted-foreground">{t('auth.twoFactorTotpHint')}</p>
          <Input
            value={props.totpCode}
            onChange={(e) => props.setTotpCode(e.target.value)}
            placeholder={t('auth.totpPlaceholder')}
            inputMode="numeric"
            autoComplete="one-time-code"
            required
          />
        </div>
      )}

      {props.twoFactorMethod === 'email' && (
        <div className="space-y-2 rounded-lg border bg-muted/30 p-3">
          <p className="text-xs text-muted-foreground">{t('auth.twoFactorEmailHint')}</p>
          {!props.identifier.includes('@') && (
            <Input
              type="email"
              value={props.deliveryEmail}
              onChange={(e) => props.setDeliveryEmail(e.target.value)}
              placeholder={t('auth.magicLinkPlaceholder')}
              required
            />
          )}
          <div className="flex gap-2">
            <Input
              value={props.emailCode}
              onChange={(e) => props.setEmailCode(e.target.value)}
              placeholder={t('auth.emailCodePlaceholder')}
              inputMode="numeric"
              autoComplete="one-time-code"
              required
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="shrink-0"
              disabled={props.sendingCode || props.cooldown > 0}
              onClick={props.onSendEmailCode}
            >
              {props.sendingCode && <Loader2 className="size-3.5 animate-spin" />}
              {props.cooldown > 0
                ? t('auth.resendIn', { seconds: props.cooldown })
                : t('auth.sendEmailCode')}
            </Button>
          </div>
        </div>
      )}

      <Button type="submit" className="w-full" disabled={props.loading} data-testid="login-submit-btn">
        {props.loading && <Loader2 className="size-4 animate-spin" />}
        {props.loading ? t('auth.loggingIn') : t('auth.loginButton')}
      </Button>
    </form>
  )
}

function LoginPage() {
  return (
    <Suspense fallback={<div className="h-96 animate-pulse rounded-xl border bg-card" />}>
      <LoginFormInner />
    </Suspense>
  )
}

export const Route = createFileRoute('/_auth/login')({
  component: LoginPage,
})
