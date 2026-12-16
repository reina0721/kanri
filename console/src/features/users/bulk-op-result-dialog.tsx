import { AlertTriangle, CheckCircle2, RotateCcw, XCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { BulkUserOpResult } from '@/lib/admin-api'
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

interface BulkOpResultDialogProps {
  open: boolean
  title: string
  result: BulkUserOpResult | null
  userLabels?: Record<number, string>
  onOpenChange: (open: boolean) => void
  onSelectFailed?: (failedUids: number[]) => void
}

export function BulkOpResultDialog({
  open,
  title,
  result,
  userLabels = {},
  onOpenChange,
  onSelectFailed,
}: BulkOpResultDialogProps) {
  const { t } = useTranslation()

  if (!result) return null
  const failedUids = result.failed.map((f) => f.uid)

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-lg' data-testid='bulk-op-result-dialog'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2'>
            {result.failed.length > 0 ? (
              <AlertTriangle className='size-5 text-amber-500' />
            ) : (
              <CheckCircle2 className='size-5 text-emerald-500' />
            )}
            <span>{title}</span>
          </DialogTitle>
          <DialogDescription>
            {t('users.bulkResult.summary', {
              succeeded: result.succeededUids.length,
              failed: result.failed.length,
            })}
          </DialogDescription>
        </DialogHeader>

        <div className='space-y-3'>
          <div className='flex flex-wrap items-center gap-2 text-xs'>
            <Badge variant='secondary' className='font-mono tabular-nums'>
              <CheckCircle2 className='mr-1 size-3 text-emerald-600' />
              {t('users.bulkResult.succeededBadge', { count: result.succeededUids.length })}
            </Badge>
            <Badge variant={result.failed.length > 0 ? 'destructive' : 'outline'} className='font-mono tabular-nums'>
              <XCircle className='mr-1 size-3' />
              {t('users.bulkResult.failedBadge', { count: result.failed.length })}
            </Badge>
          </div>

          {result.failed.length > 0 && (
            <div className='max-h-64 overflow-y-auto rounded-md border'>
              <table className='w-full text-left text-xs'>
                <thead className='sticky top-0 border-b bg-muted/60'>
                  <tr>
                    <th className='px-2.5 py-1.5 font-medium'>UID</th>
                    <th className='px-2.5 py-1.5 font-medium'>{t('users.bulkResult.code')}</th>
                    <th className='px-2.5 py-1.5 font-medium'>{t('users.bulkResult.reason')}</th>
                  </tr>
                </thead>
                <tbody className='divide-y'>
                  {result.failed.map((f) => (
                    <tr key={`${f.uid}-${f.code}`}>
                      <td className='px-2.5 py-1.5 font-mono tabular-nums'>
                        #{f.uid}
                        {userLabels[f.uid] ? ` (${userLabels[f.uid]})` : ''}
                      </td>
                      <td className='px-2.5 py-1.5 font-mono text-[11px] text-muted-foreground'>{f.code}</td>
                      <td className='px-2.5 py-1.5 text-destructive'>{f.message}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>

        <DialogFooter>
          {failedUids.length > 0 && onSelectFailed && (
            <Button
              type='button'
              variant='outline'
              onClick={() => {
                onSelectFailed(failedUids)
                onOpenChange(false)
              }}
              data-testid='bulk-result-select-failed-btn'
            >
              <RotateCcw className='mr-1.5 size-3.5' />
              {t('users.bulkResult.selectFailed')}
            </Button>
          )}
          <Button type='button' onClick={() => onOpenChange(false)}>
            {t('common.close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
