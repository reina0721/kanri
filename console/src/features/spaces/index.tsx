import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  Archive,
  ArchiveRestore,
  ArrowRightLeft,
  Building2,
  ChevronLeft,
  ChevronRight,
  FileText,
  Folder,
  Globe,
  MoreHorizontal,
  Pencil,
  Plus,
  Shield,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Tag,
  Trash2,
  Users,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchActiveAdminUserOptions, fetchAdminTeamOptions } from '@/lib/entity-pickers'
import { cn } from '@/lib/utils'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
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
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { QueryErrorTableRow } from '@/components/query-error-state'
import { RemoteEntityCombobox, RemoteMultiSelect } from '@/components/remote-entity-combobox'
import { BlueprintsTab } from './blueprints-tab'
import { PropertySchemaSheet } from './property-schema-sheet'
import { SpaceAccessDrawer } from './space-access-drawer'
import { GlobalTemplatesTab } from './templates-tab'

type OwnershipMode = 'department' | 'co_governed' | 'independent'
type StatusFilter = 'all' | 'active' | 'archived'
type OwnershipFilter = 'all' | 'department' | 'co_governed' | 'independent'
type HealthFilter = 'all' | 'needs_attention' | 'orphan' | 'warning'

interface SharedGrantDraft {
  teamId: string
  teamLabel: string
  presetKey: string
}

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

export interface SpacesSearchParams {
  status?: StatusFilter
  ownership?: OwnershipFilter
  health?: HealthFilter
  q?: string
  page?: number
}

interface SpacesPageProps {
  initialSearch?: SpacesSearchParams
  onSearchChange?: (next: SpacesSearchParams) => void
}

