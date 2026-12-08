import { useEffect, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { BookOpenCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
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
import { LanguageSwitcher } from '@/components/language-switcher'
import { ThemeSwitch } from '@/components/theme-switch'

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
  const [showTotp, setShowTotp] = useState(false)
  const [loading, setLoading] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setLoading(true)
    try {
      const isEmail = identifier.includes('@')
      await adminAPI.login({
        ...(isEmail ? { email: identifier.trim() } : { identifier: identifier.trim() }),
        password,
        ...(totpCode.trim() ? { totpCode: totpCode.trim() } : {}),
      })
      await refresh()
      void navigate({ to: '/', replace: true })
    } catch (err) {
      const parsed = parseAdminError(err)
      if (parsed.code.includes('totp') || parsed.code.includes('2fa')) {
        setShowTotp(true)
      }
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
            <BookOpenCheck className='size-6' />
          </div>
          <CardTitle className='text-2xl'>{t('auth.signInTitle')}</CardTitle>
          <CardDescription>{t('auth.signInDesc')}</CardDescription>
        </CardHeader>
        <form onSubmit={(e) => void handleSubmit(e)}>
          <CardContent className='space-y-4'>
            <div className='space-y-1.5'>
              <Label htmlFor='admin-id'>{t('auth.emailPlaceholder')}</Label>
              <Input
                id='admin-id'
                value={identifier}
                onChange={(e) => setIdentifier(e.target.value)}
                placeholder='admin@company.local'
                required
                autoFocus
                data-testid='console-login-identifier'
              />
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor='admin-pwd'>{t('auth.passwordPlaceholder')}</Label>
              <Input
                id='admin-pwd'
                type='password'
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                data-testid='console-login-password'
              />
            </div>
            {showTotp && (
              <div className='space-y-1.5'>
                <Label htmlFor='admin-totp'>2FA Code</Label>
                <Input
                  id='admin-totp'
                  value={totpCode}
                  onChange={(e) => setTotpCode(e.target.value)}
                  placeholder='123456'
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
      </Card>
    </div>
  )
}
