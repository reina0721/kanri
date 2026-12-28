import { useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertCircle,
  CheckCircle2,
  ExternalLink,
  FileText,
  Folder,
  Loader2,
  Network,
  Play,
  Plus,
  RefreshCw,
  Save,
  ShieldAlert,
  ShieldCheck,
  X,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { isValidCidrOrIp, isValidIpAddress, parseCidrListValue } from '@/lib/cidr'
import { fetchAdminSpaceOptions } from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { QueryErrorTableRow } from '@/components/query-error-state'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { AntivirusTab } from './antivirus-tab'
import { ContentDlpTab } from './content-dlp-tab'

interface DlpPolicyDraft {
  downloadAllowedCidrs: string[]
  downloadDeniedCidrs: string[]
  syncAllowedCidrs: string[]
  syncDeniedCidrs: string[]
  trustedInternalCidrs: string[]
  stepUpTtlMinutes: number
  requireStepUpOnAclChange: boolean
  requireStepUpOnSensitiveDownload: boolean
  sensitivityLabelsEnabled: boolean
}

function extractDlpPolicy(values?: Record<string, unknown>): DlpPolicyDraft {
  const v = values ?? {}
  const ttlRaw = Number(v.stepUpTtlMinutes)
  return {
    downloadAllowedCidrs: parseCidrListValue(v.downloadAllowedCidrs),
    downloadDeniedCidrs: parseCidrListValue(v.downloadDeniedCidrs),
    syncAllowedCidrs: parseCidrListValue(v.syncAllowedCidrs),
    syncDeniedCidrs: parseCidrListValue(v.syncDeniedCidrs),
    trustedInternalCidrs: parseCidrListValue(v.trustedInternalCidrs),
    stepUpTtlMinutes: Number.isFinite(ttlRaw) && ttlRaw >= 1 ? ttlRaw : 15,
    requireStepUpOnAclChange: Boolean(v.requireStepUpOnAclChange),
    requireStepUpOnSensitiveDownload:
      v.requireStepUpOnSensitiveDownload === undefined
        ? true
        : Boolean(v.requireStepUpOnSensitiveDownload),
    sensitivityLabelsEnabled:
      v.sensitivityLabelsEnabled === undefined ? true : Boolean(v.sensitivityLabelsEnabled),
  }
}

function serializeCidrField(
  key: string,
  cidrs: string[],
  schema?: adminAPI.RuntimeConfigSchema,
): string | string[] {
  const fieldSpec = schema?.fields.find((f) => f.key === key)
  const fieldType = fieldSpec?.type.toLowerCase()
  if (fieldType) {
    if (fieldType === 'string_list' || fieldType === '[]string' || fieldType === 'array') {
      return cidrs
    }
    return cidrs.join(', ')
  }
  // Fallback matching backend security.dlp schema when schema metadata is absent
  if (key === 'downloadDeniedCidrs' || key === 'syncDeniedCidrs') {
    return cidrs
  }
  return cidrs.join(', ')
}

function CidrChipEditor({
  label,
  hint,
  items,
  onChange,
  disabled,
  testId,
}: {
  label: string
  hint: string
  items: string[]
  onChange: (next: string[]) => void
  disabled?: boolean
  testId: string
}) {
  const { t } = useTranslation()
  const [input, setInput] = useState('')
  const trimmed = input.trim()
  const isInvalid = trimmed.length > 0 && !isValidCidrOrIp(trimmed)

  const handleAdd = () => {
    if (!trimmed || !isValidCidrOrIp(trimmed)) return
    if (!items.includes(trimmed)) {
      onChange([...items, trimmed])
    }
    setInput('')
  }

  return (
    <div className='space-y-2 rounded-lg border p-3' data-testid={testId}>
      <div>
        <Label className='text-xs font-medium'>{label}</Label>
        <p className='text-[11px] text-muted-foreground'>{hint}</p>
      </div>
      <div className='flex gap-2'>
        <Input
          value={input}
          disabled={disabled}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return
            if (e.key === 'Enter') {
              e.preventDefault()
              handleAdd()
            }
          }}
          placeholder='10.0.0.0/8, 2001:db8::/32'
          aria-invalid={isInvalid}
          className={`font-mono text-xs ${isInvalid ? 'border-destructive focus-visible:ring-destructive' : ''}`}
          data-testid={`${testId}-input`}
        />
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={disabled || !trimmed || isInvalid}
          onClick={handleAdd}
          data-testid={`${testId}-add`}
        >
          <Plus className='size-3.5' />
        </Button>
      </div>
      {isInvalid && (
        <p
          className='flex items-center gap-1 text-[11px] text-destructive'
          data-testid={`${testId}-error`}
        >
          <AlertCircle className='size-3 shrink-0' />
          <span>{t('dlp.invalidCidrError')}</span>
        </p>
      )}
      {items.length > 0 ? (
        <div className='flex flex-wrap gap-1.5'>
          {items.map((cidr) => (
            <Badge
              key={cidr}
              variant='secondary'
              className='gap-1 font-mono text-[11px]'
              data-testid={`${testId}-chip-${cidr}`}
            >
              <span>{cidr}</span>
              {!disabled && (
                <button
                  type='button'
                  onClick={() => onChange(items.filter((x) => x !== cidr))}
                  className='rounded-full hover:text-destructive'
                  aria-label={t('dlp.removeCidr', { cidr })}
                >
                  <X className='size-3' />
                </button>
              )}
            </Badge>
          ))}
        </div>
      ) : (
        <p className='text-[11px] text-muted-foreground'>{t('dlp.noCidrsConfigured')}</p>
      )}
    </div>
  )
}

