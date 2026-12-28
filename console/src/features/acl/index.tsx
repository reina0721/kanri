import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  Building2,
  KeyRound,
  Lock,
  Pencil,
  Plus,
  SearchCheck,
  Shield,
  ShieldCheck,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import {
  capabilityLabel,
  describeTeamScopeSummary,
  effectLabel,
  hasBroadExplicitDenyConflict,
  presetDescription,
  presetKeyLabel,
  presetLabel,
  resolvePrincipalDisplay,
  resolveSpaceDisplay,
  teamRoleScopeLabel,
} from '@/lib/acl-i18n'
import { parseAdminError } from '@/lib/api-client'
import {
  fetchAdminSpaceOptions,
  fetchAdminTeamOptions,
  fetchAdminUserOptions,
} from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
import { AccessModelBanner } from '@/components/access-model-banner'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { QueryErrorBanner } from '@/components/query-error-state'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { ExplainGraph } from './explain-graph'
import { SpaceTreeBrowser } from './space-tree-browser'

function toLocalDateTimeInput(iso?: string | null): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

interface AclCenterPageProps {
  initialTab?: 'matrix' | 'presets' | 'audit'
  initialSpaceId?: string
  initialNodeId?: string
  initialAccountId?: string
  onUrlStateChange?: (patch: {
    tab?: 'matrix' | 'presets' | 'audit'
    spaceId?: string
    nodeId?: string
  }) => void
}

