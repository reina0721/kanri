import { useState } from 'react'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  Eye,
  Link2,
  Loader2,
  Search,
  ShieldCheck,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError, type PageMeta } from '@/lib/api-client'
import { fetchAdminUserOptions } from '@/lib/entity-pickers'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConsoleHeader } from '@/components/console-header'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { SiemForwardingPanel } from './siem-panel'

const ACTION_SUGGESTIONS = [
  'auth.login',
  'auth.logout',
  'auth.password_reset',
  'accounts.login.failed',
  'accounts.lockout.triggered',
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
  'retention.legal_hold.create',
  'retention.legal_hold.release',
  'retention.worm.create',
  'retention.worm.update',
  'retention.worm.delete',
  'auditquery.logs.export',
  'auditquery.chain.verify',
  'auditquery.siem.create',
  'auditquery.siem.update',
  'auditquery.siem.delete',
  'auditquery.siem.test',
  'auditquery.siem.dlq_retry',
  'secrets.envelope.rotate',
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
  'legal_hold',
  'worm_policy',
  'siem_sink',
  'audit_chain',
] as const

function normalizeActorFilter(raw: string): string | undefined {
  const trimmed = raw.trim()
  if (!trimmed) return undefined
  if (trimmed.includes(':')) return trimmed
  if (/^\d+$/.test(trimmed)) return `uid:${trimmed}`
  if (/^[0-9a-f]{64}$/i.test(trimmed)) return trimmed
  return `uuid:${trimmed}`
}

export type AuditLogsTab = 'search' | 'siem'

interface AuditLogsPageProps {
  initialTab?: AuditLogsTab
  initialActor?: string
  initialCategory?: string
  initialAction?: string
  initialClientIp?: string
  initialCorrelationId?: string
  onTabChange?: (tab: AuditLogsTab) => void
}

