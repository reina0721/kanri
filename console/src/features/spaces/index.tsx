import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Archive,
  ArchiveRestore,
  Building2,
  ChevronLeft,
  ChevronRight,
  FileText,
  Folder,
  Pencil,
  Plus,
  Shield,
  ShieldCheck,
  SlidersHorizontal,
  Tag,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminTeamOptions } from '@/lib/entity-pickers'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { BlueprintsTab } from './blueprints-tab'
import { PropertySchemaSheet } from './property-schema-sheet'
import { SpaceAccessDrawer } from './space-access-drawer'
import { GlobalTemplatesTab } from './templates-tab'

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** idx
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

export function SpacesPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [statusFilter, setStatusFilter] = useState<'all' | 'active' | 'archived'>('all')
  const [search, setSearch] = useState('')
  const debouncedSearch = useDebouncedValue(search.trim(), 300)
  const [page, setPage] = useState(1)
  const pageSize = 20

  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<adminAPI.Space | null>(null)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [description, setDescription] = useState('')
  const [ownerTeamId, setOwnerTeamId] = useState('')
  const [ownerTeamLabel, setOwnerTeamLabel] = useState('')
  const [ownerTeamMemberPreset, setOwnerTeamMemberPreset] = useState('')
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
  const [archiveTarget, setArchiveTarget] = useState<adminAPI.Space | null>(null)
  const [unarchiveTarget, setUnarchiveTarget] = useState<adminAPI.Space | null>(null)

  const spacesQ = useQuery({
    queryKey: [
      'admin-spaces',
      { q: debouncedSearch, statusFilter, page, pageSize },
    ],
    queryFn: () =>
      adminAPI.adminListSpacesPaged({
        q: debouncedSearch || undefined,
        includeArchived: statusFilter !== 'active',
        page,
        pageSize,
      }),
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
    setOwnerTeamId('')
    setOwnerTeamLabel('')
    setOwnerTeamMemberPreset('')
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
    setOwnerTeamId(sp.ownerTeamId || '')
    setOwnerTeamLabel(
      sp.ownerTeamId ? sp.ownerTeamName || teamLabelsById[sp.ownerTeamId] || sp.ownerTeamId : '',
    )
    setOwnerTeamMemberPreset('')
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

  const saveMut = useMutation({
    mutationFn: async () => {
      const maxFileSizeBytes = maxFileSizeMB.trim()
        ? Math.max(0, Math.round(Number(maxFileSizeMB) * 1024 * 1024))
        : 0
      const quotaBytes = quotaGB.trim()
        ? Math.max(0, Math.round(Number(quotaGB) * 1024 * 1024 * 1024))
        : 0
      const warnPct = Math.min(100, Math.max(1, Number(quotaWarningPercent) || 80))

      if (editing) {
        const prevLabelId = editing.defaultSensitivityLabelId || ''
        const labelPatch =
          defaultSensitivityLabelId !== prevLabelId
            ? { defaultSensitivityLabelId: defaultSensitivityLabelId || '' }
            : {}
        return adminAPI.updateSpace(editing.spaceId, {
          name: name.trim(),
          description: description.trim(),
          ownerTeamId,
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
        ownerTeamId: ownerTeamId || undefined,
        ownerTeamMemberPreset:
          ownerTeamId && ownerTeamMemberPreset ? ownerTeamMemberPreset : undefined,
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
      void qc.invalidateQueries({ queryKey: ['admin-spaces'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-global'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const archiveMut = useMutation({
    mutationFn: (spaceId: string) => adminAPI.archiveSpace(spaceId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setArchiveTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-spaces'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-global'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const unarchiveMut = useMutation({
    mutationFn: (spaceId: string) => adminAPI.unarchiveSpace(spaceId),
    onSuccess: () => {
      toast.success(t('spaces.unarchivedToast'))
      setUnarchiveTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-spaces'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-global'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const pageMeta = spacesQ.data?.page
  const filteredSpaces = useMemo(() => {
    const spaces = spacesQ.data?.items ?? []
    return spaces.filter((sp) => {
      if (statusFilter === 'active' && sp.archivedAt) return false
      if (statusFilter === 'archived' && !sp.archivedAt) return false
      return true
    })
  }, [spacesQ.data?.items, statusFilter])

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('spaces.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('spaces.subtitle')}</p>
          </div>
          <Button onClick={openCreate} className='gap-1.5' data-testid='spaces-create-btn'>
            <Plus className='size-4' />
            <span>{t('spaces.createSpace')}</span>
          </Button>
        </div>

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
            <div className='flex flex-wrap items-center justify-between gap-3'>
              <div className='flex items-center gap-1.5'>
                {(['all', 'active', 'archived'] as const).map((st) => (
                  <Button
                    key={st}
                    size='sm'
                    variant={statusFilter === st ? 'default' : 'outline'}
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
              </div>
              <Input
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value)
                  setPage(1)
                }}
                placeholder={t('spaces.searchPlaceholder')}
                className='max-w-xs'
                data-testid='spaces-search-input'
              />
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
                <TableBody>
                  {filteredSpaces.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} className='py-8 text-center text-muted-foreground'>
                        {spacesQ.isLoading ? t('common.loading') : t('common.empty')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    filteredSpaces.map((sp) => {
                      const ownerTeamName = sp.ownerTeamId
                        ? sp.ownerTeamName || teamLabelsById[sp.ownerTeamId] || sp.ownerTeamId
                        : ''
                      const creatorDisplay = sp.ownerAccountName
                        ? sp.ownerAccountUsername && sp.ownerAccountName !== sp.ownerAccountUsername
                          ? `${sp.ownerAccountName} (@${sp.ownerAccountUsername})`
                          : sp.ownerAccountName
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
                      return (
                        <TableRow key={sp.spaceId} data-testid={`space-row-${sp.slug}`}>
                          <TableCell>
                            <div className='font-medium'>{sp.name}</div>
                            <div className='font-mono text-xs text-muted-foreground'>
                              /{sp.slug} · Rev #{sp.headRevision}
                            </div>
                            {sp.description && (
                              <p className='mt-0.5 max-w-xs truncate text-xs text-muted-foreground'>
                                {sp.description}
                              </p>
                            )}
                          </TableCell>
                          <TableCell className='space-y-1 text-xs'>
                            {ownerTeamName ? (
                              <Badge variant='secondary' className='gap-1 text-[11px]'>
                                <Building2 className='size-3' />
                                {ownerTeamName}
                              </Badge>
                            ) : (
                              <span className='text-muted-foreground'>
                                {t('spaces.noOwnerTeam')}
                              </span>
                            )}
                            <div
                              className='text-[11px] text-muted-foreground'
                              title={sp.ownerAccountId}
                            >
                              {t('spaces.creatorLabel')}: {creatorDisplay}
                            </div>
                          </TableCell>
                          <TableCell className='space-y-1 text-xs'>
                            <div className='flex items-center gap-3 text-muted-foreground'>
                              <span className='inline-flex items-center gap-1'>
                                <Folder className='size-3.5' />
                                {sp.folderCount ?? 0}
                              </span>
                              <span className='inline-flex items-center gap-1'>
                                <FileText className='size-3.5' />
                                {sp.fileCount ?? 0}
                              </span>
                            </div>
                            <div className='font-mono text-[11px]'>
                              {formatBytes(usedBytes)}
                              {quotaBytes > 0 ? ` / ${formatBytes(quotaBytes)} (${pct}%)` : ''}
                            </div>
                            {quotaBytes > 0 && (
                              <div className='h-1.5 w-28 overflow-hidden rounded-full bg-muted'>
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
                              <Badge variant='outline' className='text-[10px]'>
                                {sp.trashRetentionDays}d
                              </Badge>
                              {sp.maxFileSizeBytes && sp.maxFileSizeBytes > 0 ? (
                                <Badge variant='outline' className='font-mono text-[10px]'>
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
                            <div className='flex flex-wrap justify-end gap-1'>
                              <Button
                                size='sm'
                                variant='secondary'
                                className='h-7 gap-1 text-xs'
                                onClick={() => setAccessSpace(sp)}
                                data-testid={`space-access-${sp.slug}`}
                              >
                                <Shield className='size-3.5 text-primary' />
                                <span>{t('spaces.access.openBtn')}</span>
                              </Button>
                              <Button
                                size='sm'
                                variant='outline'
                                className='h-7 gap-1 text-xs'
                                onClick={() => setSchemaSpace(sp)}
                                data-testid={`space-schema-${sp.slug}`}
                              >
                                <SlidersHorizontal className='size-3.5' />
                                <span>{t('spaces.schema.openBtn')}</span>
                              </Button>
                              <Button
                                size='sm'
                                variant='outline'
                                className='h-7 gap-1 text-xs'
                                onClick={() => openEdit(sp)}
                              >
                                <Pencil className='size-3.5' />
                                <span>{t('common.edit')}</span>
                              </Button>
                              {sp.archivedAt ? (
                                <Button
                                  size='sm'
                                  variant='outline'
                                  className='h-7 gap-1 text-xs text-emerald-700 dark:text-emerald-300'
                                  onClick={() => setUnarchiveTarget(sp)}
                                  data-testid={`space-unarchive-${sp.slug}`}
                                >
                                  <ArchiveRestore className='size-3.5' />
                                  <span>{t('spaces.unarchive')}</span>
                                </Button>
                              ) : (
                                <Button
                                  size='sm'
                                  variant='ghost'
                                  className='h-7 gap-1 text-xs text-destructive'
                                  onClick={() => setArchiveTarget(sp)}
                                  data-testid={`space-archive-${sp.slug}`}
                                >
                                  <Archive className='size-3.5' />
                                  <span>{t('spaces.archive')}</span>
                                </Button>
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

        <Dialog open={modalOpen} onOpenChange={setModalOpen}>
          <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-lg'>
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
                {!editing ? (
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
                ) : (
                  <div className='space-y-1'>
                    <Label>{t('spaces.ownerTeamLabel')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='spaces-owner-team'
                      fetchPage={fetchAdminTeamOptions}
                      value={ownerTeamId}
                      selectedLabel={ownerTeamLabel}
                      placeholder={t('spaces.noOwnerTeam')}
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
                  </div>
                )}
              </div>

              {!editing && (
                <div className='space-y-3'>
                  <div className='space-y-1'>
                    <Label>{t('spaces.ownerTeamLabel')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='spaces-owner-team'
                      fetchPage={fetchAdminTeamOptions}
                      value={ownerTeamId}
                      selectedLabel={ownerTeamLabel}
                      placeholder={t('spaces.noOwnerTeam')}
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

                  {ownerTeamId && (
                    <div className='space-y-1 rounded-md border bg-muted/20 p-3'>
                      <Label className='text-xs'>{t('spaces.ownerTeamMemberPresetLabel')}</Label>
                      <select
                        value={ownerTeamMemberPreset}
                        onChange={(e) => setOwnerTeamMemberPreset(e.target.value)}
                        className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs'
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
