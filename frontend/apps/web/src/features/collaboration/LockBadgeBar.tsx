'use client'

import './i18n'
import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Clock, LockKeyhole, LockOpen, RefreshCw, ShieldAlert } from 'lucide-react'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { realtimeClient } from '@/lib/realtime/realtimeClient'
import { cn, formatDateTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { acquireNodeLock, getNodeLock, releaseNodeLock, renewNodeLock } from './api'
import { useResolvedUsers } from './userCache'
import type { LockKind, NodeLock } from './types'

const TTL_PRESETS = [15, 30, 60, 120, 240] as const

function isLockActive(lock: NodeLock | null | undefined, nowMs: number): boolean {
  if (!lock) return false
  if (!lock.expiresAt) return true
  const ms = Date.parse(lock.expiresAt)
  return !Number.isFinite(ms) || ms > nowMs
}

function formatRemainingDuration(expiresAt: string, nowMs: number): string {
  const target = Date.parse(expiresAt)
  if (!Number.isFinite(target)) return ''
  const diffSec = Math.max(0, Math.floor((target - nowMs) / 1000))
  if (diffSec <= 0) return '0m'
  const hours = Math.floor(diffSec / 3600)
  const mins = Math.ceil((diffSec % 3600) / 60)
  if (hours > 0) return `${hours}h ${mins % 60}m`
  return `${Math.max(1, mins)}m`
}

export interface LockBadgeBarProps {
  spaceId: string
  nodeId: string
  canEdit: boolean
  canManageAcl: boolean
  compact?: boolean
  variant?: 'bar' | 'topbar-pill'
  checkoutOpen?: boolean
  onCheckoutOpenChange?: (open: boolean) => void
  onLockChanged?: (lock: NodeLock | null) => void
}

export function LockBadgeBar({
  spaceId,
  nodeId,
  canEdit,
  canManageAcl,
  compact = false,
  variant = 'bar',
  checkoutOpen: controlledCheckoutOpen,
  onCheckoutOpenChange,
  onLockChanged,
}: LockBadgeBarProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig, profile } = useBootstrap()
  const locksEnabled = siteConfig.features.locksEnabled ?? true
  const currentAccountId = profile?.accountId ?? ''

  const [nowMs, setNowMs] = useState(() => Date.now())
  const [internalCheckoutOpen, setInternalCheckoutOpen] = useState(false)
  const checkoutOpen = controlledCheckoutOpen ?? internalCheckoutOpen
  const setCheckoutOpen = (next: boolean) => {
    setInternalCheckoutOpen(next)
    onCheckoutOpenChange?.(next)
  }
  const [lockKind, setLockKind] = useState<LockKind>('exclusive')
  const [ttlMinutes, setTtlMinutes] = useState<number>(30)
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [forceUnlockOpen, setForceUnlockOpen] = useState(false)

  const lockQ = useQuery({
    queryKey: ['node-lock', spaceId, nodeId],
    queryFn: ({ signal }) => getNodeLock(spaceId, nodeId, signal),
    enabled: Boolean(locksEnabled && spaceId && nodeId),
    staleTime: 15_000,
    retry: false,
  })

  const rawLock = lockQ.data?.locked ? lockQ.data.lock : null
  const { getUser, getDisplayName } = useResolvedUsers(rawLock?.holderId ? [rawLock.holderId] : [])

  useEffect(() => {
    if (!locksEnabled || !spaceId || !nodeId) return
    return realtimeClient.subscribe((msg) => {
      if (msg.type.toLowerCase().includes('lock') && msg.nodeId === nodeId) {
        void queryClient.invalidateQueries({ queryKey: ['node-lock', spaceId, nodeId] })
      }
    })
  }, [locksEnabled, spaceId, nodeId, queryClient])

  useEffect(() => {
    if (!rawLock) return
    const timer = window.setInterval(() => setNowMs(Date.now()), 15_000)
    return () => window.clearInterval(timer)
  }, [rawLock])

  const activeLock = isLockActive(rawLock, nowMs) ? rawLock : null

  useEffect(() => {
    onLockChanged?.(activeLock)
  }, [activeLock, onLockChanged])

  if (!locksEnabled) return null

  const isHolder = Boolean(activeLock && currentAccountId && activeLock.holderId === currentAccountId)
  const isExclusive = activeLock?.kind === 'exclusive'
  const holderCard = getUser(activeLock?.holderId)
  const holderName = getDisplayName(activeLock?.holderId, activeLock?.holderName)
  const remaining = activeLock?.expiresAt ? formatRemainingDuration(activeLock.expiresAt, nowMs) : ''

  const updateCache = (nextLock: NodeLock | null) => {
    queryClient.setQueryData(['node-lock', spaceId, nodeId], {
      locked: Boolean(nextLock),
      lock: nextLock,
    })
    onLockChanged?.(nextLock)
  }

  const handleCheckout = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      const acquired = await acquireNodeLock(spaceId, nodeId, {
        kind: lockKind,
        ttlMinutes,
        reason: reason.trim() || undefined,
      })
      updateCache(acquired)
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
      const renewed = await renewNodeLock(spaceId, nodeId, ttlMinutes)
      updateCache(renewed)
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
      await releaseNodeLock(spaceId, nodeId, force)
      updateCache(null)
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
        {variant !== 'topbar-pill' && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-7 gap-1.5 text-xs"
            onClick={() => setCheckoutOpen(true)}
            data-testid="checkout-lock-btn"
          >
            <LockKeyhole className="size-3.5" />
            <span>{t('locks.checkoutBtn')}</span>
          </Button>
        )}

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
                  {(['exclusive', 'advisory'] as const).map((kind) => {
                    const selected = lockKind === kind
                    return (
                      <button
                        key={kind}
                        type="button"
                        onClick={() => setLockKind(kind)}
                        data-testid={`lock-kind-${kind}`}
                        className={cn(
                          'flex flex-col items-start rounded-lg border p-2.5 text-left transition-colors',
                          selected
                            ? 'border-primary bg-primary/8 text-foreground'
                            : 'border-border bg-background text-muted-foreground hover:bg-muted/50',
                        )}
                      >
                        <span className="text-xs font-semibold text-foreground">
                          {kind === 'exclusive'
                            ? t('locks.kindExclusive')
                            : t('locks.kindAdvisory')}
                        </span>
                        <span className="mt-0.5 text-[11px] leading-snug text-muted-foreground">
                          {kind === 'exclusive'
                            ? t('locks.kindExclusiveDesc')
                            : t('locks.kindAdvisoryDesc')}
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="lock-ttl-select" className="text-xs">
                  {t('locks.ttlLabel')}
                </Label>
                <select
                  id="lock-ttl-select"
                  value={ttlMinutes}
                  onChange={(e) => setTtlMinutes(Number(e.target.value) || 30)}
                  className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                  data-testid="lock-ttl-select"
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
                <Button type="button" variant="outline" onClick={() => setCheckoutOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type="submit" disabled={busy} data-testid="checkout-lock-submit">
                  {busy ? t('common.saving') : t('locks.checkoutConfirmBtn')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </>
    )
  }

  if (variant === 'topbar-pill') {
    return (
      <>
        <Popover>
          <PopoverTrigger asChild>
            <button
              type="button"
              data-testid="lock-badge-bar"
              className={cn(
                'inline-flex h-6 shrink-0 items-center gap-1.5 rounded-full border px-2 text-[11px] font-medium transition-colors cursor-pointer',
                isExclusive && !isHolder
                  ? 'border-destructive/40 bg-destructive/10 text-destructive hover:bg-destructive/15 dark:text-red-200'
                  : 'border-amber-500/40 bg-amber-500/10 text-amber-900 hover:bg-amber-500/15 dark:text-amber-200',
              )}
            >
              <LockKeyhole className="size-3 shrink-0" />
              <span className="max-w-[110px] truncate" data-testid="lock-holder-name">
                {isHolder ? t('locks.checkedOutByYou') : holderName}
              </span>
              {remaining && (
                <span className="tabular-nums opacity-80" data-testid="lock-expiry-countdown">
                  {remaining}
                </span>
              )}
            </button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-72 space-y-3 p-3 text-xs">
            <div className="flex items-center justify-between gap-2">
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
              {remaining && (
                <span
                  className="tabular-nums inline-flex items-center gap-1 text-[11px] text-muted-foreground"
                  title={formatDateTime(activeLock.expiresAt, i18n.language)}
                >
                  <Clock className="size-3" />
                  {t('locks.expiresIn', { duration: remaining })}
                </span>
              )}
            </div>
            <div className="flex items-center gap-2">
              <Avatar className="size-6">
                {holderCard?.avatar && (
                  <AvatarImage src={resolveApiUrl(holderCard.avatar)} alt={holderName} />
                )}
                <AvatarFallback className="text-[10px]">
                  {holderName[0]?.toUpperCase() || '?'}
                </AvatarFallback>
              </Avatar>
              <div className="min-w-0 flex-1">
                <p className="truncate font-medium text-foreground">
                  {isHolder
                    ? t('locks.checkedOutByYou')
                    : t('locks.checkedOutBy', { name: holderName })}
                </p>
                {activeLock.reason && (
                  <p className="truncate text-[11px] text-muted-foreground">{activeLock.reason}</p>
                )}
              </div>
            </div>
            {(isHolder || (!isHolder && canManageAcl)) && (
              <div className="flex items-center justify-end gap-1.5 border-t pt-2">
                {isHolder && (
                  <>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 gap-1 px-2 text-xs"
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
                      className="h-7 gap-1 px-2 text-xs"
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
                    className="h-7 gap-1 px-2 text-xs"
                    disabled={busy}
                    onClick={() => setForceUnlockOpen(true)}
                    data-testid="lock-force-unlock-btn"
                  >
                    <ShieldAlert className="size-3" />
                    <span>{t('locks.forceUnlockBtn')}</span>
                  </Button>
                )}
              </div>
            )}
          </PopoverContent>
        </Popover>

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
                className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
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

  return (
    <>
      <div
        data-testid="lock-badge-bar"
        className={cn(
          'flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-1.5 text-xs',
          isExclusive && !isHolder
            ? 'border-destructive/40 bg-destructive/10 text-destructive dark:text-red-200'
            : 'border-amber-500/40 bg-amber-500/10 text-amber-900 dark:text-amber-200',
          compact && 'px-2.5 py-1',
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
            <Avatar className="size-4">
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
              className="tabular-nums inline-flex items-center gap-1 text-[11px] opacity-85"
              title={formatDateTime(activeLock.expiresAt, i18n.language)}
              data-testid="lock-expiry-countdown"
            >
              <Clock className="size-3" />
              {t('locks.expiresIn', { duration: remaining })}
            </span>
          )}
          {activeLock.reason && (
            <span className="truncate text-[11px] opacity-85">· {activeLock.reason}</span>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {isHolder && (
            <>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-6 gap-1 bg-background/80 px-2 text-xs"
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
                className="h-6 gap-1 bg-background/80 px-2 text-xs"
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
              className="h-6 gap-1 px-2 text-xs"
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
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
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