export function AuditLogsPage({
  initialTab = 'search',
  initialActor = '',
  initialCategory = '',
  initialAction = '',
  initialClientIp = '',
  initialCorrelationId = '',
  onTabChange,
}: AuditLogsPageProps = {}) {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const [activeTab, setActiveTab] = useState<AuditLogsTab>(initialTab)
  const [prevInitialTab, setPrevInitialTab] = useState<AuditLogsTab>(initialTab)
  if (prevInitialTab !== initialTab) {
    setPrevInitialTab(initialTab)
    setActiveTab(initialTab)
  }
  const canAuditWrite = useAuthStore((s) => s.hasPermission('admin.audit.write'))

  const [action, setAction] = useState(initialAction)
  const [category, setCategory] = useState(initialCategory)
  const [clientIp, setClientIp] = useState(initialClientIp)
  const [correlationId, setCorrelationId] = useState(initialCorrelationId)
  const [actorInput, setActorInput] = useState(initialActor)
  const [selectedActorId, setSelectedActorId] = useState('')
  const [selectedActorLabel, setSelectedActorLabel] = useState('')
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
  const [detailRow, setDetailRow] = useState<adminAPI.AuditFact | null>(null)

  // Export dialog & digest banner
  const [exportOpen, setExportOpen] = useState(false)
  const [exportFormat, setExportFormat] = useState<'json' | 'csv' | 'ndjson'>('csv')
  const [exportMaxRecords, setExportMaxRecords] = useState('10000')
  const [exportReason, setExportReason] = useState('')
  const [exporting, setExporting] = useState(false)
  const [lastExport, setLastExport] = useState<{
    filename: string
    sha256: string
    count: number
  } | null>(null)

  // Hash-chain verification dialog
  const [verifyOpen, setVerifyOpen] = useState(false)
  const [verifyFromLocal, setVerifyFromLocal] = useState('')
  const [verifyToLocal, setVerifyToLocal] = useState('')
  const [verifying, setVerifying] = useState(false)
  const [verifyResult, setVerifyResult] = useState<adminAPI.AuditChainVerifyResult | null>(null)

  const buildFilterParams = () => {
    const actor = normalizeActorFilter(actorInput)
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
      category: category || undefined,
      clientIp: clientIp.trim() || undefined,
      correlationId: correlationId.trim() || undefined,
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
        maxRecords: Math.min(100000, Math.max(1, Number(exportMaxRecords) || 10000)),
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

  const handleVerifyChain = async (e: React.FormEvent) => {
    e.preventDefault()
    const token = bearerToken.trim()
    if (!token) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setVerifying(true)
    setVerifyResult(null)
    try {
      const res = await adminAPI.verifyAuditChain(token, {
        from: verifyFromLocal ? new Date(verifyFromLocal).toISOString() : undefined,
        to: verifyToLocal ? new Date(verifyToLocal).toISOString() : undefined,
      })
      setVerifyResult(res)
      if (res.valid) {
        toast.success(t('auditLogs.verify.validToast', { count: res.checkedCount }))
      } else {
        toast.error(t('auditLogs.verify.invalidToast', { count: res.anomalies.length }))
      }
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setVerifying(false)
    }
  }

  const copyValue = async (val: string) => {
    if (!val) return
    const ok = await copyTextToClipboard(val)
    if (ok) toast.success(t('common.copied'))
    else toast.error(t('common.error'))
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('auditLogs.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('auditLogs.subtitle')}</p>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            {canAuditWrite && (
              <Button
                variant='outline'
                disabled={!bearerToken.trim()}
                onClick={() => {
                  setVerifyResult(null)
                  setVerifyOpen(true)
                }}
                className='gap-1.5'
                data-testid='audit-verify-open-btn'
              >
                <Link2 className='size-4' />
                <span>{t('auditLogs.verify.openBtn')}</span>
              </Button>
            )}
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
        </div>

        <ElevatedBearerBar
          description={t('auditLogs.bearerNotice')}
          onUnlocked={(token) => void handleSearch(undefined, token, 1)}
        />

        <Tabs
          value={activeTab}
          onValueChange={(v) => {
            const next: AuditLogsTab = v === 'siem' ? 'siem' : 'search'
            setActiveTab(next)
            onTabChange?.(next)
          }}
          className='space-y-4'
        >
          <TabsList>
            <TabsTrigger value='search' data-testid='audit-tab-search'>
              {t('auditLogs.tabs.search')}
            </TabsTrigger>
            <TabsTrigger value='siem' data-testid='audit-tab-siem'>
              {t('auditLogs.tabs.siem')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value='search' className='space-y-4'>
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
                    onClick={() => copyValue(lastExport.sha256)}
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
                      <div className='space-y-1.5'>
                        <RemoteEntityCombobox
                          queryKeyPrefix='audit-actor-users'
                          fetchPage={fetchAdminUserOptions}
                          value={selectedActorId}
                          selectedLabel={selectedActorLabel}
                          placeholder={t('teams.selectUser')}
                          searchPlaceholder={t('combobox.searchUsers')}
                          testId='audit-filter-actor-picker'
                          onChange={(val, opt) => {
                            setSelectedActorId(val)
                            setSelectedActorLabel(opt?.label ?? '')
                            setActorInput(val ? `uuid:${val}` : '')
                          }}
                        />
                        <Input
                          value={actorInput}
                          onChange={(e) => {
                            setActorInput(e.target.value)
                            if (!e.target.value.trim()) {
                              setSelectedActorId('')
                              setSelectedActorLabel('')
                            }
                          }}
                          placeholder={t('auditLogs.actorPlaceholder')}
                          className='h-8 font-mono text-xs'
                          data-testid='audit-filter-actor'
                        />
                      </div>
                    </div>

                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('auditLogs.actionFilter')}</Label>
                      <Input
                        value={action}
                        onChange={(e) => setAction(e.target.value)}
                        list='audit-action-suggestions'
                        placeholder='e.g. accounts.login.failed'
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

                  <div className='grid gap-3 sm:grid-cols-3'>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('auditLogs.categoryFilter')}</Label>
                      <select
                        value={category}
                        onChange={(e) => setCategory(e.target.value)}
                        className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      >
                        <option value=''>{t('common.all')}</option>
                        <option value='auth'>auth</option>
                        <option value='content'>content</option>
                        <option value='security'>security</option>
                        <option value='directory'>directory</option>
                        <option value='sync'>sync</option>
                        <option value='platform'>platform</option>
                        <option value='system'>system</option>
                      </select>
                    </div>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('auditLogs.clientIpFilter')}</Label>
                      <Input
                        value={clientIp}
                        onChange={(e) => setClientIp(e.target.value)}
                        placeholder='e.g. 192.168.1.10'
                        className='font-mono text-xs'
                      />
                    </div>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('auditLogs.correlationFilter')}</Label>
                      <Input
                        value={correlationId}
                        onChange={(e) => setCorrelationId(e.target.value)}
                        placeholder='Request / Correlation ID'
                        className='font-mono text-xs'
                      />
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

                    <Button
                      type='submit'
                      disabled={loading}
                      className='gap-1.5'
                      data-testid='audit-search-submit'
                    >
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
                    <TableHead>{t('auditLogs.colChainSeq')}</TableHead>
                    <TableHead className='text-right'>{t('common.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {logs.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={7} className='py-10 text-center text-muted-foreground'>
                        {loading ? t('common.loading') : t('common.empty')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    logs.map((row) => (
                      <TableRow
                        key={row.id}
                        className='cursor-pointer hover:bg-muted/40'
                        onClick={() => setDetailRow(row)}
                        data-testid={`audit-row-${row.id}`}
                      >
                        <TableCell className='whitespace-nowrap text-xs text-muted-foreground tabular-nums'>
                          {new Date(row.occurredAt).toLocaleString()}
                        </TableCell>
                        <TableCell className='font-mono text-xs font-medium'>
                          {row.action}
                        </TableCell>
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
                        <TableCell
                          className='max-w-[160px] truncate font-mono text-xs'
                          title={row.actorDisplay ? `${row.actorDisplay} (${row.actor})` : row.actor}
                        >
                          {row.actorDisplay || row.actor}
                          {row.clientIp && (
                            <div className='text-[10px] text-muted-foreground'>{row.clientIp}</div>
                          )}
                        </TableCell>
                        <TableCell
                          className='max-w-[180px] truncate font-mono text-xs'
                          title={row.objectDisplay ? `${row.objectDisplay} (${row.object})` : row.object}
                        >
                          {row.objectDisplay || row.object}
                          {row.summary && (
                            <div className='truncate font-sans text-[10px] text-muted-foreground'>
                              {row.summary}
                            </div>
                          )}
                        </TableCell>
                        <TableCell className='font-mono text-xs text-muted-foreground tabular-nums'>
                          {row.chainSeq ? `#${row.chainSeq}` : '—'}
                        </TableCell>
                        <TableCell className='text-right'>
                          <Button
                            type='button'
                            size='sm'
                            variant='ghost'
                            className='h-7 gap-1 text-xs'
                            onClick={(e) => {
                              e.stopPropagation()
                              setDetailRow(row)
                            }}
                            data-testid={`audit-detail-btn-${row.id}`}
                          >
                            <Eye className='size-3.5' />
                            <span>{t('auditLogs.detail.inspectBtn')}</span>
                          </Button>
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
          </TabsContent>

          <TabsContent value='siem'>
            <SiemForwardingPanel />
          </TabsContent>
        </Tabs>

        {/* Row Detail & Hash Chain Drawer */}
        <Sheet open={detailRow !== null} onOpenChange={(o) => !o && setDetailRow(null)}>
          <SheetContent
            className='w-full overflow-y-auto sm:max-w-lg'
            data-testid='audit-detail-sheet'
          >
            <SheetHeader>
              <SheetTitle className='flex items-center gap-2 text-base'>
                <ShieldCheck className='size-4 text-primary' />
                <span>{t('auditLogs.detail.title')}</span>
              </SheetTitle>
              <SheetDescription className='font-mono text-xs'>{detailRow?.id}</SheetDescription>
            </SheetHeader>
            {detailRow && (
              <div className='space-y-4 px-4 pb-6 text-xs'>
                <div className='space-y-2 rounded-lg border p-3'>
                  <div className='font-semibold'>{t('auditLogs.detail.metadataSection')}</div>
                  <dl className='space-y-2'>
                    {[
                      [t('auditLogs.colTime'), new Date(detailRow.occurredAt).toLocaleString()],
                      [t('auditLogs.colAction'), detailRow.action],
                      [t('auditLogs.colOutcome'), detailRow.outcome],
                      [t('auditLogs.colActor'), detailRow.actor],
                      [t('auditLogs.colObject'), detailRow.object],
                      [t('auditLogs.colCorrelation'), detailRow.correlationId || '—'],
                    ].map(([label, val]) => (
                      <div key={label} className='space-y-0.5'>
                        <dt className='text-[11px] text-muted-foreground'>{label}</dt>
                        <dd className='font-mono break-all'>{val}</dd>
                      </div>
                    ))}
                  </dl>
                </div>

                <div
                  className='space-y-2 rounded-lg border bg-muted/20 p-3'
                  data-testid='audit-detail-hash-chain'
                >
                  <div className='flex items-center gap-1.5 font-semibold'>
                    <Link2 className='size-3.5 text-primary' />
                    <span>{t('auditLogs.detail.hashChainSection')}</span>
                  </div>
                  <dl className='space-y-2'>
                    <div className='grid grid-cols-2 gap-2'>
                      <div>
                        <dt className='text-[11px] text-muted-foreground'>
                          {t('auditLogs.detail.chainStream')}
                        </dt>
                        <dd className='font-mono'>{detailRow.chainStream || 'default'}</dd>
                      </div>
                      <div>
                        <dt className='text-[11px] text-muted-foreground'>
                          {t('auditLogs.colChainSeq')}
                        </dt>
                        <dd className='font-mono'>
                          {detailRow.chainSeq ? `#${detailRow.chainSeq}` : '—'}
                        </dd>
                      </div>
                    </div>
                    <div>
                      <div className='flex items-center justify-between'>
                        <dt className='text-[11px] text-muted-foreground'>
                          {t('auditLogs.detail.prevHash')}
                        </dt>
                        {detailRow.prevHash && (
                          <Button
                            type='button'
                            size='sm'
                            variant='ghost'
                            className='h-5 px-1.5 text-[10px]'
                            onClick={() => copyValue(detailRow.prevHash!)}
                          >
                            <Copy className='size-3' />
                          </Button>
                        )}
                      </div>
                      <dd className='font-mono text-[11px] break-all text-muted-foreground'>
                        {detailRow.prevHash || '—'}
                      </dd>
                    </div>
                    <div>
                      <div className='flex items-center justify-between'>
                        <dt className='text-[11px] text-muted-foreground'>
                          {t('auditLogs.detail.entryHash')}
                        </dt>
                        {detailRow.entryHash && (
                          <Button
                            type='button'
                            size='sm'
                            variant='ghost'
                            className='h-5 px-1.5 text-[10px]'
                            onClick={() => copyValue(detailRow.entryHash!)}
                          >
                            <Copy className='size-3' />
                          </Button>
                        )}
                      </div>
                      <dd className='font-mono text-[11px] break-all'>
                        {detailRow.entryHash || '—'}
                      </dd>
                    </div>
                  </dl>
                </div>
              </div>
            )}
          </SheetContent>
        </Sheet>

        {/* Export Dialog */}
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
                  max='100000'
                  value={exportMaxRecords}
                  onChange={(e) => setExportMaxRecords(e.target.value)}
                  data-testid='audit-export-max-records'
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

        {/* Verify Hash Chain Dialog */}
        <Dialog open={verifyOpen} onOpenChange={setVerifyOpen}>
          <DialogContent
            className='max-h-[85vh] overflow-y-auto sm:max-w-xl'
            data-testid='audit-verify-dialog'
          >
            <DialogHeader>
              <DialogTitle className='flex items-center gap-2'>
                <Link2 className='size-4 text-primary' />
                <span>{t('auditLogs.verify.title')}</span>
              </DialogTitle>
              <DialogDescription>{t('auditLogs.verify.desc')}</DialogDescription>
            </DialogHeader>
            <form onSubmit={(e) => void handleVerifyChain(e)} className='space-y-4'>
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('auditLogs.fromTime')}</Label>
                  <Input
                    type='datetime-local'
                    value={verifyFromLocal}
                    onChange={(e) => setVerifyFromLocal(e.target.value)}
                    className='h-9 text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('auditLogs.toTime')}</Label>
                  <Input
                    type='datetime-local'
                    value={verifyToLocal}
                    onChange={(e) => setVerifyToLocal(e.target.value)}
                    className='h-9 text-xs'
                  />
                </div>
              </div>

              {verifyResult && (
                <div className='space-y-3' data-testid='audit-verify-result'>
                  <div
                    className={`flex items-start gap-2.5 rounded-lg border px-3.5 py-3 text-xs ${
                      verifyResult.valid
                        ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-900 dark:text-emerald-200'
                        : 'border-destructive/40 bg-destructive/10 text-destructive'
                    }`}
                  >
                    {verifyResult.valid ? (
                      <CheckCircle2 className='mt-0.5 size-4 shrink-0' />
                    ) : (
                      <XCircle className='mt-0.5 size-4 shrink-0' />
                    )}
                    <div className='space-y-1'>
                      <div className='font-semibold'>
                        {verifyResult.valid
                          ? t('auditLogs.verify.statusValid')
                          : t('auditLogs.verify.statusTampered')}
                      </div>
                      <p className='font-mono text-[11px]'>
                        {t('auditLogs.verify.summaryLine', {
                          count: verifyResult.checkedCount,
                          first: verifyResult.firstSeq,
                          last: verifyResult.lastSeq,
                        })}
                      </p>
                      {verifyResult.anchorHash && (
                        <p className='font-mono text-[11px] break-all opacity-90'>
                          {t('auditLogs.verify.anchorLabel', { seq: verifyResult.anchorSeq ?? 0 })}:{' '}
                          {verifyResult.anchorHash}
                        </p>
                      )}
                    </div>
                  </div>

                  {verifyResult.anomalies.length > 0 && (
                    <div className='space-y-2'>
                      <div className='flex items-center gap-1.5 text-xs font-semibold text-destructive'>
                        <AlertTriangle className='size-3.5' />
                        <span>
                          {t('auditLogs.verify.anomaliesTitle', {
                            count: verifyResult.anomalies.length,
                          })}
                        </span>
                      </div>
                      <div className='max-h-48 overflow-y-auto rounded-md border'>
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead className='text-xs'>{t('auditLogs.verify.colSeq')}</TableHead>
                              <TableHead className='text-xs'>{t('auditLogs.verify.colFactId')}</TableHead>
                              <TableHead className='text-xs'>{t('auditLogs.verify.colKindDetail')}</TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {verifyResult.anomalies.map((an, idx) => (
                              <TableRow key={`${an.factId}-${idx}`}>
                                <TableCell className='font-mono text-xs'>#{an.seq}</TableCell>
                                <TableCell className='font-mono text-xs'>{an.factId}</TableCell>
                                <TableCell className='text-xs'>
                                  <Badge variant='destructive' className='mr-1 text-[10px]'>
                                    {an.kind}
                                  </Badge>
                                  <span>{an.message}</span>
                                </TableCell>
                              </TableRow>
                            ))}
                          </TableBody>
                        </Table>
                      </div>
                    </div>
                  )}
                </div>
              )}

              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setVerifyOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={verifying} data-testid='audit-verify-submit'>
                  {verifying ? (
                    <Loader2 className='mr-1.5 size-4 animate-spin' />
                  ) : (
                    <ShieldCheck className='mr-1.5 size-4' />
                  )}
                  {verifying ? t('common.loading') : t('auditLogs.verify.runBtn')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </Main>
    </>
  )
}
