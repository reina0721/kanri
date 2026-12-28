'use client'

import { LockKeyhole, LockOpen, RefreshCw, ShieldAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { mapApiError } from '@/lib/api'
import { cn } from '@/lib/utils'
import {
  acquireNodeLock,
  releaseNodeLock,
  renewNodeLock,
  type NodeLockInfo,
} from '../api'

export interface LockStatusBarProps {
  spaceId: string
  nodeId: string
  lock: NodeLockInfo | null
  myAccountId?: string
  canEdit: boolean
  canForceUnlock?: boolean
  onLockChanged: (next: NodeLockInfo | null) => void
}

export function LockStatusBar({
  spaceId,
  nodeId,
  lock,
  myAccountId,
  canEdit,
  canForceUnlock = false,
  onLockChanged,
}: LockStatusBarProps) {
  const { t } = useTranslation('kanri')
  const [busy, setBusy] = useState(false)

  if (!lock) return null

  const isHolder = Boolean(myAccountId && lock.holderAccountId === myAccountId)
  const isExclusive = lock.kind === 'exclusive'
  const holderName = lock.holderName || lock.holderAccountId.slice(0, 8)

  const handleRenew = async () => {
    setBusy(true)
    try {
      const updated = await renewNodeLock(spaceId, nodeId, 30)
      onLockChanged(updated)
      toast.success(t('cloudDocs.locks.renewedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setBusy(false)
    }
  }

  const handleRelease = async (force: boolean) => {
    setBusy(true)
    try {
      await releaseNodeLock(spaceId, nodeId, force)
      onLockChanged(null)
      toast.success(t('cloudDocs.locks.releasedToast'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      data-testid="cloud-doc-lock-bar"
      className={cn(
        'flex flex-wrap items-center justify-between gap-2 rounded-xl border px-3.5 py-2 text-xs print:hidden',
        isExclusive && !isHolder
          ? 'border-destructive/35 bg-destructive/10 text-destructive'
          : 'border-amber-500/35 bg-amber-500/10 text-amber-900 dark:text-amber-200',
      )}
    >
      <div className="flex items-center gap-2">
        <LockKeyhole className="size-3.5 shrink-0" />
        <span className="font-medium">
          {isHolder
            ? t('cloudDocs.locks.heldByYou')
            : isExclusive
              ? t('cloudDocs.locks.exclusiveByOther', { name: holderName })
              : t('cloudDocs.locks.advisoryByOther', { name: holderName })}
        </span>
        {lock.reason && <span className="opacity-80">· {lock.reason}</span>}
      </div>

      <div className="flex items-center gap-1.5">
        {isHolder && (
          <>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => void handleRenew()}
              className="h-7 gap-1 bg-background/80 text-xs"
            >
              <RefreshCw className="size-3" />
              {t('cloudDocs.locks.renew')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => void handleRelease(false)}
              className="h-7 gap-1 bg-background/80 text-xs"
            >
              <LockOpen className="size-3" />
              {t('cloudDocs.locks.release')}
            </Button>
          </>
        )}
        {!isHolder && canForceUnlock && (
          <Button
            type="button"
            size="sm"
            variant="destructive"
            disabled={busy}
            onClick={() => void handleRelease(true)}
            className="h-7 gap-1 text-xs"
          >
            <ShieldAlert className="size-3" />
            {t('cloudDocs.locks.forceUnlock')}
          </Button>
        )}
        {!lock && canEdit && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={busy}
            onClick={async () => {
              setBusy(true)
              try {
                const acquired = await acquireNodeLock(spaceId, nodeId)
                onLockChanged(acquired)
                toast.success(t('cloudDocs.locks.acquiredToast'))
              } catch (err) {
                toast.error(mapApiError(err).message)
              } finally {
                setBusy(false)
              }
            }}
            className="h-7 text-xs"
          >
            {t('cloudDocs.locks.checkout')}
          </Button>
        )}
      </div>
    </div>
  )
}
