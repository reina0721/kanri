import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  Download,
  FileBarChart2,
  Lock,
  Pencil,
  Plus,
  RefreshCw,
  Scale,
  ShieldAlert,
  ShieldCheck,
  Tag,
  Trash2,
  Unlock,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { isValidCidrOrIp, parseCidrListValue } from '@/lib/cidr'
import { fetchAdminSpaceOptions } from '@/lib/entity-pickers'
import { useAuthStore } from '@/stores/auth-store'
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
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

const PAGE_SIZE = 20

const COMPLIANCE_SECTIONS = [
  'security_posture',
  'dlp_and_labels',
  'retention',
  'permission_review',
  'shares_and_reviews',
] as const

type ComplianceSectionKey = (typeof COMPLIANCE_SECTIONS)[number]

function triggerBlobDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

function summaryNumber(
  summary: adminAPI.CompliancePosture['summary'] | undefined,
  key: string,
): number {
  const val = summary?.[key]
  return typeof val === 'number' && Number.isFinite(val) ? val : 0
}

export type ComplianceTabId = 'holds' | 'worm' | 'labels' | 'reports'

interface CompliancePageProps {
  initialTab?: ComplianceTabId
  onTabChange?: (tab: ComplianceTabId) => void
}

export function CompliancePage({
  initialTab,
  onTabChange,
}: CompliancePageProps = {}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const canWrite = useAuthStore((s) => s.hasPermission('admin.retention.write'))
  const canReadRetention = useAuthStore((s) =>
    s.hasPermission('admin.retention.read', 'admin.retention.write'),
  )
  const canReadDlp = useAuthStore((s) => s.hasPermission('admin.dlp.read', 'admin.dlp.write'))
  const canWriteDlp = useAuthStore((s) => s.hasPermission('admin.dlp.write'))
  const canReadSpaces = useAuthStore((s) =>
    s.hasPermission('admin.spaces.read', 'admin.spaces.write'),
  )
  const unlocked = Boolean(bearerToken.trim())
  const defaultTab: ComplianceTabId = initialTab ?? (canReadRetention ? 'holds' : 'labels')
  const [activeTab, setActiveTab] = useState<ComplianceTabId>(defaultTab)
  const [prevInitialTab, setPrevInitialTab] = useState<ComplianceTabId | undefined>(initialTab)
  if (prevInitialTab !== initialTab) {
    setPrevInitialTab(initialTab)
    if (initialTab) setActiveTab(initialTab)
  }

  // Filters & Pagination
  const [holdStatusFilter, setHoldStatusFilter] = useState<'' | 'active' | 'released'>('')
  const [holdScopeFilter, setHoldScopeFilter] = useState<'' | adminAPI.LegalHoldScopeType>('')
  const [holdsPage, setHoldsPage] = useState(1)

  const [wormSpaceFilter, setWormSpaceFilter] = useState('')
  const [wormPage, setWormPage] = useState(1)

  // Space label cache for RemoteEntityCombobox selections
  const [spaceLabels, setSpaceLabels] = useState<Record<string, string>>({})

  // Legal Hold create & release dialogs
  const [holdCreateOpen, setHoldCreateOpen] = useState(false)
  const [holdCaseNumber, setHoldCaseNumber] = useState('')
  const [holdName, setHoldName] = useState('')
  const [holdScopeType, setHoldScopeType] = useState<adminAPI.LegalHoldScopeType>('space')
  const [holdSpaceId, setHoldSpaceId] = useState('')
  const [holdTargetId, setHoldTargetId] = useState('')
  const [holdReason, setHoldReason] = useState('')

  const [releaseTarget, setReleaseTarget] = useState<adminAPI.LegalHold | null>(null)
  const [releaseReason, setReleaseReason] = useState('')

  // WORM create / edit / delete dialogs
  const [wormModalOpen, setWormModalOpen] = useState(false)
  const [editingWorm, setEditingWorm] = useState<adminAPI.WORMPolicy | null>(null)
  const [wormName, setWormName] = useState('')
  const [wormDesc, setWormDesc] = useState('')
  const [wormScopeType, setWormScopeType] = useState<'space' | 'folder'>('space')
  const [wormSpaceId, setWormSpaceId] = useState('')
  const [wormTargetId, setWormTargetId] = useState('')
  const [wormRetentionDays, setWormRetentionDays] = useState('365')
  const [wormMode, setWormMode] = useState<adminAPI.WORMMode>('governance')
  const [wormImmutableEdits, setWormImmutableEdits] = useState(false)
  const [wormEnabled, setWormEnabled] = useState(true)
  const [deleteWormTarget, setDeleteWormTarget] = useState<adminAPI.WORMPolicy | null>(null)

  // Sensitivity Labels CRUD state
  const [labelDialogOpen, setLabelDialogOpen] = useState(false)
  const [editingLabel, setEditingLabel] = useState<adminAPI.SensitivityLabel | null>(null)
  const [labelKey, setLabelKey] = useState('')
  const [labelName, setLabelName] = useState('')
  const [labelDesc, setLabelDesc] = useState('')
  const [labelColor, setLabelColor] = useState('#dc2626')
  const [labelRank, setLabelRank] = useState('10')
  const [labelEnabled, setLabelEnabled] = useState(true)
  const [labelForceWatermark, setLabelForceWatermark] = useState(false)
  const [labelForceRasterPreview, setLabelForceRasterPreview] = useState(false)
  const [labelForbidPublicShare, setLabelForbidPublicShare] = useState(false)
  const [labelForbidAnyShare, setLabelForbidAnyShare] = useState(false)
  const [labelRequireStepUp, setLabelRequireStepUp] = useState(false)
  const [labelDisableDownload, setLabelDisableDownload] = useState(false)
  const [labelAllowedCidrs, setLabelAllowedCidrs] = useState<string[]>([])
  const [labelCidrInput, setLabelCidrInput] = useState('')
  const [labelCidrError, setLabelCidrError] = useState('')
  const [deleteLabelTarget, setDeleteLabelTarget] = useState<adminAPI.SensitivityLabel | null>(
    null,
  )

  // Compliance Posture & Review Report Export state
  const [reportSpaceId, setReportSpaceId] = useState('')
  const [exportFormat, setExportFormat] = useState<'json' | 'csv'>('json')
  const [exportSections, setExportSections] = useState<ComplianceSectionKey[]>([
    ...COMPLIANCE_SECTIONS,
  ])
  const [exportSince, setExportSince] = useState('')
  const [exportUntil, setExportUntil] = useState('')
  const [lastExport, setLastExport] = useState<{
    filename: string
    sha256: string
    count: number
    format: string
  } | null>(null)

  const initialSpacesQ = useQuery({
    queryKey: ['admin-spaces-initial', { includeArchived: true }],
    queryFn: () => adminAPI.adminListSpacesPaged({ page: 1, pageSize: 20, includeArchived: true }),
    enabled: canReadSpaces,
  })

  const holdsQ = useQuery({
    queryKey: ['admin-retention-legal-holds', holdStatusFilter, holdScopeFilter, holdsPage],
    queryFn: () =>
      adminAPI.listLegalHolds({
        status: holdStatusFilter || undefined,
        scopeType: holdScopeFilter || undefined,
        page: holdsPage,
        pageSize: PAGE_SIZE,
      }),
    enabled: canReadRetention,
  })

  const wormQ = useQuery({
    queryKey: ['admin-retention-worm-policies', wormSpaceFilter, wormPage],
    queryFn: () =>
      adminAPI.listWORMPolicies({
        spaceId: wormSpaceFilter || undefined,
        page: wormPage,
        pageSize: PAGE_SIZE,
      }),
    enabled: canReadRetention,
  })

  const labelsQ = useQuery({
    queryKey: ['admin-sensitivity-labels'],
    queryFn: () => adminAPI.listAdminSensitivityLabels(),
    enabled: canReadDlp,
  })

  const postureQ = useQuery({
    queryKey: ['admin-compliance-posture', reportSpaceId],
    queryFn: () => adminAPI.getCompliancePosture(reportSpaceId || undefined),
    enabled: canReadRetention,
  })

  const initialSpaces = useMemo(() => initialSpacesQ.data?.items ?? [], [initialSpacesQ.data])
  const spacesById = useMemo(
    () => Object.fromEntries(initialSpaces.map((s) => [s.spaceId, s])),
    [initialSpaces],
  )

  const resolveSpaceLabel = (spaceId: string) => {
    if (!spaceId) return undefined
    return spaceLabels[spaceId] || spacesById[spaceId]?.name
  }

  const rememberSpaceLabel = (spaceId: string, label?: string) => {
    if (spaceId && label) {
      setSpaceLabels((prev) => ({ ...prev, [spaceId]: label }))
    }
  }

  const requireToken = () => {
    const tok = bearerToken.trim()
    if (!tok) {
      throw new Error(t('elevated.unlockRequired'))
    }
    return tok
  }

  // --- Legal Hold Mutations ---
  const createHoldMut = useMutation({
    mutationFn: () => {
      const tok = requireToken()
      if (holdScopeType !== 'account' && !holdSpaceId) {
        throw new Error(t('acl.selectSpace'))
      }
      const targetId = holdScopeType === 'space' ? holdSpaceId : holdTargetId.trim()
      return adminAPI.createLegalHold(tok, {
        caseNumber: holdCaseNumber.trim() || undefined,
        name: holdName.trim(),
        reason: holdReason.trim() || undefined,
        scopeType: holdScopeType,
        spaceId: holdScopeType === 'account' ? undefined : holdSpaceId || undefined,
        targetId,
      })
    },
    onSuccess: () => {
      toast.success(t('compliance.holds.createdToast'))
      setHoldCreateOpen(false)
      setHoldCaseNumber('')
      setHoldName('')
      setHoldScopeType('space')
      setHoldSpaceId('')
      setHoldTargetId('')
      setHoldReason('')
      void qc.invalidateQueries({ queryKey: ['admin-retention-legal-holds'] })
      void qc.invalidateQueries({ queryKey: ['admin-compliance-posture'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const releaseHoldMut = useMutation({
    mutationFn: () => {
      const tok = requireToken()
      return adminAPI.releaseLegalHold(tok, releaseTarget!.holdId, releaseReason.trim() || undefined)
    },
    onSuccess: () => {
      toast.success(t('compliance.holds.releasedToast'))
      setReleaseTarget(null)
      setReleaseReason('')
      void qc.invalidateQueries({ queryKey: ['admin-retention-legal-holds'] })
      void qc.invalidateQueries({ queryKey: ['admin-compliance-posture'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  // --- WORM Mutations ---
  const openCreateWorm = () => {
    setEditingWorm(null)
    setWormName('')
    setWormDesc('')
    setWormScopeType('space')
    setWormSpaceId(initialSpaces[0]?.spaceId || '')
    setWormTargetId('')
    setWormRetentionDays('365')
    setWormMode('governance')
    setWormImmutableEdits(false)
    setWormEnabled(true)
    setWormModalOpen(true)
  }

  const openEditWorm = (policy: adminAPI.WORMPolicy) => {
    setEditingWorm(policy)
    setWormName(policy.name)
    setWormDesc(policy.description || '')
    setWormScopeType(policy.scopeType === 'folder' ? 'folder' : 'space')
    setWormSpaceId(policy.spaceId)
    setWormTargetId(policy.targetId)
    setWormRetentionDays(String(policy.retentionDays))
    setWormMode(policy.mode === 'compliance' ? 'compliance' : 'governance')
    setWormImmutableEdits(policy.immutableEdits)
    setWormEnabled(policy.enabled)
    setWormModalOpen(true)
  }

  const saveWormMut = useMutation({
    mutationFn: () => {
      const tok = requireToken()
      const days = Math.max(1, Number(wormRetentionDays) || 30)
      if (editingWorm) {
        return adminAPI.updateWORMPolicy(tok, editingWorm.policyId, {
          name: wormName.trim(),
          description: wormDesc.trim(),
          retentionDays: days,
          immutableEdits: wormImmutableEdits,
          enabled: editingWorm.mode === 'compliance' ? true : wormEnabled,
        })
      }
      if (!wormSpaceId) {
        throw new Error(t('acl.selectSpace'))
      }
      const targetId = wormScopeType === 'space' ? wormSpaceId : wormTargetId.trim()
      return adminAPI.createWORMPolicy(tok, {
        name: wormName.trim(),
        description: wormDesc.trim() || undefined,
        scopeType: wormScopeType,
        spaceId: wormSpaceId,
        targetId,
        retentionDays: days,
        mode: wormMode,
        immutableEdits: wormImmutableEdits,
        enabled: wormEnabled,
      })
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setWormModalOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-retention-worm-policies'] })
      void qc.invalidateQueries({ queryKey: ['admin-compliance-posture'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteWormMut = useMutation({
    mutationFn: (policyId: string) => {
      const tok = requireToken()
      return adminAPI.deleteWORMPolicy(tok, policyId)
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteWormTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-retention-worm-policies'] })
      void qc.invalidateQueries({ queryKey: ['admin-compliance-posture'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  // --- Sensitivity Labels CRUD ---
  const openCreateLabel = () => {
    setEditingLabel(null)
    setLabelKey('')
    setLabelName('')
    setLabelDesc('')
    setLabelColor('#dc2626')
    setLabelRank('10')
    setLabelEnabled(true)
    setLabelForceWatermark(false)
    setLabelForceRasterPreview(false)
    setLabelForbidPublicShare(false)
    setLabelForbidAnyShare(false)
    setLabelRequireStepUp(false)
    setLabelDisableDownload(false)
    setLabelAllowedCidrs([])
    setLabelCidrInput('')
    setLabelCidrError('')
    setLabelDialogOpen(true)
  }

  const openEditLabel = (lbl: adminAPI.SensitivityLabel) => {
    setEditingLabel(lbl)
    setLabelKey(lbl.key)
    setLabelName(lbl.name)
    setLabelDesc(lbl.description || '')
    setLabelColor(lbl.color || '#dc2626')
    setLabelRank(String(lbl.rank ?? 10))
    setLabelEnabled(lbl.enabled)
    setLabelForceWatermark(lbl.forceWatermark)
    setLabelForceRasterPreview(Boolean(lbl.forceRasterPreview))
    setLabelForbidPublicShare(lbl.forbidPublicShare)
    setLabelForbidAnyShare(lbl.forbidAnyShare)
    setLabelRequireStepUp(lbl.requireStepUp2FA)
    setLabelDisableDownload(lbl.disableDownload)
    setLabelAllowedCidrs(lbl.allowedCidrs ?? [])
    setLabelCidrInput('')
    setLabelCidrError('')
    setLabelDialogOpen(true)
  }

  const tryAddCidrs = (raw: string): string[] | null => {
    const tokens = parseCidrListValue(raw)
    if (tokens.length === 0) return labelAllowedCidrs
    const invalid = tokens.find((entry) => !isValidCidrOrIp(entry))
    if (invalid) {
      setLabelCidrError(t('compliance.labels.invalidCidrError', { value: invalid }))
      return null
    }
    const merged = Array.from(new Set([...labelAllowedCidrs, ...tokens]))
    setLabelAllowedCidrs(merged)
    setLabelCidrInput('')
    setLabelCidrError('')
    return merged
  }

  const saveLabelMut = useMutation({
    mutationFn: (resolvedCidrs: string[]) => {
      const rankNum = Math.max(0, Number(labelRank) || 0)
      if (editingLabel) {
        return adminAPI.updateSensitivityLabel(editingLabel.labelId, {
          name: labelName.trim(),
          description: labelDesc.trim(),
          color: labelColor.trim() || '#dc2626',
          rank: rankNum,
          enabled: labelEnabled,
          forceWatermark: labelForceWatermark,
          forceRasterPreview: labelForceRasterPreview,
          forbidPublicShare: labelForbidPublicShare,
          forbidAnyShare: labelForbidAnyShare,
          requireStepUp2FA: labelRequireStepUp,
          disableDownload: labelDisableDownload,
          allowedCidrs: resolvedCidrs,
        })
      }
      return adminAPI.createSensitivityLabel({
        key: labelKey.trim(),
        name: labelName.trim(),
        description: labelDesc.trim() || undefined,
        color: labelColor.trim() || '#dc2626',
        rank: rankNum,
        enabled: labelEnabled,
        forceWatermark: labelForceWatermark,
        forceRasterPreview: labelForceRasterPreview,
        forbidPublicShare: labelForbidPublicShare,
        forbidAnyShare: labelForbidAnyShare,
        requireStepUp2FA: labelRequireStepUp,
        disableDownload: labelDisableDownload,
        allowedCidrs: resolvedCidrs,
      })
    },
    onSuccess: () => {
      toast.success(
        editingLabel ? t('compliance.labels.updatedToast') : t('compliance.labels.createdToast'),
      )
      setLabelDialogOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-sensitivity-labels'] })
      void qc.invalidateQueries({ queryKey: ['admin-compliance-posture'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteLabelMut = useMutation({
    mutationFn: (labelId: string) => adminAPI.deleteSensitivityLabel(labelId),
    onSuccess: () => {
      toast.success(t('compliance.labels.deletedToast'))
      setDeleteLabelTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-sensitivity-labels'] })
      void qc.invalidateQueries({ queryKey: ['admin-compliance-posture'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  // --- Compliance Report Export ---
  const toggleExportSection = (sec: ComplianceSectionKey) => {
    setExportSections((prev) =>
      prev.includes(sec) ? prev.filter((item) => item !== sec) : [...prev, sec],
    )
  }

  const exportReportMut = useMutation({
    mutationFn: () => {
      const tok = requireToken()
      return adminAPI.exportComplianceReport(tok, {
        format: exportFormat,
        spaceId: reportSpaceId || undefined,
        sections: exportSections,
        since: exportSince ? new Date(exportSince).toISOString() : undefined,
        until: exportUntil ? new Date(exportUntil).toISOString() : undefined,
      })
    },
    onSuccess: (res) => {
      triggerBlobDownload(res.blob, res.filename)
      setLastExport({
        filename: res.filename,
        sha256: res.sha256,
        count: res.count,
        format: exportFormat,
      })
      toast.success(
        t('compliance.reports.exportSuccessToast', {
          count: res.count,
          sha256: res.sha256 ? res.sha256.slice(0, 16) : '—',
        }),
      )
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const holds = holdsQ.data?.items ?? []
  const holdsTotal = holdsQ.data?.total ?? holds.length
  const holdsTotalPages = Math.max(1, Math.ceil(holdsTotal / PAGE_SIZE))

  const wormPolicies = wormQ.data?.items ?? []
  const wormTotal = wormQ.data?.total ?? wormPolicies.length
  const wormTotalPages = Math.max(1, Math.ceil(wormTotal / PAGE_SIZE))

  const sensitivityLabels = labelsQ.data?.items ?? []
  const sensitivityLabelsFeatureEnabled = labelsQ.data?.enabled ?? true

  const postureSummary = postureQ.data?.summary

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6' data-testid='compliance-page'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('compliance.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('compliance.subtitle')}</p>
          </div>
        </div>

        {(canWrite || canReadRetention) && (
          <ElevatedBearerBar description={t('compliance.elevatedDesc')} />
        )}

        <Tabs
          value={activeTab}
          onValueChange={(v) => {
            const next = v as ComplianceTabId
            setActiveTab(next)
            onTabChange?.(next)
          }}
          className='space-y-4'
        >
          <TabsList className='flex-wrap'>
            <TabsTrigger value='holds' data-testid='compliance-tab-holds'>
              {t('compliance.tabs.holds')} (
              {!canReadRetention || holdsQ.isLoading || holdsQ.isError ? '—' : holdsTotal})
            </TabsTrigger>
            <TabsTrigger value='worm' data-testid='compliance-tab-worm'>
              {t('compliance.tabs.worm')} (
              {!canReadRetention || wormQ.isLoading || wormQ.isError ? '—' : wormTotal})
            </TabsTrigger>
            <TabsTrigger value='labels' data-testid='compliance-tab-labels'>
              {t('compliance.tabs.labels')} (
              {!canReadDlp || labelsQ.isLoading || labelsQ.isError
                ? '—'
                : sensitivityLabels.length}
              )
            </TabsTrigger>
            <TabsTrigger value='reports' data-testid='compliance-tab-reports'>
              {t('compliance.tabs.reports')}
            </TabsTrigger>
          </TabsList>

          {/* Tab 1: Legal Holds */}
          <TabsContent value='holds' className='space-y-4'>
            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
                <div>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <Scale className='size-4 text-primary' />
                    <span>{t('compliance.holds.title')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>
                    {t('compliance.holds.desc')}
                  </CardDescription>
                </div>
                <div className='flex flex-wrap items-center gap-2'>
                  <select
                    value={holdStatusFilter}
                    onChange={(e) => {
                      setHoldStatusFilter(e.target.value as '' | 'active' | 'released')
                      setHoldsPage(1)
                    }}
                    className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
                    data-testid='holds-filter-status'
                  >
                    <option value=''>{t('users.filterAll')}</option>
                    <option value='active'>{t('compliance.holds.statusActive')}</option>
                    <option value='released'>{t('compliance.holds.statusReleased')}</option>
                  </select>
                  <select
                    value={holdScopeFilter}
                    onChange={(e) => {
                      setHoldScopeFilter(e.target.value as '' | adminAPI.LegalHoldScopeType)
                      setHoldsPage(1)
                    }}
                    className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
                  >
                    <option value=''>{t('compliance.holds.allScopes')}</option>
                    <option value='space'>{t('compliance.scopes.space')}</option>
                    <option value='folder'>{t('compliance.scopes.folder')}</option>
                    <option value='node'>{t('compliance.scopes.node')}</option>
                    <option value='account'>{t('compliance.scopes.account')}</option>
                  </select>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => void holdsQ.refetch()}
                  >
                    <RefreshCw className='mr-1.5 size-3.5' />
                    {t('common.refresh')}
                  </Button>
                  {canWrite && (
                    <Button
                      type='button'
                      size='sm'
                      disabled={!unlocked}
                      onClick={() => {
                        setHoldSpaceId(initialSpaces[0]?.spaceId || '')
                        setHoldCreateOpen(true)
                      }}
                      data-testid='holds-create-btn'
                    >
                      <Plus className='mr-1.5 size-4' />
                      {t('compliance.holds.createBtn')}
                    </Button>
                  )}
                </div>
              </CardHeader>
              <CardContent className='space-y-3'>
                <div className='rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('compliance.holds.colCase')}</TableHead>
                        <TableHead>{t('compliance.holds.colScope')}</TableHead>
                        <TableHead>{t('compliance.holds.colReason')}</TableHead>
                        <TableHead>{t('common.status')}</TableHead>
                        <TableHead>{t('compliance.holds.colTimestamps')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {holds.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={6}
                            className='py-8 text-center text-xs text-muted-foreground'
                          >
                            {holdsQ.isLoading ? t('common.loading') : t('common.empty')}
                          </TableCell>
                        </TableRow>
                      ) : (
                        holds.map((hold) => {
                          const spName = hold.spaceId ? resolveSpaceLabel(hold.spaceId) : undefined
                          const isActive = hold.status === 'active'
                          return (
                            <TableRow key={hold.holdId} data-testid={`legal-hold-row-${hold.holdId}`}>
                              <TableCell className='text-xs'>
                                <div className='font-medium'>{hold.name}</div>
                                {hold.caseNumber && (
                                  <div className='font-mono text-[11px] text-muted-foreground'>
                                    {hold.caseNumber}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell className='text-xs'>
                                <Badge variant='outline' className='text-[10px]'>
                                  {t(`compliance.scopes.${hold.scopeType}`, {
                                    defaultValue: hold.scopeType,
                                  })}
                                </Badge>
                                <div className='mt-1 font-mono text-[11px] text-muted-foreground'>
                                  {spName ? `${spName} (${hold.targetId})` : hold.targetId}
                                </div>
                              </TableCell>
                              <TableCell className='max-w-xs text-xs text-muted-foreground'>
                                <div>{hold.reason || '—'}</div>
                                {hold.releaseReason && (
                                  <div className='mt-0.5 text-[11px] text-emerald-700 dark:text-emerald-300'>
                                    {t('compliance.holds.releaseReasonInline', {
                                      reason: hold.releaseReason,
                                    })}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell>
                                {isActive ? (
                                  <Badge
                                    variant='destructive'
                                    className='gap-1 text-[11px]'
                                    data-testid={`hold-status-${hold.holdId}`}
                                  >
                                    <Lock className='size-3' />
                                    {t('compliance.holds.statusActive')}
                                  </Badge>
                                ) : (
                                  <Badge
                                    variant='secondary'
                                    className='gap-1 text-[11px]'
                                    data-testid={`hold-status-${hold.holdId}`}
                                  >
                                    <Unlock className='size-3' />
                                    {t('compliance.holds.statusReleased')}
                                  </Badge>
                                )}
                              </TableCell>
                              <TableCell className='whitespace-nowrap text-[11px] text-muted-foreground'>
                                <div>{new Date(hold.createdAt).toLocaleString()}</div>
                                {hold.releasedAt && (
                                  <div>
                                    {t('compliance.holds.releasedAtLabel')}:{' '}
                                    {new Date(hold.releasedAt).toLocaleString()}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell className='text-right'>
                                {canWrite && isActive && (
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='outline'
                                    className='h-7 gap-1 text-xs'
                                    disabled={!unlocked}
                                    onClick={() => {
                                      setReleaseTarget(hold)
                                      setReleaseReason('')
                                    }}
                                    data-testid={`hold-release-btn-${hold.holdId}`}
                                  >
                                    <Unlock className='size-3.5' />
                                    <span>{t('compliance.holds.releaseBtn')}</span>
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

                {holdsTotal > PAGE_SIZE && (
                  <div
                    className='flex items-center justify-between text-xs text-muted-foreground'
                    data-testid='holds-pagination'
                  >
                    <span>
                      {t('common.paginationSummary', { page: holdsPage, total: holdsTotal })}
                    </span>
                    <div className='flex gap-2'>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        disabled={holdsPage <= 1}
                        onClick={() => setHoldsPage((p) => Math.max(1, p - 1))}
                      >
                        {t('common.prevPage')}
                      </Button>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        disabled={holdsPage >= holdsTotalPages}
                        onClick={() => setHoldsPage((p) => p + 1)}
                      >
                        {t('common.nextPage')}
                      </Button>
                    </div>
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>

          {/* Tab 2: WORM Policies */}
          <TabsContent value='worm' className='space-y-4'>
            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
                <div>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <ShieldCheck className='size-4 text-primary' />
                    <span>{t('compliance.worm.title')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>{t('compliance.worm.desc')}</CardDescription>
                </div>
                <div className='flex flex-wrap items-center gap-2'>
                  <RemoteEntityCombobox
                    queryKeyPrefix='compliance-spaces'
                    fetchPage={fetchAdminSpaceOptions}
                    value={wormSpaceFilter}
                    selectedLabel={resolveSpaceLabel(wormSpaceFilter)}
                    onChange={(val, opt) => {
                      rememberSpaceLabel(val, opt?.label)
                      setWormSpaceFilter(val)
                      setWormPage(1)
                    }}
                    placeholder={t('compliance.worm.allSpaces')}
                    searchPlaceholder={t('combobox.searchSpaces')}
                    className='w-56'
                    testId='worm-filter-space'
                  />
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => void wormQ.refetch()}
                  >
                    <RefreshCw className='mr-1.5 size-3.5' />
                    {t('common.refresh')}
                  </Button>
                  {canWrite && (
                    <Button
                      type='button'
                      size='sm'
                      disabled={!unlocked}
                      onClick={openCreateWorm}
                      data-testid='worm-create-btn'
                    >
                      <Plus className='mr-1.5 size-4' />
                      {t('compliance.worm.createBtn')}
                    </Button>
                  )}
                </div>
              </CardHeader>
              <CardContent className='space-y-3'>
                <div className='rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('compliance.worm.colName')}</TableHead>
                        <TableHead>{t('compliance.worm.colScope')}</TableHead>
                        <TableHead>{t('compliance.worm.colMode')}</TableHead>
                        <TableHead>{t('compliance.worm.colRetention')}</TableHead>
                        <TableHead>{t('common.status')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {wormPolicies.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={6}
                            className='py-8 text-center text-xs text-muted-foreground'
                          >
                            {wormQ.isLoading ? t('common.loading') : t('common.empty')}
                          </TableCell>
                        </TableRow>
                      ) : (
                        wormPolicies.map((pol) => {
                          const spName = resolveSpaceLabel(pol.spaceId)
                          const isCompliance = pol.mode === 'compliance'
                          return (
                            <TableRow key={pol.policyId} data-testid={`worm-policy-row-${pol.policyId}`}>
                              <TableCell className='text-xs'>
                                <div className='font-medium'>{pol.name}</div>
                                {pol.description && (
                                  <p className='max-w-xs truncate text-[11px] text-muted-foreground'>
                                    {pol.description}
                                  </p>
                                )}
                              </TableCell>
                              <TableCell className='text-xs'>
                                <Badge variant='outline' className='text-[10px]'>
                                  {t(`compliance.scopes.${pol.scopeType}`, {
                                    defaultValue: pol.scopeType,
                                  })}
                                </Badge>
                                <div className='mt-1 font-mono text-[11px] text-muted-foreground'>
                                  {spName || pol.spaceId}
                                  {pol.scopeType === 'folder' ? ` / ${pol.targetId}` : ''}
                                </div>
                              </TableCell>
                              <TableCell>
                                {isCompliance ? (
                                  <Badge
                                    variant='destructive'
                                    className='gap-1 text-[11px]'
                                    data-testid={`worm-mode-${pol.policyId}`}
                                  >
                                    <ShieldAlert className='size-3' />
                                    {t('compliance.worm.modeCompliance')}
                                  </Badge>
                                ) : (
                                  <Badge
                                    variant='secondary'
                                    className='text-[11px]'
                                    data-testid={`worm-mode-${pol.policyId}`}
                                  >
                                    {t('compliance.worm.modeGovernance')}
                                  </Badge>
                                )}
                              </TableCell>
                              <TableCell className='text-xs'>
                                <div className='font-mono font-medium'>
                                  {t('compliance.worm.retentionDaysValue', {
                                    days: pol.retentionDays,
                                  })}
                                </div>
                                {pol.immutableEdits && (
                                  <Badge variant='outline' className='mt-1 text-[10px]'>
                                    {t('compliance.worm.immutableEditsBadge')}
                                  </Badge>
                                )}
                              </TableCell>
                              <TableCell>
                                <Badge
                                  variant={pol.enabled ? 'secondary' : 'outline'}
                                  className='text-[11px]'
                                >
                                  {pol.enabled
                                    ? t('compliance.worm.enabledBadge')
                                    : t('compliance.worm.disabledBadge')}
                                </Badge>
                              </TableCell>
                              <TableCell className='text-right'>
                                {canWrite && (
                                  <div className='flex justify-end gap-1'>
                                    <Button
                                      type='button'
                                      size='sm'
                                      variant='outline'
                                      className='h-7 gap-1 text-xs'
                                      disabled={!unlocked}
                                      onClick={() => openEditWorm(pol)}
                                      data-testid={`worm-edit-btn-${pol.policyId}`}
                                    >
                                      <Pencil className='size-3' />
                                      <span>{t('common.edit')}</span>
                                    </Button>
                                    <Button
                                      type='button'
                                      size='icon'
                                      variant='ghost'
                                      className='h-7 w-7 text-destructive'
                                      disabled={!unlocked || (isCompliance && pol.enabled)}
                                      aria-label={
                                        isCompliance && pol.enabled
                                          ? t('compliance.worm.complianceImmutableTooltip')
                                          : t('common.delete')
                                      }
                                      title={
                                        isCompliance && pol.enabled
                                          ? t('compliance.worm.complianceImmutableTooltip')
                                          : t('common.delete')
                                      }
                                      onClick={() => setDeleteWormTarget(pol)}
                                      data-testid={`worm-delete-btn-${pol.policyId}`}
                                    >
                                      <Trash2 className='size-3.5' />
                                    </Button>
                                  </div>
                                )}
                              </TableCell>
                            </TableRow>
                          )
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>

                {wormTotal > PAGE_SIZE && (
                  <div
                    className='flex items-center justify-between text-xs text-muted-foreground'
                    data-testid='worm-pagination'
                  >
                    <span>
                      {t('common.paginationSummary', { page: wormPage, total: wormTotal })}
                    </span>
                    <div className='flex gap-2'>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        disabled={wormPage <= 1}
                        onClick={() => setWormPage((p) => Math.max(1, p - 1))}
                      >
                        {t('common.prevPage')}
                      </Button>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        disabled={wormPage >= wormTotalPages}
                        onClick={() => setWormPage((p) => p + 1)}
                      >
                        {t('common.nextPage')}
                      </Button>
                    </div>
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>

          {/* Tab 3: Document Sensitivity Labels */}
          <TabsContent value='labels' className='space-y-4'>
            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
                <div>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <Tag className='size-4 text-primary' />
                    <span>{t('compliance.labels.title')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>
                    {t('compliance.labels.desc')}
                  </CardDescription>
                </div>
                <div className='flex flex-wrap items-center gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => void labelsQ.refetch()}
                  >
                    <RefreshCw className='mr-1.5 size-3.5' />
                    {t('common.refresh')}
                  </Button>
                  {canWriteDlp && (
                    <Button
                      type='button'
                      size='sm'
                      onClick={openCreateLabel}
                      data-testid='sensitivity-label-create-btn'
                    >
                      <Plus className='mr-1.5 size-4' />
                      {t('compliance.labels.createBtn')}
                    </Button>
                  )}
                </div>
              </CardHeader>
              <CardContent className='space-y-3'>
                {!sensitivityLabelsFeatureEnabled && (
                  <div
                    className='flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300'
                    data-testid='sensitivity-labels-disabled-banner'
                  >
                    <AlertTriangle className='mt-0.5 size-4 shrink-0' />
                    <span>{t('compliance.labels.featureDisabledHint')}</span>
                  </div>
                )}

                <div className='rounded-md border'>
                  <Table data-testid='sensitivity-labels-table'>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('compliance.labels.colLabel')}</TableHead>
                        <TableHead>{t('compliance.labels.colRank')}</TableHead>
                        <TableHead>{t('compliance.labels.colPolicies')}</TableHead>
                        <TableHead>{t('common.status')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {sensitivityLabels.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={5}
                            className='py-8 text-center text-xs text-muted-foreground'
                          >
                            {labelsQ.isLoading ? t('common.loading') : t('common.empty')}
                          </TableCell>
                        </TableRow>
                      ) : (
                        sensitivityLabels.map((lbl) => (
                          <TableRow
                            key={lbl.labelId}
                            data-testid={`sensitivity-label-row-${lbl.key}`}
                          >
                            <TableCell className='text-xs'>
                              <div className='flex items-center gap-2'>
                                <span
                                  className='inline-block size-3 shrink-0 rounded-full border'
                                  style={{ backgroundColor: lbl.color || '#64748b' }}
                                />
                                <span className='font-medium'>{lbl.name}</span>
                                <code className='rounded bg-muted px-1 py-0.5 font-mono text-[10px] text-muted-foreground'>
                                  {lbl.key}
                                </code>
                              </div>
                              {lbl.description && (
                                <p className='mt-0.5 max-w-md truncate text-[11px] text-muted-foreground'>
                                  {lbl.description}
                                </p>
                              )}
                            </TableCell>
                            <TableCell className='font-mono text-xs'>{lbl.rank}</TableCell>
                            <TableCell>
                              <div className='flex flex-wrap gap-1'>
                                {lbl.forceWatermark && (
                                  <Badge variant='secondary' className='text-[10px]'>
                                    {t('compliance.labels.policyWatermark')}
                                  </Badge>
                                )}
                                {lbl.forceRasterPreview && (
                                  <Badge variant='secondary' className='text-[10px]'>
                                    {t('compliance.labels.policyForceRaster')}
                                  </Badge>
                                )}
                                {lbl.forbidAnyShare ? (
                                  <Badge variant='destructive' className='text-[10px]'>
                                    {t('compliance.labels.policyForbidAnyShare')}
                                  </Badge>
                                ) : lbl.forbidPublicShare ? (
                                  <Badge variant='outline' className='text-[10px]'>
                                    {t('compliance.labels.policyForbidPublicShare')}
                                  </Badge>
                                ) : null}
                                {lbl.requireStepUp2FA && (
                                  <Badge variant='outline' className='text-[10px]'>
                                    {t('compliance.labels.policyStepUp')}
                                  </Badge>
                                )}
                                {lbl.disableDownload && (
                                  <Badge variant='destructive' className='text-[10px]'>
                                    {t('compliance.labels.policyDisableDownload')}
                                  </Badge>
                                )}
                                {(lbl.allowedCidrs?.length ?? 0) > 0 && (
                                  <Badge variant='outline' className='font-mono text-[10px]'>
                                    {t('compliance.labels.cidrCountBadge', {
                                      count: lbl.allowedCidrs.length,
                                    })}
                                  </Badge>
                                )}
                                {!lbl.forceWatermark &&
                                  !lbl.forceRasterPreview &&
                                  !lbl.forbidPublicShare &&
                                  !lbl.forbidAnyShare &&
                                  !lbl.requireStepUp2FA &&
                                  !lbl.disableDownload &&
                                  (lbl.allowedCidrs?.length ?? 0) === 0 && (
                                    <span className='text-[11px] text-muted-foreground'>—</span>
                                  )}
                              </div>
                            </TableCell>
                            <TableCell>
                              <Badge
                                variant={lbl.enabled ? 'secondary' : 'outline'}
                                className='text-[11px]'
                              >
                                {lbl.enabled
                                  ? t('compliance.worm.enabledBadge')
                                  : t('compliance.worm.disabledBadge')}
                              </Badge>
                            </TableCell>
                            <TableCell className='text-right'>
                              {canWriteDlp && (
                                <div className='flex justify-end gap-1'>
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='outline'
                                    className='h-7 gap-1 text-xs'
                                    onClick={() => openEditLabel(lbl)}
                                    data-testid={`sensitivity-label-edit-${lbl.key}`}
                                  >
                                    <Pencil className='size-3' />
                                    <span>{t('common.edit')}</span>
                                  </Button>
                                  <Button
                                    type='button'
                                    size='icon'
                                    variant='ghost'
                                    className='h-7 w-7 text-destructive'
                                    aria-label={t('common.delete')}
                                    title={t('common.delete')}
                                    onClick={() => setDeleteLabelTarget(lbl)}
                                    data-testid={`sensitivity-label-delete-${lbl.key}`}
                                  >
                                    <Trash2 className='size-3.5' />
                                  </Button>
                                </div>
                              )}
                            </TableCell>
                          </TableRow>
                        ))
                      )}
                    </TableBody>
                  </Table>
                </div>
              </CardContent>
            </Card>
          </TabsContent>

          {/* Tab 4: Compliance Posture & Review Reports */}
          <TabsContent value='reports' className='space-y-4'>
            <Card data-testid='compliance-posture-card'>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
                <div>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <FileBarChart2 className='size-4 text-primary' />
                    <span>{t('compliance.reports.postureTitle')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>
                    {t('compliance.reports.postureDesc')}
                    {postureQ.data?.generatedAt && (
                      <span className='ml-2 font-mono text-[11px]'>
                        ({new Date(postureQ.data.generatedAt).toLocaleString()})
                      </span>
                    )}
                  </CardDescription>
                </div>
                <div className='flex flex-wrap items-center gap-2'>
                  <RemoteEntityCombobox
                    queryKeyPrefix='compliance-spaces'
                    fetchPage={fetchAdminSpaceOptions}
                    value={reportSpaceId}
                    selectedLabel={resolveSpaceLabel(reportSpaceId)}
                    onChange={(val, opt) => {
                      rememberSpaceLabel(val, opt?.label)
                      setReportSpaceId(val)
                    }}
                    placeholder={t('compliance.worm.allSpaces')}
                    searchPlaceholder={t('combobox.searchSpaces')}
                    className='w-56'
                    testId='compliance-reports-space-filter'
                  />
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => void postureQ.refetch()}
                  >
                    <RefreshCw className='mr-1.5 size-3.5' />
                    {t('common.refresh')}
                  </Button>
                </div>
              </CardHeader>
              <CardContent>
                {postureQ.isLoading ? (
                  <p className='py-6 text-center text-xs text-muted-foreground'>
                    {t('common.loading')}
                  </p>
                ) : postureQ.isError || !postureSummary ? (
                  <div className='flex items-center justify-between gap-2 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2.5 text-xs text-destructive'>
                    <span>
                      {postureQ.isError
                        ? parseAdminError(postureQ.error).message
                        : t('common.empty')}
                    </span>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      className='h-7 text-xs'
                      onClick={() => void postureQ.refetch()}
                    >
                      <RefreshCw className='mr-1 size-3' />
                      {t('common.refresh')}
                    </Button>
                  </div>
                ) : (
                  <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                    <div
                      className='rounded-lg border bg-card p-3'
                      data-testid='posture-kpi-mfa'
                    >
                      <div className='text-[11px] text-muted-foreground'>
                        {t('compliance.reports.kpiMfaCoverage')}
                      </div>
                      <div className='mt-1 text-xl font-bold tabular-nums'>
                        {summaryNumber(postureSummary, 'mfaCoveragePercent').toFixed(1)}%
                      </div>
                      <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                        {summaryNumber(postureSummary, 'mfaEnabledCount')} /{' '}
                        {summaryNumber(postureSummary, 'totalAccounts')}
                      </div>
                    </div>

                    <div
                      className='rounded-lg border bg-card p-3'
                      data-testid='posture-kpi-holds'
                    >
                      <div className='text-[11px] text-muted-foreground'>
                        {t('compliance.reports.kpiLegalHolds')}
                      </div>
                      <div className='mt-1 text-xl font-bold tabular-nums'>
                        {summaryNumber(postureSummary, 'legalHoldsActive')}
                      </div>
                      <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                        {t('compliance.reports.kpiLegalHoldsReleased', {
                          count: summaryNumber(postureSummary, 'legalHoldsReleased'),
                        })}
                      </div>
                    </div>

                    <div
                      className='rounded-lg border bg-card p-3'
                      data-testid='posture-kpi-worm'
                    >
                      <div className='text-[11px] text-muted-foreground'>
                        {t('compliance.reports.kpiWormPolicies')}
                      </div>
                      <div className='mt-1 text-xl font-bold tabular-nums'>
                        {summaryNumber(postureSummary, 'wormPoliciesActive')}
                      </div>
                      <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                        {t('compliance.reports.kpiWormBreakdown', {
                          compliance: summaryNumber(postureSummary, 'complianceModeWormPolicies'),
                          governance: summaryNumber(postureSummary, 'governanceModeWormPolicies'),
                        })}
                      </div>
                    </div>

                    <div
                      className='rounded-lg border bg-card p-3'
                      data-testid='posture-kpi-labels'
                    >
                      <div className='text-[11px] text-muted-foreground'>
                        {t('compliance.reports.kpiSensitivityLabels')}
                      </div>
                      <div className='mt-1 text-xl font-bold tabular-nums'>
                        {summaryNumber(postureSummary, 'sensitivityLabelsEnabledCount')} /{' '}
                        {summaryNumber(postureSummary, 'sensitivityLabelsTotal')}
                      </div>
                      <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                        {t('compliance.reports.kpiLabeledResources', {
                          spaces: summaryNumber(postureSummary, 'labeledSpacesCount'),
                          nodes: summaryNumber(postureSummary, 'labeledNodesCount'),
                        })}
                      </div>
                    </div>

                    <div
                      className='rounded-lg border bg-card p-3'
                      data-testid='posture-kpi-protected-dirs'
                    >
                      <div className='text-[11px] text-muted-foreground'>
                        {t('compliance.reports.kpiProtectedDirs')}
                      </div>
                      <div className='mt-1 text-xl font-bold tabular-nums'>
                        {summaryNumber(postureSummary, 'protectedDirectoriesCount')}
                      </div>
                      <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                        {t('compliance.reports.kpiActiveAclRules', {
                          count: summaryNumber(postureSummary, 'activeAclRulesCount'),
                        })}
                      </div>
                    </div>

                    <div
                      className='rounded-lg border bg-card p-3'
                      data-testid='posture-kpi-shares'
                    >
                      <div className='text-[11px] text-muted-foreground'>
                        {t('compliance.reports.kpiActiveShares')}
                      </div>
                      <div className='mt-1 text-xl font-bold tabular-nums'>
                        {summaryNumber(postureSummary, 'activeSharesCount')}
                      </div>
                      <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                        {t('compliance.reports.kpiSharesBreakdown', {
                          publicCount: summaryNumber(postureSummary, 'activePublicSharesCount'),
                          internalCount: summaryNumber(postureSummary, 'activeInternalSharesCount'),
                        })}
                      </div>
                    </div>

                    <div
                      className='rounded-lg border bg-card p-3'
                      data-testid='posture-kpi-overdue'
                    >
                      <div className='text-[11px] text-muted-foreground'>
                        {t('compliance.reports.kpiOverdueReviews')}
                      </div>
                      <div className='mt-1 text-xl font-bold tabular-nums'>
                        {summaryNumber(postureSummary, 'overdueReviewsCount')}
                      </div>
                      <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                        {t('compliance.reports.kpiExpiringAcl', {
                          count: summaryNumber(postureSummary, 'expiringRules30dCount'),
                        })}
                      </div>
                    </div>

                    <div
                      className='rounded-lg border bg-card p-3'
                      data-testid='posture-kpi-accounts-risk'
                    >
                      <div className='text-[11px] text-muted-foreground'>
                        {t('compliance.reports.kpiRestrictedAccounts')}
                      </div>
                      <div className='mt-1 text-xl font-bold tabular-nums'>
                        {summaryNumber(postureSummary, 'restrictedAccountsCount')}
                      </div>
                      <div className='mt-0.5 text-[11px] text-muted-foreground tabular-nums'>
                        {t('compliance.reports.kpiLockedAccounts', {
                          count: summaryNumber(postureSummary, 'currentlyLockedCount'),
                        })}
                      </div>
                    </div>
                  </div>
                )}
              </CardContent>
            </Card>

            <Card data-testid='compliance-export-card'>
              <CardHeader className='pb-3'>
                <CardTitle className='flex items-center gap-2 text-base'>
                  <Download className='size-4 text-primary' />
                  <span>{t('compliance.reports.exportTitle')}</span>
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('compliance.reports.exportDesc')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('compliance.reports.formatLabel')}</Label>
                    <select
                      value={exportFormat}
                      onChange={(e) => setExportFormat(e.target.value as 'json' | 'csv')}
                      className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                      data-testid='compliance-export-format'
                    >
                      <option value='json'>JSON</option>
                      <option value='csv'>CSV</option>
                    </select>
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('compliance.reports.spaceScopeLabel')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='compliance-spaces'
                      fetchPage={fetchAdminSpaceOptions}
                      value={reportSpaceId}
                      selectedLabel={resolveSpaceLabel(reportSpaceId)}
                      onChange={(val, opt) => {
                        rememberSpaceLabel(val, opt?.label)
                        setReportSpaceId(val)
                      }}
                      placeholder={t('compliance.worm.allSpaces')}
                      searchPlaceholder={t('combobox.searchSpaces')}
                      testId='compliance-export-space'
                    />
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('compliance.reports.sinceLabel')}</Label>
                    <Input
                      type='datetime-local'
                      value={exportSince}
                      onChange={(e) => setExportSince(e.target.value)}
                      data-testid='compliance-export-since'
                    />
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('compliance.reports.untilLabel')}</Label>
                    <Input
                      type='datetime-local'
                      value={exportUntil}
                      onChange={(e) => setExportUntil(e.target.value)}
                      data-testid='compliance-export-until'
                    />
                  </div>
                </div>

                <div className='space-y-2'>
                  <Label className='text-xs'>{t('compliance.reports.sectionsLabel')}</Label>
                  <div className='grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
                    {COMPLIANCE_SECTIONS.map((sec) => {
                      const checked = exportSections.includes(sec)
                      return (
                        <label
                          key={sec}
                          className='flex cursor-pointer items-center gap-2 rounded-md border px-3 py-2 text-xs hover:bg-muted/40'
                        >
                          <Checkbox
                            checked={checked}
                            onCheckedChange={() => toggleExportSection(sec)}
                            data-testid={`compliance-section-${sec}`}
                          />
                          <span>{t(`compliance.reports.sections.${sec}`)}</span>
                        </label>
                      )
                    })}
                  </div>
                </div>

                <div className='flex flex-wrap items-center justify-between gap-3 pt-1'>
                  <p className='text-xs text-muted-foreground'>
                    {!unlocked
                      ? t('compliance.reports.sudoRequiredHint')
                      : t('compliance.reports.digestHint')}
                  </p>
                  <Button
                    type='button'
                    disabled={
                      !unlocked || exportSections.length === 0 || exportReportMut.isPending
                    }
                    onClick={() => exportReportMut.mutate()}
                    data-testid='compliance-export-submit'
                  >
                    <Download className='mr-1.5 size-4' />
                    {exportReportMut.isPending
                      ? t('common.saving')
                      : t('compliance.reports.exportBtn', {
                          format: exportFormat.toUpperCase(),
                        })}
                  </Button>
                </div>

                {lastExport && (
                  <div
                    className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 px-3 py-2.5 text-xs'
                    data-testid='compliance-export-digest-banner'
                  >
                    <div className='space-y-0.5'>
                      <div className='flex items-center gap-1.5 font-medium text-emerald-800 dark:text-emerald-300'>
                        <CheckCircle2 className='size-4 shrink-0' />
                        <span>
                          {t('compliance.reports.digestBannerTitle', {
                            file: lastExport.filename,
                            count: lastExport.count,
                          })}
                        </span>
                      </div>
                      <div className='font-mono text-[11px] text-muted-foreground'>
                        SHA-256: <span data-testid='compliance-export-sha256'>{lastExport.sha256}</span>
                      </div>
                    </div>
                    {lastExport.sha256 && (
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        className='h-7 gap-1 text-xs'
                        onClick={async () => {
                          const ok = await copyTextToClipboard(lastExport.sha256)
                          if (ok) toast.success(t('common.copied'))
                          else toast.error(t('common.error'))
                        }}
                      >
                        <Copy className='size-3' />
                        <span>SHA-256</span>
                      </Button>
                    )}
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>

        {/* Create Legal Hold Dialog */}
        <Dialog open={holdCreateOpen} onOpenChange={setHoldCreateOpen}>
          <DialogContent className='sm:max-w-lg' data-testid='hold-create-dialog'>
            <DialogHeader>
              <DialogTitle>{t('compliance.holds.createDialogTitle')}</DialogTitle>
              <DialogDescription>{t('compliance.holds.createDialogDesc')}</DialogDescription>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                createHoldMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.holds.nameLabel')}</Label>
                  <Input
                    value={holdName}
                    onChange={(e) => setHoldName(e.target.value)}
                    required
                    placeholder='2026 Regulatory Audit Preservation'
                    data-testid='hold-form-name'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.holds.caseNumberLabel')}</Label>
                  <Input
                    value={holdCaseNumber}
                    onChange={(e) => setHoldCaseNumber(e.target.value)}
                    placeholder='CASE-2026-001'
                    className='font-mono text-xs'
                    data-testid='hold-form-case'
                  />
                </div>
              </div>

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.holds.scopeTypeLabel')}</Label>
                  <select
                    value={holdScopeType}
                    onChange={(e) =>
                      setHoldScopeType(e.target.value as adminAPI.LegalHoldScopeType)
                    }
                    className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                    data-testid='hold-form-scope'
                  >
                    <option value='space'>{t('compliance.scopes.space')}</option>
                    <option value='folder'>{t('compliance.scopes.folder')}</option>
                    <option value='node'>{t('compliance.scopes.node')}</option>
                    <option value='account'>{t('compliance.scopes.account')}</option>
                  </select>
                </div>

                {holdScopeType !== 'account' && (
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('spaces.name')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='compliance-spaces'
                      fetchPage={fetchAdminSpaceOptions}
                      value={holdSpaceId}
                      selectedLabel={resolveSpaceLabel(holdSpaceId)}
                      onChange={(val, opt) => {
                        rememberSpaceLabel(val, opt?.label)
                        setHoldSpaceId(val)
                      }}
                      placeholder={t('acl.selectSpace')}
                      searchPlaceholder={t('combobox.searchSpaces')}
                      clearable={false}
                      testId='hold-form-space'
                    />
                  </div>
                )}
              </div>

              {holdScopeType !== 'space' && (
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.holds.targetIdLabel')}</Label>
                  <Input
                    value={holdTargetId}
                    onChange={(e) => setHoldTargetId(e.target.value)}
                    required
                    placeholder={t('compliance.holds.targetIdPlaceholder')}
                    className='font-mono text-xs'
                    data-testid='hold-form-target'
                  />
                </div>
              )}

              <div className='space-y-1'>
                <Label className='text-xs'>{t('compliance.holds.colReason')}</Label>
                <Textarea
                  value={holdReason}
                  onChange={(e) => setHoldReason(e.target.value)}
                  rows={2}
                  placeholder={t('compliance.holds.reasonPlaceholder')}
                  data-testid='hold-form-reason'
                />
              </div>

              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setHoldCreateOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  disabled={
                    createHoldMut.isPending || (holdScopeType !== 'account' && !holdSpaceId)
                  }
                  data-testid='hold-form-submit'
                >
                  {createHoldMut.isPending ? t('common.saving') : t('common.create')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        {/* Release Legal Hold Dialog */}
        <Dialog open={releaseTarget !== null} onOpenChange={(o) => !o && setReleaseTarget(null)}>
          <DialogContent className='sm:max-w-md' data-testid='hold-release-dialog'>
            <DialogHeader>
              <DialogTitle>{t('compliance.holds.releaseDialogTitle')}</DialogTitle>
              <DialogDescription>
                {t('compliance.holds.releaseDialogDesc', { name: releaseTarget?.name || '' })}
              </DialogDescription>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                releaseHoldMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label className='text-xs'>{t('compliance.holds.releaseReasonLabel')}</Label>
                <Textarea
                  value={releaseReason}
                  onChange={(e) => setReleaseReason(e.target.value)}
                  rows={2}
                  required
                  placeholder={t('compliance.holds.releaseReasonPlaceholder')}
                  data-testid='hold-release-reason'
                />
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setReleaseTarget(null)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  disabled={releaseHoldMut.isPending}
                  data-testid='hold-release-submit'
                >
                  {releaseHoldMut.isPending
                    ? t('common.saving')
                    : t('compliance.holds.releaseBtn')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        {/* Create / Edit WORM Policy Dialog */}
        <Dialog open={wormModalOpen} onOpenChange={setWormModalOpen}>
          <DialogContent
            className='max-h-[88vh] overflow-y-auto sm:max-w-lg'
            data-testid='worm-dialog'
          >
            <DialogHeader>
              <DialogTitle>
                {editingWorm
                  ? t('compliance.worm.editDialogTitle')
                  : t('compliance.worm.createDialogTitle')}
              </DialogTitle>
              <DialogDescription>{t('compliance.worm.dialogDesc')}</DialogDescription>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                saveWormMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label className='text-xs'>{t('compliance.worm.colName')}</Label>
                <Input
                  value={wormName}
                  onChange={(e) => setWormName(e.target.value)}
                  required
                  placeholder='7-Year Financial Record Immutability'
                  data-testid='worm-form-name'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.description')}</Label>
                <Textarea
                  value={wormDesc}
                  onChange={(e) => setWormDesc(e.target.value)}
                  rows={2}
                />
              </div>

              {!editingWorm && (
                <>
                  <div className='grid gap-3 sm:grid-cols-2'>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('compliance.holds.scopeTypeLabel')}</Label>
                      <select
                        value={wormScopeType}
                        onChange={(e) => setWormScopeType(e.target.value as 'space' | 'folder')}
                        className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
                        data-testid='worm-form-scope'
                      >
                        <option value='space'>{t('compliance.scopes.space')}</option>
                        <option value='folder'>{t('compliance.scopes.folder')}</option>
                      </select>
                    </div>
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('spaces.name')}</Label>
                      <RemoteEntityCombobox
                        queryKeyPrefix='compliance-spaces'
                        fetchPage={fetchAdminSpaceOptions}
                        value={wormSpaceId}
                        selectedLabel={resolveSpaceLabel(wormSpaceId)}
                        onChange={(val, opt) => {
                          rememberSpaceLabel(val, opt?.label)
                          setWormSpaceId(val)
                        }}
                        placeholder={t('acl.selectSpace')}
                        searchPlaceholder={t('combobox.searchSpaces')}
                        clearable={false}
                        testId='worm-form-space'
                      />
                    </div>
                  </div>
                  {wormScopeType === 'folder' && (
                    <div className='space-y-1'>
                      <Label className='text-xs'>{t('compliance.worm.folderNodeIdLabel')}</Label>
                      <Input
                        value={wormTargetId}
                        onChange={(e) => setWormTargetId(e.target.value)}
                        required
                        className='font-mono text-xs'
                      />
                    </div>
                  )}
                </>
              )}

              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.worm.retentionDaysLabel')}</Label>
                  <Input
                    type='number'
                    min={editingWorm?.mode === 'compliance' ? editingWorm.retentionDays : 1}
                    max={36500}
                    value={wormRetentionDays}
                    onChange={(e) => setWormRetentionDays(e.target.value)}
                    required
                    data-testid='worm-form-days'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.worm.colMode')}</Label>
                  <select
                    value={wormMode}
                    disabled={Boolean(editingWorm)}
                    onChange={(e) => setWormMode(e.target.value as adminAPI.WORMMode)}
                    className='h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm disabled:opacity-60'
                    data-testid='worm-form-mode'
                  >
                    <option value='governance'>{t('compliance.worm.modeGovernance')}</option>
                    <option value='compliance'>{t('compliance.worm.modeCompliance')}</option>
                  </select>
                </div>
              </div>

              {wormMode === 'compliance' && (
                <div
                  className='flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2.5 text-xs text-destructive'
                  data-testid='worm-compliance-warning'
                >
                  <AlertTriangle className='mt-0.5 size-4 shrink-0' />
                  <p>{t('compliance.worm.complianceModeWarning')}</p>
                </div>
              )}

              <div className='flex items-center justify-between rounded-md border px-3 py-2'>
                <div>
                  <Label className='text-xs'>{t('compliance.worm.immutableEditsLabel')}</Label>
                  <p className='text-[11px] text-muted-foreground'>
                    {t('compliance.worm.immutableEditsHint')}
                  </p>
                </div>
                <Switch checked={wormImmutableEdits} onCheckedChange={setWormImmutableEdits} />
              </div>

              <div className='flex items-center justify-between rounded-md border px-3 py-2'>
                <Label className='text-xs'>{t('compliance.worm.enabledLabel')}</Label>
                <Switch
                  checked={wormEnabled}
                  disabled={editingWorm?.mode === 'compliance'}
                  onCheckedChange={setWormEnabled}
                />
              </div>

              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setWormModalOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  variant={wormMode === 'compliance' && !editingWorm ? 'destructive' : 'default'}
                  disabled={saveWormMut.isPending || (!editingWorm && !wormSpaceId)}
                  data-testid='worm-form-submit'
                >
                  {saveWormMut.isPending ? t('common.saving') : t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        {/* Create / Edit Sensitivity Label Dialog */}
        <Dialog open={labelDialogOpen} onOpenChange={setLabelDialogOpen}>
          <DialogContent
            className='max-h-[90vh] overflow-y-auto sm:max-w-lg'
            data-testid='sensitivity-label-dialog'
          >
            <DialogHeader>
              <DialogTitle>
                {editingLabel
                  ? t('compliance.labels.editDialogTitle')
                  : t('compliance.labels.createDialogTitle')}
              </DialogTitle>
              <DialogDescription>{t('compliance.labels.dialogDesc')}</DialogDescription>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                const resolved = labelCidrInput.trim()
                  ? tryAddCidrs(labelCidrInput)
                  : labelAllowedCidrs
                if (resolved === null) return
                saveLabelMut.mutate(resolved)
              }}
              className='space-y-3'
            >
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.labels.keyLabel')}</Label>
                  <Input
                    value={labelKey}
                    onChange={(e) => setLabelKey(e.target.value)}
                    required
                    disabled={Boolean(editingLabel)}
                    placeholder='confidential'
                    className='font-mono text-xs'
                    data-testid='label-form-key'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.labels.nameLabel')}</Label>
                  <Input
                    value={labelName}
                    onChange={(e) => setLabelName(e.target.value)}
                    required
                    placeholder='Confidential'
                    data-testid='label-form-name'
                  />
                </div>
              </div>

              <div className='space-y-1'>
                <Label className='text-xs'>{t('spaces.description')}</Label>
                <Textarea
                  value={labelDesc}
                  onChange={(e) => setLabelDesc(e.target.value)}
                  rows={2}
                  data-testid='label-form-description'
                />
              </div>

              <div className='grid gap-3 sm:grid-cols-3'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.labels.colorLabel')}</Label>
                  <div className='flex items-center gap-2'>
                    <input
                      type='color'
                      value={/^#[0-9a-fA-F]{6}$/.test(labelColor) ? labelColor : '#dc2626'}
                      onChange={(e) => setLabelColor(e.target.value)}
                      className='h-9 w-10 cursor-pointer rounded border border-input bg-background p-0.5'
                    />
                    <Input
                      value={labelColor}
                      onChange={(e) => setLabelColor(e.target.value)}
                      className='font-mono text-xs'
                      data-testid='label-form-color'
                    />
                  </div>
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('compliance.labels.colRank')}</Label>
                  <Input
                    type='number'
                    min={0}
                    max={1000}
                    value={labelRank}
                    onChange={(e) => setLabelRank(e.target.value)}
                    data-testid='label-form-rank'
                  />
                </div>
                <div className='flex items-end'>
                  <div className='flex h-9 w-full items-center justify-between rounded-md border px-2.5'>
                    <Label className='text-xs'>{t('compliance.labels.enabledLabel')}</Label>
                    <Switch
                      checked={labelEnabled}
                      onCheckedChange={setLabelEnabled}
                      data-testid='label-form-enabled'
                    />
                  </div>
                </div>
              </div>

              <div className='space-y-2 rounded-md border p-3'>
                <div className='text-xs font-medium'>{t('compliance.labels.colPolicies')}</div>
                <div className='flex items-center justify-between'>
                  <Label className='text-xs font-normal'>
                    {t('compliance.labels.policyWatermark')}
                  </Label>
                  <Switch
                    checked={labelForceWatermark}
                    onCheckedChange={setLabelForceWatermark}
                    data-testid='label-form-force-watermark'
                  />
                </div>
                <div className='flex items-center justify-between'>
                  <Label className='text-xs font-normal'>
                    {t('compliance.labels.policyForceRaster')}
                  </Label>
                  <Switch
                    checked={labelForceRasterPreview}
                    onCheckedChange={setLabelForceRasterPreview}
                    data-testid='label-form-force-raster'
                  />
                </div>
                <div className='flex items-center justify-between'>
                  <Label className='text-xs font-normal'>
                    {t('compliance.labels.policyForbidPublicShare')}
                  </Label>
                  <Switch
                    checked={labelForbidPublicShare}
                    onCheckedChange={setLabelForbidPublicShare}
                    data-testid='label-form-forbid-public-share'
                  />
                </div>
                <div className='flex items-center justify-between'>
                  <Label className='text-xs font-normal'>
                    {t('compliance.labels.policyForbidAnyShare')}
                  </Label>
                  <Switch
                    checked={labelForbidAnyShare}
                    onCheckedChange={setLabelForbidAnyShare}
                    data-testid='label-form-forbid-any-share'
                  />
                </div>
                <div className='flex items-center justify-between'>
                  <Label className='text-xs font-normal'>
                    {t('compliance.labels.policyStepUp')}
                  </Label>
                  <Switch
                    checked={labelRequireStepUp}
                    onCheckedChange={setLabelRequireStepUp}
                    data-testid='label-form-step-up'
                  />
                </div>
                <div className='flex items-center justify-between'>
                  <Label className='text-xs font-normal'>
                    {t('compliance.labels.policyDisableDownload')}
                  </Label>
                  <Switch
                    checked={labelDisableDownload}
                    onCheckedChange={setLabelDisableDownload}
                    data-testid='label-form-disable-download'
                  />
                </div>
              </div>

              <div className='space-y-2'>
                <Label className='text-xs'>{t('compliance.labels.allowedCidrsLabel')}</Label>
                <div className='flex gap-2'>
                  <Input
                    value={labelCidrInput}
                    onChange={(e) => {
                      setLabelCidrInput(e.target.value)
                      if (labelCidrError) setLabelCidrError('')
                    }}
                    onKeyDown={(e) => {
                      if (e.nativeEvent.isComposing || e.keyCode === 229) return
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        tryAddCidrs(labelCidrInput)
                      }
                    }}
                    placeholder='10.0.0.0/8, 192.168.1.10'
                    className='font-mono text-xs'
                    data-testid='label-form-cidr-input'
                  />
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => tryAddCidrs(labelCidrInput)}
                    data-testid='label-form-cidr-add'
                  >
                    <Plus className='mr-1 size-3.5' />
                    {t('compliance.labels.addCidrBtn')}
                  </Button>
                </div>
                {labelCidrError && (
                  <p
                    className='text-[11px] text-destructive'
                    data-testid='label-form-cidr-error'
                  >
                    {labelCidrError}
                  </p>
                )}
                {labelAllowedCidrs.length > 0 && (
                  <div className='flex flex-wrap gap-1.5'>
                    {labelAllowedCidrs.map((cidr) => (
                      <Badge
                        key={cidr}
                        variant='secondary'
                        className='gap-1 font-mono text-[11px]'
                        data-testid={`label-form-cidr-chip-${cidr}`}
                      >
                        <span>{cidr}</span>
                        <button
                          type='button'
                          onClick={() =>
                            setLabelAllowedCidrs((prev) => prev.filter((item) => item !== cidr))
                          }
                          className='rounded-full hover:text-destructive'
                          aria-label={t('combobox.removeItem', { label: cidr })}
                          data-testid={`label-form-cidr-remove-${cidr}`}
                        >
                          <X className='size-3' />
                        </button>
                      </Badge>
                    ))}
                  </div>
                )}
              </div>

              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setLabelDialogOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  disabled={saveLabelMut.isPending}
                  data-testid='label-form-submit'
                >
                  {saveLabelMut.isPending ? t('common.saving') : t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        <ConfirmDialog
          open={deleteWormTarget !== null}
          onOpenChange={(o) => !o && setDeleteWormTarget(null)}
          destructive
          title={t('common.delete')}
          desc={t('compliance.worm.deleteConfirm', { name: deleteWormTarget?.name || '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deleteWormMut.isPending}
          handleConfirm={() => deleteWormTarget && deleteWormMut.mutate(deleteWormTarget.policyId)}
        />

        <ConfirmDialog
          open={deleteLabelTarget !== null}
          onOpenChange={(o) => !o && setDeleteLabelTarget(null)}
          destructive
          title={t('compliance.labels.deleteConfirmTitle')}
          desc={t('compliance.labels.deleteConfirmDesc', {
            name: deleteLabelTarget?.name || '',
            key: deleteLabelTarget?.key || '',
          })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deleteLabelMut.isPending}
          handleConfirm={() =>
            deleteLabelTarget && deleteLabelMut.mutate(deleteLabelTarget.labelId)
          }
        />
      </Main>
    </>
  )
}
