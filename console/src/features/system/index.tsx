import { useCallback, useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearch } from '@tanstack/react-router'
import {
  AlertCircle,
  AlertOctagon,
  ArrowRight,
  ChevronLeft,
  ChevronRight,
  Database,
  HardDrive,
  Layers,
  Pencil,
  Plus,
  RefreshCw,
  Server,
  Settings2,
  ShieldAlert,
  ShieldCheck,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminRoleOptions, fetchAdminUserUidOptions } from '@/lib/entity-pickers'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { RemoteMultiSelect } from '@/components/remote-entity-combobox'
import { ClusterHealthPanel } from './cluster-health-panel'
import { DiagnosticsPanel, type DiagnosticsSection } from './diagnostics-panel'
import { InfraReconfigDialog } from './infra-reconfig-dialog'
import { InvitationsPanel } from './invitations-panel'
import { MaintenancePanel } from './maintenance-panel'
import { RuntimeConfigPanel } from './runtime-config-panel'
import { SecretsPanel } from './secrets-panel'
import { SystemUpdatePanel } from './system-update-panel'

function parseNumericUids(values: string[]): number[] {
  return values
    .map((v) => Number(v))
    .filter((n) => Number.isInteger(n) && n > 0)
}

export type SystemTabId =
  | 'runtime'
  | 'diagnostics'
  | 'flags'
  | 'invitations'
  | 'secrets'
  | 'cluster'
  | 'maintenance'
  | 'update'

interface SystemOpsPageProps {
  onTabChange?: (tab: SystemTabId) => void
  onNamespaceChange?: (namespace: string) => void
}

