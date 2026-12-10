import { ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuthStore } from '@/stores/auth-store'
import { shouldWarnInsecureHttpSession } from '@/lib/session-transport'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

interface InsecureHttpSessionAlertProps {
  sessionCookieSecure?: boolean
  className?: string
}

export function InsecureHttpSessionAlert({
  sessionCookieSecure,
  className,
}: InsecureHttpSessionAlertProps) {
  const { t } = useTranslation()
  const storeSecure = useAuthStore((s) => s.setupStatus?.sessionCookieSecure)
  const effectiveSecure = sessionCookieSecure ?? storeSecure

  if (!shouldWarnInsecureHttpSession(effectiveSecure)) {
    return null
  }

  return (
    <Alert
      variant='destructive'
      className={className}
      data-testid='insecure-http-session-alert'
    >
      <ShieldAlert className='size-4' />
      <AlertTitle>{t('auth.insecureHttpBannerTitle')}</AlertTitle>
      <AlertDescription>{t('auth.insecureHttpBannerDesc')}</AlertDescription>
    </Alert>
  )
}
