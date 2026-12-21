import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Clock, Flame, Loader2, Settings2, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Badge } from '@/components/ui/badge'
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

interface RecycleBinBannerProps {
  canPurgeUsers: boolean
  onOpenRetentionConfig?: () => void
  onCompleted: (res: adminAPI.BulkUserOpResult) => void
}

const CONFIRM_PHRASE = 'PURGE EXPIRED'

export function RecycleBinBanner({
  canPurgeUsers,
  onOpenRetentionConfig,
  onCompleted,
}: RecycleBinBannerProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [purgeExpiredOpen, setPurgeExpiredOpen] = useState(false)
  const [confirmPhrase, setConfirmPhrase] = useState('')
  const [reason, setReason] = useState('')

  const summaryQ = useQuery({
    queryKey: ['admin-recycle-bin-summary'],
    queryFn: () => adminAPI.getRecycleBinSummary(),
    retry: false,
  })

  const purgeExpiredMut = useMutation({
    mutationFn: () => {
      const tok = bearerToken.trim()
      if (!tok) return Promise.reject(new Error(t('elevated.unlockRequired')))
      return adminAPI.purgeExpiredRecycleBin(tok, {
        confirmPhrase: confirmPhrase.trim(),
        reason: reason.trim() || undefined,
      })
    },
    onSuccess: (res) => {
      setPurgeExpiredOpen(false)
      setConfirmPhrase('')
      setReason('')
      void qc.invalidateQueries({ queryKey: ['admin-recycle-bin-summary'] })
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
      onCompleted({
        succeededUids: res.purgedUids ?? [],
        failed: res.failed ?? [],
      })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const summary = summaryQ.data

  return (
    <>
      <div
        className='flex flex-wrap items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/5 px-4 py-3 text-xs'
        data-testid='recycle-bin-banner'
      >
        <div className='space-y-1.5'>
          <div className='flex flex-wrap items-center gap-2 font-semibold text-foreground'>
            <Trash2 className='size-4 text-destructive' />
            <span>{t('users.recycleBin.title')}</span>
            {summary && (
              <>
                <Badge variant='secondary' className='font-mono tabular-nums text-[11px]'>
                  {t('users.recycleBin.totalBadge', { count: summary.totalSoftDeleted })}
                </Badge>
                {summary.expiredReadyToPurge > 0 && (
                  <Badge variant='destructive' className='font-mono tabular-nums text-[11px]'>
                    <AlertTriangle className='mr-1 size-3' />
                    {t('users.recycleBin.expiredBadge', { count: summary.expiredReadyToPurge })}
                  </Badge>
                )}
                {summary.expiringWithin7Days > 0 && (
                  <Badge
                    variant='outline'
                    className='border-amber-500/40 bg-amber-500/10 font-mono tabular-nums text-[11px] text-amber-800 dark:text-amber-300'
                  >
                    <Clock className='mr-1 size-3' />
                    {t('users.recycleBin.expiringSoonBadge', { count: summary.expiringWithin7Days })}
                  </Badge>
                )}
              </>
            )}
          </div>
          <p className='text-muted-foreground'>
            {summaryQ.isError ? (
              <span className='text-destructive'>{parseAdminError(summaryQ.error).message}</span>
            ) : summary ? (
              summary.autoPurgeEnabled
                ? t('users.recycleBin.policyAuto', { days: summary.retentionDays })
                : t('users.recycleBin.policyManual', { days: summary.retentionDays })
            ) : (
              t('users.recycleBin.loading')
            )}
          </p>
        </div>

        <div className='flex flex-wrap items-center gap-2'>
          {onOpenRetentionConfig && (
            <Button
              type='button'
              size='sm'
              variant='outline'
              className='h-8 gap-1.5 text-xs'
              onClick={onOpenRetentionConfig}
              data-testid='recycle-bin-policy-link'
            >
              <Settings2 className='size-3.5' />
              <span>{t('users.recycleBin.configurePolicy')}</span>
            </Button>
          )}
          {canPurgeUsers && (
            <Button
              type='button'
              size='sm'
              variant='destructive'
              className='h-8 gap-1.5 text-xs'
              disabled={!summary || summary.expiredReadyToPurge === 0}
              onClick={() => {
                setConfirmPhrase('')
                setReason('')
                setPurgeExpiredOpen(true)
              }}
              data-testid='recycle-bin-purge-expired-btn'
            >
              <Flame className='size-3.5' />
              <span>
                {summary
                  ? t('users.recycleBin.purgeExpiredBtn', { count: summary.expiredReadyToPurge })
                  : t('users.recycleBin.purgeExpiredBtn', { count: '—' as unknown as number })}
              </span>
            </Button>
          )}
        </div>
      </div>

      <Dialog open={purgeExpiredOpen} onOpenChange={(o) => !purgeExpiredMut.isPending && setPurgeExpiredOpen(o)}>
        <DialogContent className='sm:max-w-lg' data-testid='recycle-bin-purge-expired-dialog'>
          <DialogHeader>
            <DialogTitle className='flex items-center gap-2 text-destructive'>
              <Flame className='size-5' />
              <span>{t('users.recycleBin.purgeExpiredTitle')}</span>
            </DialogTitle>
            <DialogDescription>
              {t('users.recycleBin.purgeExpiredDesc', { count: summary?.expiredReadyToPurge ?? 0 })}
            </DialogDescription>
          </DialogHeader>

          <div className='space-y-3'>
            <ElevatedBearerBar description={t('users.purge.elevatedDesc')} />
            <div className='space-y-1'>
              <Label className='text-xs'>
                {t('users.recycleBin.confirmPhraseLabel', { phrase: CONFIRM_PHRASE })}
              </Label>
              <Input
                value={confirmPhrase}
                onChange={(e) => setConfirmPhrase(e.target.value)}
                placeholder={CONFIRM_PHRASE}
                data-testid='recycle-bin-purge-expired-phrase'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('users.softDelete.reasonLabel')}</Label>
              <Input
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                placeholder={t('users.purge.reasonPlaceholder')}
                data-testid='recycle-bin-purge-expired-reason'
              />
            </div>
          </div>

          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              disabled={purgeExpiredMut.isPending}
              onClick={() => setPurgeExpiredOpen(false)}
            >
              {t('common.cancel')}
            </Button>
            <Button
              type='button'
              variant='destructive'
              disabled={
                !bearerToken.trim() ||
                confirmPhrase.trim() !== CONFIRM_PHRASE ||
                purgeExpiredMut.isPending
              }
              onClick={() => purgeExpiredMut.mutate()}
              data-testid='recycle-bin-purge-expired-confirm'
            >
              {purgeExpiredMut.isPending && <Loader2 className='mr-1.5 size-4 animate-spin' />}
              {t('users.recycleBin.purgeExpiredConfirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