export function SystemOpsPage({ onTabChange, onNamespaceChange }: SystemOpsPageProps = {}) {
  const { namespace, tab } = useSearch({ from: '/_authenticated/system/' }) as {
    namespace?: string
    tab?: SystemTabId
  }
  const { t } = useTranslation()
  const qc = useQueryClient()
  const hasPermission = useAuthStore((s) => s.hasPermission)
  const canReadRuntime = hasPermission('admin.runtimeconfig.read', 'admin.runtimeconfig.write')
  const canReadDiagnostics = hasPermission(
    'admin.search.read',
    'admin.search.write',
    'admin.preview.read',
    'admin.preview.write',
    'admin.notifications.read',
    'admin.notifications.write',
    'admin.runtimeconfig.read',
    'admin.cluster.read',
  )
  const canReadFlags = hasPermission('admin.featureflags.read', 'admin.featureflags.write')
  const canWriteFlags = hasPermission('admin.featureflags.write')
  const canReadInvitations = hasPermission('admin.invitations.read', 'admin.invitations.write')
  const canReadSecrets = hasPermission('admin.secrets.read', 'admin.secrets.write')
  const canReadCluster = hasPermission('admin.cluster.read')
  const canReadMaintenance = hasPermission('admin.maintenance.read', 'admin.maintenance.write')
  const canReadUpdate = hasPermission('admin.system_update.read', 'admin.system_update.write')
  const canReconfigInfra = hasPermission('admin.storage.write', 'admin.runtimeconfig.write')
  const canViewStorageTopology = hasPermission('admin.storage.read', 'admin.storage.write')

  const allowedTabs: SystemTabId[] = [
    ...(canReadRuntime ? (['runtime'] as const) : []),
    ...(canReadDiagnostics ? (['diagnostics'] as const) : []),
    ...(canReadFlags ? (['flags'] as const) : []),
    ...(canReadInvitations ? (['invitations'] as const) : []),
    ...(canReadSecrets ? (['secrets'] as const) : []),
    ...(canReadCluster ? (['cluster'] as const) : []),
    ...(canReadMaintenance ? (['maintenance'] as const) : []),
    ...(canReadUpdate ? (['update'] as const) : []),
  ]

  // Feature flags search & pagination
  const [flagSearch, setFlagSearch] = useState('')
  const debouncedFlagSearch = useDebouncedValue(flagSearch.trim(), 300)
  const [flagPage, setFlagPage] = useState(1)
  const flagPageSize = 20

  // Create / Edit Feature Flag dialog
  const [flagDialogOpen, setFlagDialogOpen] = useState(false)
  const [editingFlag, setEditingFlag] = useState<adminAPI.FeatureFlag | null>(null)
  const [flagKey, setFlagKey] = useState('')
  const [flagDesc, setFlagDesc] = useState('')
  const [flagEnabled, setFlagEnabled] = useState(true)
  const [flagRollout, setFlagRollout] = useState(100)
  const [flagVariant, setFlagVariant] = useState('')
  const [flagAllowUids, setFlagAllowUids] = useState<string[]>([])
  const [flagDenyUids, setFlagDenyUids] = useState<string[]>([])
  const [flagAllowRoles, setFlagAllowRoles] = useState<string[]>([])
  const [flagDenyRoles, setFlagDenyRoles] = useState<string[]>([])
  const [flagReason, setFlagReason] = useState('')

  // Kill-switch & Delete confirmations
  const [killSwitchTarget, setKillSwitchTarget] = useState<adminAPI.FeatureFlag | null>(null)
  const [killSwitchReason, setKillSwitchReason] = useState('')
  const [togglingKillSwitch, setTogglingKillSwitch] = useState(false)
  const [deleteFlagTarget, setDeleteFlagTarget] = useState<adminAPI.FeatureFlag | null>(null)

  // Infrastructure reconfiguration modal
  const [infraOpen, setInfraOpen] = useState(false)
  const tabsListRef = useRef<HTMLDivElement | null>(null)
  const [tabScrollState, setTabScrollState] = useState({
    canScrollLeft: false,
    canScrollRight: false,
  })
  const resolvedInitialTab: SystemTabId = (() => {
    const requested: SystemTabId = namespace ? 'runtime' : (tab ?? 'runtime')
    if (allowedTabs.length === 0 || allowedTabs.includes(requested)) return requested
    return allowedTabs[0]
  })()
  const [activeTab, setActiveTabState] = useState<SystemTabId>(resolvedInitialTab)
  const [diagnosticsSection, setDiagnosticsSection] = useState<DiagnosticsSection>('search')
  const navSyncKey = `${namespace ?? ''}|${tab ?? ''}`
  const [prevNavSyncKey, setPrevNavSyncKey] = useState(navSyncKey)
  if (prevNavSyncKey !== navSyncKey) {
    setPrevNavSyncKey(navSyncKey)
    if (namespace && canReadRuntime) {
      setActiveTabState('runtime')
    } else if (tab && (allowedTabs.length === 0 || allowedTabs.includes(tab))) {
      setActiveTabState(tab)
    }
  }
  const effectiveActiveTab: SystemTabId =
    allowedTabs.length > 0 && !allowedTabs.includes(activeTab) ? allowedTabs[0] : activeTab

  const updateTabScrollState = useCallback(() => {
    const el = tabsListRef.current
    if (!el) return
    const canScrollLeft = el.scrollLeft > 2
    const canScrollRight = el.scrollLeft + el.clientWidth < el.scrollWidth - 2
    setTabScrollState((prev) =>
      prev.canScrollLeft === canScrollLeft && prev.canScrollRight === canScrollRight
        ? prev
        : { canScrollLeft, canScrollRight },
    )
  }, [])

  useEffect(() => {
    const el = tabsListRef.current
    if (!el) return
    updateTabScrollState()
    const handleScroll = () => updateTabScrollState()
    el.addEventListener('scroll', handleScroll, { passive: true })
    let ro: ResizeObserver | null = null
    if (typeof ResizeObserver !== 'undefined') {
      ro = new ResizeObserver(() => updateTabScrollState())
      ro.observe(el)
    }
    window.addEventListener('resize', updateTabScrollState)
    return () => {
      el.removeEventListener('scroll', handleScroll)
      ro?.disconnect()
      window.removeEventListener('resize', updateTabScrollState)
    }
  }, [updateTabScrollState, allowedTabs.length])

  useEffect(() => {
    const el = tabsListRef.current
    if (!el) return
    const activeTrigger = el.querySelector<HTMLElement>(
      `[data-testid="system-tab-${effectiveActiveTab}"]`,
    )
    if (activeTrigger && typeof activeTrigger.scrollIntoView === 'function') {
      activeTrigger.scrollIntoView({
        behavior: 'smooth',
        block: 'nearest',
        inline: 'nearest',
      })
    }
  }, [effectiveActiveTab])

  const scrollTabsBy = (delta: number) => {
    const el = tabsListRef.current
    if (!el) return
    el.scrollBy({ left: delta, behavior: 'smooth' })
  }

  const setActiveTab = (next: string) => {
    const typed = next as SystemTabId
    if (allowedTabs.length > 0 && !allowedTabs.includes(typed)) return
    setActiveTabState(typed)
    onTabChange?.(typed)
  }

  const flagsQ = useQuery({
    queryKey: ['feature-flags', debouncedFlagSearch, flagPage, flagPageSize],
    queryFn: () =>
      adminAPI.listFeatureFlagsPaged({
        q: debouncedFlagSearch || undefined,
        page: flagPage,
        pageSize: flagPageSize,
      }),
    enabled: canReadFlags && effectiveActiveTab === 'flags',
  })

  const runtimeInfraQ = useQuery({
    queryKey: ['setup-runtime-status'],
    queryFn: () => adminAPI.getSetupStatus(),
    enabled: canViewStorageTopology || canReconfigInfra || canReadCluster,
  })

  const createFlagMut = useMutation({
    mutationFn: (body: Parameters<typeof adminAPI.createFeatureFlag>[0]) =>
      adminAPI.createFeatureFlag(body),
    onSuccess: () => {
      toast.success(t('common.success'))
      setFlagDialogOpen(false)
      void qc.invalidateQueries({ queryKey: ['feature-flags'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const patchFlagMut = useMutation({
    mutationFn: ({
      key,
      body,
    }: {
      key: string
      body: Parameters<typeof adminAPI.patchFeatureFlag>[1]
    }) => adminAPI.patchFeatureFlag(key, body),
    onSuccess: () => {
      toast.success(t('common.success'))
      setFlagDialogOpen(false)
      setEditingFlag(null)
      void qc.invalidateQueries({ queryKey: ['feature-flags'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteFlagMut = useMutation({
    mutationFn: (key: string) => adminAPI.deleteFeatureFlag(key),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteFlagTarget(null)
      void qc.invalidateQueries({ queryKey: ['feature-flags'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const openCreateFlag = () => {
    setEditingFlag(null)
    setFlagKey('')
    setFlagDesc('')
    setFlagEnabled(true)
    setFlagRollout(100)
    setFlagVariant('')
    setFlagAllowUids([])
    setFlagDenyUids([])
    setFlagAllowRoles([])
    setFlagDenyRoles([])
    setFlagReason('')
    setFlagDialogOpen(true)
  }

  const openEditFlag = (flag: adminAPI.FeatureFlag) => {
    setEditingFlag(flag)
    setFlagKey(flag.key)
    setFlagDesc(flag.description || '')
    setFlagEnabled(flag.enabled)
    setFlagRollout(flag.rolloutPercent)
    setFlagVariant(flag.variant || '')
    setFlagAllowUids((flag.allowUids ?? []).map(String))
    setFlagDenyUids((flag.denyUids ?? []).map(String))
    setFlagAllowRoles([...(flag.allowRoles ?? [])])
    setFlagDenyRoles([...(flag.denyRoles ?? [])])
    setFlagReason('')
    setFlagDialogOpen(true)
  }

  const handleSaveFlag = (e: React.FormEvent) => {
    e.preventDefault()
    const targeting = {
      allowUids: parseNumericUids(flagAllowUids),
      denyUids: parseNumericUids(flagDenyUids),
      allowRoles: flagAllowRoles,
      denyRoles: flagDenyRoles,
      variant: flagVariant.trim() || undefined,
    }
    if (editingFlag) {
      patchFlagMut.mutate({
        key: editingFlag.key,
        body: {
          enabled: flagEnabled,
          rolloutPercent: flagRollout,
          description: flagDesc.trim(),
          ...targeting,
          reason: flagReason.trim() || undefined,
        },
      })
    } else {
      if (!flagKey.trim()) return
      createFlagMut.mutate({
        key: flagKey.trim(),
        description: flagDesc.trim() || undefined,
        enabled: flagEnabled,
        rolloutPercent: flagRollout,
        ...targeting,
        reason: flagReason.trim() || undefined,
      })
    }
  }

  const handleConfirmKillSwitch = async () => {
    if (!killSwitchTarget) return
    setTogglingKillSwitch(true)
    try {
      await adminAPI.toggleFeatureFlagKillSwitch(
        killSwitchTarget.key,
        !killSwitchTarget.killSwitch,
        killSwitchReason.trim(),
      )
      toast.success(t('common.success'))
      setKillSwitchTarget(null)
      setKillSwitchReason('')
      void qc.invalidateQueries({ queryKey: ['feature-flags'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTogglingKillSwitch(false)
    }
  }

  const flags = flagsQ.data?.items ?? []
  const flagsPageMeta = flagsQ.data?.page

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('system.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('system.subtitle')}</p>
        </div>

        {runtimeInfraQ.data && (
          <Card>
            <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
              <div className='flex flex-wrap items-center gap-2'>
                <CardTitle className='text-base'>{t('setup.infraOverviewTitle')}</CardTitle>
                {typeof runtimeInfraQ.data.storeCount === 'number' &&
                  runtimeInfraQ.data.storeCount > 0 && (
                    <Badge variant='secondary' className='gap-1 font-mono text-xs'>
                      <Layers className='size-3' />
                      {t('system.infra.storeCountBadge', {
                        count: runtimeInfraQ.data.storeCount,
                      })}
                    </Badge>
                  )}
              </div>
              <div className='flex flex-wrap items-center gap-2'>
                {canViewStorageTopology && (
                  <Button size='sm' asChild data-testid='manage-storage-topology-btn'>
                    <Link to='/storage'>
                      <Database className='mr-1.5 size-3.5' />
                      {t('system.infra.manageTopologyBtn')}
                      <ArrowRight className='ml-1.5 size-3.5' />
                    </Link>
                  </Button>
                )}
                {canReconfigInfra && (
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={() => setInfraOpen(true)}
                    data-testid='open-infra-reconfig-btn'
                  >
                    <Settings2 className='mr-1.5 size-3.5' />
                    {t('system.infra.reconfigBtn')}
                  </Button>
                )}
              </div>
            </CardHeader>
            <CardContent className='space-y-4 text-sm'>
              <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
                <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                  <span className='flex items-center gap-2 text-muted-foreground'>
                    <Database className='size-4' />
                    {t('setup.stepDb')}
                  </span>
                  <Badge variant='secondary'>
                    {runtimeInfraQ.data.dbMode === 'embedded'
                      ? t('setup.dbEmbeddedTitle')
                      : runtimeInfraQ.data.dbMode || 'MongoDB'}
                  </Badge>
                </div>
                <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                  <span className='flex items-center gap-2 text-muted-foreground'>
                    <Server className='size-4' />
                    {t('setup.cacheSection')}
                  </span>
                  <Badge variant='secondary'>
                    {runtimeInfraQ.data.cacheMode === 'redis'
                      ? 'Redis'
                      : t('setup.cacheMemory')}
                  </Badge>
                </div>
                <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                  <span className='flex items-center gap-2 text-muted-foreground'>
                    <HardDrive className='size-4' />
                    {t('setup.storageSection')}
                  </span>
                  <Badge variant='secondary'>
                    {runtimeInfraQ.data.storageDriver === 's3'
                      ? 'S3'
                      : t('setup.storageLocal')}
                  </Badge>
                </div>
                <div
                  className='flex items-center justify-between rounded-lg border px-3 py-2.5'
                  data-testid='infra-session-cookie-policy'
                >
                  <span className='flex items-center gap-2 text-muted-foreground'>
                    {runtimeInfraQ.data.sessionCookieSecure === false ? (
                      <ShieldAlert className='size-4 text-amber-600' />
                    ) : (
                      <ShieldCheck className='size-4 text-emerald-600' />
                    )}
                    {t('system.infra.sessionCookieLabel')}
                  </span>
                  <Badge
                    variant={
                      runtimeInfraQ.data.sessionCookieSecure === false ? 'destructive' : 'secondary'
                    }
                  >
                    {runtimeInfraQ.data.sessionCookieSecure === false
                      ? t('system.infra.sessionCookieHttpCompat')
                      : t('system.infra.sessionCookieSecureOnly')}
                  </Badge>
                </div>
              </div>

              {runtimeInfraQ.data.roles && (
                <div className='space-y-2 rounded-lg border bg-muted/30 px-3.5 py-2.5'>
                  <div className='text-xs font-medium text-muted-foreground'>
                    {t('system.infra.rolesOverviewLabel')}
                  </div>
                  <div className='flex flex-wrap gap-1.5'>
                    {(
                      ['config', 'data', 'audit', 'jobs', 'cache', 'blob', 'pubsub'] as const
                    ).map((roleKey) => {
                      const target = runtimeInfraQ.data?.roles?.[roleKey]
                      if (!target) return null
                      return (
                        <Badge
                          key={roleKey}
                          variant='outline'
                          className='gap-1 font-mono text-[11px]'
                        >
                          <span className='text-muted-foreground'>{roleKey}:</span>
                          <span>{target}</span>
                        </Badge>
                      )
                    })}
                  </div>
                </div>
              )}
            </CardContent>
          </Card>
        )}

        <Tabs
          value={effectiveActiveTab}
          onValueChange={setActiveTab}
          className='space-y-4'
        >
          <div className='relative flex min-w-0 max-w-full items-center' data-testid='system-tabs-bar'>
            {tabScrollState.canScrollLeft && (
              <div className='pointer-events-none absolute inset-y-0 left-0 z-10 flex items-center rounded-l-lg bg-gradient-to-r from-muted via-muted/90 to-transparent pr-3 pl-0.5'>
                <Button
                  type='button'
                  size='icon'
                  variant='ghost'
                  className='pointer-events-auto size-7 rounded-md bg-background/85 shadow-xs backdrop-blur-xs hover:bg-background'
                  onClick={() => scrollTabsBy(-220)}
                  aria-label={t('common.prevPage')}
                  data-testid='system-tabs-scroll-left'
                >
                  <ChevronLeft className='size-4' />
                </Button>
              </div>
            )}
            <TabsList
              ref={tabsListRef}
              onFocusCapture={(e) => {
                const target = e.target as HTMLElement | null
                if (target?.getAttribute('role') === 'tab' && typeof target.scrollIntoView === 'function') {
                  target.scrollIntoView({
                    behavior: 'smooth',
                    block: 'nearest',
                    inline: 'nearest',
                  })
                }
              }}
              className='inline-flex h-auto w-full max-w-full flex-nowrap justify-start gap-1 overflow-x-auto scroll-smooth p-1 no-scrollbar'
            >
              {canReadRuntime && (
                <TabsTrigger
                  value='runtime'
                  className='flex-none shrink-0 whitespace-nowrap'
                  data-testid='system-tab-runtime'
                >
                  {t('system.runtimeTab')}
                </TabsTrigger>
              )}
              {canReadDiagnostics && (
                <TabsTrigger
                  value='diagnostics'
                  className='flex-none shrink-0 whitespace-nowrap'
                  data-testid='system-tab-diagnostics'
                >
                  {t('system.diagnosticsTab')}
                </TabsTrigger>
              )}
              {canReadFlags && (
                <TabsTrigger
                  value='flags'
                  className='flex-none shrink-0 whitespace-nowrap'
                  data-testid='system-tab-flags'
                >
                  {t('system.flagsTab')}
                </TabsTrigger>
              )}
              {canReadInvitations && (
                <TabsTrigger
                  value='invitations'
                  className='flex-none shrink-0 whitespace-nowrap'
                  data-testid='system-tab-invitations'
                >
                  {t('system.invitationsTab')}
                </TabsTrigger>
              )}
              {canReadSecrets && (
                <TabsTrigger
                  value='secrets'
                  className='flex-none shrink-0 whitespace-nowrap'
                  data-testid='system-tab-secrets'
                >
                  {t('system.secretsTab')}
                </TabsTrigger>
              )}
              {canReadCluster && (
                <TabsTrigger
                  value='cluster'
                  className='flex-none shrink-0 whitespace-nowrap'
                  data-testid='system-tab-cluster'
                >
                  {t('system.clusterTab')}
                </TabsTrigger>
              )}
              {canReadMaintenance && (
                <TabsTrigger
                  value='maintenance'
                  className='flex-none shrink-0 whitespace-nowrap'
                  data-testid='system-tab-maintenance'
                >
                  {t('system.maintenanceTab')}
                </TabsTrigger>
              )}
              {canReadUpdate && (
                <TabsTrigger
                  value='update'
                  className='flex-none shrink-0 whitespace-nowrap'
                  data-testid='system-tab-update'
                >
                  {t('system.updateTab')}
                </TabsTrigger>
              )}
            </TabsList>
            {tabScrollState.canScrollRight && (
              <div className='pointer-events-none absolute inset-y-0 right-0 z-10 flex items-center rounded-r-lg bg-gradient-to-l from-muted via-muted/90 to-transparent pr-0.5 pl-3'>
                <Button
                  type='button'
                  size='icon'
                  variant='ghost'
                  className='pointer-events-auto size-7 rounded-md bg-background/85 shadow-xs backdrop-blur-xs hover:bg-background'
                  onClick={() => scrollTabsBy(220)}
                  aria-label={t('common.nextPage')}
                  data-testid='system-tabs-scroll-right'
                >
                  <ChevronRight className='size-4' />
                </Button>
              </div>
            )}
          </div>

          <TabsContent value='runtime'>
            <RuntimeConfigPanel
              initialNamespace={namespace}
              onNamespaceChange={onNamespaceChange}
              onOpenDiagnostics={(sec) => {
                if (sec) setDiagnosticsSection(sec)
                setActiveTab('diagnostics')
              }}
            />
          </TabsContent>

          <TabsContent value='diagnostics'>
            <DiagnosticsPanel
              activeSection={diagnosticsSection}
              onSectionChange={setDiagnosticsSection}
            />
          </TabsContent>

          <TabsContent value='flags' className='space-y-4'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <Input
                value={flagSearch}
                onChange={(e) => {
                  setFlagSearch(e.target.value)
                  setFlagPage(1)
                }}
                placeholder={t('system.flags.searchPlaceholder')}
                className='max-w-sm'
                data-testid='flags-search-input'
              />
              {canWriteFlags && (
                <Button
                  type='button'
                  onClick={openCreateFlag}
                  className='gap-1.5'
                  data-testid='flags-create-btn'
                >
                  <Plus className='size-4' />
                  <span>{t('system.createFlag')}</span>
                </Button>
              )}
            </div>

            <div className='space-y-2'>
              {flagsQ.isError ? (
                <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive'>
                  <div className='flex items-center gap-2'>
                    <AlertCircle className='size-4 shrink-0' />
                    <span>{parseAdminError(flagsQ.error).message}</span>
                  </div>
                  <Button type='button' size='sm' variant='outline' onClick={() => void flagsQ.refetch()}>
                    <RefreshCw className='mr-1.5 size-3.5' />
                    {t('common.retry')}
                  </Button>
                </div>
              ) : flags.length === 0 ? (
                <p className='rounded-lg border py-8 text-center text-xs text-muted-foreground'>
                  {flagsQ.isLoading ? t('common.loading') : t('common.empty')}
                </p>
              ) : (
                flags.map((f) => (
                  <div
                    key={f.key}
                    className='flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card p-3 text-sm'
                    data-testid={`flag-row-${f.key}`}
                  >
                    <div className='space-y-1'>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <span className='font-mono font-medium'>{f.key}</span>
                        <Badge
                          variant={
                            f.killSwitch ? 'destructive' : f.enabled ? 'secondary' : 'outline'
                          }
                        >
                          {f.killSwitch
                            ? t('system.flags.killSwitchedBadge')
                            : f.enabled
                              ? `${f.rolloutPercent}%`
                              : t('system.flags.offBadge')}
                        </Badge>
                        {f.variant && (
                          <Badge variant='outline' className='font-mono text-[10px]'>
                            {f.variant}
                          </Badge>
                        )}
                        {(f.allowUids?.length ?? 0) > 0 && (
                          <Badge
                            variant='secondary'
                            className='text-[10px] text-emerald-700 dark:text-emerald-300'
                          >
                            {t('system.flags.allowUsersBadge', { count: f.allowUids!.length })}
                          </Badge>
                        )}
                        {(f.denyUids?.length ?? 0) > 0 && (
                          <Badge variant='destructive' className='text-[10px]'>
                            {t('system.flags.denyUsersBadge', { count: f.denyUids!.length })}
                          </Badge>
                        )}
                        {(f.allowRoles?.length ?? 0) > 0 && (
                          <Badge
                            variant='secondary'
                            className='text-[10px] text-blue-700 dark:text-blue-300'
                          >
                            {t('system.flags.allowRolesBadge', { count: f.allowRoles!.length })}
                          </Badge>
                        )}
                        {(f.denyRoles?.length ?? 0) > 0 && (
                          <Badge variant='destructive' className='text-[10px]'>
                            {t('system.flags.denyRolesBadge', { count: f.denyRoles!.length })}
                          </Badge>
                        )}
                      </div>
                      <p className='text-xs text-muted-foreground'>{f.description || '—'}</p>
                    </div>
                    {canWriteFlags && (
                      <div className='flex gap-1.5'>
                        <Button
                          size='sm'
                          variant='outline'
                          className='h-7 gap-1 text-xs'
                          onClick={() => openEditFlag(f)}
                          data-testid={`flag-edit-${f.key}`}
                        >
                          <Pencil className='size-3.5' />
                          <span>{t('common.edit')}</span>
                        </Button>
                        <Button
                          size='sm'
                          variant={f.killSwitch ? 'outline' : 'destructive'}
                          className='h-7 gap-1 text-xs'
                          onClick={() => {
                            setKillSwitchReason('')
                            setKillSwitchTarget(f)
                          }}
                          data-testid={`flag-killswitch-${f.key}`}
                        >
                          <AlertOctagon className='size-3.5' />
                          <span>{t('system.killSwitch')}</span>
                        </Button>
                        <Button
                          size='icon'
                          variant='ghost'
                          className='h-7 w-7 text-destructive'
                          onClick={() => setDeleteFlagTarget(f)}
                          aria-label={t('common.delete')}
                          data-testid={`flag-delete-${f.key}`}
                        >
                          <Trash2 className='size-3.5' />
                        </Button>
                      </div>
                    )}
                  </div>
                ))
              )}
            </div>

            {flagsPageMeta && flagsPageMeta.total > flagPageSize && (
              <div
                className='flex items-center justify-between text-xs text-muted-foreground'
                data-testid='flags-pagination'
              >
                <span>
                  {t('common.paginationSummary', {
                    page: flagsPageMeta.page,
                    total: flagsPageMeta.total,
                  })}
                </span>
                <div className='flex items-center gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={flagPage <= 1}
                    onClick={() => setFlagPage((p) => Math.max(1, p - 1))}
                  >
                    <ChevronLeft className='mr-1 size-3.5' />
                    {t('common.prevPage')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={
                      !flagsPageMeta.hasMore && flagPage * flagPageSize >= flagsPageMeta.total
                    }
                    onClick={() => setFlagPage((p) => p + 1)}
                  >
                    {t('common.nextPage')}
                    <ChevronRight className='ml-1 size-3.5' />
                  </Button>
                </div>
              </div>
            )}
          </TabsContent>

          <TabsContent value='invitations'>
            <InvitationsPanel />
          </TabsContent>

          <TabsContent value='secrets'>
            <SecretsPanel />
          </TabsContent>

          <TabsContent value='cluster'>
            <ClusterHealthPanel />
          </TabsContent>

          <TabsContent value='maintenance'>
            <MaintenancePanel />
          </TabsContent>

          <TabsContent value='update'>
            <SystemUpdatePanel />
          </TabsContent>
        </Tabs>

        {/* Create / Edit Feature Flag Dialog with Targeting */}
        <Dialog
          open={flagDialogOpen}
          onOpenChange={(v) => {
            setFlagDialogOpen(v)
            if (!v) setEditingFlag(null)
          }}
        >
          <DialogContent
            className='max-h-[88vh] overflow-y-auto sm:max-w-lg'
            data-testid='flag-editor-dialog'
          >
            <DialogHeader>
              <DialogTitle>
                {editingFlag
                  ? t('system.flags.editTitle', { key: editingFlag.key })
                  : t('system.flags.createTitle')}
              </DialogTitle>
            </DialogHeader>
            <form onSubmit={handleSaveFlag} className='space-y-4 py-1'>
              {!editingFlag && (
                <div className='space-y-1.5'>
                  <Label>{t('system.flags.keyLabel')}</Label>
                  <Input
                    value={flagKey}
                    onChange={(e) => setFlagKey(e.target.value)}
                    placeholder='feature.new_preview'
                    className='font-mono'
                    required
                    data-testid='flag-form-key'
                  />
                </div>
              )}

              <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                <Label>{t('system.flags.enabledLabel')}</Label>
                <Switch
                  checked={flagEnabled}
                  onCheckedChange={setFlagEnabled}
                  data-testid='flag-form-enabled'
                />
              </div>

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1.5'>
                  <Label>{t('system.flags.rolloutLabel')}</Label>
                  <Input
                    type='number'
                    min={0}
                    max={100}
                    value={flagRollout}
                    onChange={(e) =>
                      setFlagRollout(Math.min(100, Math.max(0, Number(e.target.value) || 0)))
                    }
                    data-testid='flag-form-rollout'
                  />
                </div>
                <div className='space-y-1.5'>
                  <Label>{t('system.flags.variantLabel')}</Label>
                  <Input
                    value={flagVariant}
                    onChange={(e) => setFlagVariant(e.target.value)}
                    placeholder='control / treatment-a'
                    className='font-mono text-xs'
                    data-testid='flag-form-variant'
                  />
                </div>
              </div>

              <div className='space-y-1.5'>
                <Label>{t('system.flags.descPlaceholder')}</Label>
                <Input
                  value={flagDesc}
                  onChange={(e) => setFlagDesc(e.target.value)}
                  data-testid='flag-form-desc'
                />
              </div>

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1.5'>
                  <Label className='text-xs'>{t('system.flags.allowUsersLabel')}</Label>
                  <RemoteMultiSelect
                    queryKeyPrefix='flag-allow-uids'
                    fetchPage={fetchAdminUserUidOptions}
                    values={flagAllowUids}
                    placeholder={t('teams.selectUser')}
                    searchPlaceholder={t('combobox.searchUsers')}
                    testId='flag-form-allow-uids'
                    onChange={(vals) => setFlagAllowUids(vals)}
                  />
                </div>
                <div className='space-y-1.5'>
                  <Label className='text-xs'>{t('system.flags.denyUsersLabel')}</Label>
                  <RemoteMultiSelect
                    queryKeyPrefix='flag-deny-uids'
                    fetchPage={fetchAdminUserUidOptions}
                    values={flagDenyUids}
                    placeholder={t('teams.selectUser')}
                    searchPlaceholder={t('combobox.searchUsers')}
                    testId='flag-form-deny-uids'
                    onChange={(vals) => setFlagDenyUids(vals)}
                  />
                </div>
                <div className='space-y-1.5'>
                  <Label className='text-xs'>{t('system.flags.allowRolesLabel')}</Label>
                  <RemoteMultiSelect
                    queryKeyPrefix='flag-allow-roles'
                    fetchPage={fetchAdminRoleOptions}
                    values={flagAllowRoles}
                    placeholder={t('users.bulk.rolesLabel')}
                    searchPlaceholder={t('combobox.searchRoles')}
                    testId='flag-form-allow-roles'
                    onChange={(vals) => setFlagAllowRoles(vals)}
                  />
                </div>
                <div className='space-y-1.5'>
                  <Label className='text-xs'>{t('system.flags.denyRolesLabel')}</Label>
                  <RemoteMultiSelect
                    queryKeyPrefix='flag-deny-roles'
                    fetchPage={fetchAdminRoleOptions}
                    values={flagDenyRoles}
                    placeholder={t('users.bulk.rolesLabel')}
                    searchPlaceholder={t('combobox.searchRoles')}
                    testId='flag-form-deny-roles'
                    onChange={(vals) => setFlagDenyRoles(vals)}
                  />
                </div>
              </div>

              <div className='space-y-1.5'>
                <Label className='text-xs'>{t('system.flags.reasonLabel')}</Label>
                <Input
                  value={flagReason}
                  onChange={(e) => setFlagReason(e.target.value)}
                  placeholder={t('system.flags.killSwitchReasonPlaceholder')}
                  data-testid='flag-form-reason'
                />
              </div>

              <DialogFooter>
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => {
                    setFlagDialogOpen(false)
                    setEditingFlag(null)
                  }}
                >
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  disabled={createFlagMut.isPending || patchFlagMut.isPending}
                  data-testid='flag-form-submit'
                >
                  {t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        {/* Kill-Switch Confirmation with editable Reason */}
        <ConfirmDialog
          open={killSwitchTarget !== null}
          onOpenChange={(o) => !o && setKillSwitchTarget(null)}
          destructive={!killSwitchTarget?.killSwitch}
          title={t('system.flags.killSwitchConfirmTitle')}
          desc={
            killSwitchTarget?.killSwitch
              ? t('system.flags.killSwitchDisableDesc', { key: killSwitchTarget.key })
              : t('system.flags.killSwitchEnableDesc', { key: killSwitchTarget?.key ?? '' })
          }
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          isLoading={togglingKillSwitch}
          handleConfirm={() => void handleConfirmKillSwitch()}
        >
          <div className='space-y-1.5'>
            <Label className='text-xs'>{t('system.flags.killSwitchReasonLabel')}</Label>
            <Input
              value={killSwitchReason}
              onChange={(e) => setKillSwitchReason(e.target.value)}
              placeholder={t('system.flags.killSwitchReasonPlaceholder')}
              data-testid='flag-killswitch-reason-input'
            />
          </div>
        </ConfirmDialog>

        <ConfirmDialog
          open={deleteFlagTarget !== null}
          onOpenChange={(o) => !o && setDeleteFlagTarget(null)}
          destructive
          title={t('common.delete')}
          desc={t('system.flags.deleteConfirm', { key: deleteFlagTarget?.key || '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deleteFlagMut.isPending}
          handleConfirm={() => deleteFlagTarget && deleteFlagMut.mutate(deleteFlagTarget.key)}
        />

        <InfraReconfigDialog open={infraOpen} onOpenChange={setInfraOpen} />
      </Main>
    </>
  )
}
