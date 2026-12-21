import { useMemo, useState } from 'react'
import {
  AlertTriangle,
  Database,
  Layers,
  Lock,
  RotateCcw,
  Search,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type {
  BindingApplyResult,
  ConsistencyMode,
  DomainBinding,
  RedactedStoreSpec,
  ResolvedDomainView,
  RoleBindings,
  StorageKind,
  StorageRole,
  TopologySnapshot,
} from '@/lib/admin-api'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import {
  CONTROL_PLANE_RESTART_ROLES,
  ROLE_EXPECTED_KIND,
  STORAGE_ROLES,
  computeDomainConsistency,
  countPendingBindingChanges,
  defaultRoleForKind,
  driverBadgeLabel,
  extractInitialBindings,
  getDomainBindingKind,
  getExplicitRoleStoreId,
  getRoleStoreId,
  resolveEffectiveStore,
  setDomainBindingKind,
  setRoleStoreId,
} from './store-utils'
import { SwitchPreviewDialog } from './switch-preview-dialog'

interface BindingsPanelProps {
  snapshot: TopologySnapshot
  onApplied: (result: BindingApplyResult) => void
}

function ConsistencyBadge({
  mode,
  splitPartners,
}: {
  mode: ConsistencyMode
  splitPartners: string[]
}) {
  const { t } = useTranslation()

  if (mode === 'native_acid') {
    return (
      <Badge
        variant='outline'
        className='gap-1 border-emerald-500/40 bg-emerald-500/10 text-[11px] text-emerald-700 dark:text-emerald-300'
      >
        <ShieldCheck className='size-3' />
        {t('storage.consistency.nativeAcid')}
      </Badge>
    )
  }

  if (mode === 'split_saga') {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <Badge
            variant='outline'
            className='cursor-help gap-1 border-amber-500/40 bg-amber-500/10 text-[11px] text-amber-700 dark:text-amber-300'
          >
            <AlertTriangle className='size-3' />
            {t('storage.consistency.splitSaga')}
          </Badge>
        </TooltipTrigger>
        <TooltipContent className='max-w-xs'>
          <p className='font-medium'>{t('storage.consistency.splitSagaTooltip')}</p>
          {splitPartners.length > 0 && (
            <p className='mt-1 font-mono text-[11px]'>
              {t('storage.consistency.splitPartnersList', {
                partners: splitPartners.join(', '),
              })}
            </p>
          )}
        </TooltipContent>
      </Tooltip>
    )
  }

  return (
    <Badge
      variant='outline'
      className='border-slate-400/40 bg-slate-500/10 text-[11px] text-slate-600 dark:text-slate-300'
    >
      {t('storage.consistency.standalone')}
    </Badge>
  )
}

