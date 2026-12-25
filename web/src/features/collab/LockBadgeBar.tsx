import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kanri/design-system/office'
import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as locksAPI from '@/lib/api/locks'
import type { LockKind, NodeLock } from '@kanri/contracts-sdk'
import { formatDateTime } from '@/lib/dateLocale'
import { cn } from '@/lib/utils'
import { isLockActive, useLocksStore } from '@/stores/locks'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { Clock, LockKeyhole, LockOpen, RefreshCw, ShieldAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

const TTL_PRESETS = [15, 30, 60, 120, 240] as const

function formatRemainingDuration(expiresAt: string, nowMs = Date.now()): string {
  const target = Date.parse(expiresAt)
  if (Number.isNaN(target)) return ''
  const diffSec = Math.max(0, Math.floor((target - nowMs) / 1000))
  if (diffSec <= 0) return '0m'
  const hours = Math.floor(diffSec / 3600)
  const mins = Math.ceil((diffSec % 3600) / 60)
  if (hours > 0) {
    return `${hours}h ${mins % 60}m`
  }
  return `${Math.max(1, mins)}m`
}

interface LockBadgeBarProps {
  spaceId: string
  nodeId: string
  canEdit: boolean
  canManageAcl: boolean
  compact?: boolean
  onLockChanged?: (lock: NodeLock | null) => void
}

export function LockBadgeBar({
  spaceId,
  nodeId,
  canEdit,
  canManageAcl,
  compact = false,
  onLockChanged,
}: LockBadgeBarProps) {
  const { t, i18n } = useTranslation('kanri')
  const locksEnabled = useSiteConfigStore((s) => s.config.features.locksEnabled)
  const currentAccountId = useSessionStore((s) => s.profile?.accountId || '')
  const rawLock = useLocksStore((s) => s.locksBySpace[spaceId]?.[nodeId] ?? null)
  const refreshNodeLock = useLocksStore((s) => s.refreshNodeLock)
  const setNodeLock = useLocksStore((s) => s.setNodeLock)
  const clearNodeLock = useLocksStore((s) => s.clearNodeLock)
  const usersById = useUserDirectoryStore((s) => s.usersById)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)

  const [nowMs, setNowMs] = useState(() => Date.now())
  const [checkoutOpen, setCheckoutOpen] = useState(false)
  const [lockKind, setLockKind] = useState<LockKind>('exclusive')
  const [ttlMinutes, setTtlMinutes] = useState<number>(30)
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [forceUnlockOpen, setForceUnlockOpen] = useState(false)

  useEffect(() => {
    if (!locksEnabled || !spaceId || !nodeId) return
    void refreshNodeLock(spaceId, nodeId)
  }, [locksEnabled, spaceId, nodeId, refreshNodeLock])

  useEffect(() => {
    if (!rawLock?.holderId) return
    void resolveIds([rawLock.holderId])
  }, [rawLock?.holderId, resolveIds])

  useEffect(() => {
    if (!rawLock) return
    const timer = window.setInterval(() => {
      setNowMs(Date.now())
    }, 15_000)
    return () => window.clearInterval(timer)
  }, [rawLock])

  if (!locksEnabled) return null

  const activeLock = isLockActive(rawLock, nowMs) ? rawLock : null
  const isHolder = Boolean(activeLock && currentAccountId && activeLock.holderId === currentAccountId)
  const isExclusive = activeLock?.kind === 'exclusive'
  const holderCard = activeLock?.holderId ? usersById[activeLock.holderId] : undefined
  const holderName =
    holderCard?.nickname?.trim() ||
    holderCard?.username?.trim() ||
    (activeLock?.holderId ? activeLock.holderId.slice(0, 8) : '')
  const remaining = activeLock?.expiresAt ? formatRemainingDuration(activeLock.expiresAt, nowMs) : ''

  const handleCheckout = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      const acquired = await locksAPI.acquireNodeLock(spaceId, nodeId, {
        kind: lockKind,
        ttlMinutes,
        reason: reason.trim() || undefined,
      })
      setNodeLock(acquired)
      onLockChanged?.(acquired)
      setCheckoutOpen(false)
      setReason('')
      toast.success(t('locks.acquiredToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusy(false)
    }
  }

  const handleRenew = async () => {
    setBusy(true)
    try {
      const renewed = await locksAPI.renewNodeLock(spaceId, nodeId, ttlMinutes)
      setNodeLock(renewed)
      onLockChanged?.(renewed)
      toast.success(t('locks.renewedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusy(false)
    }
  }

  const handleRelease = async (force: boolean) => {
    setBusy(true)
    try {
      await locksAPI.releaseNodeLock(spaceId, nodeId, force)
      clearNodeLock(spaceId, nodeId)
      onLockChanged?.(null)
      setForceUnlockOpen(false)
      toast.success(force ? t('locks.forceUnlockedToast') : t('locks.releasedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusy(false)
    }
  }

  if (!activeLock) {
    if (!canEdit) return null
    return (
      <>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="gap-1.5"
          onClick={() => setCheckoutOpen(true)}
          data-testid="doc-checkout-btn"
        >
          <LockKeyhole className="size-3.5" />
          <span>{t('locks.checkoutBtn')}</span>
        </Button>

        <Dialog open={checkoutOpen} onOpenChange={setCheckoutOpen}>
          <DialogContent className="sm:max-w-md" data-testid="checkout-lock-dialog">
            <DialogHeader>
              <DialogTitle className="flex items-center gap-2">
                <LockKeyhole className="size-4 text-primary" />
                <span>{t('locks.checkoutDialogTitle')}</span>
              </DialogTitle>
              <DialogDescription>{t('locks.checkoutDialogDesc')}</DialogDescription>
            </DialogHeader>
            <form onSubmit={(e) => void handleCheckout(e)} className="space-y-4">
              <div className="space-y-2">
                <Label className="text-xs">{t('locks.kindLabel')}</Label>
                <div className="grid grid-cols-2 gap-2">
                  {(
                    [
                      {
                        kind: 'exclusive',
                        title: t('locks.kindExclusive'),
                        desc: t('locks.kindExclusiveDesc'),
                      },
                      {
                        kind: 'advisory',
                        title: t('locks.kindAdvisory'),
                        desc: t('locks.kindAdvisoryDesc'),
                      },
                    ] as const
                  ).map((opt) => (
                    <button
                      key={opt.kind}
                      type="button"
                      data-testid={`lock-kind-${opt.kind}`}
                      onClick={() => setLockKind(opt.kind)}
                      className={cn(
                        'rounded-lg border p-2.5 text-left transition-colors',
                        lockKind === opt.kind
                          ? 'border-primary bg-primary/5 ring-1 ring-primary/40'
                          : 'border-border hover:bg-muted/40',
                      )}
                    >
                      <p className="text-xs font-semibold">{opt.title}</p>
                      <p className="mt-0.5 text-[11px] text-muted-foreground">{opt.desc}</p>
                    </button>
                  ))}
                </div>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="lock-ttl-select" className="text-xs">
                  {t('locks.ttlLabel')}
                </Label>
                <select
                  id="lock-ttl-select"
                  value={ttlMinutes}
                  onChange={(e) => setTtlMinutes(Number(e.target.value))}
                  data-testid="lock-ttl-select"
                  className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                >
                  {TTL_PRESETS.map((mins) => (
                    <option key={mins} value={mins}>
                      {t('locks.ttlMinutesOption', { minutes: mins })}
                    </option>
                  ))}
                </select>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="lock-reason-input" className="text-xs">
                  {t('locks.reasonLabel')}
                </Label>
                <Input
                  id="lock-reason-input"
                  value={reason}
                  onChange={(e) => setReason(e.target.value)}
                  placeholder={t('locks.reasonPlaceholder')}
                  maxLength={200}
                  data-testid="lock-reason-input"
                />
              </div>

              <DialogFooter>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setCheckoutOpen(false)}
                >
                  {t('common.cancel')}
                </Button>
                <Button
                  type="submit"
                  disabled={busy}
                  data-testid="checkout-lock-submit"
                >
                  {busy ? t('common.saving') : t('locks.checkoutConfirmBtn')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </>
    )
  }

  return (
    <>
      <div
        data-testid="lock-badge-bar"
        className={cn(
          'flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs',
          isExclusive && !isHolder
            ? 'border-destructive/40 bg-destructive/10 text-destructive dark:text-red-200'
            : 'border-amber-500/40 bg-amber-500/10 text-amber-900 dark:text-amber-200',
          compact && 'py-1.5',
        )}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <LockKeyhole className="size-3.5 shrink-0" />
          <span
            className={cn(
              'rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide',
              isExclusive
                ? 'bg-destructive/15 text-destructive dark:bg-red-500/20 dark:text-red-200'
                : 'bg-amber-500/20 text-amber-900 dark:text-amber-100',
            )}
            data-testid="lock-kind-pill"
          >
            {isExclusive ? t('locks.kindExclusive') : t('locks.kindAdvisory')}
          </span>
          <span className="inline-flex items-center gap-1.5 font-medium">
            <Avatar className="h-4 w-4">
              {holderCard?.avatar && (
                <AvatarImage src={resolveApiUrl(holderCard.avatar)} alt={holderName} />
              )}
              <AvatarFallback className="text-[9px]">
                {holderName[0]?.toUpperCase() || '?'}
              </AvatarFallback>
            </Avatar>
            <span data-testid="lock-holder-name">
              {isHolder
                ? t('locks.checkedOutByYou')
                : t('locks.checkedOutBy', { name: holderName })}
            </span>
          </span>
          {remaining && (
            <span
              className="inline-flex items-center gap-1 text-[11px] opacity-85"
              title={formatDateTime(activeLock.expiresAt, i18n.language)}
              data-testid="lock-expiry-countdown"
            >
              <Clock className="size-3" />
              {t('locks.expiresIn', { duration: remaining })}
            </span>
          )}
          {activeLock.reason && (
            <span className="truncate text-[11px] opacity-85">
              · {activeLock.reason}
            </span>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {isHolder && (
            <>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 bg-background/80 text-xs"
                disabled={busy}
                onClick={() => void handleRenew()}
                data-testid="lock-renew-btn"
              >
                <RefreshCw className="size-3" />
                <span>{t('locks.renewBtn')}</span>
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 bg-background/80 text-xs"
                disabled={busy}
                onClick={() => void handleRelease(false)}
                data-testid="lock-release-btn"
              >
                <LockOpen className="size-3" />
                <span>{t('locks.releaseBtn')}</span>
              </Button>
            </>
          )}
          {!isHolder && canManageAcl && (
            <Button
              type="button"
              size="sm"
              variant="destructive"
              className="h-7 gap-1 text-xs"
              disabled={busy}
              onClick={() => setForceUnlockOpen(true)}
              data-testid="lock-force-unlock-btn"
            >
              <ShieldAlert className="size-3" />
              <span>{t('locks.forceUnlockBtn')}</span>
            </Button>
          )}
        </div>
      </div>

      <AlertDialog open={forceUnlockOpen} onOpenChange={setForceUnlockOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('locks.forceUnlockConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('locks.forceUnlockConfirmDesc', { name: holderName })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              disabled={busy}
              onClick={() => void handleRelease(true)}
              data-testid="lock-force-unlock-confirm-btn"
            >
              {t('locks.forceUnlockBtn')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
