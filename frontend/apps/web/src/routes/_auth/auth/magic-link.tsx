import { Suspense, useEffect, useRef, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { AlertCircle, CheckCircle2, Loader2 } from 'lucide-react'
import { Link, useAppRouter as useRouter, useSearchParams } from '@/lib/navigation'
import { useBootstrap } from '@/providers/AppProviders'
import {
  authAPI,
  isBrowserInsecureForSecureCookie,
  isSessionCookieRejectedError,
  mapApiError,
} from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'

function MagicLinkInner() {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const searchParams = useSearchParams()
  const { refreshBootstrap } = useBootstrap()
  const startedRef = useRef(false)

  const token = searchParams.get('token')?.trim() || ''
  const [status, setStatus] = useState<'verifying' | 'success' | 'error'>(
    token ? 'verifying' : 'error',
  )
  const [errorMsg, setErrorMsg] = useState(token ? '' : t('auth.magicLinkFailed'))

  useEffect(() => {
    if (!token || startedRef.current) return
    startedRef.current = true

    void (async () => {
      let verified = false
      try {
        await authAPI.verifyMagicLink(token)
        verified = true
        await refreshBootstrap()
        setStatus('success')
        window.setTimeout(() => router.replace('/'), 700)
      } catch (err) {
        if (verified && isSessionCookieRejectedError(err)) {
          setErrorMsg(
            t(
              isBrowserInsecureForSecureCookie()
                ? 'auth.sessionCookieRejectedInsecureHttp'
                : 'auth.sessionCookieRejected',
            ),
          )
        } else {
          setErrorMsg(mapApiError(err, t('auth.magicLinkFailed')).message)
        }
        setStatus('error')
      }
    })()
  }, [token, refreshBootstrap, router, t])

  return (
    <Card className="shadow-sm">
      <CardContent className="space-y-4 p-8 text-center">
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
            <p className="text-sm text-destructive">{errorMsg || t('auth.magicLinkFailed')}</p>
            <Button asChild variant="outline">
              <Link href="/login">{t('auth.backToLogin')}</Link>
            </Button>
          </>
        )}
      </CardContent>
    </Card>
  )
}

function MagicLinkPage() {
  return (
    <Suspense fallback={<div className="h-48 animate-pulse rounded-xl border bg-card" />}>
      <MagicLinkInner />
    </Suspense>
  )
}

export const Route = createFileRoute('/_auth/auth/magic-link')({
  component: MagicLinkPage,
})