export function BindingsPanel({ snapshot, onApplied }: BindingsPanelProps) {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const canWrite = useAuthStore((s) => s.hasPermission('admin.storage.write'))

  const [draftRoles, setDraftRoles] = useState<RoleBindings>(() => ({ ...snapshot.roles }))
  const [draftBindings, setDraftBindings] = useState<Record<string, DomainBinding>>(() =>
    extractInitialBindings(snapshot),
  )
  const [searchQuery, setSearchQuery] = useState('')
  const [previewOpen, setPreviewOpen] = useState(false)

  const storesByKind = useMemo(() => {
    const map: Record<StorageKind, RedactedStoreSpec[]> = {
      datastore: [],
      cache: [],
      blob: [],
      pubsub: [],
    }
    for (const store of snapshot.stores) {
      map[store.kind].push(store)
    }
    return map
  }, [snapshot.stores])

  const storeById = useMemo(
    () => new Map(snapshot.stores.map((s) => [s.id, s])),
    [snapshot.stores],
  )

  const blobGroupEntries = useMemo(
    () => Object.entries(snapshot.blobGroups ?? {}),
    [snapshot.blobGroups],
  )
  const datastoreGroupEntries = useMemo(
    () => Object.entries(snapshot.datastoreGroups ?? {}),
    [snapshot.datastoreGroups],
  )
  const blobGroupMap = snapshot.blobGroups ?? {}
  const datastoreGroupMap = snapshot.datastoreGroups ?? {}

  const renderBindingOptions = (
    kind: StorageKind,
    compatibleStores: RedactedStoreSpec[],
    allowGroups: boolean,
  ) => {
    const groups =
      !allowGroups
        ? []
        : kind === 'blob'
          ? blobGroupEntries
          : kind === 'datastore'
            ? datastoreGroupEntries
            : []
    if (groups.length === 0) {
      return compatibleStores.map((st) => (
        <option key={st.id} value={st.id}>
          {st.id} ({driverBadgeLabel(st.driver, snapshot.drivers)})
        </option>
      ))
    }
    const groupLabel =
      kind === 'blob'
        ? t('storage.bindings.blobGroupsGroup')
        : t('storage.bindings.datastoreGroupsGroup')
    return (
      <>
        <optgroup label={t('storage.bindings.physicalStoresGroup')}>
          {compatibleStores.map((st) => (
            <option key={st.id} value={st.id}>
              {st.id} ({driverBadgeLabel(st.driver, snapshot.drivers)})
            </option>
          ))}
        </optgroup>
        <optgroup label={groupLabel}>
          {groups.map(([gid, spec]) => (
            <option key={gid} value={gid}>
              {gid} (primary: {spec.primaryStoreId})
            </option>
          ))}
        </optgroup>
      </>
    )
  }

  const pendingCount = useMemo(
    () => countPendingBindingChanges(snapshot, draftRoles, draftBindings),
    [snapshot, draftRoles, draftBindings],
  )

  const groupedDomains = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    const filtered = q
      ? snapshot.domains.filter(
          (d) =>
            d.ownerId.toLowerCase().includes(q) ||
            d.group.toLowerCase().includes(q) ||
            (d.collections ?? []).some((c) => c.toLowerCase().includes(q)),
        )
      : snapshot.domains

    const groupOrder: string[] = []
    const buckets = new Map<string, ResolvedDomainView[]>()
    for (const dom of filtered) {
      const grp = dom.group || 'other'
      const list = buckets.get(grp)
      if (list) {
        list.push(dom)
      } else {
        groupOrder.push(grp)
        buckets.set(grp, [dom])
      }
    }
    return groupOrder.map((group) => ({
      group,
      domains: buckets.get(group) ?? [],
    }))
  }, [snapshot.domains, searchQuery])

  const handleReset = () => {
    setDraftRoles({ ...snapshot.roles })
    setDraftBindings(extractInitialBindings(snapshot))
  }

  const handleOpenPreview = () => {
    if (!bearerToken.trim()) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setPreviewOpen(true)
  }

  const handleRoleChange = (role: StorageRole, storeId: string) => {
    setDraftRoles((prev) => setRoleStoreId(prev, role, storeId))
  }

  const handleDomainOverrideChange = (
    ownerId: string,
    kind: StorageKind,
    storeId: string,
  ) => {
    setDraftBindings((prev) => setDomainBindingKind(prev, ownerId, kind, storeId))
  }

  return (
    <div className='space-y-6 pb-20'>
      {/* Section A: Global Default Role Bindings */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Layers className='size-4 text-primary' />
            <span>{t('storage.bindings.rolesTitle')}</span>
          </CardTitle>
          <CardDescription>{t('storage.bindings.rolesDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          <div className='grid gap-3 md:grid-cols-2 xl:grid-cols-3'>
            {STORAGE_ROLES.map((role) => {
              const expectedKind = ROLE_EXPECTED_KIND[role]
              const compatibleStores = storesByKind[expectedKind]
              const locked = Boolean(snapshot.roleLocks?.[role])
              const requiresRestart = CONTROL_PLANE_RESTART_ROLES.has(role)
              const currentExplicit = getExplicitRoleStoreId(draftRoles, role)
              const initialExplicit = getExplicitRoleStoreId(snapshot.roles, role)
              const isDirty = currentExplicit !== initialExplicit
              const dataFallbackId = getRoleStoreId(draftRoles, 'data')

              return (
                <div
                  key={role}
                  className={cn(
                    'flex flex-col justify-between gap-2.5 rounded-lg border p-3.5 transition-colors',
                    isDirty && 'border-primary bg-primary/5',
                    locked && 'border-amber-500/30 bg-amber-500/5',
                  )}
                  data-testid={`role-binding-${role}`}
                >
                  <div className='space-y-1'>
                    <div className='flex flex-wrap items-center justify-between gap-1.5'>
                      <div className='flex items-center gap-1.5'>
                        <span className='font-mono text-sm font-semibold'>{role}</span>
                        <Badge variant='outline' className='text-[10px]'>
                          {t(`storage.kinds.${expectedKind}`)}
                        </Badge>
                      </div>

                      <div className='flex items-center gap-1'>
                        {requiresRestart && (
                          <Badge
                            variant='outline'
                            className='border-amber-500/40 bg-amber-500/10 text-[10px] text-amber-700 dark:text-amber-300'
                          >
                            {t('storage.bindings.restartNoticeBadge')}
                          </Badge>
                        )}
                        {locked && (
                          <Badge
                            variant='outline'
                            className='gap-1 border-amber-500/40 bg-amber-500/10 text-[10px] text-amber-700 dark:text-amber-300'
                            data-testid={`role-locked-${role}`}
                          >
                            <Lock className='size-2.5' />
                            {t('storage.lockedBadge')}
                          </Badge>
                        )}
                      </div>
                    </div>
                    <p className='text-xs text-muted-foreground'>
                      {t(`storage.roles.${role}`)}
                    </p>
                  </div>

                  <div className='space-y-1.5'>
                    <select
                      aria-label={t('storage.bindings.roleSelectAria', { role })}
                      value={currentExplicit}
                      disabled={locked || !canWrite}
                      onChange={(e) => handleRoleChange(role, e.target.value)}
                      className='h-9 w-full rounded-md border border-input bg-background px-2.5 font-mono text-xs disabled:opacity-60'
                      data-testid={`role-select-${role}`}
                    >
                      {role === 'jobs' && (
                        <option value=''>
                          {t('storage.bindings.fallbackToData', {
                            store: dataFallbackId || 'data',
                          })}
                        </option>
                      )}
                      {renderBindingOptions(expectedKind, compatibleStores, role !== 'config')}
                    </select>
                    {requiresRestart && (
                      <p className='text-[11px] text-amber-700 dark:text-amber-300'>
                        {t('storage.bindings.controlPlaneRestartHint')}
                      </p>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        </CardContent>
      </Card>

      {/* Section B: Per-Domain / Plugin Override Matrix */}
      <Card>
        <CardHeader className='flex flex-col gap-3 pb-3 sm:flex-row sm:items-center sm:justify-between'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <SlidersHorizontal className='size-4 text-primary' />
              <span>{t('storage.bindings.domainsTitle')}</span>
            </CardTitle>
            <CardDescription>{t('storage.bindings.domainsDesc')}</CardDescription>
          </div>
          <div className='relative w-full sm:w-64'>
            <Search className='pointer-events-none absolute top-2.5 left-2.5 size-4 text-muted-foreground' />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={t('storage.bindings.searchDomainsPlaceholder')}
              className='h-9 pl-8 text-xs'
              data-testid='domain-search-input'
            />
          </div>
        </CardHeader>

        <CardContent className='space-y-5'>
          {groupedDomains.length === 0 ? (
            <p className='py-8 text-center text-sm text-muted-foreground'>
              {t('common.empty')}
            </p>
          ) : (
            groupedDomains.map(({ group, domains }) => (
              <div key={group} className='space-y-2'>
                <div className='flex items-center gap-2'>
                  <Badge variant='secondary' className='text-xs font-semibold'>
                    {t(`storage.domainGroups.${group}`, { defaultValue: group })}
                  </Badge>
                  <span className='text-xs text-muted-foreground'>
                    {t('storage.bindings.domainGroupCount', { count: domains.length })}
                  </span>
                </div>

                <div className='overflow-x-auto rounded-lg border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className='min-w-[200px]'>
                          {t('storage.bindings.domainCol')}
                        </TableHead>
                        <TableHead className='min-w-[180px]'>
                          {t('storage.bindings.collectionsCol')}
                        </TableHead>
                        <TableHead className='min-w-[180px]'>
                          {t('storage.bindings.effectiveCol')}
                        </TableHead>
                        <TableHead className='min-w-[130px]'>
                          {t('storage.bindings.consistencyCol')}
                        </TableHead>
                        <TableHead className='min-w-[260px]'>
                          {t('storage.bindings.overrideCol')}
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {domains.map((domain) => {
                        const consistency = computeDomainConsistency(
                          snapshot.domains,
                          draftRoles,
                          draftBindings,
                          domain,
                        )
                        const collections = domain.collections ?? []

                        return (
                          <TableRow
                            key={domain.ownerId}
                            className={cn(domain.locked && 'bg-amber-500/5')}
                            data-testid={`domain-row-${domain.ownerId}`}
                          >
                            <TableCell className='align-top'>
                              <div className='space-y-1'>
                                <div className='flex flex-wrap items-center gap-1.5'>
                                  <span className='font-mono text-xs font-semibold'>
                                    {domain.ownerId}
                                  </span>
                                  {domain.locked && (
                                    <Badge
                                      variant='outline'
                                      className='gap-1 border-amber-500/40 bg-amber-500/10 text-[10px] text-amber-700 dark:text-amber-300'
                                      data-testid={`domain-locked-${domain.ownerId}`}
                                    >
                                      <Lock className='size-2.5' />
                                      {t('storage.lockedBadge')}
                                    </Badge>
                                  )}
                                </div>
                                <p className='text-[11px] text-muted-foreground'>
                                  {t('storage.bindings.defaultRoleMeta', {
                                    role: domain.defaultRole,
                                  })}
                                </p>
                              </div>
                            </TableCell>

                            <TableCell className='align-top'>
                              {collections.length > 0 ? (
                                <div className='flex flex-wrap gap-1'>
                                  {collections.map((col) => (
                                    <Badge
                                      key={col}
                                      variant='outline'
                                      className='font-mono text-[10px]'
                                    >
                                      {col}
                                    </Badge>
                                  ))}
                                </div>
                              ) : (
                                <span className='text-xs text-muted-foreground'>—</span>
                              )}
                            </TableCell>

                            <TableCell className='align-top'>
                              <div className='space-y-1.5'>
                                {domain.needs.map((kind) => {
                                  const resolved = resolveEffectiveStore(
                                    draftRoles,
                                    draftBindings,
                                    domain.ownerId,
                                    domain.defaultRole,
                                    kind,
                                  )
                                  const st = storeById.get(resolved.storeId)
                                  const groupPrimary = !st
                                    ? (kind === 'blob'
                                        ? blobGroupMap[resolved.storeId]?.primaryStoreId
                                        : kind === 'datastore'
                                          ? datastoreGroupMap[resolved.storeId]?.primaryStoreId
                                          : undefined)
                                    : undefined

                                  return (
                                    <div
                                      key={kind}
                                      className='flex flex-wrap items-center gap-1.5 text-xs'
                                    >
                                      <Badge variant='outline' className='text-[10px]'>
                                        {t(`storage.kinds.${kind}`)}
                                      </Badge>
                                      <span className='font-mono text-[11px] font-medium'>
                                        {resolved.storeId || '—'}
                                      </span>
                                      {st && (
                                        <span className='text-[10px] text-muted-foreground'>
                                          ({st.driver})
                                        </span>
                                      )}
                                      {groupPrimary && (
                                        <Badge
                                          variant='outline'
                                          className='border-primary/40 bg-primary/5 text-[10px] text-primary'
                                        >
                                          {t('storage.topology.groupBadge')} → {groupPrimary}
                                        </Badge>
                                      )}
                                      {resolved.overridden ? (
                                        <Badge
                                          variant='default'
                                          className='text-[10px]'
                                          data-testid={`domain-override-badge-${domain.ownerId}-${kind}`}
                                        >
                                          {t('storage.bindings.overrideBadge')}
                                        </Badge>
                                      ) : (
                                        <Badge variant='secondary' className='text-[10px]'>
                                          {t('storage.bindings.inheritedBadge', {
                                            role: resolved.inheritedRole,
                                          })}
                                        </Badge>
                                      )}
                                    </div>
                                  )
                                })}
                              </div>
                            </TableCell>

                            <TableCell className='align-top'>
                              <ConsistencyBadge
                                mode={consistency.mode}
                                splitPartners={consistency.splitPartners}
                              />
                            </TableCell>

                            <TableCell className='align-top'>
                              <div className='space-y-2'>
                                {domain.needs.map((kind) => {
                                  const overrideValue = getDomainBindingKind(
                                    draftBindings[domain.ownerId],
                                    kind,
                                  )
                                  const inheritedRole = defaultRoleForKind(
                                    domain.defaultRole,
                                    kind,
                                  )
                                  const inheritedStoreId = getRoleStoreId(
                                    draftRoles,
                                    inheritedRole,
                                  )
                                  const compatibleStores = storesByKind[kind]

                                  return (
                                    <div
                                      key={kind}
                                      className='flex items-center gap-2'
                                    >
                                      {domain.needs.length > 1 && (
                                        <span className='w-16 shrink-0 text-[11px] text-muted-foreground'>
                                          {t(`storage.kinds.${kind}`)}
                                        </span>
                                      )}
                                      <select
                                        aria-label={t('storage.bindings.overrideSelectAria', {
                                          owner: domain.ownerId,
                                          kind,
                                        })}
                                        value={overrideValue}
                                        disabled={domain.locked || !canWrite}
                                        onChange={(e) =>
                                          handleDomainOverrideChange(
                                            domain.ownerId,
                                            kind,
                                            e.target.value,
                                          )
                                        }
                                        className='h-8 w-full rounded-md border border-input bg-background px-2 font-mono text-xs disabled:opacity-60'
                                        data-testid={`domain-select-${domain.ownerId}-${kind}`}
                                      >
                                        <option value=''>
                                          {t('storage.bindings.inheritDefaultOption', {
                                            role: inheritedRole,
                                            store: inheritedStoreId || '—',
                                          })}
                                        </option>
                                        {renderBindingOptions(kind, compatibleStores, true)}
                                      </select>
                                    </div>
                                  )
                                })}
                              </div>
                            </TableCell>
                          </TableRow>
                        )
                      })}
                    </TableBody>
                  </Table>
                </div>
              </div>
            ))
          )}
        </CardContent>
      </Card>

      {/* Sticky Save Bar */}
      {canWrite && pendingCount > 0 && (
        <div
          className='sticky bottom-4 z-20 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-primary/40 bg-background/95 px-4 py-3 shadow-lg backdrop-blur supports-[backdrop-filter]:bg-background/85'
          data-testid='bindings-sticky-bar'
        >
          <div className='flex items-center gap-2.5 text-sm'>
            <Database className='size-4 text-primary' />
            <span className='font-medium'>
              {t('storage.bindings.pendingChanges', { count: pendingCount })}
            </span>
          </div>

          <div className='flex items-center gap-2'>
            <Button
              type='button'
              size='sm'
              variant='outline'
              onClick={handleReset}
              data-testid='bindings-reset-btn'
            >
              <RotateCcw className='mr-1.5 size-3.5' />
              {t('storage.bindings.resetBtn')}
            </Button>
            <Button
              type='button'
              size='sm'
              onClick={handleOpenPreview}
              data-testid='bindings-preview-btn'
            >
              <Sparkles className='mr-1.5 size-3.5' />
              {t('storage.bindings.previewApplyBtn')}
            </Button>
          </div>
        </div>
      )}

      <SwitchPreviewDialog
        open={previewOpen}
        roles={draftRoles}
        bindings={draftBindings}
        onOpenChange={setPreviewOpen}
        onApplied={(result) => {
          setDraftRoles({ ...result.topology.roles })
          setDraftBindings(extractInitialBindings(result.topology))
          onApplied(result)
        }}
      />
    </div>
  )
}
