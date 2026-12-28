import { useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronLeft,
  ChevronRight,
  Clock,
  Globe,
  Loader2,
  LogOut,
  RefreshCw,
  ShieldCheck,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { formatTimestamp } from '@/lib/format-date'
import { cn } from '@/lib/utils'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { useAuthStore } from '@/stores/auth-store'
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
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { QueryErrorTableRow } from '@/components/query-error-state'

interface ActiveSessionsSheetProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function ActiveSessionsSheet({ open, onOpenChange }: ActiveSessionsSheetProps) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const canModerate = useAuthStore((s) => s.hasPermission('admin.accounts.moderate'))

  const [emailFilter, setEmailFilter] = useState('')
  const [accountIdFilter, setAccountIdFilter] = useState('')
  const [countryFilter, setCountryFilter] = useState('')
  const debouncedEmail = useDebouncedValue(emailFilter.trim(), 300)
  const debouncedAccountId = useDebouncedValue(accountIdFilter.trim(), 300)
  const debouncedCountry = useDebouncedValue(countryFilter.trim(), 300)
  const [trustedFilter, setTrustedFilter] = useState<'' | 'true' | 'false'>('')
  const [page, setPage] = useState(1)
  const pageSize = 20

  const [selectedIds, setSelectedIds] = useState<string[]>([])
  const [revokeTarget, setRevokeTarget] = useState<adminAPI.OrgActiveSession | null>(null)
  const [bulkSelectedConfirmOpen, setBulkSelectedConfirmOpen] = useState(false)
  const [inactiveDialogOpen, setInactiveDialogOpen] = useState(false)
  const [inactiveHours, setInactiveHours] = useState('168')

  const sessionsQ = useQuery({
    queryKey: [
      'admin-org-sessions',
      debouncedEmail,
      debouncedAccountId,
      debouncedCountry,
      trustedFilter,
      page,
      pageSize,
    ],
    queryFn: () =>
      adminAPI.listOrgActiveSessions({
        email: debouncedEmail || undefined,
        accountId: debouncedAccountId || undefined,
        geoCountry: debouncedCountry.toUpperCase() || undefined,
        trusted: trustedFilter === '' ? undefined : trustedFilter === 'true',
        page,
        pageSize,
      }),
    enabled: open,
    staleTime: 5_000,
    placeholderData: keepPreviousData,
  })

  const invalidateAll = () => {
    void qc.invalidateQueries({ queryKey: ['admin-org-sessions'] })
    void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    void qc.invalidateQueries({ queryKey: ['admin-analytics-activity'] })
    void qc.invalidateQueries({ queryKey: ['admin-security-posture'] })
  }

  const revokeOneMut = useMutation({
    mutationFn: (sessionId: string) => {
      const tok = bearerToken.trim()
      if (!tok) return Promise.reject(new Error(t('elevated.unlockRequired')))
      return adminAPI.revokeOrgSession(tok, sessionId)
    },
    onSuccess: () => {
      toast.success(t('dashboard.sessions.revokedToast'))
      setRevokeTarget(null)
      setSelectedIds((prev) => prev.filter((id) => id !== revokeTarget?.sessionId))
      invalidateAll()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const bulkRevokeMut = useMutation({
    mutationFn: (body: { sessionIds?: string[]; inactiveBeforeMs?: number }) => {
      const tok = bearerToken.trim()
      if (!tok) return Promise.reject(new Error(t('elevated.unlockRequired')))
      return adminAPI.bulkRevokeOrgSessions(tok, body)
    },
    onSuccess: (res) => {
      toast.success(t('dashboard.sessions.bulkRevokedToast', { count: res.revokedCount }))
      setBulkSelectedConfirmOpen(false)
      setInactiveDialogOpen(false)
      setSelectedIds([])
      invalidateAll()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const sessions = sessionsQ.data?.items ?? []
  const pageMeta = sessionsQ.data?.page
  const selectableIds = sessions.filter((s) => !s.current).map((s) => s.sessionId)
  const allVisibleSelected =
    selectableIds.length > 0 && selectableIds.every((id) => selectedIds.includes(id))

  const toggleSelect = (sessionId: string) => {
    setSelectedIds((prev) =>
      prev.includes(sessionId) ? prev.filter((x) => x !== sessionId) : [...prev, sessionId],
    )
  }

  const toggleSelectAll = () => {
    if (allVisibleSelected) {
      setSelectedIds((prev) => prev.filter((id) => !selectableIds.includes(id)))
    } else {
      setSelectedIds((prev) => Array.from(new Set([...prev, ...selectableIds])))
    }
  }

  const unlocked = Boolean(bearerToken.trim())

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent
          className='w-full overflow-y-auto sm:max-w-4xl'
          data-testid='active-sessions-sheet'
        >
          <SheetHeader className='pb-2'>
            <SheetTitle className='flex items-center gap-2'>
              <ShieldCheck className='size-4 text-primary' />
              <span>{t('dashboard.sessions.title')}</span>
            </SheetTitle>
            <SheetDescription>{t('dashboard.sessions.subtitle')}</SheetDescription>
          </SheetHeader>

          <div className='space-y-4 px-4 pb-6'>
            {canModerate && (
              <ElevatedBearerBar description={t('dashboard.sessions.elevatedDesc')} />
            )}

            <div className='grid gap-2 sm:grid-cols-2 lg:grid-cols-4'>
              <Input
                value={emailFilter}
                onChange={(e) => {
                  setEmailFilter(e.target.value)
                  setPage(1)
                }}
                placeholder={t('dashboard.sessions.filterEmail')}
                className='h-9 text-xs'
                data-testid='sessions-filter-email'
              />
              <Input
                value={accountIdFilter}
                onChange={(e) => {
                  setAccountIdFilter(e.target.value)
                  setPage(1)
                }}
                placeholder={t('dashboard.sessions.filterAccountId')}
                className='h-9 font-mono text-xs'
              />
              <Input
                value={countryFilter}
                onChange={(e) => {
                  setCountryFilter(e.target.value)
                  setPage(1)
                }}
                placeholder={t('dashboard.sessions.filterCountry')}
                className='h-9 text-xs uppercase'
                data-testid='sessions-filter-country'
              />
              <select
                value={trustedFilter}
                onChange={(e) => {
                  setTrustedFilter(e.target.value as '' | 'true' | 'false')
                  setPage(1)
                }}
                className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                data-testid='sessions-filter-trusted'
              >
                <option value=''>{t('dashboard.sessions.trustAll')}</option>
                <option value='true'>{t('dashboard.sessions.trustedOnly')}</option>
                <option value='false'>{t('dashboard.sessions.untrustedOnly')}</option>
              </select>
            </div>

            <div className='flex flex-wrap items-center justify-between gap-2'>
              <div className='flex flex-wrap items-center gap-2'>
                {canModerate && (
                  <>
                    <Button
                      type='button'
                      size='sm'
                      variant='destructive'
                      disabled={!unlocked || selectedIds.length === 0}
                      onClick={() => setBulkSelectedConfirmOpen(true)}
                      data-testid='sessions-bulk-revoke-selected-btn'
                    >
                      <Trash2 className='mr-1.5 size-3.5' />
                      {t('dashboard.sessions.revokeSelectedBtn', { count: selectedIds.length })}
                    </Button>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={!unlocked}
                      onClick={() => setInactiveDialogOpen(true)}
                      data-testid='sessions-bulk-revoke-inactive-btn'
                    >
                      <Clock className='mr-1.5 size-3.5' />
                      {t('dashboard.sessions.revokeInactiveBtn')}
                    </Button>
                  </>
                )}
              </div>
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={sessionsQ.isFetching}
                onClick={() => void sessionsQ.refetch()}
              >
                <RefreshCw
                  className={`mr-1.5 size-3.5 ${sessionsQ.isFetching ? 'animate-spin' : ''}`}
                />
                {t('common.refresh')}
              </Button>
            </div>

            <div className='rounded-lg border'>
              <Table>
                <TableHeader>
                  <TableRow>
                    {canModerate && (
                      <TableHead className='w-8'>
                        <input
                          type='checkbox'
                          checked={allVisibleSelected}
                          onChange={toggleSelectAll}
                          aria-label={t('dashboard.sessions.selectAll')}
                        />
                      </TableHead>
                    )}
                    <TableHead>{t('dashboard.sessions.colAccount')}</TableHead>
                    <TableHead>{t('dashboard.sessions.colClient')}</TableHead>
                    <TableHead>{t('dashboard.sessions.colTrust')}</TableHead>
                    <TableHead>{t('dashboard.sessions.colActivity')}</TableHead>
                    {canModerate && (
                      <TableHead className='text-right'>{t('common.actions')}</TableHead>
                    )}
                  </TableRow>
                </TableHeader>
                <TableBody
                  className={cn(
                    'transition-opacity duration-150',
                    sessionsQ.isFetching && !sessionsQ.isLoading && 'opacity-70',
                  )}
                >
                  {sessionsQ.isLoading ? (
                    <TableRow>
                      <TableCell
                        colSpan={canModerate ? 6 : 4}
                        className='py-8 text-center text-xs text-muted-foreground'
                      >
                        <Loader2 className='mx-auto size-4 animate-spin' />
                      </TableCell>
                    </TableRow>
                  ) : sessionsQ.isError ? (
                    <QueryErrorTableRow
                      colSpan={canModerate ? 6 : 4}
                      error={sessionsQ.error}
                      onRetry={() => void sessionsQ.refetch()}
                      isRetrying={sessionsQ.isFetching}
                    />
                  ) : sessions.length === 0 ? (
                    <TableRow>
                      <TableCell
                        colSpan={canModerate ? 6 : 4}
                        className='py-8 text-center text-xs text-muted-foreground'
                      >
                        {t('common.empty')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    sessions.map((sess) => {
                      const geo = [sess.geoCity, sess.geoRegion, sess.geoCountry]
                        .filter(Boolean)
                        .join(', ')
                      return (
                        <TableRow
                          key={sess.sessionId}
                          data-testid={`org-session-row-${sess.sessionId}`}
                        >
                          {canModerate && (
                            <TableCell>
                              <input
                                type='checkbox'
                                disabled={sess.current}
                                checked={selectedIds.includes(sess.sessionId)}
                                onChange={() => toggleSelect(sess.sessionId)}
                                data-testid={`org-session-check-${sess.sessionId}`}
                              />
                            </TableCell>
                          )}
                          <TableCell className='text-xs'>
                            <div className='font-medium'>{sess.email || `UID ${sess.uid}`}</div>
                            <div className='font-mono text-[10px] text-muted-foreground'>
                              UID {sess.uid} · {sess.accountId}
                            </div>
                          </TableCell>
                          <TableCell className='max-w-[240px] text-xs'>
                            <div className='truncate' title={sess.userAgent || ''}>
                              {sess.userAgent || '—'}
                            </div>
                            <div className='flex items-center gap-1.5 font-mono text-[10px] text-muted-foreground'>
                              <span>{sess.maskedIp || '—'}</span>
                              {geo && (
                                <span className='inline-flex items-center gap-0.5'>
                                  <Globe className='size-2.5' />
                                  {geo}
                                </span>
                              )}
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className='flex flex-wrap items-center gap-1'>
                              {sess.current && (
                                <Badge variant='secondary' className='text-[10px]'>
                                  {t('dashboard.sessions.currentBadge')}
                                </Badge>
                              )}
                              {sess.trusted ? (
                                <Badge
                                  variant='outline'
                                  className='text-[10px] text-emerald-700 dark:text-emerald-300'
                                >
                                  {t('dashboard.sessions.trustedBadge')}
                                </Badge>
                              ) : (
                                <Badge variant='outline' className='text-[10px] text-muted-foreground'>
                                  {t('dashboard.sessions.untrustedBadge')}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className='whitespace-nowrap text-[11px] text-muted-foreground tabular-nums'>
                            <div>{formatTimestamp(sess.lastSeenAt, i18n.language)}</div>
                            <div className='text-[10px]'>
                              {t('users.detail.expiresAt')}: {formatTimestamp(sess.expiresAt, i18n.language)}
                            </div>
                          </TableCell>
                          {canModerate && (
                            <TableCell className='text-right'>
                              <Button
                                type='button'
                                size='sm'
                                variant='ghost'
                                className='h-7 gap-1 text-xs text-destructive'
                                disabled={sess.current || !unlocked}
                                onClick={() => setRevokeTarget(sess)}
                                data-testid={`org-session-revoke-${sess.sessionId}`}
                              >
                                <LogOut className='size-3.5' />
                                <span>{t('dashboard.sessions.revokeBtn')}</span>
                              </Button>
                            </TableCell>
                          )}
                        </TableRow>
                      )
                    })
                  )}
                </TableBody>
              </Table>
            </div>

            {pageMeta && pageMeta.total > pageSize && (
              <div className='flex items-center justify-between text-xs text-muted-foreground tabular-nums'>
                <span>
                  {t('common.paginationSummary', { page: pageMeta.page, total: pageMeta.total })}
                </span>
                <div className='flex items-center gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={page <= 1}
                    onClick={() => setPage((p) => Math.max(1, p - 1))}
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
                  >
                    {t('common.nextPage')}
                    <ChevronRight className='ml-1 size-3.5' />
                  </Button>
                </div>
              </div>
            )}
          </div>
        </SheetContent>
      </Sheet>

      <ConfirmDialog
        open={revokeTarget !== null}
        onOpenChange={(o) => !o && setRevokeTarget(null)}
        destructive
        title={t('dashboard.sessions.revokeConfirmTitle')}
        desc={t('dashboard.sessions.revokeConfirmDesc', {
          email: revokeTarget?.email || revokeTarget?.accountId || '',
        })}
        confirmText={t('dashboard.sessions.revokeBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={revokeOneMut.isPending}
        handleConfirm={() => revokeTarget && revokeOneMut.mutate(revokeTarget.sessionId)}
      />

      <ConfirmDialog
        open={bulkSelectedConfirmOpen}
        onOpenChange={setBulkSelectedConfirmOpen}
        destructive
        title={t('dashboard.sessions.bulkRevokeConfirmTitle')}
        desc={t('dashboard.sessions.bulkRevokeConfirmDesc', { count: selectedIds.length })}
        confirmText={t('common.confirm')}
        cancelBtnText={t('common.cancel')}
        isLoading={bulkRevokeMut.isPending}
        handleConfirm={() => bulkRevokeMut.mutate({ sessionIds: selectedIds })}
      />

      <Dialog open={inactiveDialogOpen} onOpenChange={setInactiveDialogOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('dashboard.sessions.revokeInactiveTitle')}</DialogTitle>
            <DialogDescription>{t('dashboard.sessions.revokeInactiveDesc')}</DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              const hrs = Math.max(1, Number(inactiveHours) || 168)
              const inactiveBeforeMs = Date.now() - hrs * 3600 * 1000
              bulkRevokeMut.mutate({ inactiveBeforeMs })
            }}
            className='space-y-4'
          >
            <div className='space-y-1.5'>
              <Label>{t('dashboard.sessions.inactiveHoursLabel')}</Label>
              <Input
                type='number'
                min='1'
                max='8760'
                value={inactiveHours}
                onChange={(e) => setInactiveHours(e.target.value)}
                required
                data-testid='sessions-inactive-hours-input'
              />
            </div>
            <DialogFooter>
              <Button
                type='button'
                variant='outline'
                onClick={() => setInactiveDialogOpen(false)}
              >
                {t('common.cancel')}
              </Button>
              <Button
                type='submit'
                variant='destructive'
                disabled={bulkRevokeMut.isPending}
                data-testid='sessions-inactive-submit-btn'
              >
                {bulkRevokeMut.isPending ? t('common.loading') : t('common.confirm')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
