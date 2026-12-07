import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import DesignToggle from '@/features/designtoggle/DesignToggle'
import * as authAPI from '@/lib/api/auth'
import { mapApiError } from '@/lib/api/errors'
import { useSessionStore } from '@/stores/session'
import { BookOpenCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useLocation, useNavigate } from 'react-router'
import { toast } from 'sonner'

export default function LoginForm() {
  const { t } = useTranslation('kanri')
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [totpCode, setTotpCode] = useState('')
  const [showTotp, setShowTotp] = useState(false)
  const [loading, setLoading] = useState(false)

  const profile = useSessionStore((s) => s.profile)
  const refreshMe = useSessionStore((s) => s.refreshMe)
  const navigate = useNavigate()
  const location = useLocation()

  const redirectTo =
    (location.state as { redirectTo?: string } | null)?.redirectTo || '/'

  if (profile) {
    return <Navigate to={redirectTo} replace />
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setLoading(true)
    try {
      const isEmail = identifier.includes('@')
      await authAPI.login({
        ...(isEmail ? { email: identifier.trim() } : { identifier: identifier.trim() }),
        password,
        ...(totpCode.trim() ? { totpCode: totpCode.trim() } : {}),
      })
      await refreshMe()
      navigate(redirectTo, { replace: true })
    } catch (err) {
      const mapped = mapApiError(err, t('auth.loginFailed'))
      if (mapped.code?.includes('totp') || mapped.code?.includes('2fa')) {
        setShowTotp(true)
      }
      toast.error(mapped.message)
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="relative flex min-h-screen w-full flex-col items-center justify-center bg-background p-4">
      <div className="absolute right-4 top-4 flex items-center gap-2">
        <LanguageSwitcher persistRemote={false} />
        <DesignToggle />
      </div>

      <form
        onSubmit={(e) => void handleSubmit(e)}
        className="w-full max-w-md space-y-5 rounded-2xl border bg-card p-8 shadow-sm"
      >
        <div className="space-y-2 text-center">
          <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-xl bg-primary/10 text-primary">
            <BookOpenCheck className="size-6" />
          </div>
          <h1 className="text-2xl font-semibold tracking-tight">{t('auth.title')}</h1>
          <p className="text-muted-foreground text-sm">{t('auth.subtitle')}</p>
        </div>

        <div className="space-y-3">
          <Input
            type="text"
            placeholder={t('auth.identifierPlaceholder')}
            value={identifier}
            onChange={(e) => setIdentifier(e.target.value)}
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

          {showTotp && (
            <Input
              type="text"
              placeholder={t('auth.totpPlaceholder')}
              value={totpCode}
              onChange={(e) => setTotpCode(e.target.value)}
              autoComplete="one-time-code"
              data-testid="login-totp"
            />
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
    </div>
  )
}