export function AclCenterPage({
  initialTab,
  initialSpaceId,
  initialNodeId,
  initialAccountId,
  onUrlStateChange,
}: AclCenterPageProps = {}) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const canWriteAcl = useAuthStore((s) =>
    s.hasPermission('admin.acl.write', 'admin.spaces.write', 'admin.spaces.override-acl'),
  )
  const canWritePresets = useAuthStore((s) =>
    s.hasPermission('admin.acl.write', 'admin.acl.presets.write'),
  )

  const [activeTab, setActiveTabState] = useState<'matrix' | 'presets' | 'audit'>(
    initialTab || 'matrix',
  )
  const setActiveTab = (next: 'matrix' | 'presets' | 'audit') => {
    setActiveTabState(next)
    onUrlStateChange?.({ tab: next })
  }

  // Preset create / edit dialog
  const [presetOpen, setPresetOpen] = useState(false)
  const [editingPreset, setEditingPreset] = useState<adminAPI.ACLPreset | null>(null)
  const [presetKey, setPresetKey] = useState('')
  const [presetName, setPresetName] = useState('')
  const [presetDesc, setPresetDesc] = useState('')
  const [presetAllow, setPresetAllow] = useState<adminAPI.Capability[]>(['browse', 'preview'])
  const [presetDeny, setPresetDeny] = useState<adminAPI.Capability[]>([])
  const [deletePresetTarget, setDeletePresetTarget] = useState<adminAPI.ACLPreset | null>(null)

  // Matrix target
  const [spaceId, setSpaceId] = useState(initialSpaceId || '')
  const [selectedSpaceLabel, setSelectedSpaceLabel] = useState('')
  const [nodeId, setNodeId] = useState(initialNodeId || '')
  const [principalKind, setPrincipalKind] = useState<adminAPI.ACLPrincipalKind>('user')
  const [principalId, setPrincipalId] = useState('')
  const [principalLabel, setPrincipalLabel] = useState('')
  const [teamIncludeSubteams, setTeamIncludeSubteams] = useState(true)
  const [teamRoleScope, setTeamRoleScope] = useState<adminAPI.ACLTeamRoleScope>('any')
  const [ruleMode, setRuleMode] = useState<'preset' | 'custom'>('preset')
  const [rulePresetKey, setRulePresetKey] = useState('viewer')
  const [ruleEffect, setRuleEffect] = useState<'allow' | 'deny'>('allow')
  const [ruleCaps, setRuleCaps] = useState<adminAPI.Capability[]>(['browse', 'preview'])
  const [ruleExpiresAt, setRuleExpiresAt] = useState('')
  const [ruleNote, setRuleNote] = useState('')

  // Known labels captured from RemoteEntityCombobox selections for rich display
  const [knownUsers, setKnownUsers] = useState<Record<string, adminAPI.UserProfile>>({})
  const [knownTeams, setKnownTeams] = useState<Record<string, adminAPI.Team>>({})
  const [deleteRuleTarget, setDeleteRuleTarget] = useState<{
    spaceId: string
    rule: adminAPI.ACLRule
    refreshAudit: boolean
  } | null>(null)
  const [deletingRule, setDeletingRule] = useState(false)

  // Node policy editor draft (keyed by nodeId; falls back to fetched server policy)
  const [policyDraft, setPolicyDraft] = useState<{
    nodeId: string
    approval: boolean
    stepUp2FA: boolean
    cidrsText: string
  } | null>(null)

  // Rule edit dialog
  const [editingRule, setEditingRule] = useState<adminAPI.ACLRule | null>(null)
  const [editRuleEffect, setEditRuleEffect] = useState<'allow' | 'deny'>('allow')
  const [editRuleCaps, setEditRuleCaps] = useState<adminAPI.Capability[]>([])
  const [editRuleInherit, setEditRuleInherit] = useState(true)
  const [editRuleIncludeSubteams, setEditRuleIncludeSubteams] = useState(true)
  const [editRuleTeamRoleScope, setEditRuleTeamRoleScope] =
    useState<adminAPI.ACLTeamRoleScope>('any')
  const [editRuleExpiresAt, setEditRuleExpiresAt] = useState('')
  const [editRuleNote, setEditRuleNote] = useState('')

  // Explain
  const [explainUserId, setExplainUserId] = useState(initialAccountId || '')
  const [explainUserLabel, setExplainUserLabel] = useState('')
  const [explainRes, setExplainRes] = useState<adminAPI.ACLExplainResponse | null>(null)

  // Employee Audit
  const [auditAccountId, setAuditAccountId] = useState(initialAccountId || '')
  const [auditAccountLabel, setAuditAccountLabel] = useState('')
  const [auditRes, setAuditRes] = useState<adminAPI.UserACLAudit | null>(null)
  const [confirmRevokeAllAudit, setConfirmRevokeAllAudit] = useState(false)

  // Step-Up 2FA challenge dialog
  const [stepUpOpen, setStepUpOpen] = useState(false)
  const [stepUpMethod, setStepUpMethod] = useState<'totp' | 'email'>('totp')
  const [stepUpCode, setStepUpCode] = useState('')
  const [sendingStepUpEmail, setSendingStepUpEmail] = useState(false)
  const [verifyingStepUp, setVerifyingStepUp] = useState(false)

  const handleAclError = (err: unknown) => {
    const parsed = parseAdminError(err)
    toast.error(parsed.message)
    if (parsed.code.includes('step_up') || parsed.code.includes('stepup')) {
      setStepUpOpen(true)
    }
  }

  const presetsQ = useQuery({
    queryKey: ['acl-presets'],
    queryFn: () => adminAPI.listACLPresets(),
  })
  const rbacRolesQ = useQuery({
    queryKey: ['rbac-roles-for-acl-picker'],
    queryFn: () => adminAPI.listRbacRoles(),
    enabled: principalKind === 'role',
    retry: false,
  })
  const initialSpacesQ = useQuery({
    queryKey: ['admin-spaces-paged', 'acl-initial'],
    queryFn: () => adminAPI.adminListSpacesPaged({ page: 1, pageSize: 20, includeArchived: false }),
  })

  const initialSpaces = useMemo(
    () => initialSpacesQ.data?.items ?? [],
    [initialSpacesQ.data?.items],
  )
  const activeSpaceId = spaceId || initialSpaces[0]?.spaceId || ''
  const spaceInInitial = initialSpaces.find((s) => s.spaceId === activeSpaceId)
  const targetSpaceQ = useQuery({
    queryKey: ['admin-space-by-id', activeSpaceId],
    queryFn: () => adminAPI.getSpaceById(activeSpaceId),
    enabled: Boolean(activeSpaceId) && !spaceInInitial,
    retry: false,
  })
  const activeSpace = spaceInInitial ?? targetSpaceQ.data
  const activeSpaceName =
    selectedSpaceLabel || activeSpace?.name || ''

  const targetAclQ = useQuery<{ rules: adminAPI.ACLRule[]; inheritParent: boolean }>({
    queryKey: ['target-acl', activeSpaceId, nodeId],
    queryFn: async () => {
      if (nodeId) {
        const res = await adminAPI.getNodeACL(activeSpaceId, nodeId)
        return { rules: res.rules ?? [], inheritParent: res.inheritParent }
      }
      const res = await adminAPI.getSpaceACL(activeSpaceId)
      return { rules: res.rules ?? [], inheritParent: true }
    },
    enabled: Boolean(activeSpaceId),
  })

  const nodePolicyQ = useQuery({
    queryKey: ['node-acl-policy', activeSpaceId, nodeId],
    queryFn: () => adminAPI.getNodeACLPolicy(activeSpaceId, nodeId),
    enabled: Boolean(activeSpaceId && nodeId),
  })

  const policyApproval =
    policyDraft && policyDraft.nodeId === nodeId
      ? policyDraft.approval
      : Boolean(nodePolicyQ.data?.approvalRequired)
  const policyStepUp2FA =
    policyDraft && policyDraft.nodeId === nodeId
      ? policyDraft.stepUp2FA
      : Boolean(nodePolicyQ.data?.requireStepUp2FA)
  const policyCidrsText =
    policyDraft && policyDraft.nodeId === nodeId
      ? policyDraft.cidrsText
      : (nodePolicyQ.data?.allowedCidrs ?? []).join(', ')

  const updatePolicyDraft = (patch: {
    approval?: boolean
    stepUp2FA?: boolean
    cidrsText?: string
  }) => {
    setPolicyDraft({
      nodeId,
      approval: patch.approval ?? policyApproval,
      stepUp2FA: patch.stepUp2FA ?? policyStepUp2FA,
      cidrsText: patch.cidrsText ?? policyCidrsText,
    })
  }

  const savePresetMut = useMutation({
    mutationFn: async () => {
      if (editingPreset) {
        return adminAPI.updateACLPreset(editingPreset.presetId, {
          name: presetName.trim(),
          description: presetDesc.trim(),
          allowCapabilities: presetAllow,
          denyCapabilities: presetDeny,
        })
      }
      return adminAPI.createACLPreset({
        key: presetKey.trim().toLowerCase().replace(/[^a-z0-9_]/g, '_'),
        name: presetName.trim(),
        description: presetDesc.trim() || undefined,
        allowCapabilities: presetAllow,
        denyCapabilities: presetDeny,
      })
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setPresetOpen(false)
      setEditingPreset(null)
      void qc.invalidateQueries({ queryKey: ['acl-presets'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deletePresetMut = useMutation({
    mutationFn: (presetId: string) => adminAPI.deleteACLPreset(presetId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeletePresetTarget(null)
      void qc.invalidateQueries({ queryKey: ['acl-presets'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const addRuleMut = useMutation({
    mutationFn: () =>
      adminAPI.createACLRule(activeSpaceId, nodeId || null, {
        principalKind,
        principalId: principalKind === 'all_users' ? undefined : principalId,
        ...(principalKind === 'team'
          ? { includeSubteams: teamIncludeSubteams, teamRoleScope }
          : {}),
        inheritToChildren: true,
        expiresAt: ruleExpiresAt ? new Date(ruleExpiresAt).toISOString() : undefined,
        note: ruleNote.trim() || undefined,
        ...(ruleMode === 'preset'
          ? { presetKey: effectiveRulePresetKey }
          : { effect: ruleEffect, capabilities: ruleCaps }),
      }),
    onSuccess: () => {
      toast.success(t('common.success'))
      setRuleNote('')
      setRuleExpiresAt('')
      void qc.invalidateQueries({ queryKey: ['target-acl', activeSpaceId, nodeId] })
      void qc.invalidateQueries({ queryKey: ['admin-user-acl-audit'] })
    },
    onError: (err) => handleAclError(err),
  })

  const updateRuleMut = useMutation({
    mutationFn: () =>
      adminAPI.updateACLRule(editingRule!.spaceId, editingRule!.ruleId, {
        effect: editRuleEffect,
        capabilities: editRuleCaps,
        inheritToChildren: editRuleInherit,
        ...(editingRule?.principalKind === 'team'
          ? {
              includeSubteams: editRuleIncludeSubteams,
              teamRoleScope: editRuleTeamRoleScope,
            }
          : {}),
        expiresAt: editRuleExpiresAt ? new Date(editRuleExpiresAt).toISOString() : null,
        note: editRuleNote.trim(),
      }),
    onSuccess: () => {
      toast.success(t('common.success'))
      setEditingRule(null)
      void qc.invalidateQueries({ queryKey: ['target-acl', activeSpaceId, nodeId] })
      void qc.invalidateQueries({ queryKey: ['admin-user-acl-audit'] })
    },
    onError: (err) => handleAclError(err),
  })

  const savePolicyMut = useMutation({
    mutationFn: (overrideInherit?: boolean) => {
      const allowedCidrs = policyCidrsText
        .split(/[\n,]+/)
        .map((s) => s.trim())
        .filter(Boolean)
      return adminAPI.updateNodeACLPolicy(activeSpaceId, nodeId, {
        inheritParent: overrideInherit ?? targetAclQ.data?.inheritParent ?? true,
        approvalRequired: policyApproval,
        requireStepUp2FA: policyStepUp2FA,
        allowedCidrs,
      })
    },
    onSuccess: () => {
      toast.success(t('acl.policySaved'))
      setPolicyDraft(null)
      void qc.invalidateQueries({ queryKey: ['target-acl', activeSpaceId, nodeId] })
      void qc.invalidateQueries({ queryKey: ['node-acl-policy', activeSpaceId, nodeId] })
    },
    onError: (err) => handleAclError(err),
  })

  const handleToggleInheritance = async (inheritParentVal: boolean) => {
    if (!activeSpaceId || !nodeId) return
    try {
      await adminAPI.setNodeACLInheritance(activeSpaceId, nodeId, inheritParentVal)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['target-acl', activeSpaceId, nodeId] })
      void qc.invalidateQueries({ queryKey: ['node-acl-policy', activeSpaceId, nodeId] })
    } catch (err) {
      handleAclError(err)
    }
  }

  const handleConfirmDeleteRule = async () => {
    if (!deleteRuleTarget) return
    setDeletingRule(true)
    try {
      await adminAPI.deleteACLRule(deleteRuleTarget.spaceId, deleteRuleTarget.rule.ruleId)
      toast.success(t('common.success'))
      const targetSp = deleteRuleTarget.spaceId
      const shouldRefreshAudit = deleteRuleTarget.refreshAudit
      setDeleteRuleTarget(null)
      void qc.invalidateQueries({ queryKey: ['target-acl', targetSp] })
      void qc.invalidateQueries({ queryKey: ['admin-user-acl-audit'] })
      if (shouldRefreshAudit && auditAccountId) {
        const next = await adminAPI.auditUserACL(auditAccountId)
        setAuditRes(next)
      }
    } catch (err) {
      handleAclError(err)
    } finally {
      setDeletingRule(false)
    }
  }

  const handleSendStepUpEmail = async () => {
    setSendingStepUpEmail(true)
    try {
      await adminAPI.sendStepUpEmailCode()
      toast.success(t('acl.stepUp.emailSent'))
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSendingStepUpEmail(false)
    }
  }

  const handleVerifyStepUp = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!stepUpCode.trim()) return
    setVerifyingStepUp(true)
    try {
      await adminAPI.verifyStepUpChallenge({
        method: stepUpMethod,
        code: stepUpCode.trim(),
        scope: 'acl_change',
        targetId: nodeId || activeSpaceId || undefined,
      })
      toast.success(t('acl.stepUp.verified'))
      setStepUpCode('')
      setStepUpOpen(false)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setVerifyingStepUp(false)
    }
  }

  const handleRunExplain = async () => {
    if (!activeSpaceId) return
    try {
      const res = await adminAPI.explainACL(activeSpaceId, nodeId || null, explainUserId || undefined)
      setExplainRes(res)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleLoadAudit = async () => {
    if (!auditAccountId) return
    try {
      const res = await adminAPI.auditUserACL(auditAccountId)
      setAuditRes(res)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleRevokeAllDirect = async () => {
    if (!auditAccountId) return
    try {
      const res = await adminAPI.revokeAllUserDirectACL(auditAccountId)
      toast.success(t('acl.revokedDirectToast', { count: res.revokedCount }))
      setConfirmRevokeAllAudit(false)
      void qc.invalidateQueries({ queryKey: ['target-acl'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-acl-audit'] })
      await handleLoadAudit()
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const openCreatePreset = () => {
    setEditingPreset(null)
    setPresetKey('')
    setPresetName('')
    setPresetDesc('')
    setPresetAllow(['browse', 'preview'])
    setPresetDeny([])
    setPresetOpen(true)
  }

  const openEditPreset = (p: adminAPI.ACLPreset) => {
    setEditingPreset(p)
    setPresetKey(p.key)
    setPresetName(p.name)
    setPresetDesc(p.description || '')
    setPresetAllow([...p.allowCapabilities])
    setPresetDeny([...p.denyCapabilities])
    setPresetOpen(true)
  }

  const openEditRule = (r: adminAPI.ACLRule) => {
    setEditingRule(r)
    setEditRuleEffect(r.effect)
    setEditRuleCaps([...r.capabilities])
    setEditRuleInherit(r.inheritToChildren)
    setEditRuleIncludeSubteams(r.includeSubteams ?? true)
    setEditRuleTeamRoleScope((r.teamRoleScope as adminAPI.ACLTeamRoleScope) || 'any')
    setEditRuleExpiresAt(toLocalDateTimeInput(r.expiresAt))
    setEditRuleNote(r.note || '')
  }

  const presets = useMemo(() => presetsQ.data ?? [], [presetsQ.data])
  const spaces = initialSpaces
  const users = useMemo(() => Object.values(knownUsers), [knownUsers])
  const teams = useMemo(() => Object.values(knownTeams), [knownTeams])
  const rules = useMemo(() => targetAclQ.data?.rules ?? [], [targetAclQ.data?.rules])
  const inheritParent = targetAclQ.data?.inheritParent ?? true

  const [prevNavTarget, setPrevNavTarget] = useState(
    `${initialTab ?? ''}:${initialSpaceId ?? ''}:${initialNodeId ?? ''}:${initialAccountId ?? ''}`,
  )
  const navTarget = `${initialTab ?? ''}:${initialSpaceId ?? ''}:${initialNodeId ?? ''}:${initialAccountId ?? ''}`
  if (navTarget !== prevNavTarget) {
    setPrevNavTarget(navTarget)
    if (initialTab && initialTab !== activeTab) {
      setActiveTabState(initialTab)
    }
    if (initialSpaceId !== undefined && initialSpaceId !== spaceId) {
      setSpaceId(initialSpaceId)
      setSelectedSpaceLabel('')
      setExplainRes(null)
    }
    if (initialNodeId !== undefined && initialNodeId !== nodeId) {
      setNodeId(initialNodeId)
      setExplainRes(null)
    }
    if (initialAccountId !== undefined) {
      setExplainUserId(initialAccountId)
      setAuditAccountId(initialAccountId)
    }
  }

  const autoRunKeyRef = useRef('')
  useEffect(() => {
    if (!initialAccountId) return
    const key = `${activeTab}:${activeSpaceId}:${nodeId}:${initialAccountId}`
    if (autoRunKeyRef.current === key) return
    if (activeTab === 'audit') {
      autoRunKeyRef.current = key
      void adminAPI
        .auditUserACL(initialAccountId)
        .then(setAuditRes)
        .catch(() => {})
    } else if (activeTab === 'matrix' && activeSpaceId) {
      autoRunKeyRef.current = key
      void adminAPI
        .explainACL(activeSpaceId, nodeId || null, initialAccountId)
        .then(setExplainRes)
        .catch(() => {})
    }
  }, [activeTab, activeSpaceId, nodeId, initialAccountId])

  const effectiveRulePresetKey =
    presets.length === 0 || presets.some((p) => p.key === rulePresetKey)
      ? rulePresetKey
      : (presets.find((p) => p.key === 'viewer')?.key ??
        presets.find((p) => p.key === 'reader')?.key ??
        presets[0].key)

  const broadDenyConflict = useMemo(
    () =>
      hasBroadExplicitDenyConflict({
        principalKind,
        ruleMode,
        presetKey: effectiveRulePresetKey,
        effect: ruleEffect,
        presets,
        existingRules: rules,
      }),
    [principalKind, ruleMode, effectiveRulePresetKey, ruleEffect, presets, rules],
  )

  const rememberUserOption = (accountId: string, label?: string, email?: string) => {
    if (!accountId || !label) return
    setKnownUsers((prev) => ({
      ...prev,
      [accountId]: {
        accountId,
        uid: 0,
        username: label,
        nickname: label,
        email,
      },
    }))
  }

  const rememberTeamOption = (teamId: string, label?: string, kind?: string) => {
    if (!teamId || !label) return
    setKnownTeams((prev) => ({
      ...prev,
      [teamId]: {
        teamId,
        slug: '',
        name: label,
        kind: kind === 'group' ? 'group' : 'department',
        ancestorTeamIds: [],
        memberCount: 0,
        createdAt: '',
        updatedAt: '',
      },
    }))
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-start justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('acl.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('acl.subtitle')}</p>
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => setStepUpOpen(true)}
            data-testid='acl-step-up-btn'
          >
            <KeyRound className='mr-1.5 size-3.5' />
            {t('acl.stepUp.openBtn')}
          </Button>
        </div>

        <AccessModelBanner active='acl' />

        <Tabs
          value={activeTab}
          onValueChange={(v) => setActiveTab(v as 'matrix' | 'presets' | 'audit')}
          className='space-y-4'
        >
          <TabsList>
            <TabsTrigger value='matrix' data-testid='acl-tab-matrix'>
              {t('acl.matrixTab')}
            </TabsTrigger>
            <TabsTrigger value='presets' data-testid='acl-tab-presets'>
              {t('acl.presetsTab')} ({presets.length})
            </TabsTrigger>
            <TabsTrigger value='audit' data-testid='acl-tab-audit'>
              {t('acl.auditTab')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value='matrix' className='space-y-4'>
            <Card>
              <CardContent className='grid gap-4 pt-6 lg:grid-cols-12'>
                <div className='space-y-3 lg:col-span-5'>
                  <div className='space-y-1.5'>
                    <Label>{t('acl.selectSpace')}</Label>
                    <RemoteEntityCombobox
                      queryKeyPrefix='acl-spaces'
                      fetchPage={fetchAdminSpaceOptions}
                      value={activeSpaceId}
                      selectedLabel={activeSpaceName}
                      clearable={false}
                      placeholder={t('acl.selectSpace')}
                      searchPlaceholder={t('combobox.searchSpaces')}
                      testId='acl-space-select'
                      onChange={(nextId, opt) => {
                        setSpaceId(nextId)
                        setSelectedSpaceLabel(opt?.label ?? '')
                        setNodeId('')
                        setExplainRes(null)
                        onUrlStateChange?.({ spaceId: nextId || undefined, nodeId: undefined })
                      }}
                    />
                  </div>

                  <div className='space-y-1.5'>
                    <Label>{t('acl.treeNavigator')}</Label>
                    <SpaceTreeBrowser
                      key={activeSpaceId}
                      spaceId={activeSpaceId}
                      spaceName={activeSpaceName || undefined}
                      selectedNodeId={nodeId}
                      onSelectNode={(nextId) => {
                        setNodeId(nextId)
                        setExplainRes(null)
                        onUrlStateChange?.({ nodeId: nextId || undefined })
                      }}
                    />
                  </div>
                </div>

                <div className='space-y-3 lg:col-span-7'>
                  {nodeId ? (
                    <div
                      className='space-y-3 rounded-lg border bg-muted/15 p-4'
                      data-testid='acl-node-policy-card'
                    >
                      <div className='flex items-center justify-between gap-2'>
                        <div className='flex items-center gap-2 text-sm font-semibold'>
                          <ShieldCheck className='size-4 text-primary' />
                          <span>{t('acl.nodePolicyTitle')}</span>
                        </div>
                        <Badge variant='outline' className='font-mono text-[10px]'>
                          {nodeId}
                        </Badge>
                      </div>

                      <div className='grid gap-2.5 sm:grid-cols-3'>
                        <div className='flex items-center justify-between rounded-md border bg-background px-3 py-2 text-xs'>
                          <span>{t('acl.inheritParent')}</span>
                          <Switch
                            checked={inheritParent}
                            disabled={!canWriteAcl}
                            onCheckedChange={(v) => void handleToggleInheritance(v)}
                            data-testid='console-acl-inherit-switch'
                          />
                        </div>
                        <div className='flex items-center justify-between rounded-md border bg-background px-3 py-2 text-xs'>
                          <span>{t('acl.policyApprovalRequired')}</span>
                          <Switch
                            checked={policyApproval}
                            disabled={!canWriteAcl}
                            onCheckedChange={(v) => updatePolicyDraft({ approval: v })}
                            data-testid='acl-policy-approval-switch'
                          />
                        </div>
                        <div className='flex items-center justify-between rounded-md border bg-background px-3 py-2 text-xs'>
                          <span>{t('acl.policyStepUp2FA')}</span>
                          <Switch
                            checked={policyStepUp2FA}
                            disabled={!canWriteAcl}
                            onCheckedChange={(v) => updatePolicyDraft({ stepUp2FA: v })}
                            data-testid='acl-policy-2fa-switch'
                          />
                        </div>
                      </div>

                      <div className='flex flex-wrap items-end gap-2'>
                        <div className='min-w-[220px] flex-1 space-y-1'>
                          <Label className='text-xs'>{t('acl.policyAllowedCidrs')}</Label>
                          <Input
                            value={policyCidrsText}
                            disabled={!canWriteAcl}
                            onChange={(e) => updatePolicyDraft({ cidrsText: e.target.value })}
                            placeholder='10.0.0.0/8, 192.168.1.0/24'
                            className='h-8 font-mono text-xs'
                            data-testid='acl-policy-cidrs-input'
                          />
                        </div>
                        {canWriteAcl && (
                          <Button
                            type='button'
                            size='sm'
                            disabled={savePolicyMut.isPending}
                            onClick={() => savePolicyMut.mutate(undefined)}
                            data-testid='acl-policy-save-btn'
                          >
                            {savePolicyMut.isPending ? t('common.saving') : t('acl.savePolicyBtn')}
                          </Button>
                        )}
                      </div>

                      {nodePolicyQ.data?.effective && (
                        <div
                          className='flex flex-wrap items-center gap-1.5 border-t pt-2.5 text-[11px] text-muted-foreground'
                          data-testid='acl-node-effective-policy'
                        >
                          <span className='font-medium'>{t('acl.effectivePolicyLabel')}:</span>
                          {nodePolicyQ.data.effective.approvalRequired && (
                            <Badge variant='secondary' className='text-[10px]'>
                              {t('acl.policyApprovalRequired')}
                            </Badge>
                          )}
                          {nodePolicyQ.data.effective.requireStepUp2FA && (
                            <Badge variant='secondary' className='text-[10px]'>
                              {t('acl.policyStepUp2FA')}
                            </Badge>
                          )}
                          {(nodePolicyQ.data.effective.allowedCidrs?.length ?? 0) > 0 && (
                            <Badge variant='outline' className='font-mono text-[10px]'>
                              CIDR: {nodePolicyQ.data.effective.allowedCidrs.join(', ')}
                            </Badge>
                          )}
                          {!nodePolicyQ.data.effective.approvalRequired &&
                            !nodePolicyQ.data.effective.requireStepUp2FA &&
                            (nodePolicyQ.data.effective.allowedCidrs?.length ?? 0) === 0 && (
                              <span>{t('acl.effectivePolicyNone')}</span>
                            )}
                        </div>
                      )}
                    </div>
                  ) : (
                    <div
                      className='flex h-full flex-col justify-between gap-3 rounded-lg border bg-muted/15 p-4 text-xs'
                      data-testid='acl-root-summary-card'
                    >
                      <div className='space-y-2'>
                        <div className='flex flex-wrap items-center justify-between gap-2'>
                          <div className='flex items-center gap-2 text-sm font-semibold text-foreground'>
                            <Building2 className='size-4 text-primary' />
                            <span>
                              {activeSpaceName || t('acl.spaceRoot')} · {t('acl.spaceRoot')}
                            </span>
                          </div>
                          <Badge variant='secondary' className='text-[10px]'>
                            {t('acl.rootActiveRulesBadge', { count: rules.length })}
                          </Badge>
                        </div>
                        <p className='leading-relaxed text-muted-foreground'>
                          {activeSpace?.ownerTeamId
                            ? t('spaces.access.deptOwnedHint', {
                                team: activeSpace.ownerTeamName || activeSpace.ownerTeamId,
                              })
                            : t('spaces.access.sharedCoGovernedHint')}
                        </p>
                      </div>
                      <p className='rounded-md border border-dashed bg-background/70 px-3 py-2 text-[11px] leading-relaxed text-muted-foreground'>
                        {t('acl.rootPolicyOverviewHint')}
                      </p>
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>

            <div className='grid gap-4 lg:grid-cols-12'>
              <Card className='lg:col-span-7'>
                <CardHeader>
                  <CardTitle className='text-base'>
                    {t('acl.rulesPanelTitle', { count: rules.length })}
                  </CardTitle>
                </CardHeader>
                <CardContent className='space-y-4'>
                  {canWriteAcl && (
                  <form
                    onSubmit={(e) => {
                      e.preventDefault()
                      if (principalKind !== 'all_users' && !principalId) return
                      addRuleMut.mutate()
                    }}
                    className='space-y-3 rounded-lg border bg-muted/20 p-4'
                  >
                    <div className='grid gap-3 sm:grid-cols-2'>
                      <select
                        value={principalKind}
                        onChange={(e) => {
                          setPrincipalKind(e.target.value as adminAPI.ACLPrincipalKind)
                          setPrincipalId('')
                          setPrincipalLabel('')
                        }}
                        className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                        data-testid='console-acl-principal-kind'
                      >
                        <option value='user'>{t('acl.principalKinds.user')}</option>
                        <option value='team'>{t('acl.principalKinds.team')}</option>
                        <option value='role'>{t('acl.principalKinds.role')}</option>
                        <option value='all_users'>{t('acl.principalKinds.all_users')}</option>
                      </select>

                      {principalKind === 'user' && (
                        <RemoteEntityCombobox
                          queryKeyPrefix='acl-principal-users'
                          fetchPage={fetchAdminUserOptions}
                          value={principalId}
                          selectedLabel={principalLabel}
                          placeholder={t('teams.selectUser')}
                          searchPlaceholder={t('combobox.searchUsers')}
                          testId='console-acl-principal-user'
                          onChange={(val, opt) => {
                            setPrincipalId(val)
                            setPrincipalLabel(opt?.label ?? '')
                            rememberUserOption(val, opt?.label, opt?.description)
                          }}
                        />
                      )}

                      {principalKind === 'team' && (
                        <RemoteEntityCombobox
                          queryKeyPrefix='acl-principal-teams'
                          fetchPage={fetchAdminTeamOptions}
                          value={principalId}
                          selectedLabel={principalLabel}
                          placeholder={t('acl.selectTeam')}
                          searchPlaceholder={t('combobox.searchTeams')}
                          testId='console-acl-principal-team'
                          onChange={(val, opt) => {
                            setPrincipalId(val)
                            setPrincipalLabel(opt?.label ?? '')
                            rememberTeamOption(val, opt?.label, opt?.badge)
                          }}
                        />
                      )}

                      {principalKind === 'role' && (
                        <select
                          value={principalId}
                          onChange={(e) => setPrincipalId(e.target.value)}
                          className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                          data-testid='console-acl-principal-role'
                        >
                          <option value=''>{t('acl.selectRole')}</option>
                          {(rbacRolesQ.data ?? []).map((role) => (
                            <option key={role.roleId} value={role.name}>
                              {role.name}
                              {role.description ? ` — ${role.description}` : ''}
                            </option>
                          ))}
                        </select>
                      )}
                    </div>

                    {principalKind === 'team' && (
                      <div className='space-y-2 rounded-md border bg-background/70 p-2.5 text-xs'>
                        <div className='grid gap-2.5 sm:grid-cols-2'>
                          <div className='space-y-1'>
                            <Label className='text-[11px] text-muted-foreground'>
                              {t('acl.teamRoleScopeLabel')}
                            </Label>
                            <select
                              value={teamRoleScope}
                              onChange={(e) =>
                                setTeamRoleScope(e.target.value as adminAPI.ACLTeamRoleScope)
                              }
                              className='flex h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                              data-testid='console-acl-team-role-scope'
                            >
                              <option value='any'>{t('acl.teamRoleScopes.any')}</option>
                              <option value='manager_and_above'>
                                {t('acl.teamRoleScopes.manager_and_above')}
                              </option>
                              <option value='owner_only'>
                                {t('acl.teamRoleScopes.owner_only')}
                              </option>
                            </select>
                          </div>
                          <div className='flex items-center justify-between gap-2 pt-4 sm:pt-5'>
                            <span className='text-[11px] text-muted-foreground'>
                              {t('acl.includeSubteamsLabel')}
                            </span>
                            <Switch
                              checked={teamIncludeSubteams}
                              onCheckedChange={setTeamIncludeSubteams}
                              data-testid='console-acl-team-include-subteams'
                            />
                          </div>
                        </div>
                        <p
                          className='text-[11px] text-muted-foreground'
                          data-testid='console-acl-team-scope-preview'
                        >
                          {describeTeamScopeSummary(
                            t,
                            principalLabel,
                            teamIncludeSubteams,
                            teamRoleScope,
                          )}
                        </p>
                      </div>
                    )}

                    <div className='flex gap-2 text-xs'>
                      <Button
                        type='button'
                        size='sm'
                        variant={ruleMode === 'preset' ? 'default' : 'outline'}
                        onClick={() => setRuleMode('preset')}
                      >
                        {t('acl.modePreset')}
                      </Button>
                      <Button
                        type='button'
                        size='sm'
                        variant={ruleMode === 'custom' ? 'default' : 'outline'}
                        onClick={() => setRuleMode('custom')}
                      >
                        {t('acl.modeCustom')}
                      </Button>
                    </div>

                    {ruleMode === 'preset' ? (
                      <select
                        value={effectiveRulePresetKey}
                        onChange={(e) => setRulePresetKey(e.target.value)}
                        className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                        data-testid='console-acl-preset-select'
                      >
                        {presets.map((p) => {
                          const label = presetLabel(t, p)
                          const desc = presetDescription(t, p)
                          return (
                            <option key={p.key} value={p.key}>
                              {desc ? `${label} — ${desc}` : label}
                            </option>
                          )
                        })}
                      </select>
                    ) : (
                      <div className='space-y-2'>
                        <div className='flex gap-4 text-xs'>
                          <label className='flex cursor-pointer items-center gap-1'>
                            <input
                              type='radio'
                              checked={ruleEffect === 'allow'}
                              onChange={() => setRuleEffect('allow')}
                            />
                            <span>{t('acl.effects.allowOption')}</span>
                          </label>
                          <label className='flex cursor-pointer items-center gap-1 text-destructive'>
                            <input
                              type='radio'
                              checked={ruleEffect === 'deny'}
                              onChange={() => setRuleEffect('deny')}
                            />
                            <span>{t('acl.effects.denyOption')}</span>
                          </label>
                        </div>
                        <div className='grid grid-cols-2 gap-1.5 sm:grid-cols-3'>
                          {adminAPI.ALL_CAPABILITIES.map((cap) => (
                            <label
                              key={cap}
                              title={cap}
                              className='flex cursor-pointer items-center gap-1.5 rounded border bg-background px-2 py-1 text-xs'
                            >
                              <input
                                type='checkbox'
                                checked={ruleCaps.includes(cap)}
                                onChange={() =>
                                  setRuleCaps((prev) =>
                                    prev.includes(cap)
                                      ? prev.filter((x) => x !== cap)
                                      : [...prev, cap],
                                  )
                                }
                              />
                              <span>{capabilityLabel(t, cap)}</span>
                            </label>
                          ))}
                        </div>
                      </div>
                    )}

                    {broadDenyConflict && (
                      <div
                        className='flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2.5 text-[11px] text-amber-900 dark:text-amber-200'
                        data-testid='console-acl-deny-conflict-warning'
                      >
                        <AlertTriangle className='mt-0.5 size-3.5 shrink-0 text-amber-600 dark:text-amber-400' />
                        <span>{t('acl.broadDenyConflictWarning')}</span>
                      </div>
                    )}

                    <div className='grid gap-2.5 sm:grid-cols-12 sm:items-end'>
                      <div className='space-y-1 sm:col-span-6'>
                        <Label className='text-[11px] text-muted-foreground'>
                          {t('acl.noteLabel')}
                        </Label>
                        <Input
                          value={ruleNote}
                          onChange={(e) => setRuleNote(e.target.value)}
                          placeholder={t('acl.notePlaceholder')}
                          className='h-9 text-xs'
                        />
                      </div>
                      <div className='space-y-1 sm:col-span-4'>
                        <Label
                          htmlFor='console-acl-expires-input'
                          className='text-[11px] text-muted-foreground'
                        >
                          {t('acl.expiresLabel')}
                        </Label>
                        <Input
                          id='console-acl-expires-input'
                          type='datetime-local'
                          value={ruleExpiresAt}
                          onChange={(e) => setRuleExpiresAt(e.target.value)}
                          title={t('acl.expiresLabel')}
                          className='h-9 text-xs'
                          data-testid='console-acl-expires-input'
                        />
                      </div>
                      <div className='sm:col-span-2'>
                        <Button
                          type='submit'
                          size='sm'
                          className='h-9 w-full'
                          disabled={addRuleMut.isPending}
                          data-testid='console-acl-add-submit'
                        >
                          <Plus className='mr-1 size-4' />
                          {t('common.create')}
                        </Button>
                      </div>
                    </div>
                  </form>
                  )}

                  <div className='space-y-2'>
                    {targetAclQ.isError ? (
                      <QueryErrorBanner
                        error={targetAclQ.error}
                        onRetry={() => void targetAclQ.refetch()}
                        isRetrying={targetAclQ.isFetching}
                        testId='acl-rules-error'
                      />
                    ) : rules.length === 0 ? (
                      <p className='py-4 text-center text-xs text-muted-foreground'>
                        {targetAclQ.isLoading ? t('common.loading') : t('common.empty')}
                      </p>
                    ) : (
                      rules.map((r) => (
                        <div
                          key={r.ruleId}
                          className='flex items-start justify-between gap-2 rounded-lg border p-3 text-xs'
                        >
                          <div className='space-y-1.5'>
                            <div className='flex flex-wrap items-center gap-1.5'>
                              <Badge variant={r.effect === 'deny' ? 'destructive' : 'secondary'}>
                                {effectLabel(t, r.effect)}
                              </Badge>
                              <span
                                className='font-medium'
                                title={
                                  r.principalId ? `${r.principalKind}: ${r.principalId}` : undefined
                                }
                              >
                                {resolvePrincipalDisplay(
                                  t,
                                  r.principalKind,
                                  r.principalId,
                                  users,
                                  teams,
                                  {
                                    name: r.principalName,
                                    subtitle: r.principalSubtitle,
                                  },
                                )}
                              </span>
                              {r.principalKind === 'team' &&
                                r.teamRoleScope &&
                                r.teamRoleScope !== 'any' && (
                                  <Badge variant='outline' className='text-[10px]'>
                                    {teamRoleScopeLabel(t, r.teamRoleScope)}
                                  </Badge>
                                )}
                              {r.principalKind === 'team' && r.includeSubteams === false && (
                                <Badge variant='outline' className='text-[10px]'>
                                  {t('acl.directMembersOnlyBadge')}
                                </Badge>
                              )}
                              {r.presetKey && (
                                <Badge variant='outline' title={r.presetKey}>
                                  {presetKeyLabel(t, r.presetKey, presets)}
                                </Badge>
                              )}
                              {r.expiresAt && (
                                <Badge variant='outline' className='text-[10px] tabular-nums'>
                                  {t('acl.expiresLabel')}: {formatTimestamp(r.expiresAt, i18n.language)}
                                </Badge>
                              )}
                            </div>
                            <div className='flex flex-wrap gap-1'>
                              {r.capabilities.map((c) => (
                                <span
                                  key={c}
                                  title={c}
                                  className='rounded bg-muted px-1.5 py-0.5 text-[11px]'
                                >
                                  {capabilityLabel(t, c)}
                                </span>
                              ))}
                            </div>
                            {r.note && <p className='text-muted-foreground'>{r.note}</p>}
                          </div>
                          {canWriteAcl && (
                            <div className='flex shrink-0 items-center gap-0.5'>
                              <Button
                                size='icon'
                                variant='ghost'
                                className='h-7 w-7'
                                onClick={() => openEditRule(r)}
                                aria-label={t('common.edit')}
                                title={t('common.edit')}
                              >
                                <Pencil className='size-3.5' />
                              </Button>
                              <Button
                                size='icon'
                                variant='ghost'
                                className='h-7 w-7 text-destructive'
                                onClick={() =>
                                  setDeleteRuleTarget({
                                    spaceId: activeSpaceId,
                                    rule: r,
                                    refreshAudit: false,
                                  })
                                }
                                aria-label={t('common.delete')}
                                title={t('common.delete')}
                                data-testid={`acl-delete-rule-${r.ruleId}`}
                              >
                                <Trash2 className='size-3.5' />
                              </Button>
                            </div>
                          )}
                        </div>
                      ))
                    )}
                  </div>
                </CardContent>
              </Card>

              <Card className='lg:col-span-5'>
                <CardHeader>
                  <CardTitle className='flex items-center gap-2 text-base'>
                    <SearchCheck className='size-4 text-primary' />
                    <span>{t('acl.explainTitle')}</span>
                  </CardTitle>
                  <CardDescription>{t('acl.explainDesc')}</CardDescription>
                </CardHeader>
                <CardContent className='space-y-4'>
                  <div className='flex gap-2'>
                    <RemoteEntityCombobox
                      queryKeyPrefix='acl-explain-users'
                      fetchPage={fetchAdminUserOptions}
                      value={explainUserId}
                      selectedLabel={explainUserLabel}
                      placeholder={t('acl.explainCurrentAdmin')}
                      searchPlaceholder={t('combobox.searchUsers')}
                      className='flex-1'
                      testId='console-acl-explain-user'
                      onChange={(val, opt) => {
                        setExplainUserId(val)
                        setExplainUserLabel(opt?.label ?? '')
                        rememberUserOption(val, opt?.label, opt?.description)
                      }}
                    />
                    <Button
                      size='sm'
                      onClick={() => void handleRunExplain()}
                      data-testid='console-acl-explain-btn'
                    >
                      {t('acl.explainRun')}
                    </Button>
                  </div>

                  {explainRes && (
                    <ExplainGraph
                      spaceId={activeSpaceId}
                      spaceName={activeSpaceName || undefined}
                      nodeId={nodeId}
                      explain={explainRes}
                      users={users}
                      teams={teams}
                      presets={presets}
                    />
                  )}
                </CardContent>
              </Card>
            </div>
          </TabsContent>

          <TabsContent value='presets' className='space-y-4'>
            {canWritePresets && (
              <div className='flex justify-end'>
                <Button onClick={openCreatePreset} className='gap-1.5' data-testid='acl-create-preset-btn'>
                  <Plus className='size-4' />
                  <span>{t('acl.createPreset')}</span>
                </Button>
              </div>
            )}

            <div className='grid gap-3 md:grid-cols-2'>
              {presets.map((p) => {
                const desc = presetDescription(t, p)
                return (
                  <Card key={p.presetId}>
                    <CardHeader className='flex flex-row items-start justify-between space-y-0 pb-2'>
                      <div>
                        <CardTitle className='flex items-center gap-2 text-base'>
                          <Shield className='size-4 text-primary' />
                          <span>{presetLabel(t, p)}</span>
                        </CardTitle>
                        <p className='font-mono text-xs text-muted-foreground'>{p.key}</p>
                      </div>
                      <div className='flex items-center gap-1'>
                        <Badge variant={p.builtin ? 'secondary' : 'outline'} className='gap-1'>
                          {p.builtin && <Lock className='size-3' />}
                          {p.builtin ? t('acl.builtinBadge') : t('acl.customBadge')}
                        </Badge>
                        {canWritePresets && !p.builtin && (
                          <>
                            <Button
                              size='icon'
                              variant='ghost'
                              className='h-7 w-7'
                              onClick={() => openEditPreset(p)}
                              aria-label={t('common.edit')}
                              title={t('common.edit')}
                              data-testid={`acl-edit-preset-${p.key}`}
                            >
                              <Pencil className='size-3.5' />
                            </Button>
                            <Button
                              size='icon'
                              variant='ghost'
                              className='h-7 w-7 text-destructive'
                              onClick={() => setDeletePresetTarget(p)}
                              aria-label={t('common.delete')}
                              title={t('common.delete')}
                            >
                              <Trash2 className='size-3.5' />
                            </Button>
                          </>
                        )}
                      </div>
                    </CardHeader>
                    <CardContent className='space-y-2 text-xs'>
                      {desc && <p className='text-muted-foreground'>{desc}</p>}
                      <div className='flex flex-wrap gap-1'>
                        {p.allowCapabilities.map((c) => (
                          <Badge key={c} variant='secondary' title={c} className='text-[11px]'>
                            + {capabilityLabel(t, c)}
                          </Badge>
                        ))}
                        {p.denyCapabilities.map((c) => (
                          <Badge key={c} variant='destructive' title={c} className='text-[11px]'>
                            − {capabilityLabel(t, c)}
                          </Badge>
                        ))}
                      </div>
                    </CardContent>
                  </Card>
                )
              })}
            </div>
          </TabsContent>

          <TabsContent value='audit' className='space-y-4'>
            <Card>
              <CardContent className='flex flex-wrap items-end gap-3 pt-6'>
                <div className='min-w-[260px] flex-1 space-y-1.5'>
                  <Label>{t('acl.auditSelectUser')}</Label>
                  <RemoteEntityCombobox
                    queryKeyPrefix='acl-audit-users'
                    fetchPage={fetchAdminUserOptions}
                    value={auditAccountId}
                    selectedLabel={auditAccountLabel}
                    placeholder={t('teams.selectUser')}
                    searchPlaceholder={t('combobox.searchUsers')}
                    testId='acl-audit-user-select'
                    onChange={(val, opt) => {
                      setAuditAccountId(val)
                      setAuditAccountLabel(opt?.label ?? '')
                      rememberUserOption(val, opt?.label, opt?.description)
                    }}
                  />
                </div>
                <Button onClick={() => void handleLoadAudit()}>{t('acl.auditRun')}</Button>
                {canWriteAcl && auditAccountId && (
                  <Button variant='destructive' onClick={() => setConfirmRevokeAllAudit(true)}>
                    {t('acl.revokeAllDirect')}
                  </Button>
                )}
              </CardContent>
            </Card>

            {auditRes && (
              <div className='grid gap-4 md:grid-cols-2'>
                <Card>
                  <CardHeader>
                    <CardTitle className='text-base'>
                      {t('acl.accessibleSpaces')} ({auditRes.accessibleSpaceIds.length})
                    </CardTitle>
                  </CardHeader>
                  <CardContent className='space-y-1 text-xs'>
                    {auditRes.accessibleSpaceIds.length === 0 ? (
                      <p className='text-muted-foreground'>{t('common.empty')}</p>
                    ) : (
                      auditRes.accessibleSpaceIds.map((id) => (
                        <div key={id} title={id} className='rounded border px-2.5 py-1.5'>
                          {resolveSpaceDisplay(id, spaces)}
                        </div>
                      ))
                    )}
                  </CardContent>
                </Card>
                <Card>
                  <CardHeader>
                    <CardTitle className='text-base'>
                      {t('acl.directRules')} ({auditRes.directRules.length})
                    </CardTitle>
                  </CardHeader>
                  <CardContent className='space-y-2 text-xs'>
                    {auditRes.directRules.length === 0 ? (
                      <p className='text-muted-foreground'>{t('common.empty')}</p>
                    ) : (
                      auditRes.directRules.map((r) => (
                        <div
                          key={r.ruleId}
                          className='flex items-start justify-between gap-2 rounded border p-2'
                        >
                          <div className='space-y-1'>
                            <div className='flex flex-wrap items-center gap-1.5'>
                              <Badge variant={r.effect === 'deny' ? 'destructive' : 'secondary'}>
                                {effectLabel(t, r.effect)}
                              </Badge>
                              <span className='font-medium'>
                                {r.targetKind === 'space'
                                  ? resolveSpaceDisplay(r.targetId, spaces)
                                  : `${resolveSpaceDisplay(r.spaceId, spaces)} / ${t('acl.targetNodeLabel')}: ${r.targetId}`}
                              </span>
                            </div>
                            <div className='flex flex-wrap gap-1'>
                              {r.capabilities.map((c) => (
                                <span key={c} title={c} className='rounded bg-muted px-1.5 py-0.5'>
                                  {capabilityLabel(t, c)}
                                </span>
                              ))}
                            </div>
                          </div>
                          {canWriteAcl && (
                            <Button
                              size='icon'
                              variant='ghost'
                              className='h-7 w-7 shrink-0 text-destructive'
                              onClick={() =>
                                setDeleteRuleTarget({
                                  spaceId: r.spaceId,
                                  rule: r,
                                  refreshAudit: true,
                                })
                              }
                              aria-label={t('common.delete')}
                              title={t('common.delete')}
                              data-testid={`acl-audit-delete-rule-${r.ruleId}`}
                            >
                              <Trash2 className='size-3.5' />
                            </Button>
                          )}
                        </div>
                      ))
                    )}
                  </CardContent>
                </Card>
              </div>
            )}
          </TabsContent>
        </Tabs>

        {/* Create / Edit Preset Dialog */}
        <Dialog open={presetOpen} onOpenChange={setPresetOpen}>
          <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-lg'>
            <DialogHeader>
              <DialogTitle>
                {editingPreset
                  ? `${t('common.edit')} · ${editingPreset.name}`
                  : t('acl.createPreset')}
              </DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                savePresetMut.mutate()
              }}
              className='space-y-4'
            >
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label>{t('acl.presetKey')}</Label>
                  <Input
                    value={presetKey}
                    onChange={(e) => setPresetKey(e.target.value)}
                    placeholder='intern_upload'
                    required
                    disabled={Boolean(editingPreset)}
                    data-testid='acl-preset-key-input'
                  />
                </div>
                <div className='space-y-1'>
                  <Label>{t('acl.presetName')}</Label>
                  <Input
                    value={presetName}
                    onChange={(e) => setPresetName(e.target.value)}
                    required
                    data-testid='acl-preset-name-input'
                  />
                </div>
              </div>
              <div className='space-y-1'>
                <Label>{t('spaces.description')}</Label>
                <Input value={presetDesc} onChange={(e) => setPresetDesc(e.target.value)} />
              </div>

              <div className='space-y-2'>
                <Label>{t('acl.allowCaps')}</Label>
                <div className='grid grid-cols-2 gap-1.5 sm:grid-cols-3'>
                  {adminAPI.ALL_CAPABILITIES.map((cap) => (
                    <label
                      key={cap}
                      className='flex cursor-pointer items-center gap-1.5 rounded border px-2 py-1 text-xs'
                    >
                      <input
                        type='checkbox'
                        checked={presetAllow.includes(cap)}
                        onChange={() =>
                          setPresetAllow((prev) =>
                            prev.includes(cap) ? prev.filter((x) => x !== cap) : [...prev, cap],
                          )
                        }
                      />
                      <span>{capabilityLabel(t, cap)}</span>
                    </label>
                  ))}
                </div>
              </div>

              <div className='space-y-2'>
                <Label className='text-destructive'>{t('acl.denyCaps')}</Label>
                <div className='grid grid-cols-2 gap-1.5 sm:grid-cols-3'>
                  {adminAPI.ALL_CAPABILITIES.map((cap) => (
                    <label
                      key={cap}
                      className='flex cursor-pointer items-center gap-1.5 rounded border px-2 py-1 text-xs'
                    >
                      <input
                        type='checkbox'
                        checked={presetDeny.includes(cap)}
                        onChange={() =>
                          setPresetDeny((prev) =>
                            prev.includes(cap) ? prev.filter((x) => x !== cap) : [...prev, cap],
                          )
                        }
                      />
                      <span>{capabilityLabel(t, cap)}</span>
                    </label>
                  ))}
                </div>
              </div>

              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setPresetOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={savePresetMut.isPending} data-testid='acl-preset-save-btn'>
                  {savePresetMut.isPending ? t('common.saving') : t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        {/* Edit ACL Rule Dialog */}
        <Dialog open={editingRule !== null} onOpenChange={(o) => !o && setEditingRule(null)}>
          <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-lg'>
            <DialogHeader>
              <DialogTitle>{t('acl.editRuleTitle')}</DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                updateRuleMut.mutate()
              }}
              className='space-y-4'
            >
              <div className='flex gap-4 text-xs'>
                <label className='flex cursor-pointer items-center gap-1'>
                  <input
                    type='radio'
                    checked={editRuleEffect === 'allow'}
                    onChange={() => setEditRuleEffect('allow')}
                  />
                  <span>{t('acl.effects.allowOption')}</span>
                </label>
                <label className='flex cursor-pointer items-center gap-1 text-destructive'>
                  <input
                    type='radio'
                    checked={editRuleEffect === 'deny'}
                    onChange={() => setEditRuleEffect('deny')}
                  />
                  <span>{t('acl.effects.denyOption')}</span>
                </label>
              </div>
              <div className='grid grid-cols-2 gap-1.5 sm:grid-cols-3'>
                {adminAPI.ALL_CAPABILITIES.map((cap) => (
                  <label
                    key={cap}
                    className='flex cursor-pointer items-center gap-1.5 rounded border px-2 py-1 text-xs'
                  >
                    <input
                      type='checkbox'
                      checked={editRuleCaps.includes(cap)}
                      onChange={() =>
                        setEditRuleCaps((prev) =>
                          prev.includes(cap) ? prev.filter((x) => x !== cap) : [...prev, cap],
                        )
                      }
                    />
                    <span>{capabilityLabel(t, cap)}</span>
                  </label>
                ))}
              </div>
              <div className='flex items-center justify-between rounded border px-3 py-2 text-xs'>
                <span>{t('acl.inheritToChildren')}</span>
                <Switch checked={editRuleInherit} onCheckedChange={setEditRuleInherit} />
              </div>
              {editingRule?.principalKind === 'team' && (
                <div className='grid gap-2.5 rounded border p-3 text-xs sm:grid-cols-2'>
                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('acl.teamRoleScopeLabel')}</Label>
                    <select
                      value={editRuleTeamRoleScope}
                      onChange={(e) =>
                        setEditRuleTeamRoleScope(e.target.value as adminAPI.ACLTeamRoleScope)
                      }
                      className='flex h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                    >
                      <option value='any'>{t('acl.teamRoleScopes.any')}</option>
                      <option value='manager_and_above'>
                        {t('acl.teamRoleScopes.manager_and_above')}
                      </option>
                      <option value='owner_only'>{t('acl.teamRoleScopes.owner_only')}</option>
                    </select>
                  </div>
                  <div className='flex items-center justify-between gap-2 pt-4'>
                    <span>{t('acl.includeSubteamsLabel')}</span>
                    <Switch
                      checked={editRuleIncludeSubteams}
                      onCheckedChange={setEditRuleIncludeSubteams}
                    />
                  </div>
                </div>
              )}
              <div className='space-y-1'>
                <Label>{t('acl.expiresLabel')}</Label>
                <Input
                  type='datetime-local'
                  value={editRuleExpiresAt}
                  onChange={(e) => setEditRuleExpiresAt(e.target.value)}
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('acl.noteLabel')}</Label>
                <Input value={editRuleNote} onChange={(e) => setEditRuleNote(e.target.value)} />
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setEditingRule(null)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={updateRuleMut.isPending}>
                  {updateRuleMut.isPending ? t('common.saving') : t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        <ConfirmDialog
          open={deleteRuleTarget !== null}
          onOpenChange={(o) => !o && setDeleteRuleTarget(null)}
          destructive
          title={t('acl.deleteRuleConfirmTitle')}
          desc={t('acl.deleteRuleConfirmDesc', {
            effect: deleteRuleTarget ? effectLabel(t, deleteRuleTarget.rule.effect) : '',
            principal: deleteRuleTarget
              ? resolvePrincipalDisplay(
                  t,
                  deleteRuleTarget.rule.principalKind,
                  deleteRuleTarget.rule.principalId,
                  users,
                  teams,
                  {
                    name: deleteRuleTarget.rule.principalName,
                    subtitle: deleteRuleTarget.rule.principalSubtitle,
                  },
                )
              : '',
          })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deletingRule}
          handleConfirm={() => void handleConfirmDeleteRule()}
        />

        <ConfirmDialog
          open={deletePresetTarget !== null}
          onOpenChange={(o) => !o && setDeletePresetTarget(null)}
          destructive
          title={t('common.delete')}
          desc={t('acl.deletePresetConfirm', { name: deletePresetTarget?.name || '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deletePresetMut.isPending}
          handleConfirm={() => deletePresetTarget && deletePresetMut.mutate(deletePresetTarget.presetId)}
        />

        <ConfirmDialog
          open={confirmRevokeAllAudit}
          onOpenChange={setConfirmRevokeAllAudit}
          destructive
          title={t('acl.revokeAllDirect')}
          desc={t('acl.revokeAllDirectConfirm')}
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          handleConfirm={() => void handleRevokeAllDirect()}
        />

        <Dialog open={stepUpOpen} onOpenChange={setStepUpOpen}>
          <DialogContent className='sm:max-w-md' data-testid='acl-step-up-dialog'>
            <DialogHeader>
              <DialogTitle className='flex items-center gap-2'>
                <KeyRound className='size-4 text-primary' />
                <span>{t('acl.stepUp.title')}</span>
              </DialogTitle>
            </DialogHeader>
            <form onSubmit={(e) => void handleVerifyStepUp(e)} className='space-y-3'>
              <p className='text-xs text-muted-foreground'>{t('acl.stepUp.desc')}</p>
              <div className='flex gap-2'>
                <Button
                  type='button'
                  size='sm'
                  variant={stepUpMethod === 'totp' ? 'default' : 'outline'}
                  onClick={() => setStepUpMethod('totp')}
                >
                  TOTP
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant={stepUpMethod === 'email' ? 'default' : 'outline'}
                  onClick={() => setStepUpMethod('email')}
                >
                  {t('acl.stepUp.emailMethod')}
                </Button>
                {stepUpMethod === 'email' && (
                  <Button
                    type='button'
                    size='sm'
                    variant='secondary'
                    disabled={sendingStepUpEmail}
                    onClick={() => void handleSendStepUpEmail()}
                  >
                    {t('acl.stepUp.sendCodeBtn')}
                  </Button>
                )}
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('acl.stepUp.codeLabel')}</Label>
                <Input
                  value={stepUpCode}
                  onChange={(e) => setStepUpCode(e.target.value)}
                  placeholder='000000'
                  required
                  className='font-mono'
                  data-testid='acl-step-up-code-input'
                />
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setStepUpOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={verifyingStepUp} data-testid='acl-step-up-submit'>
                  {verifyingStepUp ? t('common.saving') : t('acl.stepUp.verifyBtn')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </Main>
    </>
  )
}
