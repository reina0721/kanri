import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  History,
  KeyRound,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  RotateCw,
  Send,
  Trash2,
  Webhook,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminSpaceOptions } from '@/lib/entity-pickers'
import { useAuthStore } from '@/stores/auth-store'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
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
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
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
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { QueryErrorBanner, QueryErrorTableRow } from '@/components/query-error-state'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

const WEBHOOK_EVENT_PATTERNS = [
  'node.*',
  'space.*',
  'approval.*',
  'comment.*',
  'share.*',
  'lock.*',
  '*',
] as const

function formatJsonPretty(raw?: string): string {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

function deliveryStatusVariant(
  status: string,
): 'default' | 'secondary' | 'destructive' | 'outline' {
  if (status === 'succeeded') return 'secondary'
  if (status === 'failed' || status === 'dead_letter') return 'destructive'
  return 'outline'
}

export type WebhooksTab = 'global' | 'space'

interface WebhooksPageProps {
  initialTab?: WebhooksTab
  onTabChange?: (tab: WebhooksTab) => void
}

export function WebhooksPage({ initialTab = 'global', onTabChange }: WebhooksPageProps = {}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) => s.hasPermission('admin.webhooks.write'))

  const [activeTab, setActiveTab] = useState<WebhooksTab>(initialTab)
  const [prevInitialTab, setPrevInitialTab] = useState<WebhooksTab>(initialTab)
  if (prevInitialTab !== initialTab) {
    setPrevInitialTab(initialTab)
    setActiveTab(initialTab)
  }
  const [selectedSpaceId, setSelectedSpaceId] = useState('')
  const [selectedSpaceLabel, setSelectedSpaceLabel] = useState('')

  // Create / edit dialog state
  const [editorOpen, setEditorOpen] = useState(false)
  const [editing, setEditing] = useState<adminAPI.WebhookSubscription | null>(null)
  const [formName, setFormName] = useState('')
  const [formUrl, setFormUrl] = useState('')
  const [formEvents, setFormEvents] = useState<string[]>(['node.*'])
  const [formEnabled, setFormEnabled] = useState(true)

  // One-time secret reveal dialog
  const [revealedSecret, setRevealedSecret] = useState<{
    name: string
    secret: string
  } | null>(null)
  const [copiedSecret, setCopiedSecret] = useState(false)

  // Confirmations
  const [deleteTarget, setDeleteTarget] = useState<adminAPI.WebhookSubscription | null>(null)
  const [rotateTarget, setRotateTarget] = useState<adminAPI.WebhookSubscription | null>(null)
  const [testingId, setTestingId] = useState<string | null>(null)

  // Deliveries drawer state
  const [deliveriesTarget, setDeliveriesTarget] = useState<adminAPI.WebhookSubscription | null>(
    null,
  )
  const [deliveryStatusFilter, setDeliveryStatusFilter] = useState('')
  const [deliveryEventFilter, setDeliveryEventFilter] = useState('')
  const debouncedEventFilter = useDebouncedValue(deliveryEventFilter.trim(), 300)
  const [deliveryPage, setDeliveryPage] = useState(1)
  const [expandedDeliveryId, setExpandedDeliveryId] = useState<string | null>(null)
  const [redeliveringId, setRedeliveringId] = useState<string | null>(null)

  const globalQ = useQuery({
    queryKey: ['admin-webhooks', 'global'],
    queryFn: () => adminAPI.listAdminWebhooks({ scope: 'global' }),
    enabled: activeTab === 'global',
  })

  const spaceQ = useQuery({
    queryKey: ['space-webhooks', selectedSpaceId],
    queryFn: () => adminAPI.listSpaceWebhooks(selectedSpaceId),
    enabled: activeTab === 'space' && Boolean(selectedSpaceId),
  })

  const deliveriesScope = deliveriesTarget?.scope
  const deliveriesSpaceId = deliveriesTarget?.spaceId
  const deliveriesWebhookId = deliveriesTarget?.webhookId

  const deliveriesQ = useQuery({
    queryKey: [
      'webhook-deliveries',
      deliveriesScope,
      deliveriesSpaceId,
      deliveriesWebhookId,
      deliveryStatusFilter,
      debouncedEventFilter,
      deliveryPage,
    ],
    queryFn: () => {
      if (!deliveriesWebhookId) return Promise.resolve({ items: [], total: 0 })
      const params = {
        page: deliveryPage,
        pageSize: 20,
        status: deliveryStatusFilter || undefined,
        eventType: debouncedEventFilter || undefined,
      }
      if (deliveriesScope === 'space' && deliveriesSpaceId) {
        return adminAPI.listSpaceWebhookDeliveries(
          deliveriesSpaceId,
          deliveriesWebhookId,
          params,
        )
      }
      return adminAPI.listAdminWebhookDeliveries(deliveriesWebhookId, params)
    },
    enabled: Boolean(deliveriesWebhookId),
  })

  const activeQuery = activeTab === 'global' ? globalQ : spaceQ
  const activeItems = activeTab === 'global' ? (globalQ.data ?? []) : (spaceQ.data ?? [])
  const activeLoading = activeQuery.isLoading

  const invalidateCurrent = () => {
    if (activeTab === 'global') {
      void qc.invalidateQueries({ queryKey: ['admin-webhooks', 'global'] })
    } else if (selectedSpaceId) {
      void qc.invalidateQueries({ queryKey: ['space-webhooks', selectedSpaceId] })
    }
  }

  const openCreate = () => {
    setEditing(null)
    setFormName('')
    setFormUrl('')
    setFormEvents(['node.*'])
    setFormEnabled(true)
    setEditorOpen(true)
  }

  const openEdit = (sub: adminAPI.WebhookSubscription) => {
    setEditing(sub)
    setFormName(sub.name)
    setFormUrl(sub.url)
    setFormEvents(sub.events.length > 0 ? [...sub.events] : ['*'])
    setFormEnabled(sub.enabled)
    setEditorOpen(true)
  }

  const toggleEventPattern = (pattern: string) => {
    setFormEvents((prev) => {
      if (pattern === '*') {
        return prev.includes('*') ? [] : ['*']
      }
      const withoutStar = prev.filter((e) => e !== '*')
      return withoutStar.includes(pattern)
        ? withoutStar.filter((e) => e !== pattern)
        : [...withoutStar, pattern]
    })
  }

  const saveMut = useMutation({
    mutationFn: async () => {
      const payload = {
        name: formName.trim(),
        url: formUrl.trim(),
        events: formEvents.length > 0 ? formEvents : ['*'],
        enabled: formEnabled,
      }
      if (editing) {
        if (editing.scope === 'space' && editing.spaceId) {
          return adminAPI.updateSpaceWebhook(editing.spaceId, editing.webhookId, payload)
        }
        return adminAPI.updateAdminWebhook(editing.webhookId, payload)
      }
      if (activeTab === 'space') {
        return adminAPI.createSpaceWebhook(selectedSpaceId, payload)
      }
      return adminAPI.createAdminWebhook(payload)
    },
    onSuccess: (sub) => {
      setEditorOpen(false)
      invalidateCurrent()
      if (!editing && sub.secret) {
        setCopiedSecret(false)
        setRevealedSecret({ name: sub.name, secret: sub.secret })
      }
      toast.success(editing ? t('webhooks.updatedToast') : t('webhooks.createdToast'))
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteMut = useMutation({
    mutationFn: (sub: adminAPI.WebhookSubscription) =>
      sub.scope === 'space' && sub.spaceId
        ? adminAPI.deleteSpaceWebhook(sub.spaceId, sub.webhookId)
        : adminAPI.deleteAdminWebhook(sub.webhookId),
    onSuccess: () => {
      setDeleteTarget(null)
      invalidateCurrent()
      toast.success(t('webhooks.deletedToast'))
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const rotateMut = useMutation({
    mutationFn: (sub: adminAPI.WebhookSubscription) =>
      sub.scope === 'space' && sub.spaceId
        ? adminAPI.rotateSpaceWebhookSecret(sub.spaceId, sub.webhookId)
        : adminAPI.rotateAdminWebhookSecret(sub.webhookId),
    onSuccess: (sub) => {
      setRotateTarget(null)
      invalidateCurrent()
      if (sub.secret) {
        setCopiedSecret(false)
        setRevealedSecret({ name: sub.name, secret: sub.secret })
      }
      toast.success(t('webhooks.rotatedToast'))
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleTest = async (sub: adminAPI.WebhookSubscription) => {
    setTestingId(sub.webhookId)
    try {
      const del =
        sub.scope === 'space' && sub.spaceId
          ? await adminAPI.testSpaceWebhook(sub.spaceId, sub.webhookId)
          : await adminAPI.testAdminWebhook(sub.webhookId)
      if (del.status === 'succeeded') {
        toast.success(
          t('webhooks.testSuccessToast', {
            statusCode: del.statusCode ?? 200,
            durationMs: del.durationMs ?? 0,
          }),
        )
      } else {
        toast.error(
          t('webhooks.testFailedToast', {
            statusCode: del.statusCode ?? 0,
            error: del.errorMessage || del.status,
          }),
        )
      }
      invalidateCurrent()
      void qc.invalidateQueries({ queryKey: ['webhook-deliveries'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTestingId(null)
    }
  }

  const handleRedeliver = async (del: adminAPI.WebhookDelivery) => {
    if (!deliveriesTarget) return
    setRedeliveringId(del.deliveryId)
    try {
      const res =
        deliveriesTarget.scope === 'space' && deliveriesTarget.spaceId
          ? await adminAPI.redeliverSpaceWebhookDelivery(
              deliveriesTarget.spaceId,
              deliveriesTarget.webhookId,
              del.deliveryId,
            )
          : await adminAPI.redeliverAdminWebhookDelivery(
              deliveriesTarget.webhookId,
              del.deliveryId,
            )
      if (res.status === 'succeeded') {
        toast.success(
          t('webhooks.redeliverSuccessToast', {
            statusCode: res.statusCode ?? 200,
            durationMs: res.durationMs ?? 0,
          }),
        )
      } else {
        toast.error(
          t('webhooks.redeliverFailedToast', {
            error: res.errorMessage || res.status,
          }),
        )
      }
      void qc.invalidateQueries({ queryKey: ['webhook-deliveries'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setRedeliveringId(null)
    }
  }

  const handleCopySecret = async () => {
    if (!revealedSecret?.secret) return
    const ok = await copyTextToClipboard(revealedSecret.secret)
    if (ok) {
      setCopiedSecret(true)
      toast.success(t('webhooks.secretCopied'))
    } else {
      toast.error(t('webhooks.copyFailed'))
    }
  }

  const renderTable = (items: adminAPI.WebhookSubscription[], loading: boolean) => (
    <div className='rounded-md border'>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('webhooks.colNameUrl')}</TableHead>
            <TableHead>{t('webhooks.colEvents')}</TableHead>
            <TableHead>{t('webhooks.colSecret')}</TableHead>
            <TableHead>{t('common.status')}</TableHead>
            <TableHead className='text-right'>{t('common.actions')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {loading ? (
            <TableRow>
              <TableCell colSpan={5} className='py-8 text-center text-sm text-muted-foreground'>
                <Loader2 className='mx-auto size-5 animate-spin' />
              </TableCell>
            </TableRow>
          ) : activeQuery.isError ? (
            <QueryErrorTableRow
              colSpan={5}
              error={activeQuery.error}
              onRetry={() => void activeQuery.refetch()}
              isRetrying={activeQuery.isFetching}
              testId='webhooks-error-row'
            />
          ) : items.length === 0 ? (
            <TableRow>
              <TableCell colSpan={5} className='py-8 text-center text-sm text-muted-foreground'>
                {t('webhooks.empty')}
              </TableCell>
            </TableRow>
          ) : (
            items.map((sub) => (
              <TableRow key={sub.webhookId} data-testid={`webhook-row-${sub.webhookId}`}>
                <TableCell>
                  <div className='font-medium'>{sub.name}</div>
                  <div className='max-w-sm truncate font-mono text-xs text-muted-foreground'>
                    {sub.url}
                  </div>
                  {sub.lastError && (
                    <div
                      className='mt-0.5 max-w-sm break-words text-[11px] text-destructive'
                      title={sub.lastError}
                    >
                      {sub.lastError}
                    </div>
                  )}
                </TableCell>
                <TableCell>
                  <div className='flex max-w-xs flex-wrap gap-1'>
                    {sub.events.map((ev) => (
                      <Badge key={ev} variant='outline' className='font-mono text-[10px]'>
                        {ev}
                      </Badge>
                    ))}
                  </div>
                </TableCell>
                <TableCell className='font-mono text-xs text-muted-foreground'>
                  {sub.secretPrefix ? `${sub.secretPrefix}…` : '—'}
                </TableCell>
                <TableCell>
                  <div className='flex flex-wrap items-center gap-1.5'>
                    <Badge variant={sub.enabled ? 'secondary' : 'outline'}>
                      {sub.enabled ? t('webhooks.enabledBadge') : t('webhooks.disabledBadge')}
                    </Badge>
                    {sub.consecutiveFailures > 0 && (
                      <Badge variant='destructive' className='text-[10px]'>
                        {t('webhooks.failuresBadge', { count: sub.consecutiveFailures })}
                      </Badge>
                    )}
                  </div>
                </TableCell>
                <TableCell className='text-right'>
                  <div className='flex justify-end gap-1'>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      className='h-7 gap-1 text-xs'
                      onClick={() => {
                        setDeliveriesTarget(sub)
                        setDeliveryStatusFilter('')
                        setDeliveryEventFilter('')
                        setDeliveryPage(1)
                        setExpandedDeliveryId(null)
                      }}
                      data-testid={`webhook-deliveries-btn-${sub.webhookId}`}
                    >
                      <History className='size-3.5' />
                      <span>{t('webhooks.deliveriesBtn')}</span>
                    </Button>
                    {canWrite && (
                      <>
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          className='h-7 gap-1 text-xs'
                          disabled={testingId === sub.webhookId}
                          onClick={() => void handleTest(sub)}
                          data-testid={`webhook-test-btn-${sub.webhookId}`}
                        >
                          {testingId === sub.webhookId ? (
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
                          title={t('webhooks.rotateSecretBtn')}
                          aria-label={t('webhooks.rotateSecretBtn')}
                          onClick={() => setRotateTarget(sub)}
                          data-testid={`webhook-rotate-btn-${sub.webhookId}`}
                        >
                          <KeyRound className='size-3.5' />
                        </Button>
                        <Button
                          type='button'
                          size='icon'
                          variant='ghost'
                          className='h-7 w-7'
                          title={t('common.edit')}
                          aria-label={t('common.edit')}
                          onClick={() => openEdit(sub)}
                          data-testid={`webhook-edit-btn-${sub.webhookId}`}
                        >
                          <Pencil className='size-3.5' />
                        </Button>
                        <Button
                          type='button'
                          size='icon'
                          variant='ghost'
                          className='h-7 w-7 text-destructive'
                          title={t('common.delete')}
                          aria-label={t('common.delete')}
                          onClick={() => setDeleteTarget(sub)}
                          data-testid={`webhook-delete-btn-${sub.webhookId}`}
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
  )

  const deliveries = deliveriesQ.data?.items ?? []
  const deliveryTotal = deliveriesQ.data?.total ?? 0
  const hasMoreDeliveries = deliveryPage * 20 < deliveryTotal

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6' data-testid='webhooks-page'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='flex items-center gap-2 text-2xl font-bold tracking-tight'>
              <Webhook className='size-6 text-primary' />
              <span>{t('webhooks.title')}</span>
            </h1>
            <p className='text-sm text-muted-foreground'>{t('webhooks.subtitle')}</p>
          </div>
          <div className='flex items-center gap-2'>
            <Button
              type='button'
              size='sm'
              variant='outline'
              onClick={invalidateCurrent}
              data-testid='webhooks-refresh-btn'
            >
              <RefreshCw className='mr-1.5 size-3.5' />
              {t('common.refresh')}
            </Button>
            {canWrite && (
              <Button
                type='button'
                size='sm'
                disabled={activeTab === 'space' && !selectedSpaceId}
                onClick={openCreate}
                data-testid='webhooks-create-btn'
              >
                <Plus className='mr-1.5 size-4' />
                {t('webhooks.createBtn')}
              </Button>
            )}
          </div>
        </div>

        <Tabs
          value={activeTab}
          onValueChange={(v) => {
            const next: WebhooksTab = v === 'space' ? 'space' : 'global'
            setActiveTab(next)
            onTabChange?.(next)
          }}
          className='space-y-4'
        >
          <TabsList>
            <TabsTrigger value='global' data-testid='webhooks-tab-global'>
              {t('webhooks.globalTab')}
            </TabsTrigger>
            <TabsTrigger value='space' data-testid='webhooks-tab-space'>
              {t('webhooks.spaceTab')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value='global'>
            <Card>
              <CardHeader className='pb-3'>
                <CardTitle className='text-base'>{t('webhooks.globalCardTitle')}</CardTitle>
                <CardDescription className='text-xs'>
                  {t('webhooks.globalCardDesc')}
                </CardDescription>
              </CardHeader>
              <CardContent>{renderTable(activeItems, activeLoading)}</CardContent>
            </Card>
          </TabsContent>

          <TabsContent value='space' className='space-y-4'>
            <Card>
              <CardHeader className='pb-3'>
                <CardTitle className='text-base'>{t('webhooks.spaceCardTitle')}</CardTitle>
                <CardDescription className='text-xs'>
                  {t('webhooks.spaceCardDesc')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='max-w-sm space-y-1.5'>
                  <Label className='text-xs'>{t('webhooks.selectSpaceLabel')}</Label>
                  <RemoteEntityCombobox
                    queryKeyPrefix='webhooks-space'
                    fetchPage={fetchAdminSpaceOptions}
                    value={selectedSpaceId}
                    selectedLabel={selectedSpaceLabel}
                    onChange={(val, opt) => {
                      setSelectedSpaceId(val)
                      setSelectedSpaceLabel(opt?.label ?? '')
                    }}
                    placeholder={t('webhooks.selectSpacePlaceholder')}
                    searchPlaceholder={t('combobox.searchSpaces')}
                    testId='webhooks-space-combobox'
                  />
                </div>

                {!selectedSpaceId ? (
                  <p className='rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground'>
                    {t('webhooks.pickSpaceHint')}
                  </p>
                ) : (
                  renderTable(activeItems, activeLoading)
                )}
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>

        {/* Create / Edit Subscription Dialog */}
        <Dialog open={editorOpen} onOpenChange={setEditorOpen}>
          <DialogContent className='sm:max-w-lg' data-testid='webhook-editor-dialog'>
            <DialogHeader>
              <DialogTitle>
                {editing ? t('webhooks.editTitle') : t('webhooks.createTitle')}
              </DialogTitle>
              <DialogDescription className='text-xs'>
                {activeTab === 'space' && selectedSpaceLabel
                  ? t('webhooks.spaceScopeDesc', { space: selectedSpaceLabel })
                  : t('webhooks.globalScopeDesc')}
              </DialogDescription>
            </DialogHeader>
            <div className='space-y-4 py-2'>
              <div className='space-y-1.5'>
                <Label htmlFor='webhook-name'>{t('webhooks.fieldName')}</Label>
                <Input
                  id='webhook-name'
                  value={formName}
                  onChange={(e) => setFormName(e.target.value)}
                  placeholder={t('webhooks.fieldNamePlaceholder')}
                  data-testid='webhook-name-input'
                />
              </div>
              <div className='space-y-1.5'>
                <Label htmlFor='webhook-url'>{t('webhooks.fieldUrl')}</Label>
                <Input
                  id='webhook-url'
                  type='url'
                  value={formUrl}
                  onChange={(e) => setFormUrl(e.target.value)}
                  placeholder='https://hooks.example.com/kanri'
                  className='font-mono text-sm'
                  data-testid='webhook-url-input'
                />
              </div>
              <div className='space-y-2'>
                <Label>{t('webhooks.fieldEvents')}</Label>
                <div className='grid grid-cols-2 gap-2 rounded-lg border p-3'>
                  {WEBHOOK_EVENT_PATTERNS.map((pattern) => {
                    const checked = formEvents.includes(pattern)
                    return (
                      <label
                        key={pattern}
                        className='flex cursor-pointer items-center gap-2 text-xs'
                      >
                        <Checkbox
                          checked={checked}
                          onCheckedChange={() => toggleEventPattern(pattern)}
                          data-testid={`webhook-event-${pattern}`}
                        />
                        <span className='font-mono'>{pattern}</span>
                      </label>
                    )
                  })}
                </div>
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                <Label>{t('webhooks.fieldEnabled')}</Label>
                <Switch
                  checked={formEnabled}
                  onCheckedChange={setFormEnabled}
                  data-testid='webhook-enabled-switch'
                />
              </div>
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setEditorOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='button'
                disabled={
                  saveMut.isPending ||
                  !formName.trim() ||
                  !formUrl.trim() ||
                  formEvents.length === 0
                }
                onClick={() => saveMut.mutate()}
                data-testid='webhook-save-btn'
              >
                {saveMut.isPending && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
                {t('common.save')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* One-time Signing Secret Display Dialog */}
        <Dialog
          open={revealedSecret !== null}
          onOpenChange={(open) => !open && setRevealedSecret(null)}
        >
          <DialogContent className='sm:max-w-md' data-testid='webhook-secret-dialog'>
            <DialogHeader>
              <DialogTitle>{t('webhooks.secretDialogTitle')}</DialogTitle>
              <DialogDescription className='text-xs'>
                {t('webhooks.secretDialogDesc', { name: revealedSecret?.name ?? '' })}
              </DialogDescription>
            </DialogHeader>
            <div className='flex items-center gap-2 rounded-md border bg-muted/40 p-3'>
              <code
                className='flex-1 break-all font-mono text-xs'
                data-testid='webhook-secret-value'
              >
                {revealedSecret?.secret}
              </code>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => void handleCopySecret()}
                data-testid='webhook-secret-copy-btn'
              >
                {copiedSecret ? <Check className='size-3.5' /> : <Copy className='size-3.5' />}
              </Button>
            </div>
            <DialogFooter>
              <Button type='button' onClick={() => setRevealedSecret(null)}>
                {t('webhooks.secretDoneBtn')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Rotate Secret ConfirmDialog */}
        <ConfirmDialog
          open={rotateTarget !== null}
          onOpenChange={(open) => !open && setRotateTarget(null)}
          destructive
          title={t('webhooks.rotateConfirmTitle')}
          desc={t('webhooks.rotateConfirmDesc', { name: rotateTarget?.name ?? '' })}
          confirmText={t('webhooks.rotateSecretBtn')}
          cancelBtnText={t('common.cancel')}
          isLoading={rotateMut.isPending}
          handleConfirm={() => rotateTarget && rotateMut.mutate(rotateTarget)}
        />

        {/* Delete ConfirmDialog */}
        <ConfirmDialog
          open={deleteTarget !== null}
          onOpenChange={(open) => !open && setDeleteTarget(null)}
          destructive
          title={t('webhooks.deleteConfirmTitle')}
          desc={t('webhooks.deleteConfirmDesc', { name: deleteTarget?.name ?? '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deleteMut.isPending}
          handleConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget)}
        />

        {/* Delivery Logs Drawer */}
        <Sheet
          open={deliveriesTarget !== null}
          onOpenChange={(open) => !open && setDeliveriesTarget(null)}
        >
          <SheetContent
            className='flex w-full flex-col overflow-y-auto px-6 pb-6 sm:max-w-2xl'
            data-testid='webhook-deliveries-sheet'
          >
            <SheetHeader className='px-0'>
              <SheetTitle>
                {t('webhooks.deliveriesTitle', { name: deliveriesTarget?.name ?? '' })}
              </SheetTitle>
              <SheetDescription className='font-mono text-xs'>
                {deliveriesTarget?.url}
              </SheetDescription>
            </SheetHeader>

            <div className='mt-4 flex flex-wrap items-center gap-2'>
              <select
                value={deliveryStatusFilter}
                onChange={(e) => {
                  setDeliveryStatusFilter(e.target.value)
                  setDeliveryPage(1)
                }}
                aria-label={t('common.status')}
                className='flex h-9 rounded-md border border-input bg-background px-3 text-xs'
                data-testid='webhook-deliveries-status-filter'
              >
                <option value=''>{t('webhooks.filterAllStatuses')}</option>
                <option value='succeeded'>{t('webhooks.statusSucceeded')}</option>
                <option value='failed'>{t('webhooks.statusFailed')}</option>
                <option value='dead_letter'>{t('webhooks.statusDeadLetter')}</option>
                <option value='pending'>{t('webhooks.statusPending')}</option>
              </select>
              <Input
                value={deliveryEventFilter}
                onChange={(e) => {
                  setDeliveryEventFilter(e.target.value)
                  setDeliveryPage(1)
                }}
                placeholder={t('webhooks.filterEventPlaceholder')}
                className='h-9 max-w-xs font-mono text-xs'
                data-testid='webhook-deliveries-event-filter'
              />
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => void deliveriesQ.refetch()}
              >
                <RefreshCw className='size-3.5' />
              </Button>
            </div>

            <div className='mt-4 flex-1 space-y-2 overflow-y-auto pr-1'>
              {deliveriesQ.isLoading ? (
                <div className='flex justify-center py-8'>
                  <Loader2 className='size-5 animate-spin text-muted-foreground' />
                </div>
              ) : deliveriesQ.isError ? (
                <QueryErrorBanner
                  error={deliveriesQ.error}
                  onRetry={() => void deliveriesQ.refetch()}
                  isRetrying={deliveriesQ.isFetching}
                  testId='webhook-deliveries-error'
                />
              ) : deliveries.length === 0 ? (
                <p className='py-8 text-center text-xs text-muted-foreground'>
                  {t('webhooks.deliveriesEmpty')}
                </p>
              ) : (
                deliveries.map((del) => {
                  const isExpanded = expandedDeliveryId === del.deliveryId
                  const canRedeliver =
                    canWrite && (del.status === 'failed' || del.status === 'dead_letter')
                  return (
                    <div
                      key={del.deliveryId}
                      className='rounded-lg border p-3 text-xs'
                      data-testid={`webhook-delivery-${del.deliveryId}`}
                    >
                      <div className='flex flex-wrap items-center justify-between gap-2'>
                        <div className='flex flex-wrap items-center gap-2'>
                          <button
                            type='button'
                            className='flex items-center gap-1 font-mono font-medium hover:text-primary'
                            onClick={() =>
                              setExpandedDeliveryId(isExpanded ? null : del.deliveryId)
                            }
                            data-testid={`webhook-delivery-toggle-${del.deliveryId}`}
                          >
                            {isExpanded ? (
                              <ChevronDown className='size-3.5' />
                            ) : (
                              <ChevronRight className='size-3.5' />
                            )}
                            <span>{del.eventType}</span>
                          </button>
                          <Badge variant={deliveryStatusVariant(del.status)}>{del.status}</Badge>
                          {del.statusCode ? (
                            <Badge variant='outline' className='font-mono text-[10px]'>
                              HTTP {del.statusCode}
                            </Badge>
                          ) : null}
                          {del.durationMs !== undefined && del.durationMs > 0 && (
                            <span className='font-mono text-[11px] text-muted-foreground'>
                              {del.durationMs} ms
                            </span>
                          )}
                        </div>
                        <div className='flex items-center gap-2'>
                          <span className='text-[11px] text-muted-foreground'>
                            {new Date(del.createdAt).toLocaleString()}
                          </span>
                          {canRedeliver && (
                            <Button
                              type='button'
                              size='sm'
                              variant='outline'
                              className='h-7 gap-1 text-xs'
                              disabled={redeliveringId === del.deliveryId}
                              onClick={() => void handleRedeliver(del)}
                              data-testid={`webhook-redeliver-btn-${del.deliveryId}`}
                            >
                              {redeliveringId === del.deliveryId ? (
                                <Loader2 className='size-3 animate-spin' />
                              ) : (
                                <RotateCw className='size-3' />
                              )}
                              <span>{t('webhooks.redeliverBtn')}</span>
                            </Button>
                          )}
                        </div>
                      </div>
                      {del.errorMessage && (
                        <p className='mt-1.5 text-[11px] text-destructive'>{del.errorMessage}</p>
                      )}
                      {isExpanded && (
                        <div className='mt-2 space-y-2 border-t pt-2'>
                          {del.payloadJson && (
                            <div>
                              <p className='mb-1 text-[11px] font-medium text-muted-foreground'>
                                {t('webhooks.payloadJsonLabel')}
                              </p>
                              <pre
                                className='max-h-56 overflow-auto rounded bg-muted/50 p-2 font-mono text-[11px]'
                                data-testid={`webhook-delivery-payload-${del.deliveryId}`}
                              >
                                {formatJsonPretty(del.payloadJson)}
                              </pre>
                            </div>
                          )}
                          {del.responseSnip && (
                            <div>
                              <p className='mb-1 text-[11px] font-medium text-muted-foreground'>
                                {t('webhooks.responseSnippetLabel')}
                              </p>
                              <pre className='max-h-28 overflow-auto rounded bg-muted/50 p-2 font-mono text-[11px]'>
                                {del.responseSnip}
                              </pre>
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  )
                })
              )}
            </div>

            <div className='mt-3 flex items-center justify-between border-t pt-3 text-xs'>
              <span className='text-muted-foreground'>
                {t('common.paginationSummary', { page: deliveryPage, total: deliveryTotal })}
              </span>
              <div className='flex gap-1.5'>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  disabled={deliveryPage <= 1}
                  onClick={() => setDeliveryPage((p) => Math.max(1, p - 1))}
                >
                  {t('common.prevPage')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  disabled={!hasMoreDeliveries}
                  onClick={() => setDeliveryPage((p) => p + 1)}
                >
                  {t('common.nextPage')}
                </Button>
              </div>
            </div>
          </SheetContent>
        </Sheet>
      </Main>
    </>
  )
}
