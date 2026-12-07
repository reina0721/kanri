import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Laptop, Unlink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

export function SyncClientsPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [accountFilter, setAccountFilter] = useState('')

  const clientsQ = useQuery({
    queryKey: ['admin-sync-clients', accountFilter],
    queryFn: () =>
      adminAPI.adminListSyncClients({
        accountId: accountFilter.trim() || undefined,
        page: 1,
        pageSize: 100,
      }),
  })

  const handleRevoke = async (clientId: string) => {
    await adminAPI.adminRevokeSyncClient(clientId)
    toast.success(t('syncClients.revoked'))
    void qc.invalidateQueries({ queryKey: ['admin-sync-clients'] })
  }

  const items = clientsQ.data?.items ?? []

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('syncClients.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('syncClients.subtitle')}</p>
        </div>

        <Input
          value={accountFilter}
          onChange={(e) => setAccountFilter(e.target.value)}
          placeholder='Filter by AccountID...'
          className='max-w-sm'
        />

        <div className='rounded-lg border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('syncClients.deviceCol')}</TableHead>
                <TableHead>{t('syncClients.accountCol')}</TableHead>
                <TableHead>{t('syncClients.platformCol')}</TableHead>
                <TableHead>{t('syncClients.lastSeenCol')}</TableHead>
                <TableHead className='text-right'>{t('common.actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className='py-10 text-center text-muted-foreground'>
                    {t('common.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                items.map((c) => (
                  <TableRow key={c.clientId}>
                    <TableCell>
                      <div className='flex items-center gap-2 font-medium'>
                        <Laptop className='size-4 text-primary' />
                        <span>{c.deviceName}</span>
                      </div>
                      <div className='font-mono text-xs text-muted-foreground'>
                        {c.rootPathHint || c.clientId}
                      </div>
                    </TableCell>
                    <TableCell className='font-mono text-xs'>{c.accountId}</TableCell>
                    <TableCell>
                      <Badge variant='outline'>
                        {c.platform} {c.appVersion}
                      </Badge>
                    </TableCell>
                    <TableCell className='text-xs text-muted-foreground'>
                      {c.lastSeenAt ? new Date(c.lastSeenAt).toLocaleString() : '—'}
                    </TableCell>
                    <TableCell className='text-right'>
                      {c.revokedAt ? (
                        <Badge variant='secondary'>Revoked</Badge>
                      ) : (
                        <Button
                          size='sm'
                          variant='destructive'
                          className='h-7 gap-1 text-xs'
                          onClick={() => void handleRevoke(c.clientId)}
                        >
                          <Unlink className='size-3.5' />
                          <span>{t('syncClients.revoke')}</span>
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </div>
      </Main>
    </>
  )
}
