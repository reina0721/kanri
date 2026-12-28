import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  Bell,
  Bot,
  Check,
  CheckCircle2,
  Copy,
  FileImage,
  KeyRound,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  ScanText,
  Search,
  Send,
  Sparkles,
  Trash2,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminSpaceOptions } from '@/lib/entity-pickers'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { OfficePreviewDiagnosticsExtras } from './office-preview-diagnostics'

export type DiagnosticsSection = 'search' | 'preview' | 'notifications'

const IM_PROVIDERS: adminAPI.AdminImProvider[] = ['feishu', 'dingtalk', 'wecom', 'slack', 'teams']
const IM_EVENTS = ['approval.*', 'comment.*', 'share.*', 'node.*', 'lock.*', '*'] as const

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

function splitCsv(raw: string): string[] | undefined {
  const arr = raw
    .split(/[\s,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  return arr.length > 0 ? arr : undefined
}

export function DiagnosticsPanel({
  activeSection,
  onSectionChange,
}: {
  activeSection?: DiagnosticsSection
  onSectionChange?: (section: DiagnosticsSection) => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWriteSearch = useAuthStore((s) =>
    s.hasPermission('admin.search.write', 'admin.runtimeconfig.write'),
  )
  const canWriteConfig = useAuthStore((s) => s.hasPermission('admin.runtimeconfig.write'))

  const [internalSection, setInternalSection] = useState<DiagnosticsSection>('search')
  const section = activeSection ?? internalSection
  const setSection = (next: DiagnosticsSection) => {
    setInternalSection(next)
    onSectionChange?.(next)
  }

  // --- Search Diagnostics state ---
  const [reindexSpaceId, setReindexSpaceId] = useState('')
  const [reindexSpaceLabel, setReindexSpaceLabel] = useState('')
  const [globalReindexConfirmOpen, setGlobalReindexConfirmOpen] = useState(false)
  const [probeDriver, setProbeDriver] = useState<'meilisearch' | 'opensearch' | 'bleve'>(
    'meilisearch',
  )
  const [probeEndpoint, setProbeEndpoint] = useState('')
  const [probeIndexName, setProbeIndexName] = useState('')
  const [probeApiKey, setProbeApiKey] = useState('')
  const [probeUsername, setProbeUsername] = useState('')
  const [probePassword, setProbePassword] = useState('')
  const [probeCidrs, setProbeCidrs] = useState('')
  const [searchProbeResult, setSearchProbeResult] =
    useState<adminAPI.AdminSearchProbeResult | null>(null)

  // --- Preview / Watermark / OCR state ---
  const [extUrl, setExtUrl] = useState('')
  const [extToken, setExtToken] = useState('')
  const [extTimeout, setExtTimeout] = useState('')
  const [extCidrs, setExtCidrs] = useState('')
  const [extProbeResult, setExtProbeResult] =
    useState<adminAPI.AdminPreviewExternalProbeResult | null>(null)

  const [ocrDriver, setOcrDriver] = useState<'http' | 'tesseract_cli' | 'disabled'>('http')
  const [ocrEndpoint, setOcrEndpoint] = useState('')
  const [ocrToken, setOcrToken] = useState('')
  const [ocrFormat, setOcrFormat] = useState<'multipart' | 'json_base64'>('multipart')
  const [ocrBin, setOcrBin] = useState('')
  const [ocrLanguages, setOcrLanguages] = useState('')
  const [ocrProbeResult, setOcrProbeResult] = useState<adminAPI.AdminPreviewOcrProbeResult | null>(
    null,
  )

  const [wmText, setWmText] = useState('CONFIDENTIAL · Kanri Demo')
  const [wmOpacity, setWmOpacity] = useState(0.2)
  const [wmRotation, setWmRotation] = useState(-30)
  const [wmFontSize, setWmFontSize] = useState(24)
  const [wmTiled, setWmTiled] = useState(true)
  const [wmSample, setWmSample] = useState<adminAPI.AdminWatermarkSampleResult | null>(null)

  // --- Notifications / Web Push / IM Channels state ---
  const [vapidSubject, setVapidSubject] = useState('mailto:admin@example.com')
  const [vapidApply, setVapidApply] = useState(true)
  const [vapidConfirmOpen, setVapidConfirmOpen] = useState(false)
  const [generatedVapid, setGeneratedVapid] = useState<adminAPI.AdminVapidKeypairResult | null>(
    null,
  )
  const [copiedKeyField, setCopiedKeyField] = useState<'public' | 'private' | null>(null)

  const [pushTitle, setPushTitle] = useState('Kanri Test Push')
  const [pushBody, setPushBody] = useState('Diagnostic push notification from Kanri Console')
  const [pushDeviceId, setPushDeviceId] = useState('')
  const [pushResult, setPushResult] = useState<adminAPI.AdminPushTestResult | null>(null)

  const [imEditorOpen, setImEditorOpen] = useState(false)
  const [editingIm, setEditingIm] = useState<adminAPI.AdminImChannel | null>(null)
  const [imName, setImName] = useState('')
  const [imProvider, setImProvider] = useState<adminAPI.AdminImProvider>('feishu')
  const [imWebhookUrl, setImWebhookUrl] = useState('')
  const [imSecret, setImSecret] = useState('')
  const [imSpaceId, setImSpaceId] = useState('')
  const [imSpaceLabel, setImSpaceLabel] = useState('')
  const [imEvents, setImEvents] = useState<string[]>(['approval.*'])
  const [imEnabled, setImEnabled] = useState(true)
  const [deleteImTarget, setDeleteImTarget] = useState<adminAPI.AdminImChannel | null>(null)
  const [testingImId, setTestingImId] = useState<string | null>(null)

  // Queries
  const searchStatusQ = useQuery({
    queryKey: ['admin-search-status'],
    queryFn: () => adminAPI.getAdminSearchStatus(),
    enabled: section === 'search',
    retry: false,
  })

  const previewStatusQ = useQuery({
    queryKey: ['admin-preview-status'],
    queryFn: () => adminAPI.getAdminPreviewStatus(),
    enabled: section === 'preview',
    retry: false,
  })

  const notifStatusQ = useQuery({
    queryKey: ['admin-notifications-status'],
    queryFn: () => adminAPI.getAdminNotificationsStatus(),
    enabled: section === 'notifications',
    retry: false,
  })

  const imChannelsQ = useQuery({
    queryKey: ['admin-im-channels'],
    queryFn: () => adminAPI.listAdminImChannels(),
    enabled: section === 'notifications',
    retry: false,
  })

  // --- Search mutations ---
  const reindexMut = useMutation({
    mutationFn: (spaceId?: string) => adminAPI.triggerAdminSearchReindex(spaceId),
    onSuccess: (res, spaceId) => {
      setGlobalReindexConfirmOpen(false)
      toast.success(
        spaceId
          ? t('system.diagnostics.search.spaceReindexQueued', {
              space: reindexSpaceLabel || spaceId,
              jobId: res.jobId || 'sync',
            })
          : t('system.runtime.searchReindexQueued'),
      )
      void searchStatusQ.refetch()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const searchProbeMut = useMutation({
    mutationFn: () =>
      adminAPI.probeAdminSearch({
        driver: probeDriver,
        endpoint: probeEndpoint.trim() || undefined,
        indexName: probeIndexName.trim() || undefined,
        apiKey: probeDriver === 'meilisearch' ? probeApiKey.trim() || undefined : undefined,
        username: probeDriver === 'opensearch' ? probeUsername.trim() || undefined : undefined,
        password: probeDriver === 'opensearch' ? probePassword.trim() || undefined : undefined,
        allowedInternalCidrs: splitCsv(probeCidrs),
      }),
    onSuccess: (res) => {
      setSearchProbeResult(res)
      if (res.healthy) {
        toast.success(t('system.diagnostics.probeHealthyToast', { latencyMs: res.latencyMs }))
      } else {
        toast.error(res.message || t('system.diagnostics.probeFailedToast'))
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  // --- Preview / OCR / Watermark mutations ---
  const extProbeMut = useMutation({
    mutationFn: () =>
      adminAPI.probeAdminPreviewExternal({
        externalServiceUrl: extUrl.trim() || undefined,
        externalServiceToken: extToken.trim() || undefined,
        externalTimeoutSeconds: extTimeout.trim() ? Number(extTimeout) || undefined : undefined,
        allowedInternalCidrs: splitCsv(extCidrs),
      }),
    onSuccess: (res) => {
      setExtProbeResult(res)
      if (res.healthy) {
        toast.success(t('system.diagnostics.probeHealthyToast', { latencyMs: res.latencyMs }))
      } else {
        toast.error(res.message || t('system.diagnostics.probeFailedToast'))
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const ocrProbeMut = useMutation({
    mutationFn: () =>
      adminAPI.probeAdminPreviewOcr({
        driver: ocrDriver,
        endpoint: ocrDriver === 'http' ? ocrEndpoint.trim() || undefined : undefined,
        apiToken: ocrDriver === 'http' ? ocrToken.trim() || undefined : undefined,
        httpFormat: ocrDriver === 'http' ? ocrFormat : undefined,
        tesseractBin: ocrDriver === 'tesseract_cli' ? ocrBin.trim() || undefined : undefined,
        languages: ocrLanguages.trim() || undefined,
      }),
    onSuccess: (res) => {
      setOcrProbeResult(res)
      if (res.healthy) {
        toast.success(t('system.diagnostics.probeHealthyToast', { latencyMs: res.latencyMs }))
      } else {
        toast.error(res.message || t('system.diagnostics.probeFailedToast'))
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const watermarkMut = useMutation({
    mutationFn: () =>
      adminAPI.generateAdminWatermarkSample({
        text: wmText.trim() || undefined,
        opacity: wmOpacity,
        rotation: wmRotation,
        fontSize: wmFontSize,
        tiled: wmTiled,
      }),
    onSuccess: (res) => setWmSample(res),
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  // --- Notifications / Push / IM mutations ---
  const vapidMut = useMutation({
    mutationFn: () =>
      adminAPI.generateAdminVapidKeys({
        apply: vapidApply,
        subject: vapidSubject.trim() || undefined,
      }),
    onSuccess: (res) => {
      setVapidConfirmOpen(false)
      setGeneratedVapid(res)
      setCopiedKeyField(null)
      toast.success(
        res.applied
          ? t('system.diagnostics.notifications.vapidAppliedToast')
          : t('system.diagnostics.notifications.vapidGeneratedToast'),
      )
      void qc.invalidateQueries({ queryKey: ['admin-notifications-status'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const testPushMut = useMutation({
    mutationFn: () =>
      adminAPI.testAdminPush({
        deviceId: pushDeviceId.trim() || undefined,
        title: pushTitle.trim() || undefined,
        body: pushBody.trim() || undefined,
      }),
    onSuccess: (res) => {
      setPushResult(res)
      if (res.delivered > 0) {
        toast.success(
          t('system.diagnostics.notifications.pushTestSuccessToast', {
            delivered: res.delivered,
            attempted: res.attempted,
          }),
        )
      } else {
        toast.warning(
          t('system.diagnostics.notifications.pushTestNoneDelivered', {
            attempted: res.attempted,
          }),
        )
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const openCreateIm = () => {
    setEditingIm(null)
    setImName('')
    setImProvider('feishu')
    setImWebhookUrl('')
    setImSecret('')
    setImSpaceId('')
    setImSpaceLabel('')
    setImEvents(['approval.*'])
    setImEnabled(true)
    setImEditorOpen(true)
  }

  const openEditIm = (ch: adminAPI.AdminImChannel) => {
    setEditingIm(ch)
    setImName(ch.name)
    setImProvider(
      IM_PROVIDERS.includes(ch.provider as adminAPI.AdminImProvider)
        ? (ch.provider as adminAPI.AdminImProvider)
        : 'feishu',
    )
    setImWebhookUrl(ch.webhookUrl)
    setImSecret('')
    setImSpaceId(ch.spaceId ?? '')
    setImSpaceLabel('')
    setImEvents(ch.events.length > 0 ? [...ch.events] : ['*'])
    setImEnabled(ch.enabled)
    setImEditorOpen(true)
  }

  const toggleImEvent = (ev: string) => {
    setImEvents((prev) => {
      if (ev === '*') return prev.includes('*') ? [] : ['*']
      const withoutStar = prev.filter((x) => x !== '*')
      return withoutStar.includes(ev) ? withoutStar.filter((x) => x !== ev) : [...withoutStar, ev]
    })
  }

  const saveImMut = useMutation({
    mutationFn: () => {
      const payload = {
        name: imName.trim(),
        provider: imProvider,
        webhookUrl: imWebhookUrl.trim(),
        secret: imSecret.trim() || undefined,
        spaceId: imSpaceId || undefined,
        events: imEvents.length > 0 ? imEvents : ['*'],
        enabled: imEnabled,
      }
      if (editingIm) {
        return adminAPI.updateAdminImChannel(editingIm.channelId, payload)
      }
      return adminAPI.createAdminImChannel(payload)
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setImEditorOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-im-channels'] })
      void qc.invalidateQueries({ queryKey: ['admin-notifications-status'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteImMut = useMutation({
    mutationFn: (channelId: string) => adminAPI.deleteAdminImChannel(channelId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteImTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-im-channels'] })
      void qc.invalidateQueries({ queryKey: ['admin-notifications-status'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleTestImChannel = async (ch: adminAPI.AdminImChannel) => {
    setTestingImId(ch.channelId)
    try {
      const att = await adminAPI.testAdminImChannel(ch.channelId, {
        title: 'Kanri IM Channel Test',
        body: `Test notification for ${ch.name}`,
      })
      if (att.delivered) {
        toast.success(
          t('system.diagnostics.notifications.imTestSuccessToast', {
            name: ch.name,
            latencyMs: att.latencyMs ?? 0,
          }),
        )
      } else {
        toast.error(
          t('system.diagnostics.notifications.imTestFailedToast', {
            name: ch.name,
            error: att.errorText || `HTTP ${att.statusCode ?? 0}`,
          }),
        )
      }
      void qc.invalidateQueries({ queryKey: ['admin-im-channels'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTestingImId(null)
    }
  }

  const copyVapidKey = async (field: 'public' | 'private', value: string) => {
    const ok = await copyTextToClipboard(value)
    if (ok) {
      setCopiedKeyField(field)
      toast.success(t('webhooks.secretCopied'))
    } else {
      toast.error(t('webhooks.copyFailed'))
    }
  }

  const searchSt = searchStatusQ.data
  const previewSt = previewStatusQ.data
  const notifSt = notifStatusQ.data
  const imChannels = imChannelsQ.data ?? []

  return (
    <div className='space-y-4' data-testid='system-diagnostics-panel'>
      <Tabs
        value={section}
        onValueChange={(v) => setSection(v as DiagnosticsSection)}
        className='space-y-4'
      >
        <TabsList className='flex-wrap'>
          <TabsTrigger value='search' data-testid='diag-tab-search'>
            <Search className='mr-1.5 size-3.5' />
            {t('system.diagnostics.tabs.search')}
          </TabsTrigger>
          <TabsTrigger value='preview' data-testid='diag-tab-preview'>
            <FileImage className='mr-1.5 size-3.5' />
            {t('system.diagnostics.tabs.preview')}
          </TabsTrigger>
          <TabsTrigger value='notifications' data-testid='diag-tab-notifications'>
            <Bell className='mr-1.5 size-3.5' />
            {t('system.diagnostics.tabs.notifications')}
          </TabsTrigger>
        </TabsList>

        {/* 1. Full-Text Search Diagnostics */}
        <TabsContent value='search' className='space-y-4'>
          <Card data-testid='diag-search-status-card'>
            <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
              <div>
                <CardTitle className='flex items-center gap-2 text-base'>
                  <Activity className='size-4 text-primary' />
                  <span>{t('system.diagnostics.search.statusTitle')}</span>
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.diagnostics.search.statusDesc')}
                </CardDescription>
              </div>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => void searchStatusQ.refetch()}
                disabled={searchStatusQ.isFetching}
              >
                <RefreshCw className='mr-1.5 size-3.5' />
                {t('common.refresh')}
              </Button>
            </CardHeader>
            <CardContent className='space-y-4'>
              {searchStatusQ.isLoading ? (
                <Loader2 className='mx-auto my-6 size-5 animate-spin text-muted-foreground' />
              ) : searchSt ? (
                <>
                  <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                    <div className='rounded-lg border px-3 py-2.5'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('system.diagnostics.search.driverLabel')}
                      </div>
                      <div
                        className='mt-1 flex items-center gap-2 font-mono text-sm font-semibold'
                        data-testid='diag-search-driver'
                      >
                        <span>{searchSt.driver || 'disabled'}</span>
                        <Badge variant={searchSt.ready ? 'secondary' : 'destructive'}>
                          {searchSt.ready
                            ? t('system.diagnostics.readyBadge')
                            : t('system.diagnostics.notReadyBadge')}
                        </Badge>
                      </div>
                    </div>

                    <div className='rounded-lg border px-3 py-2.5'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('system.diagnostics.search.versionLatencyLabel')}
                      </div>
                      <div className='mt-1 font-mono text-sm font-semibold'>
                        {searchSt.serverVersion || '—'} ·{' '}
                        {searchSt.latencyMs !== undefined ? `${searchSt.latencyMs} ms` : '—'}
                      </div>
                    </div>

                    <div className='rounded-lg border px-3 py-2.5'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('system.diagnostics.search.indexDocsLabel')}
                      </div>
                      <div
                        className='mt-1 flex items-center gap-2 font-mono text-sm font-semibold'
                        data-testid='diag-search-doccount'
                      >
                        <span>{searchSt.docCount ?? 0}</span>
                        <Badge variant={searchSt.indexExists ? 'secondary' : 'outline'}>
                          {searchSt.indexExists
                            ? t('system.diagnostics.search.indexExistsYes')
                            : t('system.diagnostics.search.indexExistsNo')}
                        </Badge>
                      </div>
                    </div>

                    <div className='rounded-lg border px-3 py-2.5'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('system.diagnostics.search.lastReindexLabel')}
                      </div>
                      <div className='mt-1 truncate font-mono text-xs font-medium'>
                        {searchSt.lastReindexJob || '—'}
                      </div>
                      <div className='text-[11px] text-muted-foreground'>
                        {searchSt.lastReindexAt
                          ? new Date(searchSt.lastReindexAt).toLocaleString()
                          : '—'}
                      </div>
                    </div>
                  </div>
                  {searchSt.healthMessage && (
                    <p className='rounded-md border bg-muted/40 px-3 py-2 text-xs text-muted-foreground'>
                      {searchSt.healthMessage}
                    </p>
                  )}
                </>
              ) : (
                <p className='text-xs text-muted-foreground'>{t('common.empty')}</p>
              )}

              {canWriteSearch && (
                <div className='flex flex-wrap items-end gap-3 border-t pt-4'>
                  <div className='w-72 space-y-1'>
                    <Label className='text-xs'>
                      {t('system.diagnostics.search.spaceReindexLabel')}
                    </Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='diag-search-space'
                      fetchPage={fetchAdminSpaceOptions}
                      value={reindexSpaceId}
                      selectedLabel={reindexSpaceLabel}
                      onChange={(val, opt) => {
                        setReindexSpaceId(val)
                        setReindexSpaceLabel(opt?.label ?? '')
                      }}
                      placeholder={t('webhooks.selectSpacePlaceholder')}
                      searchPlaceholder={t('combobox.searchSpaces')}
                      testId='diag-search-space-combobox'
                    />
                  </div>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={reindexMut.isPending || !reindexSpaceId}
                    onClick={() => reindexMut.mutate(reindexSpaceId)}
                    data-testid='diag-search-reindex-space-btn'
                  >
                    {t('system.diagnostics.search.reindexSpaceBtn')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    disabled={reindexMut.isPending}
                    onClick={() => setGlobalReindexConfirmOpen(true)}
                    data-testid='diag-search-reindex-global-btn'
                  >
                    {t('system.diagnostics.search.reindexGlobalBtn')}
                  </Button>
                </div>
              )}
            </CardContent>
          </Card>

          <Card data-testid='diag-search-probe-card'>
            <CardHeader className='pb-3'>
              <CardTitle className='text-base'>
                {t('system.diagnostics.search.probeTitle')}
              </CardTitle>
              <CardDescription className='text-xs'>
                {t('system.diagnostics.search.probeDesc')}
              </CardDescription>
            </CardHeader>
            <CardContent className='space-y-4'>
              <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('system.diagnostics.search.driverLabel')}</Label>
                  <select
                    value={probeDriver}
                    onChange={(e) =>
                      setProbeDriver(e.target.value as 'meilisearch' | 'opensearch' | 'bleve')
                    }
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                    data-testid='diag-search-probe-driver'
                  >
                    <option value='meilisearch'>Meilisearch</option>
                    <option value='opensearch'>OpenSearch</option>
                    <option value='bleve'>Bleve (Embedded)</option>
                  </select>
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('system.diagnostics.endpointLabel')}</Label>
                  <Input
                    value={probeEndpoint}
                    onChange={(e) => setProbeEndpoint(e.target.value)}
                    placeholder='http://127.0.0.1:7700'
                    className='font-mono text-xs'
                    data-testid='diag-search-probe-endpoint'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>
                    {t('system.diagnostics.search.indexNameLabel')}
                  </Label>
                  <Input
                    value={probeIndexName}
                    onChange={(e) => setProbeIndexName(e.target.value)}
                    placeholder='kanri_nodes'
                    className='font-mono text-xs'
                    data-testid='diag-search-probe-index'
                  />
                </div>
                {probeDriver === 'meilisearch' && (
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('system.diagnostics.apiKeyLabel')}</Label>
                    <Input
                      type='password'
                      value={probeApiKey}
                      onChange={(e) => setProbeApiKey(e.target.value)}
                      className='font-mono text-xs'
                      data-testid='diag-search-probe-apikey'
                    />
                  </div>
                )}
                {probeDriver === 'opensearch' && (
                  <>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('users.username')}</Label>
                      <Input
                        value={probeUsername}
                        onChange={(e) => setProbeUsername(e.target.value)}
                        className='font-mono text-xs'
                      />
                    </div>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('auth.passwordPlaceholder')}</Label>
                      <Input
                        type='password'
                        value={probePassword}
                        onChange={(e) => setProbePassword(e.target.value)}
                        className='font-mono text-xs'
                      />
                    </div>
                  </>
                )}
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('system.diagnostics.internalCidrsLabel')}</Label>
                  <Input
                    value={probeCidrs}
                    onChange={(e) => setProbeCidrs(e.target.value)}
                    placeholder='10.0.0.0/8, 127.0.0.1/32'
                    className='font-mono text-xs'
                  />
                </div>
              </div>

              <Button
                type='button'
                size='sm'
                disabled={searchProbeMut.isPending || !canWriteSearch}
                onClick={() => searchProbeMut.mutate()}
                data-testid='diag-search-probe-btn'
              >
                {searchProbeMut.isPending ? (
                  <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                ) : (
                  <Play className='mr-1.5 size-3.5' />
                )}
                {t('system.diagnostics.runProbeBtn')}
              </Button>

              {searchProbeResult && (
                <div
                  className={`rounded-lg border p-3 text-xs ${
                    searchProbeResult.healthy
                      ? 'border-emerald-500/40 bg-emerald-500/5'
                      : 'border-destructive/40 bg-destructive/5'
                  }`}
                  data-testid='diag-search-probe-result'
                >
                  <div className='flex flex-wrap items-center gap-2 font-medium'>
                    {searchProbeResult.healthy ? (
                      <CheckCircle2 className='size-4 text-emerald-600' />
                    ) : (
                      <XCircle className='size-4 text-destructive' />
                    )}
                    <span>
                      {searchProbeResult.driver} · {searchProbeResult.latencyMs} ms
                    </span>
                    {searchProbeResult.serverVersion && (
                      <Badge variant='outline' className='font-mono text-[10px]'>
                        v{searchProbeResult.serverVersion}
                      </Badge>
                    )}
                    {searchProbeResult.docCount !== undefined && (
                      <Badge variant='secondary' className='font-mono text-[10px]'>
                        {searchProbeResult.docCount} docs
                      </Badge>
                    )}
                  </div>
                  {searchProbeResult.message && (
                    <p className='mt-1 text-muted-foreground'>{searchProbeResult.message}</p>
                  )}
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* 2. Preview, Watermark & OCR Diagnostics */}
        <TabsContent value='preview' className='space-y-4'>
          <Card data-testid='diag-preview-status-card'>
            <CardHeader className='flex flex-row items-center justify-between pb-3'>
              <div>
                <CardTitle className='text-base'>
                  {t('system.diagnostics.preview.statusTitle')}
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.diagnostics.preview.statusDesc')}
                </CardDescription>
              </div>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => void previewStatusQ.refetch()}
              >
                <RefreshCw className='mr-1.5 size-3.5' />
                {t('common.refresh')}
              </Button>
            </CardHeader>
            <CardContent>
              {previewStatusQ.isLoading ? (
                <Loader2 className='mx-auto my-6 size-5 animate-spin text-muted-foreground' />
              ) : previewSt ? (
                <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.preview.rendererLabel')}
                    </div>
                    <div className='mt-1 flex flex-wrap gap-1.5'>
                      <Badge variant={previewSt.enabled ? 'secondary' : 'outline'}>
                        {previewSt.enabled
                          ? t('webhooks.enabledBadge')
                          : t('webhooks.disabledBadge')}
                      </Badge>
                      <Badge variant={previewSt.cjkFontConfigured ? 'secondary' : 'outline'}>
                        CJK {previewSt.cjkFontConfigured ? 'OK' : '—'}
                      </Badge>
                    </div>
                  </div>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.preview.externalLabel')}
                    </div>
                    <div className='mt-1 flex items-center gap-1.5'>
                      <Badge variant={previewSt.externalConfigured ? 'secondary' : 'outline'}>
                        {previewSt.externalConfigured
                          ? t('system.diagnostics.configuredBadge')
                          : t('system.diagnostics.notConfiguredBadge')}
                      </Badge>
                    </div>
                    {previewSt.externalUrl && (
                      <div className='mt-1 truncate font-mono text-[11px] text-muted-foreground'>
                        {previewSt.externalUrl}
                      </div>
                    )}
                  </div>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.preview.ocrLabel')}
                    </div>
                    <div className='mt-1 flex items-center gap-1.5 font-mono text-xs font-medium'>
                      <Badge variant={previewSt.ocrEnabled ? 'secondary' : 'outline'}>
                        {previewSt.ocrDriver || 'disabled'}
                      </Badge>
                    </div>
                  </div>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.preview.artifactsLabel')}
                    </div>
                    <div className='mt-1 font-mono text-sm font-semibold'>
                      {previewSt.artifactCount} · {formatBytes(previewSt.artifactTotalBytes)}
                    </div>
                  </div>
                </div>
              ) : (
                <p className='text-xs text-muted-foreground'>{t('common.empty')}</p>
              )}
            </CardContent>
          </Card>

          <div className='grid gap-4 lg:grid-cols-2'>
            {/* Gotenberg External Converter Probe */}
            <Card data-testid='diag-preview-external-card'>
              <CardHeader className='pb-3'>
                <CardTitle className='text-base'>
                  {t('system.diagnostics.preview.externalProbeTitle')}
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.diagnostics.preview.externalProbeDesc')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-3'>
                <div className='grid gap-2.5 sm:grid-cols-2'>
                  <div className='space-y-1 sm:col-span-2'>
                    <Label className='text-xs'>{t('system.diagnostics.endpointLabel')}</Label>
                    <Input
                      value={extUrl}
                      onChange={(e) => setExtUrl(e.target.value)}
                      placeholder='http://gotenberg:3000'
                      className='font-mono text-xs'
                      data-testid='diag-ext-url-input'
                    />
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('system.diagnostics.apiKeyLabel')}</Label>
                    <Input
                      type='password'
                      value={extToken}
                      onChange={(e) => setExtToken(e.target.value)}
                      className='font-mono text-xs'
                    />
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>
                      {t('system.diagnostics.timeoutSecondsLabel')}
                    </Label>
                    <Input
                      type='number'
                      min={1}
                      value={extTimeout}
                      onChange={(e) => setExtTimeout(e.target.value)}
                      placeholder='30'
                      className='font-mono text-xs'
                    />
                  </div>
                  <div className='space-y-1 sm:col-span-2'>
                    <Label className='text-xs'>{t('system.diagnostics.internalCidrsLabel')}</Label>
                    <Input
                      value={extCidrs}
                      onChange={(e) => setExtCidrs(e.target.value)}
                      placeholder='10.0.0.0/8'
                      className='font-mono text-xs'
                    />
                  </div>
                </div>
                <Button
                  type='button'
                  size='sm'
                  disabled={extProbeMut.isPending || !canWriteConfig}
                  onClick={() => extProbeMut.mutate()}
                  data-testid='diag-ext-probe-btn'
                >
                  {extProbeMut.isPending ? (
                    <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                  ) : (
                    <Play className='mr-1.5 size-3.5' />
                  )}
                  {t('system.diagnostics.runProbeBtn')}
                </Button>
                {extProbeResult && (
                  <div
                    className={`rounded-lg border p-3 text-xs ${
                      extProbeResult.healthy
                        ? 'border-emerald-500/40 bg-emerald-500/5'
                        : 'border-destructive/40 bg-destructive/5'
                    }`}
                    data-testid='diag-ext-probe-result'
                  >
                    <div className='flex flex-wrap items-center gap-2 font-medium'>
                      {extProbeResult.healthy ? (
                        <CheckCircle2 className='size-4 text-emerald-600' />
                      ) : (
                        <XCircle className='size-4 text-destructive' />
                      )}
                      <span>
                        HTTP {extProbeResult.statusCode || '—'} · {extProbeResult.latencyMs} ms
                      </span>
                      {extProbeResult.version && (
                        <Badge variant='outline' className='font-mono text-[10px]'>
                          {extProbeResult.version}
                        </Badge>
                      )}
                      {extProbeResult.submodules &&
                        Object.entries(extProbeResult.submodules).map(([mod, status]) => (
                          <Badge
                            key={mod}
                            variant={status === 'up' || status === 'ok' ? 'secondary' : 'destructive'}
                            className='font-mono text-[10px]'
                          >
                            {mod}: {status}
                          </Badge>
                        ))}
                    </div>
                    {extProbeResult.message && (
                      <p className='mt-1 text-muted-foreground'>{extProbeResult.message}</p>
                    )}
                  </div>
                )}
              </CardContent>
            </Card>

            {/* OCR Engine Probe */}
            <Card data-testid='diag-preview-ocr-card'>
              <CardHeader className='pb-3'>
                <CardTitle className='flex items-center gap-2 text-base'>
                  <ScanText className='size-4 text-primary' />
                  <span>{t('system.diagnostics.preview.ocrProbeTitle')}</span>
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.diagnostics.preview.ocrProbeDesc')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-3'>
                <div className='grid gap-2.5 sm:grid-cols-2'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('system.diagnostics.search.driverLabel')}</Label>
                    <select
                      value={ocrDriver}
                      onChange={(e) =>
                        setOcrDriver(e.target.value as 'http' | 'tesseract_cli' | 'disabled')
                      }
                      className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='diag-ocr-driver-select'
                    >
                      <option value='http'>HTTP OCR Service</option>
                      <option value='tesseract_cli'>Tesseract CLI</option>
                      <option value='disabled'>Disabled</option>
                    </select>
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>
                      {t('system.diagnostics.preview.ocrLanguagesLabel')}
                    </Label>
                    <Input
                      value={ocrLanguages}
                      onChange={(e) => setOcrLanguages(e.target.value)}
                      placeholder='eng+chi_sim'
                      className='font-mono text-xs'
                    />
                  </div>
                  {ocrDriver === 'http' && (
                    <>
                      <div className='space-y-1 sm:col-span-2'>
                        <Label className='text-xs'>{t('system.diagnostics.endpointLabel')}</Label>
                        <Input
                          value={ocrEndpoint}
                          onChange={(e) => setOcrEndpoint(e.target.value)}
                          placeholder='http://ocr-service:8866/ocr'
                          className='font-mono text-xs'
                          data-testid='diag-ocr-endpoint-input'
                        />
                      </div>
                      <div className='space-y-1'>
                        <Label className='text-xs'>{t('system.diagnostics.apiKeyLabel')}</Label>
                        <Input
                          type='password'
                          value={ocrToken}
                          onChange={(e) => setOcrToken(e.target.value)}
                          className='font-mono text-xs'
                        />
                      </div>
                      <div className='space-y-1'>
                        <Label className='text-xs'>
                          {t('system.diagnostics.preview.ocrFormatLabel')}
                        </Label>
                        <select
                          value={ocrFormat}
                          onChange={(e) =>
                            setOcrFormat(e.target.value as 'multipart' | 'json_base64')
                          }
                          className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                        >
                          <option value='multipart'>multipart</option>
                          <option value='json_base64'>json_base64</option>
                        </select>
                      </div>
                    </>
                  )}
                  {ocrDriver === 'tesseract_cli' && (
                    <div className='space-y-1 sm:col-span-2'>
                      <Label className='text-xs'>
                        {t('system.diagnostics.preview.tesseractBinLabel')}
                      </Label>
                      <Input
                        value={ocrBin}
                        onChange={(e) => setOcrBin(e.target.value)}
                        placeholder='tesseract'
                        className='font-mono text-xs'
                      />
                    </div>
                  )}
                </div>
                <Button
                  type='button'
                  size='sm'
                  disabled={ocrProbeMut.isPending || !canWriteConfig}
                  onClick={() => ocrProbeMut.mutate()}
                  data-testid='diag-ocr-probe-btn'
                >
                  {ocrProbeMut.isPending ? (
                    <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                  ) : (
                    <Play className='mr-1.5 size-3.5' />
                  )}
                  {t('system.diagnostics.runProbeBtn')}
                </Button>
                {ocrProbeResult && (
                  <div
                    className={`rounded-lg border p-3 text-xs ${
                      ocrProbeResult.healthy
                        ? 'border-emerald-500/40 bg-emerald-500/5'
                        : 'border-destructive/40 bg-destructive/5'
                    }`}
                    data-testid='diag-ocr-probe-result'
                  >
                    <div className='flex items-center gap-2 font-medium'>
                      {ocrProbeResult.healthy ? (
                        <CheckCircle2 className='size-4 text-emerald-600' />
                      ) : (
                        <XCircle className='size-4 text-destructive' />
                      )}
                      <span>
                        {ocrProbeResult.driver} · {ocrProbeResult.latencyMs} ms
                      </span>
                    </div>
                    {ocrProbeResult.sampleOut && (
                      <p className='mt-1 font-mono text-[11px]'>{ocrProbeResult.sampleOut}</p>
                    )}
                    {ocrProbeResult.message && (
                      <p className='mt-1 text-muted-foreground'>{ocrProbeResult.message}</p>
                    )}
                  </div>
                )}
              </CardContent>
            </Card>
          </div>

          {/* Interactive Watermark Visual Previewer */}
          <Card data-testid='diag-watermark-card'>
            <CardHeader className='pb-3'>
              <CardTitle className='flex items-center gap-2 text-base'>
                <Sparkles className='size-4 text-primary' />
                <span>{t('system.diagnostics.preview.watermarkTitle')}</span>
              </CardTitle>
              <CardDescription className='text-xs'>
                {t('system.diagnostics.preview.watermarkDesc')}
              </CardDescription>
            </CardHeader>
            <CardContent className='grid gap-4 lg:grid-cols-12'>
              <div className='space-y-3 lg:col-span-5'>
                <div className='space-y-1'>
                  <Label className='text-xs'>
                    {t('system.diagnostics.preview.watermarkTextLabel')}
                  </Label>
                  <Input
                    value={wmText}
                    onChange={(e) => setWmText(e.target.value)}
                    data-testid='diag-wm-text-input'
                  />
                </div>
                <div className='grid grid-cols-3 gap-2'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>
                      {t('system.diagnostics.preview.watermarkOpacityLabel')}
                    </Label>
                    <Input
                      type='number'
                      step='0.05'
                      min={0.05}
                      max={1}
                      value={wmOpacity}
                      onChange={(e) => setWmOpacity(Number(e.target.value) || 0.2)}
                      className='font-mono text-xs'
                      data-testid='diag-wm-opacity-input'
                    />
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>
                      {t('system.diagnostics.preview.watermarkRotationLabel')}
                    </Label>
                    <Input
                      type='number'
                      min={-90}
                      max={90}
                      value={wmRotation}
                      onChange={(e) => setWmRotation(Number(e.target.value) || 0)}
                      className='font-mono text-xs'
                      data-testid='diag-wm-rotation-input'
                    />
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>
                      {t('system.diagnostics.preview.watermarkFontSizeLabel')}
                    </Label>
                    <Input
                      type='number'
                      min={8}
                      max={72}
                      value={wmFontSize}
                      onChange={(e) => setWmFontSize(Number(e.target.value) || 20)}
                      className='font-mono text-xs'
                      data-testid='diag-wm-fontsize-input'
                    />
                  </div>
                </div>
                <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                  <Label className='text-xs'>
                    {t('system.diagnostics.preview.watermarkTiledLabel')}
                  </Label>
                  <Switch
                    checked={wmTiled}
                    onCheckedChange={setWmTiled}
                    data-testid='diag-wm-tiled-switch'
                  />
                </div>
                <Button
                  type='button'
                  size='sm'
                  disabled={watermarkMut.isPending}
                  onClick={() => watermarkMut.mutate()}
                  data-testid='diag-wm-generate-btn'
                >
                  {watermarkMut.isPending ? (
                    <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                  ) : (
                    <FileImage className='mr-1.5 size-3.5' />
                  )}
                  {t('system.diagnostics.preview.watermarkGenerateBtn')}
                </Button>
              </div>
              <div className='flex items-center justify-center rounded-lg border bg-muted/20 p-3 lg:col-span-7'>
                {wmSample ? (
                  <div className='space-y-2 text-center'>
                    <img
                      src={`data:${wmSample.mimeType || 'image/png'};base64,${wmSample.dataBase64}`}
                      alt={wmSample.text}
                      className='max-h-64 rounded border shadow-sm'
                      data-testid='diag-wm-sample-img'
                    />
                    <p className='font-mono text-[11px] text-muted-foreground'>
                      {wmSample.width}×{wmSample.height} · {wmSample.text}
                    </p>
                  </div>
                ) : (
                  <p className='py-12 text-xs text-muted-foreground'>
                    {t('system.diagnostics.preview.watermarkEmptyHint')}
                  </p>
                )}
              </div>
            </CardContent>
          </Card>

          <OfficePreviewDiagnosticsExtras
            previewSt={previewSt}
            canWriteConfig={canWriteConfig}
            onRefreshStatus={() => void previewStatusQ.refetch()}
          />
        </TabsContent>

        {/* 3. Notifications, Web Push & Enterprise IM Diagnostics */}
        <TabsContent value='notifications' className='space-y-4'>
          <Card data-testid='diag-notif-status-card'>
            <CardHeader className='flex flex-row items-center justify-between pb-3'>
              <div>
                <CardTitle className='text-base'>
                  {t('system.diagnostics.notifications.statusTitle')}
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.diagnostics.notifications.statusDesc')}
                </CardDescription>
              </div>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => void notifStatusQ.refetch()}
              >
                <RefreshCw className='mr-1.5 size-3.5' />
                {t('common.refresh')}
              </Button>
            </CardHeader>
            <CardContent>
              {notifStatusQ.isLoading ? (
                <Loader2 className='mx-auto my-6 size-5 animate-spin text-muted-foreground' />
              ) : notifSt ? (
                <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-5'>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>Web Push (VAPID)</div>
                    <Badge
                      variant={notifSt.vapidConfigured ? 'secondary' : 'outline'}
                      className='mt-1'
                      data-testid='diag-notif-vapid-badge'
                    >
                      {notifSt.vapidConfigured
                        ? t('system.diagnostics.configuredBadge')
                        : t('system.diagnostics.notConfiguredBadge')}
                    </Badge>
                  </div>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>FCM (Android)</div>
                    <Badge
                      variant={notifSt.fcmConfigured ? 'secondary' : 'outline'}
                      className='mt-1'
                    >
                      {notifSt.fcmConfigured
                        ? t('system.diagnostics.configuredBadge')
                        : t('system.diagnostics.notConfiguredBadge')}
                    </Badge>
                  </div>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>APNs (iOS)</div>
                    <Badge
                      variant={notifSt.apnsConfigured ? 'secondary' : 'outline'}
                      className='mt-1'
                    >
                      {notifSt.apnsConfigured
                        ? notifSt.apnsProduction
                          ? 'Prod'
                          : 'Sandbox'
                        : t('system.diagnostics.notConfiguredBadge')}
                    </Badge>
                  </div>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.notifications.mobileGatewayLabel')}
                    </div>
                    <Badge
                      variant={notifSt.mobileGatewayConfigured ? 'secondary' : 'outline'}
                      className='mt-1'
                    >
                      {notifSt.mobileGatewayConfigured
                        ? t('system.diagnostics.configuredBadge')
                        : t('system.diagnostics.notConfiguredBadge')}
                    </Badge>
                  </div>
                  <div className='rounded-lg border px-3 py-2.5'>
                    <div className='text-[11px] text-muted-foreground'>
                      {t('system.diagnostics.notifications.activeDevicesLabel')}
                    </div>
                    <div className='mt-1 font-mono text-lg font-bold' data-testid='diag-notif-devices'>
                      {notifSt.activePushDeviceCount}
                    </div>
                  </div>
                </div>
              ) : (
                <p className='text-xs text-muted-foreground'>{t('common.empty')}</p>
              )}
            </CardContent>
          </Card>

          <div className='grid gap-4 lg:grid-cols-2'>
            {/* One-Click VAPID Keypair Generator */}
            <Card data-testid='diag-vapid-card'>
              <CardHeader className='pb-3'>
                <CardTitle className='flex items-center gap-2 text-base'>
                  <KeyRound className='size-4 text-primary' />
                  <span>{t('system.diagnostics.notifications.vapidTitle')}</span>
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.diagnostics.notifications.vapidDesc')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-3'>
                <div className='space-y-1'>
                  <Label className='text-xs'>
                    {t('system.diagnostics.notifications.vapidSubjectLabel')}
                  </Label>
                  <Input
                    value={vapidSubject}
                    onChange={(e) => setVapidSubject(e.target.value)}
                    placeholder='mailto:admin@example.com'
                    className='font-mono text-xs'
                    data-testid='diag-vapid-subject-input'
                  />
                </div>
                <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                  <Label className='text-xs'>
                    {t('system.diagnostics.notifications.vapidApplyLabel')}
                  </Label>
                  <Switch
                    checked={vapidApply}
                    onCheckedChange={setVapidApply}
                    data-testid='diag-vapid-apply-switch'
                  />
                </div>
                <Button
                  type='button'
                  size='sm'
                  disabled={vapidMut.isPending || !canWriteConfig}
                  onClick={() => setVapidConfirmOpen(true)}
                  data-testid='diag-vapid-generate-btn'
                >
                  {vapidMut.isPending ? (
                    <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                  ) : (
                    <KeyRound className='mr-1.5 size-3.5' />
                  )}
                  {t('system.diagnostics.notifications.vapidGenerateBtn')}
                </Button>

                {generatedVapid && (
                  <div
                    className='space-y-2 rounded-lg border bg-muted/30 p-3 text-xs'
                    data-testid='diag-vapid-result'
                  >
                    <div className='flex items-center justify-between'>
                      <span className='font-medium'>
                        {t('system.diagnostics.notifications.vapidPublicKeyLabel')}
                      </span>
                      {generatedVapid.applied && (
                        <Badge variant='secondary'>
                          {t('system.diagnostics.notifications.vapidAppliedBadge')}
                        </Badge>
                      )}
                    </div>
                    <div className='flex items-center gap-1.5'>
                      <code className='flex-1 truncate rounded bg-background px-2 py-1 font-mono text-[11px]'>
                        {generatedVapid.vapidPublicKey}
                      </code>
                      <Button
                        type='button'
                        size='icon'
                        variant='outline'
                        className='h-7 w-7'
                        aria-label={copiedKeyField === 'public' ? t('common.copied') : t('common.copy')}
                        title={copiedKeyField === 'public' ? t('common.copied') : t('common.copy')}
                        onClick={() => void copyVapidKey('public', generatedVapid.vapidPublicKey)}
                      >
                        {copiedKeyField === 'public' ? (
                          <Check className='size-3.5' />
                        ) : (
                          <Copy className='size-3.5' />
                        )}
                      </Button>
                    </div>
                    <span className='block font-medium'>
                      {t('system.diagnostics.notifications.vapidPrivateKeyLabel')}
                    </span>
                    <div className='flex items-center gap-1.5'>
                      <code className='flex-1 truncate rounded bg-background px-2 py-1 font-mono text-[11px]'>
                        {generatedVapid.vapidPrivateKey}
                      </code>
                      <Button
                        type='button'
                        size='icon'
                        variant='outline'
                        className='h-7 w-7'
                        aria-label={copiedKeyField === 'private' ? t('common.copied') : t('common.copy')}
                        title={copiedKeyField === 'private' ? t('common.copied') : t('common.copy')}
                        onClick={() => void copyVapidKey('private', generatedVapid.vapidPrivateKey)}
                      >
                        {copiedKeyField === 'private' ? (
                          <Check className='size-3.5' />
                        ) : (
                          <Copy className='size-3.5' />
                        )}
                      </Button>
                    </div>
                  </div>
                )}
              </CardContent>
            </Card>

            {/* Send Test Push */}
            <Card data-testid='diag-push-test-card'>
              <CardHeader className='pb-3'>
                <CardTitle className='flex items-center gap-2 text-base'>
                  <Send className='size-4 text-primary' />
                  <span>{t('system.diagnostics.notifications.pushTestTitle')}</span>
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.diagnostics.notifications.pushTestDesc')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-3'>
                <div className='space-y-1'>
                  <Label className='text-xs'>
                    {t('system.diagnostics.notifications.pushTitleLabel')}
                  </Label>
                  <Input
                    value={pushTitle}
                    onChange={(e) => setPushTitle(e.target.value)}
                    data-testid='diag-push-title-input'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>
                    {t('system.diagnostics.notifications.pushBodyLabel')}
                  </Label>
                  <Input
                    value={pushBody}
                    onChange={(e) => setPushBody(e.target.value)}
                    data-testid='diag-push-body-input'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>
                    {t('system.diagnostics.notifications.pushDeviceIdLabel')}
                  </Label>
                  <Input
                    value={pushDeviceId}
                    onChange={(e) => setPushDeviceId(e.target.value)}
                    placeholder={t('system.diagnostics.notifications.pushDeviceIdPlaceholder')}
                    className='font-mono text-xs'
                  />
                </div>
                <Button
                  type='button'
                  size='sm'
                  disabled={testPushMut.isPending || !canWriteConfig}
                  onClick={() => testPushMut.mutate()}
                  data-testid='diag-push-send-btn'
                >
                  {testPushMut.isPending ? (
                    <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                  ) : (
                    <Send className='mr-1.5 size-3.5' />
                  )}
                  {t('system.diagnostics.notifications.pushSendBtn')}
                </Button>
                {pushResult && (
                  <div
                    className='space-y-1.5 rounded-lg border bg-muted/30 p-3 text-xs'
                    data-testid='diag-push-result'
                  >
                    <div className='font-medium'>
                      {t('system.diagnostics.notifications.pushSummary', {
                        attempted: pushResult.attempted,
                        delivered: pushResult.delivered,
                        failed: pushResult.failed,
                      })}
                    </div>
                    {pushResult.results.map((att, idx) => (
                      <div
                        key={`${att.deviceId || idx}`}
                        className='flex items-center justify-between gap-2 text-[11px]'
                      >
                        <span className='font-mono'>{att.channel}</span>
                        <Badge variant={att.delivered ? 'secondary' : 'destructive'}>
                          {att.delivered
                            ? `OK (${att.latencyMs ?? 0} ms)`
                            : att.errorText || `HTTP ${att.statusCode ?? 0}`}
                        </Badge>
                      </div>
                    ))}
                  </div>
                )}
              </CardContent>
            </Card>
          </div>

          {/* Enterprise IM Bot Channels */}
          <Card data-testid='diag-im-channels-card'>
            <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
              <div>
                <CardTitle className='flex items-center gap-2 text-base'>
                  <Bot className='size-4 text-primary' />
                  <span>{t('system.diagnostics.notifications.imTitle')}</span>
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('system.diagnostics.notifications.imDesc')}
                </CardDescription>
              </div>
              {canWriteConfig && (
                <Button
                  type='button'
                  size='sm'
                  onClick={openCreateIm}
                  data-testid='diag-im-create-btn'
                >
                  <Plus className='mr-1.5 size-4' />
                  {t('system.diagnostics.notifications.imCreateBtn')}
                </Button>
              )}
            </CardHeader>
            <CardContent>
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('system.diagnostics.notifications.imColName')}</TableHead>
                      <TableHead>{t('system.diagnostics.notifications.imColProvider')}</TableHead>
                      <TableHead>{t('webhooks.colEvents')}</TableHead>
                      <TableHead>{t('common.status')}</TableHead>
                      <TableHead className='text-right'>{t('common.actions')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {imChannelsQ.isLoading ? (
                      <TableRow>
                        <TableCell colSpan={5} className='py-8 text-center'>
                          <Loader2 className='mx-auto size-5 animate-spin text-muted-foreground' />
                        </TableCell>
                      </TableRow>
                    ) : imChannels.length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={5}
                          className='py-8 text-center text-xs text-muted-foreground'
                        >
                          {t('system.diagnostics.notifications.imEmpty')}
                        </TableCell>
                      </TableRow>
                    ) : (
                      imChannels.map((ch) => (
                        <TableRow key={ch.channelId} data-testid={`diag-im-row-${ch.channelId}`}>
                          <TableCell>
                            <div className='font-medium'>{ch.name}</div>
                            <div className='max-w-xs truncate font-mono text-xs text-muted-foreground'>
                              {ch.webhookUrl}
                            </div>
                          </TableCell>
                          <TableCell>
                            <Badge variant='outline' className='text-xs'>
                              {t(`system.diagnostics.notifications.imProviders.${ch.provider}`, {
                                defaultValue: ch.provider,
                              })}
                            </Badge>
                          </TableCell>
                          <TableCell>
                            <div className='flex flex-wrap gap-1'>
                              {ch.events.map((ev) => (
                                <Badge key={ev} variant='outline' className='font-mono text-[10px]'>
                                  {ev}
                                </Badge>
                              ))}
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className='flex flex-wrap items-center gap-1'>
                              <Badge variant={ch.enabled ? 'secondary' : 'outline'}>
                                {ch.enabled
                                  ? t('webhooks.enabledBadge')
                                  : t('webhooks.disabledBadge')}
                              </Badge>
                              {ch.lastStatus && (
                                <Badge
                                  variant={
                                    ch.lastStatus === 'ok' || ch.lastStatus === 'succeeded'
                                      ? 'secondary'
                                      : 'destructive'
                                  }
                                  className='text-[10px]'
                                >
                                  {ch.lastStatus}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className='text-right'>
                            {canWriteConfig && (
                              <div className='flex justify-end gap-1'>
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='outline'
                                  className='h-7 gap-1 text-xs'
                                  disabled={testingImId === ch.channelId}
                                  onClick={() => void handleTestImChannel(ch)}
                                  data-testid={`diag-im-test-${ch.channelId}`}
                                >
                                  {testingImId === ch.channelId ? (
                                    <Loader2 className='size-3.5 animate-spin' />
                                  ) : (
                                    <Send className='size-3.5' />
                                  )}
                                  <span>{t('webhooks.testBtn')}</span>
                                </Button>
                                <Button
                                  type='button'
                                  size='icon'
                                  variant='ghost'
                                  className='h-7 w-7'
                                  aria-label={t('common.edit')}
                                  title={t('common.edit')}
                                  onClick={() => openEditIm(ch)}
                                  data-testid={`diag-im-edit-${ch.channelId}`}
                                >
                                  <Pencil className='size-3.5' />
                                </Button>
                                <Button
                                  type='button'
                                  size='icon'
                                  variant='ghost'
                                  className='h-7 w-7 text-destructive'
                                  aria-label={t('common.delete')}
                                  title={t('common.delete')}
                                  onClick={() => setDeleteImTarget(ch)}
                                  data-testid={`diag-im-delete-${ch.channelId}`}
                                >
                                  <Trash2 className='size-3.5' />
                                </Button>
                              </div>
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
        </TabsContent>
      </Tabs>

      {/* Global Search Reindex ConfirmDialog */}
      <ConfirmDialog
        open={globalReindexConfirmOpen}
        onOpenChange={setGlobalReindexConfirmOpen}
        title={t('system.diagnostics.search.reindexGlobalConfirmTitle')}
        desc={t('system.diagnostics.search.reindexGlobalConfirmDesc')}
        confirmText={t('system.diagnostics.search.reindexGlobalBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={reindexMut.isPending}
        handleConfirm={() => reindexMut.mutate(undefined)}
      />

      {/* Generate VAPID Keypair ConfirmDialog */}
      <ConfirmDialog
        open={vapidConfirmOpen}
        onOpenChange={setVapidConfirmOpen}
        destructive={vapidApply}
        title={t('system.diagnostics.notifications.vapidConfirmTitle')}
        desc={
          vapidApply
            ? t('system.diagnostics.notifications.vapidConfirmApplyDesc')
            : t('system.diagnostics.notifications.vapidConfirmPreviewDesc')
        }
        confirmText={t('system.diagnostics.notifications.vapidGenerateBtn')}
        cancelBtnText={t('common.cancel')}
        isLoading={vapidMut.isPending}
        handleConfirm={() => vapidMut.mutate()}
      />

      {/* Create / Edit Enterprise IM Channel Dialog */}
      <Dialog open={imEditorOpen} onOpenChange={setImEditorOpen}>
        <DialogContent className='sm:max-w-lg' data-testid='diag-im-editor-dialog'>
          <DialogHeader>
            <DialogTitle>
              {editingIm
                ? t('system.diagnostics.notifications.imEditTitle')
                : t('system.diagnostics.notifications.imCreateTitle')}
            </DialogTitle>
            <DialogDescription className='text-xs'>
              {t('system.diagnostics.notifications.imDialogDesc')}
            </DialogDescription>
          </DialogHeader>
          <div className='space-y-3 py-2'>
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('system.diagnostics.notifications.imColName')}</Label>
                <Input
                  value={imName}
                  onChange={(e) => setImName(e.target.value)}
                  placeholder='Ops Alerts Bot'
                  data-testid='diag-im-name-input'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>
                  {t('system.diagnostics.notifications.imColProvider')}
                </Label>
                <select
                  value={imProvider}
                  onChange={(e) => setImProvider(e.target.value as adminAPI.AdminImProvider)}
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  data-testid='diag-im-provider-select'
                >
                  {IM_PROVIDERS.map((p) => (
                    <option key={p} value={p}>
                      {t(`system.diagnostics.notifications.imProviders.${p}`)}
                    </option>
                  ))}
                </select>
              </div>
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('webhooks.fieldUrl')}</Label>
              <Input
                type='url'
                value={imWebhookUrl}
                onChange={(e) => setImWebhookUrl(e.target.value)}
                placeholder='https://open.feishu.cn/open-apis/bot/v2/hook/...'
                className='font-mono text-xs'
                data-testid='diag-im-url-input'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>
                {t('system.diagnostics.notifications.imSecretLabel')}
              </Label>
              <Input
                type='password'
                value={imSecret}
                onChange={(e) => setImSecret(e.target.value)}
                placeholder={
                  editingIm?.hasSecret
                    ? t('system.diagnostics.notifications.imSecretKeepPlaceholder')
                    : ''
                }
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>
                {t('system.diagnostics.notifications.imSpaceLabel')}
              </Label>
              <RemoteEntityCombobox
                queryKeyPrefix='diag-im-space'
                fetchPage={fetchAdminSpaceOptions}
                value={imSpaceId}
                selectedLabel={imSpaceLabel}
                onChange={(val, opt) => {
                  setImSpaceId(val)
                  setImSpaceLabel(opt?.label ?? '')
                }}
                placeholder={t('shares.allSpaces')}
                searchPlaceholder={t('combobox.searchSpaces')}
                testId='diag-im-space-combobox'
              />
            </div>
            <div className='space-y-1.5'>
              <Label className='text-xs'>{t('webhooks.fieldEvents')}</Label>
              <div className='grid grid-cols-2 gap-2 rounded-lg border p-2.5'>
                {IM_EVENTS.map((ev) => (
                  <label key={ev} className='flex cursor-pointer items-center gap-2 text-xs'>
                    <Checkbox
                      checked={imEvents.includes(ev)}
                      onCheckedChange={() => toggleImEvent(ev)}
                    />
                    <span className='font-mono'>{ev}</span>
                  </label>
                ))}
              </div>
            </div>
            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <Label className='text-xs'>{t('webhooks.fieldEnabled')}</Label>
              <Switch checked={imEnabled} onCheckedChange={setImEnabled} />
            </div>
          </div>
          <DialogFooter>
            <Button type='button' variant='outline' onClick={() => setImEditorOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              type='button'
              disabled={saveImMut.isPending || !imName.trim() || !imWebhookUrl.trim()}
              onClick={() => saveImMut.mutate()}
              data-testid='diag-im-save-btn'
            >
              {saveImMut.isPending && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
              {t('common.save')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete IM Channel ConfirmDialog */}
      <ConfirmDialog
        open={deleteImTarget !== null}
        onOpenChange={(open) => !open && setDeleteImTarget(null)}
        destructive
        title={t('system.diagnostics.notifications.imDeleteConfirmTitle')}
        desc={t('system.diagnostics.notifications.imDeleteConfirmDesc', {
          name: deleteImTarget?.name ?? '',
        })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        isLoading={deleteImMut.isPending}
        handleConfirm={() => deleteImTarget && deleteImMut.mutate(deleteImTarget.channelId)}
      />
    </div>
  )
}
