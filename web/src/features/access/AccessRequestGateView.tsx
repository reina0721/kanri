import { Button } from '@kanri/design-system/office'
import * as accessRequestsAPI from '@/lib/api/accessRequests'
import type { AccessRequestItem, AccessRequestProbe, AccessRequestTier } from '@/lib/api/accessRequests'
import { mapApiError } from '@/lib/api/errors'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { useSessionStore } from '@/stores/session'
import {
  BellRing,
  CheckCircle2,
  Clock,
  KeyRound,
  Loader2,
  LogIn,
  RefreshCw,
  Send,
  ShieldAlert,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router'
import { toast } from 'sonner'

interface AccessRequestGateViewProps {
  spaceId: string
  nodeId?: string
  errorMessage?: string | null
  onAccessGranted: () => void
}

const REQUEST_TIERS: AccessRequestTier[] = ['viewer', 'commenter', 'download', 'editor']

export function AccessRequestGateView({
  spaceId,
  nodeId,
  errorMessage,
  onAccessGranted,
}: AccessRequestGateViewProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const location = useLocation()
  const authenticated = useSessionStore((s) => Boolean(s.profile?.accountId))

  const [loading, setLoading] = useState(authenticated)
  const [probe, setProbe] = useState<AccessRequestProbe | null>(null)
  const [probeNotFound, setProbeNotFound] = useState(false)
  const [selectedTier, setSelectedTier] = useState<AccessRequestTier>('viewer')
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [reminding, setReminding] = useState(false)
  const [pendingRequest, setPendingRequest] = useState<AccessRequestItem | null>(null)

  useEffect(() => {
    if (!authenticated || !spaceId) {
      setLoading(false)
      return
    }
    const ctrl = new AbortController()
    setLoading(true)
    setProbeNotFound(false)
    accessRequestsAPI
      .probeAccessRequestTarget(spaceId, nodeId, ctrl.signal)
      .then((res) => {
        if (ctrl.signal.aborted) return
        setProbe(res)
        setPendingRequest(res.pendingRequest ?? null)
        if (res.hasPreviewAccess) {
          onAccessGranted()
        }
      })
      .catch((err) => {
        if (ctrl.signal.aborted) return
        const mapped = mapApiError(err)
        if (mapped.status === 404) {
          setProbeNotFound(true)
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [authenticated, spaceId, nodeId, onAccessGranted])

  useEffect(() => {
    if (!authenticated || !spaceId) return
    return subscribeRealtimeEventType('access_request.approved', (ev) => {
      if (ev.spaceId && ev.spaceId !== spaceId) return
      if (nodeId && ev.nodeId && ev.nodeId !== nodeId) return
      toast.success(t('accessRequest.approvedToast'))
      onAccessGranted()
    })
  }, [authenticated, spaceId, nodeId, onAccessGranted, t])

  const handleSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault()
    if (!spaceId || submitting) return
    setSubmitting(true)
    try {
      const created = await accessRequestsAPI.createAccessRequest({
        spaceId,
        nodeId,
        requestedTier: selectedTier,
        reason: reason.trim() || undefined,
      })
      setPendingRequest(created)
      toast.success(t('accessRequest.submittedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  const handleRemind = async () => {
    if (!pendingRequest || reminding) return
    setReminding(true)
    try {
      const updated = await accessRequestsAPI.remindAccessRequest(pendingRequest.requestId)
      setPendingRequest(updated)
      toast.success(t('accessRequest.remindedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setReminding(false)
    }
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center py-24 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  if (!authenticated) {
    const redirect = encodeURIComponent(location.pathname + location.search)
    return (
      <div
        className="mx-auto flex max-w-md flex-col items-center px-6 py-24 text-center"
        data-testid="access-request-login-gate"
      >
        <div className="mb-4 flex size-12 items-center justify-center rounded-2xl bg-primary/10 text-primary">
          <KeyRound className="size-6" />
        </div>
        <h2 className="text-lg font-semibold tracking-tight">
          {t('accessRequest.signInRequiredTitle')}
        </h2>
        <p className="mt-1.5 text-sm text-muted-foreground">
          {t('accessRequest.signInRequiredDesc')}
        </p>
        <Button className="mt-6 gap-1.5" onClick={() => navigate(`/login?redirect=${redirect}`)}>
          <LogIn className="size-4" />
          <span>{t('auth.loginButton')}</span>
        </Button>
      </div>
    )
  }

  if (probeNotFound || !probe) {
    return (
      <div
        className="mx-auto flex max-w-md flex-col items-center px-6 py-24 text-center"
        data-testid="access-request-not-found"
      >
        <div className="mb-4 flex size-12 items-center justify-center rounded-2xl bg-muted text-muted-foreground">
          <ShieldAlert className="size-6" />
        </div>
        <h2 className="text-lg font-semibold tracking-tight">
          {t('accessRequest.unavailableTitle')}
        </h2>
        <p className="mt-1.5 text-sm text-muted-foreground">
          {errorMessage || t('accessRequest.unavailableDesc')}
        </p>
        <div className="mt-6 flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => navigate('/')}>
            {t('workbench.home')}
          </Button>
          <Button variant="ghost" size="sm" className="gap-1.5" onClick={onAccessGranted}>
            <RefreshCw className="size-3.5" />
            <span>{t('common.refresh')}</span>
          </Button>
        </div>
      </div>
    )
  }

  const targetTitle = probe.targetName || probe.spaceName || spaceId

  return (
    <div
      className="mx-auto flex max-w-lg flex-col items-center px-6 py-16"
      data-testid="access-request-gate"
    >
      <div className="w-full rounded-2xl border border-border/80 bg-card p-6 shadow-sm">
        <div className="flex items-start gap-3.5">
          <div className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
            <KeyRound className="size-5" />
          </div>
          <div className="min-w-0 flex-1">
            <h2 className="text-base font-semibold tracking-tight text-foreground">
              {t('accessRequest.gateTitle')}
            </h2>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('accessRequest.gateSubtitle', { name: targetTitle })}
            </p>
            {probe.spaceName && probe.targetKind === 'node' && (
              <p className="mt-1 text-[11px] text-muted-foreground/80">
                {t('accessRequest.inSpaceLabel', { space: probe.spaceName })}
              </p>
            )}
          </div>
        </div>

        {pendingRequest ? (
          <div
            className="mt-5 space-y-3 rounded-xl border border-primary/20 bg-primary/[0.04] p-4"
            data-testid="access-request-pending-card"
          >
            <div className="flex items-center gap-2 text-sm font-medium text-foreground">
              <Clock className="size-4 text-primary" />
              <span>{t('accessRequest.pendingTitle')}</span>
            </div>
            <p className="text-xs leading-relaxed text-muted-foreground">
              {t('accessRequest.pendingDesc', {
                tier: t(`accessRequest.tiers.${pendingRequest.requestedTier}`),
                count: probe.approverCount || pendingRequest.approverAccountIds.length || 1,
              })}
            </p>
            {pendingRequest.reason && (
              <p className="rounded-lg bg-background/80 px-3 py-2 text-xs text-muted-foreground">
                “{pendingRequest.reason}”
              </p>
            )}
            <div className="flex flex-wrap items-center gap-2 pt-1">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={reminding}
                onClick={() => void handleRemind()}
                className="gap-1.5"
                data-testid="access-request-remind-btn"
              >
                {reminding ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <BellRing className="size-3.5" />
                )}
                <span>{t('accessRequest.remindBtn')}</span>
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={onAccessGranted}
                className="gap-1.5 text-muted-foreground"
              >
                <CheckCircle2 className="size-3.5" />
                <span>{t('accessRequest.recheckBtn')}</span>
              </Button>
            </div>
          </div>
        ) : (
          <form onSubmit={(e) => void handleSubmit(e)} className="mt-5 space-y-4">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">
                {t('accessRequest.selectTierLabel')}
              </label>
              <div className="grid grid-cols-2 gap-2">
                {REQUEST_TIERS.map((tier) => {
                  const active = selectedTier === tier
                  return (
                    <button
                      key={tier}
                      type="button"
                      onClick={() => setSelectedTier(tier)}
                      data-testid={`access-tier-${tier}`}
                      className={`flex flex-col items-start rounded-xl border px-3 py-2.5 text-left transition-colors ${
                        active
                          ? 'border-primary bg-primary/[0.06] text-foreground'
                          : 'border-border/80 bg-background hover:bg-muted/50 text-muted-foreground'
                      }`}
                    >
                      <span className="text-xs font-medium text-foreground">
                        {t(`accessRequest.tiers.${tier}`)}
                      </span>
                      <span className="mt-0.5 text-[11px] leading-snug text-muted-foreground">
                        {t(`accessRequest.tierDescs.${tier}`)}
                      </span>
                    </button>
                  )
                })}
              </div>
            </div>

            <div className="space-y-1.5">
              <label htmlFor="access-request-reason" className="text-xs font-medium text-foreground">
                {t('accessRequest.reasonLabel')}
              </label>
              <textarea
                id="access-request-reason"
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                onKeyDown={(e) => {
                  if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                    e.preventDefault()
                    void handleSubmit()
                  }
                }}
                rows={3}
                maxLength={500}
                placeholder={t('accessRequest.reasonPlaceholder')}
                className="w-full resize-none rounded-xl border border-input bg-background px-3 py-2 text-xs leading-relaxed outline-hidden focus-visible:ring-2 focus-visible:ring-ring/50"
              />
            </div>

            <div className="flex items-center justify-between gap-2 pt-1">
              <span className="text-[11px] text-muted-foreground">
                {t('accessRequest.approverCountHint', { count: probe.approverCount || 1 })}
              </span>
              <Button
                type="submit"
                size="sm"
                disabled={submitting}
                className="gap-1.5"
                data-testid="access-request-submit-btn"
              >
                {submitting ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Send className="size-3.5" />
                )}
                <span>{t('accessRequest.submitBtn')}</span>
              </Button>
            </div>
          </form>
        )}
      </div>
    </div>
  )
}
