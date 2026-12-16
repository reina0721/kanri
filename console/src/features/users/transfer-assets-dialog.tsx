import { useCallback, useState } from 'react'
import { ArrowRightLeft, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminUserOptions } from '@/lib/entity-pickers'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'

interface TransferAssetsDialogProps {
  open: boolean
  user: adminAPI.UserProfile | null
  onOpenChange: (open: boolean) => void
  onCompleted: () => void
}

export function TransferAssetsDialog({
  open,
  user,
  onOpenChange,
  onCompleted,
}: TransferAssetsDialogProps) {
  const { t } = useTranslation()
  const [targetId, setTargetId] = useState('')
  const [targetLabel, setTargetLabel] = useState('')
  const [keepPreviousAs, setKeepPreviousAs] = useState<'none' | 'editor' | 'viewer'>('none')
  const [includeNodes, setIncludeNodes] = useState(true)
  const [submitting, setSubmitting] = useState(false)

  const fetchTargetUsers = useCallback(
    async (params: { q: string; page: number; pageSize: number }) => {
      const res = await fetchAdminUserOptions(params)
      if (!user) return res
      return {
        ...res,
        items: res.items.filter((item) => item.value !== user.accountId),
      }
    },
    [user],
  )

  const handleClose = (nextOpen: boolean) => {
    if (!nextOpen && !submitting) {
      setTargetId('')
      setTargetLabel('')
      setKeepPreviousAs('none')
      setIncludeNodes(true)
    }
    onOpenChange(nextOpen)
  }

  const handleTransfer = async () => {
    if (!user || !targetId) return
    setSubmitting(true)
    try {
      const res = await adminAPI.transferUserSpaceAssets(user.accountId, {
        targetAccountId: targetId,
        keepPreviousAs,
        includeNodes,
      })
      toast.success(
        t('users.transfer.success', {
          spaces: res.transferredSpaces,
          nodes: res.transferredNodes,
        }),
      )
      onCompleted()
      handleClose(false)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleClose}>
      <DialogContent className='sm:max-w-md' data-testid='transfer-assets-dialog'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2'>
            <ArrowRightLeft className='size-5 text-primary' />
            <span>{t('users.transfer.title')}</span>
          </DialogTitle>
          <DialogDescription>
            {t('users.transfer.desc', {
              user: user?.nickname || user?.username || `#${user?.uid ?? ''}`,
            })}
          </DialogDescription>
        </DialogHeader>

        <div className='space-y-4'>
          <div className='space-y-1.5'>
            <Label>{t('users.transfer.targetUser')}</Label>
            <RemoteEntityCombobox
              queryKeyPrefix={`transfer-target-${user?.accountId ?? 'none'}`}
              fetchPage={fetchTargetUsers}
              value={targetId}
              selectedLabel={targetLabel}
              onChange={(val, opt) => {
                setTargetId(val)
                setTargetLabel(opt?.label ?? '')
              }}
              placeholder={t('users.transfer.targetPlaceholder')}
              testId='transfer-assets-target'
            />
          </div>

          <div className='space-y-1.5'>
            <Label>{t('users.transfer.previousOwnerRole')}</Label>
            <Select
              value={keepPreviousAs}
              onValueChange={(v) => setKeepPreviousAs(v as 'none' | 'editor' | 'viewer')}
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value='none'>{t('users.transfer.keepNone')}</SelectItem>
                <SelectItem value='editor'>{t('users.transfer.keepEditor')}</SelectItem>
                <SelectItem value='viewer'>{t('users.transfer.keepViewer')}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className='flex items-center justify-between rounded-md border px-3 py-2'>
            <div className='space-y-0.5'>
              <Label className='text-xs font-medium'>{t('users.transfer.includeNodes')}</Label>
              <p className='text-[11px] text-muted-foreground'>{t('users.transfer.includeNodesHint')}</p>
            </div>
            <Switch checked={includeNodes} onCheckedChange={setIncludeNodes} />
          </div>
        </div>

        <DialogFooter>
          <Button type='button' variant='outline' onClick={() => handleClose(false)} disabled={submitting}>
            {t('common.cancel')}
          </Button>
          <Button
            type='button'
            onClick={() => void handleTransfer()}
            disabled={!targetId || submitting}
            data-testid='transfer-assets-confirm-btn'
          >
            {submitting && <Loader2 className='mr-1.5 size-4 animate-spin' />}
            {t('users.transfer.confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
