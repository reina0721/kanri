import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ClipboardList,
  FileText,
  Folder,
  Globe,
  Link2,
  Loader2,
  Lock,
  RefreshCw,
  ShieldAlert,
  ShieldOff,
  Unlock,
  Users,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { KanriAdminError, parseAdminError } from '@/lib/api-client'
import {
  fetchAdminSpaceOptions,
  fetchAdminUserOptions,
} from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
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
import { QueryErrorTableRow } from '@/components/query-error-state'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { FormsGovernanceTab } from './forms-governance-tab'

function shareStatus(item: adminAPI.AdminShareItem): 'active' | 'revoked' | 'expired' {
  if (item.revokedAt) return 'revoked'
  if (item.expiresAt && new Date(item.expiresAt).getTime() < Date.now()) return 'expired'
  return item.active ? 'active' : 'revoked'
}

export interface SharesSearchState {
  tab?: 'shares' | 'forms'
  status?: 'active' | 'expired' | 'revoked' | 'all'
  accessScope?: '' | 'public' | 'internal'
  spaceId?: string
  q?: string
  formStatus?: 'all' | adminAPI.AdminFormStatus
  formScope?: '' | adminAPI.AdminFormAccessScope
  formSpaceId?: string
  formQ?: string
}

interface SharesPageProps {
  initialSearch?: SharesSearchState
  onSearchChange?: (next: SharesSearchState, options?: { replace?: boolean }) => void
}

function serializeSharesSearch(s?: SharesSearchState): string {
  return JSON.stringify({
    tab: s?.tab ?? '',
    status: s?.status ?? '',
    accessScope: s?.accessScope ?? '',
    spaceId: s?.spaceId ?? '',
    q: s?.q ?? '',
    formStatus: s?.formStatus ?? '',
    formScope: s?.formScope ?? '',
    formSpaceId: s?.formSpaceId ?? '',
    formQ: s?.formQ ?? '',
  })
}