export function SpacesPage({ initialSearch, onSearchChange }: SpacesPageProps = {}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) => s.hasPermission('admin.spaces.write'))

  const [statusFilter, setStatusFilter] = useState<StatusFilter>(initialSearch?.status ?? 'all')
  const [ownershipFilter, setOwnershipFilter] = useState<OwnershipFilter>(
    initialSearch?.ownership ?? 'all',
  )
  const [healthFilter, setHealthFilter] = useState<HealthFilter>(initialSearch?.health ?? 'all')
  const [search, setSearch] = useState(initialSearch?.q ?? '')
  const debouncedSearch = useDebouncedValue(search.trim(), 300)
  const [page, setPage] = useState(
    initialSearch?.page && Number.isInteger(initialSearch.page) && initialSearch.page > 0
      ? initialSearch.page
      : 1,
  )
  const pageSize = 20

  // Keep TanStack Router search params synchronized with active filters (refresh & share link preserve view).
  useEffect(() => {
    if (!onSearchChange) return
    const next: SpacesSearchParams = {}
    if (statusFilter !== 'all') next.status = statusFilter
    if (ownershipFilter !== 'all') next.ownership = ownershipFilter
    if (healthFilter !== 'all') next.health = healthFilter
    if (debouncedSearch) next.q = debouncedSearch
    if (page > 1) next.page = page
    onSearchChange(next)
  }, [statusFilter, ownershipFilter, healthFilter, debouncedSearch, page, onSearchChange])

  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<adminAPI.Space | null>(null)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [description, setDescription] = useState('')
  const [ownershipMode, setOwnershipMode] = useState<OwnershipMode>('department')
  const [ownerTeamId, setOwnerTeamId] = useState('')
  const [ownerTeamLabel, setOwnerTeamLabel] = useState('')
  const [coOwnerTeamIds, setCoOwnerTeamIds] = useState<string[]>([])
  const [ownerTeamMemberPreset, setOwnerTeamMemberPreset] = useState('')
  const [syncDepartmentAcl, setSyncDepartmentAcl] = useState<'add_new' | 'replace_old' | 'none'>(
    'add_new',
  )
  const [publicAccessPreset, setPublicAccessPreset] = useState<'none' | 'viewer' | 'reader'>('none')
  const [sharedGrants, setSharedGrants] = useState<SharedGrantDraft[]>([])
  const [extraTeamId, setExtraTeamId] = useState('')
  const [extraTeamLabel, setExtraTeamLabel] = useState('')
  const [extraTeamPreset, setExtraTeamPreset] = useState('viewer')
  const [teamLabelsById, setTeamLabelsById] = useState<Record<string, string>>({})
  const [blueprintId, setBlueprintId] = useState('')
  const [defaultSensitivityLabelId, setDefaultSensitivityLabelId] = useState('')
  const [watermarkEnabled, setWatermarkEnabled] = useState(false)
  const [watermarkOnDownload, setWatermarkOnDownload] = useState(false)
  const [watermarkTemplate, setWatermarkTemplate] = useState<string | undefined>(undefined)
  const [retentionDays, setRetentionDays] = useState('30')
  const [maxFileSizeMB, setMaxFileSizeMB] = useState('')
  const [quotaGB, setQuotaGB] = useState('')
  const [quotaWarningPercent, setQuotaWarningPercent] = useState('80')

  const [schemaSpace, setSchemaSpace] = useState<adminAPI.Space | null>(null)
  const [accessSpace, setAccessSpace] = useState<adminAPI.Space | null>(null)
  const [transferSpace, setTransferSpace] = useState<adminAPI.Space | null>(null)
  const [transferTargetId, setTransferTargetId] = useState('')
  const [transferTargetLabel, setTransferTargetLabel] = useState('')
  const [transferKeepAs, setTransferKeepAs] = useState<'editor' | 'viewer' | 'none'>('editor')
  const [archiveTarget, setArchiveTarget] = useState<adminAPI.Space | null>(null)
  const [unarchiveTarget, setUnarchiveTarget] = useState<adminAPI.Space | null>(null)

  const spacesQ = useQuery({
    queryKey: [
      'admin-spaces',
      { q: debouncedSearch, statusFilter, ownershipFilter, healthFilter, page, pageSize },
    ],
    queryFn: () =>
      adminAPI.adminListSpacesPaged({
        q: debouncedSearch || undefined,
        status: statusFilter,
        ownership: ownershipFilter,
        health: healthFilter,
        page,
        pageSize,
      }),
    placeholderData: keepPreviousData,
  })

  const govSummaryQ = useQuery({
    queryKey: ['admin-space-governance-summary'],
    queryFn: () =>
      typeof adminAPI.getSpaceGovernanceSummary === 'function'
        ? adminAPI.getSpaceGovernanceSummary()
        : Promise.resolve(null),
    retry: false,
  })

  const sensitivityLabelsQ = useQuery({
    queryKey: ['admin-sensitivity-labels'],
    queryFn: () =>
      typeof adminAPI.listAdminSensitivityLabels === 'function'
        ? adminAPI.listAdminSensitivityLabels()
        : Promise.resolve({ enabled: false, items: [] }),
    retry: false,
  })

  const blueprintsQ = useQuery({
    queryKey: ['admin-space-blueprints'],
    queryFn: () =>
      typeof adminAPI.listSpaceBlueprints === 'function'
        ? adminAPI.listSpaceBlueprints()
        : Promise.resolve([]),
    enabled: modalOpen && !editing,
    retry: false,
  })

  const previewOpen = modalOpen && watermarkEnabled
  const catalog = useQuery({
    queryKey: ['space-watermark-catalog'],
    queryFn: ({ signal }) => adminAPI.previewSpaceWatermark({}, signal),
    enabled: previewOpen,
    staleTime: Infinity,
  })
  const effectiveTemplate = watermarkTemplate ?? catalog.data?.defaultTemplate ?? ''
  const [previewInput, setPreviewInput] = useState<{ template?: string; spaceName: string }>({
    spaceName: '',
  })
  useEffect(() => {
    if (!previewOpen) return
    const timer = window.setTimeout(
      () => setPreviewInput({ template: watermarkTemplate, spaceName: name }),
      180,
    )
    return () => window.clearTimeout(timer)
  }, [previewOpen, watermarkTemplate, name])
  const sample = useQuery({
    queryKey: ['space-watermark-sample', previewInput],
    queryFn: ({ signal }) => adminAPI.previewSpaceWatermark(previewInput, signal),
    enabled: previewOpen && (previewInput.template !== undefined || previewInput.spaceName !== ''),
    gcTime: 0,
  })
  const current = previewInput.template === watermarkTemplate && previewInput.spaceName === name
  const result =
    previewInput.template === undefined && previewInput.spaceName === '' ? catalog : sample

  const blueprints = useMemo(() => blueprintsQ.data ?? [], [blueprintsQ.data])
  const sensitivityLabels = useMemo(
    () => (sensitivityLabelsQ.data?.items ?? []).filter((lbl) => lbl.enabled),
    [sensitivityLabelsQ.data?.items],
  )
  const allLabelsById = useMemo(
    () =>
      Object.fromEntries(
        (sensitivityLabelsQ.data?.items ?? []).map((lbl) => [lbl.labelId, lbl]),
      ),
    [sensitivityLabelsQ.data?.items],
  )

  const openCreate = () => {
    setEditing(null)
    setName('')
    setSlug('')
    setDescription('')
    setOwnershipMode('department')
    setOwnerTeamId('')
    setOwnerTeamLabel('')
    setCoOwnerTeamIds([])
    setOwnerTeamMemberPreset('')
    setSyncDepartmentAcl('add_new')
    setPublicAccessPreset('none')
    setSharedGrants([])
    setExtraTeamId('')
    setExtraTeamLabel('')
    setExtraTeamPreset('viewer')
    setBlueprintId('')
    setDefaultSensitivityLabelId('')
    setWatermarkEnabled(false)
    setWatermarkOnDownload(false)
    setWatermarkTemplate(undefined)
    setRetentionDays('30')
    setMaxFileSizeMB('')
    setQuotaGB('')
    setQuotaWarningPercent('80')
    setModalOpen(true)
  }

  const openEdit = (sp: adminAPI.Space) => {
    setEditing(sp)
    setName(sp.name)
    setSlug(sp.slug)
    setDescription(sp.description || '')
    const hasCo = (sp.coOwnerTeamIds?.length ?? 0) > 0
    setOwnershipMode(hasCo ? 'co_governed' : sp.ownerTeamId ? 'department' : 'independent')
    setOwnerTeamId(sp.ownerTeamId || '')
    setOwnerTeamLabel(
      sp.ownerTeamId ? sp.ownerTeamName || teamLabelsById[sp.ownerTeamId] || sp.ownerTeamId : '',
    )
    const combinedCo = hasCo
      ? Array.from(new Set([...(sp.ownerTeamId ? [sp.ownerTeamId] : []), ...(sp.coOwnerTeamIds ?? [])]))
      : []
    setCoOwnerTeamIds(combinedCo)
    setOwnerTeamMemberPreset('')
    setSyncDepartmentAcl('add_new')
    setPublicAccessPreset('none')
    setSharedGrants([])
    setBlueprintId('')
    setDefaultSensitivityLabelId(sp.defaultSensitivityLabelId || '')
    setWatermarkEnabled(sp.watermarkEnabled)
    setWatermarkOnDownload(Boolean(sp.watermarkOnDownload))
    setWatermarkTemplate(sp.watermarkTemplate ?? '')
    setRetentionDays(String(sp.trashRetentionDays || 30))
    setMaxFileSizeMB(
      sp.maxFileSizeBytes && sp.maxFileSizeBytes > 0
        ? String(Math.round(sp.maxFileSizeBytes / (1024 * 1024)))
        : '',
    )
    setQuotaGB(
      sp.quotaBytes && sp.quotaBytes > 0
        ? String(Number((sp.quotaBytes / (1024 * 1024 * 1024)).toFixed(2)))
        : '',
    )
    setQuotaWarningPercent(String(sp.quotaWarningPercent || 80))
    setModalOpen(true)
  }

  const openTransfer = (sp: adminAPI.Space) => {
    setTransferSpace(sp)
    setTransferTargetId('')
    setTransferTargetLabel('')
    setTransferKeepAs('editor')
  }

  const handleBlueprintSelect = (nextId: string) => {
    setBlueprintId(nextId)
    const bp = blueprints.find((b) => b.blueprintId === nextId)
    if (!bp) return
    if (bp.defaultTrashRetentionDays > 0) setRetentionDays(String(bp.defaultTrashRetentionDays))
    if (bp.defaultQuotaBytes > 0) {
      setQuotaGB(String(Number((bp.defaultQuotaBytes / (1024 * 1024 * 1024)).toFixed(2))))
    }
    setWatermarkEnabled(bp.defaultWatermarkEnabled)
    setWatermarkOnDownload(bp.defaultWatermarkOnDownload)
    if (bp.defaultWatermarkTemplate) setWatermarkTemplate(bp.defaultWatermarkTemplate)
  }

  const invalidateSpaceQueries = () => {
    void qc.invalidateQueries({ queryKey: ['admin-spaces'] })
    void qc.invalidateQueries({ queryKey: ['admin-space-governance-summary'] })
    void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    void qc.invalidateQueries({ queryKey: ['admin-storage-usage-global'] })
    void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
  }

  const saveMut = useMutation({
    mutationFn: async () => {
      const maxFileSizeBytes = maxFileSizeMB.trim()
        ? Math.max(0, Math.round(Number(maxFileSizeMB) * 1024 * 1024))
        : 0
      const quotaBytes = quotaGB.trim()
        ? Math.max(0, Math.round(Number(quotaGB) * 1024 * 1024 * 1024))
        : 0
      const warnPct = Math.min(100, Math.max(1, Number(quotaWarningPercent) || 80))

      const resolvedOwnerTeamId = ownershipMode === 'department' ? ownerTeamId : ''
      const resolvedCoOwnerTeamIds = ownershipMode === 'co_governed' ? coOwnerTeamIds : []
      const hasAnySteward = Boolean(resolvedOwnerTeamId) || resolvedCoOwnerTeamIds.length > 0

      if (editing) {
        const prevLabelId = editing.defaultSensitivityLabelId || ''
        const labelPatch =
          defaultSensitivityLabelId !== prevLabelId
            ? { defaultSensitivityLabelId: defaultSensitivityLabelId || '' }
            : {}
        return adminAPI.updateSpace(editing.spaceId, {
          name: name.trim(),
          description: description.trim(),
          ownerTeamId: resolvedOwnerTeamId,
          coOwnerTeamIds: resolvedCoOwnerTeamIds,
          syncDepartmentAcl,
          ownerTeamMemberPreset:
            hasAnySteward && ownerTeamMemberPreset ? ownerTeamMemberPreset : undefined,
          watermarkEnabled,
          watermarkOnDownload,
          watermarkTemplate: watermarkTemplate?.trim(),
          trashRetentionDays: Number(retentionDays) || 30,
          maxFileSizeBytes,
          quotaBytes,
          quotaWarningPercent: warnPct,
          ...labelPatch,
        })
      }
      return adminAPI.createSpace({
        name: name.trim(),
        slug: slug.trim().toLowerCase().replace(/[^a-z0-9-]/g, '-'),
        description: description.trim() || undefined,
        ownerTeamId: resolvedOwnerTeamId || undefined,
        coOwnerTeamIds: resolvedCoOwnerTeamIds.length > 0 ? resolvedCoOwnerTeamIds : undefined,
        ownerTeamMemberPreset:
          hasAnySteward && ownerTeamMemberPreset ? ownerTeamMemberPreset : undefined,
        publicAccessPreset: publicAccessPreset !== 'none' ? publicAccessPreset : undefined,
        sharedTeamGrants:
          sharedGrants.length > 0
            ? sharedGrants.map((g) => ({
                teamId: g.teamId,
                presetKey: g.presetKey,
                includeSubteams: true,
              }))
            : undefined,
        blueprintId: blueprintId || undefined,
        defaultSensitivityLabelId: defaultSensitivityLabelId || undefined,
        watermarkEnabled,
        watermarkOnDownload,
        watermarkTemplate: watermarkEnabled ? watermarkTemplate?.trim() : undefined,
        trashRetentionDays: Number(retentionDays) || 30,
        maxFileSizeBytes: maxFileSizeBytes || undefined,
        quotaBytes: quotaBytes || undefined,
        quotaWarningPercent: warnPct,
      })
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setModalOpen(false)
      invalidateSpaceQueries()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const transferMut = useMutation({
    mutationFn: () => {
      if (!transferSpace || !transferTargetId) return Promise.reject(new Error('invalid'))
      return adminAPI.transferSpaceOwner(transferSpace.spaceId, {
        targetAccountId: transferTargetId,
        keepPreviousAs: transferKeepAs,
      })
    },
    onSuccess: () => {
      toast.success(t('spaces.transferSuccess'))
      setTransferSpace(null)
      invalidateSpaceQueries()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const archiveMut = useMutation({
    mutationFn: (spaceId: string) => adminAPI.archiveSpace(spaceId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setArchiveTarget(null)
      invalidateSpaceQueries()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const unarchiveMut = useMutation({
    mutationFn: (spaceId: string) => adminAPI.unarchiveSpace(spaceId),
    onSuccess: () => {
      toast.success(t('spaces.unarchivedToast'))
      setUnarchiveTarget(null)
      invalidateSpaceQueries()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const pageMeta = spacesQ.data?.page
  const spaces = spacesQ.data?.items ?? []
  const govSummary = govSummaryQ.data

  const hasStewardInForm =
    (ownershipMode === 'department' && Boolean(ownerTeamId)) ||
    (ownershipMode === 'co_governed' && coOwnerTeamIds.length > 0)

  const addSharedGrant = () => {
    if (!extraTeamId) return
    if (sharedGrants.some((g) => g.teamId === extraTeamId)) return
    setSharedGrants((prev) => [
      ...prev,
      {
        teamId: extraTeamId,
        teamLabel: extraTeamLabel || extraTeamId,
        presetKey: extraTeamPreset,
      },
    ])
    setExtraTeamId('')
    setExtraTeamLabel('')
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('spaces.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('spaces.subtitle')}</p>
          </div>
          {canWrite && (
            <Button onClick={openCreate} className='gap-1.5' data-testid='spaces-create-btn'>
              <Plus className='size-4' />
              <span>{t('spaces.createSpace')}</span>
            </Button>
          )}
        </div>

        {/* Governance Health Alert Strip (only shown when orphan or warning spaces exist) */}
        {govSummary && govSummary.needsAttention > 0 && (
          <div
            className={`flex flex-wrap items-center justify-between gap-3 rounded-lg border px-4 py-2.5 text-xs ${
              govSummary.orphanCount > 0
                ? 'border-destructive/40 bg-destructive/10 text-destructive'
                : 'border-amber-500/40 bg-amber-500/10 text-amber-900 dark:text-amber-200'
            }`}
            data-testid='spaces-governance-alert-bar'
          >
            <div className='flex items-center gap-2'>
              {govSummary.orphanCount > 0 ? (
                <ShieldAlert className='size-4 shrink-0' />
              ) : (
                <AlertTriangle className='size-4 shrink-0' />
              )}
              <span>
                {t('spaces.health.summaryAlert', {
                  orphan: govSummary.orphanCount,
                  warning: govSummary.warningCount,
                  total: govSummary.totalActive,
                })}
              </span>
            </div>
            <div className='flex items-center gap-1.5'>
              {healthFilter === 'needs_attention' ? (
                <Button
                  size='sm'
                  variant='outline'
                  className='h-7 text-xs'
                  onClick={() => {
                    setHealthFilter('all')
                    setPage(1)
                  }}
                >
                  {t('spaces.health.showAllBtn')}
                </Button>
              ) : (
                <Button
                  size='sm'
                  variant='outline'
                  className='h-7 text-xs'
                  data-testid='spaces-filter-needs-attention-btn'
                  onClick={() => {
                    setHealthFilter('needs_attention')
                    setStatusFilter('active')
                    setPage(1)
                  }}
                >
                  {t('spaces.health.filterNeedsAttentionBtn', { count: govSummary.needsAttention })}
                </Button>
              )}
            </div>
          </div>
        )}

        <Tabs defaultValue='spaces' className='space-y-4'>
          <TabsList>
            <TabsTrigger value='spaces' data-testid='spaces-tab-list'>
              {t('spaces.tabs.spaces')}
            </TabsTrigger>
            <TabsTrigger value='blueprints' data-testid='spaces-tab-blueprints'>
              {t('spaces.tabs.blueprints')}
            </TabsTrigger>
            <TabsTrigger value='templates' data-testid='spaces-tab-templates'>
              {t('spaces.tabs.templates')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value='spaces' className='space-y-4'>
            <div className='flex flex-wrap items-center justify-between gap-2.5'>
              <div className='flex flex-wrap items-center gap-1.5'>
                {(['all', 'active', 'archived'] as const).map((st) => (
                  <Button
                    key={st}
                    size='sm'
                    variant={statusFilter === st ? 'default' : 'outline'}
                    className='h-8 text-xs'
                    onClick={() => {
                      setStatusFilter(st)
                      setPage(1)
                    }}
                  >
                    {st === 'all'
                      ? t('users.filterAll')
                      : st === 'active'
                        ? t('spaces.active')
                        : t('spaces.archived')}
                  </Button>
                ))}
                <select
                  value={ownershipFilter}
                  onChange={(e) => {
                    setOwnershipFilter(e.target.value as OwnershipFilter)
                    setPage(1)
                  }}
                  aria-label={t('spaces.ownershipFilterLabel')}
                  className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
                  data-testid='spaces-ownership-filter'
                >
                  <option value='all'>{t('spaces.ownershipFilters.all')}</option>
                  <option value='department'>{t('spaces.ownershipFilters.department')}</option>
                  <option value='co_governed'>{t('spaces.ownershipFilters.co_governed')}</option>
                  <option value='independent'>{t('spaces.ownershipFilters.independent')}</option>
                </select>
                <select
                  value={healthFilter}
                  onChange={(e) => {
                    setHealthFilter(e.target.value as HealthFilter)
                    setPage(1)
                  }}
                  aria-label={t('spaces.healthFilterLabel')}
                  className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
                  data-testid='spaces-health-filter'
                >
                  <option value='all'>{t('spaces.healthFilters.all')}</option>
                  <option value='needs_attention'>{t('spaces.healthFilters.needs_attention')}</option>
                  <option value='orphan'>{t('spaces.healthFilters.orphan')}</option>
                  <option value='warning'>{t('spaces.healthFilters.warning')}</option>
                </select>
              </div>
              <div className='flex flex-wrap items-center gap-2'>
                <Input
                  value={search}
                  onChange={(e) => {
                    setSearch(e.target.value)
                    setPage(1)
                  }}
                  placeholder={t('spaces.searchPlaceholder')}
                  className='h-8 max-w-xs text-xs'
                  data-testid='spaces-search-input'
                />
                {(statusFilter !== 'all' ||
                  ownershipFilter !== 'all' ||
                  healthFilter !== 'all' ||
                  search.trim() !== '') && (
                  <Button
                    type='button'
                    size='sm'
                    variant='ghost'
                    className='h-8 text-xs'
                    onClick={() => {
                      setStatusFilter('all')
                      setOwnershipFilter('all')
                      setHealthFilter('all')
                      setSearch('')
                      setPage(1)
                    }}
                    data-testid='spaces-reset-filters-btn'
                  >
                    {t('shares.resetFilters')}
                  </Button>
                )}
              </div>
            </div>

            <div className='overflow-x-auto rounded-lg border bg-card'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('spaces.name')}</TableHead>
                    <TableHead>{t('spaces.ownerCol')}</TableHead>
                    <TableHead>{t('spaces.usageCol')}</TableHead>
                    <TableHead>{t('spaces.policiesCol')}</TableHead>
                    <TableHead>{t('common.status')}</TableHead>
                    <TableHead className='text-right'>{t('common.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody
                  className={cn(
                    'transition-opacity duration-150',
                    spacesQ.isFetching && !spacesQ.isLoading && 'opacity-70',
                  )}
                >
                  {spacesQ.isError ? (
                    <QueryErrorTableRow
                      colSpan={6}
                      error={spacesQ.error}
                      onRetry={() => void spacesQ.refetch()}
                      isRetrying={spacesQ.isFetching}
                      testId='spaces-error-row'
                    />
                  ) : spaces.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} className='py-8 text-center text-muted-foreground'>
                        {spacesQ.isLoading ? t('common.loading') : t('common.empty')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    spaces.map((sp) => {
                      const ownerTeamName = sp.ownerTeamId
                        ? sp.ownerTeamName || teamLabelsById[sp.ownerTeamId] || sp.ownerTeamId
                        : ''
                      const coOwnerNames = sp.coOwnerTeamNames ?? sp.coOwnerTeamIds ?? []
                      const ownerMissing =
                        sp.ownerAccountStatus === 'deleted' || sp.ownerAccountStatus === 'missing'
                      const ownerBanned = sp.ownerAccountStatus === 'banned'
                      const creatorDisplay = sp.ownerAccountName
                        ? sp.ownerAccountUsername && sp.ownerAccountName !== sp.ownerAccountUsername
                          ? `${sp.ownerAccountName} (@${sp.ownerAccountUsername})`
                          : sp.ownerAccountName
                        : ownerMissing
                          ? t('spaces.deletedAccountFallback')
                          : sp.ownerAccountId
                      const defaultLabel = sp.defaultSensitivityLabelId
                        ? allLabelsById[sp.defaultSensitivityLabelId]
                        : undefined
                      const usedBytes = sp.logicalUsedBytes ?? 0
                      const quotaBytes = sp.quotaBytes ?? 0
                      const pct =
                        quotaBytes > 0
                          ? Math.min(100, Math.round((usedBytes / quotaBytes) * 100))
                          : 0
                      const gh = sp.governanceHealth
                      return (
                        <TableRow key={sp.spaceId} data-testid={`space-row-${sp.slug}`}>
                          <TableCell className='max-w-[220px]'>
                            <div className='truncate font-medium'>{sp.name}</div>
                            <div className='font-mono text-xs text-muted-foreground'>
                              /{sp.slug} · Rev #{sp.headRevision}
                            </div>
                            {sp.description && (
                              <p className='mt-0.5 truncate text-xs text-muted-foreground'>
                                {sp.description}
                              </p>
                            )}
                          </TableCell>
                          <TableCell className='space-y-1 text-xs'>
                            <div className='flex flex-wrap items-center gap-1'>
                              {ownerTeamName ? (
                                <Badge variant='secondary' className='gap-1 text-[11px]'>
                                  <Building2 className='size-3' />
                                  {ownerTeamName}
                                </Badge>
                              ) : coOwnerNames.length > 0 ? (
                                <Badge variant='secondary' className='gap-1 text-[11px]'>
                                  <Users className='size-3' />
                                  {coOwnerNames.slice(0, 2).join(' + ')}
                                  {coOwnerNames.length > 2 ? ` +${coOwnerNames.length - 2}` : ''}
                                </Badge>
                              ) : (
                                <Badge variant='outline' className='text-[11px] text-muted-foreground'>
                                  {t('spaces.noOwnerTeam')}
                                </Badge>
                              )}
                              {ownerTeamName && coOwnerNames.length > 0 && (
                                <Badge variant='outline' className='text-[10px]'>
                                  +{coOwnerNames.length} {t('spaces.coGoverningShort')}
                                </Badge>
                              )}
                              {sp.publicAccessLevel && sp.publicAccessLevel !== 'none' && (
                                <Badge
                                  variant='outline'
                                  className='gap-1 border-primary/40 text-[10px] text-primary'
                                >
                                  <Globe className='size-2.5' />
                                  {t(`spaces.publicAccessShort.${sp.publicAccessLevel}`, {
                                    defaultValue: sp.publicAccessLevel,
                                  })}
                                </Badge>
                              )}
                            </div>
                            <div
                              className='flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground'
                              title={sp.ownerAccountId}
                            >
                              <span>
                                {t('spaces.creatorLabel')}: {creatorDisplay}
                              </span>
                              {ownerBanned && (
                                <Badge variant='destructive' className='px-1 py-0 text-[9px]'>
                                  {t('users.banned')}
                                </Badge>
                              )}
                            </div>
                            {gh && gh.status !== 'healthy' && (
                              <div className='flex flex-wrap items-center gap-1'>
                                <Badge
                                  variant={gh.status === 'orphan' ? 'destructive' : 'outline'}
                                  className={
                                    gh.status === 'warning'
                                      ? 'gap-1 border-amber-500/50 bg-amber-500/10 text-[10px] text-amber-800 dark:text-amber-300'
                                      : 'gap-1 text-[10px]'
                                  }
                                  data-testid={`space-health-badge-${sp.slug}`}
                                >
                                  <AlertTriangle className='size-2.5' />
                                  {gh.status === 'orphan'
                                    ? t('spaces.health.orphanBadge')
                                    : t(`spaces.health.issues.${gh.issues[0]}`, {
                                        defaultValue: t('spaces.health.warningBadge'),
                                      })}
                                </Badge>
                              </div>
                            )}
                          </TableCell>
                          <TableCell className='space-y-1 text-xs'>
                            <div className='flex items-center gap-3 text-muted-foreground tabular-nums'>
                              <span className='inline-flex items-center gap-1'>
                                <Folder className='size-3.5' />
                                {sp.folderCount ?? 0}
                              </span>
                              <span className='inline-flex items-center gap-1'>
                                <FileText className='size-3.5' />
                                {sp.fileCount ?? 0}
                              </span>
                            </div>
                            <div className='font-mono text-[11px] tabular-nums'>
                              {formatBytes(usedBytes)}
                              {quotaBytes > 0 ? ` / ${formatBytes(quotaBytes)} (${pct}%)` : ''}
                            </div>
                            {quotaBytes > 0 && (
                              <div className='h-1.5 w-24 overflow-hidden rounded-full bg-muted'>
                                <div
                                  className={`h-full ${
                                    pct >= (sp.quotaWarningPercent || 80)
                                      ? 'bg-amber-500'
                                      : 'bg-primary'
                                  }`}
                                  style={{ width: `${pct}%` }}
                                />
                              </div>
                            )}
                          </TableCell>
                          <TableCell className='space-y-1 text-xs'>
                            <div className='flex flex-wrap items-center gap-1'>
                              {sp.watermarkEnabled ? (
                                <Badge className='gap-1 bg-amber-500/15 text-[10px] text-amber-800 hover:bg-amber-500/20 dark:text-amber-200'>
                                  <ShieldCheck className='size-3' />
                                  {t('spaces.watermarkOn')}
                                </Badge>
                              ) : (
                                <Badge variant='outline' className='text-[10px]'>
                                  {t('spaces.watermarkOff')}
                                </Badge>
                              )}
                              {sp.watermarkOnDownload && (
                                <Badge variant='secondary' className='text-[10px]'>
                                  {t('spaces.watermarkOnDownloadBadge')}
                                </Badge>
                              )}
                              <Badge variant='outline' className='text-[10px] tabular-nums'>
                                {sp.trashRetentionDays}d
                              </Badge>
                              {sp.maxFileSizeBytes && sp.maxFileSizeBytes > 0 ? (
                                <Badge variant='outline' className='font-mono text-[10px] tabular-nums'>
                                  ≤ {Math.round(sp.maxFileSizeBytes / (1024 * 1024))} MB
                                </Badge>
                              ) : null}
                              {sp.defaultSensitivityLabelId && (
                                <Badge
                                  variant='outline'
                                  className='gap-1 text-[10px]'
                                  style={
                                    defaultLabel?.color
                                      ? {
                                          borderColor: defaultLabel.color,
                                          color: defaultLabel.color,
                                        }
                                      : undefined
                                  }
                                  data-testid={`space-sensitivity-badge-${sp.slug}`}
                                >
                                  <Tag className='size-2.5' />
                                  {defaultLabel?.name || sp.defaultSensitivityLabelId}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell>
                            {sp.archivedAt ? (
                              <Badge variant='secondary'>{t('spaces.archived')}</Badge>
                            ) : (
                              <Badge
                                variant='outline'
                                className='text-emerald-700 dark:text-emerald-300'
                              >
                                {t('spaces.active')}
                              </Badge>
                            )}
                          </TableCell>
                          <TableCell className='text-right'>
                            <div className='flex items-center justify-end gap-1'>
                              <Button
                                size='sm'
                                variant='secondary'
                                className='h-7 gap-1 px-2 text-xs'
                                onClick={() => setAccessSpace(sp)}
                                data-testid={`space-access-${sp.slug}`}
                              >
                                <Shield className='size-3.5 text-primary' />
                                <span>{t('spaces.access.openBtn')}</span>
                              </Button>
                              {canWrite && (
                                <>
                                  <Button
                                    size='icon'
                                    variant='outline'
                                    className='size-7'
                                    title={t('common.edit')}
                                    aria-label={t('common.edit')}
                                    onClick={() => openEdit(sp)}
                                    data-testid={`space-edit-${sp.slug}`}
                                  >
                                    <Pencil className='size-3.5' />
                                  </Button>
                                  <Button
                                    size='icon'
                                    variant='outline'
                                    className='size-7'
                                    title={t('spaces.schema.openBtn')}
                                    aria-label={t('spaces.schema.openBtn')}
                                    onClick={() => setSchemaSpace(sp)}
                                    data-testid={`space-schema-${sp.slug}`}
                                  >
                                    <SlidersHorizontal className='size-3.5' />
                                  </Button>
                                  <DropdownMenu>
                                    <DropdownMenuTrigger asChild>
                                      <Button
                                        size='icon'
                                        variant='ghost'
                                        className='size-7'
                                        aria-label={t('common.actions')}
                                        data-testid={`space-more-${sp.slug}`}
                                      >
                                        <MoreHorizontal className='size-4' />
                                      </Button>
                                    </DropdownMenuTrigger>
                                    <DropdownMenuContent align='end'>
                                      <DropdownMenuItem onClick={() => openEdit(sp)}>
                                        <Pencil className='mr-2 size-3.5' />
                                        {t('common.edit')}
                                      </DropdownMenuItem>
                                      <DropdownMenuItem
                                        onClick={() => openTransfer(sp)}
                                        data-testid={`space-transfer-${sp.slug}`}
                                      >
                                        <ArrowRightLeft className='mr-2 size-3.5' />
                                        {t('spaces.transferOwnerBtn')}
                                      </DropdownMenuItem>
                                      <DropdownMenuSeparator />
                                      {sp.archivedAt ? (
                                        <DropdownMenuItem
                                          onClick={() => setUnarchiveTarget(sp)}
                                          data-testid={`space-unarchive-${sp.slug}`}
                                        >
                                          <ArchiveRestore className='mr-2 size-3.5 text-emerald-600' />
                                          {t('spaces.unarchive')}
                                        </DropdownMenuItem>
                                      ) : (
                                        <DropdownMenuItem
                                          className='text-destructive focus:text-destructive'
                                          onClick={() => setArchiveTarget(sp)}
                                          data-testid={`space-archive-${sp.slug}`}
                                        >
                                          <Archive className='mr-2 size-3.5' />
                                          {t('spaces.archive')}
                                        </DropdownMenuItem>
                                      )}
                                    </DropdownMenuContent>
                                  </DropdownMenu>
                                </>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      )
                    })
                  )}
                </TableBody>
              </Table>
            </div>

            {pageMeta && pageMeta.total > pageSize && (
              <div
                className='flex items-center justify-between text-xs text-muted-foreground'
                data-testid='spaces-pagination'
              >
                <span>
                  {t('common.paginationSummary', {
                    page: pageMeta.page,
                    total: pageMeta.total,
                  })}
                </span>
                <div className='flex items-center gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={page <= 1}
                    onClick={() => setPage((p) => Math.max(1, p - 1))}
                    data-testid='spaces-prev-page'
                  >
                    <ChevronLeft className='mr-1 size-3.5' />
                    {t('common.prevPage')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={!pageMeta.hasMore && page * pageSize >= pageMeta.total}
                    onClick={() => setPage((p) => p + 1)}
                    data-testid='spaces-next-page'
                  >
                    {t('common.nextPage')}
                    <ChevronRight className='ml-1 size-3.5' />
                  </Button>
                </div>
              </div>
            )}
          </TabsContent>

          <TabsContent value='blueprints'>
            <BlueprintsTab />
          </TabsContent>

          <TabsContent value='templates'>
            <GlobalTemplatesTab />
          </TabsContent>
        </Tabs>

        {/* Create / Edit Space Dialog */}
        <Dialog open={modalOpen} onOpenChange={setModalOpen}>
          <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-xl'>
            <DialogHeader>
              <DialogTitle>
                {editing ? `${t('common.edit')} · ${editing.name}` : t('spaces.createSpace')}
              </DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                saveMut.mutate()
              }}
              className='space-y-4'
            >
              {!editing && (
                <div className='space-y-1'>
                  <Label>{t('spaces.blueprintSelectLabel')}</Label>
                  <select
                    value={blueprintId}
                    onChange={(e) => handleBlueprintSelect(e.target.value)}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                    data-testid='space-form-blueprint'
                  >
                    <option value=''>{t('spaces.blueprintSelectBlank')}</option>
                    {blueprints.map((bp) => (
                      <option key={bp.blueprintId} value={bp.blueprintId}>
                        {bp.name}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label>{t('spaces.name')}</Label>
                  <Input
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    required
                    data-testid='space-form-name'
                  />
                </div>
                {!editing && (
                  <div className='space-y-1'>
                    <Label>{t('spaces.slug')}</Label>
                    <Input
                      value={slug}
                      onChange={(e) => setSlug(e.target.value)}
                      required
                      placeholder='product-handbook'
                      data-testid='space-form-slug'
                    />
                  </div>
                )}
              </div>

              {/* Section 1: Ownership & Governance Continuity */}
              <div className='space-y-3 rounded-lg border bg-muted/20 p-3.5'>
                <div className='space-y-0.5'>
                  <Label className='text-xs font-semibold'>
                    {t('spaces.ownershipSectionTitle')}
                  </Label>
                  <p className='text-[11px] text-muted-foreground'>
                    {t('spaces.ownershipSectionDesc')}
                  </p>
                </div>

                <div className='grid grid-cols-3 gap-1.5'>
                  {(['department', 'co_governed', 'independent'] as const).map((mode) => (
                    <button
                      key={mode}
                      type='button'
                      onClick={() => setOwnershipMode(mode)}
                      data-testid={`space-form-ownership-mode-${mode}`}
                      className={`rounded-md border px-2.5 py-2 text-left text-xs transition-colors ${
                        ownershipMode === mode
                          ? 'border-primary bg-primary/10 font-medium text-primary'
                          : 'border-input bg-background hover:bg-muted'
                      }`}
                    >
                      {t(`spaces.ownershipModes.${mode}`)}
                    </button>
                  ))}
                </div>

                {ownershipMode === 'department' && (
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('spaces.ownerTeamLabel')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='spaces-owner-team'
                      fetchPage={fetchAdminTeamOptions}
                      value={ownerTeamId}
                      selectedLabel={ownerTeamLabel}
                      placeholder={t('spaces.selectOwnerTeamPlaceholder')}
                      searchPlaceholder={t('combobox.searchTeams')}
                      testId='space-form-owner-team'
                      onChange={(val, opt) => {
                        setOwnerTeamId(val)
                        setOwnerTeamLabel(opt?.label ?? '')
                        if (val && opt?.label) {
                          setTeamLabelsById((prev) => ({ ...prev, [val]: opt.label }))
                        }
                      }}
                    />
                    <p className='text-[11px] text-muted-foreground'>
                      {t('spaces.ownerTeamOptionalHint')}
                    </p>
                  </div>
                )}

                {ownershipMode === 'co_governed' && (
                  <div className='space-y-1.5'>
                    <Label className='text-xs'>{t('spaces.coOwnerTeamsLabel')}</Label>
                    <RemoteMultiSelect
                      queryKeyPrefix='spaces-co-owner-teams'
                      fetchPage={fetchAdminTeamOptions}
                      values={coOwnerTeamIds}
                      onChange={setCoOwnerTeamIds}
                      placeholder={t('spaces.selectCoOwnerTeamsPlaceholder')}
                      searchPlaceholder={t('combobox.searchTeams')}
                    />
                    <p className='text-[11px] text-muted-foreground'>
                      {t('spaces.coOwnerTeamsHint')}
                    </p>
                  </div>
                )}

                {ownershipMode === 'independent' && (
                  <p className='rounded border border-amber-500/30 bg-amber-500/10 px-2.5 py-2 text-[11px] text-amber-900 dark:text-amber-200'>
                    {t('spaces.independentRiskHint')}
                  </p>
                )}

                {hasStewardInForm && (
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('spaces.ownerTeamMemberPresetLabel')}</Label>
                    <select
                      value={ownerTeamMemberPreset}
                      onChange={(e) => setOwnerTeamMemberPreset(e.target.value)}
                      className='flex h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                      data-testid='space-form-owner-team-preset'
                    >
                      <option value=''>{t('spaces.ownerTeamPresetDefault')}</option>
                      <option value='editor'>{t('acl.presets.editor.name')}</option>
                      <option value='sync_editor'>{t('acl.presets.sync_editor.name')}</option>
                      <option value='contributor_append'>
                        {t('acl.presets.contributor_append.name')}
                      </option>
                      <option value='reader'>{t('acl.presets.reader.name')}</option>
                      <option value='viewer'>{t('acl.presets.viewer.name')}</option>
                      <option value='none'>{t('spaces.ownerTeamPresetNone')}</option>
                    </select>
                    <p className='text-[11px] text-muted-foreground'>
                      {t('spaces.ownerTeamMemberPresetHint')}
                    </p>
                  </div>
                )}

                {editing && (
                  <div className='space-y-1 border-t pt-2.5'>
                    <Label className='text-xs'>{t('spaces.syncAclOnEditLabel')}</Label>
                    <select
                      value={syncDepartmentAcl}
                      onChange={(e) =>
                        setSyncDepartmentAcl(e.target.value as 'add_new' | 'replace_old' | 'none')
                      }
                      className='flex h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                      data-testid='space-form-sync-acl'
                    >
                      <option value='add_new'>{t('spaces.syncAclModes.add_new')}</option>
                      <option value='replace_old'>{t('spaces.syncAclModes.replace_old')}</option>
                      <option value='none'>{t('spaces.syncAclModes.none')}</option>
                    </select>
                  </div>
                )}
              </div>

              {/* Section 2: Orthogonal Public / Collaborator Audience (Create mode) */}
              {!editing && (
                <div className='space-y-3 rounded-lg border bg-card p-3.5'>
                  <div className='space-y-0.5'>
                    <Label className='flex items-center gap-1.5 text-xs font-semibold'>
                      <Globe className='size-3.5 text-primary' />
                      <span>{t('spaces.audienceSectionTitle')}</span>
                    </Label>
                    <p className='text-[11px] text-muted-foreground'>
                      {t('spaces.audienceSectionDesc')}
                    </p>
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('spaces.publicAccessLabel')}</Label>
                    <select
                      value={publicAccessPreset}
                      onChange={(e) =>
                        setPublicAccessPreset(e.target.value as 'none' | 'viewer' | 'reader')
                      }
                      className='flex h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                      data-testid='space-form-public-access'
                    >
                      <option value='none'>{t('spaces.publicAccess.none')}</option>
                      <option value='viewer'>{t('spaces.publicAccess.viewer')}</option>
                      <option value='reader'>{t('spaces.publicAccess.reader')}</option>
                    </select>
                  </div>

                  <div className='space-y-2 border-t pt-2.5'>
                    <Label className='text-xs'>{t('spaces.extraCollaboratorTeamsLabel')}</Label>
                    <div className='grid gap-2 sm:grid-cols-[1fr_140px_auto]'>
                      <RemoteEntityCombobox
                        queryKeyPrefix='spaces-extra-team'
                        fetchPage={fetchAdminTeamOptions}
                        value={extraTeamId}
                        selectedLabel={extraTeamLabel}
                        placeholder={t('acl.selectTeam')}
                        searchPlaceholder={t('combobox.searchTeams')}
                        onChange={(val, opt) => {
                          setExtraTeamId(val)
                          setExtraTeamLabel(opt?.label ?? '')
                        }}
                      />
                      <select
                        value={extraTeamPreset}
                        onChange={(e) => setExtraTeamPreset(e.target.value)}
                        className='h-9 rounded-md border border-input bg-background px-2 text-xs'
                      >
                        <option value='viewer'>{t('acl.presets.viewer.name')}</option>
                        <option value='reader'>{t('acl.presets.reader.name')}</option>
                        <option value='editor'>{t('acl.presets.editor.name')}</option>
                      </select>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        className='h-9'
                        disabled={!extraTeamId}
                        onClick={addSharedGrant}
                      >
                        <Plus className='size-3.5' />
                      </Button>
                    </div>
                    {sharedGrants.length > 0 && (
                      <div className='flex flex-wrap gap-1.5'>
                        {sharedGrants.map((g) => (
                          <Badge key={g.teamId} variant='secondary' className='gap-1.5 text-xs'>
                            <span>
                              {g.teamLabel} · {t(`acl.presets.${g.presetKey}.name`, { defaultValue: g.presetKey })}
                            </span>
                            <button
                              type='button'
                              onClick={() =>
                                setSharedGrants((prev) =>
                                  prev.filter((item) => item.teamId !== g.teamId),
                                )
                              }
                              className='text-muted-foreground hover:text-destructive'
                              aria-label={t('common.delete')}
                            >
                              <Trash2 className='size-3' />
                            </button>
                          </Badge>
                        ))}
                      </div>
                    )}
                  </div>
                </div>
              )}

              <div className='space-y-1'>
                <Label>{t('spaces.defaultSensitivityLabel')}</Label>
                <select
                  value={defaultSensitivityLabelId}
                  onChange={(e) => setDefaultSensitivityLabelId(e.target.value)}
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  data-testid='space-form-sensitivity-label'
                >
                  <option value=''>{t('spaces.noSensitivityLabel')}</option>
                  {sensitivityLabels.map((lbl) => (
                    <option key={lbl.labelId} value={lbl.labelId}>
                      {lbl.name} ({lbl.key})
                    </option>
                  ))}
                </select>
              </div>

              <div className='space-y-1'>
                <Label>{t('spaces.description')}</Label>
                <Textarea
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  rows={2}
                />
              </div>

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label>{t('spaces.retention')}</Label>
                  <Input
                    type='number'
                    min='1'
                    max='3650'
                    value={retentionDays}
                    onChange={(e) => setRetentionDays(e.target.value)}
                  />
                </div>
                <div className='space-y-1'>
                  <Label>{t('spaces.maxFileSize')}</Label>
                  <Input
                    type='number'
                    min='0'
                    value={maxFileSizeMB}
                    onChange={(e) => setMaxFileSizeMB(e.target.value)}
                    placeholder={t('spaces.unlimitedPlaceholder')}
                  />
                </div>
                <div className='space-y-1'>
                  <Label>{t('spaces.quotaGB')}</Label>
                  <Input
                    type='number'
                    min='0'
                    step='0.5'
                    value={quotaGB}
                    onChange={(e) => setQuotaGB(e.target.value)}
                    placeholder={t('spaces.unlimitedPlaceholder')}
                  />
                </div>
                <div className='space-y-1'>
                  <Label>{t('spaces.quotaWarningPct')}</Label>
                  <Input
                    type='number'
                    min='1'
                    max='100'
                    value={quotaWarningPercent}
                    onChange={(e) => setQuotaWarningPercent(e.target.value)}
                  />
                </div>
              </div>

              <div className='space-y-3 rounded-lg border p-3'>
                <div className='flex items-center justify-between'>
                  <Label htmlFor='space-wm' className='cursor-pointer'>
                    {t('spaces.watermark')}
                  </Label>
                  <Switch
                    id='space-wm'
                    checked={watermarkEnabled}
                    onCheckedChange={setWatermarkEnabled}
                    data-testid='space-form-watermark'
                  />
                </div>
                <div className='flex items-center justify-between'>
                  <div>
                    <Label htmlFor='space-wm-dl' className='cursor-pointer'>
                      {t('spaces.watermarkOnDownload')}
                    </Label>
                    <p className='text-[11px] text-muted-foreground'>
                      {t('spaces.watermarkOnDownloadHint')}
                    </p>
                  </div>
                  <Switch
                    id='space-wm-dl'
                    checked={watermarkOnDownload}
                    onCheckedChange={setWatermarkOnDownload}
                    data-testid='space-form-watermark-download'
                  />
                </div>
                {watermarkEnabled && (
                  <div className='space-y-2 border-t pt-3'>
                    <Label>{t('spaces.watermarkTemplate')}</Label>
                    <Input
                      value={effectiveTemplate}
                      onChange={(e) => setWatermarkTemplate(e.target.value)}
                      placeholder={catalog.data?.defaultTemplate}
                      className='font-mono text-xs'
                      data-testid='space-form-watermark-template'
                    />
                    <div className='flex flex-wrap gap-1'>
                      {catalog.data?.variables.map((v) => (
                        <button
                          key={v}
                          type='button'
                          onClick={() =>
                            setWatermarkTemplate([effectiveTemplate, v].filter(Boolean).join(' '))
                          }
                          className='rounded border bg-muted px-1.5 py-0.5 font-mono text-[10px] hover:bg-muted/80'
                        >
                          +{v}
                        </button>
                      ))}
                    </div>
                    <div className='rounded border border-dashed bg-muted/30 px-2.5 py-1.5 text-xs text-muted-foreground'>
                      {t('spaces.watermarkPreview')}:{' '}
                      <span className='font-medium text-foreground'>
                        {current && result.error
                          ? parseAdminError(result.error).message
                          : current && result.data
                            ? result.data.text
                            : t('common.loading')}
                      </span>
                    </div>
                  </div>
                )}
              </div>

              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setModalOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={saveMut.isPending} data-testid='space-form-submit'>
                  {saveMut.isPending ? t('common.saving') : t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        {/* Single-Space Transfer Owner Dialog */}
        <Dialog
          open={transferSpace !== null}
          onOpenChange={(o) => !o && setTransferSpace(null)}
        >
          <DialogContent className='sm:max-w-md' data-testid='space-transfer-dialog'>
            <DialogHeader>
              <DialogTitle>
                {t('spaces.transferDialogTitle', { name: transferSpace?.name ?? '' })}
              </DialogTitle>
              <DialogDescription>{t('spaces.transferDialogDesc')}</DialogDescription>
            </DialogHeader>
            <div className='space-y-3 py-1'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.transferTargetLabel')}</Label>
                <RemoteEntityCombobox
                  queryKeyPrefix='space-transfer-target'
                  fetchPage={async (params) => {
                    const res = await fetchActiveAdminUserOptions(params)
                    const currentOwner = transferSpace?.ownerAccountId
                    if (!currentOwner) return res
                    return {
                      ...res,
                      items: res.items.filter((item) => item.value !== currentOwner),
                    }
                  }}
                  value={transferTargetId}
                  selectedLabel={transferTargetLabel}
                  placeholder={t('teams.selectUser')}
                  searchPlaceholder={t('combobox.searchUsers')}
                  testId='space-transfer-target-user'
                  onChange={(val, opt) => {
                    setTransferTargetId(val)
                    setTransferTargetLabel(opt?.label ?? '')
                  }}
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.transferKeepPreviousLabel')}</Label>
                <select
                  value={transferKeepAs}
                  onChange={(e) =>
                    setTransferKeepAs(e.target.value as 'editor' | 'viewer' | 'none')
                  }
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs'
                  data-testid='space-transfer-keep-as'
                >
                  <option value='editor'>{t('acl.presets.editor.name')}</option>
                  <option value='viewer'>{t('acl.presets.viewer.name')}</option>
                  <option value='none'>{t('spaces.transferKeepNone')}</option>
                </select>
              </div>
            </div>
            <DialogFooter>
              <Button variant='outline' onClick={() => setTransferSpace(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                disabled={!transferTargetId || transferMut.isPending}
                onClick={() => transferMut.mutate()}
                data-testid='space-transfer-submit'
              >
                {transferMut.isPending ? t('common.saving') : t('common.confirm')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <SpaceAccessDrawer space={accessSpace} onClose={() => setAccessSpace(null)} />

        <PropertySchemaSheet
          space={schemaSpace}
          open={schemaSpace !== null}
          onOpenChange={(o) => !o && setSchemaSpace(null)}
        />

        <ConfirmDialog
          open={archiveTarget !== null}
          onOpenChange={(o) => !o && setArchiveTarget(null)}
          destructive
          title={t('spaces.archive')}
          desc={t('spaces.archiveConfirm', { name: archiveTarget?.name || '' })}
          confirmText={t('spaces.archive')}
          cancelBtnText={t('common.cancel')}
          isLoading={archiveMut.isPending}
          handleConfirm={() => archiveTarget && archiveMut.mutate(archiveTarget.spaceId)}
        />

        <ConfirmDialog
          open={unarchiveTarget !== null}
          onOpenChange={(o) => !o && setUnarchiveTarget(null)}
          title={t('spaces.unarchive')}
          desc={t('spaces.unarchiveConfirm', { name: unarchiveTarget?.name || '' })}
          confirmText={t('spaces.unarchive')}
          cancelBtnText={t('common.cancel')}
          isLoading={unarchiveMut.isPending}
          handleConfirm={() => unarchiveTarget && unarchiveMut.mutate(unarchiveTarget.spaceId)}
        />
      </Main>
    </>
  )
}
