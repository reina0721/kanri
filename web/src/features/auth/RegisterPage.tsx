import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { SiteFooter } from '@/components/SiteFooter'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import DesignToggle from '@/features/designtoggle/DesignToggle'
import * as authAPI from '@/lib/api/auth'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import type { EntranceQuizQuestion } from '@/lib/api/types'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import {
  BookOpenCheck,
  CheckCircle2,
  ClipboardCheck,
  Loader2,
  Lock,
  XCircle,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate } from 'react-router'
import { toast } from 'sonner'

export default function RegisterPage() {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const profile = useSessionStore((s) => s.profile)
  const refreshMe = useSessionStore((s) => s.refreshMe)
  const siteConfig = useSiteConfigStore((s) => s.config)

  const [policyLoading, setPolicyLoading] = useState(true)
  const [mode, setMode] = useState<string>(siteConfig.auth.registrationMode || 'closed')

  // Quiz state (when mode === 'quiz_pass')
  const [quizQuestions, setQuizQuestions] = useState<EntranceQuizQuestion[]>([])
  const [quizAnswers, setQuizAnswers] = useState<Record<string, number>>({})
  const [quizSubmitting, setQuizSubmitting] = useState(false)
  const [quizPassToken, setQuizPassToken] = useState('')
  const [quizResult, setQuizResult] = useState<{ passed: boolean; score: number } | null>(null)

  // Form state
  const [email, setEmail] = useState('')
  const [emailAvail, setEmailAvail] = useState<boolean | null>(null)
  const [username, setUsername] = useState('')
  const [usernameAvail, setUsernameAvail] = useState<boolean | null>(null)
  const [nickname, setNickname] = useState('')
  const [invitationCode, setInvitationCode] = useState('')
  const [inviteAvail, setInviteAvail] = useState<boolean | null>(null)
  const [verificationCode, setVerificationCode] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [sendingCode, setSendingCode] = useState(false)
  const [cooldown, setCooldown] = useState(0)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    const ctrl = new AbortController()
    setPolicyLoading(true)
    authAPI
      .getRegistrationPolicy(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted && res?.mode) {
          setMode(res.mode)
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) {
          setMode(siteConfig.auth.registrationMode || 'closed')
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setPolicyLoading(false)
      })
    return () => ctrl.abort()
  }, [siteConfig.auth.registrationMode])

  useEffect(() => {
    if (mode !== 'quiz_pass' || quizPassToken) return
    const ctrl = new AbortController()
    authAPI
      .getEntranceQuiz(ctrl.signal)
      .then((qs) => {
        if (!ctrl.signal.aborted) setQuizQuestions(qs)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setQuizQuestions([])
      })
    return () => ctrl.abort()
  }, [mode, quizPassToken])

  useEffect(() => {
    if (cooldown <= 0) return
    const timer = window.setInterval(() => {
      setCooldown((c) => (c > 0 ? c - 1 : 0))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [cooldown])

  const passwordChecks = useMemo(() => {
    const authCfg = siteConfig.auth
    return [
      {
        ok: password.length >= (authCfg.passwordMinLength || 8),
        label: t('auth.passwordRuleMinLength', { min: authCfg.passwordMinLength || 8 }),
      },
      ...(authCfg.passwordRequireUppercase
        ? [{ ok: /[A-Z]/.test(password), label: t('auth.passwordRuleUpper') }]
        : []),
      ...(authCfg.passwordRequireLowercase
        ? [{ ok: /[a-z]/.test(password), label: t('auth.passwordRuleLower') }]
        : []),
      ...(authCfg.passwordRequireDigit
        ? [{ ok: /\d/.test(password), label: t('auth.passwordRuleDigit') }]
        : []),
      ...(authCfg.passwordRequireSymbol
        ? [{ ok: /[^A-Za-z0-9]/.test(password), label: t('auth.passwordRuleSymbol') }]
        : []),
    ]
  }, [password, siteConfig.auth, t])

  const passwordPolicySatisfied = passwordChecks.every((c) => c.ok)
  const passwordsMatch = password.length > 0 && password === confirmPassword

  if (profile) {
    return <Navigate to="/" replace />
  }

  const brandName = siteConfig.siteName?.trim() || t('brand')

  const checkEmail = async () => {
    const clean = email.trim()
    if (!clean.includes('@')) {
      setEmailAvail(null)
      return
    }
    try {
      const res = await authAPI.checkAccountAvailability({ email: clean })
      setEmailAvail(res.available)
    } catch {
      setEmailAvail(null)
    }
  }

  const checkUsername = async () => {
    const clean = username.trim()
    if (clean.length < 2) {
      setUsernameAvail(null)
      return
    }
    try {
      const res = await authAPI.checkAccountAvailability({ username: clean })
      setUsernameAvail(res.available)
    } catch {
      setUsernameAvail(null)
    }
  }

  const checkInvite = async () => {
    const clean = invitationCode.trim()
    if (!clean) {
      setInviteAvail(null)
      return
    }
    try {
      const res = await authAPI.checkAccountAvailability({ invitationCode: clean })
      setInviteAvail(res.available)
    } catch {
      setInviteAvail(false)
    }
  }

  const handleSendCode = async () => {
    const clean = email.trim()
    if (!clean.includes('@')) {
      toast.error(t('auth.magicLinkPlaceholder'))
      return
    }
    setSendingCode(true)
    try {
      const res = await authAPI.sendVerificationEmailCode({
        email: clean,
        purpose: 'registration',
      })
      setCooldown(res.cooldownSeconds ?? 60)
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSendingCode(false)
    }
  }

  const handleSubmitQuiz = async (e: React.FormEvent) => {
    e.preventDefault()
    setQuizSubmitting(true)
    try {
      const res = await authAPI.submitEntranceQuiz(quizAnswers)
      setQuizResult({ passed: res.passed, score: res.score })
      if (res.passed && res.quizPassToken) {
        setQuizPassToken(res.quizPassToken)
        toast.success(t('auth.quizPassedToast', { score: res.score }))
      } else {
        toast.error(t('auth.quizFailedToast', { score: res.score }))
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setQuizSubmitting(false)
    }
  }

  const handleRegister = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!passwordPolicySatisfied || !passwordsMatch) return
    setSubmitting(true)
    try {
      await authAPI.register({
        email: email.trim(),
        username: username.trim(),
        password,
        verificationCode: verificationCode.trim(),
        nickname: nickname.trim() || undefined,
        invitationCode: mode === 'invite_only' ? invitationCode.trim() : undefined,
        quizPassToken: mode === 'quiz_pass' ? quizPassToken : undefined,
      })
      await refreshMe()
      toast.success(t('auth.registerSuccess'))
      navigate('/', { replace: true })
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div
      className="relative flex min-h-screen w-full flex-col items-center justify-center bg-background p-4"
      data-testid="register-page"
    >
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
            {t('auth.registerTitle', { brand: brandName })}
          </h1>
          <p className="text-sm text-muted-foreground">{t('auth.registerSubtitle')}</p>
        </div>

        {policyLoading ? (
          <div className="flex justify-center py-10 text-muted-foreground">
            <Loader2 className="size-6 animate-spin" />
          </div>
        ) : mode === 'closed' ? (
          <div
            className="space-y-4 rounded-xl border bg-muted/30 p-6 text-center"
            data-testid="register-closed-notice"
          >
            <Lock className="mx-auto size-8 text-muted-foreground/60" />
            <p className="text-sm font-medium">{t('auth.registrationClosedTitle')}</p>
            <p className="text-xs text-muted-foreground">{t('auth.registrationClosedDesc')}</p>
            <Button asChild variant="outline" size="sm">
              <Link to="/login">{t('auth.backToLogin')}</Link>
            </Button>
          </div>
        ) : mode === 'quiz_pass' && !quizPassToken ? (
          <form onSubmit={(e) => void handleSubmitQuiz(e)} className="space-y-4" data-testid="register-quiz-form">
            <div className="flex items-center gap-2 text-sm font-medium">
              <ClipboardCheck className="size-4 text-primary" />
              <span>{t('auth.quizTitle')}</span>
            </div>
            <p className="text-xs text-muted-foreground">{t('auth.quizSubtitle')}</p>
            {quizQuestions.map((q, qIdx) => (
              <div key={q.questionId} className="space-y-2 rounded-lg border bg-muted/20 p-3">
                <p className="text-xs font-medium">
                  {qIdx + 1}. {q.prompt}
                </p>
                <div className="space-y-1">
                  {q.options.map((opt, optIdx) => (
                    <label
                      key={optIdx}
                      className="flex cursor-pointer items-center gap-2 rounded px-2 py-1 text-xs hover:bg-muted/50"
                    >
                      <input
                        type="radio"
                        name={`quiz-${q.questionId}`}
                        checked={quizAnswers[q.questionId] === optIdx}
                        onChange={() =>
                          setQuizAnswers((prev) => ({ ...prev, [q.questionId]: optIdx }))
                        }
                        required
                      />
                      <span>{opt}</span>
                    </label>
                  ))}
                </div>
              </div>
            ))}
            {quizResult && !quizResult.passed && (
              <p className="text-xs text-destructive">
                {t('auth.quizFailedToast', { score: quizResult.score })}
              </p>
            )}
            <Button
              type="submit"
              className="w-full"
              disabled={quizSubmitting || quizQuestions.length === 0}
              data-testid="register-quiz-submit"
            >
              {quizSubmitting ? t('common.saving') : t('auth.quizSubmit')}
            </Button>
            <div className="text-center text-xs">
              <Link to="/login" className="text-primary hover:underline">
                {t('auth.backToLogin')}
              </Link>
            </div>
          </form>
        ) : (
          <form onSubmit={(e) => void handleRegister(e)} className="space-y-3.5" data-testid="register-form">
            {mode === 'invite_only' && (
              <div className="space-y-1">
                <Label htmlFor="reg-invite" className="text-xs">
                  {t('auth.invitationCodeLabel')}
                </Label>
                <Input
                  id="reg-invite"
                  value={invitationCode}
                  onChange={(e) => {
                    setInvitationCode(e.target.value)
                    setInviteAvail(null)
                  }}
                  onBlur={() => void checkInvite()}
                  required
                  data-testid="register-invite-input"
                />
                {inviteAvail === false && (
                  <p className="text-[11px] text-destructive">{t('auth.invitationInvalid')}</p>
                )}
              </div>
            )}

            <div className="space-y-1">
              <Label htmlFor="reg-email" className="text-xs">
                {t('auth.emailLabel')}
              </Label>
              <Input
                id="reg-email"
                type="email"
                value={email}
                onChange={(e) => {
                  setEmail(e.target.value)
                  setEmailAvail(null)
                }}
                onBlur={() => void checkEmail()}
                required
                autoComplete="email"
                data-testid="register-email-input"
              />
              {emailAvail === false && (
                <p className="text-[11px] text-destructive">{t('auth.emailUnavailable')}</p>
              )}
              {emailAvail === true && (
                <p className="text-[11px] text-emerald-600">{t('auth.available')}</p>
              )}
            </div>

            <div className="space-y-1">
              <Label htmlFor="reg-code" className="text-xs">
                {t('auth.emailCodePlaceholder')}
              </Label>
              <div className="flex gap-2">
                <Input
                  id="reg-code"
                  value={verificationCode}
                  onChange={(e) => setVerificationCode(e.target.value)}
                  required
                  autoComplete="one-time-code"
                  data-testid="register-code-input"
                />
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="shrink-0"
                  disabled={sendingCode || cooldown > 0}
                  onClick={() => void handleSendCode()}
                  data-testid="register-send-code-btn"
                >
                  {sendingCode && <Loader2 className="mr-1 size-3.5 animate-spin" />}
                  {cooldown > 0
                    ? t('auth.resendIn', { seconds: cooldown })
                    : t('auth.sendEmailCode')}
                </Button>
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="reg-username" className="text-xs">
                  {t('auth.usernameLabel')}
                </Label>
                <Input
                  id="reg-username"
                  value={username}
                  onChange={(e) => {
                    setUsername(e.target.value)
                    setUsernameAvail(null)
                  }}
                  onBlur={() => void checkUsername()}
                  required
                  autoComplete="username"
                  data-testid="register-username-input"
                />
                {usernameAvail === false && (
                  <p className="text-[11px] text-destructive">{t('auth.usernameUnavailable')}</p>
                )}
              </div>
              <div className="space-y-1">
                <Label htmlFor="reg-nickname" className="text-xs">
                  {t('settings.nickname')}
                </Label>
                <Input
                  id="reg-nickname"
                  value={nickname}
                  onChange={(e) => setNickname(e.target.value)}
                  data-testid="register-nickname-input"
                />
              </div>
            </div>

            <div className="space-y-1">
              <Label htmlFor="reg-password" className="text-xs">
                {t('auth.passwordPlaceholder')}
              </Label>
              <Input
                id="reg-password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                autoComplete="new-password"
                data-testid="register-password-input"
              />
              <ul className="space-y-0.5 pt-1 text-[11px]">
                {passwordChecks.map((chk) => (
                  <li
                    key={chk.label}
                    className={`flex items-center gap-1 ${
                      chk.ok ? 'text-emerald-600' : 'text-muted-foreground'
                    }`}
                  >
                    {chk.ok ? (
                      <CheckCircle2 className="size-3 shrink-0" />
                    ) : (
                      <XCircle className="size-3 shrink-0 opacity-50" />
                    )}
                    <span>{chk.label}</span>
                  </li>
                ))}
              </ul>
            </div>

            <div className="space-y-1">
              <Label htmlFor="reg-confirm-password" className="text-xs">
                {t('auth.confirmPasswordLabel')}
              </Label>
              <Input
                id="reg-confirm-password"
                type="password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                required
                autoComplete="new-password"
                data-testid="register-confirm-password-input"
              />
              {confirmPassword.length > 0 && !passwordsMatch && (
                <p className="text-[11px] text-destructive">{t('auth.passwordMismatch')}</p>
              )}
            </div>

            <Button
              type="submit"
              className="w-full"
              disabled={submitting || !passwordPolicySatisfied || !passwordsMatch}
              data-testid="register-submit-btn"
            >
              {submitting ? t('common.saving') : t('auth.createAccountButton')}
            </Button>

            <div className="text-center text-xs text-muted-foreground">
              <Link to="/login" className="text-primary hover:underline">
                {t('auth.backToLogin')}
              </Link>
            </div>
          </form>
        )}
      </div>
      <SiteFooter />
    </div>
  )
}
