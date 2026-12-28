import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Send,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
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
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { QueryErrorTableRow } from '@/components/query-error-state'

const SINK_KINDS: adminAPI.AuditSIEMSinkKind[] = [
  'syslog_rfc5424',
  'cef',
  'webhook',
  's3_archive',
]

function parsePrefixes(raw: string): string[] {
  return raw
    .split(/[\n,]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

export function SiemForwardingPanel() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const canWrite = useAuthStore((s) => s.hasPermission('admin.audit.write'))
  const unlocked = Boolean(bearerToken.trim())

  const [dlqSinkFilter, setDlqSinkFilter] = useState('')
  const [testingId, setTestingId] = useState<string | null>(null)
  const [retryingId, setRetryingId] = useState<string | null>(null)

  const [editorOpen, setEditorOpen] = useState(false)
  const [editing, setEditing] = useState<adminAPI.AuditSIEMSink | null>(null)
  const [name, setName] = useState('')
  const [kind, setKind] = useState<adminAPI.AuditSIEMSinkKind>('webhook')
  const [enabled, setEnabled] = useState(true)
  const [endpoint, setEndpoint] = useState('')
  const [protocol, setProtocol] = useState('tcp')
  const [tlsSkipVerify, setTlsSkipVerify] = useState(false)
  const [authHeaderName, setAuthHeaderName] = useState('')
  const [secret, setSecret] = useState('')
  const [clearSecret, setClearSecret] = useState(false)
  const [bucketPrefix, setBucketPrefix] = useState('audit-archive')
  const [actionPrefixesText, setActionPrefixesText] = useState('')

  const [deleteTarget, setDeleteTarget] = useState<adminAPI.AuditSIEMSink | null>(null)

  const sinksQ = useQuery({
    queryKey: ['admin-audit-siem-sinks', unlocked],
    queryFn: () => adminAPI.listAuditSIEMSinks(useAuthStore.getState().bearerToken.trim()),
    enabled: unlocked,
    retry: false,
  })

  const dlqQ = useQuery({
    queryKey: ['admin-audit-siem-dlq', unlocked, dlqSinkFilter],
    queryFn: () =>
      adminAPI.listAuditSIEMDLQ(useAuthStore.getState().bearerToken.trim(), {
        sinkId: dlqSinkFilter || undefined,
        limit: 100,
      }),
    enabled: unlocked,
    retry: false,
  })

  const openCreate = () => {
    setEditing(null)
    setName('')
    setKind('webhook')
    setEnabled(true)
    setEndpoint('')
    setProtocol('tcp')
    setTlsSkipVerify(false)
    setAuthHeaderName('')
    setSecret('')
    setClearSecret(false)
    setBucketPrefix('audit-archive')
    setActionPrefixesText('')
    setEditorOpen(true)
  }

  const openEdit = (sink: adminAPI.AuditSIEMSink) => {
    setEditing(sink)
    setName(sink.name)
    setKind(sink.kind)
    setEnabled(sink.enabled)
    setEndpoint(sink.endpoint || '')
    setProtocol(sink.protocol || 'tcp')
    setTlsSkipVerify(Boolean(sink.tlsSkipVerify))
    setAuthHeaderName(sink.authHeaderName || '')
    setSecret('')
    setClearSecret(false)
    setBucketPrefix(sink.bucketPrefix || '')
    setActionPrefixesText((sink.actionPrefixes ?? []).join(', '))
    setEditorOpen(true)
  }

  const saveMut = useMutation({
    mutationFn: async () => {
      const tok = bearerToken.trim()
      if (!tok) throw new Error(t('elevated.unlockRequired'))
      const prefixes = parsePrefixes(actionPrefixesText)
      const isSyslog = kind === 'syslog_rfc5424' || kind === 'cef'
      const isWebhook = kind === 'webhook'
      const isS3 = kind === 's3_archive'

      if (editing) {
        return adminAPI.updateAuditSIEMSink(tok, editing.sinkId, {
          name: name.trim(),
          enabled,
          endpoint: isSyslog || isWebhook ? endpoint.trim() : undefined,
          protocol: isSyslog ? protocol : undefined,
          tlsSkipVerify: isSyslog || isWebhook ? tlsSkipVerify : undefined,
          authHeaderName: isWebhook ? authHeaderName.trim() : undefined,
          secret: isWebhook && secret.trim() ? secret.trim() : undefined,
          clearSecret: isWebhook ? clearSecret : undefined,
          bucketPrefix: isS3 ? bucketPrefix.trim() : undefined,
          actionPrefixes: prefixes,
          hasActionPrefixes: true,
        })
      }
      return adminAPI.createAuditSIEMSink(tok, {
        name: name.trim(),
        kind,
        enabled,
        endpoint: isSyslog || isWebhook ? endpoint.trim() : undefined,
        protocol: isSyslog ? protocol : undefined,
        tlsSkipVerify: isSyslog || isWebhook ? tlsSkipVerify : undefined,
        authHeaderName: isWebhook ? authHeaderName.trim() || undefined : undefined,
        secret: isWebhook ? secret.trim() || undefined : undefined,
        bucketPrefix: isS3 ? bucketPrefix.trim() : undefined,
        actionPrefixes: prefixes.length > 0 ? prefixes : undefined,
      })
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setEditorOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-audit-siem-sinks'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const toggleEnabledMut = useMutation({
    mutationFn: ({ sink, next }: { sink: adminAPI.AuditSIEMSink; next: boolean }) =>
      adminAPI.updateAuditSIEMSink(bearerToken.trim(), sink.sinkId, { enabled: next }),
    onSuccess: () => {
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['admin-audit-siem-sinks'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteMut = useMutation({
    mutationFn: (sinkId: string) => adminAPI.deleteAuditSIEMSink(bearerToken.trim(), sinkId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-audit-siem-sinks'] })
      void qc.invalidateQueries({ queryKey: ['admin-audit-siem-dlq'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleTest = async (sink: adminAPI.AuditSIEMSink) => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setTestingId(sink.sinkId)
    try {
      await adminAPI.testAuditSIEMSink(tok, sink.sinkId)
      toast.success(t('auditLogs.siem.testSuccess', { name: sink.name }))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTestingId(null)
    }
  }

  const handleRetryDlq = async (entry: adminAPI.AuditSIEMDLQEntry) => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setRetryingId(entry.dlqId)
    try {
      await adminAPI.retryAuditSIEMDLQ(tok, entry.dlqId)
      toast.success(t('auditLogs.siem.dlqRetrySuccess'))
      void qc.invalidateQueries({ queryKey: ['admin-audit-siem-dlq'] })
      void qc.invalidateQueries({ queryKey: ['admin-audit-siem-sinks'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setRetryingId(null)
    }
  }

  const sinks = sinksQ.data ?? []
  const dlqItems = dlqQ.data ?? []
  const sinkNameById = Object.fromEntries(sinks.map((s) => [s.sinkId, s.name]))

  if (!unlocked) {
    return (
      <Card>
        <CardContent className='py-10 text-center text-sm text-muted-foreground'>
          {t('elevated.unlockRequired')}
        </CardContent>
      </Card>
    )
  }

  return (
    <div className='space-y-6' data-testid='audit-siem-panel'>
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <Send className='size-4 text-primary' />
              <span>{t('auditLogs.siem.sinksTitle')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>{t('auditLogs.siem.sinksDesc')}</CardDescription>
          </div>
          <div className='flex items-center gap-2'>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={sinksQ.isFetching}
              onClick={() => void sinksQ.refetch()}
            >
              <RefreshCw className={`mr-1.5 size-3.5 ${sinksQ.isFetching ? 'animate-spin' : ''}`} />
              {t('common.refresh')}
            </Button>
            {canWrite && (
              <Button
                type='button'
                size='sm'
                onClick={openCreate}
                data-testid='siem-create-sink-btn'
              >
                <Plus className='mr-1.5 size-4' />
                {t('auditLogs.siem.addSinkBtn')}
              </Button>
            )}
          </div>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('auditLogs.siem.colName')}</TableHead>
                  <TableHead>{t('auditLogs.siem.colKind')}</TableHead>
                  <TableHead>{t('auditLogs.siem.colTarget')}</TableHead>
                  <TableHead>{t('auditLogs.siem.colCursor')}</TableHead>
                  <TableHead>{t('auditLogs.siem.colEnabled')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {sinksQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={6}
                    error={sinksQ.error}
                    onRetry={() => void sinksQ.refetch()}
                    isRetrying={sinksQ.isFetching}
                    testId='siem-sinks-error'
                  />
                ) : sinks.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className='py-8 text-center text-xs text-muted-foreground'>
                      {sinksQ.isLoading ? t('common.loading') : t('auditLogs.siem.sinksEmpty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  sinks.map((sink) => (
                    <TableRow key={sink.sinkId} data-testid={`siem-sink-row-${sink.sinkId}`}>
                      <TableCell className='text-xs'>
                        <div className='font-medium'>{sink.name}</div>
                        <div className='font-mono text-[10px] text-muted-foreground'>
                          {sink.sinkId}
                        </div>
                        {sink.actionPrefixes.length > 0 && (
                          <div className='mt-1 flex flex-wrap gap-1'>
                            {sink.actionPrefixes.map((p) => (
                              <Badge key={p} variant='outline' className='font-mono text-[10px]'>
                                {p}
                              </Badge>
                            ))}
                          </div>
                        )}
                      </TableCell>
                      <TableCell>
                        <Badge variant='secondary' className='font-mono text-[11px]'>
                          {t(`auditLogs.siem.kinds.${sink.kind}`, { defaultValue: sink.kind })}
                        </Badge>
                      </TableCell>
                      <TableCell className='max-w-[240px] text-xs'>
                        <div className='truncate font-mono' title={sink.endpoint || sink.bucketPrefix}>
                          {sink.kind === 's3_archive'
                            ? `s3://${sink.bucketPrefix || 'audit-archive'}`
                            : sink.endpoint || '—'}
                        </div>
                        {sink.protocol && (
                          <span className='font-mono text-[10px] text-muted-foreground'>
                            {sink.protocol}
                            {sink.tlsSkipVerify ? ' (insecure TLS)' : ''}
                          </span>
                        )}
                        {sink.lastError && (
                          <div
                            className='mt-1 flex items-center gap-1 text-[11px] text-destructive'
                            title={sink.lastError}
                          >
                            <AlertTriangle className='size-3 shrink-0' />
                            <span className='truncate'>{sink.lastError}</span>
                          </div>
                        )}
                      </TableCell>
                      <TableCell className='text-xs'>
                        <div className='font-mono'>seq #{sink.lastSeq}</div>
                        <div className='text-[11px] text-muted-foreground'>
                          {t('auditLogs.siem.deliveryCounts', {
                            delivered: sink.deliveredTotal,
                            failed: sink.failedTotal,
                          })}
                        </div>
                        <div className='text-[10px] text-muted-foreground'>
                          {sink.lastDeliveredAt
                            ? new Date(sink.lastDeliveredAt).toLocaleString()
                            : '—'}
                        </div>
                      </TableCell>
                      <TableCell>
                        <Switch
                          checked={sink.enabled}
                          disabled={!canWrite || toggleEnabledMut.isPending}
                          onCheckedChange={(next) => toggleEnabledMut.mutate({ sink, next })}
                          data-testid={`siem-sink-toggle-${sink.sinkId}`}
                        />
                      </TableCell>
                      <TableCell className='text-right'>
                        <div className='flex justify-end gap-1'>
                          {canWrite && (
                            <>
                              <Button
                                type='button'
                                size='sm'
                                variant='outline'
                                className='h-7 gap-1 text-xs'
                                disabled={testingId === sink.sinkId}
                                onClick={() => void handleTest(sink)}
                                data-testid={`siem-sink-test-${sink.sinkId}`}
                              >
                                {testingId === sink.sinkId ? (
                                  <Loader2 className='size-3 animate-spin' />
                                ) : (
                                  <Play className='size-3' />
                                )}
                                <span>{t('auditLogs.siem.testBtn')}</span>
                              </Button>
                              <Button
                                type='button'
                                size='sm'
                                variant='outline'
                                className='h-7 gap-1 text-xs'
                                onClick={() => openEdit(sink)}
                                data-testid={`siem-sink-edit-${sink.sinkId}`}
                              >
                                <Pencil className='size-3' />
                                <span>{t('common.edit')}</span>
                              </Button>
                              <Button
                                type='button'
                                size='icon'
                                variant='ghost'
                                className='h-7 w-7 text-destructive'
                                aria-label={t('common.delete')}
                                title={t('common.delete')}
                                onClick={() => setDeleteTarget(sink)}
                                data-testid={`siem-sink-delete-${sink.sinkId}`}
                              >
                                <Trash2 className='size-3.5' />
                              </Button>
                            </>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* Dead Letter Queue */}
      <Card data-testid='audit-siem-dlq-card'>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <AlertTriangle className='size-4 text-amber-600' />
              <span>{t('auditLogs.siem.dlqTitle')}</span>
              <Badge variant={dlqItems.length > 0 ? 'destructive' : 'secondary'}>
                {dlqItems.length}
              </Badge>
            </CardTitle>
            <CardDescription className='text-xs'>{t('auditLogs.siem.dlqDesc')}</CardDescription>
          </div>
          <div className='flex items-center gap-2'>
            <select
              value={dlqSinkFilter}
              onChange={(e) => setDlqSinkFilter(e.target.value)}
              className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
            >
              <option value=''>{t('auditLogs.siem.allSinks')}</option>
              {sinks.map((s) => (
                <option key={s.sinkId} value={s.sinkId}>
                  {s.name}
                </option>
              ))}
            </select>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={dlqQ.isFetching}
              onClick={() => void dlqQ.refetch()}
            >
              <RefreshCw className={`mr-1.5 size-3.5 ${dlqQ.isFetching ? 'animate-spin' : ''}`} />
              {t('common.refresh')}
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('auditLogs.siem.dlqColSink')}</TableHead>
                  <TableHead>{t('auditLogs.siem.dlqColRange')}</TableHead>
                  <TableHead>{t('auditLogs.siem.dlqColAttempts')}</TableHead>
                  <TableHead>{t('auditLogs.siem.dlqColError')}</TableHead>
                  <TableHead>{t('auditLogs.colTime')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {dlqQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={6}
                    error={dlqQ.error}
                    onRetry={() => void dlqQ.refetch()}
                    isRetrying={dlqQ.isFetching}
                    testId='siem-dlq-error'
                  />
                ) : dlqItems.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className='py-6 text-center text-xs text-muted-foreground'>
                      {dlqQ.isLoading ? t('common.loading') : t('auditLogs.siem.dlqEmpty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  dlqItems.map((entry) => (
                    <TableRow key={entry.dlqId} data-testid={`siem-dlq-row-${entry.dlqId}`}>
                      <TableCell className='text-xs'>
                        <div className='font-medium'>
                          {sinkNameById[entry.sinkId] || entry.sinkId}
                        </div>
                        <div className='font-mono text-[10px] text-muted-foreground'>
                          {entry.dlqId}
                        </div>
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        #{entry.fromSeq} – #{entry.toSeq} ({entry.eventCount})
                      </TableCell>
                      <TableCell className='font-mono text-xs'>{entry.attempts}</TableCell>
                      <TableCell className='max-w-xs truncate text-xs text-destructive' title={entry.lastError}>
                        {entry.lastError}
                      </TableCell>
                      <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                        {new Date(entry.updatedAt || entry.createdAt).toLocaleString()}
                      </TableCell>
                      <TableCell className='text-right'>
                        {canWrite && (
                          <Button
                            type='button'
                            size='sm'
                            variant='outline'
                            className='h-7 gap-1 text-xs'
                            disabled={retryingId === entry.dlqId}
                            onClick={() => void handleRetryDlq(entry)}
                            data-testid={`siem-dlq-retry-${entry.dlqId}`}
                          >
                            {retryingId === entry.dlqId ? (
                              <Loader2 className='size-3 animate-spin' />
                            ) : (
                              <RotateCcw className='size-3' />
                            )}
                            <span>{t('storage.capacity.retryJobBtn')}</span>
                          </Button>
                        )}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* Create / Edit SIEM Sink Dialog */}
      <Dialog open={editorOpen} onOpenChange={setEditorOpen}>
        <DialogContent
          className='max-h-[88vh] overflow-y-auto sm:max-w-lg'
          data-testid='siem-sink-dialog'
        >
          <DialogHeader>
            <DialogTitle>
              {editing ? t('auditLogs.siem.editSinkTitle') : t('auditLogs.siem.addSinkTitle')}
            </DialogTitle>
            <DialogDescription>{t('auditLogs.siem.sinkDialogDesc')}</DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              saveMut.mutate()
            }}
            className='space-y-4'
          >
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('auditLogs.siem.colName')}</Label>
                <Input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  placeholder='Production Splunk HEC'
                  data-testid='siem-form-name'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('auditLogs.siem.colKind')}</Label>
                <select
                  value={kind}
                  disabled={Boolean(editing)}
                  onChange={(e) => setKind(e.target.value as adminAPI.AuditSIEMSinkKind)}
                  className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm disabled:opacity-60'
                  data-testid='siem-form-kind'
                >
                  {SINK_KINDS.map((k) => (
                    <option key={k} value={k}>
                      {t(`auditLogs.siem.kinds.${k}`)}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            {(kind === 'syslog_rfc5424' || kind === 'cef') && (
              <div className='grid gap-3 sm:grid-cols-3'>
                <div className='space-y-1 sm:col-span-2'>
                  <Label className='text-xs'>{t('auditLogs.siem.syslogEndpointLabel')}</Label>
                  <Input
                    value={endpoint}
                    onChange={(e) => setEndpoint(e.target.value)}
                    required
                    placeholder='siem.internal:6514'
                    className='font-mono text-xs'
                    data-testid='siem-form-endpoint'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('auditLogs.siem.protocolLabel')}</Label>
                  <select
                    value={protocol}
                    onChange={(e) => setProtocol(e.target.value)}
                    className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                    data-testid='siem-form-protocol'
                  >
                    <option value='tcp'>TCP</option>
                    <option value='udp'>UDP</option>
                    <option value='tcp+tls'>TCP + TLS</option>
                  </select>
                </div>
                <div className='flex items-center justify-between rounded-md border px-3 py-2 sm:col-span-3'>
                  <Label className='text-xs'>{t('auditLogs.siem.tlsSkipVerifyLabel')}</Label>
                  <Switch checked={tlsSkipVerify} onCheckedChange={setTlsSkipVerify} />
                </div>
              </div>
            )}

            {kind === 'webhook' && (
              <div className='space-y-3'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('auditLogs.siem.webhookUrlLabel')}</Label>
                  <Input
                    type='url'
                    value={endpoint}
                    onChange={(e) => setEndpoint(e.target.value)}
                    required
                    placeholder='https://siem.example.com/ingest'
                    className='font-mono text-xs'
                    data-testid='siem-form-endpoint'
                  />
                </div>
                <div className='grid gap-3 sm:grid-cols-2'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('auditLogs.siem.authHeaderLabel')}</Label>
                    <Input
                      value={authHeaderName}
                      onChange={(e) => setAuthHeaderName(e.target.value)}
                      placeholder='Authorization'
                      className='font-mono text-xs'
                    />
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('auditLogs.siem.secretLabel')}</Label>
                    <Input
                      type='password'
                      value={secret}
                      onChange={(e) => setSecret(e.target.value)}
                      placeholder={
                        editing?.hasSecret
                          ? t('storage.stores.secretPreservedHint')
                          : t('auditLogs.siem.secretPlaceholder')
                      }
                      className='font-mono text-xs'
                      data-testid='siem-form-secret'
                    />
                  </div>
                </div>
                {editing?.hasSecret && (
                  <div className='flex items-center justify-between rounded-md border px-3 py-2'>
                    <Label className='text-xs'>{t('auditLogs.siem.clearSecretLabel')}</Label>
                    <Switch checked={clearSecret} onCheckedChange={setClearSecret} />
                  </div>
                )}
                <div className='flex items-center justify-between rounded-md border px-3 py-2'>
                  <Label className='text-xs'>{t('auditLogs.siem.tlsSkipVerifyLabel')}</Label>
                  <Switch checked={tlsSkipVerify} onCheckedChange={setTlsSkipVerify} />
                </div>
              </div>
            )}

            {kind === 's3_archive' && (
              <div className='space-y-1'>
                <Label className='text-xs'>{t('auditLogs.siem.bucketPrefixLabel')}</Label>
                <Input
                  value={bucketPrefix}
                  onChange={(e) => setBucketPrefix(e.target.value)}
                  placeholder='compliance-audit/ndjson'
                  className='font-mono text-xs'
                  data-testid='siem-form-bucket-prefix'
                />
                <p className='text-[11px] text-muted-foreground'>
                  {t('auditLogs.siem.bucketPrefixHint')}
                </p>
              </div>
            )}

            <div className='space-y-1'>
              <Label className='text-xs'>{t('auditLogs.siem.actionPrefixesLabel')}</Label>
              <Textarea
                value={actionPrefixesText}
                onChange={(e) => setActionPrefixesText(e.target.value)}
                rows={2}
                placeholder='auth., acl., retention., secrets.'
                className='font-mono text-xs'
              />
              <p className='text-[11px] text-muted-foreground'>
                {t('auditLogs.siem.actionPrefixesHint')}
              </p>
            </div>

            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <Label className='text-xs'>{t('auditLogs.siem.colEnabled')}</Label>
              <Switch checked={enabled} onCheckedChange={setEnabled} />
            </div>

            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setEditorOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type='submit' disabled={saveMut.isPending} data-testid='siem-form-submit'>
                {saveMut.isPending ? t('common.saving') : t('common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(o) => !o && setDeleteTarget(null)}
        destructive
        title={t('common.delete')}
        desc={t('auditLogs.siem.deleteConfirm', { name: deleteTarget?.name || '' })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        isLoading={deleteMut.isPending}
        handleConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget.sinkId)}
      />
    </div>
  )
}
