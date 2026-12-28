'use client'

import '../i18n'
import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Link, useAppRouter as useRouter, useSearchParams } from '@/lib/navigation'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Archive,
  ArchiveRestore,
  ArrowLeft,
  Check,
  Copy,
  FileCode2,
  HardDrive,
  History,
  Import,
  KeyRound,
  ListChecks,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  RotateCw,
  Send,
  Settings,
  ShieldAlert,
  SlidersHorizontal,
  Trash2,
  Webhook,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  mapApiError,
  nodesAPI,
  spacesAPI,
  type SpaceCreatePolicy,
} from '@/lib/api'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceTabsStore } from '@/features/shell-power/tabsStore'
import { copyTextToClipboard, formatBytes, formatDateTime } from '@/lib/utils'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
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
import { Textarea } from '@/components/ui/textarea'
import {
  createSpaceWebhook,
  deleteSpaceWebhook,
  getSpacePropertySchema,
  getSpaceUsageDetailed,
  listSensitivityLabels,
  listSpaceWebhookDeliveries,
  listSpaceWebhooks,
  putSpacePropertySchema,
  redeliverSpaceWebhook,
  rotateSpaceWebhookSecret,
  SPACE_WEBHOOK_EVENT_PATTERNS,
  testSpaceWebhook,
  updateSpaceWebhook,
} from '../api'
import {
  getNodeVersionNo,
  hasCapability,
  type PropertyFieldDef,
  type SensitivityLabel,
  type SpaceExtended,
  type SpaceNodeExtended,
  type SpaceStorageUsageDetailed,
  type WebhookDelivery,
  type WebhookSubscription,
} from '../types'
import {
  UPLOAD_IGNORE_PRESETS,
  type UploadIgnorePresetId,
} from '../upload/ignoreRules'
import { IgnoreRulesEditor } from '../upload/IgnoreRulesEditor'
import { ImportWizardDialog } from '../components/ImportWizardDialog'
import { SpaceTemplatesManager } from '../components/ManageTemplatesDialog'
import { ProgressBar } from '../components/ProgressBar'

const PROPERTY_FIELD_TYPES = [
  'text',
  'number',
  'select',
  'date',
  'boolean',
  'user',
] as const

interface EditablePropertyField {
  key: string
  label: string
  type: string
  required: boolean
  optionsText: string
}

function toEditableFields(fields: PropertyFieldDef[]): EditablePropertyField[] {
  return fields.map((f) => ({
    key: f.key,
    label: f.label,
    type: f.type || 'text',
    required: Boolean(f.required),
    optionsText: (f.options ?? []).join(', '),
  }))
}

