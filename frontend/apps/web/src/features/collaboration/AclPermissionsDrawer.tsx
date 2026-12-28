'use client'

import './i18n'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Loader2,
  Pencil,
  Plus,
  SearchCheck,
  Shield,
  ShieldAlert,
  ShieldCheck,
  ShieldOff,
  Trash2,
  Users,
} from 'lucide-react'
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
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { cn, formatDateTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import {
  createNodeACLRule,
  createSpaceACLRule,
  deleteACLRule,
  explainNodeACL,
  explainSpaceACL,
  getNodeACL,
  getNodeACLPolicy,
  getSpaceACL,
  listACLCapabilities,
  listACLPresets,
  listRbacRolesForAcl,
  listTeams,
  setNodeACLInheritance,
  updateACLRule,
  updateNodeACLPolicy,
  type CreateACLRuleInput,
} from './api'
import { EmployeePicker } from './EmployeePicker'
import { useResolvedUsers } from './userCache'
import {
  ALL_CAPABILITIES,
  type ACLCapabilityInfo,
  type ACLExplainResponse,
  type ACLPreset,
  type ACLRule,
  type AclRoleOption,
  type Capability,
  type DirectoryUserCard,
  type NodeACLPolicyResponse,
  type TeamItem,
} from './types'

interface NormalizedExplainRule {
  id: string
  pKind: string
  pId: string
  targetKind: string
  targetId: string
  caps: Capability[]
}

function normalizeExplainRule(
  raw: ACLRule | Record<string, unknown>,
  idx: number,
): NormalizedExplainRule {
  const r = raw as Record<string, unknown>
  const id = String(r.ruleId ?? r.RuleID ?? idx)
  const pKind = String(r.principalKind ?? r.PrincipalKind ?? '')
  const pId = String(r.principalId ?? r.PrincipalID ?? '')
  const targetKind = String(r.targetKind ?? r.TargetKind ?? '')
  const targetId = String(r.targetId ?? r.TargetID ?? '')
  const caps = Array.isArray(r.capabilities)
    ? r.capabilities
    : Array.isArray(r.Capabilities)
      ? r.Capabilities
      : []
  return { id, pKind, pId, targetKind, targetId, caps: caps.map(String) as Capability[] }
}

export interface AclPermissionsDrawerProps {
  spaceId: string
  nodeId?: string
  targetName?: string
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function AclPermissionsDrawer({
  spaceId,
  nodeId,
  targetName,
  open,
  onOpenChange,
}: AclPermissionsDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const approvalsEnabled = siteConfig.features.approvalsEnabled ?? true
  const { getUser, resolveIds } = useResolvedUsers()

  const [loading, setLoading] = useState(false)
  const [inheritParent, setInheritParent] = useState(true)
  const [pendingInheritChange, setPendingInheritChange] = useState<boolean | null>(null)
  const [rules, setRules] = useState<ACLRule[]>([])
  const [presets, setPresets] = useState<ACLPreset[]>([])
  const [capabilitiesCatalog, setCapabilitiesCatalog] = useState<ACLCapabilityInfo[]>([])
  const [teams, setTeams] = useState<TeamItem[]>([])
  const [roles, setRoles] = useState<AclRoleOption[]>([])

  // Node Policy plane
  const [nodePolicy, setNodePolicy] = useState<NodeACLPolicyResponse | null>(null)
  const [policyStepUp, setPolicyStepUp] = useState(false)
  const [policyApproval, setPolicyApproval] = useState(false)
  const [policyCidrs, setPolicyCidrs] = useState('')
  const [savingPolicy, setSavingPolicy] = useState(false)

  // Rule Builder
  const [principalKind, setPrincipalKind] = useState<'user' | 'team' | 'role' | 'all_users'>('user')
  const [selectedUser, setSelectedUser] = useState<DirectoryUserCard | null>(null)
  const [selectedTeamId, setSelectedTeamId] = useState('')
  const [selectedRoleId, setSelectedRoleId] = useState('')
  const [teamRoleScope, setTeamRoleScope] = useState<'any' | 'manager_and_above' | 'owner_only'>('any')
  const [teamIncludeSubteams, setTeamIncludeSubteams] = useState(true)
  const [ruleMode, setRuleMode] = useState<'preset' | 'custom'>('preset')
  const [presetKey, setPresetKey] = useState('viewer')
  const presetInitializedRef = useRef(false)
  const [matrixExpanded, setMatrixExpanded] = useState(false)
  const [effect, setEffect] = useState<'allow' | 'deny'>('allow')
  const [selectedCaps, setSelectedCaps] = useState<Capability[]>(['browse', 'preview'])
  const [inheritToChildren, setInheritToChildren] = useState(true)
  const [expiresAtInput, setExpiresAtInput] = useState('')
  const [note, setNote] = useState('')
  const [savingRule, setSavingRule] = useState(false)

  // Inline rule editing
  const [editingRule, setEditingRule] = useState<ACLRule | null>(null)
  const [editEffect, setEditEffect] = useState<'allow' | 'deny'>('allow')
  const [editCaps, setEditCaps] = useState<Capability[]>([])
  const [editInherit, setEditInherit] = useState(true)
  const [editNote, setEditNote] = useState('')

  // Explain Diagnostic plane
  const [explainUser, setExplainUser] = useState<DirectoryUserCard | null>(null)
  const [explaining, setExplaining] = useState(false)
  const [explainResult, setExplainResult] = useState<ACLExplainResponse | null>(null)

  const teamsById = useMemo(() => {
    const map: Record<string, TeamItem> = {}
    for (const tm of teams) map[tm.teamId] = tm
    return map
  }, [teams])

  const rolesById = useMemo(() => {
    const map: Record<string, AclRoleOption> = {}
    for (const r of roles) map[r.roleId] = r
    return map
  }, [roles])

  const capList = useMemo<Capability[]>(() => {
    if (capabilitiesCatalog.length > 0) {
      return capabilitiesCatalog.map((c) => c.capability)
    }
    return [...ALL_CAPABILITIES]
  }, [capabilitiesCatalog])

  const loadData = useCallback(async () => {
    if (!open || !spaceId) return
    setLoading(true)
    try {
      const [presetList, capCatalog, teamList, roleList, aclRes, policyRes] = await Promise.all([
        listACLPresets().catch(() => [] as ACLPreset[]),
        listACLCapabilities().catch(() => [] as ACLCapabilityInfo[]),
        listTeams().catch(() => [] as TeamItem[]),
        listRbacRolesForAcl().catch(() => [] as AclRoleOption[]),
        nodeId ? getNodeACL(spaceId, nodeId) : getSpaceACL(spaceId),
        nodeId ? getNodeACLPolicy(spaceId, nodeId).catch(() => null) : Promise.resolve(null),
      ])

      setPresets(presetList)
      setCapabilitiesCatalog(capCatalog)
      setTeams(teamList)
      setRoles(roleList)

      if (!presetInitializedRef.current && presetList.length > 0) {
        presetInitializedRef.current = true
        if (!presetList.some((p) => p.key === 'viewer')) {
          const fallback =
            presetList.find((p) => p.key === 'reader') ??
            presetList.find((p) => p.key === 'online_viewer') ??
            presetList[0]
          if (fallback) setPresetKey(fallback.key)
        }
      }

      const fetchedRules = aclRes.rules ?? []
      setRules(fetchedRules)
      if ('inheritParent' in aclRes) {
        setInheritParent(aclRes.inheritParent)
      } else {
        setInheritParent(true)
      }
      setNodePolicy(policyRes)
      if (policyRes) {
        setPolicyStepUp(Boolean(policyRes.requireStepUp2FA))
        setPolicyApproval(Boolean(policyRes.approvalRequired))
        setPolicyCidrs((policyRes.allowedCidrs ?? []).join(', '))
      }

      resolveIds(
        fetchedRules
          .filter((r) => r.principalKind === 'user' && r.principalId)
          .map((r) => r.principalId),
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [open, spaceId, nodeId, resolveIds, t])

  useEffect(() => {
    void loadData()
    setExplainResult(null)
    setEditingRule(null)
  }, [loadData])

  const selectedPreset = useMemo(
    () => presets.find((p) => p.key === presetKey) ?? null,
    [presets, presetKey],
  )

  const hasExplicitDenyRisk = useMemo(() => {
    const isBroadPrincipal = principalKind === 'all_users' || principalKind === 'team'
    if (!isBroadPrincipal) return false
    if (ruleMode === 'custom') return effect === 'deny'
    return (
      (selectedPreset?.denyCapabilities?.length ?? 0) > 0 ||
      presetKey === 'online_viewer' ||
      presetKey === 'hidden'
    )
  }, [principalKind, ruleMode, effect, selectedPreset, presetKey])

  const invalidateAclCaches = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: ['space', spaceId] })
    void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
    if (nodeId) {
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, nodeId] })
    }
  }, [queryClient, spaceId, nodeId])

  const executeToggleInheritance = async (next: boolean) => {
    if (!nodeId) return
    setPendingInheritChange(null)
    try {
      await setNodeACLInheritance(spaceId, nodeId, next)
      setInheritParent(next)
      invalidateAclCaches()
      toast.success(next ? t('acl.inheritActive') : t('acl.inheritBroken'))
      await loadData()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleSaveNodePolicy = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!nodeId) return
    setSavingPolicy(true)
    try {
      const cidrs = policyCidrs
        .split(',')
        .map((c) => c.trim())
        .filter(Boolean)
      const updated = await updateNodeACLPolicy(spaceId, nodeId, {
        requireStepUp2FA: policyStepUp,
        approvalRequired: policyApproval,
        allowedCidrs: cidrs,
      })
      setNodePolicy(updated)
      invalidateAclCaches()
      toast.success(t('acl.policySaved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingPolicy(false)
    }
  }

  const toggleCapability = (cap: Capability) => {
    setSelectedCaps((prev) =>
      prev.includes(cap) ? prev.filter((c) => c !== cap) : [...prev, cap],
    )
  }

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault()
    const targetPrincipalId =
      principalKind === 'user'
        ? selectedUser?.accountId || ''
        : principalKind === 'team'
          ? selectedTeamId
          : principalKind === 'role'
            ? selectedRoleId
            : ''

    if (principalKind !== 'all_users' && !targetPrincipalId) {
      toast.error(
        principalKind === 'team'
          ? t('acl.selectTeamPlaceholder')
          : principalKind === 'role'
            ? t('acl.selectRolePlaceholder')
            : t('acl.searchEmployeePlaceholder'),
      )
      return
    }
    if (ruleMode === 'custom' && selectedCaps.length === 0) {
      toast.error(t('acl.modeCustom'))
      return
    }

    setSavingRule(true)
    try {
      const expiresAt = expiresAtInput ? new Date(expiresAtInput).toISOString() : undefined
      const payload: CreateACLRuleInput = {
        principalKind,
        principalId: principalKind === 'all_users' ? undefined : targetPrincipalId,
        ...(principalKind === 'team'
          ? { includeSubteams: teamIncludeSubteams, teamRoleScope }
          : {}),
        inheritToChildren,
        expiresAt,
        note: note.trim() || undefined,
        ...(ruleMode === 'preset' ? { presetKey } : { effect, capabilities: selectedCaps }),
      }
      if (nodeId) {
        await createNodeACLRule(spaceId, nodeId, payload)
      } else {
        await createSpaceACLRule(spaceId, payload)
      }
      setNote('')
      setExpiresAtInput('')
      setSelectedUser(null)
      invalidateAclCaches()
      toast.success(t('acl.ruleAdded'))
      await loadData()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingRule(false)
    }
  }

  const startEditRule = (rule: ACLRule) => {
    setEditingRule(rule)
    setEditEffect(rule.effect)
    setEditCaps([...rule.capabilities])
    setEditInherit(rule.inheritToChildren)
    setEditNote(rule.note || '')
  }

  const handleSaveEditedRule = async () => {
    if (!editingRule || editCaps.length === 0) return
    setSavingRule(true)
    try {
      await updateACLRule(spaceId, editingRule.ruleId, {
        effect: editEffect,
        capabilities: editCaps,
        inheritToChildren: editInherit,
        note: editNote.trim(),
      })
      setEditingRule(null)
      invalidateAclCaches()
      toast.success(t('acl.ruleUpdated'))
      await loadData()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingRule(false)
    }
  }

  const handleDeleteRule = async (ruleId: string) => {
    try {
      await deleteACLRule(spaceId, ruleId)
      setRules((prev) => prev.filter((r) => r.ruleId !== ruleId))
      invalidateAclCaches()
      toast.success(t('acl.ruleDeleted'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleExplain = async (e: React.FormEvent) => {
    e.preventDefault()
    setExplaining(true)
    try {
      const targetAcctId = explainUser?.accountId || undefined
      const res = nodeId
        ? await explainNodeACL(spaceId, nodeId, targetAcctId)
        : await explainSpaceACL(spaceId, targetAcctId)
      setExplainResult(res)
      const idsToResolve: string[] = []
      for (const raw of [
        ...(res.matchedAllowRules ?? []),
        ...(res.matchedDenyRules ?? []),
        ...(res.blockedAncestorRules ?? []),
      ]) {
        const norm = normalizeExplainRule(raw, 0)
        if (norm.pKind === 'user' && norm.pId) idsToResolve.push(norm.pId)
      }
      if (idsToResolve.length > 0) resolveIds(idsToResolve)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setExplaining(false)
    }
  }

  const renderPrincipalLabel = (pKind: string, pId?: string, hydratedName?: string) => {
    if (pKind === 'all_users' || pKind === 'authenticated') {
      return (
        <span className="inline-flex items-center gap-1.5 font-medium">
          <Users className="size-3.5 text-primary" />
          <span>{t('acl.principalAuthenticated')}</span>
        </span>
      )
    }
    if (pKind === 'role') {
      const role = pId ? rolesById[pId] : undefined
      return (
        <span className="inline-flex items-center gap-1.5 font-medium">
          <Shield className="size-3.5 text-indigo-600 dark:text-indigo-400" />
          <span>{hydratedName || role?.name || pId || t('acl.principalRole')}</span>
        </span>
      )
    }
    if (pKind === 'team') {
      const tm = pId ? teamsById[pId] : undefined
      return (
        <span className="inline-flex items-center gap-1.5 font-medium">
          <Users className="size-3.5 text-amber-600" />
          <span>{hydratedName || tm?.name || pId || t('acl.principalTeam')}</span>
        </span>
      )
    }
    const card = getUser(pId)
    const name = hydratedName || card?.nickname || card?.username || (pId ? pId.slice(0, 8) : t('acl.principalUser'))
    return (
      <span className="inline-flex items-center gap-1.5 font-medium">
        <Avatar className="size-5">
          {card?.avatar && <AvatarImage src={resolveApiUrl(card.avatar)} alt={name} />}
          <AvatarFallback className="text-[10px]">{name[0]?.toUpperCase() || '?'}</AvatarFallback>
        </Avatar>
        <span>{name}</span>
        {card?.department && (
          <span className="text-[11px] font-normal text-muted-foreground">
            ({card.department})
          </span>
        )}
      </span>
    )
  }

  const renderExplainRuleRow = (
    raw: ACLRule | Record<string, unknown>,
    idx: number,
    tone: 'allow' | 'deny' | 'blocked',
  ) => {
    const r = normalizeExplainRule(raw, idx)
    const isDirect =
      (nodeId && r.targetKind === 'node' && r.targetId === nodeId) ||
      (!nodeId && r.targetKind === 'space')
    const toneClass =
      tone === 'deny'
        ? 'border-destructive/25 bg-destructive/10'
        : tone === 'blocked'
          ? 'border-amber-500/25 bg-amber-500/10'
          : 'border-border/70 bg-muted/40'
    return (
      <div key={r.id} className={`space-y-1.5 rounded-lg border px-3 py-2 text-xs ${toneClass}`}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          {renderPrincipalLabel(r.pKind, r.pId)}
          <span className="rounded bg-background/80 px-1.5 py-0.5 text-[10px] text-muted-foreground">
            {isDirect ? t('acl.explainSourceDirect') : t('acl.explainSourceInherited')}
          </span>
        </div>
        <div className="flex flex-wrap gap-1">
          {r.caps.map((cap) => (
            <span key={cap} className="rounded bg-background/80 px-1.5 py-0.5 text-[11px]">
              {t(`acl.caps.${cap}`, { defaultValue: cap })}
            </span>
          ))}
        </div>
      </div>
    )
  }

  const explainSummary = useMemo(() => {
    if (!explainResult) return null
    const allowedSet = new Set<Capability>(explainResult.effective ?? [])
    const deniedSet = new Set<Capability>()
    for (const raw of explainResult.matchedDenyRules ?? []) {
      const norm = normalizeExplainRule(raw, 0)
      for (const c of norm.caps) deniedSet.add(c)
    }
    const allowed = capList.filter((c) => allowedSet.has(c))
    const denied = capList.filter((c) => deniedSet.has(c) && !allowedSet.has(c))
    const missing = capList.filter((c) => !allowedSet.has(c) && !deniedSet.has(c))
    return { allowed, denied, missing }
  }, [explainResult, capList])

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent
          side="right"
          className="flex h-full w-[min(96vw,720px)] max-w-none flex-col p-0"
          data-testid="acl-permissions-drawer"
        >
          <SheetHeader className="pr-10">
            <SheetTitle className="flex items-center gap-2">
              <Shield className="size-5 text-primary" />
              <span>{t('acl.title')}</span>
            </SheetTitle>
            <SheetDescription>
              {nodeId
                ? t('acl.targetNode', { name: targetName || nodeId })
                : targetName
                  ? `${t('acl.targetSpace')} · ${targetName}`
                  : t('acl.targetSpace')}
            </SheetDescription>
          </SheetHeader>

          <Tabs defaultValue="rules" className="flex min-h-0 flex-1 flex-col overflow-hidden px-5 py-3">
            <TabsList className={cn('grid w-full', nodeId ? 'grid-cols-3' : 'grid-cols-2')}>
              <TabsTrigger value="rules" className="text-xs" data-testid="acl-tab-rules">
                {t('acl.rulesTab')} ({rules.length})
              </TabsTrigger>
              {nodeId && (
                <TabsTrigger value="policy" className="text-xs" data-testid="acl-tab-policy">
                  {t('acl.policyTab')}
                </TabsTrigger>
              )}
              <TabsTrigger value="explain" className="text-xs" data-testid="acl-tab-explain">
                {t('acl.explainTab')}
              </TabsTrigger>
            </TabsList>

            {/* Plane 1: Direct Rules & Rule Builder */}
            <TabsContent
              value="rules"
              className="mt-3 flex-1 space-y-4 overflow-y-auto pr-1"
            >
              {loading ? (
                <div className="flex justify-center py-10">
                  <Loader2 className="size-5 animate-spin text-muted-foreground" />
                </div>
              ) : (
                <>
                  {/* Rules List */}
                  <div className="space-y-2">
                    {rules.length === 0 ? (
                      <p className="rounded-xl border border-dashed p-5 text-center text-xs text-muted-foreground">
                        {t('acl.noRules')}
                      </p>
                    ) : (
                      rules.map((rule) => (
                        <div
                          key={rule.ruleId}
                          className="space-y-2 rounded-xl border bg-card p-3 text-xs"
                          data-testid={`acl-rule-${rule.ruleId}`}
                        >
                          {editingRule?.ruleId === rule.ruleId ? (
                            <div className="space-y-2.5">
                              <div className="flex flex-wrap items-center justify-between gap-2">
                                {renderPrincipalLabel(rule.principalKind, rule.principalId, rule.principalName)}
                                <div className="flex items-center gap-3">
                                  <label className="flex cursor-pointer items-center gap-1">
                                    <input
                                      type="radio"
                                      checked={editEffect === 'allow'}
                                      onChange={() => setEditEffect('allow')}
                                    />
                                    <span>{t('acl.effectAllow')}</span>
                                  </label>
                                  <label className="flex cursor-pointer items-center gap-1 text-destructive">
                                    <input
                                      type="radio"
                                      checked={editEffect === 'deny'}
                                      onChange={() => setEditEffect('deny')}
                                    />
                                    <span>{t('acl.effectDeny')}</span>
                                  </label>
                                </div>
                              </div>
                              <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
                                {capList.map((cap) => (
                                  <label
                                    key={cap}
                                    className="flex cursor-pointer items-center gap-1.5 rounded border bg-background px-2 py-1"
                                  >
                                    <input
                                      type="checkbox"
                                      checked={editCaps.includes(cap)}
                                      onChange={() =>
                                        setEditCaps((prev) =>
                                          prev.includes(cap)
                                            ? prev.filter((c) => c !== cap)
                                            : [...prev, cap],
                                        )
                                      }
                                      className="accent-primary"
                                    />
                                    <span className="truncate">
                                      {t(`acl.caps.${cap}`, { defaultValue: cap })}
                                    </span>
                                  </label>
                                ))}
                              </div>
                              <label className="flex cursor-pointer items-center gap-2 text-xs">
                                <input
                                  type="checkbox"
                                  checked={editInherit}
                                  onChange={(e) => setEditInherit(e.target.checked)}
                                  className="accent-primary"
                                />
                                <span>{t('acl.inheritToChildren')}</span>
                              </label>
                              <div className="flex flex-wrap items-center gap-2">
                                <Input
                                  value={editNote}
                                  onChange={(e) => setEditNote(e.target.value)}
                                  placeholder={t('acl.notePlaceholder')}
                                  className="h-8 flex-1 text-xs"
                                />
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="outline"
                                  className="h-8"
                                  onClick={() => setEditingRule(null)}
                                >
                                  {t('common.cancel')}
                                </Button>
                                <Button
                                  type="button"
                                  size="sm"
                                  className="h-8"
                                  disabled={savingRule || editCaps.length === 0}
                                  onClick={() => void handleSaveEditedRule()}
                                >
                                  {t('common.save')}
                                </Button>
                              </div>
                            </div>
                          ) : (
                            <div className="flex items-start justify-between gap-2">
                              <div className="min-w-0 space-y-1.5">
                                <div className="flex flex-wrap items-center gap-1.5">
                                  <span
                                    className={cn(
                                      'rounded px-1.5 py-0.5 text-[10px] font-semibold',
                                      rule.effect === 'deny'
                                        ? 'bg-destructive/15 text-destructive'
                                        : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
                                    )}
                                  >
                                    {rule.effect === 'deny'
                                      ? t('acl.effectDeny')
                                      : t('acl.effectAllow')}
                                  </span>
                                  {renderPrincipalLabel(
                                    rule.principalKind,
                                    rule.principalId,
                                    rule.principalName,
                                  )}
                                  {rule.principalKind === 'team' &&
                                    rule.teamRoleScope &&
                                    rule.teamRoleScope !== 'any' && (
                                      <span className="rounded bg-amber-500/12 px-1.5 py-0.5 text-[10px] font-medium text-amber-800 dark:text-amber-300">
                                        {t(`acl.teamRoleScopes.${rule.teamRoleScope}`, {
                                          defaultValue: rule.teamRoleScope,
                                        })}
                                      </span>
                                    )}
                                  {rule.principalKind === 'team' &&
                                    rule.includeSubteams === false && (
                                      <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                                        {t('acl.directMembersOnly')}
                                      </span>
                                    )}
                                  {rule.presetKey && (
                                    <span className="rounded bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary">
                                      {t(`acl.presets.${rule.presetKey}`, {
                                        defaultValue: rule.presetKey,
                                      })}
                                    </span>
                                  )}
                                </div>
                                <div className="flex flex-wrap gap-1">
                                  {rule.capabilities.map((cap) => (
                                    <span
                                      key={cap}
                                      className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground"
                                    >
                                      {t(`acl.caps.${cap}`, { defaultValue: cap })}
                                    </span>
                                  ))}
                                </div>
                                {(rule.note || rule.expiresAt) && (
                                  <p className="text-[11px] text-muted-foreground">
                                    {[
                                      rule.note,
                                      rule.expiresAt
                                        ? `${t('acl.expiryLabel')}: ${formatDateTime(rule.expiresAt, i18n.language)}`
                                        : '',
                                    ]
                                      .filter(Boolean)
                                      .join(' · ')}
                                  </p>
                                )}
                              </div>
                              <div className="flex shrink-0 items-center gap-0.5">
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon"
                                  className="size-7 text-muted-foreground hover:text-foreground"
                                  title={t('acl.editRule')}
                                  aria-label={t('acl.editRule')}
                                  onClick={() => startEditRule(rule)}
                                >
                                  <Pencil className="size-3.5" />
                                </Button>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon"
                                  className="size-7 text-muted-foreground hover:text-destructive"
                                  onClick={() => void handleDeleteRule(rule.ruleId)}
                                  aria-label={t('common.delete')}
                                >
                                  <Trash2 className="size-3.5" />
                                </Button>
                              </div>
                            </div>
                          )}
                        </div>
                      ))
                    )}
                  </div>

                  {/* Add Rule Form */}
                  <form
                    onSubmit={(e) => void handleAddRule(e)}
                    className="space-y-3 rounded-xl border bg-muted/20 p-4 text-xs"
                  >
                    <h3 className="text-sm font-semibold text-foreground">{t('acl.addRuleTitle')}</h3>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div className="space-y-1">
                        <Label className="text-xs">{t('acl.principalKind')}</Label>
                        <select
                          value={principalKind}
                          onChange={(e) => {
                            setPrincipalKind(
                              e.target.value as 'user' | 'team' | 'role' | 'all_users',
                            )
                            setSelectedUser(null)
                            setSelectedTeamId('')
                            setSelectedRoleId('')
                          }}
                          className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                          data-testid="acl-principal-kind"
                        >
                          <option value="user">{t('acl.principalUser')}</option>
                          <option value="team">{t('acl.principalTeam')}</option>
                          <option value="role">{t('acl.principalRole')}</option>
                          <option value="all_users">{t('acl.principalAuthenticated')}</option>
                        </select>
                      </div>

                      {principalKind === 'user' && (
                        <div className="space-y-1">
                          <Label className="text-xs">{t('acl.principalUser')}</Label>
                          <EmployeePicker
                            value={selectedUser}
                            onChange={setSelectedUser}
                            testId="acl-principal-employee"
                          />
                        </div>
                      )}

                      {principalKind === 'role' && (
                        <div className="space-y-1">
                          <Label className="text-xs">{t('acl.principalRole')}</Label>
                          <select
                            value={selectedRoleId}
                            onChange={(e) => setSelectedRoleId(e.target.value)}
                            className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                            data-testid="acl-principal-role"
                          >
                            <option value="">
                              {roles.length > 0
                                ? t('acl.selectRolePlaceholder')
                                : t('acl.noRolesAvailable')}
                            </option>
                            {roles.map((r) => (
                              <option key={r.roleId} value={r.roleId}>
                                {r.name}
                              </option>
                            ))}
                          </select>
                        </div>
                      )}

                      {principalKind === 'team' && (
                        <>
                          <div className="space-y-1">
                            <Label className="text-xs">{t('acl.principalTeam')}</Label>
                            <select
                              value={selectedTeamId}
                              onChange={(e) => setSelectedTeamId(e.target.value)}
                              className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                              data-testid="acl-principal-team"
                            >
                              <option value="">{t('acl.selectTeamPlaceholder')}</option>
                              {teams.map((tm) => (
                                <option key={tm.teamId} value={tm.teamId}>
                                  {tm.name}
                                </option>
                              ))}
                            </select>
                          </div>
                          <div className="space-y-1">
                            <Label className="text-xs">{t('acl.teamRoleScopeLabel')}</Label>
                            <select
                              value={teamRoleScope}
                              onChange={(e) =>
                                setTeamRoleScope(
                                  e.target.value as 'any' | 'manager_and_above' | 'owner_only',
                                )
                              }
                              className="flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                              data-testid="acl-team-role-scope"
                            >
                              <option value="any">{t('acl.teamRoleScopes.any')}</option>
                              <option value="manager_and_above">
                                {t('acl.teamRoleScopes.manager_and_above')}
                              </option>
                              <option value="owner_only">
                                {t('acl.teamRoleScopes.owner_only')}
                              </option>
                            </select>
                          </div>
                          <div className="flex items-center justify-between gap-2 pt-4">
                            <span className="text-muted-foreground">
                              {t('acl.includeSubteamsLabel')}
                            </span>
                            <Switch
                              checked={teamIncludeSubteams}
                              onCheckedChange={setTeamIncludeSubteams}
                            />
                          </div>
                        </>
                      )}
                    </div>

                    {/* Broad explicit-deny warning */}
                    {hasExplicitDenyRisk && (
                      <div
                        className="flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-2.5 text-amber-900 dark:text-amber-200"
                        data-testid="acl-broad-deny-warning"
                      >
                        <ShieldAlert className="mt-0.5 size-4 shrink-0" />
                        <span>{t('acl.broadDenyConflictWarning')}</span>
                      </div>
                    )}

                    {/* Preset vs Custom 12-Capability Matrix */}
                    <div className="space-y-2">
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5">
                          <button
                            type="button"
                            onClick={() => setRuleMode('preset')}
                            className={cn(
                              'rounded-md px-2.5 py-1 font-medium transition-colors',
                              ruleMode === 'preset'
                                ? 'bg-primary text-primary-foreground'
                                : 'bg-muted text-muted-foreground hover:text-foreground',
                            )}
                          >
                            {t('acl.modePreset')}
                          </button>
                          <button
                            type="button"
                            onClick={() => {
                              setRuleMode('custom')
                              setMatrixExpanded(true)
                            }}
                            className={cn(
                              'rounded-md px-2.5 py-1 font-medium transition-colors',
                              ruleMode === 'custom'
                                ? 'bg-primary text-primary-foreground'
                                : 'bg-muted text-muted-foreground hover:text-foreground',
                            )}
                          >
                            {t('acl.modeCustom')}
                          </button>
                        </div>

                        {ruleMode === 'custom' && (
                          <button
                            type="button"
                            onClick={() => setMatrixExpanded((v) => !v)}
                            className="inline-flex items-center gap-1 text-[11px] text-primary hover:underline"
                          >
                            {matrixExpanded ? (
                              <ChevronDown className="size-3.5" />
                            ) : (
                              <ChevronRight className="size-3.5" />
                            )}
                            <span>{t('acl.capabilitiesMatrixToggle')}</span>
                          </button>
                        )}
                      </div>

                      {ruleMode === 'preset' ? (
                        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                          {presets.map((p) => {
                            const selected = presetKey === p.key
                            const title = p.builtin
                              ? t(`acl.presets.${p.key}`, { defaultValue: p.name })
                              : p.name
                            const desc = p.builtin
                              ? t(`acl.presetDescriptions.${p.key}`, {
                                  defaultValue: p.description || '',
                                })
                              : p.description || ''
                            const isViewerRec = p.key === 'viewer'
                            const hasDeny =
                              (p.denyCapabilities?.length ?? 0) > 0 ||
                              p.key === 'online_viewer' ||
                              p.key === 'hidden'

                            return (
                              <button
                                key={p.key}
                                type="button"
                                onClick={() => setPresetKey(p.key)}
                                data-testid={`acl-preset-card-${p.key}`}
                                className={cn(
                                  'rounded-lg border p-2.5 text-left transition-all',
                                  selected
                                    ? 'border-primary bg-primary/8 ring-1 ring-primary/40'
                                    : 'bg-background hover:border-primary/40',
                                )}
                              >
                                <div className="flex flex-wrap items-center gap-1.5">
                                  <span className="font-semibold text-foreground">{title}</span>
                                  {isViewerRec && (
                                    <span className="rounded-full bg-emerald-500/15 px-1.5 py-0.2 text-[10px] font-medium text-emerald-700 dark:text-emerald-300">
                                      {t('acl.recommendedBadge')}
                                    </span>
                                  )}
                                  {hasDeny && (
                                    <span className="rounded-full bg-amber-500/15 px-1.5 py-0.2 text-[10px] font-medium text-amber-800 dark:text-amber-300">
                                      {t('acl.explicitDenyBadge')}
                                    </span>
                                  )}
                                </div>
                                {desc && (
                                  <p className="mt-0.5 text-[11px] leading-snug text-muted-foreground">
                                    {desc}
                                  </p>
                                )}
                              </button>
                            )
                          })}
                        </div>
                      ) : (
                        <div className="space-y-2 rounded-lg border bg-background p-3">
                          <div className="flex items-center gap-4">
                            <label className="flex cursor-pointer items-center gap-1.5">
                              <input
                                type="radio"
                                name="acl-effect"
                                checked={effect === 'allow'}
                                onChange={() => setEffect('allow')}
                              />
                              <span>{t('acl.effectAllow')}</span>
                            </label>
                            <label className="flex cursor-pointer items-center gap-1.5 text-destructive">
                              <input
                                type="radio"
                                name="acl-effect"
                                checked={effect === 'deny'}
                                onChange={() => setEffect('deny')}
                              />
                              <span>{t('acl.effectDeny')}</span>
                            </label>
                          </div>

                          {matrixExpanded && (
                            <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
                              {capList.map((cap) => (
                                <label
                                  key={cap}
                                  className="flex cursor-pointer items-center gap-1.5 rounded border px-2 py-1.5 hover:bg-muted/40"
                                >
                                  <input
                                    type="checkbox"
                                    checked={selectedCaps.includes(cap)}
                                    onChange={() => toggleCapability(cap)}
                                    className="accent-primary"
                                  />
                                  <span className="truncate">
                                    {t(`acl.caps.${cap}`, { defaultValue: cap })}
                                  </span>
                                </label>
                              ))}
                            </div>
                          )}
                        </div>
                      )}
                    </div>

                    <div className="grid grid-cols-1 items-center gap-3 sm:grid-cols-2">
                      <label className="flex cursor-pointer items-center gap-2">
                        <input
                          type="checkbox"
                          checked={inheritToChildren}
                          onChange={(e) => setInheritToChildren(e.target.checked)}
                          className="accent-primary"
                        />
                        <span>{t('acl.inheritToChildren')}</span>
                      </label>
                      <div className="space-y-1">
                        <Label className="text-[11px] text-muted-foreground">
                          {t('acl.expiryLabel')}
                        </Label>
                        <Input
                          type="datetime-local"
                          value={expiresAtInput}
                          onChange={(e) => setExpiresAtInput(e.target.value)}
                          className="h-8 text-xs"
                        />
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      <Input
                        value={note}
                        onChange={(e) => setNote(e.target.value)}
                        placeholder={t('acl.notePlaceholder')}
                        className="h-8 flex-1 text-xs"
                      />
                      <Button
                        type="submit"
                        size="sm"
                        disabled={savingRule}
                        className="h-8 gap-1.5"
                        data-testid="acl-add-rule-btn"
                      >
                        {savingRule ? (
                          <Loader2 className="size-3.5 animate-spin" />
                        ) : (
                          <Plus className="size-3.5" />
                        )}
                        <span>{t('acl.addRuleButton')}</span>
                      </Button>
                    </div>
                  </form>
                </>
              )}
            </TabsContent>

            {/* Plane 2: Node Inheritance & Security Policy */}
            {nodeId && (
              <TabsContent
                value="policy"
                className="mt-3 flex-1 space-y-4 overflow-y-auto pr-1 text-xs"
              >
                <div className="flex items-start justify-between gap-4 rounded-xl border bg-muted/30 p-4">
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
                      <span>{t('acl.inheritParent')}</span>
                      <span
                        className={cn(
                          'rounded-full px-2 py-0.5 text-[11px] font-medium',
                          inheritParent
                            ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                            : 'bg-amber-500/15 text-amber-800 dark:text-amber-300',
                        )}
                      >
                        {inheritParent ? t('acl.inheritActive') : t('acl.inheritBroken')}
                      </span>
                    </div>
                    <p className="text-muted-foreground">{t('acl.inheritParentDesc')}</p>
                  </div>
                  <Switch
                    checked={inheritParent}
                    onCheckedChange={(checked) => setPendingInheritChange(checked)}
                    data-testid="acl-inherit-toggle"
                  />
                </div>

                <form
                  onSubmit={(e) => void handleSaveNodePolicy(e)}
                  className="space-y-4 rounded-xl border bg-card p-4"
                >
                  <div className="space-y-1">
                    <h3 className="flex items-center gap-2 text-sm font-semibold">
                      <ShieldCheck className="size-4 text-primary" />
                      <span>{t('acl.nodePolicyTitle')}</span>
                    </h3>
                    <p className="text-muted-foreground">{t('acl.nodePolicyDesc')}</p>
                  </div>

                  <div className="space-y-3">
                    <div className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5">
                      <span>{t('acl.approvalRequired')}</span>
                      <Switch
                        checked={policyApproval}
                        disabled={!approvalsEnabled && !policyApproval}
                        onCheckedChange={setPolicyApproval}
                        data-testid="acl-policy-approval"
                      />
                    </div>

                    <div className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5">
                      <span>{t('acl.requireStepUp2FA')}</span>
                      <Switch
                        checked={policyStepUp}
                        onCheckedChange={setPolicyStepUp}
                        data-testid="acl-policy-stepup"
                      />
                    </div>

                    <div className="space-y-1.5">
                      <Label htmlFor="acl-policy-cidrs" className="text-xs">
                        {t('acl.allowedCidrsLabel')}
                      </Label>
                      <Input
                        id="acl-policy-cidrs"
                        value={policyCidrs}
                        onChange={(e) => setPolicyCidrs(e.target.value)}
                        placeholder={t('acl.allowedCidrsPlaceholder')}
                        className="h-9 font-mono text-xs"
                        data-testid="acl-policy-cidrs"
                      />
                    </div>
                  </div>

                  {nodePolicy?.effective && (
                    <div className="space-y-1 rounded-lg bg-muted/40 p-3 text-[11px] text-muted-foreground">
                      <p className="font-semibold text-foreground">
                        {t('acl.effectivePolicySummary')}
                      </p>
                      <p>
                        {t('acl.approvalRequired')}:{' '}
                        {nodePolicy.effective.approvalRequired ? t('common.yes') : t('common.no')} ·{' '}
                        {t('acl.requireStepUp2FA')}:{' '}
                        {nodePolicy.effective.requireStepUp2FA ? t('common.yes') : t('common.no')}
                      </p>
                      {nodePolicy.effective.allowedCidrs.length > 0 && (
                        <p className="font-mono">
                          CIDR: {nodePolicy.effective.allowedCidrs.join(', ')}
                        </p>
                      )}
                    </div>
                  )}

                  <Button
                    type="submit"
                    size="sm"
                    disabled={savingPolicy}
                    data-testid="acl-policy-save-btn"
                  >
                    {savingPolicy && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                    {savingPolicy ? t('common.saving') : t('common.save')}
                  </Button>
                </form>
              </TabsContent>
            )}

            {/* Plane 3: Effective Permission Explain Diagnostic */}
            <TabsContent
              value="explain"
              className="mt-3 flex-1 space-y-4 overflow-y-auto pr-1 text-xs"
            >
              <form onSubmit={(e) => void handleExplain(e)} className="space-y-2">
                <Label className="text-xs">{t('acl.explainAccountLabel')}</Label>
                <div className="flex items-start gap-2">
                  <div className="flex-1">
                    <EmployeePicker
                      value={explainUser}
                      onChange={setExplainUser}
                      placeholder={t('acl.explainSelfOption')}
                      testId="acl-explain-employee"
                    />
                  </div>
                  <Button
                    type="submit"
                    size="sm"
                    disabled={explaining}
                    className="h-9 shrink-0 gap-1.5"
                    data-testid="acl-explain-submit"
                  >
                    {explaining ? (
                      <Loader2 className="size-4 animate-spin" />
                    ) : (
                      <SearchCheck className="size-4" />
                    )}
                    <span>{t('acl.explainButton')}</span>
                  </Button>
                </div>
              </form>

              {explainResult && explainSummary && (
                <div
                  className="space-y-4 rounded-xl border bg-card p-4"
                  data-testid="acl-explain-result"
                >
                  {explainResult.superAdminOverride && (
                    <div className="flex items-center gap-2 rounded-lg border border-primary/30 bg-primary/10 px-3 py-2 text-primary">
                      <ShieldCheck className="size-4 shrink-0" />
                      <span>{t('acl.superAdminOverrideNote')}</span>
                    </div>
                  )}

                  {explainResult.ownerTeamImplicitManage && (
                    <div className="flex items-center gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-emerald-800 dark:text-emerald-200">
                      <ShieldCheck className="size-4 shrink-0" />
                      <span>{t('acl.ownerTeamImplicitNote')}</span>
                    </div>
                  )}

                  {explainResult.inheritanceBrokenAt && (
                    <div className="flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-amber-800 dark:text-amber-200">
                      <ShieldOff className="size-4 shrink-0" />
                      <span>{t('acl.explainBrokenAt')}</span>
                    </div>
                  )}

                  {/* Org SCP Ceiling Blocks */}
                  {(explainResult.blockedByOrgCeilings?.length ?? 0) > 0 && (
                    <div
                      className="space-y-1.5 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2.5 text-destructive"
                      data-testid="acl-org-scp-blocks"
                    >
                      <div className="flex items-center gap-1.5 font-semibold">
                        <ShieldAlert className="size-4 shrink-0" />
                        <span>{t('acl.explainOrgCeilings')}</span>
                      </div>
                      {(explainResult.blockedByOrgCeilings ?? []).map((hit, idx) => (
                        <div key={`${hit.teamId}-${idx}`} className="text-[11px]">
                          <span className="font-medium">{hit.teamName || hit.teamId}</span> (
                          <span className="font-mono">{hit.pattern}</span>):{' '}
                          {hit.capabilities
                            .map((c) => t(`acl.caps.${c}`, { defaultValue: c }))
                            .join(', ')}
                        </div>
                      ))}
                    </div>
                  )}

                  {/* Allowed Capabilities */}
                  <div className="space-y-1.5">
                    <div className="flex items-center gap-1.5 font-semibold text-emerald-700 dark:text-emerald-300">
                      <CheckCircle2 className="size-3.5" />
                      <span>
                        {t('acl.explainAllowed')} ({explainSummary.allowed.length})
                      </span>
                    </div>
                    {explainSummary.allowed.length === 0 ? (
                      <p className="text-muted-foreground">
                        {explainResult.traverseOnly
                          ? t('acl.traverseOnlyResult')
                          : t('acl.noEffectiveCaps')}
                      </p>
                    ) : (
                      <div className="flex flex-wrap gap-1.5">
                        {explainSummary.allowed.map((cap) => (
                          <span
                            key={cap}
                            className="rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300"
                          >
                            {t(`acl.caps.${cap}`, { defaultValue: cap })}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>

                  {/* Denied Capabilities */}
                  {explainSummary.denied.length > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="flex items-center gap-1.5 font-semibold text-destructive">
                        <ShieldAlert className="size-3.5" />
                        <span>
                          {t('acl.explainDenied')} ({explainSummary.denied.length})
                        </span>
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {explainSummary.denied.map((cap) => (
                          <span
                            key={cap}
                            className="rounded-full bg-destructive/15 px-2.5 py-0.5 text-[11px] font-medium text-destructive"
                          >
                            {t(`acl.caps.${cap}`, { defaultValue: cap })}
                          </span>
                        ))}
                      </div>
                    </div>
                  )}

                  {/* Missing Capabilities */}
                  {explainSummary.missing.length > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="font-semibold text-muted-foreground">
                        {t('acl.explainMissing')} ({explainSummary.missing.length})
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {explainSummary.missing.map((cap) => (
                          <span
                            key={cap}
                            className="rounded-full bg-muted px-2.5 py-0.5 text-[11px] text-muted-foreground"
                          >
                            {t(`acl.caps.${cap}`, { defaultValue: cap })}
                          </span>
                        ))}
                      </div>
                    </div>
                  )}

                  {/* Matched Rule Provenance */}
                  {(explainResult.matchedDenyRules?.length ?? 0) > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="flex items-center gap-1.5 font-semibold text-destructive">
                        <ShieldAlert className="size-3.5" />
                        <span>
                          {t('acl.matchedDeny')} ({explainResult.matchedDenyRules!.length})
                        </span>
                      </div>
                      {explainResult.matchedDenyRules!.map((raw, idx) =>
                        renderExplainRuleRow(raw, idx, 'deny'),
                      )}
                    </div>
                  )}

                  {(explainResult.matchedAllowRules?.length ?? 0) > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="font-semibold text-muted-foreground">
                        {t('acl.matchedAllow')} ({explainResult.matchedAllowRules!.length})
                      </div>
                      {explainResult.matchedAllowRules!.map((raw, idx) =>
                        renderExplainRuleRow(raw, idx, 'allow'),
                      )}
                    </div>
                  )}

                  {(explainResult.blockedAncestorRules?.length ?? 0) > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="flex items-center gap-1.5 font-semibold text-amber-700 dark:text-amber-300">
                        <ShieldOff className="size-3.5" />
                        <span>
                          {t('acl.blockedAncestors')} ({explainResult.blockedAncestorRules!.length})
                        </span>
                      </div>
                      {explainResult.blockedAncestorRules!.map((raw, idx) =>
                        renderExplainRuleRow(raw, idx, 'blocked'),
                      )}
                    </div>
                  )}
                </div>
              )}
            </TabsContent>
          </Tabs>
        </SheetContent>
      </Sheet>

      {/* Inheritance Toggle Guard */}
      <AlertDialog
        open={pendingInheritChange !== null}
        onOpenChange={(o) => !o && setPendingInheritChange(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {pendingInheritChange === false
                ? t('acl.breakInheritConfirmTitle')
                : t('acl.restoreInheritConfirmTitle')}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {pendingInheritChange === false
                ? t('acl.breakInheritConfirmDesc')
                : t('acl.restoreInheritConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() =>
                pendingInheritChange !== null && void executeToggleInheritance(pendingInheritChange)
              }
            >
              {pendingInheritChange === false
                ? t('acl.breakInheritConfirmAction')
                : t('common.confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
