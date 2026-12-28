import { AlertTriangle, RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { parseAdminError } from '@/lib/api-client'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { TableCell, TableRow } from '@/components/ui/table'

interface QueryErrorBannerProps {
  error: unknown
  onRetry?: () => void
  isRetrying?: boolean
  fallbackMessage?: string
  className?: string
  testId?: string
}

export function QueryErrorBanner({
  error,
  onRetry,
  isRetrying,
  fallbackMessage,
  className,
  testId,
}: QueryErrorBannerProps) {
  const { t } = useTranslation()
  const message = parseAdminError(error, fallbackMessage || t('common.loadError')).message

  return (
    <div
      role='alert'
      data-testid={testId}
      className={cn(
        'flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/5 px-3.5 py-2.5 text-xs text-destructive',
        className,
      )}
    >
      <div className='flex min-w-0 items-center gap-2'>
        <AlertTriangle className='size-4 shrink-0' />
        <span className='break-words'>{message}</span>
      </div>
      {onRetry && (
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={isRetrying}
          onClick={onRetry}
          className='h-7 gap-1.5 border-destructive/30 text-xs text-foreground hover:bg-destructive/10'
        >
          <RefreshCw className={cn('size-3', isRetrying && 'animate-spin')} />
          <span>{t('common.retry')}</span>
        </Button>
      )}
    </div>
  )
}

interface QueryErrorTableRowProps {
  colSpan: number
  error: unknown
  onRetry?: () => void
  isRetrying?: boolean
  fallbackMessage?: string
  testId?: string
}

export function QueryErrorTableRow({
  colSpan,
  error,
  onRetry,
  isRetrying,
  fallbackMessage,
  testId,
}: QueryErrorTableRowProps) {
  const { t } = useTranslation()
  const message = parseAdminError(error, fallbackMessage || t('common.loadError')).message

  return (
    <TableRow data-testid={testId}>
      <TableCell colSpan={colSpan} className='py-8 text-center'>
        <div role='alert' className='inline-flex flex-col items-center gap-2 text-xs'>
          <div className='inline-flex items-center gap-1.5 text-destructive'>
            <AlertTriangle className='size-4 shrink-0' />
            <span>{message}</span>
          </div>
          {onRetry && (
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={isRetrying}
              onClick={onRetry}
              className='h-7 gap-1.5 text-xs'
            >
              <RefreshCw className={cn('size-3', isRetrying && 'animate-spin')} />
              <span>{t('common.retry')}</span>
            </Button>
          )}
        </div>
      </TableCell>
    </TableRow>
  )
}
