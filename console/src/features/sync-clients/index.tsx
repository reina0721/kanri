import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertTriangle,
  ChevronLeft,
  ChevronRight,
  Laptop,
  RefreshCw,
  Settings2,
  ShieldAlert,
  Unlink,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminUserOptions } from '@/lib/entity-pickers'
import { usePublicSiteConfig } from '@/lib/site-config'
import { cn } from '@/lib/utils'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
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
import { QueryErrorTableRow } from '@/components/query-error-state'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

function formatPlatformBadge(platform: string, osVersion?: string, arch?: string): string {
  const cleanPlatform = platform.trim()
  const cleanOs = (osVersion || '').trim()
  const label =
    cleanOs && cleanOs.toLowerCase().startsWith(cleanPlatform.toLowerCase())
      ? cleanOs
      : [cleanPlatform, cleanOs].filter(Boolean).join(' ')
  return arch ? `${label} (${arch})` : label
}

export interface SyncClientsSearchState {
  q?: string
  platform?: string
  includeRevoked?: boolean
}

interface SyncClientsPageProps {
  initialSearch?: SyncClientsSearchState
  onSearchChange?: (next: SyncClientsSearchState) => void
}

export function SyncClientsPage({
  initialSearch,
  onSearchChange,
}: SyncClientsPageProps = {}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) =>
    s.hasPermission('admin.sync.clients.write', 'admin.sync.write'),
  )
  const siteConfig = usePublicSiteConfig()
  const syncPolicy = siteConfig?.sync

  const [search, setSearch] = useState(initialSearch?.q ?? '')
  const debouncedSearch = useDebouncedValue(search.trim(), 300)
  const [accountFilter, setAccountFilter] = useState('')
  const [accountFilterLabel, setAccountFilterLabel] = useState('')
  const [userLabelsById, setUserLabelsById] = useState<Record<string, string>>({})
  const [platformFilter, setPlatformFilter] = useState(initialSearch?.platform ?? '')
  const [includeRevoked, setIncludeRevoked] = useState(Boolean(initialSearch?.includeRevoked))
  const [page, setPage] = useState(1)
  const pageSize = 20

  useEffect(() => {
    onSearchChange?.({
      q: debouncedSearch || undefined,
      platform: platformFilter || undefined,
      includeRevoked: includeRevoked || undefined,
    })
  }, [debouncedSearch, platformFilter, includeRevoked, onSearchChange])

  const [revokeTarget, setRevokeTarget] = useState<adminAPI.SyncClient | null>(null)
  const [wipeTarget, setWipeTarget] = useState<adminAPI.SyncClient | null>(null)

  const clientsQ = useQuery({
    queryKey: [
      'admin-sync-clients',
      debouncedSearch,
      accountFilter,
      platformFilter,
      includeRevoked,
      page,
      pageSize,
    ],
    queryFn: () =>
      adminAPI.adminListSyncClients({
        q: debouncedSearch || undefined,
        accountId: accountFilter || undefined,
        platform: platformFilter || undefined,
        includeRevoked,
        page,
        pageSize,
      }),
    placeholderData: keepPreviousData,
  })

  const releasesQ = useQuery({
    queryKey: ['admin-sync-desktop-releases'],
    queryFn: () => adminAPI.listAdminDesktopReleases(),
    retry: false,
  })

  const refreshReleasesMut = useMutation({
    mutationFn: () => adminAPI.refreshAdminDesktopReleases(),
    onSuccess: (data) => {
      qc.setQueryData(['admin-sync-desktop-releases'], data)
      toast.success(t('syncClients.releases.refreshedToast'))
    },
    onError: (err) => toast.error(parseAdminError(err).message),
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

  const items = clientsQ.data?.items ?? []
  const pageMeta = clientsQ.data?.page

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

        {syncPolicy && (
          <Card data-testid='sync-policy-summary-card'>
            <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
              <div>
                <CardTitle className='text-base'>{t('syncClients.policyTitle')}</CardTitle>
                <CardDescription>{t('syncClients.policyDesc')}</CardDescription>
              </div>
              <Button asChild variant='outline' size='sm'>
                <Link to='/system' search={{ namespace: 'sync.clients' }}>
                  <Settings2 className='mr-1.5 size-3.5' />
                  {t('syncClients.policyEditBtn')}
                </Link>
              </Button>
            </CardHeader>
            <CardContent className='grid gap-3 text-xs sm:grid-cols-2 lg:grid-cols-4'>
              <div className='rounded-md border p-2.5'>
                <div className='text-muted-foreground'>{t('syncClients.policyDesktopSync')}</div>
                <div className='mt-1 flex flex-wrap items-center gap-1.5 font-medium'>
                  <Badge variant={syncPolicy.desktopSyncEnabled ? 'default' : 'secondary'}>
                    {syncPolicy.desktopSyncEnabled
                      ? t('syncClients.policyEnabled')
                      : t('syncClients.policyDisabled')}
                  </Badge>
                  <Badge variant='outline'>
                    {t('syncClients.policyBrowserAuth')}:{' '}
                    {syncPolicy.allowBrowserAuth
                      ? t('syncClients.policyEnabled')
                      : t('syncClients.policyDisabled')}
                  </Badge>
                </div>
              </div>
              <div className='rounded-md border p-2.5'>
                <div className='text-muted-foreground'>{t('syncClients.policySyncMode')}</div>
                <div className='mt-1 flex flex-wrap items-center gap-1.5 font-medium'>
                  <Badge variant='outline'>
                    {syncPolicy.defaultSyncMode === 'auto'
                      ? t('syncClients.policyModeAuto')
                      : t('syncClients.policyModeManual')}
                  </Badge>
                  {!syncPolicy.allowAutoSync && (
                    <Badge variant='secondary'>{t('syncClients.policyAutoDisabled')}</Badge>
                  )}
                </div>
              </div>
              <div className='rounded-md border p-2.5'>
                <div className='text-muted-foreground'>{t('syncClients.policyBandwidth')}</div>
                <div className='mt-1 font-mono text-[11px] font-medium'>
                  ↑{' '}
                  {syncPolicy.maxUploadRateKbps > 0
                    ? `${syncPolicy.maxUploadRateKbps} KB/s`
                    : t('syncClients.policyUnlimited')}{' '}
                  / ↓{' '}
                  {syncPolicy.maxDownloadRateKbps > 0
                    ? `${syncPolicy.maxDownloadRateKbps} KB/s`
                    : t('syncClients.policyUnlimited')}
                </div>
              </div>
              <div className='rounded-md border p-2.5'>
                <div className='text-muted-foreground'>{t('syncClients.policyWipeAndUpdate')}</div>
                <div className='mt-1 flex flex-wrap items-center gap-1.5 font-medium'>
                  <Badge variant='outline'>
                    {t(`system.runtime.enumOptions.remoteWipePolicy.${syncPolicy.remoteWipePolicy}`, {
                      defaultValue: syncPolicy.remoteWipePolicy,
                    })}
                  </Badge>
                  <Badge variant='secondary'>
                    {t(
                      `system.runtime.enumOptions.desktopUpdateChannel.${syncPolicy.desktopUpdateChannel}`,
                      { defaultValue: syncPolicy.desktopUpdateChannel },
                    )}
                  </Badge>
                  {syncPolicy.desktopMinAppVersion && (
                    <Badge variant='outline' className='font-mono text-[10px]'>
                      ≥ v{syncPolicy.desktopMinAppVersion}
                    </Badge>
                  )}
                  {syncPolicy.allowOnDemandHydration && (
                    <Badge variant='outline' className='text-[10px]'>
                      {t('syncClients.policyOnDemand')}
                    </Badge>
                  )}
                </div>
              </div>
            </CardContent>
          </Card>
        )}

        {releasesQ.data && (
          <Card data-testid='sync-desktop-releases-card'>
            <CardHeader className='pb-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div>
                  <CardTitle className='text-sm font-semibold'>
                    {t('syncClients.releases.title')}
                  </CardTitle>
                  <CardDescription className='text-xs'>
                    {t('syncClients.releases.description', {
                      repo: releasesQ.data.githubRepo || 'reina0721/kanri',
                      channel: releasesQ.data.channel || 'stable',
                    })}
                  </CardDescription>
                </div>
                <div className='flex flex-wrap items-center gap-2'>
                  <Badge variant='outline' className='font-mono text-[11px]'>
                    {releasesQ.data.sourceMode}
                  </Badge>
                  {releasesQ.data.proxyDownload && (
                    <Badge variant='secondary' className='text-[11px]'>
                      {t('syncClients.releases.proxyEnabled')}
                    </Badge>
                  )}
                  {releasesQ.data.mirrorPrefix && (
                    <Badge variant='secondary' className='text-[11px]'>
                      {t('syncClients.releases.mirrorEnabled')}
                    </Badge>
                  )}
                  {canWrite && (
                    <Button
                      size='sm'
                      variant='outline'
                      disabled={refreshReleasesMut.isPending}
                      onClick={() => refreshReleasesMut.mutate()}
                    >
                      <RefreshCw
                        className={`mr-1.5 size-3.5 ${refreshReleasesMut.isPending ? 'animate-spin' : ''}`}
                      />
                      {t('syncClients.releases.syncNow')}
                    </Button>
                  )}
                </div>
              </div>
            </CardHeader>
            <CardContent className='space-y-2 text-xs'>
              {releasesQ.data.syncError && (
                <p className='rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-destructive'>
                  {releasesQ.data.syncError}
                </p>
              )}
              {(releasesQ.data.items ?? []).length === 0 ? (
                <p className='text-muted-foreground'>{t('syncClients.releases.empty')}</p>
              ) : (
                <div className='grid gap-2 md:grid-cols-3'>
                  {(releasesQ.data.items ?? []).slice(0, 6).map((rel) => (
                    <div
                      key={rel.tag}
                      className='flex flex-col justify-between rounded-md border p-2.5'
                    >
                      <div className='flex items-center justify-between gap-2'>
                        <a
                          href={rel.htmlUrl}
                          target='_blank'
                          rel='noreferrer'
                          className='font-mono font-semibold text-primary hover:underline'
                        >
                          {rel.tag}
                        </a>
                        <Badge
                          variant={rel.prerelease ? 'secondary' : 'outline'}
                          className='h-4 px-1.5 text-[10px]'
                        >
                          {rel.prerelease ? 'preview' : 'stable'}
                        </Badge>
                      </div>
                      <p className='mt-1 text-[11px] text-muted-foreground'>
                        {rel.publishedAt ? new Date(rel.publishedAt).toLocaleDateString() : '—'} ·{' '}
                        {t('syncClients.releases.artifactCount', {
                          count: (rel.artifacts ?? []).length,
                        })}
                      </p>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        )}

        <div className='flex flex-wrap items-center gap-3'>
          <Input
            value={search}
            onChange={(e) => {
              setSearch(e.target.value)
              setPage(1)
            }}
            placeholder={t('syncClients.searchPlaceholder')}
            className='max-w-xs'
            data-testid='sync-filter-search'
          />

          <RemoteEntityCombobox
            queryKeyPrefix='sync-filter-users'
            fetchPage={fetchAdminUserOptions}
            value={accountFilter}
            selectedLabel={accountFilterLabel}
            placeholder={t('syncClients.allEmployees')}
            searchPlaceholder={t('combobox.searchUsers')}
            className='min-w-[220px]'
            testId='sync-filter-user'
            onChange={(val, opt) => {
              setAccountFilter(val)
              setAccountFilterLabel(opt?.label ?? '')
              if (val && opt?.label) {
                setUserLabelsById((prev) => ({ ...prev, [val]: opt.label }))
              }
              setPage(1)
            }}
          />

          <select
            value={platformFilter}
            onChange={(e) => {
              setPlatformFilter(e.target.value)
              setPage(1)
            }}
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
              onCheckedChange={(checked) => {
                setIncludeRevoked(checked)
                setPage(1)
              }}
              data-testid='sync-include-revoked-switch'
            />
            <Label htmlFor='sync-include-revoked' className='cursor-pointer text-xs'>
              {t('syncClients.includeRevoked')}
            </Label>
          </div>

          {(search.trim() || accountFilter || platformFilter || includeRevoked) && (
            <Button
              type='button'
              size='sm'
              variant='ghost'
              className='h-9 text-xs'
              onClick={() => {
                setSearch('')
                setAccountFilter('')
                setAccountFilterLabel('')
                setPlatformFilter('')
                setIncludeRevoked(false)
                setPage(1)
              }}
              data-testid='sync-reset-filters-btn'
            >
              {t('shares.resetFilters')}
            </Button>
          )}
        </div>

        <div className='overflow-x-auto rounded-lg border bg-card'>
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
            <TableBody
              className={cn(
                'transition-opacity duration-150',
                clientsQ.isFetching && !clientsQ.isLoading && 'opacity-70',
              )}
            >
              {clientsQ.isError ? (
                <QueryErrorTableRow
                  colSpan={6}
                  error={clientsQ.error}
                  onRetry={() => void clientsQ.refetch()}
                  isRetrying={clientsQ.isFetching}
                  testId='sync-clients-error-row'
                />
              ) : items.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className='py-10 text-center text-muted-foreground'>
                    {clientsQ.isLoading ? t('common.loading') : t('common.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                items.map((c) => {
                  const userLabel = c.accountName || userLabelsById[c.accountId]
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
                        {userLabel || c.accountUsername ? (
                          <div>
                            <div className='font-medium'>{userLabel || `@${c.accountUsername}`}</div>
                            <div className='font-mono text-[10px] text-muted-foreground'>
                              {c.accountUsername ? `@${c.accountUsername}` : c.accountId}
                            </div>
                          </div>
                        ) : (
                          <span className='font-mono text-muted-foreground'>{c.accountId}</span>
                        )}
                      </TableCell>
                      <TableCell className='space-y-1 text-xs'>
                        <Badge variant='outline'>
                          {formatPlatformBadge(c.platform, c.osVersion, c.arch)}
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
                              const cursor = c.cursors?.[sid]
                              const spaceLabel = c.spaceNames?.[sid] || sid
                              return (
                                <div key={sid} className='flex flex-wrap items-center gap-1'>
                                  <Badge variant='secondary' className='text-[10px]' title={sid}>
                                    {spaceLabel}
                                  </Badge>
                                  {cursor && (
                                    <>
                                      <span className='font-mono text-[10px] text-muted-foreground'>
                                        {cursor.headRevision !== undefined && cursor.headRevision > 0
                                          ? `Rev #${cursor.lastRevision} / #${cursor.headRevision}`
                                          : `Rev #${cursor.lastRevision}`}
                                      </span>
                                      {cursor.headRevision !== undefined &&
                                        cursor.headRevision > cursor.lastRevision && (
                                          <Badge
                                            variant='outline'
                                            className='border-amber-500/40 bg-amber-500/10 px-1.5 py-0 font-mono text-[10px] text-amber-700 dark:text-amber-300'
                                          >
                                            -{cursor.headRevision - cursor.lastRevision}
                                          </Badge>
                                        )}
                                    </>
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
                          ) : canWrite ? (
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
                          ) : null}
                          {!c.remoteWipePending && canWrite && (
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

        {pageMeta && pageMeta.total > pageSize && (
          <div
            className='flex items-center justify-between text-xs text-muted-foreground'
            data-testid='sync-clients-pagination'
          >
            <span>
              {t('common.paginationSummary', {
                page: pageMeta.page,
                total: pageMeta.total,
              })}
            </span>
            <div className='flex items-center gap-2'>
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
                data-testid='sync-prev-page'
              >
                <ChevronLeft className='mr-1 size-3.5' />
                {t('common.prevPage')}
              </Button>
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={!pageMeta.hasMore && page * pageSize >= pageMeta.total}
                onClick={() => setPage((p) => p + 1)}
                data-testid='sync-next-page'
              >
                {t('common.nextPage')}
                <ChevronRight className='ml-1 size-3.5' />
              </Button>
            </div>
          </div>
        )}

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
