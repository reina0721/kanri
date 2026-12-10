import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  Search,
  ShieldCheck,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError, type PageMeta } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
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
import { ConsoleHeader } from '@/components/console-header'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'

const ACTION_SUGGESTIONS = [
  'auth.login',
  'auth.logout',
  'auth.password_reset',
  'accounts.restriction.set',
  'acl.rule.create',
  'acl.rule.delete',
  'spaces.create',
  'spaces.archive',
  'sync.client.revoke',
  'sync.client.remote_wipe',
  'rbac.role.permissions.set',
  'runtime_config.update',
  'storage.topology.apply',
  'maintenance.apply',
  'audit.export',
] as const

const OBJECT_KINDS = [
  '',
  'space',
  'team',
  'node',
  'sync_client',
  'role',
  'permission',
  'job',
  'maintenance',
  'invitation',
  'secret',
  'store',
] as const

export function AuditLogsPage() {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [action, setAction] = useState('')
  const [actorAccountId, setActorAccountId] = useState('')
  const [objectKind, setObjectKind] = useState('')
  const [objectId, setObjectId] = useState('')
  const [outcome, setOutcome] = useState('')
  const [fromLocal, setFromLocal] = useState('')
  const [toLocal, setToLocal] = useState('')
  const [page, setPage] = useState(1)
  const pageSize = 50

  const [loading, setLoading] = useState(false)
  const [logs, setLogs] = useState<adminAPI.AuditFact[]>([])
  const [pageMeta, setPageMeta] = useState<PageMeta | undefined>(undefined)

  // Export dialog & digest banner
  const [exportOpen, setExportOpen] = useState(false)
  const [exportFormat, setExportFormat] = useState<'json' | 'csv' | 'ndjson'>('csv')
  const [exportMaxRecords, setExportMaxRecords] = useState('1000')
  const [exportReason, setExportReason] = useState('')
  const [exporting, setExporting] = useState(false)
  const [lastExport, setLastExport] = useState<{
    filename: string
    sha256: string
    count: number
  } | null>(null)

  const usersQ = useQuery({
    queryKey: ['admin-users', 'lookup'],
    queryFn: () => adminAPI.listAdminUsers({ page: 1, pageSize: 100 }),
  })

  const buildFilterParams = () => {
    const actor = actorAccountId ? `uuid:${actorAccountId}` : undefined
    const trimmedObj = objectId.trim()
    const object = trimmedObj
      ? objectKind
        ? `${objectKind}:${trimmedObj}`
        : trimmedObj
      : undefined
    const from = fromLocal ? new Date(fromLocal).toISOString() : undefined
    const to = toLocal ? new Date(toLocal).toISOString() : undefined
    return {
      action: action.trim() || undefined,
      actor,
      object,
      outcome: outcome || undefined,
      from,
      to,
    }
  }

  const handleSearch = async (e?: React.FormEvent, overrideToken?: string, targetPage = 1) => {
    e?.preventDefault()
    const token = (overrideToken ?? bearerToken).trim()
    if (!token) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setLoading(true)
    setPage(targetPage)
    try {
      const res = await adminAPI.queryAuditLogs(token, {
        ...buildFilterParams(),
        page: targetPage,
        pageSize,
      })
      setLogs(res.items)
      setPageMeta(res.page)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setLoading(false)
    }
  }

  const handleExport = async (e: React.FormEvent) => {
    e.preventDefault()
    const token = bearerToken.trim()
    if (!token) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setExporting(true)
    try {
      const res = await adminAPI.exportAuditLogs(token, {
        format: exportFormat,
        ...buildFilterParams(),
        maxRecords: Math.min(10000, Math.max(1, Number(exportMaxRecords) || 1000)),
        reason: exportReason.trim() || undefined,
      })
      const url = URL.createObjectURL(res.blob)
      const a = document.createElement('a')
      a.href = url
      a.download = res.filename
      a.click()
      URL.revokeObjectURL(url)
      setLastExport({ filename: res.filename, sha256: res.sha256, count: res.count })
      setExportOpen(false)
      toast.success(t('auditLogs.exportSuccess', { count: res.count }))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setExporting(false)
    }
  }

  const users = usersQ.data?.items ?? []

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('auditLogs.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('auditLogs.subtitle')}</p>
          </div>
          <Button
            variant='outline'
            disabled={!bearerToken.trim()}
            onClick={() => setExportOpen(true)}
            className='gap-1.5'
            data-testid='audit-export-open-btn'
          >
            <Download className='size-4' />
            <span>{t('auditLogs.exportBtn')}</span>
          </Button>
        </div>

        <ElevatedBearerBar
          description={t('auditLogs.bearerNotice')}
          onUnlocked={(token) => void handleSearch(undefined, token, 1)}
        />

        {lastExport && (
          <div
            className='flex flex-wrap items-center justify-between gap-3 rounded-lg border border-emerald-500/30 bg-emerald-500/5 px-4 py-3 text-xs'
            data-testid='audit-export-digest-banner'
          >
            <div className='space-y-0.5'>
              <div className='flex items-center gap-1.5 font-semibold text-emerald-700 dark:text-emerald-300'>
                <CheckCircle2 className='size-4' />
                <span>
                  {t('auditLogs.exportChecksumTitle', {
                    file: lastExport.filename,
                    count: lastExport.count,
                  })}
                </span>
              </div>
              <p className='font-mono text-[11px] break-all text-muted-foreground'>
                SHA-256: {lastExport.sha256 || '—'}
              </p>
            </div>
            {lastExport.sha256 && (
              <Button
                size='sm'
                variant='outline'
                onClick={() => {
                  void navigator.clipboard.writeText(lastExport.sha256)
                  toast.success(t('common.success'))
                }}
              >
                <Copy className='mr-1.5 size-3.5' />
                {t('auditLogs.copySha256')}
              </Button>
            )}
          </div>
        )}

        <Card>
          <CardContent className='pt-6'>
            <form onSubmit={(e) => void handleSearch(e, undefined, 1)} className='space-y-3'>
              <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('auditLogs.actorFilter')}</Label>
                  <select
                    value={actorAccountId}
                    onChange={(e) => setActorAccountId(e.target.value)}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                    data-testid='audit-filter-actor'
                  >
                    <option value=''>{t('syncClients.allEmployees')}</option>
                    {users.map((u) => (
                      <option key={u.accountId} value={u.accountId}>
                        {u.nickname || u.username} ({u.email})
                      </option>
                    ))}
                  </select>
                </div>

                <div className='space-y-1'>
                  <Label className='text-xs'>{t('auditLogs.actionFilter')}</Label>
                  <Input
                    value={action}
                    onChange={(e) => setAction(e.target.value)}
                    list='audit-action-suggestions'
                    placeholder='e.g. acl.rule.create'
                  />
                  <datalist id='audit-action-suggestions'>
                    {ACTION_SUGGESTIONS.map((a) => (
                      <option key={a} value={a} />
                    ))}
                  </datalist>
                </div>

                <div className='space-y-1'>
                  <Label className='text-xs'>{t('auditLogs.objectFilter')}</Label>
                  <div className='flex gap-1.5'>
                    <select
                      value={objectKind}
                      onChange={(e) => setObjectKind(e.target.value)}
                      className='h-9 rounded-md border border-input bg-background px-2 text-xs'
                      aria-label={t('auditLogs.objectKindLabel')}
                    >
                      {OBJECT_KINDS.map((k) => (
                        <option key={k || 'raw'} value={k}>
                          {k || t('auditLogs.objectKindAny')}
                        </option>
                      ))}
                    </select>
                    <Input
                      value={objectId}
                      onChange={(e) => setObjectId(e.target.value)}
                      placeholder={t('auditLogs.objectIdPlaceholder')}
                      className='flex-1 font-mono text-xs'
                    />
                  </div>
                </div>

                <div className='space-y-1'>
                  <Label className='text-xs'>{t('auditLogs.colOutcome')}</Label>
                  <select
                    value={outcome}
                    onChange={(e) => setOutcome(e.target.value)}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  >
                    <option value=''>{t('auditLogs.outcomeFilter')}</option>
                    <option value='succeeded'>succeeded</option>
                    <option value='allowed'>allowed</option>
                    <option value='denied'>denied</option>
                    <option value='failed'>failed</option>
                  </select>
                </div>
              </div>

              <div className='flex flex-wrap items-end justify-between gap-3'>
                <div className='flex flex-wrap items-end gap-3'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('auditLogs.fromTime')}</Label>
                    <Input
                      type='datetime-local'
                      value={fromLocal}
                      onChange={(e) => setFromLocal(e.target.value)}
                      className='h-9 text-xs'
                    />
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('auditLogs.toTime')}</Label>
                    <Input
                      type='datetime-local'
                      value={toLocal}
                      onChange={(e) => setToLocal(e.target.value)}
                      className='h-9 text-xs'
                    />
                  </div>
                </div>

                <Button type='submit' disabled={loading} className='gap-1.5'>
                  <Search className='size-4' />
                  <span>{t('auditLogs.queryBtn')}</span>
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>

        <div className='rounded-lg border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('auditLogs.colTime')}</TableHead>
                <TableHead>{t('auditLogs.colAction')}</TableHead>
                <TableHead>{t('auditLogs.colOutcome')}</TableHead>
                <TableHead>{t('auditLogs.colActor')}</TableHead>
                <TableHead>{t('auditLogs.colObject')}</TableHead>
                <TableHead>{t('auditLogs.colCorrelation')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {logs.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className='py-10 text-center text-muted-foreground'>
                    {loading ? t('common.loading') : t('common.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                logs.map((row) => (
                  <TableRow key={row.id}>
                    <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                      {new Date(row.occurredAt).toLocaleString()}
                    </TableCell>
                    <TableCell className='font-mono text-xs font-medium'>{row.action}</TableCell>
                    <TableCell>
                      <Badge
                        variant={
                          row.outcome === 'denied' || row.outcome === 'failed'
                            ? 'destructive'
                            : 'secondary'
                        }
                      >
                        {row.outcome}
                      </Badge>
                    </TableCell>
                    <TableCell className='max-w-[160px] truncate font-mono text-xs' title={row.actor}>
                      {row.actor}
                    </TableCell>
                    <TableCell className='max-w-[160px] truncate font-mono text-xs' title={row.object}>
                      {row.object}
                    </TableCell>
                    <TableCell
                      className='max-w-[130px] truncate font-mono text-[11px] text-muted-foreground'
                      title={row.correlationId}
                    >
                      {row.correlationId || '—'}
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
            <div className='flex items-center gap-2'>
              <Button
                size='sm'
                variant='outline'
                disabled={page <= 1 || loading}
                onClick={() => void handleSearch(undefined, undefined, Math.max(1, page - 1))}
              >
                <ChevronLeft className='mr-1 size-3.5' />
                {t('common.prevPage')}
              </Button>
              <Button
                size='sm'
                variant='outline'
                disabled={loading || (!pageMeta.hasMore && page * pageSize >= pageMeta.total)}
                onClick={() => void handleSearch(undefined, undefined, page + 1)}
              >
                {t('common.nextPage')}
                <ChevronRight className='ml-1 size-3.5' />
              </Button>
            </div>
          </div>
        )}

        <Dialog open={exportOpen} onOpenChange={setExportOpen}>
          <DialogContent className='sm:max-w-md' data-testid='audit-export-dialog'>
            <DialogHeader>
              <DialogTitle className='flex items-center gap-2'>
                <ShieldCheck className='size-4 text-primary' />
                <span>{t('auditLogs.exportDialogTitle')}</span>
              </DialogTitle>
              <DialogDescription>{t('auditLogs.exportDialogDesc')}</DialogDescription>
            </DialogHeader>
            <form onSubmit={(e) => void handleExport(e)} className='space-y-3'>
              <div className='space-y-1'>
                <Label>{t('auditLogs.exportFormatLabel')}</Label>
                <select
                  value={exportFormat}
                  onChange={(e) => setExportFormat(e.target.value as 'json' | 'csv' | 'ndjson')}
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  data-testid='audit-export-format'
                >
                  <option value='csv'>CSV (.csv)</option>
                  <option value='json'>JSON Array (.json)</option>
                  <option value='ndjson'>NDJSON (.ndjson)</option>
                </select>
              </div>
              <div className='space-y-1'>
                <Label>{t('auditLogs.exportMaxRecords')}</Label>
                <Input
                  type='number'
                  min='1'
                  max='10000'
                  value={exportMaxRecords}
                  onChange={(e) => setExportMaxRecords(e.target.value)}
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('auditLogs.exportReason')}</Label>
                <Input
                  value={exportReason}
                  onChange={(e) => setExportReason(e.target.value)}
                  placeholder={t('auditLogs.exportReasonPlaceholder')}
                />
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setExportOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={exporting} data-testid='audit-export-submit'>
                  <Download className='mr-1.5 size-4' />
                  {exporting ? t('common.loading') : t('auditLogs.exportBtn')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </Main>
    </>
  )
}