export function SharesPage({ initialSearch, onSearchChange }: SharesPageProps = {}) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const canReadShares = useAuthStore((s) =>
    s.hasPermission('admin.spaces.read', 'admin.spaces.write'),
  )
  const canReadForms = useAuthStore((s) =>
    s.hasPermission('admin.shares.read', 'admin.shares.write'),
  )
  const canWrite = useAuthStore((s) => s.hasPermission('admin.spaces.write'))
  const canReadUsers = useAuthStore((s) =>
    s.hasPermission('admin.users.read', 'admin.users.write'),
  )

  const defaultTab: 'shares' | 'forms' = !canReadShares && canReadForms ? 'forms' : 'shares'
  const resolveTab = (requested?: 'shares' | 'forms'): 'shares' | 'forms' => {
    if (requested === 'forms' || requested === 'shares') return requested
    return defaultTab
  }

  // Active Hub Tab
  const [activeTab, setActiveTab] = useState<'shares' | 'forms'>(() =>
    resolveTab(initialSearch?.tab),
  )

  // Share Filters
  const [spaceId, setSpaceId] = useState(initialSearch?.spaceId ?? '')
  const [spaceLabel, setSpaceLabel] = useState('')
  const [creatorId, setCreatorId] = useState('')
  const [creatorLabel, setCreatorLabel] = useState('')
  const [cachedUserLabels, setCachedUserLabels] = useState<Record<string, string>>({})
  const [accessScope, setAccessScope] = useState<'' | 'public' | 'internal'>(
    initialSearch?.accessScope ?? '',
  )
  const [passwordFilter, setPasswordFilter] = useState<'all' | 'yes' | 'no'>('all')
  const [status, setStatus] = useState<'active' | 'expired' | 'revoked' | 'all'>(
    initialSearch?.status ?? 'active',
  )
  const [minViews, setMinViews] = useState('')
  const [search, setSearch] = useState(initialSearch?.q ?? '')
  const debouncedSearch = useDebouncedValue(search.trim(), 300)
  const [page, setPage] = useState(1)

  // Form Filters (URL-synced)
  const [formSpaceId, setFormSpaceId] = useState(initialSearch?.formSpaceId ?? '')
  const [formSpaceLabel, setFormSpaceLabel] = useState('')
  const [formStatus, setFormStatus] = useState<'all' | adminAPI.AdminFormStatus>(
    initialSearch?.formStatus ?? 'all',
  )
  const [formScope, setFormScope] = useState<'' | adminAPI.AdminFormAccessScope>(
    initialSearch?.formScope ?? '',
  )
  const [formSearch, setFormSearch] = useState(initialSearch?.formQ ?? '')
  const debouncedFormSearch = useDebouncedValue(formSearch.trim(), 300)

  // Sync URL search params (e.g. browser back/forward popstate or external links) back into local state
  const incomingSearchKey = serializeSharesSearch(initialSearch)
  const [prevIncomingSearchKey, setPrevIncomingSearchKey] = useState(incomingSearchKey)
  if (prevIncomingSearchKey !== incomingSearchKey) {
    setPrevIncomingSearchKey(incomingSearchKey)
    const nextTab = resolveTab(initialSearch?.tab)
    setActiveTab(nextTab)
    setStatus(initialSearch?.status ?? 'active')
    setAccessScope(initialSearch?.accessScope ?? '')
    setSpaceId(initialSearch?.spaceId ?? '')
    if (!initialSearch?.spaceId) setSpaceLabel('')
    setSearch(initialSearch?.q ?? '')
    setFormStatus(initialSearch?.formStatus ?? 'all')
    setFormScope(initialSearch?.formScope ?? '')
    setFormSpaceId(initialSearch?.formSpaceId ?? '')
    if (!initialSearch?.formSpaceId) setFormSpaceLabel('')
    setFormSearch(initialSearch?.formQ ?? '')
    setPage(1)
  }

  const buildSearchState = (overrideTab?: 'shares' | 'forms'): SharesSearchState => {
    const resolvedTab = overrideTab ?? activeTab
    return {
      tab: resolvedTab === defaultTab ? undefined : resolvedTab,
      status: status === 'active' ? undefined : status,
      accessScope: accessScope || undefined,
      spaceId: spaceId || undefined,
      q: debouncedSearch || undefined,
      formStatus: formStatus === 'all' ? undefined : formStatus,
      formScope: formScope || undefined,
      formSpaceId: formSpaceId || undefined,
      formQ: debouncedFormSearch || undefined,
    }
  }

  useEffect(() => {
    if (!onSearchChange) return
    // Wait until debounced inputs settle so popstate or mid-typing does not emit stale values
    if (debouncedSearch !== search.trim() || debouncedFormSearch !== formSearch.trim()) {
      return
    }
    const next: SharesSearchState = {
      tab: activeTab === defaultTab ? undefined : activeTab,
      status: status === 'active' ? undefined : status,
      accessScope: accessScope || undefined,
      spaceId: spaceId || undefined,
      q: debouncedSearch || undefined,
      formStatus: formStatus === 'all' ? undefined : formStatus,
      formScope: formScope || undefined,
      formSpaceId: formSpaceId || undefined,
      formQ: debouncedFormSearch || undefined,
    }
    if (serializeSharesSearch(next) === incomingSearchKey) return
    onSearchChange(next, { replace: true })
  }, [
    activeTab,
    defaultTab,
    status,
    accessScope,
    spaceId,
    search,
    debouncedSearch,
    formStatus,
    formScope,
    formSpaceId,
    formSearch,
    debouncedFormSearch,
    incomingSearchKey,
    onSearchChange,
  ])

  const handleTabChange = (nextTab: 'shares' | 'forms') => {
    setActiveTab(nextTab)
    if (nextTab !== 'shares') {
      setSelectedIds([])
    }
    if (onSearchChange) {
      const nextSearch = buildSearchState(nextTab)
      if (serializeSharesSearch(nextSearch) !== incomingSearchKey) {
        onSearchChange(nextSearch, { replace: false })
      }
    }
  }

  // Selection & confirmations
  const [selectedIds, setSelectedIds] = useState<string[]>([])
  const [singleRevokeTarget, setSingleRevokeTarget] = useState<adminAPI.AdminShareItem | null>(null)
  const [bulkRevokeOpen, setBulkRevokeOpen] = useState(false)

  const usersLookupQ = useQuery({
    queryKey: ['admin-users-picker-cache', 'shares'],
    queryFn: () => fetchAdminUserOptions({ q: '', page: 1, pageSize: 50 }),
    enabled: activeTab === 'shares' && canReadShares && canReadUsers,
    staleTime: 60_000,
  })

  const userNameById = useMemo(() => {
    const map: Record<string, string> = { ...cachedUserLabels }
    for (const opt of usersLookupQ.data?.items ?? []) {
      map[opt.value] = opt.label
    }
    return map
  }, [usersLookupQ.data, cachedUserLabels])

  const parsedMinViews = minViews.trim() ? Math.max(0, Number(minViews) || 0) : undefined
  const hasPasswordParam =
    passwordFilter === 'yes' ? true : passwordFilter === 'no' ? false : undefined

  const sharesQ = useQuery({
    queryKey: [
      'admin-shares',
      spaceId,
      creatorId,
      accessScope,
      hasPasswordParam,
      status,
      parsedMinViews,
      debouncedSearch,
      page,
    ],
    queryFn: () =>
      adminAPI.listAdminShares({
        spaceId: spaceId || undefined,
        createdBy: creatorId || undefined,
        accessScope: accessScope || undefined,
        hasPassword: hasPasswordParam,
        status,
        minViews: parsedMinViews,
        q: debouncedSearch || undefined,
        page,
        pageSize: 25,
      }),
    enabled: activeTab === 'shares' && canReadShares,
    placeholderData: keepPreviousData,
  })

  const isSharesForbiddenError =
    sharesQ.error instanceof KanriAdminError && sharesQ.error.status === 403

  const items = useMemo(() => sharesQ.data?.items ?? [], [sharesQ.data])
  const pageMeta = sharesQ.data?.page
  const total = pageMeta?.total ?? items.length
  const hasMore = Boolean(pageMeta?.hasMore)

  const selectableIds = useMemo(
    () => items.filter((it) => shareStatus(it) === 'active').map((it) => it.shareId),
    [items],
  )

  const visibleSelectedIds = useMemo(
    () => selectedIds.filter((id) => selectableIds.includes(id)),
    [selectedIds, selectableIds],
  )

  const allSelected =
    selectableIds.length > 0 && selectableIds.every((id) => visibleSelectedIds.includes(id))

  const toggleSelectAll = (checked: boolean) => {
    setSelectedIds(checked ? [...selectableIds] : [])
  }

  const toggleSelectOne = (shareId: string, checked: boolean) => {
    setSelectedIds((prev) =>
      checked
        ? prev.includes(shareId)
          ? prev
          : [...prev, shareId]
        : prev.filter((x) => x !== shareId),
    )
  }

  const singleRevokeMut = useMutation({
    mutationFn: (shareId: string) => adminAPI.revokeAdminShare(shareId),
    onSuccess: () => {
      toast.success(t('shares.revokedToast'))
      setSingleRevokeTarget(null)
      setSelectedIds([])
      void qc.invalidateQueries({ queryKey: ['admin-shares'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const bulkRevokeMut = useMutation({
    mutationFn: (ids: string[]) => adminAPI.bulkRevokeAdminShares(ids),
    onSuccess: (res) => {
      toast.success(t('shares.bulkRevokedToast', { count: res.revokedCount }))
      setBulkRevokeOpen(false)
      setSelectedIds([])
      void qc.invalidateQueries({ queryKey: ['admin-shares'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const hasActiveShareFilters = Boolean(
    spaceId ||
      creatorId ||
      accessScope ||
      passwordFilter !== 'all' ||
      status !== 'active' ||
      minViews.trim() ||
      debouncedSearch,
  )

  const resetFilters = () => {
    setSpaceId('')
    setSpaceLabel('')
    setCreatorId('')
    setCreatorLabel('')
    setAccessScope('')
    setPasswordFilter('all')
    setStatus('active')
    setMinViews('')
    setSearch('')
    setPage(1)
    setSelectedIds([])
  }

  const resetFormFilters = () => {
    setFormSpaceId('')
    setFormSpaceLabel('')
    setFormStatus('all')
    setFormScope('')
    setFormSearch('')
  }

  const handleRefresh = () => {
    if (activeTab === 'forms') {
      void qc.invalidateQueries({ queryKey: ['admin-forms'] })
    } else if (canReadShares) {
      void sharesQ.refetch()
    }
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6 pb-20' data-testid='shares-page'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='flex items-center gap-2 text-2xl font-bold tracking-tight'>
              <Link2 className='size-6 text-primary' />
              <span>{t('shares.title')}</span>
            </h1>
            <p className='text-sm text-muted-foreground'>{t('shares.subtitle')}</p>
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={handleRefresh}
            data-testid='shares-refresh-btn'
          >
            <RefreshCw className='mr-1.5 size-3.5' />
            {t('common.refresh')}
          </Button>
        </div>

        <Tabs
          value={activeTab}
          onValueChange={(next) => {
            handleTabChange(next === 'forms' ? 'forms' : 'shares')
          }}
          className='space-y-4'
        >
          <TabsList>
            <TabsTrigger value='shares' data-testid='shares-tab-links'>
              <Link2 className='size-3.5' />
              <span>{t('shares.tabs.links')}</span>
            </TabsTrigger>
            <TabsTrigger value='forms' data-testid='shares-tab-forms'>
              <ClipboardList className='size-3.5' />
              <span>{t('shares.tabs.forms')}</span>
            </TabsTrigger>
          </TabsList>

          <TabsContent value='shares' className='space-y-6'>
            {!canReadShares || isSharesForbiddenError ? (
              <Card data-testid='shares-permission-denied'>
                <CardContent className='flex flex-col items-center justify-center gap-2 py-12 text-center'>
                  <ShieldAlert className='size-8 text-muted-foreground' />
                  <p className='text-sm font-medium'>{t('errors.forbiddenTitle')}</p>
                  <p className='max-w-md text-xs text-muted-foreground'>
                    {t('errors.forbiddenDesc')}
                  </p>
                  {canReadForms && (
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      className='mt-2'
                      onClick={() => handleTabChange('forms')}
                      data-testid='shares-switch-to-forms-btn'
                    >
                      <ClipboardList className='mr-1.5 size-3.5' />
                      {t('shares.tabs.forms')}
                    </Button>
                  )}
                </CardContent>
              </Card>
            ) : (
              <>
            {/* Filter Bar */}
            <Card>
              <CardHeader className='pb-3'>
                <CardTitle className='text-base'>{t('shares.filtersTitle')}</CardTitle>
                <CardDescription className='text-xs'>{t('shares.filtersDesc')}</CardDescription>
              </CardHeader>
              <CardContent>
                <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('shares.filterSpace')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='shares-space'
                      fetchPage={fetchAdminSpaceOptions}
                      value={spaceId}
                      selectedLabel={spaceLabel}
                      onChange={(val, opt) => {
                        setSpaceId(val)
                        setSpaceLabel(opt?.label ?? '')
                        setPage(1)
                      }}
                      placeholder={t('shares.allSpaces')}
                      searchPlaceholder={t('combobox.searchSpaces')}
                      testId='shares-space-filter'
                    />
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('shares.filterCreator')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='shares-creator'
                      fetchPage={fetchAdminUserOptions}
                      value={creatorId}
                      selectedLabel={creatorLabel}
                      onChange={(val, opt) => {
                        setCreatorId(val)
                        setCreatorLabel(opt?.label ?? '')
                        if (val && opt?.label) {
                          setCachedUserLabels((prev) => ({ ...prev, [val]: opt.label }))
                        }
                        setPage(1)
                      }}
                      placeholder={t('shares.allCreators')}
                      searchPlaceholder={t('combobox.searchUsers')}
                      testId='shares-creator-filter'
                    />
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('shares.filterScope')}</Label>
                    <select
                      value={accessScope}
                      onChange={(e) => {
                        setAccessScope(e.target.value as '' | 'public' | 'internal')
                        setPage(1)
                      }}
                      className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='shares-scope-filter'
                    >
                      <option value=''>{t('shares.scopeAll')}</option>
                      <option value='public'>{t('shares.scopePublic')}</option>
                      <option value='internal'>{t('shares.scopeInternal')}</option>
                    </select>
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('shares.filterPassword')}</Label>
                    <select
                      value={passwordFilter}
                      onChange={(e) => {
                        setPasswordFilter(e.target.value as 'all' | 'yes' | 'no')
                        setPage(1)
                      }}
                      className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='shares-password-filter'
                    >
                      <option value='all'>{t('shares.passwordAll')}</option>
                      <option value='yes'>{t('shares.passwordYes')}</option>
                      <option value='no'>{t('shares.passwordNo')}</option>
                    </select>
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('common.status')}</Label>
                    <select
                      value={status}
                      onChange={(e) => {
                        setStatus(e.target.value as 'active' | 'expired' | 'revoked' | 'all')
                        setPage(1)
                        setSelectedIds([])
                      }}
                      className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='shares-status-filter'
                    >
                      <option value='active'>{t('shares.statusActive')}</option>
                      <option value='expired'>{t('shares.statusExpired')}</option>
                      <option value='revoked'>{t('shares.statusRevoked')}</option>
                      <option value='all'>{t('shares.statusAll')}</option>
                    </select>
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('shares.filterMinViews')}</Label>
                    <Input
                      type='number'
                      min={0}
                      value={minViews}
                      onChange={(e) => {
                        setMinViews(e.target.value)
                        setPage(1)
                      }}
                      placeholder='0'
                      className='h-9 font-mono text-sm tabular-nums'
                      data-testid='shares-minviews-filter'
                    />
                  </div>

                  <div className='space-y-1 sm:col-span-2'>
                    <Label className='text-xs'>{t('common.search')}</Label>
                    <div className='flex gap-2'>
                      <Input
                        value={search}
                        onChange={(e) => {
                          setSearch(e.target.value)
                          setPage(1)
                        }}
                        placeholder={t('shares.searchPlaceholder')}
                        className='h-9 flex-1'
                        data-testid='shares-search-input'
                      />
                      <Button type='button' size='sm' variant='ghost' onClick={resetFilters}>
                        {t('shares.resetFilters')}
                      </Button>
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>

            {/* Share Governance Table */}
            <Card>
              <CardContent className='pt-6'>
                <div className='rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        {canWrite && (
                          <TableHead className='w-10'>
                            <Checkbox
                              checked={allSelected}
                              onCheckedChange={(checked) => toggleSelectAll(Boolean(checked))}
                              disabled={selectableIds.length === 0}
                              aria-label={t('shares.selectAll')}
                              data-testid='shares-select-all'
                            />
                          </TableHead>
                        )}
                        <TableHead>{t('shares.colResource')}</TableHead>
                        <TableHead>{t('shares.colScopeMode')}</TableHead>
                        <TableHead>{t('shares.colPassword')}</TableHead>
                        <TableHead>{t('shares.colViews')}</TableHead>
                        <TableHead>{t('shares.colExpiry')}</TableHead>
                        <TableHead>{t('shares.colCreator')}</TableHead>
                        <TableHead>{t('common.status')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody
                      className={cn(
                        'transition-opacity duration-150',
                        sharesQ.isFetching && !sharesQ.isLoading && 'opacity-70',
                      )}
                    >
                      {sharesQ.isLoading ? (
                        <TableRow>
                          <TableCell
                            colSpan={canWrite ? 9 : 8}
                            className='py-8 text-center text-sm text-muted-foreground'
                          >
                            <Loader2 className='mx-auto size-5 animate-spin' />
                          </TableCell>
                        </TableRow>
                      ) : sharesQ.isError ? (
                        <QueryErrorTableRow
                          colSpan={canWrite ? 9 : 8}
                          error={sharesQ.error}
                          onRetry={() => void sharesQ.refetch()}
                          isRetrying={sharesQ.isFetching}
                          testId='shares-error-row'
                        />
                      ) : items.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={canWrite ? 9 : 8}
                            className='py-8 text-center text-sm text-muted-foreground'
                          >
                            <div className='flex flex-col items-center gap-2'>
                              <span>
                                {hasActiveShareFilters
                                  ? t('shares.emptyFiltered')
                                  : t('shares.empty')}
                              </span>
                              {hasActiveShareFilters && (
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='outline'
                                  onClick={resetFilters}
                                >
                                  {t('shares.resetFilters')}
                                </Button>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      ) : (
                        items.map((item) => {
                          const st = shareStatus(item)
                          const isActive = st === 'active'
                          const isSelected = visibleSelectedIds.includes(item.shareId)
                          const creatorDisplay =
                            userNameById[item.createdBy] ||
                            item.createdBy ||
                            t('shares.unknownCreator')
                          return (
                            <TableRow key={item.shareId} data-testid={`share-row-${item.shareId}`}>
                              {canWrite && (
                                <TableCell>
                                  <Checkbox
                                    checked={isSelected}
                                    disabled={!isActive}
                                    onCheckedChange={(checked) =>
                                      toggleSelectOne(item.shareId, Boolean(checked))
                                    }
                                    aria-label={item.nodeName || item.shareId}
                                    data-testid={`share-select-${item.shareId}`}
                                  />
                                </TableCell>
                              )}
                              <TableCell>
                                <div className='flex items-center gap-1.5 font-medium'>
                                  {item.nodeKind === 'folder' ? (
                                    <Folder className='size-3.5 shrink-0 text-amber-600' />
                                  ) : (
                                    <FileText className='size-3.5 shrink-0 text-muted-foreground' />
                                  )}
                                  <span className='max-w-52 truncate'>
                                    {item.nodeName || t('shares.unnamedResource')}
                                  </span>
                                </div>
                                <div className='text-xs text-muted-foreground'>
                                  {item.spaceName || t('shares.unknownSpace')}
                                </div>
                              </TableCell>
                              <TableCell>
                                <div className='flex flex-wrap items-center gap-1'>
                                  <Badge
                                    variant={
                                      item.accessScope === 'public' ? 'destructive' : 'secondary'
                                    }
                                    className='gap-1 text-[10px]'
                                  >
                                    {item.accessScope === 'public' ? (
                                      <Globe className='size-3' />
                                    ) : (
                                      <Users className='size-3' />
                                    )}
                                    <span>
                                      {item.accessScope === 'public'
                                        ? t('shares.scopePublic')
                                        : t('shares.scopeInternal')}
                                    </span>
                                  </Badge>
                                  <Badge variant='outline' className='font-mono text-[10px]'>
                                    {item.mode}
                                  </Badge>
                                </div>
                              </TableCell>
                              <TableCell>
                                {item.hasPassword ? (
                                  <Badge variant='secondary' className='gap-1 text-[10px]'>
                                    <Lock className='size-3 text-emerald-600' />
                                    <span>{t('shares.protectedBadge')}</span>
                                  </Badge>
                                ) : (
                                  <Badge
                                    variant='outline'
                                    className='gap-1 text-[10px] text-amber-600'
                                  >
                                    <Unlock className='size-3' />
                                    <span>{t('shares.noPasswordBadge')}</span>
                                  </Badge>
                                )}
                              </TableCell>
                              <TableCell className='font-mono text-xs tabular-nums'>
                                {item.viewCount} /{' '}
                                {item.maxViews && item.maxViews > 0 ? item.maxViews : '∞'}
                              </TableCell>
                              <TableCell className='text-xs text-muted-foreground tabular-nums'>
                                {item.expiresAt
                                  ? formatTimestamp(item.expiresAt, i18n.language)
                                  : t('shares.neverExpires')}
                              </TableCell>
                              <TableCell className='text-xs'>{creatorDisplay}</TableCell>
                              <TableCell>
                                <Badge
                                  variant={
                                    st === 'active'
                                      ? 'secondary'
                                      : st === 'revoked'
                                        ? 'destructive'
                                        : 'outline'
                                  }
                                >
                                  {st === 'active'
                                    ? t('shares.statusActive')
                                    : st === 'revoked'
                                      ? t('shares.statusRevoked')
                                      : t('shares.statusExpired')}
                                </Badge>
                              </TableCell>
                              <TableCell className='text-right'>
                                {canWrite && isActive && (
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='destructive'
                                    className='h-7 gap-1 text-xs'
                                    onClick={() => setSingleRevokeTarget(item)}
                                    data-testid={`share-revoke-btn-${item.shareId}`}
                                  >
                                    <ShieldOff className='size-3.5' />
                                    <span>{t('shares.revokeBtn')}</span>
                                  </Button>
                                )}
                              </TableCell>
                            </TableRow>
                          )
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>

                <div className='mt-4 flex items-center justify-between text-xs'>
                  <span className='inline-flex items-center gap-2 text-muted-foreground tabular-nums'>
                    <span>{t('common.paginationSummary', { page, total })}</span>
                    {sharesQ.isFetching && !sharesQ.isLoading && (
                      <Loader2 className='size-3.5 animate-spin' />
                    )}
                  </span>
                  <div className='flex gap-1.5'>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={page <= 1}
                      onClick={() => setPage((p) => Math.max(1, p - 1))}
                    >
                      {t('common.prevPage')}
                    </Button>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={!hasMore}
                      onClick={() => setPage((p) => p + 1)}
                    >
                      {t('common.nextPage')}
                    </Button>
                  </div>
                </div>
              </CardContent>
            </Card>
              </>
            )}
          </TabsContent>

          <TabsContent value='forms'>
            <FormsGovernanceTab
              active={activeTab === 'forms'}
              spaceId={formSpaceId}
              spaceLabel={formSpaceLabel}
              onSpaceChange={(val, label) => {
                setFormSpaceId(val)
                setFormSpaceLabel(label)
              }}
              status={formStatus}
              onStatusChange={setFormStatus}
              accessScope={formScope}
              onAccessScopeChange={setFormScope}
              search={formSearch}
              debouncedSearch={debouncedFormSearch}
              onSearchChange={setFormSearch}
              onResetFilters={resetFormFilters}
            />
          </TabsContent>
        </Tabs>

        {/* Floating Bulk Emergency Revoke Bar */}
        {activeTab === 'shares' && canWrite && visibleSelectedIds.length > 0 && (
          <div
            className='fixed inset-x-0 bottom-4 z-40 mx-auto flex w-fit max-w-[95vw] items-center gap-3 rounded-lg border border-destructive/40 bg-background/95 px-4 py-2.5 shadow-lg backdrop-blur'
            data-testid='shares-bulk-bar'
          >
            <ShieldAlert className='size-4 shrink-0 text-destructive' />
            <span className='text-sm font-medium tabular-nums'>
              {t('shares.selectedSummary', { count: visibleSelectedIds.length })}
            </span>
            <Button
              type='button'
              size='sm'
              variant='ghost'
              onClick={() => setSelectedIds([])}
            >
              {t('shares.clearSelection')}
            </Button>
            <Button
              type='button'
              size='sm'
              variant='destructive'
              onClick={() => setBulkRevokeOpen(true)}
              data-testid='shares-bulk-revoke-btn'
            >
              <ShieldOff className='mr-1.5 size-3.5' />
              {t('shares.bulkRevokeBtn', { count: visibleSelectedIds.length })}
            </Button>
          </div>
        )}

        {/* Single Emergency Revoke ConfirmDialog */}
        <ConfirmDialog
          open={singleRevokeTarget !== null}
          onOpenChange={(open) => !open && setSingleRevokeTarget(null)}
          destructive
          title={t('shares.revokeConfirmTitle')}
          desc={t('shares.revokeConfirmDesc', {
            name: singleRevokeTarget?.nodeName || t('shares.unnamedResource'),
          })}
          confirmText={t('shares.revokeBtn')}
          cancelBtnText={t('common.cancel')}
          isLoading={singleRevokeMut.isPending}
          handleConfirm={() =>
            singleRevokeTarget && singleRevokeMut.mutate(singleRevokeTarget.shareId)
          }
        />

        {/* Bulk Emergency Revoke ConfirmDialog */}
        <ConfirmDialog
          open={bulkRevokeOpen}
          onOpenChange={setBulkRevokeOpen}
          destructive
          title={t('shares.bulkRevokeConfirmTitle')}
          desc={t('shares.bulkRevokeConfirmDesc', { count: visibleSelectedIds.length })}
          confirmText={t('shares.bulkRevokeConfirmBtn')}
          cancelBtnText={t('common.cancel')}
          isLoading={bulkRevokeMut.isPending}
          handleConfirm={() => bulkRevokeMut.mutate(visibleSelectedIds)}
        />
      </Main>
    </>
  )
}
