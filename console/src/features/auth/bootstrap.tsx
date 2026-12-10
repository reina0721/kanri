import { useQueryClient } from '@tanstack/react-query'
import { publicSiteConfigQuery } from '@/lib/site-config'
import { useEffect, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { Check, Globe, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import {
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
} from '@/lib/session-transport'
import { cn } from '@/lib/utils'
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
import { InsecureHttpSessionAlert } from '@/components/insecure-http-session-alert'
import { LanguageSwitcher } from '@/components/language-switcher'
import { ThemeSwitch } from '@/components/theme-switch'

const LOCALE_OPTIONS = [
  { value: 'zh-Hans', label: '简体中文 (zh-Hans)' },
  { value: 'zh-Hant', label: '繁體中文 (zh-Hant)' },
  { value: 'en', label: 'English (en)' },
  { value: 'ja', label: '日本語 (ja)' },
  { value: 'ko', label: '한국어 (ko)' },
] as const

export function BootstrapPage() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const initialized = useAuthStore((s) => s.initialized)
  const setupStatus = useAuthStore((s) => s.setupStatus)
  const bootstrapped = useAuthStore((s) => s.bootstrapped)
  const bootstrap = useAuthStore((s) => s.auth.bootstrap)
  const refresh = useAuthStore((s) => s.auth.refresh)

  const [wizardStep, setWizardStep] = useState<1 | 2>(1)

  // Step 1: Super Admin
  const [email, setEmail] = useState('')
  const [username, setUsername] = useState('')
  const [nickname, setNickname] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [loading, setLoading] = useState(false)

  // Step 2: Initial Site Branding
  const [siteName, setSiteName] = useState('Kanri')
  const [publicBaseUrl, setPublicBaseUrl] = useState('')
  const [defaultLocale, setDefaultLocale] = useState(() => {
    const lang = i18n.language || 'zh-Hans'
    return LOCALE_OPTIONS.some((o) => o.value === lang) ? lang : 'zh-Hans'
  })
  const [supportEmail, setSupportEmail] = useState('')
  const [savingBranding, setSavingBranding] = useState(false)

  useEffect(() => {
    if (!initialized) {
      void bootstrap()
    }
  }, [initialized, bootstrap])

  useEffect(() => {
    if (initialized && setupStatus && !setupStatus.configured) {
      void navigate({ to: '/setup', replace: true })
      return
    }
    if (initialized && bootstrapped === true && wizardStep === 1) {
      void navigate({ to: '/sign-in', replace: true })
    }
  }, [initialized, setupStatus, bootstrapped, wizardStep, navigate])

  const handleSubmitAdmin = async (e: React.FormEvent) => {
    e.preventDefault()
    if (password.length < 8) {
      toast.error(t('setup.passwordTooShort'))
      return
    }
    if (password !== confirmPassword) {
      toast.error(t('setup.passwordMismatch'))
      return
    }
    setLoading(true)
    let created = false
    try {
      await adminAPI.bootstrapAdmin({
        email: email.trim(),
        username: username.trim(),
        nickname: nickname.trim() || undefined,
        password,
      })
      created = true
      await refresh()
      toast.success(t('auth.bootstrapAdminCreated'))
      setSupportEmail(email.trim())
      try {
        const current = await adminAPI.getRuntimeConfigNamespace('site.branding')
        if (typeof current.values?.siteName === 'string' && current.values.siteName.trim()) {
          setSiteName(current.values.siteName)
        }
        if (
          typeof current.values?.publicBaseUrl === 'string' &&
          current.values.publicBaseUrl.trim()
        ) {
          setPublicBaseUrl(current.values.publicBaseUrl)
        }
        if (
          typeof current.values?.defaultLocale === 'string' &&
          current.values.defaultLocale.trim()
        ) {
          setDefaultLocale(current.values.defaultLocale)
        }
      } catch {
        // Proceed with sensible client defaults if runtime config read is unavailable.
      }
      setWizardStep(2)
    } catch (err) {
      const parsed = parseAdminError(err)
      if (created && isSessionCookieRejectedError(parsed)) {
        useAuthStore.setState({ bootstrapped: true })
        toast.warning(
          t(
            isBrowserInsecureForSecureCookie()
              ? 'setup.sessionCookieRejectedInsecureHttp'
              : 'setup.sessionCookieRejected',
          ),
        )
        void navigate({ to: '/sign-in', replace: true })
        return
      }
      if (parsed.status === 409) {
        useAuthStore.setState({ bootstrapped: true })
        toast.info(t('auth.alreadyBootstrapped'))
        void navigate({ to: '/sign-in', replace: true })
        return
      }
      toast.error(parsed.message)
    } finally {
      setLoading(false)
    }
  }

  const handleSaveBranding = async (e: React.FormEvent) => {
    e.preventDefault()
    setSavingBranding(true)
    try {
      const current = await adminAPI.getRuntimeConfigNamespace('site.branding')
      await adminAPI.putRuntimeConfigNamespace(
        'site.branding',
        {
          ...(current.values ?? {}),
          siteName: siteName.trim() || 'Kanri',
          publicBaseUrl: publicBaseUrl.trim(),
          defaultLocale,
          supportEmail: supportEmail.trim(),
        },
        t('auth.bootstrapBrandingChangeNote'),
      )
      await queryClient.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
      toast.success(t('auth.bootstrapComplete'))
      void navigate({ to: '/', replace: true })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSavingBranding(false)
    }
  }

  return (
    <div className='relative flex min-h-screen items-center justify-center bg-background p-4'>
      <div className='absolute top-4 right-4 flex items-center gap-2'>
        <LanguageSwitcher />
        <ThemeSwitch />
      </div>

      <div className='w-full max-w-md space-y-4'>
        <ol className='grid grid-cols-2 gap-2' data-testid='bootstrap-stepper'>
          <li
            className={cn(
              'flex items-center gap-2 rounded-lg border px-3 py-2 text-xs font-medium',
              wizardStep === 1
                ? 'border-primary bg-primary/5 text-primary'
                : 'border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-300',
            )}
          >
            <span className='flex size-5 shrink-0 items-center justify-center rounded-full border bg-background'>
              {wizardStep > 1 ? <Check className='size-3' /> : <ShieldCheck className='size-3' />}
            </span>
            <span className='truncate'>{t('auth.bootstrapStepAdmin')}</span>
          </li>
          <li
            className={cn(
              'flex items-center gap-2 rounded-lg border px-3 py-2 text-xs font-medium',
              wizardStep === 2
                ? 'border-primary bg-primary/5 text-primary'
                : 'border-border bg-card text-muted-foreground',
            )}
          >
            <span className='flex size-5 shrink-0 items-center justify-center rounded-full border bg-background'>
              <Globe className='size-3' />
            </span>
            <span className='truncate'>{t('auth.bootstrapStepBranding')}</span>
          </li>
        </ol>

        <Card>
          <CardHeader className='space-y-2 text-center'>
            <div className='mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-primary/10 text-primary'>
              {wizardStep === 1 ? (
                <ShieldCheck className='size-6' />
              ) : (
                <Globe className='size-6' />
              )}
            </div>
            <CardTitle className='text-2xl'>
              {wizardStep === 1 ? t('auth.bootstrapTitle') : t('auth.bootstrapBrandingTitle')}
            </CardTitle>
            <CardDescription>
              {wizardStep === 1 ? t('auth.bootstrapDesc') : t('auth.bootstrapBrandingDesc')}
            </CardDescription>
          </CardHeader>

          {wizardStep === 1 ? (
            <form onSubmit={(e) => void handleSubmitAdmin(e)}>
              <CardContent className='space-y-4'>
                <InsecureHttpSessionAlert />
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
                    minLength={2}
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
                <div className='space-y-1.5'>
                  <Label htmlFor='boot-pwd-confirm'>{t('setup.confirmPassword')}</Label>
                  <Input
                    id='boot-pwd-confirm'
                    type='password'
                    value={confirmPassword}
                    onChange={(e) => setConfirmPassword(e.target.value)}
                    required
                    minLength={8}
                    data-testid='bootstrap-password-confirm'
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
          ) : (
            <form onSubmit={(e) => void handleSaveBranding(e)}>
              <CardContent className='space-y-4'>
                <div className='space-y-1.5'>
                  <Label htmlFor='boot-site-name'>{t('auth.brandingSiteName')}</Label>
                  <Input
                    id='boot-site-name'
                    value={siteName}
                    onChange={(e) => setSiteName(e.target.value)}
                    placeholder='Kanri Enterprise'
                    autoFocus
                    data-testid='bootstrap-site-name'
                  />
                </div>
                <div className='space-y-1.5'>
                  <Label htmlFor='boot-base-url'>{t('auth.brandingPublicUrl')}</Label>
                  <Input
                    id='boot-base-url'
                    type='url'
                    value={publicBaseUrl}
                    onChange={(e) => setPublicBaseUrl(e.target.value)}
                    aria-describedby='boot-base-url-hint'
                    data-testid='bootstrap-public-url'
                  />
                  <p id='boot-base-url-hint' className='text-xs text-muted-foreground'>{t('auth.brandingPublicUrlHelp')}</p>
                </div>
                <div className='space-y-1.5'>
                  <Label htmlFor='boot-locale'>{t('auth.brandingDefaultLocale')}</Label>
                  <select
                    id='boot-locale'
                    value={defaultLocale}
                    onChange={(e) => setDefaultLocale(e.target.value)}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                    data-testid='bootstrap-default-locale'
                  >
                    {LOCALE_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                </div>
                <div className='space-y-1.5'>
                  <Label htmlFor='boot-support-email'>{t('auth.brandingSupportEmail')}</Label>
                  <Input
                    id='boot-support-email'
                    type='email'
                    value={supportEmail}
                    onChange={(e) => setSupportEmail(e.target.value)}
                    placeholder='it-support@example.com'
                    data-testid='bootstrap-support-email'
                  />
                </div>
              </CardContent>
              <CardFooter className='flex flex-col gap-2 pt-4'>
                <Button
                  type='submit'
                  className='w-full'
                  disabled={savingBranding}
                  data-testid='bootstrap-branding-save'
                >
                  {savingBranding ? t('common.saving') : t('auth.bootstrapBrandingSave')}
                </Button>
                <Button
                  type='button'
                  variant='ghost'
                  className='w-full text-xs text-muted-foreground'
                  disabled={savingBranding}
                  onClick={() => void navigate({ to: '/', replace: true })}
                  data-testid='bootstrap-branding-skip'
                >
                  {t('auth.bootstrapBrandingSkip')}
                </Button>
              </CardFooter>
            </form>
          )}
        </Card>
      </div>
    </div>
  )
}
