import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { SiteFooter } from '@/components/SiteFooter'
import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import DesignToggle from '@/features/designtoggle/DesignToggle'
import { isPasswordPolicySatisfied } from '@/features/auth/passwordPolicy'
import { PasswordPolicyChecklist } from '@/features/auth/PasswordPolicyChecklist'
import * as authAPI from '@/lib/api/auth'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { BookOpenCheck, CheckCircle2, Loader2, Lock } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

export default function ForgotPasswordPage() {
  const { t } = useTranslation('kanri')
  const siteConfig = useSiteConfigStore((s) => s.config)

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

  const brandName = siteConfig.siteName?.trim() || t('brand')
  const allowReset = siteConfig.auth.allowPasswordReset
  const minLen = siteConfig.auth.passwordMinLength || 8
  const policySatisfied = isPasswordPolicySatisfied(newPassword, siteConfig.auth)
  const passwordsMatch = policySatisfied && newPassword === confirmPassword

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
        purpose: 'forgot-password',
      })
      setCooldown(res.cooldownSeconds ?? 60)
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSendingCode(false)
    }
  }

  const handleReset = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!passwordsMatch) return
    setSubmitting(true)
    try {
      await authAPI.resetPassword({
        email: email.trim(),
        newPassword,
        verificationCode: code.trim(),
      })
      setCompleted(true)
      toast.success(t('auth.resetPasswordSuccess'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div
      className="relative flex min-h-screen w-full flex-col items-center justify-center bg-background p-4"
      data-testid="forgot-password-page"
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
          <h1 className="text-2xl font-semibold tracking-tight">{t('auth.forgotPasswordTitle')}</h1>
          <p className="text-sm text-muted-foreground">{t('auth.forgotPasswordSubtitle')}</p>
        </div>

        {!allowReset ? (
          <div
            className="space-y-4 rounded-xl border bg-muted/30 p-6 text-center"
            data-testid="forgot-password-disabled"
          >
            <Lock className="mx-auto size-8 text-muted-foreground/60" />
            <p className="text-xs text-muted-foreground">{t('auth.passwordResetDisabledDesc')}</p>
            <Button asChild variant="outline" size="sm">
              <Link to="/login">{t('auth.backToLogin')}</Link>
            </Button>
          </div>
        ) : completed ? (
          <div
            className="space-y-4 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-6 text-center"
            data-testid="forgot-password-success"
          >
            <CheckCircle2 className="mx-auto size-8 text-emerald-600 dark:text-emerald-400" />
            <p className="text-sm font-medium">{t('auth.resetPasswordSuccess')}</p>
            <Button asChild size="sm">
              <Link to="/login">{t('auth.backToLogin')}</Link>
            </Button>
          </div>
        ) : (
          <form onSubmit={(e) => void handleReset(e)} className="space-y-4">
            <div className="space-y-1">
              <Label htmlFor="fp-email" className="text-xs">
                {t('auth.emailLabel')}
              </Label>
              <Input
                id="fp-email"
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder={t('auth.magicLinkPlaceholder')}
                required
                autoComplete="email"
                data-testid="fp-email-input"
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="fp-code" className="text-xs">
                {t('auth.emailCodePlaceholder')}
              </Label>
              <div className="flex gap-2">
                <Input
                  id="fp-code"
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                  required
                  autoComplete="one-time-code"
                  data-testid="fp-code-input"
                />
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="shrink-0"
                  disabled={sendingCode || cooldown > 0}
                  onClick={() => void handleSendCode()}
                  data-testid="fp-send-code-btn"
                >
                  {sendingCode && <Loader2 className="mr-1 size-3.5 animate-spin" />}
                  {cooldown > 0
                    ? t('auth.resendIn', { seconds: cooldown })
                    : t('auth.sendEmailCode')}
                </Button>
              </div>
            </div>

            <div className="space-y-1">
              <Label htmlFor="fp-new-pwd" className="text-xs">
                {t('settings.newPassword')}
              </Label>
              <Input
                id="fp-new-pwd"
                type="password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                minLength={minLen}
                required
                autoComplete="new-password"
                data-testid="fp-new-password-input"
              />
              <PasswordPolicyChecklist password={newPassword} />
            </div>

            <div className="space-y-1">
              <Label htmlFor="fp-confirm-pwd" className="text-xs">
                {t('auth.confirmPasswordLabel')}
              </Label>
              <Input
                id="fp-confirm-pwd"
                type="password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                minLength={minLen}
                required
                autoComplete="new-password"
                data-testid="fp-confirm-password-input"
              />
              {confirmPassword.length > 0 && newPassword !== confirmPassword && (
                <p className="text-[11px] text-destructive">{t('auth.passwordMismatch')}</p>
              )}
            </div>

            <Button
              type="submit"
              className="w-full"
              disabled={submitting || !passwordsMatch}
              data-testid="fp-submit-btn"
            >
              {submitting ? t('common.saving') : t('auth.resetPasswordButton')}
            </Button>

            <div className="text-center text-xs">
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
