import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Laptop, RefreshCw, ShieldAlert, Unlink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

export function SyncClientsPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [accountFilter, setAccountFilter] = useState('')
  const [platformFilter, setPlatformFilter] = useState('')
  const [includeRevoked, setIncludeRevoked] = useState(false)
  const [revokeTarget, setRevokeTarget] = useState<adminAPI.SyncClient | null>(null)
  const [wipeTarget, setWipeTarget] = useState<adminAPI.SyncClient | null>(null)

  const clientsQ = useQuery({
    queryKey: ['admin-sync-clients', accountFilter, includeRevoked],
    queryFn: () =>
      adminAPI.adminListSyncClients({
        accountId: accountFilter || undefined,
        includeRevoked,
        page: 1,
        pageSize: 100,
      }),
  })

  const usersQ = useQuery({
    queryKey: ['admin-users', 'lookup'],
    queryFn: () => adminAPI.listAdminUsers({ page: 1, pageSize: 100 }),
  })

  const spacesQ = useQuery({
    queryKey: ['admin-spaces', { includeArchived: true }],
    queryFn: () => adminAPI.adminListSpaces(true),
  })

  const revokeMut = useMutation({
    mutationFn: (clientId: string) => adminAPI.adminRevokeSyncClient(clientId),
    onSuccess: () => {
      toast.success(t('syncClients.revoked'))
      setRevokeTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-sync-clients'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const wipeMut = useMutation({
    mutationFn: (clientId: string) => adminAPI.adminRemoteWipeSyncClient(clientId),
    onSuccess: () => {
      toast.success(t('syncClients.wipedToast'))
      setWipeTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-sync-clients'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const users = useMemo(() => usersQ.data?.items ?? [], [usersQ.data?.items])
  const usersById = useMemo(
    () => Object.fromEntries(users.map((u) => [u.accountId, u])),
    [users],
  )
  const spacesById = useMemo(
    () => Object.fromEntries((spacesQ.data ?? []).map((sp) => [sp.spaceId, sp])),
    [spacesQ.data],
  )

  const items = useMemo(() => {
    const rawItems = clientsQ.data?.items ?? []
    if (!platformFilter) return rawItems
    return rawItems.filter((c) => (c.platform || '').toLowerCase() === platformFilter)
  }, [clientsQ.data?.items, platformFilter])

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('syncClients.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('syncClients.subtitle')}</p>
          </div>
          <Button
            variant='outline'
            size='sm'
            onClick={() => void clientsQ.refetch()}
            disabled={clientsQ.isFetching}
          >
            <RefreshCw className={`mr-1.5 size-3.5 ${clientsQ.isFetching ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </Button>
        </div>

        <div className='flex flex-wrap items-center gap-3'>
          <select
            value={accountFilter}
            onChange={(e) => setAccountFilter(e.target.value)}
            className='flex h-9 min-w-[220px] rounded-md border border-input bg-background px-3 text-sm'
            data-testid='sync-filter-user'
          >
            <option value=''>{t('syncClients.allEmployees')}</option>
            {users.map((u) => (
              <option key={u.accountId} value={u.accountId}>
                {u.nickname || u.username} ({u.email})
              </option>
            ))}
          </select>

          <select
            value={platformFilter}
            onChange={(e) => setPlatformFilter(e.target.value)}
            className='flex h-9 rounded-md border border-input bg-background px-3 text-sm'
            data-testid='sync-filter-platform'
          >
            <option value=''>{t('syncClients.allPlatforms')}</option>
            <option value='windows'>Windows</option>
            <option value='macos'>macOS</option>
            <option value='linux'>Linux</option>
            <option value='ios'>iOS</option>
            <option value='android'>Android</option>
          </select>

          <div className='flex items-center gap-2 rounded-md border bg-card px-3 py-1.5'>
            <Switch
              id='sync-include-revoked'
              checked={includeRevoked}
              onCheckedChange={setIncludeRevoked}
              data-testid='sync-include-revoked-switch'
            />
            <Label htmlFor='sync-include-revoked' className='cursor-pointer text-xs'>
              {t('syncClients.includeRevoked')}
            </Label>
          </div>
        </div>

        <div className='rounded-lg border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('syncClients.deviceCol')}</TableHead>
                <TableHead>{t('syncClients.accountCol')}</TableHead>
                <TableHead>{t('syncClients.platformCol')}</TableHead>
                <TableHead>{t('syncClients.mountedSpacesCol')}</TableHead>
                <TableHead>{t('syncClients.lastSeenCol')}</TableHead>
                <TableHead className='text-right'>{t('common.actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {clientsQ.isError ? (
                <TableRow>
                  <TableCell colSpan={6} className='py-10 text-center text-destructive'>
                    {parseAdminError(clientsQ.error).message}
                  </TableCell>
                </TableRow>
              ) : items.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className='py-10 text-center text-muted-foreground'>
                    {clientsQ.isLoading ? t('common.loading') : t('common.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                items.map((c) => {
                  const user = usersById[c.accountId]
                  const spaceIds = c.spaceIds ?? []
                  return (
                    <TableRow key={c.clientId} data-testid={`sync-client-row-${c.clientId}`}>
                      <TableCell>
                        <div className='flex flex-wrap items-center gap-1.5 font-medium'>
                          <Laptop className='size-4 text-primary' />
                          <span>{c.deviceName}</span>
                          {c.deviceKind && (
                            <Badge variant='outline' className='text-[10px]'>
                              {c.deviceKind}
                            </Badge>
                          )}
                          {c.remoteWipePending && (
                            <Badge variant='destructive' className='gap-1 text-[10px]'>
                              <AlertTriangle className='size-3' />
                              {t('syncClients.wipePendingBadge')}
                            </Badge>
                          )}
                        </div>
                        <div className='font-mono text-[11px] text-muted-foreground'>
                          {c.rootPathHint || c.clientId}
                        </div>
                      </TableCell>
                      <TableCell className='text-xs'>
                        {user ? (
                          <div>
                            <div className='font-medium'>{user.nickname || user.username}</div>
                            <div className='text-muted-foreground'>{user.email}</div>
                          </div>
                        ) : (
                          <span className='font-mono text-muted-foreground'>{c.accountId}</span>
                        )}
                      </TableCell>
                      <TableCell className='space-y-1 text-xs'>
                        <Badge variant='outline'>
                          {c.platform} {c.osVersion || ''} {c.arch ? `(${c.arch})` : ''}
                        </Badge>
                        <div className='font-mono text-[11px] text-muted-foreground'>
                          v{c.appVersion || '—'}
                        </div>
                      </TableCell>
                      <TableCell className='text-xs'>
                        {spaceIds.length === 0 ? (
                          <span className='text-muted-foreground'>—</span>
                        ) : (
                          <div className='flex flex-col gap-1'>
                            {spaceIds.map((sid) => {
                              const sp = spacesById[sid]
                              const cursor = c.cursors?.[sid]
                              const headRev = sp?.headRevision ?? 0
                              const lag =
                                cursor && headRev > cursor.lastRevision
                                  ? headRev - cursor.lastRevision
                                  : 0
                              return (
                                <div key={sid} className='flex flex-wrap items-center gap-1'>
                                  <Badge variant='secondary' className='text-[10px]'>
                                    {sp ? sp.name : sid.slice(0, 8)}
                                  </Badge>
                                  {cursor && (
                                    <span className='font-mono text-[10px] text-muted-foreground'>
                                      Rev #{cursor.lastRevision}
                                      {headRev > 0 ? `/${headRev}` : ''}
                                    </span>
                                  )}
                                  {lag > 0 && (
                                    <Badge
                                      variant='outline'
                                      className='border-amber-500/40 text-[10px] text-amber-700 dark:text-amber-300'
                                    >
                                      -{lag}
                                    </Badge>
                                  )}
                                </div>
                              )
                            })}
                          </div>
                        )}
                      </TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        <div>{c.lastSeenAt ? new Date(c.lastSeenAt).toLocaleString() : '—'}</div>
                        {c.lastIp && <div className='font-mono text-[11px]'>{c.lastIp}</div>}
                      </TableCell>
                      <TableCell className='text-right'>
                        <div className='flex flex-wrap justify-end gap-1'>
                          {c.revokedAt ? (
                            <Badge variant='secondary'>{t('syncClients.revokedBadge')}</Badge>
                          ) : (
                            <Button
                              size='sm'
                              variant='outline'
                              className='h-7 gap-1 text-xs text-destructive'
                              onClick={() => setRevokeTarget(c)}
                              data-testid={`sync-revoke-btn-${c.clientId}`}
                            >
                              <Unlink className='size-3.5' />
                              <span>{t('syncClients.revoke')}</span>
                            </Button>
                          )}
                          {!c.remoteWipePending && (
                            <Button
                              size='sm'
                              variant='destructive'
                              className='h-7 gap-1 text-xs'
                              onClick={() => setWipeTarget(c)}
                              data-testid={`sync-wipe-btn-${c.clientId}`}
                            >
                              <ShieldAlert className='size-3.5' />
                              <span>{t('syncClients.remoteWipe')}</span>
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  )
                })
              )}
            </TableBody>
          </Table>
        </div>

        <ConfirmDialog
          open={revokeTarget !== null}
          onOpenChange={(o) => !o && setRevokeTarget(null)}
          destructive
          title={t('syncClients.revoke')}
          desc={t('syncClients.revokeConfirm', { device: revokeTarget?.deviceName || '' })}
          confirmText={t('syncClients.revoke')}
          cancelBtnText={t('common.cancel')}
          isLoading={revokeMut.isPending}
          handleConfirm={() => revokeTarget && revokeMut.mutate(revokeTarget.clientId)}
        />

        <ConfirmDialog
          open={wipeTarget !== null}
          onOpenChange={(o) => !o && setWipeTarget(null)}
          destructive
          title={t('syncClients.remoteWipe')}
          desc={t('syncClients.wipeConfirm', { device: wipeTarget?.deviceName || '' })}
          confirmText={t('syncClients.remoteWipe')}
          cancelBtnText={t('common.cancel')}
          isLoading={wipeMut.isPending}
          handleConfirm={() => wipeTarget && wipeMut.mutate(wipeTarget.clientId)}
        />
      </Main>
    </>
  )
}
