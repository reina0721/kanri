import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { AlertTriangle, Flame, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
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
import { DeleteImpactCard } from './delete-impact-card'

interface BulkPurgeDialogProps {
  open: boolean
  users: adminAPI.UserProfile[]
  maxBatchUsers: number
  onOpenChange: (open: boolean) => void
  onCompleted: (res: adminAPI.BulkUserOpResult) => void
}

export function BulkPurgeDialog({
  open,
  users,
  maxBatchUsers,
  onOpenChange,
  onCompleted,
}: BulkPurgeDialogProps) {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const [confirmPhrase, setConfirmPhrase] = useState('')
  const [reason, setReason] = useState('')

  const uids = users.map((u) => u.uid)
  const expectedPhrase = `PURGE ${uids.length}`
  const overLimit = uids.length > maxBatchUsers

  const impactQ = useQuery({
    queryKey: ['admin-bulk-delete-impact', uids.join(',')],
    queryFn: () => adminAPI.getBulkDeleteImpact(uids),
    enabled: open && uids.length > 0 && !overLimit,
    retry: false,
  })

  const bulkPurgeMut = useMutation({
    mutationFn: () => {
      const tok = bearerToken.trim()
      if (!tok) return Promise.reject(new Error(t('elevated.unlockRequired')))
      return adminAPI.bulkPurgeUsers(tok, {
        uids,
        confirmPhrase: confirmPhrase.trim(),
        reason: reason.trim() || undefined,
      })
    },
    onSuccess: (res) => {
      setConfirmPhrase('')
      setReason('')
      onOpenChange(false)
      onCompleted(res)
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleClose = (nextOpen: boolean) => {
    if (!nextOpen && !bulkPurgeMut.isPending) {
      setConfirmPhrase('')
      setReason('')
    }
    onOpenChange(nextOpen)
  }

  return (
    <Dialog open={open} onOpenChange={handleClose}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-lg' data-testid='users-bulk-purge-dialog'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2 text-destructive'>
            <Flame className='size-5' />
            <span>{t('users.bulkPurge.title', { count: uids.length })}</span>
          </DialogTitle>
          <DialogDescription>{t('users.bulkPurge.desc')}</DialogDescription>
        </DialogHeader>

        <div className='space-y-3'>
          {overLimit ? (
            <div className='flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/10 p-3 text-xs text-destructive'>
              <AlertTriangle className='mt-0.5 size-4 shrink-0' />
              <span>{t('users.bulkPurge.overLimit', { count: uids.length, max: maxBatchUsers })}</span>
            </div>
          ) : (
            <DeleteImpactCard loading={impactQ.isLoading} bulk={impactQ.data} />
          )}

          <ElevatedBearerBar description={t('users.purge.elevatedDesc')} />

          <div className='space-y-1'>
            <Label className='text-xs'>
              {t('users.bulkPurge.confirmPhraseLabel', { phrase: expectedPhrase })}
            </Label>
            <Input
              value={confirmPhrase}
              onChange={(e) => setConfirmPhrase(e.target.value)}
              placeholder={expectedPhrase}
              data-testid='users-bulk-purge-phrase'
            />
          </div>

          <div className='space-y-1'>
            <Label className='text-xs'>{t('users.softDelete.reasonLabel')}</Label>
            <Input
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              placeholder={t('users.purge.reasonPlaceholder')}
              data-testid='users-bulk-purge-reason'
            />
          </div>
        </div>

        <DialogFooter>
          <Button type='button' variant='outline' onClick={() => handleClose(false)} disabled={bulkPurgeMut.isPending}>
            {t('common.cancel')}
          </Button>
          <Button
            type='button'
            variant='destructive'
            disabled={
              overLimit ||
              uids.length === 0 ||
              !bearerToken.trim() ||
              confirmPhrase.trim() !== expectedPhrase ||
              bulkPurgeMut.isPending
            }
            onClick={() => bulkPurgeMut.mutate()}
            data-testid='users-bulk-purge-confirm'
          >
            {bulkPurgeMut.isPending && <Loader2 className='mr-1.5 size-4 animate-spin' />}
            {t('users.bulkPurge.confirmBtn', { count: uids.length })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
