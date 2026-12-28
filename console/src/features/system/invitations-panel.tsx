import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Ban,
  ChevronLeft,
  ChevronRight,
  Copy,
  Eye,
  Plus,
  RefreshCw,
  Ticket,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { QueryErrorTableRow } from '@/components/query-error-state'

type InviteStatusFilter = 'all' | 'available' | 'used' | 'disabled'

export function InvitationsPanel() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [statusFilter, setStatusFilter] = useState<InviteStatusFilter>('all')
  const [search, setSearch] = useState('')
  const debouncedSearch = useDebouncedValue(search.trim(), 300)
  const [page, setPage] = useState(1)
  const pageSize = 20

  // Batch create modal
  const [createOpen, setCreateOpen] = useState(false)
  const [batchCount, setBatchCount] = useState('5')
  const [batchNote, setBatchNote] = useState('')
  const [createdCodes, setCreatedCodes] = useState<string[]>([])

  // Inspect & disable
  const [inspectDetail, setInspectDetail] = useState<adminAPI.AdminInvitationItem | null>(null)
  const [disableTarget, setDisableTarget] = useState<adminAPI.AdminInvitationItem | null>(null)

  const invCfgQ = useQuery({
    queryKey: ['rc-namespace', 'identity.invitations'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('identity.invitations'),
    retry: false,
  })

  const maxBatch =
    typeof invCfgQ.data?.values?.adminBatchMaxCount === 'number' &&
    invCfgQ.data.values.adminBatchMaxCount > 0
      ? invCfgQ.data.values.adminBatchMaxCount
      : 50

  const listQ = useQuery({
    queryKey: ['admin-invitations', statusFilter, debouncedSearch, page, pageSize],
    queryFn: () =>
      adminAPI.listAdminInvitations({
        status: statusFilter,
        q: debouncedSearch || undefined,
        page,
        pageSize,
      }),
  })

  const createMut = useMutation({
    mutationFn: () =>
      adminAPI.createAdminInvitations({
        count: Math.min(maxBatch, Math.max(1, Number(batchCount) || 1)),
        note: batchNote.trim() || undefined,
      }),
    onSuccess: (created) => {
      const codes = (created ?? []).map((c) => c.code)
      setCreatedCodes(codes)
      toast.success(t('system.invitations.createdToast', { count: codes.length }))
      void qc.invalidateQueries({ queryKey: ['admin-invitations'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const disableMut = useMutation({
    mutationFn: (code: string) => adminAPI.disableInvitation(code),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDisableTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-invitations'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleInspect = async (code: string) => {
    try {
      const detail = await adminAPI.inspectInvitation(code)
      setInspectDetail(detail)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const copyText = async (text: string) => {
    const ok = await copyTextToClipboard(text)
    if (ok) toast.success(t('common.copied'))
    else toast.error(t('common.error'))
  }

  const items = listQ.data?.items ?? []
  const pageMeta = listQ.data?.page

  return (
    <div className='space-y-4' data-testid='system-invitations-panel'>
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <Ticket className='size-4 text-primary' />
              <span>{t('system.invitations.title')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>
              {t('system.invitations.desc', { max: maxBatch })}
            </CardDescription>
          </div>
          <div className='flex items-center gap-2'>
            <Button
              size='sm'
              variant='outline'
              onClick={() => void listQ.refetch()}
              disabled={listQ.isFetching}
            >
              <RefreshCw className={`mr-1.5 size-3.5 ${listQ.isFetching ? 'animate-spin' : ''}`} />
              {t('common.refresh')}
            </Button>
            <Button
              size='sm'
              onClick={() => {
                setCreatedCodes([])
                setBatchCount('5')
                setBatchNote('')
                setCreateOpen(true)
              }}
              data-testid='invitations-batch-create-btn'
            >
              <Plus className='mr-1.5 size-3.5' />
              {t('system.invitations.batchCreateBtn')}
            </Button>
          </div>
        </CardHeader>
        <CardContent className='space-y-4'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div className='flex flex-wrap gap-1.5'>
              {(['all', 'available', 'used', 'disabled'] as const).map((st) => (
                <Button
                  key={st}
                  size='sm'
                  variant={statusFilter === st ? 'default' : 'outline'}
                  onClick={() => {
                    setStatusFilter(st)
                    setPage(1)
                  }}
                >
                  {t(`system.invitations.status.${st}`)}
                </Button>
              ))}
            </div>
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
              placeholder={t('system.invitations.searchPlaceholder')}
              className='max-w-xs'
            />
          </div>

          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('system.invitations.colCode')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead>{t('system.invitations.colNote')}</TableHead>
                  <TableHead>{t('system.invitations.colAssignee')}</TableHead>
                  <TableHead>{t('system.invitations.colCreated')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {listQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={6}
                    error={listQ.error}
                    onRetry={() => void listQ.refetch()}
                    isRetrying={listQ.isFetching}
                    testId='invitations-error-row'
                  />
                ) : items.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className='py-8 text-center text-xs text-muted-foreground'>
                      {listQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  items.map((inv) => (
                    <TableRow key={inv.code}>
                      <TableCell>
                        <div className='flex items-center gap-1.5 font-mono text-xs font-medium'>
                          <span>{inv.code}</span>
                          <button
                            type='button'
                            onClick={() => copyText(inv.code)}
                            className='text-muted-foreground hover:text-foreground'
                            aria-label={t('common.copy')}
                          >
                            <Copy className='size-3' />
                          </button>
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant={
                            inv.status === 'available'
                              ? 'secondary'
                              : inv.status === 'disabled'
                                ? 'destructive'
                                : 'outline'
                          }
                          className='text-[10px]'
                        >
                          {t(`system.invitations.status.${inv.status}`, {
                            defaultValue: inv.status,
                          })}
                        </Badge>
                      </TableCell>
                      <TableCell className='max-w-[200px] truncate text-xs text-muted-foreground'>
                        {inv.note || '—'}
                      </TableCell>
                      <TableCell className='font-mono text-xs text-muted-foreground'>
                        {inv.assigneeUid ? `UID ${inv.assigneeUid}` : '—'}
                      </TableCell>
                      <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                        {inv.createdAt ? new Date(inv.createdAt).toLocaleString() : '—'}
                      </TableCell>
                      <TableCell className='text-right'>
                        <div className='flex justify-end gap-1'>
                          <Button
                            size='sm'
                            variant='ghost'
                            className='h-7 text-xs'
                            onClick={() => void handleInspect(inv.code)}
                            title={t('system.inspectCode')}
                          >
                            <Eye className='size-3.5' />
                          </Button>
                          {inv.status === 'available' && (
                            <Button
                              size='sm'
                              variant='ghost'
                              className='h-7 text-xs text-destructive'
                              onClick={() => setDisableTarget(inv)}
                              title={t('system.disableCode')}
                            >
                              <Ban className='size-3.5' />
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>

          {pageMeta && pageMeta.total > pageSize && (
            <div className='flex items-center justify-between text-xs text-muted-foreground'>
              <span>
                {t('common.paginationSummary', { page: pageMeta.page, total: pageMeta.total })}
              </span>
              <div className='flex gap-2'>
                <Button
                  size='sm'
                  variant='outline'
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  <ChevronLeft className='mr-1 size-3.5' />
                  {t('common.prevPage')}
                </Button>
                <Button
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
        </CardContent>
      </Card>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className='sm:max-w-md' data-testid='invitations-batch-dialog'>
          <DialogHeader>
            <DialogTitle>{t('system.invitations.batchCreateBtn')}</DialogTitle>
            <DialogDescription>
              {t('system.invitations.batchCreateDesc', { max: maxBatch })}
            </DialogDescription>
          </DialogHeader>
          {createdCodes.length === 0 ? (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                createMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label>{t('system.invitations.countLabel')}</Label>
                <Input
                  type='number'
                  min='1'
                  max={maxBatch}
                  value={batchCount}
                  onChange={(e) => setBatchCount(e.target.value)}
                  required
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('system.invitations.colNote')}</Label>
                <Input
                  value={batchNote}
                  onChange={(e) => setBatchNote(e.target.value)}
                  placeholder={t('system.invitations.notePlaceholder')}
                />
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setCreateOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={createMut.isPending}>
                  {createMut.isPending ? t('common.saving') : t('common.create')}
                </Button>
              </DialogFooter>
            </form>
          ) : (
            <div className='space-y-3'>
              <div className='max-h-48 overflow-y-auto rounded-md border bg-muted/40 p-3 font-mono text-xs'>
                {createdCodes.map((code) => (
                  <div key={code}>{code}</div>
                ))}
              </div>
              <DialogFooter>
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => copyText(createdCodes.join('\n'))}
                >
                  <Copy className='mr-1.5 size-3.5' />
                  {t('system.invitations.copyAllBtn')}
                </Button>
                <Button type='button' onClick={() => setCreateOpen(false)}>
                  {t('common.confirm')}
                </Button>
              </DialogFooter>
            </div>
          )}
        </DialogContent>
      </Dialog>

      <Dialog open={inspectDetail !== null} onOpenChange={(o) => !o && setInspectDetail(null)}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle className='font-mono'>{inspectDetail?.code}</DialogTitle>
          </DialogHeader>
          {inspectDetail && (
            <pre className='max-h-72 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs'>
              {JSON.stringify(inspectDetail, null, 2)}
            </pre>
          )}
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={disableTarget !== null}
        onOpenChange={(o) => !o && setDisableTarget(null)}
        destructive
        title={t('system.disableCode')}
        desc={t('system.invitations.disableConfirm', { code: disableTarget?.code || '' })}
        confirmText={t('system.disableCode')}
        cancelBtnText={t('common.cancel')}
        isLoading={disableMut.isPending}
        handleConfirm={() => disableTarget && disableMut.mutate(disableTarget.code)}
      />
    </div>
  )
}
