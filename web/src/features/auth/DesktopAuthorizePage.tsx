import { LanguageSwitcher } from '@/components/LanguageSwitcher'
import { Button } from '@kanri/design-system/office'
import DesignToggle from '@/features/designtoggle/DesignToggle'
import { resolveApiUrl } from '@/lib/api/client'
import * as desktopAuthAPI from '@/lib/api/desktopAuth'
import { mapApiError } from '@/lib/api/errors'
import { listPATScopes } from '@/lib/api/syncClients'
import type { PATScopeInfo } from '@kanri/contracts-sdk'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import {
  AlertCircle,
  BookOpenCheck,
  Check,
  CheckCircle2,
  Copy,
  KeyRound,
  Laptop,
  Loader2,
  ShieldCheck,
  XCircle,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'

type PagePhase = 'loading' | 'ready' | 'approved' | 'denied' | 'error'

function isSafeLoopbackUrl(raw: string | undefined): boolean {
  if (!raw) return false
  try {
    const parsed = new URL(raw)
    if (parsed.protocol !== 'http:') return false
    if (parsed.pathname !== '/callback') return false
    return parsed.hostname === '127.0.0.1' || parsed.hostname === '[::1]'
  } catch {
    return false
  }
}

export default function DesktopAuthorizePage() {
  const { t } = useTranslation('kanri')
  const [searchParams] = useSearchParams()
  const sessionId = searchParams.get('session')?.trim() || ''

  const profile = useSessionStore((s) => s.profile)
  const siteConfig = useSiteConfigStore((s) => s.config)

  const [phase, setPhase] = useState<PagePhase>(sessionId ? 'loading' : 'error')
  const [session, setSession] = useState<desktopAuthAPI.DesktopAuthSessionView | null>(null)
  const [scopeCatalog, setScopeCatalog] = useState<Record<string, PATScopeInfo>>({})
  const [errorMessage, setErrorMessage] = useState<string>(
    sessionId ? '' : t('desktopAuth.missingSession'),
  )
  const [submitting, setSubmitting] = useState(false)
  const [approvedResult, setApprovedResult] =
    useState<desktopAuthAPI.DesktopAuthApproveResult | null>(null)
  const [showManualCode, setShowManualCode] = useState(false)
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!sessionId) {
      setPhase('error')
      setErrorMessage(t('desktopAuth.missingSession'))
      return
    }
    const controller = new AbortController()
    setPhase('loading')
    setErrorMessage('')

    Promise.all([
      desktopAuthAPI.getDesktopAuthSession(sessionId, controller.signal),
      listPATScopes(controller.signal).catch(() => [] as PATScopeInfo[]),
    ])
      .then(([sess, scopes]) => {
        if (controller.signal.aborted) return
        const byName: Record<string, PATScopeInfo> = {}
        for (const sc of scopes) {
          byName[sc.scope] = sc
        }
        setScopeCatalog(byName)
        setSession(sess)
        if (sess.status === 'pending') {
          setPhase('ready')
        } else if (sess.status === 'denied') {
          setPhase('denied')
        } else {
          setPhase('error')
          setErrorMessage(t('desktopAuth.sessionAlreadyHandled'))
        }
      })
      .catch((err) => {
        if (controller.signal.aborted) return
        setErrorMessage(mapApiError(err, t('desktopAuth.sessionExpired')).message)
        setPhase('error')
      })

    return () => {
      controller.abort()
    }
  }, [sessionId, t])

  const brandName = siteConfig.siteName?.trim() || t('brand')
  const accountLabel = profile?.nickname || profile?.username || profile?.email || ''

  const handleApprove = async () => {
    if (!sessionId || submitting) return
    setSubmitting(true)
    try {
      const res = await desktopAuthAPI.approveDesktopAuthSession(sessionId)
      setApprovedResult(res)
      setPhase('approved')
      if (isSafeLoopbackUrl(res.redirectUrl)) {
        window.setTimeout(() => {
          window.location.assign(res.redirectUrl!)
        }, 350)
      } else {
        setShowManualCode(true)
      }
    } catch (err) {
      const mapped = mapApiError(err, t('desktopAuth.approveFailed'))
      setErrorMessage(mapped.message)
      toast.error(mapped.message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleDeny = async () => {
    if (!sessionId || submitting) return
    setSubmitting(true)
    try {
      await desktopAuthAPI.denyDesktopAuthSession(sessionId)
      setPhase('denied')
    } catch (err) {
      const mapped = mapApiError(err, t('desktopAuth.denyFailed'))
      toast.error(mapped.message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleCopyManualCode = async () => {
    if (!approvedResult?.manualCode) return
    const ok = await copyTextToClipboard(approvedResult.manualCode)
    if (ok) {
      setCopied(true)
      toast.success(t('desktopAuth.codeCopied'))
      window.setTimeout(() => setCopied(false), 2000)
    } else {
      toast.error(t('desktopAuth.copyFailed'))
    }
  }

  const formatScopeLabel = (scope: string) => {
    const key = `settings.patScopes.${scope}`
    const translated = t(key, { defaultValue: '' })
    if (translated) return translated
    return scopeCatalog[scope]?.description || scope
  }

  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-background p-4">
      <div className="fixed right-4 top-4 flex items-center gap-2">
        <LanguageSwitcher />
        <DesignToggle />
      </div>

      <div className="w-full max-w-lg rounded-2xl border bg-card p-6 sm:p-8 shadow-sm space-y-6">
        <div className="flex items-center gap-3">
          {siteConfig.logoUrl ? (
            <img
              src={resolveApiUrl(siteConfig.logoUrl)}
              alt={brandName}
              className="size-10 rounded-lg object-contain"
            />
          ) : (
            <div className="flex size-10 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <BookOpenCheck className="size-5" />
            </div>
          )}
          <div className="min-w-0">
            <h1 className="truncate text-lg font-semibold tracking-tight">
              {t('desktopAuth.title', { brand: brandName })}
            </h1>
            <p className="text-xs text-muted-foreground">
              {t('desktopAuth.signedInAs', { account: accountLabel })}
            </p>
          </div>
        </div>

        {phase === 'loading' && (
          <div className="flex flex-col items-center justify-center gap-3 py-10 text-muted-foreground">
            <Loader2 className="size-7 animate-spin text-primary" />
            <p className="text-sm">{t('desktopAuth.loadingSession')}</p>
          </div>
        )}

        {phase === 'ready' && session && (
          <div className="space-y-5">
            <div className="rounded-xl border bg-muted/40 p-4 space-y-2">
              <div className="flex items-center gap-2 text-sm font-medium">
                <Laptop className="size-4 text-primary" />
                <span>{session.deviceName}</span>
                <span className="ml-auto rounded-md border px-2 py-0.5 text-[11px] font-medium uppercase">
                  {session.platform}
                </span>
              </div>
              <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
                {session.osVersion && (
                  <span>
                    {t('desktopAuth.osLabel')}: {session.osVersion}
                  </span>
                )}
                {session.arch && (
                  <span>
                    {t('desktopAuth.archLabel')}: {session.arch}
                  </span>
                )}
                {session.appVersion && (
                  <span>
                    {t('desktopAuth.appVersionLabel')}: {session.appVersion}
                  </span>
                )}
              </div>
            </div>

            <div className="space-y-2.5">
              <div className="flex items-center gap-1.5 text-xs font-medium uppercase tracking-wide text-muted-foreground">
                <ShieldCheck className="size-3.5 text-primary" />
                <span>{t('desktopAuth.requestedPermissions')}</span>
              </div>
              <ul className="space-y-2">
                {session.scopes.map((scope) => (
                  <li
                    key={scope}
                    className="flex items-start justify-between gap-3 rounded-lg border px-3 py-2 text-sm"
                  >
                    <span className="font-medium">{formatScopeLabel(scope)}</span>
                    <span className="shrink-0 rounded-md bg-secondary px-2 py-0.5 font-mono text-[11px] text-secondary-foreground">
                      {scope}
                    </span>
                  </li>
                ))}
              </ul>
            </div>

            <p className="text-xs text-muted-foreground">{t('desktopAuth.revokeHint')}</p>

            <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
              <Button
                type="button"
                variant="outline"
                onClick={handleDeny}
                disabled={submitting}
                data-testid="desktop-auth-deny"
              >
                {t('desktopAuth.denyButton')}
              </Button>
              <Button
                type="button"
                onClick={handleApprove}
                disabled={submitting}
                data-testid="desktop-auth-approve"
              >
                {submitting && <Loader2 className="mr-1.5 size-4 animate-spin" />}
                {t('desktopAuth.approveButton')}
              </Button>
            </div>
          </div>
        )}

        {phase === 'approved' && approvedResult && (
          <div className="space-y-4 text-center">
            <CheckCircle2 className="mx-auto size-10 text-emerald-600 dark:text-emerald-400" />
            <div className="space-y-1">
              <h2 className="text-base font-semibold">{t('desktopAuth.approvedTitle')}</h2>
              <p className="text-sm text-muted-foreground">
                {isSafeLoopbackUrl(approvedResult.redirectUrl)
                  ? t('desktopAuth.redirectingHint')
                  : t('desktopAuth.manualOnlyHint')}
              </p>
            </div>

            {isSafeLoopbackUrl(approvedResult.redirectUrl) && (
              <div className="flex justify-center gap-2">
                <Button asChild size="sm" variant="secondary">
                  <a href={approvedResult.redirectUrl}>{t('desktopAuth.returnToApp')}</a>
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => setShowManualCode((prev) => !prev)}
                >
                  <KeyRound className="mr-1.5 size-3.5" />
                  {t('desktopAuth.manualFallbackToggle')}
                </Button>
              </div>
            )}

            {showManualCode && (
              <div className="rounded-xl border bg-muted/40 p-4 text-left space-y-2">
                <p className="text-xs font-medium text-muted-foreground">
                  {t('desktopAuth.manualCodeLabel')}
                </p>
                <div className="flex items-center gap-2">
                  <code
                    className="flex-1 break-all rounded-md border bg-background px-2.5 py-1.5 font-mono text-xs"
                    data-testid="desktop-auth-manual-code"
                  >
                    {approvedResult.manualCode}
                  </code>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={handleCopyManualCode}
                    data-testid="desktop-auth-copy-code"
                  >
                    {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                  </Button>
                </div>
              </div>
            )}
          </div>
        )}

        {phase === 'denied' && (
          <div className="space-y-4 py-4 text-center">
            <XCircle className="mx-auto size-10 text-muted-foreground" />
            <div className="space-y-1">
              <h2 className="text-base font-semibold">{t('desktopAuth.deniedTitle')}</h2>
              <p className="text-sm text-muted-foreground">{t('desktopAuth.deniedDesc')}</p>
            </div>
            <Button asChild variant="outline" size="sm">
              <Link to="/">{t('desktopAuth.backToWorkspace')}</Link>
            </Button>
          </div>
        )}

        {phase === 'error' && (
          <div className="space-y-4 py-4 text-center">
            <AlertCircle className="mx-auto size-10 text-destructive" />
            <p className="text-sm text-destructive" data-testid="desktop-auth-error">
              {errorMessage || t('desktopAuth.sessionExpired')}
            </p>
            <Button asChild variant="outline" size="sm">
              <Link to="/">{t('desktopAuth.backToWorkspace')}</Link>
            </Button>
          </div>
        )}
      </div>
    </div>
  )
}
