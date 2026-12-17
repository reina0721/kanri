import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileSearch, Loader2, RefreshCw, Save } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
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

interface ContentDlpTabProps {
  canWrite: boolean
  dlpConfig?: adminAPI.RuntimeConfigNamespaceView
  dlpReady?: boolean
}

export function ContentDlpTab({
  canWrite,
  dlpConfig,
  dlpReady = Boolean(dlpConfig),
}: ContentDlpTabProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [draft, setDraft] = useState<Record<string, unknown> | null>(null)
  const [scannerFilter, setScannerFilter] = useState('')
  const [actionFilter, setActionFilter] = useState('')

  const scansQ = useQuery({
    queryKey: ['admin-dlp-scans', scannerFilter, actionFilter],
    queryFn: () =>
      adminAPI.listDlpScanEvents({
        scanner: scannerFilter || undefined,
        action: actionFilter || undefined,
        limit: 50,
      }),
  })

  const effective = useMemo(
    () => ({ ...(dlpConfig?.values ?? {}), ...(draft ?? {}) }),
    [dlpConfig?.values, draft],
  )

  const saveMut = useMutation({
    mutationFn: async () => {
      if (!dlpReady) {
        throw new Error(t('common.loadError'))
      }
      const rawCustom = String(effective.contentScanCustomRules ?? '[]').trim()
      if (rawCustom) {
        try {
          const parsed: unknown = JSON.parse(rawCustom)
          if (!Array.isArray(parsed)) {
            throw new Error('must be array')
          }
        } catch {
          throw new Error(t('dlp.contentScan.invalidCustomRulesJson'))
        }
      }
      return adminAPI.putRuntimeConfigNamespace(
        'security.dlp',
        effective,
        t('dlp.contentScan.changeNote'),
      )
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'security.dlp'], saved)
      setDraft(null)
      toast.success(t('dlp.policySavedToast'))
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'security.dlp'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const maxMb = Math.round(Number(effective.contentScanMaxBytes ?? 20971520) / (1024 * 1024))
  const events = scansQ.data ?? []

  return (
    <div className='space-y-4'>
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <FileSearch className='size-4 text-primary' />
            <span>{t('dlp.contentScan.title')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>{t('dlp.contentScan.desc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          <div className='grid gap-3 md:grid-cols-3'>
            <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
              <div>
                <Label className='text-xs font-medium'>{t('dlp.contentScan.enabled')}</Label>
                <p className='text-[11px] text-muted-foreground'>
                  {t('dlp.contentScan.enabledHint')}
                </p>
              </div>
              <Switch
                disabled={!canWrite}
                checked={Boolean(effective.contentScanEnabled)}
                onCheckedChange={(v) => setDraft({ ...effective, contentScanEnabled: v })}
                data-testid='dlp-switch-content-scan-enabled'
              />
            </div>

            <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
              <div>
                <Label className='text-xs font-medium'>{t('dlp.contentScan.builtinPii')}</Label>
                <p className='text-[11px] text-muted-foreground'>
                  {t('dlp.contentScan.builtinPiiHint')}
                </p>
              </div>
              <Switch
                disabled={!canWrite}
                checked={
                  effective.contentScanBuiltinPii === undefined
                    ? true
                    : Boolean(effective.contentScanBuiltinPii)
                }
                onCheckedChange={(v) => setDraft({ ...effective, contentScanBuiltinPii: v })}
              />
            </div>

            <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
              <div>
                <Label className='text-xs font-medium'>{t('dlp.contentScan.builtinSecrets')}</Label>
                <p className='text-[11px] text-muted-foreground'>
                  {t('dlp.contentScan.builtinSecretsHint')}
                </p>
              </div>
              <Switch
                disabled={!canWrite}
                checked={
                  effective.contentScanBuiltinSecrets === undefined
                    ? true
                    : Boolean(effective.contentScanBuiltinSecrets)
                }
                onCheckedChange={(v) => setDraft({ ...effective, contentScanBuiltinSecrets: v })}
              />
            </div>
          </div>

          <div className='grid gap-3 sm:grid-cols-3'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('dlp.contentScan.modeLabel')}</Label>
              <select
                disabled={!canWrite}
                value={String(effective.contentScanMode ?? 'alert')}
                onChange={(e) => setDraft({ ...effective, contentScanMode: e.target.value })}
                className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                data-testid='dlp-content-scan-mode-select'
              >
                <option value='alert'>{t('dlp.contentScan.modeAlert')}</option>
                <option value='block'>{t('dlp.contentScan.modeBlock')}</option>
                <option value='quarantine'>{t('dlp.contentScan.modeQuarantine')}</option>
              </select>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('dlp.contentScan.maxSizeMb')}</Label>
              <Input
                disabled={!canWrite}
                type='number'
                min={1}
                max={100}
                value={maxMb}
                onChange={(e) => {
                  const mb = Math.min(100, Math.max(1, Number(e.target.value) || 20))
                  setDraft({ ...effective, contentScanMaxBytes: mb * 1024 * 1024 })
                }}
                className='font-mono text-sm'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('dlp.contentScan.keywordsLabel')}</Label>
              <Input
                disabled={!canWrite}
                value={String(effective.contentScanKeywords ?? '')}
                onChange={(e) => setDraft({ ...effective, contentScanKeywords: e.target.value })}
                placeholder='TOP SECRET, CONFIDENTIAL'
                className='text-xs'
              />
            </div>
          </div>

          <div className='space-y-1'>
            <Label className='text-xs'>{t('dlp.contentScan.customRulesJson')}</Label>
            <textarea
              disabled={!canWrite}
              rows={4}
              value={String(effective.contentScanCustomRules ?? '[]')}
              onChange={(e) => setDraft({ ...effective, contentScanCustomRules: e.target.value })}
              placeholder='[{"name":"internal_project","pattern":"PROJ-[0-9]{6}","severity":"high","action":"block"}]'
              className='w-full rounded-md border border-input bg-background p-2 font-mono text-xs'
              data-testid='dlp-content-custom-rules-input'
            />
          </div>

          {canWrite && (
            <div className='flex justify-end'>
              <Button
                type='button'
                disabled={saveMut.isPending || !dlpReady}
                onClick={() => saveMut.mutate()}
                data-testid='dlp-save-content-scan-btn'
              >
                {saveMut.isPending ? (
                  <Loader2 className='mr-1.5 size-4 animate-spin' />
                ) : (
                  <Save className='mr-1.5 size-4' />
                )}
                {t('common.save')}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Scan Events Audit Table */}
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
          <div>
            <CardTitle className='text-base'>{t('dlp.contentScan.eventsTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('dlp.contentScan.eventsDesc')}</CardDescription>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <select
              value={scannerFilter}
              onChange={(e) => setScannerFilter(e.target.value)}
              className='h-8 rounded-md border border-input bg-background px-2 text-xs'
            >
              <option value=''>{t('dlp.contentScan.allScanners')}</option>
              <option value='content_dlp'>content_dlp</option>
              <option value='antivirus'>antivirus</option>
            </select>
            <select
              value={actionFilter}
              onChange={(e) => setActionFilter(e.target.value)}
              className='h-8 rounded-md border border-input bg-background px-2 text-xs'
            >
              <option value=''>{t('dlp.contentScan.allActions')}</option>
              <option value='alert'>alert</option>
              <option value='block'>block</option>
              <option value='quarantine'>quarantine</option>
            </select>
            <Button type='button' size='sm' variant='outline' onClick={() => void scansQ.refetch()}>
              <RefreshCw className='mr-1.5 size-3.5' />
              {t('common.refresh')}
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('dlp.contentScan.colFile')}</TableHead>
                  <TableHead>{t('dlp.contentScan.colScanner')}</TableHead>
                  <TableHead>{t('dlp.contentScan.colVerdict')}</TableHead>
                  <TableHead>{t('dlp.contentScan.colFindings')}</TableHead>
                  <TableHead>{t('dlp.colUpdatedAt')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {scansQ.isLoading ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-8 text-center'>
                      <Loader2 className='mx-auto size-5 animate-spin text-muted-foreground' />
                    </TableCell>
                  </TableRow>
                ) : events.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-8 text-center text-xs text-muted-foreground'>
                      {t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  events.map((ev) => (
                    <TableRow key={ev.eventId} data-testid={`dlp-scan-event-${ev.eventId}`}>
                      <TableCell>
                        <div className='font-medium'>{ev.filename || ev.sha256.slice(0, 12)}</div>
                        <div className='font-mono text-[11px] text-muted-foreground'>
                          {ev.mimeType || 'application/octet-stream'} · {ev.sizeBytes} B
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge variant='outline' className='font-mono text-[10px]'>
                          {ev.scanner}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant={
                            ev.action === 'block' || ev.action === 'quarantine'
                              ? 'destructive'
                              : 'secondary'
                          }
                          className='uppercase text-[10px]'
                        >
                          {ev.action}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <div className='flex flex-wrap gap-1'>
                          {(ev.findings ?? []).map((f, idx) => (
                            <Badge key={idx} variant='outline' className='font-mono text-[10px]'>
                              {f.rule}
                              {f.snippet ? `: ${f.snippet}` : ''}
                            </Badge>
                          ))}
                          {(ev.findings ?? []).length === 0 && (
                            <span className='text-xs text-muted-foreground'>{ev.summary}</span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        {new Date(ev.createdAt).toLocaleString()}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
