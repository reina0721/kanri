import { useMemo, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  AlertTriangle,
  BarChart3,
  CheckCircle2,
  Copy,
  Cpu,
  Database,
  HardDrive,
  Loader2,
  Lock,
  Pencil,
  Plus,
  Radio,
  Save,
  Trash2,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import type {
  DriverMeta,
  RedactedStoreSpec,
  StorageKind,
  StorageProbeResult,
  StoreSpec,
  StoreTelemetry,
} from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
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
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { DriverFieldsForm } from './driver-fields-form'
import { StoreTelemetryDrawer } from './store-telemetry-drawer'
import {
  STORAGE_KINDS,
  buildDefaultConfigForDriver,
  driverBadgeLabel,
  isValidStoreId,
  prepareConfigPayload,
  summarizeStoreConfig,
} from './store-utils'

interface StoresPanelProps {
  stores: RedactedStoreSpec[]
  drivers: DriverMeta[]
}

function KindIcon({ kind, className }: { kind: StorageKind; className?: string }) {
  switch (kind) {
    case 'datastore':
      return <Database className={className} />
    case 'cache':
      return <Cpu className={className} />
    case 'blob':
      return <HardDrive className={className} />
    case 'pubsub':
      return <Radio className={className} />
  }
}

function healthDotClass(state: string): string {
  switch (state) {
    case 'ready':
      return 'bg-emerald-500'
    case 'degraded':
      return 'bg-amber-500'
    case 'error':
      return 'bg-destructive'
    default:
      return 'bg-slate-400'
  }
}

function healthBadgeClass(state: string): string {
  switch (state) {
    case 'ready':
      return 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
    case 'degraded':
      return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
    case 'error':
      return 'border-destructive/30 bg-destructive/10 text-destructive'
    default:
      return 'border-border bg-muted text-muted-foreground'
  }
}

function formatBytesCompact(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

function lifecycleBadgeClass(state?: string): string {
  switch (state) {
    case 'active':
      return 'border-blue-500/30 bg-blue-500/10 text-blue-700 dark:text-blue-300'
    case 'replica':
      return 'border-indigo-500/30 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300'
    case 'syncing':
    case 'migrating':
      return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
    case 'draining':
      return 'border-orange-500/30 bg-orange-500/10 text-orange-700 dark:text-orange-300'
    default:
      return 'border-dashed border-border text-muted-foreground'
  }
}

interface StoreEditorDialogProps {
  open: boolean
  editingStore: RedactedStoreSpec | null
  cloningStore?: RedactedStoreSpec | null
  drivers: DriverMeta[]
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}

function StoreEditorDialog({
  open,
  editingStore,
  cloningStore,
  drivers,
  onOpenChange,
  onSaved,
}: StoreEditorDialogProps) {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const isEdit = Boolean(editingStore)
  const templateStore = editingStore ?? cloningStore ?? null

  const initialKind: StorageKind = templateStore?.kind ?? 'datastore'
  const initialDriversForKind = drivers.filter((d) => d.kind === initialKind)
  const initialDriverName = templateStore?.driver ?? initialDriversForKind[0]?.driver ?? ''
  const initialDriverMeta = drivers.find(
    (d) => d.kind === initialKind && d.driver === initialDriverName,
  )

  const [storeId, setStoreId] = useState(() =>
    editingStore ? editingStore.id : cloningStore ? `${cloningStore.id}-clone` : '',
  )
  const [kind, setKind] = useState<StorageKind>(initialKind)
  const [driverName, setDriverName] = useState(initialDriverName)
  const [label, setLabel] = useState(() =>
    editingStore ? (editingStore.label ?? '') : cloningStore?.label ? `${cloningStore.label} (Clone)` : '',
  )
  const [budgetGb, setBudgetGb] = useState(() =>
    templateStore?.budgetBytes && templateStore.budgetBytes > 0
      ? String(Math.round(templateStore.budgetBytes / (1024 * 1024 * 1024)))
      : '',
  )
  const [warnThresholdPct, setWarnThresholdPct] = useState(() =>
    templateStore?.warnThresholdPct && templateStore.warnThresholdPct > 0
      ? String(templateStore.warnThresholdPct)
      : '',
  )
  const [critThresholdPct, setCritThresholdPct] = useState(() =>
    templateStore?.critThresholdPct && templateStore.critThresholdPct > 0
      ? String(templateStore.critThresholdPct)
      : '',
  )
  const [configValues, setConfigValues] = useState<Record<string, unknown>>(() => ({
    ...buildDefaultConfigForDriver(initialDriverMeta),
    ...(templateStore?.config ?? {}),
  }))
  const [probeResult, setProbeResult] = useState<StorageProbeResult | null>(null)
  const [probing, setProbing] = useState(false)
  const [saving, setSaving] = useState(false)

  const driversForKind = useMemo(
    () => drivers.filter((d) => d.kind === kind),
    [drivers, kind],
  )

  const activeDriver = useMemo(
    () => driversForKind.find((d) => d.driver === driverName) ?? driversForKind[0],
    [driversForKind, driverName],
  )
  const missingConnection = (activeDriver?.driver === 'postgres' && !configValues.dsn) ||
    (activeDriver?.driver === 'mongodb' && !configValues.uri)

  const handleKindChange = (nextKind: StorageKind) => {
    setKind(nextKind)
    const compatible = drivers.filter((d) => d.kind === nextKind)
    const nextDriver = compatible[0]
    setDriverName(nextDriver?.driver ?? '')
    setConfigValues(buildDefaultConfigForDriver(nextDriver))
    setProbeResult(null)
  }

  const handleDriverChange = (nextDriverName: string) => {
    setDriverName(nextDriverName)
    const nextDriver = drivers.find((d) => d.kind === kind && d.driver === nextDriverName)
    setConfigValues(buildDefaultConfigForDriver(nextDriver))
    setProbeResult(null)
  }

  const buildSpec = (): StoreSpec => {
    const parsedGb = Number(budgetGb)
    const parsedWarn = Number(warnThresholdPct)
    const parsedCrit = Number(critThresholdPct)
    return {
      kind,
      driver: activeDriver?.driver ?? driverName,
      label: label.trim() || undefined,
      config: prepareConfigPayload(activeDriver, configValues, editingStore?.hasSecrets),
      budgetBytes:
        Number.isFinite(parsedGb) && parsedGb > 0
          ? Math.round(parsedGb * 1024 * 1024 * 1024)
          : undefined,
      warnThresholdPct:
        Number.isFinite(parsedWarn) && parsedWarn > 0 && parsedWarn <= 100
          ? Math.round(parsedWarn)
          : undefined,
      critThresholdPct:
        Number.isFinite(parsedCrit) && parsedCrit > 0 && parsedCrit <= 100
          ? Math.round(parsedCrit)
          : undefined,
    }
  }

  const requireToken = (): string | null => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return null
    }
    return tok
  }

  const handleProbe = async () => {
    const tok = requireToken()
    if (!tok) return
    setProbing(true)
    setProbeResult(null)
    try {
      const res = await adminAPI.probeAdminStorageStore(tok, {
        storeId: isEdit ? editingStore?.id : undefined,
        spec: buildSpec(),
      })
      setProbeResult(res)
      if (res.ok) toast.success(res.message)
      else toast.error(res.message)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setProbing(false)
    }
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    const tok = requireToken()
    if (!tok) return

    const idToUse = isEdit ? (editingStore?.id ?? '') : storeId.trim()
    if (!isValidStoreId(idToUse)) {
      toast.error(t('storage.stores.invalidStoreId'))
      return
    }

    setSaving(true)
    try {
      const spec = buildSpec()
      if (isEdit) {
        await adminAPI.upsertAdminStorageStore(tok, idToUse, { spec })
      } else {
        await adminAPI.createAdminStorageStore(tok, { id: idToUse, spec })
      }
      toast.success(
        isEdit ? t('storage.stores.updatedToast', { id: idToUse }) : t('storage.stores.createdToast', { id: idToUse }),
      )
      onSaved()
      onOpenChange(false)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='max-h-[88vh] overflow-y-auto sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>
            {isEdit
              ? t('storage.stores.editTitle', { id: editingStore?.id ?? '' })
              : t('storage.stores.addTitle')}
          </DialogTitle>
          <DialogDescription>
            {isEdit ? t('storage.stores.editDesc') : t('storage.stores.addDesc')}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={(e) => void handleSubmit(e)} className='space-y-4'>
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1.5'>
              <Label htmlFor='store-id-input' className='text-xs'>
                {t('storage.stores.idLabel')}
              </Label>
              <Input
                id='store-id-input'
                value={storeId}
                onChange={(e) => setStoreId(e.target.value.toLowerCase())}
                placeholder='pg-business-primary'
                disabled={isEdit}
                required
                className='font-mono text-xs'
                data-testid='store-id-input'
              />
              {!isEdit && (
                <p className='text-[11px] text-muted-foreground'>
                  {t('storage.stores.idHint')}
                </p>
              )}
            </div>

            <div className='space-y-1.5'>
              <Label htmlFor='store-label-input' className='text-xs'>
                {t('storage.stores.labelField')}
              </Label>
              <Input
                id='store-label-input'
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                placeholder={t('storage.stores.labelPlaceholder')}
                className='text-xs'
                data-testid='store-label-input'
              />
            </div>

            <div className='space-y-1.5'>
              <Label htmlFor='store-kind-select' className='text-xs'>
                {t('storage.stores.kindField')}
              </Label>
              <select
                id='store-kind-select'
                value={kind}
                onChange={(e) => handleKindChange(e.target.value as StorageKind)}
                disabled={isEdit}
                className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs disabled:opacity-60'
                data-testid='store-kind-select'
              >
                {STORAGE_KINDS.map((k) => (
                  <option key={k} value={k}>
                    {t(`storage.kinds.${k}`)}
                  </option>
                ))}
              </select>
            </div>

            <div className='space-y-1.5'>
              <Label htmlFor='store-driver-select' className='text-xs'>
                {t('storage.stores.driverField')}
              </Label>
              <select
                id='store-driver-select'
                value={activeDriver?.driver ?? driverName}
                onChange={(e) => handleDriverChange(e.target.value)}
                className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                data-testid='store-driver-select'
              >
                {driversForKind.map((d) => (
                  <option key={d.driver} value={d.driver}>
                    {d.displayName} ({d.driver})
                  </option>
                ))}
              </select>
            </div>

            <div className='grid gap-3 sm:col-span-2 sm:grid-cols-3'>
              <div className='space-y-1.5'>
                <Label htmlFor='store-budget-gb' className='text-xs'>
                  {t('storage.stores.budgetGbLabel')}
                </Label>
                <Input
                  id='store-budget-gb'
                  type='number'
                  min={0}
                  value={budgetGb}
                  onChange={(e) => setBudgetGb(e.target.value)}
                  placeholder={t('storage.stores.budgetGbPlaceholder')}
                  className='font-mono text-xs'
                  data-testid='store-budget-gb-input'
                />
              </div>
              <div className='space-y-1.5'>
                <Label htmlFor='store-warn-pct' className='text-xs'>
                  {t('storage.stores.warnThresholdPctLabel')}
                </Label>
                <Input
                  id='store-warn-pct'
                  type='number'
                  min={1}
                  max={100}
                  value={warnThresholdPct}
                  onChange={(e) => setWarnThresholdPct(e.target.value)}
                  placeholder='80'
                  className='font-mono text-xs'
                  data-testid='store-warn-pct-input'
                />
              </div>
              <div className='space-y-1.5'>
                <Label htmlFor='store-crit-pct' className='text-xs'>
                  {t('storage.stores.critThresholdPctLabel')}
                </Label>
                <Input
                  id='store-crit-pct'
                  type='number'
                  min={1}
                  max={100}
                  value={critThresholdPct}
                  onChange={(e) => setCritThresholdPct(e.target.value)}
                  placeholder='95'
                  className='font-mono text-xs'
                  data-testid='store-crit-pct-input'
                />
              </div>
            </div>
          </div>

          {activeDriver?.description && (
            <p className='rounded-md border bg-muted/40 px-3 py-2 text-xs text-muted-foreground'>
              {activeDriver.description}
            </p>
          )}

          <div className='space-y-2 rounded-lg border p-3.5'>
            <div className='text-xs font-semibold'>{t('storage.stores.driverConfigHeading')}</div>
            <DriverFieldsForm
              driver={activeDriver}
              values={configValues}
              onChange={(next) => {
                setConfigValues(next)
                setProbeResult(null)
              }}
              hasSecrets={
                isEdit && editingStore?.driver === activeDriver?.driver
                  ? editingStore.hasSecrets
                  : undefined
              }
              idPrefix='store-cfg'
            />
          </div>

          <div className='space-y-2'>
            <Button
              type='button'
              size='sm'
              variant='outline'
              onClick={() => void handleProbe()}
              disabled={probing || missingConnection}
              data-testid='store-probe-btn'
            >
              {probing ? (
                <Loader2 className='mr-1.5 size-3.5 animate-spin' />
              ) : (
                <Activity className='mr-1.5 size-3.5' />
              )}
              {t('storage.stores.testConnection')}
            </Button>

            {probeResult && (
              <div
                className={cn(
                  'flex items-start gap-2 rounded-lg border px-3 py-2 text-xs',
                  probeResult.ok
                    ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200'
                    : 'border-destructive/30 bg-destructive/10 text-destructive',
                )}
                data-testid='store-probe-result'
              >
                {probeResult.ok ? (
                  <CheckCircle2 className='mt-0.5 size-4 shrink-0' />
                ) : (
                  <XCircle className='mt-0.5 size-4 shrink-0' />
                )}
                <div className='space-y-0.5'>
                  <p className='font-medium'>{probeResult.message}</p>
                  <p className='font-mono text-[11px] opacity-85'>
                    {probeResult.code} · {probeResult.latencyMs}ms
                    {probeResult.engineVersion ? ` · ${probeResult.engineVersion}` : ''}
                  </p>
                </div>
              </div>
            )}

            {kind === 'datastore' &&
              driverName !== 'sqlite' &&
              probeResult?.ok &&
              probeResult.latencyMs > 30 && (
              <div
                className='flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200'
                data-testid='high-rtt-warning'
              >
                <AlertTriangle className='mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400' />
                <div className='space-y-0.5'>
                  <p className='font-medium'>
                    {t('storage.highRttWarningTitle', { latencyMs: probeResult.latencyMs })}
                  </p>
                  <p className='text-[11px] opacity-90'>{t('storage.highRttWarningDesc')}</p>
                </div>
              </div>
            )}
          </div>

          <DialogFooter>
            <Button type='button' variant='outline' onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button type='submit' disabled={saving || missingConnection} data-testid='store-save-btn'>
              {saving ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <Save className='mr-1.5 size-4' />
              )}
              {isEdit ? t('storage.stores.saveEditBtn') : t('storage.stores.createBtn')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function StoresPanel({ stores, drivers }: StoresPanelProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const canWrite = useAuthStore((s) => s.hasPermission('admin.storage.write'))

  const [kindFilter, setKindFilter] = useState<'all' | StorageKind>('all')
  const [editorOpen, setEditorOpen] = useState(false)
  const [editingStore, setEditingStore] = useState<RedactedStoreSpec | null>(null)
  const [cloningStore, setCloningStore] = useState<RedactedStoreSpec | null>(null)
  const [telemetryStore, setTelemetryStore] = useState<RedactedStoreSpec | null>(null)
  const [deletingStore, setDeletingStore] = useState<RedactedStoreSpec | null>(null)

  const counts = useMemo(() => {
    const map: Record<'all' | StorageKind, number> = {
      all: stores.length,
      datastore: 0,
      cache: 0,
      blob: 0,
      pubsub: 0,
    }
    for (const s of stores) {
      map[s.kind] = (map[s.kind] ?? 0) + 1
    }
    return map
  }, [stores])

  const filtered = useMemo(
    () => (kindFilter === 'all' ? stores : stores.filter((s) => s.kind === kindFilter)),
    [stores, kindFilter],
  )

  const refreshAll = () => {
    void qc.invalidateQueries({ queryKey: ['admin-storage-topology'] })
    void qc.invalidateQueries({ queryKey: ['setup-runtime-status'] })
  }

  const deleteMut = useMutation({
    mutationFn: (storeId: string) => {
      const tok = bearerToken.trim()
      if (!tok) {
        return Promise.reject(new Error(t('elevated.unlockRequired')))
      }
      return adminAPI.deleteAdminStorageStore(tok, storeId)
    },
    onSuccess: (_data, storeId) => {
      toast.success(t('storage.stores.deletedToast', { id: storeId }))
      setDeletingStore(null)
      refreshAll()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const openAdd = () => {
    setEditingStore(null)
    setCloningStore(null)
    setEditorOpen(true)
  }

  const openEdit = (store: RedactedStoreSpec) => {
    setCloningStore(null)
    setEditingStore(store)
    setEditorOpen(true)
  }

  const openClone = (store: RedactedStoreSpec) => {
    setEditingStore(null)
    setCloningStore(store)
    setEditorOpen(true)
  }

  const highRttDatastores = useMemo(
    () =>
      stores.filter(
        (s) =>
          s.kind === 'datastore' &&
          s.driver !== 'sqlite' &&
          s.health.state === 'ready' &&
          s.health.latencyMs !== undefined &&
          s.health.latencyMs > 30,
      ),
    [stores],
  )

  return (
    <div className='space-y-4'>
      {highRttDatastores.length > 0 && (
        <div
          className='flex items-start gap-2.5 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-900 dark:text-amber-200'
          data-testid='stores-high-rtt-banner'
        >
          <AlertTriangle className='mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400' />
          <div className='space-y-0.5'>
            <p className='font-medium'>
              {t('storage.highRttWarningTitle', {
                latencyMs: Math.max(...highRttDatastores.map((s) => s.health.latencyMs ?? 0)),
              })}
            </p>
            <p className='opacity-90'>{t('storage.highRttWarningDesc')}</p>
          </div>
        </div>
      )}
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div className='flex flex-wrap items-center gap-1.5' role='group' aria-label={t('storage.stores.filterLabel')}>
          {(['all', ...STORAGE_KINDS] as const).map((k) => {
            const active = kindFilter === k
            return (
              <Button
                key={k}
                type='button'
                size='sm'
                variant={active ? 'default' : 'outline'}
                onClick={() => setKindFilter(k)}
                className='h-8 gap-1.5 text-xs'
                data-testid={`store-filter-${k}`}
              >
                {k !== 'all' && <KindIcon kind={k} className='size-3.5' />}
                <span>
                  {t(`storage.kinds.${k}`)}
                </span>
                <Badge
                  variant={active ? 'secondary' : 'outline'}
                  className='ml-0.5 h-4 px-1 text-[10px]'
                >
                  {counts[k]}
                </Badge>
              </Button>
            )
          })}
        </div>

        {canWrite && (
          <Button
            type='button'
            size='sm'
            onClick={openAdd}
            data-testid='add-store-btn'
          >
            <Plus className='mr-1.5 size-4' />
            {t('storage.stores.addBtn')}
          </Button>
        )}
      </div>

      {filtered.length === 0 ? (
        <Card>
          <CardContent className='py-10 text-center text-sm text-muted-foreground'>
            {t('common.empty')}
          </CardContent>
        </Card>
      ) : (
        <div className='grid gap-4 md:grid-cols-2'>
          {filtered.map((store) => {
            const roles = store.usedByRoles ?? []
            const owners = store.usedByOwners ?? []
            const inUse = roles.length > 0 || owners.length > 0
            const configEntries = summarizeStoreConfig(store, t('storage.connection.filled'))
            const deleteDisabled = store.locked || inUse
            const deleteReason = store.locked
              ? store.lockReason || t('storage.stores.lockedTooltip')
              : inUse
                ? t('storage.stores.inUseTooltip')
                : undefined

            return (
              <Card
                key={store.id}
                className={cn(
                  'flex flex-col justify-between transition-colors',
                  store.locked && 'border-amber-500/30',
                )}
                data-testid={`store-card-${store.id}`}
              >
                <CardHeader className='space-y-2 pb-3'>
                  <div className='flex items-start justify-between gap-2'>
                    <div className='min-w-0 space-y-1'>
                      <div className='flex flex-wrap items-center gap-2'>
                        <KindIcon kind={store.kind} className='size-4 shrink-0 text-primary' />
                        <CardTitle className='truncate font-mono text-sm'>{store.id}</CardTitle>
                        <Badge variant='secondary' className='text-[11px]'>
                          {driverBadgeLabel(store.driver, drivers)}
                        </Badge>
                        {store.health.engineVersion && (
                          <Badge variant='outline' className='font-mono text-[10px]'>
                            {store.health.engineVersion}
                          </Badge>
                        )}
                      </div>
                      {store.label && (
                        <p className='text-xs text-muted-foreground'>{store.label}</p>
                      )}
                    </div>

                    <div className='flex shrink-0 items-center gap-1.5'>
                      {store.locked && (
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Badge
                              variant='outline'
                              className='gap-1 border-amber-500/40 bg-amber-500/10 text-[11px] text-amber-700 dark:text-amber-300'
                              data-testid={`store-locked-${store.id}`}
                            >
                              <Lock className='size-3' />
                              {t('storage.lockedBadge')}
                            </Badge>
                          </TooltipTrigger>
                          <TooltipContent>
                            {store.lockReason || t('storage.stores.lockedTooltip')}
                          </TooltipContent>
                        </Tooltip>
                      )}

                      {store.lifecycle && (
                        <Badge
                          variant='outline'
                          className={cn('text-[11px]', lifecycleBadgeClass(store.lifecycle))}
                          data-testid={`store-lifecycle-${store.id}`}
                        >
                          {t(`storage.lifecycle.${store.lifecycle}`, { defaultValue: store.lifecycle })}
                        </Badge>
                      )}

                      <Badge
                        variant='outline'
                        className={cn('gap-1.5 text-[11px]', healthBadgeClass(store.health.state))}
                        data-testid={`store-health-${store.id}`}
                      >
                        <span
                          className={cn('size-1.5 rounded-full', healthDotClass(store.health.state))}
                        />
                        <span>{t(`storage.health.${store.health.state}`, { defaultValue: store.health.state })}</span>
                        {store.health.latencyMs !== undefined && store.health.latencyMs > 0 && (
                          <span className='font-mono text-[10px] opacity-80'>
                            {store.health.latencyMs}ms
                          </span>
                        )}
                      </Badge>
                    </div>
                  </div>
                </CardHeader>

                <CardContent className='space-y-3 pt-0'>
                  {/* Redacted Config Summary */}
                  {configEntries.length > 0 && (
                    <div className='rounded-md border bg-muted/35 px-3 py-2 text-xs'>
                      <dl className='grid gap-1 sm:grid-cols-2'>
                        {configEntries.map((item) => (
                          <div key={item.key} className='flex items-baseline gap-1.5 truncate'>
                            <dt className='shrink-0 font-mono text-[11px] text-muted-foreground'>
                              {item.key}:
                            </dt>
                            <dd
                              className={cn(
                                'truncate font-mono text-[11px]',
                                item.masked && 'text-muted-foreground',
                              )}
                              title={item.masked ? undefined : item.value}
                            >
                              {item.value}
                            </dd>
                          </div>
                        ))}
                      </dl>
                    </div>
                  )}

                  {store.health.message && (
                    <p className='text-[11px] text-muted-foreground'>
                      {store.health.message}
                    </p>
                  )}

                  {/* Capacity Watermark Progress Bar */}
                  {(() => {
                    const telemetry = qc.getQueryData<StoreTelemetry>([
                      'admin-storage-telemetry',
                      store.id,
                    ])
                    const budget = store.budgetBytes ?? telemetry?.budgetBytes ?? 0
                    if (budget <= 0 && !telemetry) return null
                    const used = telemetry?.usedBytes ?? 0
                    const warnPct = store.warnThresholdPct ?? telemetry?.warnThresholdPct ?? 80
                    const critPct = store.critThresholdPct ?? telemetry?.critThresholdPct ?? 95
                    const pct =
                      telemetry?.utilizationPct !== undefined
                        ? Math.min(100, Math.max(0, telemetry.utilizationPct))
                        : budget > 0
                          ? Math.min(100, Math.max(0, Math.round((used * 100) / budget)))
                          : 0
                    const barColor =
                      pct >= critPct
                        ? 'bg-destructive'
                        : pct >= warnPct
                          ? 'bg-amber-500'
                          : 'bg-emerald-500'
                    return (
                      <div
                        className='space-y-1 rounded-md border bg-muted/20 px-2.5 py-2 text-[11px]'
                        data-testid={`store-capacity-bar-${store.id}`}
                      >
                        <div className='flex items-center justify-between gap-2'>
                          <span className='text-muted-foreground'>
                            {telemetry
                              ? t('storage.stores.capacityUsedLabel', {
                                  used: formatBytesCompact(used),
                                  budget: budget > 0 ? formatBytesCompact(budget) : '∞',
                                })
                              : t('storage.stores.capacityBudgetLabel', {
                                  budget: formatBytesCompact(budget),
                                })}
                          </span>
                          <span className='font-mono text-[10px] text-muted-foreground'>
                            {telemetry ? `${Math.round(pct)}% · ` : ''}W:{warnPct}% / C:{critPct}%
                          </span>
                        </div>
                        <div className='relative h-1.5 w-full overflow-hidden rounded-full bg-muted'>
                          <div
                            className={cn('h-full transition-all', barColor)}
                            style={{ width: `${pct}%` }}
                          />
                        </div>
                      </div>
                    )
                  })()}

                  {/* Usage Badges */}
                  <div className='flex flex-wrap items-center gap-1.5'>
                    {roles.map((r) => (
                      <Badge key={`role-${r}`} variant='outline' className='text-[10px]'>
                        {t('storage.stores.usedByRole', { role: r })}
                      </Badge>
                    ))}
                    {owners.map((o) => (
                      <Badge
                        key={`owner-${o}`}
                        variant='secondary'
                        className='font-mono text-[10px]'
                      >
                        {o}
                      </Badge>
                    ))}
                    {!inUse && (
                      <Badge variant='outline' className='border-dashed text-[10px] text-muted-foreground'>
                        {t('storage.stores.unusedBadge')}
                      </Badge>
                    )}
                  </div>

                  {/* Actions */}
                  <div className='flex items-center justify-between border-t pt-3'>
                    <Badge variant='outline' className='text-[10px] uppercase tracking-wider'>
                      {t(`storage.kinds.${store.kind}`)}
                    </Badge>

                    <div className='flex flex-wrap items-center gap-1.5'>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        className='h-7 gap-1 text-xs'
                        onClick={() => setTelemetryStore(store)}
                        data-testid={`store-telemetry-${store.id}`}
                      >
                        <BarChart3 className='size-3.5' />
                        <span>{t('storage.telemetry.openBtn')}</span>
                      </Button>

                      {canWrite && (
                        <>
                          <Button
                            type='button'
                            size='sm'
                            variant='ghost'
                            className='h-7 gap-1 text-xs'
                            onClick={() => openClone(store)}
                            data-testid={`store-clone-${store.id}`}
                          >
                            <Copy className='size-3.5' />
                            <span>{t('storage.stores.cloneBtn')}</span>
                          </Button>

                          <Tooltip>
                            <TooltipTrigger asChild>
                              <span>
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='outline'
                                  className='h-7 gap-1 text-xs'
                                  disabled={store.locked}
                                  onClick={() => openEdit(store)}
                                  data-testid={`store-edit-${store.id}`}
                                >
                                  <Pencil className='size-3.5' />
                                  <span>{t('common.edit')}</span>
                                </Button>
                              </span>
                            </TooltipTrigger>
                            {store.locked && (
                              <TooltipContent>
                                {store.lockReason || t('storage.stores.lockedTooltip')}
                              </TooltipContent>
                            )}
                          </Tooltip>

                          <Tooltip>
                            <TooltipTrigger asChild>
                              <span>
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='ghost'
                                  className='h-7 gap-1 text-xs text-destructive hover:text-destructive'
                                  disabled={deleteDisabled}
                                  onClick={() => setDeletingStore(store)}
                                  data-testid={`store-delete-${store.id}`}
                                >
                                  <Trash2 className='size-3.5' />
                                  <span>{t('common.delete')}</span>
                                </Button>
                              </span>
                            </TooltipTrigger>
                            {deleteReason && <TooltipContent>{deleteReason}</TooltipContent>}
                          </Tooltip>
                        </>
                      )}
                    </div>
                  </div>
                </CardContent>
              </Card>
            )
          })}
        </div>
      )}

      {editorOpen && (
        <StoreEditorDialog
          key={
            editingStore
              ? `edit-${editingStore.id}`
              : cloningStore
                ? `clone-${cloningStore.id}`
                : 'create-new'
          }
          open={editorOpen}
          editingStore={editingStore}
          cloningStore={cloningStore}
          drivers={drivers}
          onOpenChange={setEditorOpen}
          onSaved={refreshAll}
        />
      )}

      <StoreTelemetryDrawer
        store={telemetryStore}
        open={Boolean(telemetryStore)}
        onOpenChange={(v) => {
          if (!v) setTelemetryStore(null)
        }}
      />

      <Dialog
        open={Boolean(deletingStore)}
        onOpenChange={(v) => {
          if (!v) setDeletingStore(null)
        }}
      >
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('storage.stores.deleteConfirmTitle')}</DialogTitle>
            <DialogDescription>
              {t('storage.stores.deleteConfirmDesc', { id: deletingStore?.id ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type='button' variant='outline' onClick={() => setDeletingStore(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              type='button'
              variant='destructive'
              disabled={deleteMut.isPending || !deletingStore}
              onClick={() => {
                if (!deletingStore) return
                deleteMut.mutate(deletingStore.id)
              }}
              data-testid='confirm-delete-store-btn'
            >
              {deleteMut.isPending && <Loader2 className='mr-1.5 size-4 animate-spin' />}
              {t('common.delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
