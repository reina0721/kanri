import { useMemo, useState } from 'react'
import {
  ArrowRight,
  Cpu,
  Database,
  HardDrive,
  Layers,
  Lock,
  Radio,
  Server,
  Shield,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type {
  RedactedStoreSpec,
  ResolvedDomainView,
  StorageKind,
  StorageRole,
  TopologySnapshot,
} from '@/lib/admin-api'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  ROLE_EXPECTED_KIND,
  STORAGE_ROLES,
  defaultRoleForKind,
  domainGroupBucket,
  driverBadgeLabel,
  getRoleStoreId,
} from './store-utils'

interface TopologyGraphProps {
  snapshot: TopologySnapshot
}

type FocusSelection =
  | { type: 'domain'; id: string }
  | { type: 'role'; id: StorageRole }
  | { type: 'store'; id: string }

function StoreKindIcon({ kind, className }: { kind: StorageKind; className?: string }) {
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

export function TopologyGraph({ snapshot }: TopologyGraphProps) {
  const { t } = useTranslation()
  const [hovered, setHovered] = useState<FocusSelection | null>(null)
  const [pinned, setPinned] = useState<FocusSelection | null>(null)

  const active = hovered ?? pinned

  const domainBuckets = useMemo(() => {
    const control: ResolvedDomainView[] = []
    const business: ResolvedDomainView[] = []
    const system: ResolvedDomainView[] = []
    for (const dom of snapshot.domains) {
      const bucket = domainGroupBucket(dom.group)
      if (bucket === 'control') control.push(dom)
      else if (bucket === 'system') system.push(dom)
      else business.push(dom)
    }
    return [
      { key: 'control' as const, items: control },
      { key: 'business' as const, items: business },
      { key: 'system' as const, items: system },
    ].filter((b) => b.items.length > 0)
  }, [snapshot.domains])

  const roleToStore = useMemo(() => {
    const map = new Map<StorageRole, string>()
    for (const role of STORAGE_ROLES) {
      map.set(role, getRoleStoreId(snapshot.roles, role))
    }
    return map
  }, [snapshot.roles])

  const storeById = useMemo(
    () => new Map<string, RedactedStoreSpec>(snapshot.stores.map((s) => [s.id, s])),
    [snapshot.stores],
  )

  const resolveGroup = useMemo(() => {
    const blobGroups = snapshot.blobGroups ?? {}
    const datastoreGroups = snapshot.datastoreGroups ?? {}
    return (targetId: string) => {
      const bg = blobGroups[targetId]
      if (bg) {
        const replicas = [...(bg.replicaStoreIds ?? []), ...(bg.fallbackStoreIds ?? [])]
        return {
          isGroup: true as const,
          groupKind: 'blob' as const,
          primary: bg.primaryStoreId,
          replicas,
          standby: undefined as string | undefined,
          members: [bg.primaryStoreId, ...replicas].filter(Boolean),
        }
      }
      const dg = datastoreGroups[targetId]
      if (dg) {
        const replicas = dg.readReplicaStoreIds ?? []
        return {
          isGroup: true as const,
          groupKind: 'datastore' as const,
          primary: dg.primaryStoreId,
          replicas,
          standby: dg.standbyStoreId,
          members: [dg.primaryStoreId, ...replicas, ...(dg.standbyStoreId ? [dg.standbyStoreId] : [])].filter(Boolean),
        }
      }
      return {
        isGroup: false as const,
        groupKind: undefined,
        primary: undefined,
        replicas: [] as string[],
        standby: undefined as string | undefined,
        members: targetId ? [targetId] : [],
      }
    }
  }, [snapshot.blobGroups, snapshot.datastoreGroups])

  const highlight = useMemo(() => {
    const activeDomains = new Set<string>()
    const activeRoles = new Set<StorageRole>()
    const activeStores = new Set<string>()
    const directOverrideDomains = new Set<string>()

    if (!active) {
      return { activeDomains, activeRoles, activeStores, directOverrideDomains }
    }

    if (active.type === 'domain') {
      const dom = snapshot.domains.find((d) => d.ownerId === active.id)
      if (dom) {
        activeDomains.add(dom.ownerId)
        for (const kind of dom.needs) {
          const eff = dom.effective?.[kind]
          if (eff) {
            for (const memberId of resolveGroup(eff).members) {
              activeStores.add(memberId)
            }
          }
          if (dom.overridden?.[kind]) {
            directOverrideDomains.add(dom.ownerId)
          } else {
            activeRoles.add(defaultRoleForKind(dom.defaultRole, kind))
          }
        }
      }
    } else if (active.type === 'role') {
      activeRoles.add(active.id)
      const storeId = roleToStore.get(active.id)
      if (storeId) {
        for (const memberId of resolveGroup(storeId).members) {
          activeStores.add(memberId)
        }
      }
      for (const dom of snapshot.domains) {
        for (const kind of dom.needs) {
          if (!dom.overridden?.[kind] && defaultRoleForKind(dom.defaultRole, kind) === active.id) {
            activeDomains.add(dom.ownerId)
          }
        }
      }
    } else if (active.type === 'store') {
      activeStores.add(active.id)
      for (const role of STORAGE_ROLES) {
        const targetId = roleToStore.get(role) ?? ''
        if (targetId === active.id || resolveGroup(targetId).members.includes(active.id)) {
          activeRoles.add(role)
        }
      }
      for (const dom of snapshot.domains) {
        for (const kind of dom.needs) {
          const eff = dom.effective?.[kind] ?? ''
          if (eff === active.id || resolveGroup(eff).members.includes(active.id)) {
            activeDomains.add(dom.ownerId)
            if (dom.overridden?.[kind]) {
              directOverrideDomains.add(dom.ownerId)
            }
          }
        }
      }
    }

    return { activeDomains, activeRoles, activeStores, directOverrideDomains }
  }, [active, snapshot.domains, roleToStore, resolveGroup])

  const togglePin = (sel: FocusSelection) => {
    setPinned((prev) =>
      prev && prev.type === sel.type && prev.id === sel.id ? null : sel,
    )
  }

  const isDimmed = (type: FocusSelection['type'], id: string): boolean => {
    if (!active) return false
    if (type === 'domain') return !highlight.activeDomains.has(id)
    if (type === 'role') return !highlight.activeRoles.has(id as StorageRole)
    return !highlight.activeStores.has(id)
  }

  const isHighlighted = (type: FocusSelection['type'], id: string): boolean => {
    if (!active) return false
    if (type === 'domain') return highlight.activeDomains.has(id)
    if (type === 'role') return highlight.activeRoles.has(id as StorageRole)
    return highlight.activeStores.has(id)
  }

  return (
    <div className='space-y-4' data-testid='topology-graph'>
      {/* Contextual Flow Summary Banner */}
      <div className='flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-muted/35 px-4 py-2.5 text-xs'>
        {active ? (
          <div className='flex flex-wrap items-center gap-2'>
            <Badge variant='default' className='text-[10px] uppercase'>
              {t(`storage.topology.focusType.${active.type}`)}
            </Badge>
            <span className='font-mono font-semibold'>{active.id}</span>
            <ArrowRight className='size-3.5 text-muted-foreground' />
            <span className='text-muted-foreground'>
              {t('storage.topology.focusSummary', {
                domains: highlight.activeDomains.size,
                roles: highlight.activeRoles.size,
                stores: highlight.activeStores.size,
              })}
            </span>
            {highlight.directOverrideDomains.size > 0 && (
              <Badge variant='secondary' className='text-[10px]'>
                {t('storage.topology.directOverrideActive')}
              </Badge>
            )}
          </div>
        ) : (
          <span className='text-muted-foreground'>
            {t('storage.topology.hoverHint')}
          </span>
        )}

        {pinned && (
          <Button
            type='button'
            size='sm'
            variant='ghost'
            className='h-7 gap-1 text-xs'
            onClick={() => setPinned(null)}
          >
            <X className='size-3.5' />
            {t('storage.topology.clearPin')}
          </Button>
        )}
      </div>

      {/* 3-Column Visual Flow Map */}
      <div className='grid gap-4 lg:grid-cols-3'>
        {/* Column 1: Domains */}
        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='flex items-center justify-between text-sm'>
              <span className='flex items-center gap-2'>
                <Shield className='size-4 text-primary' />
                {t('storage.topology.colDomains')}
              </span>
              <Badge variant='secondary' className='text-[11px]'>
                {snapshot.domains.length}
              </Badge>
            </CardTitle>
          </CardHeader>
          <CardContent className='space-y-4'>
            {domainBuckets.map((bucket) => (
              <div key={bucket.key} className='space-y-2'>
                <div className='text-[11px] font-semibold uppercase tracking-wider text-muted-foreground'>
                  {t(`storage.topology.buckets.${bucket.key}`)}
                </div>
                <div className='space-y-2'>
                  {bucket.items.map((dom) => {
                    const hasOverride = Object.values(dom.overridden ?? {}).some(Boolean)
                    const highlighted = isHighlighted('domain', dom.ownerId)
                    const dimmed = isDimmed('domain', dom.ownerId)

                    return (
                      <button
                        key={dom.ownerId}
                        type='button'
                        onMouseEnter={() => setHovered({ type: 'domain', id: dom.ownerId })}
                        onMouseLeave={() => setHovered(null)}
                        onClick={() => togglePin({ type: 'domain', id: dom.ownerId })}
                        className={cn(
                          'w-full rounded-lg border p-2.5 text-left transition-all',
                          highlighted
                            ? 'border-primary bg-primary/5 ring-1 ring-primary'
                            : 'bg-card hover:bg-muted/40',
                          dimmed && 'opacity-35',
                        )}
                        data-testid={`topo-domain-${dom.ownerId}`}
                      >
                        <div className='flex items-center justify-between gap-2'>
                          <span className='truncate font-mono text-xs font-semibold'>
                            {dom.ownerId}
                          </span>
                          <div className='flex shrink-0 items-center gap-1'>
                            {hasOverride && (
                              <Badge variant='default' className='text-[9px]'>
                                {t('storage.bindings.overrideBadge')}
                              </Badge>
                            )}
                            {dom.locked && <Lock className='size-3 text-amber-600' />}
                          </div>
                        </div>
                        <div className='mt-1.5 flex flex-wrap items-center gap-1'>
                          {dom.needs.map((kind) => {
                            const eff = dom.effective?.[kind]
                            const ov = Boolean(dom.overridden?.[kind])
                            return (
                              <span
                                key={kind}
                                className={cn(
                                  'inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-mono text-[10px]',
                                  ov
                                    ? 'bg-primary/15 text-primary'
                                    : 'bg-muted text-muted-foreground',
                                )}
                              >
                                {kind}: {eff || '—'}
                              </span>
                            )
                          })}
                        </div>
                      </button>
                    )
                  })}
                </div>
              </div>
            ))}
          </CardContent>
        </Card>

        {/* Column 2: Logical Roles */}
        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='flex items-center justify-between text-sm'>
              <span className='flex items-center gap-2'>
                <Layers className='size-4 text-primary' />
                {t('storage.topology.colRoles')}
              </span>
              <Badge variant='secondary' className='text-[11px]'>
                {STORAGE_ROLES.length}
              </Badge>
            </CardTitle>
          </CardHeader>
          <CardContent className='space-y-2.5'>
            {STORAGE_ROLES.map((role) => {
              const targetStoreId = roleToStore.get(role) || ''
              const targetStore = storeById.get(targetStoreId)
              const inheritedDomainsCount = snapshot.domains.filter((dom) =>
                dom.needs.some(
                  (k) => !dom.overridden?.[k] && defaultRoleForKind(dom.defaultRole, k) === role,
                ),
              ).length
              const locked = Boolean(snapshot.roleLocks?.[role])
              const highlighted = isHighlighted('role', role)
              const dimmed = isDimmed('role', role)

              return (
                <button
                  key={role}
                  type='button'
                  onMouseEnter={() => setHovered({ type: 'role', id: role })}
                  onMouseLeave={() => setHovered(null)}
                  onClick={() => togglePin({ type: 'role', id: role })}
                  className={cn(
                    'w-full rounded-lg border p-3 text-left transition-all',
                    highlighted
                      ? 'border-primary bg-primary/5 ring-1 ring-primary'
                      : 'bg-card hover:bg-muted/40',
                    dimmed && 'opacity-35',
                  )}
                  data-testid={`topo-role-${role}`}
                >
                  <div className='flex items-center justify-between gap-2'>
                    <div className='flex items-center gap-1.5'>
                      <StoreKindIcon
                        kind={ROLE_EXPECTED_KIND[role]}
                        className='size-3.5 text-muted-foreground'
                      />
                      <span className='font-mono text-xs font-semibold'>{role}</span>
                      {locked && <Lock className='size-3 text-amber-600' />}
                    </div>
                    <Badge variant='outline' className='text-[10px]'>
                      {t('storage.topology.inheritedCount', { count: inheritedDomainsCount })}
                    </Badge>
                  </div>
                  <div className='mt-2 space-y-1.5 font-mono text-[11px] text-muted-foreground'>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <ArrowRight className='size-3 shrink-0 text-primary' />
                      <span className='truncate font-medium text-foreground'>
                        {targetStoreId || '—'}
                      </span>
                      {targetStore && (
                        <span className='truncate text-[10px] opacity-80'>
                          ({targetStore.driver})
                        </span>
                      )}
                      {(() => {
                        const grp = resolveGroup(targetStoreId)
                        if (!grp.isGroup) return null
                        return (
                          <Badge
                            variant='outline'
                            className='border-primary/40 bg-primary/5 text-[9px] text-primary'
                          >
                            {t('storage.topology.groupBadge')}
                          </Badge>
                        )
                      })()}
                    </div>
                    {(() => {
                      const grp = resolveGroup(targetStoreId)
                      if (!grp.isGroup) return null
                      return (
                        <div className='flex flex-wrap items-center gap-1 pl-4 text-[10px]'>
                          <Badge variant='secondary' className='font-mono text-[9px]'>
                            {t('storage.topology.primaryEdge')}: {grp.primary}
                          </Badge>
                          {grp.replicas.map((r) => (
                            <Badge key={`r-${r}`} variant='outline' className='font-mono text-[9px]'>
                              {t('storage.topology.replicaEdge')}: {r}
                            </Badge>
                          ))}
                          {grp.standby && (
                            <Badge variant='outline' className='font-mono text-[9px]'>
                              {t('storage.topology.standbyEdge')}: {grp.standby}
                            </Badge>
                          )}
                        </div>
                      )
                    })()}
                  </div>
                </button>
              )
            })}
          </CardContent>
        </Card>

        {/* Column 3: Physical Stores */}
        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='flex items-center justify-between text-sm'>
              <span className='flex items-center gap-2'>
                <Server className='size-4 text-primary' />
                {t('storage.topology.colStores')}
              </span>
              <Badge variant='secondary' className='text-[11px]'>
                {snapshot.stores.length}
              </Badge>
            </CardTitle>
          </CardHeader>
          <CardContent className='space-y-2.5'>
            {snapshot.stores.map((store) => {
              const highlighted = isHighlighted('store', store.id)
              const dimmed = isDimmed('store', store.id)
              const boundRolesCount = store.usedByRoles?.length ?? 0
              const boundOwnersCount = store.usedByOwners?.length ?? 0

              return (
                <button
                  key={store.id}
                  type='button'
                  onMouseEnter={() => setHovered({ type: 'store', id: store.id })}
                  onMouseLeave={() => setHovered(null)}
                  onClick={() => togglePin({ type: 'store', id: store.id })}
                  className={cn(
                    'w-full rounded-lg border p-3 text-left transition-all',
                    highlighted
                      ? 'border-primary bg-primary/5 ring-1 ring-primary'
                      : 'bg-card hover:bg-muted/40',
                    dimmed && 'opacity-35',
                  )}
                  data-testid={`topo-store-${store.id}`}
                >
                  <div className='flex items-start justify-between gap-2'>
                    <div className='min-w-0'>
                      <div className='flex items-center gap-1.5'>
                        <span
                          className={cn('size-2 shrink-0 rounded-full', healthDotClass(store.health.state))}
                        />
                        <StoreKindIcon kind={store.kind} className='size-3.5 shrink-0 text-primary' />
                        <span className='truncate font-mono text-xs font-semibold'>
                          {store.id}
                        </span>
                        {store.locked && <Lock className='size-3 shrink-0 text-amber-600' />}
                      </div>
                      {store.label && (
                        <p className='mt-0.5 truncate text-[11px] text-muted-foreground'>
                          {store.label}
                        </p>
                      )}
                    </div>

                    <Badge variant='secondary' className='shrink-0 text-[10px]'>
                      {driverBadgeLabel(store.driver, snapshot.drivers)}
                    </Badge>
                  </div>

                  <div className='mt-2 flex flex-wrap items-center justify-between gap-1.5 text-[10px] text-muted-foreground'>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <span className='font-mono'>
                        {t(`storage.health.${store.health.state}`, {
                          defaultValue: store.health.state,
                        })}
                        {store.health.latencyMs !== undefined && store.health.latencyMs > 0
                          ? ` · ${store.health.latencyMs}ms`
                          : ''}
                      </span>
                      {store.health.engineVersion && (
                        <span className='font-mono opacity-80'>
                          · {store.health.engineVersion}
                        </span>
                      )}
                    </div>

                    <span>
                      {t('storage.topology.storeUsageSummary', {
                        roles: boundRolesCount,
                        domains: boundOwnersCount,
                      })}
                    </span>
                  </div>
                </button>
              )
            })}
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