export type DlpTabId =
  | 'policy'
  | 'protected-nodes'
  | 'ip-tester'
  | 'content-scan'
  | 'antivirus'

interface DlpCenterPageProps {
  initialTab?: DlpTabId
  onTabChange?: (tab: DlpTabId) => void
}

export function DlpCenterPage({
  initialTab = 'policy',
  onTabChange,
}: DlpCenterPageProps = {}) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) =>
    s.hasPermission('admin.dlp.write', 'admin.runtimeconfig.write'),
  )
  const [activeTab, setActiveTab] = useState<DlpTabId>(initialTab)
  const [prevInitialTab, setPrevInitialTab] = useState<DlpTabId>(initialTab)
  if (prevInitialTab !== initialTab) {
    setPrevInitialTab(initialTab)
    setActiveTab(initialTab)
  }

  // Tab 1: Policy draft state
  const [policyDraft, setPolicyDraft] = useState<DlpPolicyDraft | null>(null)
  const [stepUpTtlDraft, setStepUpTtlDraft] = useState<string | null>(null)
  const [changeNote, setChangeNote] = useState('')

  // Tab 2: Protected Nodes inventory state
  const [nodesSpaceId, setNodesSpaceId] = useState('')
  const [nodesSpaceLabel, setNodesSpaceLabel] = useState('')
  const [nodesFilter, setNodesFilter] = useState<
    'all' | 'step_up' | 'approval' | 'ip_restricted' | 'broken_inheritance'
  >('all')
  const [nodesPage, setNodesPage] = useState(1)

  // Tab 3: Live IP Policy Tester state
  const [testIp, setTestIp] = useState('')
  const [testScope, setTestScope] = useState<'download' | 'sync'>('download')
  const [testNodeCidrs, setTestNodeCidrs] = useState<string[]>([])
  const [testWithDraft, setTestWithDraft] = useState(false)
  const [testResult, setTestResult] = useState<adminAPI.DlpIpTestResult | null>(null)

  const dlpConfigQ = useQuery({
    queryKey: ['rc-namespace', 'security.dlp'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('security.dlp'),
  })

  const dlpStatusQ = useQuery({
    queryKey: ['admin-dlp-status'],
    queryFn: () => adminAPI.getDLPStatus(),
    retry: false,
  })

  const protectedNodesQ = useQuery({
    queryKey: ['admin-dlp-protected-nodes', nodesSpaceId, nodesFilter, nodesPage],
    queryFn: () =>
      adminAPI.listDlpProtectedNodes({
        spaceId: nodesSpaceId || undefined,
        filter: nodesFilter,
        page: nodesPage,
        pageSize: 25,
      }),
    placeholderData: keepPreviousData,
  })

  const effectivePolicy = useMemo(
    () => policyDraft ?? extractDlpPolicy(dlpConfigQ.data?.values),
    [policyDraft, dlpConfigQ.data?.values],
  )

  const updateDraft = <K extends keyof DlpPolicyDraft>(key: K, val: DlpPolicyDraft[K]) => {
    setPolicyDraft({ ...effectivePolicy, [key]: val })
  }

  const dlpConfigReady = Boolean(dlpConfigQ.data) && !dlpConfigQ.isError

  const savePolicyMut = useMutation({
    mutationFn: () => {
      if (!dlpConfigQ.data) {
        return Promise.reject(new Error(t('common.loadError')))
      }
      const schema = dlpConfigQ.data.schema
      const values: Record<string, unknown> = {
        ...(dlpConfigQ.data.values ?? {}),
        downloadAllowedCidrs: serializeCidrField(
          'downloadAllowedCidrs',
          effectivePolicy.downloadAllowedCidrs,
          schema,
        ),
        downloadDeniedCidrs: serializeCidrField(
          'downloadDeniedCidrs',
          effectivePolicy.downloadDeniedCidrs,
          schema,
        ),
        syncAllowedCidrs: serializeCidrField(
          'syncAllowedCidrs',
          effectivePolicy.syncAllowedCidrs,
          schema,
        ),
        syncDeniedCidrs: serializeCidrField(
          'syncDeniedCidrs',
          effectivePolicy.syncDeniedCidrs,
          schema,
        ),
        trustedInternalCidrs: serializeCidrField(
          'trustedInternalCidrs',
          effectivePolicy.trustedInternalCidrs,
          schema,
        ),
        stepUpTtlMinutes: Math.min(
          120,
          Math.max(
            1,
            stepUpTtlDraft !== null && Number.isFinite(Number(stepUpTtlDraft))
              ? Math.trunc(Number(stepUpTtlDraft))
              : effectivePolicy.stepUpTtlMinutes,
          ),
        ),
        requireStepUpOnAclChange: effectivePolicy.requireStepUpOnAclChange,
        requireStepUpOnSensitiveDownload: effectivePolicy.requireStepUpOnSensitiveDownload,
        sensitivityLabelsEnabled: effectivePolicy.sensitivityLabelsEnabled,
      }
      return adminAPI.putRuntimeConfigNamespace(
        'security.dlp',
        values,
        changeNote.trim() || t('dlp.defaultChangeNote'),
      )
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'security.dlp'], saved)
      setPolicyDraft(null)
      setStepUpTtlDraft(null)
      setChangeNote('')
      toast.success(t('dlp.policySavedToast'))
      void qc.invalidateQueries({ queryKey: ['rc-namespace', 'security.dlp'] })
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'security.dlp'] })
      void qc.invalidateQueries({ queryKey: ['admin-dlp-status'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const testIpMut = useMutation({
    mutationFn: () => {
      const payload: Parameters<typeof adminAPI.testDlpIp>[0] = {
        clientIp: testIp.trim(),
        scope: testScope,
        nodeAllowedCidrs: testNodeCidrs.length > 0 ? testNodeCidrs : undefined,
      }
      if (testWithDraft) {
        payload.allowedCidrs =
          testScope === 'sync'
            ? effectivePolicy.syncAllowedCidrs
            : effectivePolicy.downloadAllowedCidrs
        payload.deniedCidrs =
          testScope === 'sync'
            ? effectivePolicy.syncDeniedCidrs
            : effectivePolicy.downloadDeniedCidrs
        payload.trustedInternalCidrs = effectivePolicy.trustedInternalCidrs
      }
      return adminAPI.testDlpIp(payload)
    },
    onSuccess: (res) => {
      setTestResult(res)
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const testIpTrimmed = testIp.trim()
  const testIpInvalid = testIpTrimmed.length > 0 && !isValidIpAddress(testIpTrimmed)

  const protectedNodes = protectedNodesQ.data?.items ?? []
  const protectedTotal = protectedNodesQ.data?.total ?? 0
  const hasMoreNodes = nodesPage * 25 < protectedTotal

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6' data-testid='dlp-page'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='flex items-center gap-2 text-2xl font-bold tracking-tight'>
              <ShieldAlert className='size-6 text-primary' />
              <span>{t('dlp.title')}</span>
            </h1>
            <p className='text-sm text-muted-foreground'>{t('dlp.subtitle')}</p>
          </div>
          {dlpConfigQ.data && (
            <Badge variant='outline' className='font-mono text-xs'>
              security.dlp · v{dlpConfigQ.data.version}
            </Badge>
          )}
        </div>

        {dlpStatusQ.data && (
          <div
            className='flex flex-wrap items-center gap-2 rounded-lg border bg-muted/30 px-3.5 py-2 text-xs'
            data-testid='dlp-live-status-strip'
          >
            <span className='font-mono text-muted-foreground'>
              {dlpStatusQ.data.clientIp || '-'}
            </span>
            <Badge
              variant={dlpStatusQ.data.downloadIpAllowed ? 'secondary' : 'destructive'}
              className='gap-1 text-[11px]'
            >
              {dlpStatusQ.data.downloadIpAllowed ? (
                <CheckCircle2 className='size-3' />
              ) : (
                <XCircle className='size-3' />
              )}
              <span>
                {t('dlp.scopeDownload')}:{' '}
                {dlpStatusQ.data.downloadIpAllowed
                  ? t('dlp.verdictAllowed')
                  : t('dlp.verdictDenied')}
              </span>
            </Badge>
            <Badge
              variant={dlpStatusQ.data.syncIpAllowed ? 'secondary' : 'destructive'}
              className='gap-1 text-[11px]'
            >
              {dlpStatusQ.data.syncIpAllowed ? (
                <CheckCircle2 className='size-3' />
              ) : (
                <XCircle className='size-3' />
              )}
              <span>
                {t('dlp.scopeSync')}:{' '}
                {dlpStatusQ.data.syncIpAllowed
                  ? t('dlp.verdictAllowed')
                  : t('dlp.verdictDenied')}
              </span>
            </Badge>
            {(dlpStatusQ.data.activeGrants?.length ?? 0) > 0 && (
              <Badge variant='outline' className='gap-1 text-[11px]'>
                <ShieldCheck className='size-3 text-primary' />
                <span>
                  {t('dlp.badgeStepUp')} ({dlpStatusQ.data.activeGrants.length})
                </span>
              </Badge>
            )}
          </div>
        )}

        <Tabs
          value={activeTab}
          onValueChange={(v) => {
            const next = v as DlpTabId
            setActiveTab(next)
            onTabChange?.(next)
          }}
          className='space-y-4'
        >
          <TabsList className='flex-wrap'>
            <TabsTrigger value='policy' data-testid='dlp-tab-policy'>
              {t('dlp.tabs.policy')}
            </TabsTrigger>
            <TabsTrigger value='protected-nodes' data-testid='dlp-tab-protected-nodes'>
              {t('dlp.tabs.protectedNodes')}
            </TabsTrigger>
            <TabsTrigger value='ip-tester' data-testid='dlp-tab-ip-tester'>
              {t('dlp.tabs.ipTester')}
            </TabsTrigger>
            <TabsTrigger value='content-scan' data-testid='dlp-tab-content-scan'>
              {t('dlp.tabs.contentScan')}
            </TabsTrigger>
            <TabsTrigger value='antivirus' data-testid='dlp-tab-antivirus'>
              {t('dlp.tabs.antivirus')}
            </TabsTrigger>
          </TabsList>

          {/* Tab 1: IP & Step-Up Policy */}
          <TabsContent value='policy' className='space-y-4'>
            {dlpConfigQ.isLoading ? (
              <div className='flex justify-center py-12'>
                <Loader2 className='size-6 animate-spin text-muted-foreground' />
              </div>
            ) : dlpConfigQ.isError ? (
              <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive'>
                <div className='flex items-center gap-2'>
                  <AlertCircle className='size-4 shrink-0' />
                  <span>{parseAdminError(dlpConfigQ.error).message}</span>
                </div>
                <Button type='button' size='sm' variant='outline' onClick={() => void dlpConfigQ.refetch()}>
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('common.retry')}
                </Button>
              </div>
            ) : (
              <>
                <Card>
                  <CardHeader className='pb-3'>
                    <CardTitle className='flex items-center gap-2 text-base'>
                      <Network className='size-4 text-primary' />
                      <span>{t('dlp.cidrSectionTitle')}</span>
                    </CardTitle>
                    <CardDescription className='text-xs'>{t('dlp.cidrSectionDesc')}</CardDescription>
                  </CardHeader>
                  <CardContent className='grid gap-4 md:grid-cols-2'>
                    <CidrChipEditor
                      label={t('dlp.downloadAllowlist')}
                      hint={t('dlp.downloadAllowlistHint')}
                      items={effectivePolicy.downloadAllowedCidrs}
                      onChange={(next) => updateDraft('downloadAllowedCidrs', next)}
                      disabled={!canWrite}
                      testId='dlp-cidr-download-allow'
                    />
                    <CidrChipEditor
                      label={t('dlp.downloadDenylist')}
                      hint={t('dlp.downloadDenylistHint')}
                      items={effectivePolicy.downloadDeniedCidrs}
                      onChange={(next) => updateDraft('downloadDeniedCidrs', next)}
                      disabled={!canWrite}
                      testId='dlp-cidr-download-deny'
                    />
                    <CidrChipEditor
                      label={t('dlp.syncAllowlist')}
                      hint={t('dlp.syncAllowlistHint')}
                      items={effectivePolicy.syncAllowedCidrs}
                      onChange={(next) => updateDraft('syncAllowedCidrs', next)}
                      disabled={!canWrite}
                      testId='dlp-cidr-sync-allow'
                    />
                    <CidrChipEditor
                      label={t('dlp.syncDenylist')}
                      hint={t('dlp.syncDenylistHint')}
                      items={effectivePolicy.syncDeniedCidrs}
                      onChange={(next) => updateDraft('syncDeniedCidrs', next)}
                      disabled={!canWrite}
                      testId='dlp-cidr-sync-deny'
                    />
                    <div className='md:col-span-2'>
                      <CidrChipEditor
                        label={t('dlp.trustedInternalCidrs')}
                        hint={t('dlp.trustedInternalCidrsHint')}
                        items={effectivePolicy.trustedInternalCidrs}
                        onChange={(next) => updateDraft('trustedInternalCidrs', next)}
                        disabled={!canWrite}
                        testId='dlp-cidr-trusted'
                      />
                    </div>
                  </CardContent>
                </Card>

                <Card>
                  <CardHeader className='pb-3'>
                    <CardTitle className='flex items-center gap-2 text-base'>
                      <ShieldCheck className='size-4 text-primary' />
                      <span>{t('dlp.stepUpSectionTitle')}</span>
                    </CardTitle>
                    <CardDescription className='text-xs'>
                      {t('dlp.stepUpSectionDesc')}
                    </CardDescription>
                  </CardHeader>
                  <CardContent className='space-y-4'>
                    <div className='max-w-xs space-y-1.5'>
                      <Label htmlFor='dlp-stepup-ttl'>{t('dlp.stepUpTtlLabel')}</Label>
                      <Input
                        id='dlp-stepup-ttl'
                        type='number'
                        min={1}
                        max={120}
                        disabled={!canWrite}
                        value={stepUpTtlDraft ?? String(effectivePolicy.stepUpTtlMinutes)}
                        onChange={(e) => setStepUpTtlDraft(e.target.value)}
                        onBlur={() => {
                          if (stepUpTtlDraft === null) return
                          const n = Number(stepUpTtlDraft)
                          const clamped = Number.isFinite(n)
                            ? Math.min(120, Math.max(1, Math.trunc(n)))
                            : 15
                          updateDraft('stepUpTtlMinutes', clamped)
                          setStepUpTtlDraft(null)
                        }}
                        className='font-mono text-sm'
                        data-testid='dlp-stepup-ttl-input'
                      />
                    </div>

                    <div className='grid gap-3 md:grid-cols-3'>
                      <div className='flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5'>
                        <div className='space-y-0.5'>
                          <Label className='text-xs font-medium'>
                            {t('dlp.requireStepUpOnAclChange')}
                          </Label>
                          <p className='text-[11px] text-muted-foreground'>
                            {t('dlp.requireStepUpOnAclChangeHint')}
                          </p>
                        </div>
                        <Switch
                          disabled={!canWrite}
                          checked={effectivePolicy.requireStepUpOnAclChange}
                          onCheckedChange={(v) => updateDraft('requireStepUpOnAclChange', v)}
                          data-testid='dlp-switch-acl-stepup'
                        />
                      </div>

                      <div className='flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5'>
                        <div className='space-y-0.5'>
                          <Label className='text-xs font-medium'>
                            {t('dlp.requireStepUpOnSensitiveDownload')}
                          </Label>
                          <p className='text-[11px] text-muted-foreground'>
                            {t('dlp.requireStepUpOnSensitiveDownloadHint')}
                          </p>
                        </div>
                        <Switch
                          disabled={!canWrite}
                          checked={effectivePolicy.requireStepUpOnSensitiveDownload}
                          onCheckedChange={(v) =>
                            updateDraft('requireStepUpOnSensitiveDownload', v)
                          }
                          data-testid='dlp-switch-download-stepup'
                        />
                      </div>

                      <div className='flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5'>
                        <div className='space-y-0.5'>
                          <Label className='text-xs font-medium'>
                            {t('dlp.sensitivityLabelsEnabled')}
                          </Label>
                          <p className='text-[11px] text-muted-foreground'>
                            {t('dlp.sensitivityLabelsEnabledHint')}
                          </p>
                        </div>
                        <Switch
                          disabled={!canWrite}
                          checked={effectivePolicy.sensitivityLabelsEnabled}
                          onCheckedChange={(v) => updateDraft('sensitivityLabelsEnabled', v)}
                          data-testid='dlp-switch-labels-enabled'
                        />
                      </div>
                    </div>

                    {canWrite && (
                      <div className='flex flex-wrap items-center gap-2 border-t pt-4'>
                        <Input
                          value={changeNote}
                          onChange={(e) => setChangeNote(e.target.value)}
                          placeholder={t('system.changeNote')}
                          className='flex-1'
                          data-testid='dlp-change-note-input'
                        />
                        {policyDraft && (
                          <Button
                            type='button'
                            variant='outline'
                            onClick={() => setPolicyDraft(null)}
                          >
                            {t('dlp.discardDraft')}
                          </Button>
                        )}
                        <Button
                          type='button'
                          disabled={savePolicyMut.isPending || !dlpConfigReady}
                          onClick={() => savePolicyMut.mutate()}
                          data-testid='dlp-save-policy-btn'
                        >
                          {savePolicyMut.isPending ? (
                            <Loader2 className='mr-1.5 size-4 animate-spin' />
                          ) : (
                            <Save className='mr-1.5 size-4' />
                          )}
                          {t('dlp.savePolicyBtn')}
                        </Button>
                      </div>
                    )}
                  </CardContent>
                </Card>
              </>
            )}
          </TabsContent>

          {/* Tab 2: Protected Directories Inventory */}
          <TabsContent value='protected-nodes' className='space-y-4'>
            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
                <div>
                  <CardTitle className='text-base'>{t('dlp.protectedNodesTitle')}</CardTitle>
                  <CardDescription className='text-xs'>
                    {t('dlp.protectedNodesDesc')}
                  </CardDescription>
                </div>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  onClick={() => void protectedNodesQ.refetch()}
                >
                  <RefreshCw className='mr-1.5 size-3.5' />
                  {t('common.refresh')}
                </Button>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='flex flex-wrap items-end gap-3'>
                  <div className='w-64 space-y-1'>
                    <Label className='text-xs'>{t('dlp.filterSpace')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='dlp-nodes-space'
                      fetchPage={fetchAdminSpaceOptions}
                      value={nodesSpaceId}
                      selectedLabel={nodesSpaceLabel}
                      onChange={(val, opt) => {
                        setNodesSpaceId(val)
                        setNodesSpaceLabel(opt?.label ?? '')
                        setNodesPage(1)
                      }}
                      placeholder={t('shares.allSpaces')}
                      searchPlaceholder={t('combobox.searchSpaces')}
                      testId='dlp-nodes-space-filter'
                    />
                  </div>
                  <div className='w-56 space-y-1'>
                    <Label className='text-xs'>{t('dlp.filterProtectionType')}</Label>
                    <select
                      value={nodesFilter}
                      onChange={(e) => {
                        setNodesFilter(
                          e.target.value as
                            | 'all'
                            | 'step_up'
                            | 'approval'
                            | 'ip_restricted'
                            | 'broken_inheritance',
                        )
                        setNodesPage(1)
                      }}
                      className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='dlp-nodes-type-filter'
                    >
                      <option value='all'>{t('dlp.protectionFilterAll')}</option>
                      <option value='step_up'>{t('dlp.protectionFilterStepUp')}</option>
                      <option value='approval'>{t('dlp.protectionFilterApproval')}</option>
                      <option value='ip_restricted'>{t('dlp.protectionFilterIp')}</option>
                      <option value='broken_inheritance'>
                        {t('dlp.protectionFilterInheritance')}
                      </option>
                    </select>
                  </div>
                </div>

                <div className='rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('dlp.colResource')}</TableHead>
                        <TableHead>{t('dlp.colProtections')}</TableHead>
                        <TableHead>{t('dlp.colAllowedCidrs')}</TableHead>
                        <TableHead>{t('dlp.colUpdatedAt')}</TableHead>
                        <TableHead className='text-right'>{t('common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody
                      className={cn(
                        'transition-opacity duration-150',
                        protectedNodesQ.isFetching && !protectedNodesQ.isLoading && 'opacity-70',
                      )}
                    >
                      {protectedNodesQ.isLoading ? (
                        <TableRow>
                          <TableCell colSpan={5} className='py-8 text-center'>
                            <Loader2 className='mx-auto size-5 animate-spin text-muted-foreground' />
                          </TableCell>
                        </TableRow>
                      ) : protectedNodesQ.isError ? (
                        <QueryErrorTableRow
                          colSpan={5}
                          error={protectedNodesQ.error}
                          onRetry={() => void protectedNodesQ.refetch()}
                          isRetrying={protectedNodesQ.isFetching}
                          testId='dlp-protected-nodes-error'
                        />
                      ) : protectedNodes.length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={5}
                            className='py-8 text-center text-xs text-muted-foreground'
                          >
                            {t('dlp.protectedNodesEmpty')}
                          </TableCell>
                        </TableRow>
                      ) : (
                        protectedNodes.map((node) => (
                          <TableRow
                            key={`${node.spaceId}-${node.nodeId}`}
                            data-testid={`dlp-protected-node-${node.nodeId}`}
                          >
                            <TableCell>
                              <div className='flex items-center gap-1.5 font-medium'>
                                {node.nodeKind === 'folder' ? (
                                  <Folder className='size-3.5 text-amber-600' />
                                ) : (
                                  <FileText className='size-3.5 text-muted-foreground' />
                                )}
                                <span>{node.nodeName || t('shares.unnamedResource')}</span>
                              </div>
                              <div className='text-xs text-muted-foreground'>
                                {node.spaceName || t('shares.unknownSpace')}
                              </div>
                            </TableCell>
                            <TableCell>
                              <div className='flex flex-wrap gap-1'>
                                {node.requireStepUp2FA && (
                                  <Badge variant='destructive' className='text-[10px]'>
                                    {t('dlp.badgeStepUp')}
                                  </Badge>
                                )}
                                {node.approvalRequired && (
                                  <Badge variant='secondary' className='text-[10px]'>
                                    {t('dlp.badgeApproval')}
                                  </Badge>
                                )}
                                {!node.inheritParent && (
                                  <Badge variant='outline' className='text-[10px] text-amber-600'>
                                    {t('dlp.badgeBrokenInheritance')}
                                  </Badge>
                                )}
                                {node.allowedCidrs.length > 0 && (
                                  <Badge variant='outline' className='text-[10px]'>
                                    {t('dlp.badgeIpRestricted')}
                                  </Badge>
                                )}
                              </div>
                            </TableCell>
                            <TableCell>
                              {node.allowedCidrs.length > 0 ? (
                                <div className='flex max-w-xs flex-wrap gap-1'>
                                  {node.allowedCidrs.map((cidr) => (
                                    <Badge
                                      key={cidr}
                                      variant='outline'
                                      className='font-mono text-[10px]'
                                    >
                                      {cidr}
                                    </Badge>
                                  ))}
                                </div>
                              ) : (
                                <span className='text-xs text-muted-foreground'>—</span>
                              )}
                            </TableCell>
                            <TableCell className='text-xs text-muted-foreground tabular-nums'>
                              {formatTimestamp(node.updatedAt, i18n.language)}
                            </TableCell>
                            <TableCell className='text-right'>
                              <Button size='sm' variant='outline' className='h-7 text-xs' asChild>
                                <Link
                                  to='/acl'
                                  search={{ spaceId: node.spaceId, nodeId: node.nodeId }}
                                >
                                  <span>{t('dlp.openAclBtn')}</span>
                                  <ExternalLink className='ml-1 size-3' />
                                </Link>
                              </Button>
                            </TableCell>
                          </TableRow>
                        ))
                      )}
                    </TableBody>
                  </Table>
                </div>

                <div className='flex items-center justify-between text-xs'>
                  <span className='text-muted-foreground tabular-nums'>
                    {t('common.paginationSummary', { page: nodesPage, total: protectedTotal })}
                  </span>
                  <div className='flex gap-1.5'>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={nodesPage <= 1}
                      onClick={() => setNodesPage((p) => Math.max(1, p - 1))}
                    >
                      {t('common.prevPage')}
                    </Button>
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={!hasMoreNodes}
                      onClick={() => setNodesPage((p) => p + 1)}
                    >
                      {t('common.nextPage')}
                    </Button>
                  </div>
                </div>
              </CardContent>
            </Card>
          </TabsContent>

          {/* Tab 3: Live IP Policy Tester */}
          <TabsContent value='ip-tester' className='space-y-4'>
            <Card>
              <CardHeader className='pb-3'>
                <CardTitle className='text-base'>{t('dlp.testerTitle')}</CardTitle>
                <CardDescription className='text-xs'>{t('dlp.testerDesc')}</CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='grid gap-4 sm:grid-cols-2'>
                  <div className='space-y-1.5'>
                    <Label htmlFor='dlp-test-ip'>{t('dlp.testerIpLabel')}</Label>
                    <Input
                      id='dlp-test-ip'
                      value={testIp}
                      onChange={(e) => setTestIp(e.target.value)}
                      placeholder='203.0.113.42'
                      aria-invalid={testIpInvalid}
                      className={`font-mono text-sm ${testIpInvalid ? 'border-destructive' : ''}`}
                      data-testid='dlp-tester-ip-input'
                    />
                    {testIpInvalid && (
                      <p className='text-[11px] text-destructive' data-testid='dlp-tester-ip-error'>
                        {t('dlp.invalidIpError')}
                      </p>
                    )}
                  </div>

                  <div className='space-y-1.5'>
                    <Label htmlFor='dlp-test-scope'>{t('dlp.testerScopeLabel')}</Label>
                    <select
                      id='dlp-test-scope'
                      value={testScope}
                      onChange={(e) => setTestScope(e.target.value as 'download' | 'sync')}
                      className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='dlp-tester-scope-select'
                    >
                      <option value='download'>{t('dlp.scopeDownload')}</option>
                      <option value='sync'>{t('dlp.scopeSync')}</option>
                    </select>
                  </div>
                </div>

                <CidrChipEditor
                  label={t('dlp.testerNodeCidrsLabel')}
                  hint={t('dlp.testerNodeCidrsHint')}
                  items={testNodeCidrs}
                  onChange={setTestNodeCidrs}
                  testId='dlp-tester-node-cidrs'
                />

                <div className='flex items-center justify-between rounded-lg border px-3 py-2.5'>
                  <div className='space-y-0.5'>
                    <Label className='text-xs font-medium'>{t('dlp.testerUseDraftLabel')}</Label>
                    <p className='text-[11px] text-muted-foreground'>
                      {t('dlp.testerUseDraftHint')}
                    </p>
                  </div>
                  <Switch
                    checked={testWithDraft}
                    onCheckedChange={setTestWithDraft}
                    data-testid='dlp-tester-draft-switch'
                  />
                </div>

                <Button
                  type='button'
                  disabled={testIpMut.isPending || !testIpTrimmed || testIpInvalid}
                  onClick={() => testIpMut.mutate()}
                  data-testid='dlp-tester-run-btn'
                >
                  {testIpMut.isPending ? (
                    <Loader2 className='mr-1.5 size-4 animate-spin' />
                  ) : (
                    <Play className='mr-1.5 size-4' />
                  )}
                  {t('dlp.testerRunBtn')}
                </Button>

                {testResult && (
                  <div
                    className={`rounded-lg border p-4 ${
                      testResult.allowed
                        ? 'border-emerald-500/40 bg-emerald-500/5'
                        : 'border-destructive/40 bg-destructive/5'
                    }`}
                    data-testid='dlp-tester-verdict'
                  >
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <div className='flex items-center gap-2'>
                        {testResult.allowed ? (
                          <CheckCircle2 className='size-5 text-emerald-600' />
                        ) : (
                          <XCircle className='size-5 text-destructive' />
                        )}
                        <span className='text-base font-semibold'>
                          {testResult.allowed ? t('dlp.verdictAllowed') : t('dlp.verdictDenied')}
                        </span>
                      </div>
                      <div className='flex items-center gap-1.5'>
                        <Badge variant='outline' className='font-mono text-xs'>
                          {testResult.clientIp}
                        </Badge>
                        <Badge variant='secondary' className='text-xs'>
                          {testResult.scope}
                        </Badge>
                      </div>
                    </div>
                    <div className='mt-3 grid gap-2 text-xs sm:grid-cols-3'>
                      <div>
                        <span className='text-muted-foreground'>{t('dlp.verdictMatchedRule')}</span>
                        <p className='font-mono font-medium'>{testResult.matchedRule || '—'}</p>
                      </div>
                      <div>
                        <span className='text-muted-foreground'>{t('dlp.verdictMatchKind')}</span>
                        <p className='font-mono font-medium'>{testResult.matchKind || '—'}</p>
                      </div>
                      <div>
                        <span className='text-muted-foreground'>{t('dlp.verdictReason')}</span>
                        <p className='font-medium'>{testResult.reason || '—'}</p>
                      </div>
                    </div>
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>

          {/* Tab 4: Content DLP Scanner & Audit */}
          <TabsContent value='content-scan'>
            <ContentDlpTab
              canWrite={canWrite}
              dlpConfig={dlpConfigQ.data}
              dlpReady={dlpConfigReady}
            />
          </TabsContent>

          {/* Tab 5: Upload Antivirus Gate & Quarantine */}
          <TabsContent value='antivirus'>
            <AntivirusTab
              canWrite={canWrite}
              dlpConfig={dlpConfigQ.data}
              dlpReady={dlpConfigReady}
            />
          </TabsContent>
        </Tabs>
      </Main>
    </>
  )
}