function formatJsonPretty(raw?: string): string {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

export function SpaceSettingsView({ spaceId }: { spaceId: string }) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const searchParams = useSearchParams()
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()

  const sensitivityLabelsEnabled = Boolean(siteConfig.features.sensitivityLabelsEnabled)
  const importEnabled = Boolean(siteConfig.features.importEnabled)

  const initialTabParam = searchParams.get('tab') || 'general'
  const validTab = ['general', 'upload-rules', 'usage', 'webhooks', 'schema'].includes(
    initialTabParam,
  )
    ? initialTabParam
    : 'general'
  const [activeTab, setActiveTab] = useState(validTab)
  const [importWizardOpen, setImportWizardOpen] = useState(initialTabParam === 'imports')

  const tabParam = searchParams.get('tab') || ''

  useEffect(() => {
    if (!tabParam) return
    if (tabParam === 'imports') {
      if (importEnabled) {
        setImportWizardOpen(true)
      }
      return
    }
    if (['general', 'upload-rules', 'usage', 'webhooks', 'schema'].includes(tabParam)) {
      setActiveTab(tabParam)
    }
  }, [tabParam, importEnabled])

  const [loading, setLoading] = useState(true)
  const [space, setSpace] = useState<SpaceExtended | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [createPolicy, setCreatePolicy] = useState<SpaceCreatePolicy | null>(null)

  const managedTeams = createPolicy?.managedTeams ?? []
  const canEditStewardship = managedTeams.length > 0
  const canEditCoOwners =
    managedTeams.length > 1 &&
    (Boolean(createPolicy?.isAdminWriter) || createPolicy?.allowCrossDepartmentSpaces !== false)

  // Tab 1: General, Stewardship & Co-Governance
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [icon, setIcon] = useState('')
  const [homeAnnouncement, setHomeAnnouncement] = useState('')
  const [trashRetentionDays, setTrashRetentionDays] = useState('30')
  const [maxFileSizeMb, setMaxFileSizeMb] = useState('0')
  const [watermarkEnabled, setWatermarkEnabled] = useState(false)
  const [watermarkOnDownload, setWatermarkOnDownload] = useState(false)
  const [watermarkTemplate, setWatermarkTemplate] = useState('')
  const [defaultSensitivityLabelId, setDefaultSensitivityLabelId] = useState('')
  const [ownerTeamId, setOwnerTeamId] = useState('')
  const [coOwnerTeamIds, setCoOwnerTeamIds] = useState<string[]>([])
  const [syncDepartmentAcl, setSyncDepartmentAcl] = useState<'add_new' | 'replace_old' | 'none'>(
    'add_new',
  )
  const [sensitivityLabels, setSensitivityLabels] = useState<SensitivityLabel[]>([])
  const [savingGeneral, setSavingGeneral] = useState(false)
  const [archiveConfirmOpen, setArchiveConfirmOpen] = useState(false)
  const [archiving, setArchiving] = useState(false)

  // Tab 2: Upload Ignore Rules
  const [spaceIgnorePatterns, setSpaceIgnorePatterns] = useState('')
  const [spaceIgnorePresets, setSpaceIgnorePresets] = useState<UploadIgnorePresetId[]>([])
  const [spaceIgnoreEnforced, setSpaceIgnoreEnforced] = useState(false)
  const [savingIgnoreRules, setSavingIgnoreRules] = useState(false)
  const [syncingIgnoreFile, setSyncingIgnoreFile] = useState(false)

  // Tab 3: Storage Quota Breakdown
  const [usage, setUsage] = useState<SpaceStorageUsageDetailed | null>(null)
  const [loadingUsage, setLoadingUsage] = useState(false)

  // Tab 4: Space Webhooks
  const [webhooks, setWebhooks] = useState<WebhookSubscription[]>([])
  const [loadingWebhooks, setLoadingWebhooks] = useState(false)
  const [webhookDialogOpen, setWebhookDialogOpen] = useState(false)
  const [editingWebhook, setEditingWebhook] = useState<WebhookSubscription | null>(null)
  const [whName, setWhName] = useState('')
  const [whUrl, setWhUrl] = useState('')
  const [whEvents, setWhEvents] = useState<string[]>(['node.*'])
  const [whEnabled, setWhEnabled] = useState(true)
  const [savingWebhook, setSavingWebhook] = useState(false)
  const [deleteWebhookTarget, setDeleteWebhookTarget] = useState<WebhookSubscription | null>(null)
  const [rotateWebhookTarget, setRotateWebhookTarget] = useState<WebhookSubscription | null>(null)
  const [revealedSecret, setRevealedSecret] = useState<{ name: string; secret: string } | null>(
    null,
  )
  const [copiedSecret, setCopiedSecret] = useState(false)
  const [testingWebhookId, setTestingWebhookId] = useState<string | null>(null)

  const [deliveriesTarget, setDeliveriesTarget] = useState<WebhookSubscription | null>(null)
  const [deliveries, setDeliveries] = useState<WebhookDelivery[]>([])
  const [loadingDeliveries, setLoadingDeliveries] = useState(false)
  const [redeliveringId, setRedeliveringId] = useState<string | null>(null)
  const [expandedDeliveryId, setExpandedDeliveryId] = useState<string | null>(null)

  // Tab 5: Custom Structured Property Schemas & Templates
  const [schemaFields, setSchemaFields] = useState<EditablePropertyField[]>([])
  const [loadingSchema, setLoadingSchema] = useState(false)
  const [savingSchema, setSavingSchema] = useState(false)

  const hydrateFormFromSpace = useCallback((sp: SpaceExtended) => {
    setName(sp.name)
    setDescription(sp.description || '')
    setIcon(sp.icon || '')
    setHomeAnnouncement(sp.homeAnnouncement || '')
    setTrashRetentionDays(String(sp.trashRetentionDays || 30))
    setMaxFileSizeMb(
      sp.maxFileSizeBytes && sp.maxFileSizeBytes > 0
        ? String(Math.round(sp.maxFileSizeBytes / (1024 * 1024)))
        : '0',
    )
    setWatermarkEnabled(Boolean(sp.watermarkEnabled))
    setWatermarkOnDownload(Boolean(sp.watermarkOnDownload))
    setWatermarkTemplate(sp.watermarkTemplate || '')
    setDefaultSensitivityLabelId(sp.defaultSensitivityLabelId || '')
    setOwnerTeamId(sp.ownerTeamId || '')
    setCoOwnerTeamIds(sp.coOwnerTeamIds ?? [])
    setSpaceIgnorePatterns(sp.uploadIgnorePatterns || '')
    const validPresetIds = new Set<string>(UPLOAD_IGNORE_PRESETS.map((p) => p.id))
    setSpaceIgnorePresets(
      (sp.uploadIgnorePresets ?? []).filter((p) =>
        validPresetIds.has(p),
      ) as UploadIgnorePresetId[],
    )
    setSpaceIgnoreEnforced(Boolean(sp.uploadIgnoreEnforced))
  }, [])

  const fetchSpace = useCallback(async () => {
    if (!spaceId) return
    setLoading(true)
    setLoadError(null)
    try {
      const sp = (await spacesAPI.getSpace(spaceId)) as SpaceExtended
      setSpace(sp)
      hydrateFormFromSpace(sp)
    } catch (err) {
      setLoadError(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [spaceId, hydrateFormFromSpace, t])

  useEffect(() => {
    void fetchSpace()
  }, [fetchSpace])

  useEffect(() => {
    const ctrl = new AbortController()
    spacesAPI
      .getSpaceCreatePolicy(ctrl.signal)
      .then((pol) => {
        if (!ctrl.signal.aborted) setCreatePolicy(pol)
      })
      .catch(() => {})
    return () => ctrl.abort()
  }, [])

  useEffect(() => {
    if (!sensitivityLabelsEnabled) return
    const ctrl = new AbortController()
    listSensitivityLabels(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted && res.enabled) setSensitivityLabels(res.items)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setSensitivityLabels([])
      })
    return () => ctrl.abort()
  }, [sensitivityLabelsEnabled])

  const loadUsage = useCallback(async () => {
    if (!spaceId) return
    setLoadingUsage(true)
    try {
      const res = await getSpaceUsageDetailed(spaceId)
      setUsage(res)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoadingUsage(false)
    }
  }, [spaceId, t])

  const loadWebhooks = useCallback(async () => {
    if (!spaceId) return
    setLoadingWebhooks(true)
    try {
      const items = await listSpaceWebhooks(spaceId)
      setWebhooks(items)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoadingWebhooks(false)
    }
  }, [spaceId, t])

  const loadSchema = useCallback(async () => {
    if (!spaceId) return
    setLoadingSchema(true)
    try {
      const schema = await getSpacePropertySchema(spaceId)
      setSchemaFields(toEditableFields(schema.fields ?? []))
    } catch {
      setSchemaFields([])
    } finally {
      setLoadingSchema(false)
    }
  }, [spaceId])

  const canManage = Boolean(
    space &&
      (!space.effectiveCapabilities || hasCapability(space.effectiveCapabilities, 'manage_acl')),
  )

  useEffect(() => {
    if (!canManage) return
    void loadUsage()
    void loadWebhooks()
    void loadSchema()
  }, [canManage, loadUsage, loadWebhooks, loadSchema])

  const handleSaveGeneral = async (e: FormEvent) => {
    e.preventDefault()
    if (!space || !name.trim()) return
    setSavingGeneral(true)
    try {
      const retention = Number.parseInt(trashRetentionDays, 10)
      const maxMb = Number.parseFloat(maxFileSizeMb)
      const cleanCoOwnerIds = coOwnerTeamIds.filter((id) => id && id !== ownerTeamId)
      const prevOwnerTeam = space.ownerTeamId || ''
      const prevCoOwners = (space.coOwnerTeamIds ?? []).join(',')
      const stewardshipChanged =
        canEditStewardship &&
        (ownerTeamId !== prevOwnerTeam || cleanCoOwnerIds.join(',') !== prevCoOwners)

      const updated = (await spacesAPI.updateSpace(space.spaceId, {
        name: name.trim(),
        description: description.trim(),
        icon: icon.trim(),
        homeAnnouncement: homeAnnouncement.trim(),
        trashRetentionDays: Number.isFinite(retention) && retention > 0 ? retention : undefined,
        maxFileSizeBytes:
          Number.isFinite(maxMb) && maxMb >= 0 ? Math.round(maxMb * 1024 * 1024) : undefined,
        watermarkEnabled,
        watermarkOnDownload,
        watermarkTemplate: watermarkTemplate.trim(),
        ...(sensitivityLabelsEnabled
          ? { defaultSensitivityLabelId: defaultSensitivityLabelId || null }
          : {}),
        ...(stewardshipChanged
          ? {
              ownerTeamId,
              coOwnerTeamIds: cleanCoOwnerIds,
              syncDepartmentAcl,
            }
          : {}),
      })) as SpaceExtended
      setSpace(updated)
      hydrateFormFromSpace(updated)
      useWorkspaceTabsStore.getState().renameSpaceTab(space.spaceId, updated.name)
      await queryClient.invalidateQueries({ queryKey: ['space', space.spaceId] })
      await queryClient.invalidateQueries({ queryKey: ['spaces'] })
      toast.success(t('space.updated'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingGeneral(false)
    }
  }

  const handleToggleArchive = async () => {
    if (!space) return
    setArchiving(true)
    try {
      if (space.archived || space.archivedAt) {
        const restored = (await spacesAPI.unarchiveSpace(space.spaceId)) as SpaceExtended
        setSpace(restored)
        await queryClient.invalidateQueries({ queryKey: ['space', space.spaceId] })
        await queryClient.invalidateQueries({ queryKey: ['spaces'] })
        toast.success(t('spaceSettings.unarchivedToast'))
      } else {
        await spacesAPI.archiveSpace(space.spaceId)
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: ['space', space.spaceId] }),
          queryClient.invalidateQueries({ queryKey: ['spaces'] }),
        ])
        toast.success(t('spaceSettings.archivedToast'))
        router.push('/spaces')
      }
      setArchiveConfirmOpen(false)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setArchiving(false)
    }
  }

  const handleSaveIgnoreRules = async (e: FormEvent) => {
    e.preventDefault()
    if (!space) return
    setSavingIgnoreRules(true)
    try {
      const updated = (await spacesAPI.updateSpace(space.spaceId, {
        uploadIgnorePatterns: spaceIgnorePatterns,
        uploadIgnorePresets: spaceIgnorePresets,
        uploadIgnoreEnforced: spaceIgnoreEnforced,
      })) as SpaceExtended
      setSpace(updated)
      hydrateFormFromSpace(updated)
      await queryClient.invalidateQueries({ queryKey: ['space', space.spaceId] })
      toast.success(t('uploadRules.rulesSavedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingIgnoreRules(false)
    }
  }

  const handleSyncKanriignoreFile = async () => {
    if (!space) return
    setSyncingIgnoreFile(true)
    try {
      const rootTree = await nodesAPI.listTree(space.spaceId, { page: 1, pageSize: 100 })
      const existing = rootTree.items.find(
        (n) => n.kind === 'file' && n.name.toLowerCase() === '.kanriignore',
      ) as SpaceNodeExtended | undefined
      const body = `${spaceIgnorePatterns.trimEnd()}\n`
      if (existing) {
        await nodesAPI.updateFileContent(space.spaceId, existing.nodeId, {
          baseVersionNo: getNodeVersionNo(existing),
          content: body,
          mimeType: 'text/plain',
          changeNote: 'Synced .kanriignore from space settings',
        })
      } else {
        await nodesAPI.createFile(space.spaceId, {
          name: '.kanriignore',
          content: body,
          mimeType: 'text/plain',
          changeNote: 'Created .kanriignore from space settings',
        })
      }
      await queryClient.invalidateQueries({ queryKey: ['tree', space.spaceId] })
      toast.success(t('uploadRules.kanriignoreFileCreatedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSyncingIgnoreFile(false)
    }
  }

  // Webhooks CRUD
  const openCreateWebhook = () => {
    setEditingWebhook(null)
    setWhName('')
    setWhUrl('')
    setWhEvents(['node.*'])
    setWhEnabled(true)
    setWebhookDialogOpen(true)
  }

  const openEditWebhook = (wh: WebhookSubscription) => {
    setEditingWebhook(wh)
    setWhName(wh.name)
    setWhUrl(wh.url)
    setWhEvents(wh.events?.length ? wh.events : ['*'])
    setWhEnabled(wh.enabled)
    setWebhookDialogOpen(true)
  }

  const toggleWebhookEvent = (evt: string) => {
    setWhEvents((prev) => (prev.includes(evt) ? prev.filter((x) => x !== evt) : [...prev, evt]))
  }

  const handleSaveWebhook = async (e: FormEvent) => {
    e.preventDefault()
    if (!space || !whName.trim() || !whUrl.trim()) return
    setSavingWebhook(true)
    try {
      const eventsToSend = whEvents.length > 0 ? whEvents : ['*']
      if (editingWebhook) {
        await updateSpaceWebhook(space.spaceId, editingWebhook.webhookId, {
          name: whName.trim(),
          url: whUrl.trim(),
          events: eventsToSend,
          enabled: whEnabled,
        })
        toast.success(t('spaceSettings.webhookUpdated'))
      } else {
        const created = await createSpaceWebhook(space.spaceId, {
          name: whName.trim(),
          url: whUrl.trim(),
          events: eventsToSend,
          enabled: whEnabled,
        })
        if (created.secret) {
          setRevealedSecret({ name: created.name, secret: created.secret })
          setCopiedSecret(false)
        }
        toast.success(t('spaceSettings.webhookCreated'))
      }
      setWebhookDialogOpen(false)
      await loadWebhooks()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingWebhook(false)
    }
  }

  const executeDeleteWebhook = async () => {
    if (!space || !deleteWebhookTarget) return
    try {
      await deleteSpaceWebhook(space.spaceId, deleteWebhookTarget.webhookId)
      setWebhooks((prev) => prev.filter((w) => w.webhookId !== deleteWebhookTarget.webhookId))
      setDeleteWebhookTarget(null)
      toast.success(t('spaceSettings.webhookDeleted'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const executeRotateSecret = async () => {
    if (!space || !rotateWebhookTarget) return
    try {
      const updated = await rotateSpaceWebhookSecret(space.spaceId, rotateWebhookTarget.webhookId)
      setRotateWebhookTarget(null)
      if (updated.secret) {
        setRevealedSecret({ name: updated.name, secret: updated.secret })
        setCopiedSecret(false)
      }
      await loadWebhooks()
      toast.success(t('spaceSettings.webhookSecretRotated'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleTestWebhook = async (wh: WebhookSubscription) => {
    if (!space) return
    setTestingWebhookId(wh.webhookId)
    try {
      const del = await testSpaceWebhook(space.spaceId, wh.webhookId)
      if (del.status === 'succeeded') {
        toast.success(t('spaceSettings.webhookTestSuccess', { statusCode: del.statusCode || 200 }))
      } else {
        toast.error(del.errorMessage || t('spaceSettings.webhookTestFailed'))
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setTestingWebhookId(null)
    }
  }

  const openDeliveries = async (wh: WebhookSubscription) => {
    if (!space) return
    setDeliveriesTarget(wh)
    setExpandedDeliveryId(null)
    setLoadingDeliveries(true)
    try {
      const res = await listSpaceWebhookDeliveries(space.spaceId, wh.webhookId)
      setDeliveries(res.deliveries)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
      setDeliveries([])
    } finally {
      setLoadingDeliveries(false)
    }
  }

  const handleRedeliver = async (deliveryId: string) => {
    if (!space || !deliveriesTarget) return
    setRedeliveringId(deliveryId)
    try {
      await redeliverSpaceWebhook(space.spaceId, deliveriesTarget.webhookId, deliveryId)
      toast.success(t('spaceSettings.webhookRedelivered'))
      await openDeliveries(deliveriesTarget)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setRedeliveringId(null)
    }
  }

  // Property Schema CRUD
  const addSchemaField = () => {
    setSchemaFields((prev) => [
      ...prev,
      { key: '', label: '', type: 'text', required: false, optionsText: '' },
    ])
  }

  const updateSchemaField = (idx: number, patch: Partial<EditablePropertyField>) => {
    setSchemaFields((prev) => prev.map((f, i) => (i === idx ? { ...f, ...patch } : f)))
  }

  const removeSchemaField = (idx: number) => {
    setSchemaFields((prev) => prev.filter((_, i) => i !== idx))
  }

  const handleSaveSchema = async (e: FormEvent) => {
    e.preventDefault()
    if (!space) return
    const payload: PropertyFieldDef[] = schemaFields
      .filter((f) => f.key.trim() && f.label.trim())
      .map((f) => {
        const opts = f.optionsText
          .split(',')
          .map((o) => o.trim())
          .filter(Boolean)
        return {
          key: f.key.trim(),
          label: f.label.trim(),
          type: f.type,
          required: f.required,
          ...(opts.length > 0 ? { options: opts } : {}),
        }
      })
    setSavingSchema(true)
    try {
      const saved = await putSpacePropertySchema(space.spaceId, payload)
      setSchemaFields(toEditableFields(saved.fields ?? []))
      await queryClient.invalidateQueries({
        queryKey: ['space-property-schema', space.spaceId],
      })
      toast.success(t('spaceSettings.schemaSaved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingSchema(false)
    }
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center py-20 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  if (loadError || !space) {
    return (
      <div className="mx-auto max-w-2xl space-y-3 px-6 py-16 text-center">
        <p className="text-sm text-destructive">{loadError || t('common.unknownError')}</p>
        <Button variant="outline" size="sm" asChild>
          <Link href="/spaces">{t('shell.rail.spaces')}</Link>
        </Button>
      </div>
    )
  }

  if (!canManage) {
    return (
      <div className="mx-auto max-w-2xl space-y-3 px-6 py-16 text-center">
        <ShieldAlert className="mx-auto size-10 text-muted-foreground/60" />
        <h1 className="text-lg font-semibold">{t('spaceSettings.noPermissionTitle')}</h1>
        <p className="text-sm text-muted-foreground">{t('spaceSettings.noPermissionDesc')}</p>
        <Button variant="outline" size="sm" asChild>
          <Link href={`/s/${space.spaceId}`}>{t('common.back')}</Link>
        </Button>
      </div>
    )
  }

  const isArchived = Boolean(space.archived || space.archivedAt)
  const logicalUsed = usage?.logicalUsedBytes ?? usage?.usedBytes ?? 0
  const totalLogical = usage?.totalLogicalBytes ?? logicalUsed
  const effectiveQuota = usage?.effectiveQuotaBytes ?? usage?.quotaBytes ?? 0
  const usagePct =
    usage?.usagePercent ??
    (effectiveQuota > 0 ? Math.min(100, Math.round((totalLogical / effectiveQuota) * 100)) : 0)

  return (
    <div
      className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8"
      data-testid="space-settings-page"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <Settings className="size-5 text-primary" />
            <h1 className="text-2xl font-semibold tracking-tight">
              {t('nav.spaceSettings')} · {space.name}
            </h1>
            {isArchived && <Badge variant="warning">{t('spaceSettings.archivedBadge')}</Badge>}
          </div>
          <p className="font-mono text-xs text-muted-foreground">{space.slug}</p>
        </div>
        <div className="flex items-center gap-2">
          {importEnabled && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setImportWizardOpen(true)}
            >
              <Import className="size-3.5" />
              <span>{t('imports.openWizardBtn')}</span>
            </Button>
          )}
          <Button variant="outline" size="sm" asChild>
            <Link href={`/s/${space.spaceId}`}>
              <ArrowLeft className="size-3.5" />
              <span>{t('common.back')}</span>
            </Link>
          </Button>
        </div>
      </div>

      <Tabs value={activeTab} onValueChange={setActiveTab} className="space-y-4">
        <TabsList className="grid h-auto w-full grid-cols-2 sm:grid-cols-5">
          <TabsTrigger value="general" className="gap-1.5" data-testid="space-settings-tab-general">
            <Settings className="size-3.5" />
            <span className="truncate">{t('spaceSettings.tabGeneral')}</span>
          </TabsTrigger>
          <TabsTrigger
            value="upload-rules"
            className="gap-1.5"
            data-testid="space-settings-tab-upload-rules"
          >
            <SlidersHorizontal className="size-3.5" />
            <span className="truncate">{t('uploadRules.tabLabel')}</span>
          </TabsTrigger>
          <TabsTrigger value="usage" className="gap-1.5" data-testid="space-settings-tab-usage">
            <HardDrive className="size-3.5" />
            <span className="truncate">{t('spaceSettings.tabUsage')}</span>
          </TabsTrigger>
          <TabsTrigger
            value="webhooks"
            className="gap-1.5"
            data-testid="space-settings-tab-webhooks"
          >
            <Webhook className="size-3.5" />
            <span className="truncate">{t('spaceSettings.tabWebhooks')}</span>
          </TabsTrigger>
          <TabsTrigger value="schema" className="gap-1.5" data-testid="space-settings-tab-schema">
            <ListChecks className="size-3.5" />
            <span className="truncate">{t('spacesDrive.schemaAndTemplatesTab')}</span>
          </TabsTrigger>
        </TabsList>

        {/* TAB 1: GENERAL, STEWARDSHIP & CO-GOVERNANCE */}
        <TabsContent value="general" className="space-y-6">
          <form
            onSubmit={(e) => void handleSaveGeneral(e)}
            className="space-y-5 rounded-xl border bg-card p-6"
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="ss-name">{t('space.name')}</Label>
                <Input
                  id="ss-name"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  data-testid="space-settings-name"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="ss-icon">{t('spaceSettings.iconLabel')}</Label>
                <Input
                  id="ss-icon"
                  value={icon}
                  onChange={(e) => setIcon(e.target.value)}
                  placeholder="book-open"
                />
              </div>
              <div className="space-y-1.5 sm:col-span-2">
                <Label htmlFor="ss-desc">{t('space.description')}</Label>
                <Textarea
                  id="ss-desc"
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  rows={2}
                />
              </div>
              <div className="space-y-1.5 sm:col-span-2">
                <Label htmlFor="ss-announcement">{t('spacesDrive.homeAnnouncementLabel')}</Label>
                <Textarea
                  id="ss-announcement"
                  value={homeAnnouncement}
                  onChange={(e) => setHomeAnnouncement(e.target.value)}
                  placeholder={t('spacesDrive.homeAnnouncementPlaceholder')}
                  rows={2}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="ss-trash-days">{t('space.trashRetentionDays')}</Label>
                <Input
                  id="ss-trash-days"
                  type="number"
                  min="1"
                  max="3650"
                  value={trashRetentionDays}
                  onChange={(e) => setTrashRetentionDays(e.target.value)}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="ss-max-size">{t('spaceSettings.maxFileSizeMbLabel')}</Label>
                <Input
                  id="ss-max-size"
                  type="number"
                  min="0"
                  value={maxFileSizeMb}
                  onChange={(e) => setMaxFileSizeMb(e.target.value)}
                />
              </div>
            </div>

            {/* Watermark & DLP */}
            <div className="space-y-3 border-t pt-4">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <Label className="text-sm font-medium">{t('space.watermarkEnabled')}</Label>
                  <p className="text-xs text-muted-foreground">
                    {t('spaceSettings.watermarkEnabledDesc')}
                  </p>
                </div>
                <Switch
                  checked={watermarkEnabled}
                  onCheckedChange={setWatermarkEnabled}
                  aria-label={t('space.watermarkEnabled')}
                  data-testid="space-settings-watermark-switch"
                />
              </div>

              <div className="flex items-center justify-between gap-3">
                <div>
                  <Label className="text-sm font-medium">
                    {t('spaceSettings.watermarkOnDownloadLabel')}
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    {t('spaceSettings.watermarkOnDownloadDesc')}
                  </p>
                </div>
                <Switch
                  checked={watermarkOnDownload}
                  onCheckedChange={setWatermarkOnDownload}
                  aria-label={t('spaceSettings.watermarkOnDownloadLabel')}
                  data-testid="space-settings-watermark-download-switch"
                />
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="ss-wm-template">{t('space.watermarkTemplate')}</Label>
                <Input
                  id="ss-wm-template"
                  value={watermarkTemplate}
                  onChange={(e) => setWatermarkTemplate(e.target.value)}
                  placeholder="{{user.displayName}} · {{date}}"
                />
              </div>

              {sensitivityLabelsEnabled && (
                <div className="space-y-1.5">
                  <Label htmlFor="ss-sensitivity-label">
                    {t('spaceSettings.defaultSensitivityLabel')}
                  </Label>
                  <select
                    id="ss-sensitivity-label"
                    value={defaultSensitivityLabelId}
                    onChange={(e) => setDefaultSensitivityLabelId(e.target.value)}
                    data-testid="space-settings-sensitivity-select"
                    className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
                  >
                    <option value="">{t('spaceSettings.noDefaultLabel')}</option>
                    {sensitivityLabels.map((lbl) => (
                      <option key={lbl.labelId} value={lbl.labelId}>
                        {lbl.name}
                      </option>
                    ))}
                  </select>
                </div>
              )}
            </div>

            {/* Ownership, Stewardship & Co-Governance */}
            <div className="space-y-3 border-t pt-4" data-testid="space-settings-stewardship">
              <div className="space-y-0.5">
                <h3 className="text-sm font-semibold">{t('spaceSettings.stewardshipTitle')}</h3>
                <p className="text-xs text-muted-foreground">{t('spaceSettings.stewardshipDesc')}</p>
              </div>

              {space.governanceHealth && space.governanceHealth.status !== 'healthy' && (
                <div
                  className={`space-y-1 rounded-lg border p-3 text-xs ${
                    space.governanceHealth.status === 'orphan'
                      ? 'border-destructive/40 bg-destructive/10 text-destructive'
                      : 'border-amber-500/40 bg-amber-500/10 text-amber-900 dark:text-amber-200'
                  }`}
                  data-testid="space-settings-health-banner"
                >
                  <p className="font-semibold">
                    {space.governanceHealth.status === 'orphan'
                      ? t('space.health.orphanTitle')
                      : t('space.health.warningTitle')}
                  </p>
                  <ul className="list-disc space-y-0.5 pl-4">
                    {space.governanceHealth.issues.map((issue) => (
                      <li key={issue}>
                        {t(`space.health.issues.${issue}`, { defaultValue: issue })}
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              <div className="grid gap-3 rounded-lg border bg-muted/20 p-3 text-xs sm:grid-cols-2">
                <div>
                  <span className="text-muted-foreground">{t('spaceSettings.creatorLabel')}: </span>
                  <span className="font-medium">
                    {space.ownerAccountStatus && space.ownerAccountStatus !== 'active'
                      ? t('space.deletedAccountFallback')
                      : space.ownerAccountName ||
                        space.ownerAccountUsername ||
                        t('space.deletedAccountFallback')}
                  </span>
                </div>
                <div>
                  <span className="text-muted-foreground">
                    {t('spaceSettings.publicAccessStatusLabel')}:{' '}
                  </span>
                  <span className="font-medium">
                    {t(`space.publicAccess.${space.publicAccessLevel || 'none'}`, {
                      defaultValue: space.publicAccessLevel || 'none',
                    })}
                  </span>
                </div>
                {!canEditStewardship && (
                  <div className="sm:col-span-2">
                    <span className="text-muted-foreground">{t('space.ownerTeamLabel')}: </span>
                    <span className="font-medium">
                      {[space.ownerTeamName, ...(space.coOwnerTeamNames ?? [])]
                        .filter(Boolean)
                        .join(' / ') || t('space.ownershipModes.independent')}
                    </span>
                  </div>
                )}
              </div>

              {canEditStewardship && (
                <div className="space-y-3">
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor="ss-owner-team" className="text-xs">
                        {t('space.ownerTeamLabel')}
                      </Label>
                      <select
                        id="ss-owner-team"
                        value={ownerTeamId}
                        onChange={(e) => {
                          const next = e.target.value
                          setOwnerTeamId(next)
                          setCoOwnerTeamIds((prev) => prev.filter((id) => id !== next))
                        }}
                        className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-xs"
                        data-testid="space-settings-owner-team-select"
                      >
                        <option value="">{t('space.ownerTeamIndependent')}</option>
                        {managedTeams.map((tm) => (
                          <option key={tm.teamId} value={tm.teamId}>
                            {tm.name}
                          </option>
                        ))}
                      </select>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="ss-sync-acl" className="text-xs">
                        {t('spaceSettings.syncAclLabel')}
                      </Label>
                      <select
                        id="ss-sync-acl"
                        value={syncDepartmentAcl}
                        onChange={(e) =>
                          setSyncDepartmentAcl(e.target.value as 'add_new' | 'replace_old' | 'none')
                        }
                        className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-xs"
                        data-testid="space-settings-sync-acl-select"
                      >
                        <option value="add_new">{t('spaceSettings.syncAclModes.add_new')}</option>
                        <option value="replace_old">
                          {t('spaceSettings.syncAclModes.replace_old')}
                        </option>
                        <option value="none">{t('spaceSettings.syncAclModes.none')}</option>
                      </select>
                    </div>
                  </div>

                  {canEditCoOwners && (
                    <div className="space-y-1.5">
                      <Label className="text-xs">{t('space.coOwnerTeamsLabel')}</Label>
                      <div className="grid max-h-32 grid-cols-1 gap-1 overflow-y-auto rounded-md border bg-background p-2 sm:grid-cols-2">
                        {managedTeams
                          .filter((tm) => tm.teamId !== ownerTeamId)
                          .map((tm) => {
                            const checked = coOwnerTeamIds.includes(tm.teamId)
                            return (
                              <label
                                key={tm.teamId}
                                className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 text-xs hover:bg-muted/50"
                              >
                                <Checkbox
                                  checked={checked}
                                  onCheckedChange={() =>
                                    setCoOwnerTeamIds((prev) =>
                                      checked
                                        ? prev.filter((id) => id !== tm.teamId)
                                        : [...prev, tm.teamId],
                                    )
                                  }
                                />
                                <span className="truncate">{tm.name}</span>
                              </label>
                            )
                          })}
                      </div>
                      <p className="text-[11px] text-muted-foreground">
                        {t('space.coOwnerTeamsHint')}
                      </p>
                    </div>
                  )}
                </div>
              )}
            </div>

            <div className="flex justify-end">
              <Button type="submit" disabled={savingGeneral} data-testid="space-settings-save">
                {savingGeneral ? t('common.saving') : t('common.save')}
              </Button>
            </div>
          </form>

          {/* Archive / Unarchive Zone */}
          <div className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-destructive/30 bg-destructive/5 p-5">
            <div className="space-y-1">
              <h3 className="text-sm font-semibold">
                {isArchived ? t('spaceSettings.unarchiveTitle') : t('spaceSettings.archiveTitle')}
              </h3>
              <p className="text-xs text-muted-foreground">
                {isArchived ? t('spaceSettings.unarchiveDesc') : t('spaceSettings.archiveDesc')}
              </p>
            </div>
            <Button
              type="button"
              variant={isArchived ? 'outline' : 'destructive'}
              size="sm"
              className="gap-1.5"
              onClick={() => setArchiveConfirmOpen(true)}
              data-testid="space-settings-archive-btn"
            >
              {isArchived ? (
                <>
                  <ArchiveRestore className="size-3.5" />
                  <span>{t('spaceSettings.unarchiveAction')}</span>
                </>
              ) : (
                <>
                  <Archive className="size-3.5" />
                  <span>{t('spaceSettings.archiveAction')}</span>
                </>
              )}
            </Button>
          </div>
        </TabsContent>

        {/* TAB 2: UPLOAD IGNORE RULES & .kanriignore SYNC */}
        <TabsContent value="upload-rules">
          <form
            onSubmit={(e) => void handleSaveIgnoreRules(e)}
            className="space-y-5 rounded-xl border bg-card p-6"
            data-testid="space-upload-rules-panel"
          >
            <div className="flex flex-wrap items-start justify-between gap-3 border-b pb-4">
              <div className="space-y-0.5">
                <h2 className="text-base font-semibold">{t('uploadRules.spaceSettingsTitle')}</h2>
                <p className="text-xs text-muted-foreground">
                  {t('uploadRules.spaceSettingsDesc')}
                </p>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={syncingIgnoreFile}
                onClick={() => void handleSyncKanriignoreFile()}
                className="gap-1.5 text-xs"
                data-testid="space-sync-kanriignore-btn"
              >
                {syncingIgnoreFile && <Loader2 className="size-3.5 animate-spin" />}
                <span>{t('uploadRules.syncKanriignoreFileBtn')}</span>
              </Button>
            </div>

            <div className="flex items-center justify-between gap-3 rounded-lg border bg-muted/20 p-3">
              <div>
                <Label className="text-xs font-semibold">
                  {t('uploadRules.enforceSpaceRulesLabel')}
                </Label>
                <p className="text-[11px] text-muted-foreground">
                  {t('uploadRules.enforceSpaceRulesDesc')}
                </p>
              </div>
              <Switch
                checked={spaceIgnoreEnforced}
                onCheckedChange={setSpaceIgnoreEnforced}
                data-testid="space-ignore-enforced-switch"
              />
            </div>

            <IgnoreRulesEditor
              presets={spaceIgnorePresets}
              onPresetsChange={setSpaceIgnorePresets}
              patterns={spaceIgnorePatterns}
              onPatternsChange={setSpaceIgnorePatterns}
              label={t('uploadRules.spacePatternsLabel')}
              description={t('uploadRules.spacePatternsDesc')}
              testIdPrefix="space-upload-rules"
            />

            <div className="flex justify-end border-t pt-4">
              <Button
                type="submit"
                size="sm"
                disabled={savingIgnoreRules}
                className="gap-1.5"
                data-testid="space-upload-rules-save-btn"
              >
                {savingIgnoreRules && <Loader2 className="size-3.5 animate-spin" />}
                <span>{savingIgnoreRules ? t('common.saving') : t('common.save')}</span>
              </Button>
            </div>
          </form>
        </TabsContent>

        {/* TAB 3: STORAGE QUOTA BREAKDOWN */}
        <TabsContent value="usage" className="space-y-4 rounded-xl border bg-card p-6">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="font-semibold">{t('spaceSettings.usageTitle')}</h3>
              {usage?.usageReconciledAt && (
                <p className="text-xs text-muted-foreground">
                  {t('spaceSettings.usageReconciledAt', {
                    time: formatDateTime(usage.usageReconciledAt, i18n.language),
                  })}
                </p>
              )}
            </div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={loadingUsage}
              onClick={() => void loadUsage()}
              className="gap-1.5"
            >
              <RefreshCw className={`size-3.5 ${loadingUsage ? 'animate-spin' : ''}`} />
              <span>{t('common.refresh')}</span>
            </Button>
          </div>

          {loadingUsage && !usage ? (
            <div className="flex justify-center py-10">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          ) : usage ? (
            <div className="space-y-5" data-testid="space-usage-breakdown">
              {effectiveQuota > 0 && (
                <div className="space-y-2 rounded-lg border bg-muted/20 p-4">
                  <div className="flex items-center justify-between text-xs">
                    <span className="font-medium">
                      {t('workbench.quotaUsed', {
                        used: formatBytes(totalLogical),
                        total: formatBytes(effectiveQuota),
                      })}
                    </span>
                    <span
                      className={`tabular-nums font-semibold ${
                        usage.warningTriggered ? 'text-amber-600' : 'text-foreground'
                      }`}
                    >
                      {Math.round(usagePct)}%
                    </span>
                  </div>
                  <ProgressBar value={usagePct} className="h-2" />
                </div>
              )}

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                <div className="space-y-1 rounded-lg border p-3.5">
                  <p className="text-xs text-muted-foreground">{t('spaceSettings.usageLogical')}</p>
                  <p className="tabular-nums text-lg font-semibold">{formatBytes(logicalUsed)}</p>
                </div>
                <div className="space-y-1 rounded-lg border p-3.5">
                  <p className="text-xs text-muted-foreground">{t('spaceSettings.usageTrash')}</p>
                  <p className="tabular-nums text-lg font-semibold">
                    {formatBytes(usage.trashUsedBytes ?? usage.trashBytes ?? 0)}
                  </p>
                </div>
                <div className="space-y-1 rounded-lg border p-3.5">
                  <p className="text-xs text-muted-foreground">{t('spaceSettings.usageHistory')}</p>
                  <p className="tabular-nums text-lg font-semibold">
                    {formatBytes(usage.historyUsedBytes ?? 0)}
                  </p>
                </div>
                <div className="space-y-1 rounded-lg border p-3.5">
                  <p className="text-xs text-muted-foreground">
                    {t('spaceSettings.usagePhysical')}
                  </p>
                  <p className="tabular-nums text-lg font-semibold">
                    {formatBytes(usage.uniquePhysicalBytes ?? logicalUsed)}
                  </p>
                </div>
              </div>
            </div>
          ) : (
            <p className="py-8 text-center text-xs text-muted-foreground">{t('common.empty')}</p>
          )}
        </TabsContent>

        {/* TAB 4: SPACE WEBHOOKS */}
        <TabsContent value="webhooks" className="space-y-4 rounded-xl border bg-card p-6">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="font-semibold">{t('spaceSettings.webhooksTitle')}</h3>
              <p className="text-xs text-muted-foreground">{t('spaceSettings.webhooksSubtitle')}</p>
            </div>
            <Button
              type="button"
              size="sm"
              onClick={openCreateWebhook}
              className="gap-1.5"
              data-testid="webhook-create-btn"
            >
              <Plus className="size-3.5" />
              <span>{t('spaceSettings.webhookAdd')}</span>
            </Button>
          </div>

          {loadingWebhooks ? (
            <div className="flex justify-center py-10">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          ) : webhooks.length === 0 ? (
            <div className="rounded-lg border border-dashed py-10 text-center text-xs text-muted-foreground">
              {t('spaceSettings.webhooksEmpty')}
            </div>
          ) : (
            <div className="space-y-2.5">
              {webhooks.map((wh) => (
                <div
                  key={wh.webhookId}
                  className="flex flex-wrap items-start justify-between gap-3 rounded-lg border p-4 text-sm"
                  data-testid={`webhook-item-${wh.webhookId}`}
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{wh.name}</span>
                      <Badge variant={wh.enabled ? 'success' : 'secondary'} className="text-[10px]">
                        {wh.enabled
                          ? t('spaceSettings.webhookEnabled')
                          : t('spaceSettings.webhookDisabled')}
                      </Badge>
                      {wh.consecutiveFailures > 0 && (
                        <Badge variant="destructive" className="text-[10px]">
                          {t('spaceSettings.webhookFailures', { count: wh.consecutiveFailures })}
                        </Badge>
                      )}
                    </div>
                    <p className="truncate font-mono text-xs text-muted-foreground">{wh.url}</p>
                    <div className="flex flex-wrap items-center gap-1 pt-0.5">
                      {wh.events.map((ev) => (
                        <code
                          key={ev}
                          className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground"
                        >
                          {ev}
                        </code>
                      ))}
                      {wh.secretPrefix && (
                        <span className="ml-1 font-mono text-[10px] text-muted-foreground">
                          {wh.secretPrefix}...
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-1">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 gap-1 text-xs"
                      disabled={testingWebhookId === wh.webhookId}
                      onClick={() => void handleTestWebhook(wh)}
                      data-testid={`webhook-test-${wh.webhookId}`}
                    >
                      {testingWebhookId === wh.webhookId ? (
                        <Loader2 className="size-3 animate-spin" />
                      ) : (
                        <Send className="size-3" />
                      )}
                      <span>{t('spaceSettings.webhookTest')}</span>
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 gap-1 text-xs"
                      onClick={() => void openDeliveries(wh)}
                      data-testid={`webhook-deliveries-${wh.webhookId}`}
                    >
                      <History className="size-3" />
                      <span>{t('spaceSettings.webhookDeliveries')}</span>
                    </Button>
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      className="size-7"
                      title={t('spaceSettings.webhookRotateSecret')}
                      aria-label={t('spaceSettings.webhookRotateSecret')}
                      onClick={() => setRotateWebhookTarget(wh)}
                      data-testid={`webhook-rotate-${wh.webhookId}`}
                    >
                      <KeyRound className="size-3.5" />
                    </Button>
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      className="size-7"
                      title={t('common.edit')}
                      aria-label={t('common.edit')}
                      onClick={() => openEditWebhook(wh)}
                    >
                      <Pencil className="size-3.5" />
                    </Button>
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      className="size-7 text-destructive hover:text-destructive"
                      title={t('common.delete')}
                      aria-label={t('common.delete')}
                      onClick={() => setDeleteWebhookTarget(wh)}
                      data-testid={`webhook-delete-${wh.webhookId}`}
                    >
                      <Trash2 className="size-3.5" />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </TabsContent>

        {/* TAB 5: CUSTOM STRUCTURED PROPERTY SCHEMAS & SPACE TEMPLATES */}
        <TabsContent value="schema" className="space-y-6">
          <div className="space-y-4 rounded-xl border bg-card p-6">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="font-semibold">{t('spaceSettings.schemaTitle')}</h3>
                <p className="text-xs text-muted-foreground">{t('spaceSettings.schemaSubtitle')}</p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={addSchemaField}
                className="gap-1.5"
                data-testid="schema-add-field-btn"
              >
                <Plus className="size-3.5" />
                <span>{t('spaceSettings.schemaAddField')}</span>
              </Button>
            </div>

            {loadingSchema ? (
              <div className="flex justify-center py-8">
                <Loader2 className="size-5 animate-spin text-muted-foreground" />
              </div>
            ) : (
              <form onSubmit={(e) => void handleSaveSchema(e)} className="space-y-3">
                {schemaFields.length === 0 ? (
                  <p className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
                    {t('spaceSettings.schemaEmpty')}
                  </p>
                ) : (
                  <div className="space-y-2.5">
                    {schemaFields.map((field, idx) => (
                      <div
                        key={idx}
                        className="grid grid-cols-1 items-end gap-2 rounded-lg border p-3 sm:grid-cols-12"
                        data-testid={`schema-field-row-${idx}`}
                      >
                        <div className="space-y-1 sm:col-span-3">
                          <Label className="text-xs">{t('spaceSettings.schemaKey')}</Label>
                          <Input
                            value={field.key}
                            onChange={(e) => updateSchemaField(idx, { key: e.target.value })}
                            placeholder="owner_team"
                            className="h-8 font-mono text-xs"
                            required
                          />
                        </div>
                        <div className="space-y-1 sm:col-span-3">
                          <Label className="text-xs">{t('spaceSettings.schemaLabel')}</Label>
                          <Input
                            value={field.label}
                            onChange={(e) => updateSchemaField(idx, { label: e.target.value })}
                            placeholder={t('spacesDrive.schemaLabelPlaceholder')}
                            className="h-8 text-xs"
                            required
                          />
                        </div>
                        <div className="space-y-1 sm:col-span-2">
                          <Label className="text-xs">{t('spaceSettings.schemaType')}</Label>
                          <select
                            value={field.type}
                            onChange={(e) => updateSchemaField(idx, { type: e.target.value })}
                            className="h-8 w-full rounded-lg border border-input bg-background px-2 text-xs"
                          >
                            {PROPERTY_FIELD_TYPES.map((tp) => (
                              <option key={tp} value={tp}>
                                {tp}
                              </option>
                            ))}
                          </select>
                        </div>
                        <div className="space-y-1 sm:col-span-2">
                          <Label className="text-xs">{t('spaceSettings.schemaOptions')}</Label>
                          <Input
                            value={field.optionsText}
                            onChange={(e) =>
                              updateSchemaField(idx, { optionsText: e.target.value })
                            }
                            placeholder="p0, p1, p2"
                            disabled={
                              field.type !== 'select' &&
                              field.type !== 'enum' &&
                              field.type !== 'multi_enum'
                            }
                            className="h-8 text-xs"
                          />
                        </div>
                        <div className="flex items-center justify-between gap-2 sm:col-span-2">
                          <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs">
                            <Checkbox
                              checked={field.required}
                              onCheckedChange={(v) =>
                                updateSchemaField(idx, { required: Boolean(v) })
                              }
                            />
                            <span>{t('spacesDrive.requiredField')}</span>
                          </label>
                          <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            className="size-8 text-destructive hover:text-destructive"
                            onClick={() => removeSchemaField(idx)}
                            aria-label={t('common.delete')}
                          >
                            <Trash2 className="size-3.5" />
                          </Button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
                <div className="flex justify-end pt-2">
                  <Button type="submit" disabled={savingSchema} data-testid="schema-save-btn">
                    {savingSchema ? t('common.saving') : t('common.save')}
                  </Button>
                </div>
              </form>
            )}
          </div>

          <div className="space-y-4 rounded-xl border bg-card p-6">
            <div>
              <h3 className="flex items-center gap-2 font-semibold">
                <FileCode2 className="size-4 text-primary" />
                <span>{t('spacesDrive.spaceTemplatesSectionTitle')}</span>
              </h3>
              <p className="text-xs text-muted-foreground">
                {t('spacesDrive.spaceTemplatesSectionDesc')}
              </p>
            </div>
            <SpaceTemplatesManager spaceId={space.spaceId} />
          </div>
        </TabsContent>
      </Tabs>

      {/* Archive / Unarchive Confirm */}
      <AlertDialog open={archiveConfirmOpen} onOpenChange={setArchiveConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {isArchived ? t('spaceSettings.unarchiveTitle') : t('spaceSettings.archiveTitle')}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {isArchived ? t('spaceSettings.unarchiveDesc') : t('spaceSettings.archiveDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={archiving}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={archiving}
              className={
                isArchived ? undefined : 'bg-destructive text-destructive-foreground hover:bg-destructive/90'
              }
              onClick={() => void handleToggleArchive()}
            >
              {isArchived ? t('spaceSettings.unarchiveAction') : t('spaceSettings.archiveAction')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Create / Edit Webhook Dialog */}
      <Dialog open={webhookDialogOpen} onOpenChange={setWebhookDialogOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>
              {editingWebhook ? t('spaceSettings.webhookEdit') : t('spaceSettings.webhookAdd')}
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleSaveWebhook(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="wh-name">{t('spaceSettings.webhookName')}</Label>
              <Input
                id="wh-name"
                value={whName}
                onChange={(e) => setWhName(e.target.value)}
                required
                data-testid="webhook-name-input"
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="wh-url">{t('spaceSettings.webhookUrl')}</Label>
              <Input
                id="wh-url"
                type="url"
                value={whUrl}
                onChange={(e) => setWhUrl(e.target.value)}
                placeholder="https://hooks.example.com/kanri"
                required
                data-testid="webhook-url-input"
              />
            </div>
            <div className="space-y-2">
              <Label>{t('spaceSettings.webhookEvents')}</Label>
              <div className="grid grid-cols-2 gap-2">
                {SPACE_WEBHOOK_EVENT_PATTERNS.map((evt) => (
                  <label
                    key={evt}
                    className="flex cursor-pointer items-center gap-2 rounded-md border px-2.5 py-1.5 text-xs"
                  >
                    <Checkbox
                      checked={whEvents.includes(evt)}
                      onCheckedChange={() => toggleWebhookEvent(evt)}
                    />
                    <code className="font-mono">{evt}</code>
                  </label>
                ))}
              </div>
            </div>
            <div className="flex items-center justify-between">
              <Label>{t('spaceSettings.webhookEnabled')}</Label>
              <Switch checked={whEnabled} onCheckedChange={setWhEnabled} />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setWebhookDialogOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={savingWebhook} data-testid="webhook-submit-btn">
                {savingWebhook ? t('common.saving') : t('common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* One-time Signing Secret Reveal */}
      <Dialog open={revealedSecret !== null} onOpenChange={(o) => !o && setRevealedSecret(null)}>
        <DialogContent className="sm:max-w-md" data-testid="webhook-secret-dialog">
          <DialogHeader>
            <DialogTitle>{t('spaceSettings.webhookSecretTitle')}</DialogTitle>
          </DialogHeader>
          <div className="space-y-3 text-xs">
            <p className="text-muted-foreground">{t('spaceSettings.webhookSecretOnceHint')}</p>
            <div className="flex items-center gap-2">
              <Input
                readOnly
                value={revealedSecret?.secret ?? ''}
                className="font-mono text-xs"
              />
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="shrink-0 gap-1"
                onClick={() => {
                  if (!revealedSecret) return
                  copyTextToClipboard(revealedSecret.secret)
                  setCopiedSecret(true)
                  toast.success(t('common.copied'))
                }}
              >
                {copiedSecret ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                <span>{copiedSecret ? t('common.copied') : t('common.copy')}</span>
              </Button>
            </div>
          </div>
          <DialogFooter>
            <Button type="button" onClick={() => setRevealedSecret(null)}>
              {t('common.close')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Deliveries Dialog */}
      <Dialog
        open={deliveriesTarget !== null}
        onOpenChange={(o) => !o && setDeliveriesTarget(null)}
      >
        <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {t('spaceSettings.webhookDeliveries')} · {deliveriesTarget?.name}
            </DialogTitle>
          </DialogHeader>
          {loadingDeliveries ? (
            <div className="flex justify-center py-8">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          ) : deliveries.length === 0 ? (
            <p className="py-8 text-center text-xs text-muted-foreground">{t('common.empty')}</p>
          ) : (
            <div className="space-y-2">
              {deliveries.map((d) => {
                const expanded = expandedDeliveryId === d.deliveryId
                const rawDelivery = d as WebhookDelivery & {
                  payloadJson?: string
                  completedAt?: string | null
                }
                const payloadBody = rawDelivery.payloadJson || d.requestBody || ''
                const deliveryTime = rawDelivery.completedAt || d.deliveredAt || d.createdAt
                return (
                  <div
                    key={d.deliveryId}
                    className="space-y-2 rounded-lg border p-3 text-xs"
                    data-testid={`webhook-delivery-${d.deliveryId}`}
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-2">
                        <Badge
                          variant={
                            d.status === 'succeeded'
                              ? 'success'
                              : d.status === 'pending'
                                ? 'secondary'
                                : 'destructive'
                          }
                          className="text-[10px]"
                        >
                          {d.status}
                          {d.statusCode ? ` (${d.statusCode})` : ''}
                        </Badge>
                        <code className="font-mono font-medium">{d.eventType}</code>
                        <span className="text-muted-foreground">
                          {formatDateTime(deliveryTime, i18n.language)}
                        </span>
                      </div>
                      <div className="flex items-center gap-1.5">
                        {payloadBody && (
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-6 px-2 text-[11px]"
                            onClick={() =>
                              setExpandedDeliveryId(expanded ? null : d.deliveryId)
                            }
                          >
                            {t('spaceSettings.webhookPayload')}
                          </Button>
                        )}
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-6 gap-1 px-2 text-[11px]"
                          disabled={redeliveringId === d.deliveryId}
                          onClick={() => void handleRedeliver(d.deliveryId)}
                        >
                          <RotateCw
                            className={`size-3 ${redeliveringId === d.deliveryId ? 'animate-spin' : ''}`}
                          />
                          <span>{t('spaceSettings.webhookRedeliver')}</span>
                        </Button>
                      </div>
                    </div>
                    {d.errorMessage && <p className="text-destructive">{d.errorMessage}</p>}
                    {expanded && payloadBody && (
                      <pre className="max-h-48 overflow-auto rounded bg-muted/60 p-2 font-mono text-[11px]">
                        {formatJsonPretty(payloadBody)}
                      </pre>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </DialogContent>
      </Dialog>

      {/* Rotate Secret Confirm */}
      <AlertDialog
        open={rotateWebhookTarget !== null}
        onOpenChange={(o) => !o && setRotateWebhookTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('spaceSettings.webhookRotateConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('spaceSettings.webhookRotateConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void executeRotateSecret()}>
              {t('spaceSettings.webhookRotateSecret')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Delete Webhook Confirm */}
      <AlertDialog
        open={deleteWebhookTarget !== null}
        onOpenChange={(o) => !o && setDeleteWebhookTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('spaceSettings.webhookDeleteConfirmTitle', {
                name: deleteWebhookTarget?.name ?? '',
              })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t('spaceSettings.webhookDeleteConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => void executeDeleteWebhook()}
            >
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Import Wizard */}
      <ImportWizardDialog
        open={importWizardOpen}
        onOpenChange={(open) => {
          setImportWizardOpen(open)
          if (!open && searchParams.get('tab') === 'imports') {
            router.replace(`/s/${space.spaceId}/settings`, { scroll: false })
          }
        }}
        spaceId={space.spaceId}
        onCompleted={() => void queryClient.invalidateQueries({ queryKey: ['tree', space.spaceId] })}
      />
    </div>
  )
}
