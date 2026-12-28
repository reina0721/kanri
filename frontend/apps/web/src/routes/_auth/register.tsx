import { useEffect, useState, type FormEvent } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ClipboardCheck, Loader2, Lock } from 'lucide-react'
import { toast } from 'sonner'
import { Link, useAppRouter as useRouter } from '@/lib/navigation'
import { useBootstrap } from '@/providers/AppProviders'
import { authAPI, mapApiError, type EntranceQuizQuestion } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  isPasswordPolicySatisfied,
  PasswordPolicyChecklist,
} from '@/components/PasswordPolicyChecklist'

function RegisterPage() {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const { initialized, session, siteConfig, refreshBootstrap } = useBootstrap()

  const [policyLoading, setPolicyLoading] = useState(true)
  const [mode, setMode] = useState<string>(siteConfig.auth.registrationMode || 'closed')

  // Quiz state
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
    if (initialized && session.authenticated) {
      router.replace('/')
    }
  }, [initialized, session.authenticated, router])

  useEffect(() => {
    const ctrl = new AbortController()
    setPolicyLoading(true)
    authAPI
      .getRegistrationPolicy(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted && res?.mode) setMode(res.mode)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setMode(siteConfig.auth.registrationMode || 'closed')
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setPolicyLoading(false)
      })
    return () => ctrl.abort()
  }, [siteConfig.auth.registrationMode])

  const isQuizMode = mode === 'quiz_pass' || mode === 'quiz'
  const isInviteMode = mode === 'invite_only' || mode === 'invite'

  useEffect(() => {
    if (!isQuizMode || quizPassToken) return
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
  }, [isQuizMode, quizPassToken])

  useEffect(() => {
    if (cooldown <= 0) return
    const timer = window.setInterval(() => {
      setCooldown((c) => (c > 0 ? c - 1 : 0))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [cooldown])

  const checkEmail = async () => {
    const clean = email.trim()
    if (!clean.includes('@')) return setEmailAvail(null)
    try {
      const res = await authAPI.checkAccountAvailability({ email: clean })
      setEmailAvail(res.available)
    } catch {
      setEmailAvail(null)
    }
  }

  const checkUsername = async () => {
    const clean = username.trim()
    if (clean.length < 2) return setUsernameAvail(null)
    try {
      const res = await authAPI.checkAccountAvailability({ username: clean })
      setUsernameAvail(res.available)
    } catch {
      setUsernameAvail(null)
    }
  }

  const checkInvite = async () => {
    const clean = invitationCode.trim()
    if (!clean) return setInviteAvail(null)
    try {
      const res = await authAPI.checkAccountAvailability({ invitationCode: clean })
      setInviteAvail(res.available)
    } catch {
      setInviteAvail(null)
    }
  }

  const handleQuizSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setQuizSubmitting(true)
    try {
      const res = await authAPI.submitEntranceQuiz(quizAnswers)
      const score = res.scorePercent ?? res.score
      const token = res.quizPassToken ?? res.passToken
      setQuizResult({ passed: res.passed, score })
      if (res.passed && token) {
        setQuizPassToken(token)
        toast.success(t('auth.quizPassedToast', { score }))
      }
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setQuizSubmitting(false)
    }
  }

  const handleSendCode = async () => {
    if (!email.trim().includes('@')) {
      toast.error(t('auth.magicLinkPlaceholder'))
      return
    }
    setSendingCode(true)
    try {
      const res = await authAPI.sendEmailVerificationCode({
        email: email.trim(),
        purpose: 'register',
      })
      setCooldown(res.cooldownSeconds ?? 60)
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSendingCode(false)
    }
  }

  const handleRegister = async (e: FormEvent) => {
    e.preventDefault()
    if (password !== confirmPassword) {
      toast.error(t('auth.passwordMismatch'))
      return
    }
    if (!isPasswordPolicySatisfied(password, siteConfig.auth)) {
      toast.error(t('errors.passwordPolicyFailed'))
      return
    }
    setSubmitting(true)
    try {
      await authAPI.register({
        email: email.trim(),
        username: username.trim(),
        password,
        verificationCode: verificationCode.trim(),
        nickname: nickname.trim() || undefined,
        invitationCode: invitationCode.trim() || undefined,
        quizPassToken: quizPassToken || undefined,
      })
      await refreshBootstrap()
      router.replace('/')
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  const passwordOk = isPasswordPolicySatisfied(password, siteConfig.auth)
  const passwordsMatch = password.length > 0 && password === confirmPassword
  const brandName = siteConfig.siteName?.trim() || t('brand')

  return (
    <Card className="shadow-sm">
      <CardHeader className="text-center">
        <CardTitle className="text-xl">{t('auth.registerTitle', { brand: brandName })}</CardTitle>
        <CardDescription>{t('auth.registerSubtitle')}</CardDescription>
      </CardHeader>
      <CardContent>
        {policyLoading ? (
          <div className="flex justify-center py-8">
            <Loader2 className="size-6 animate-spin text-primary" />
          </div>
        ) : mode === 'closed' ? (
          <div className="space-y-4 rounded-xl border bg-muted/30 p-6 text-center">
            <Lock className="mx-auto size-8 text-muted-foreground" />
            <p className="text-sm text-muted-foreground">{t('auth.registrationClosedDesc')}</p>
            <Button asChild variant="outline" size="sm">
              <Link href="/login">{t('auth.backToLogin')}</Link>
            </Button>
          </div>
        ) : isQuizMode && !quizPassToken ? (
          <form onSubmit={(e) => void handleQuizSubmit(e)} className="space-y-4">
            <div className="flex items-center gap-2 text-sm font-medium">
              <ClipboardCheck className="size-4 text-primary" />
              <span>{t('auth.quizTitle')}</span>
            </div>
            {quizQuestions.map((q, idx) => {
              const qid = q.questionId || q.id || `q-${idx}`
              return (
                <div key={qid} className="space-y-2 rounded-lg border p-3 text-sm">
                  <p className="font-medium">
                    {idx + 1}. {q.prompt}
                  </p>
                  <div className="space-y-1.5">
                    {q.options.map((opt, optIdx) => (
                      <label
                        key={optIdx}
                        className="flex cursor-pointer items-center gap-2 text-xs"
                      >
                        <input
                          type="radio"
                          name={qid}
                          checked={quizAnswers[qid] === optIdx}
                          onChange={() =>
                            setQuizAnswers((prev) => ({ ...prev, [qid]: optIdx }))
                          }
                          required
                        />
                        <span>{opt}</span>
                      </label>
                    ))}
                  </div>
                </div>
              )
            })}
            {quizResult && !quizResult.passed && (
              <p className="text-xs text-destructive">
                {t('auth.quizFailedToast', { score: quizResult.score })}
              </p>
            )}
            <Button type="submit" className="w-full" disabled={quizSubmitting}>
              {quizSubmitting && <Loader2 className="size-4 animate-spin" />}
              {t('auth.quizSubmit')}
            </Button>
            <div className="text-center text-xs">
              <Link href="/login" className="text-primary hover:underline">
                {t('auth.backToLogin')}
              </Link>
            </div>
          </form>
        ) : (
          <form onSubmit={(e) => void handleRegister(e)} className="space-y-3.5">
            {isInviteMode && (
              <div className="space-y-1">
                <Label htmlFor="reg-invite">{t('auth.invitationCodeLabel')}</Label>
                <Input
                  id="reg-invite"
                  value={invitationCode}
                  onChange={(e) => setInvitationCode(e.target.value)}
                  onBlur={() => void checkInvite()}
                  required
                />
                {inviteAvail === false && (
                  <p className="text-xs text-destructive">{t('auth.invitationInvalid')}</p>
                )}
              </div>
            )}

            <div className="space-y-1">
              <Label htmlFor="reg-email">{t('auth.emailLabel')}</Label>
              <Input
                id="reg-email"
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                onBlur={() => void checkEmail()}
                required
                autoComplete="email"
              />
              {emailAvail === false && (
                <p className="text-xs text-destructive">{t('auth.emailUnavailable')}</p>
              )}
            </div>

            <div className="space-y-1">
              <Label htmlFor="reg-code">{t('auth.emailCodePlaceholder')}</Label>
              <div className="flex gap-2">
                <Input
                  id="reg-code"
                  value={verificationCode}
                  onChange={(e) => setVerificationCode(e.target.value)}
                  required
                  autoComplete="one-time-code"
                />
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="shrink-0"
                  disabled={sendingCode || cooldown > 0}
                  onClick={() => void handleSendCode()}
                >
                  {sendingCode && <Loader2 className="size-3.5 animate-spin" />}
                  {cooldown > 0
                    ? t('auth.resendIn', { seconds: cooldown })
                    : t('auth.sendEmailCode')}
                </Button>
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="reg-username">{t('auth.usernameLabel')}</Label>
                <Input
                  id="reg-username"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  onBlur={() => void checkUsername()}
                  required
                  autoComplete="username"
                />
                {usernameAvail === false && (
                  <p className="text-xs text-destructive">{t('auth.usernameUnavailable')}</p>
                )}
              </div>
              <div className="space-y-1">
                <Label htmlFor="reg-nickname">{t('settings.nickname')}</Label>
                <Input
                  id="reg-nickname"
                  value={nickname}
                  onChange={(e) => setNickname(e.target.value)}
                />
              </div>
            </div>

            <div className="space-y-1">
              <Label htmlFor="reg-password">{t('auth.passwordPlaceholder')}</Label>
              <Input
                id="reg-password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                autoComplete="new-password"
              />
              <PasswordPolicyChecklist password={password} authCfg={siteConfig.auth} />
            </div>

            <div className="space-y-1">
              <Label htmlFor="reg-confirm">{t('auth.confirmPasswordLabel')}</Label>
              <Input
                id="reg-confirm"
                type="password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                required
                autoComplete="new-password"
              />
              {confirmPassword.length > 0 && !passwordsMatch && (
                <p className="text-xs text-destructive">{t('auth.passwordMismatch')}</p>
              )}
            </div>

            <Button
              type="submit"
              className="w-full"
              disabled={submitting || !passwordOk || !passwordsMatch}
            >
              {submitting && <Loader2 className="size-4 animate-spin" />}
              {t('auth.createAccountButton')}
            </Button>

            <div className="text-center text-xs">
              <Link href="/login" className="text-primary hover:underline">
                {t('auth.backToLogin')}
              </Link>
            </div>
          </form>
        )}
      </CardContent>
    </Card>
  )
}

export const Route = createFileRoute('/_auth/register')({
  component: RegisterPage,
})
