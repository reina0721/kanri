import { useEffect, useState, type FormEvent } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CheckCircle2, Loader2, Lock } from 'lucide-react'
import { toast } from 'sonner'
import { Link } from '@/lib/navigation'
import { useBootstrap } from '@/providers/AppProviders'
import { authAPI, mapApiError } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  isPasswordPolicySatisfied,
  PasswordPolicyChecklist,
} from '@/components/PasswordPolicyChecklist'

function ForgotPasswordPage() {
  const { t } = useTranslation('kanri')
  const { siteConfig } = useBootstrap()
  const allowReset = Boolean(siteConfig.auth.allowPasswordReset)

  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [sendingCode, setSendingCode] = useState(false)
  const [cooldown, setCooldown] = useState(0)
  const [submitting, setSubmitting] = useState(false)
  const [completed, setCompleted] = useState(false)

  useEffect(() => {
    if (cooldown <= 0) return
    const timer = window.setInterval(() => {
      setCooldown((c) => (c > 0 ? c - 1 : 0))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [cooldown])

  const handleSendCode = async () => {
    if (!email.trim().includes('@')) {
      toast.error(t('auth.magicLinkPlaceholder'))
      return
    }
    setSendingCode(true)
    try {
      const res = await authAPI.sendEmailVerificationCode({
        email: email.trim(),
        purpose: 'password-reset',
      })
      setCooldown(res.cooldownSeconds ?? 60)
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSendingCode(false)
    }
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (newPassword !== confirmPassword) {
      toast.error(t('auth.passwordMismatch'))
      return
    }
    if (!isPasswordPolicySatisfied(newPassword, siteConfig.auth)) {
      toast.error(t('errors.passwordPolicyFailed'))
      return
    }
    setSubmitting(true)
    try {
      await authAPI.resetPassword({
        email: email.trim(),
        newPassword,
        verificationCode: code.trim(),
      })
      setCompleted(true)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  const policyOk = isPasswordPolicySatisfied(newPassword, siteConfig.auth)
  const matches = newPassword.length > 0 && newPassword === confirmPassword

  return (
    <Card className="shadow-sm">
      <CardHeader className="text-center">
        <CardTitle className="text-xl">{t('auth.forgotPasswordTitle')}</CardTitle>
        <CardDescription>{t('auth.forgotPasswordSubtitle')}</CardDescription>
      </CardHeader>
      <CardContent>
        {!allowReset ? (
          <div className="space-y-4 rounded-xl border bg-muted/30 p-6 text-center">
            <Lock className="mx-auto size-8 text-muted-foreground" />
            <p className="text-xs text-muted-foreground">{t('auth.passwordResetDisabledDesc')}</p>
            <Button asChild variant="outline" size="sm">
              <Link href="/login">{t('auth.backToLogin')}</Link>
            </Button>
          </div>
        ) : completed ? (
          <div className="space-y-4 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-6 text-center">
            <CheckCircle2 className="mx-auto size-8 text-emerald-600 dark:text-emerald-400" />
            <p className="text-sm font-medium">{t('auth.resetPasswordSuccess')}</p>
            <Button asChild size="sm">
              <Link href="/login">{t('auth.backToLogin')}</Link>
            </Button>
          </div>
        ) : (
          <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="fp-email">{t('auth.emailLabel')}</Label>
              <Input
                id="fp-email"
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder={t('auth.magicLinkPlaceholder')}
                required
                autoComplete="email"
              />
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="fp-code">{t('auth.emailCodePlaceholder')}</Label>
              <div className="flex gap-2">
                <Input
                  id="fp-code"
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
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

            <div className="space-y-1.5">
              <Label htmlFor="fp-new-pwd">{t('settings.newPassword')}</Label>
              <Input
                id="fp-new-pwd"
                type="password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                required
                autoComplete="new-password"
              />
              <PasswordPolicyChecklist password={newPassword} authCfg={siteConfig.auth} />
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="fp-confirm-pwd">{t('auth.confirmPasswordLabel')}</Label>
              <Input
                id="fp-confirm-pwd"
                type="password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                required
                autoComplete="new-password"
              />
              {confirmPassword.length > 0 && !matches && (
                <p className="text-xs text-destructive">{t('auth.passwordMismatch')}</p>
              )}
            </div>

            <Button type="submit" className="w-full" disabled={submitting || !policyOk || !matches}>
              {submitting && <Loader2 className="size-4 animate-spin" />}
              {t('auth.resetPasswordButton')}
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

export const Route = createFileRoute('/_auth/forgot-password')({
  component: ForgotPasswordPage,
})
