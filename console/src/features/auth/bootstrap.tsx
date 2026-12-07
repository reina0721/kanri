import { useEffect, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { ShieldCheck } from 'lucide-react'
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

export function BootstrapPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const initialized = useAuthStore((s) => s.initialized)
  const setupStatus = useAuthStore((s) => s.setupStatus)
  const bootstrap = useAuthStore((s) => s.auth.bootstrap)
  const refresh = useAuthStore((s) => s.auth.refresh)

  useEffect(() => {
    if (!initialized) {
      void bootstrap()
    }
  }, [initialized, bootstrap])

  useEffect(() => {
    if (initialized && setupStatus && !setupStatus.configured) {
      void navigate({ to: '/setup', replace: true })
    }
  }, [initialized, setupStatus, navigate])

  const [email, setEmail] = useState('')
  const [username, setUsername] = useState('')
  const [nickname, setNickname] = useState('')
  const [password, setPassword] = useState('')
  const [loading, setLoading] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setLoading(true)
    try {
      await adminAPI.bootstrapAdmin({
        email: email.trim(),
        username: username.trim(),
        nickname: nickname.trim() || undefined,
        password,
      })
      await refresh()
      toast.success(t('common.success'))
      void navigate({ to: '/', replace: true })
    } catch (err) {
      const parsed = parseAdminError(err)
      if (parsed.status === 409) {
        toast.info(t('auth.alreadyBootstrapped'))
        void navigate({ to: '/sign-in', replace: true })
        return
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
            <ShieldCheck className='size-6' />
          </div>
          <CardTitle className='text-2xl'>{t('auth.bootstrapTitle')}</CardTitle>
          <CardDescription>{t('auth.bootstrapDesc')}</CardDescription>
        </CardHeader>
        <form onSubmit={(e) => void handleSubmit(e)}>
          <CardContent className='space-y-4'>
            <div className='space-y-1.5'>
              <Label htmlFor='boot-email'>{t('users.email')}</Label>
              <Input
                id='boot-email'
                type='email'
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder='admin@kanri.local'
                required
                autoFocus
                data-testid='bootstrap-email'
              />
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor='boot-user'>{t('users.username')}</Label>
              <Input
                id='boot-user'
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder={t('auth.usernamePlaceholder')}
                required
                data-testid='bootstrap-username'
              />
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor='boot-nick'>{t('users.nickname')}</Label>
              <Input
                id='boot-nick'
                value={nickname}
                onChange={(e) => setNickname(e.target.value)}
                placeholder={t('auth.nicknamePlaceholder')}
                data-testid='bootstrap-nickname'
              />
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor='boot-pwd'>{t('users.password')}</Label>
              <Input
                id='boot-pwd'
                type='password'
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                minLength={8}
                data-testid='bootstrap-password'
              />
            </div>
          </CardContent>
          <CardFooter className='flex flex-col gap-3 pt-4'>
            <Button
              type='submit'
              className='w-full'
              disabled={loading}
              data-testid='bootstrap-submit'
            >
              {loading ? t('common.saving') : t('auth.bootstrapButton')}
            </Button>
            <Link
              to='/sign-in'
              className='text-xs text-muted-foreground underline-offset-4 hover:text-primary hover:underline'
            >
              {t('auth.backToSignIn')}
            </Link>
          </CardFooter>
        </form>
      </Card>
    </div>
  )
}
