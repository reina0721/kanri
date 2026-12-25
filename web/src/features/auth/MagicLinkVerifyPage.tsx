import { Button } from '@kanri/design-system/office'
import * as authAPI from '@/lib/api/auth'
import { mapApiError } from '@/lib/api/errors'
import {
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
} from '@/lib/sessionTransport'
import { useSessionStore } from '@/stores/session'
import { AlertCircle, CheckCircle2, Loader2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useSearchParams } from 'react-router'

export default function MagicLinkVerifyPage() {
  const { t } = useTranslation('kanri')
  const [searchParams] = useSearchParams()
  const navigate = useNavigate()
  const refreshMe = useSessionStore((s) => s.refreshMe)
  const startedRef = useRef(false)

  const token = searchParams.get('token')?.trim() || ''
  const [status, setStatus] = useState<'verifying' | 'success' | 'error'>(
    token ? 'verifying' : 'error',
  )
  const [errorMessage, setErrorMessage] = useState<string>(
    token ? '' : t('auth.magicLinkFailed'),
  )

  useEffect(() => {
    if (!token || startedRef.current) return
    startedRef.current = true

    void (async () => {
      let verified = false
      try {
        await authAPI.verifyMagicLink(token)
        verified = true
        await refreshMe()
        setStatus('success')
        window.setTimeout(() => navigate('/', { replace: true }), 800)
      } catch (err) {
        if (verified && isSessionCookieRejectedError(err)) {
          setErrorMessage(
            t(
              isBrowserInsecureForSecureCookie()
                ? 'auth.sessionCookieRejectedInsecureHttp'
                : 'auth.sessionCookieRejected',
            ),
          )
        } else {
          setErrorMessage(mapApiError(err, t('auth.magicLinkFailed')).message)
        }
        setStatus('error')
      }
    })()
  }, [token, refreshMe, navigate, t])

  return (
    <div className="flex min-h-screen items-center justify-center bg-background p-4">
      <div className="w-full max-w-md rounded-2xl border bg-card p-8 text-center shadow-sm space-y-4">
        {status === 'verifying' && (
          <>
            <Loader2 className="mx-auto size-8 animate-spin text-primary" />
            <p className="text-sm font-medium">{t('auth.magicLinkVerifying')}</p>
          </>
        )}
        {status === 'success' && (
          <>
            <CheckCircle2 className="mx-auto size-9 text-emerald-600 dark:text-emerald-400" />
            <p className="text-sm font-medium">{t('auth.magicLinkSuccess')}</p>
          </>
        )}
        {status === 'error' && (
          <>
            <AlertCircle className="mx-auto size-9 text-destructive" />
            <p className="text-sm text-destructive">{errorMessage || t('auth.magicLinkFailed')}</p>
            <Button asChild variant="outline">
              <Link to="/login">{t('auth.backToLogin')}</Link>
            </Button>
          </>
        )}
      </div>
    </div>
  )
}
