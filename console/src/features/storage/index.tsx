import { useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  Database,
  HeartPulse,
  Layers,
  Loader2,
  Lock,
  RefreshCw,
  SlidersHorizontal,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import type { BindingApplyResult } from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConsoleHeader } from '@/components/console-header'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'
import { BindingsPanel } from './bindings-panel'
import { CapacityGcPanel } from './capacity-gc-panel'
import { MobilityPanel } from './mobility-panel'
import { StoresPanel } from './stores-panel'
import { TopologyGraph } from './topology-graph'

export type StorageTabId = 'stores' | 'bindings' | 'topology' | 'mobility' | 'capacity'

interface StorageTopologyPageProps {
  initialTab?: StorageTabId
  onTabChange?: (tab: StorageTabId) => void
}

export function StorageTopologyPage({
  initialTab = 'stores',
  onTabChange,
}: StorageTopologyPageProps = {}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) => s.hasPermission('admin.storage.write'))
  const [activeTab, setActiveTab] = useState<StorageTabId>(initialTab)
  const [prevInitialTab, setPrevInitialTab] = useState<StorageTabId>(initialTab)
  const [restartBanner, setRestartBanner] = useState(false)
  const [bindingsRevision, setBindingsRevision] = useState(0)

  if (prevInitialTab !== initialTab) {
    setPrevInitialTab(initialTab)
    setActiveTab(initialTab)
  }

  const topologyQ = useQuery({
    queryKey: ['admin-storage-topology'],
    queryFn: () => adminAPI.getAdminStorageTopology(),
    staleTime: 10_000,
  })

  const snapshot = topologyQ.data

  const kpis = useMemo(() => {
    if (!snapshot || topologyQ.isLoading || topologyQ.isError) {
      return null
    }
    const totalStores = snapshot.stores.length
    const healthyStores = snapshot.stores.filter((s) => s.health.state === 'ready').length
    const domainsBound = snapshot.domains.length
    let customOverrides = 0
    for (const dom of snapshot.domains) {
      for (const flag of Object.values(dom.overridden ?? {})) {
        if (flag) customOverrides++
      }
    }
    return { totalStores, healthyStores, domainsBound, customOverrides }
  }, [snapshot, topologyQ.isLoading, topologyQ.isError])

  const handleBindingsApplied = (result: BindingApplyResult) => {
    if (result.requiresRestart) {
      setRestartBanner(true)
    }
    qc.setQueryData(['admin-storage-topology'], result.topology)
    setBindingsRevision((r) => r + 1)
    void qc.invalidateQueries({ queryKey: ['setup-runtime-status'] })
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        {/* Header */}
        <div className='flex flex-wrap items-start justify-between gap-4'>
          <div className='space-y-1'>
            <h1 className='text-2xl font-bold tracking-tight'>{t('storage.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('storage.subtitle')}</p>
            {snapshot?.configPath && (
              <p className='font-mono text-xs text-muted-foreground'>
                {snapshot.configPath}
              </p>
            )}
          </div>

          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => void topologyQ.refetch()}
            disabled={topologyQ.isFetching}
            data-testid='storage-refresh-btn'
          >
            <RefreshCw
              className={
                topologyQ.isFetching ? 'mr-1.5 size-3.5 animate-spin' : 'mr-1.5 size-3.5'
              }
            />
            {t('common.refresh')}
          </Button>
        </div>

        {/* KPI Cards */}
        <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
          <Card>
            <CardContent className='flex items-center justify-between pt-6'>
              <div>
                <p className='text-xs text-muted-foreground'>
                  {t('storage.kpi.totalStores')}
                </p>
                <p className='mt-1 text-2xl font-bold tabular-nums' data-testid='kpi-total-stores'>
                  {kpis ? kpis.totalStores : '—'}
                </p>
              </div>
              <div className='flex size-9 items-center justify-center rounded-lg bg-primary/10 text-primary'>
                <Database className='size-4' />
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className='flex items-center justify-between pt-6'>
              <div>
                <p className='text-xs text-muted-foreground'>
                  {t('storage.kpi.healthyStores')}
                </p>
                <p className='mt-1 text-2xl font-bold tabular-nums' data-testid='kpi-healthy-stores'>
                  {kpis ? `${kpis.healthyStores} / ${kpis.totalStores}` : '—'}
                </p>
              </div>
              <div className='flex size-9 items-center justify-center rounded-lg bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'>
                <HeartPulse className='size-4' />
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className='flex items-center justify-between pt-6'>
              <div>
                <p className='text-xs text-muted-foreground'>
                  {t('storage.kpi.domainsBound')}
                </p>
                <p className='mt-1 text-2xl font-bold tabular-nums' data-testid='kpi-domains-bound'>
                  {kpis ? kpis.domainsBound : '—'}
                </p>
              </div>
              <div className='flex size-9 items-center justify-center rounded-lg bg-blue-500/10 text-blue-600 dark:text-blue-400'>
                <Layers className='size-4' />
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className='flex items-center justify-between pt-6'>
              <div>
                <p className='text-xs text-muted-foreground'>
                  {t('storage.kpi.customOverrides')}
                </p>
                <p className='mt-1 text-2xl font-bold tabular-nums' data-testid='kpi-custom-overrides'>
                  {kpis ? kpis.customOverrides : '—'}
                </p>
              </div>
              <div className='flex size-9 items-center justify-center rounded-lg bg-amber-500/10 text-amber-600 dark:text-amber-400'>
                <SlidersHorizontal className='size-4' />
              </div>
            </CardContent>
          </Card>
        </div>

        {/* Elevated Bearer Bar */}
        {canWrite && <ElevatedBearerBar description={t('storage.elevatedDesc')} />}

        {/* Banners: localKeys, envOverrides, restartNotice */}
        {snapshot && (snapshot.localKeys?.length ?? 0) > 0 && (
          <div
            className='space-y-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-xs text-amber-900 dark:text-amber-200'
            data-testid='storage-local-keys-banner'
          >
            <div className='flex items-center gap-2 font-semibold'>
              <Lock className='size-4 shrink-0' />
              <span>{t('storage.banners.localKeysTitle')}</span>
            </div>
            <p className='opacity-90'>{t('storage.banners.localKeysDesc')}</p>
            <div className='flex flex-wrap gap-1.5'>
              {snapshot.localKeys.map((key) => (
                <Badge key={key} variant='outline' className='font-mono text-[10px]'>
                  {key}
                </Badge>
              ))}
            </div>
          </div>
        )}

        {snapshot && (snapshot.envOverrides?.length ?? 0) > 0 && (
          <div
            className='space-y-2 rounded-lg border border-destructive/40 bg-destructive/10 px-4 py-3 text-xs text-destructive'
            data-testid='storage-env-overrides-banner'
          >
            <div className='flex items-center gap-2 font-semibold'>
              <AlertTriangle className='size-4 shrink-0' />
              <span>{t('storage.banners.envOverridesTitle')}</span>
            </div>
            <div className='flex flex-wrap gap-1.5'>
              {snapshot.envOverrides.map((envKey) => (
                <Badge key={envKey} variant='destructive' className='font-mono text-[10px]'>
                  {envKey}
                </Badge>
              ))}
            </div>
          </div>
        )}

        {restartBanner && (
          <div
            className='flex items-start gap-2.5 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-4 py-3 text-xs text-emerald-800 dark:text-emerald-200'
            data-testid='storage-restart-banner'
          >
            <CheckCircle2 className='mt-0.5 size-4 shrink-0' />
            <p>{t('storage.banners.restartRequired')}</p>
          </div>
        )}

        {/* Loading / Error / Tabs */}
        {topologyQ.isLoading ? (
          <div className='flex items-center justify-center py-16 text-muted-foreground'>
            <Loader2 className='size-6 animate-spin' />
          </div>
        ) : topologyQ.isError || !snapshot ? (
          <Card>
            <CardContent className='space-y-3 py-10 text-center'>
              <p className='text-sm text-destructive'>
                {parseAdminError(topologyQ.error, t('storage.loadFailed')).message}
              </p>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => void topologyQ.refetch()}
              >
                <RefreshCw className='mr-1.5 size-3.5' />
                {t('common.refresh')}
              </Button>
            </CardContent>
          </Card>
        ) : (
          <Tabs
            value={activeTab}
            onValueChange={(v) => {
              const next = v as StorageTabId
              setActiveTab(next)
              onTabChange?.(next)
            }}
            className='space-y-4'
          >
            <TabsList className='flex-wrap'>
              <TabsTrigger value='stores' data-testid='tab-stores'>
                {t('storage.tabs.stores')} ({snapshot.stores.length})
              </TabsTrigger>
              <TabsTrigger value='bindings' data-testid='tab-bindings'>
                {t('storage.tabs.bindings')} ({snapshot.domains.length})
              </TabsTrigger>
              <TabsTrigger value='topology' data-testid='tab-topology'>
                {t('storage.tabs.topology')}
              </TabsTrigger>
              <TabsTrigger value='mobility' data-testid='tab-mobility'>
                {t('storage.tabs.mobility')}
              </TabsTrigger>
              <TabsTrigger value='capacity' data-testid='tab-capacity'>
                {t('storage.tabs.capacity')}
              </TabsTrigger>
            </TabsList>

            <TabsContent value='stores'>
              <StoresPanel stores={snapshot.stores} drivers={snapshot.drivers} />
            </TabsContent>

            <TabsContent value='bindings'>
              <BindingsPanel
                key={`${snapshot.configuredAt ?? 'init'}-${bindingsRevision}`}
                snapshot={snapshot}
                onApplied={handleBindingsApplied}
              />
            </TabsContent>

            <TabsContent value='topology'>
              <TopologyGraph snapshot={snapshot} />
            </TabsContent>

            <TabsContent value='mobility'>
              <MobilityPanel snapshot={snapshot} />
            </TabsContent>

            <TabsContent value='capacity'>
              <CapacityGcPanel />
            </TabsContent>
          </Tabs>
        )}
      </Main>
    </>
  )
}
