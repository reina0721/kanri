import { EmployeePicker } from '@/components/EmployeePicker'
import { useStepUpStore } from '@/stores/stepUp'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kanri/design-system/office'
import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Switch } from '@kanri/design-system/office'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kanri/design-system/office'
import * as aclAPI from '@/lib/api/acl'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { resolveApiUrl } from '@/lib/api/client'
import { isStepUpRequiredError, mapApiError } from '@/lib/api/errors'
import { listTeams } from '@/lib/api/syncClients'
import type {
  ACLExplainResponse,
  ACLPreset,
  ACLRule,
  Capability,
  DirectoryUserCard,
  NodeACLPolicyResponse,
  SpaceNode,
  Team,
} from '@kanri/contracts-sdk'
import { ALL_CAPABILITIES } from '@/lib/capabilities'
import { formatDateTime } from '@/lib/dateLocale'
import { useSpacesStore } from '@/stores/spaces'
import { useUserDirectoryStore } from '@/stores/userDirectory'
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
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface NormalizedExplainRule {
  id: string
  pKind: string
  pId: string
  targetKind: string
  targetId: string
  caps: Capability[]
}

function normalizeExplainRule(raw: ACLRule | Record<string, unknown>, idx: number): NormalizedExplainRule {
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

interface AclDrawerProps {
  open: boolean
  spaceId: string
  node: SpaceNode | null
  onClose: () => void
}

export function AclDrawer({ open, spaceId, node, onClose }: AclDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const space = useSpacesStore((s) => s.spaces.find((sp) => sp.spaceId === spaceId) ?? null)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const usersById = useUserDirectoryStore((s) => s.usersById)
  const promptStepUp = useStepUpStore((s) => s.promptStepUp)

  const [loading, setLoading] = useState(false)
  const [inheritParent, setInheritParent] = useState(true)
  const [pendingInheritChange, setPendingInheritChange] = useState<boolean | null>(null)
  const [rules, setRules] = useState<ACLRule[]>([])
  const [presets, setPresets] = useState<ACLPreset[]>([])
  const [teams, setTeams] = useState<Team[]>([])
  const [roles, setRoles] = useState<aclAPI.AclRoleOption[]>([])

  // Node security policy
  const [policyOpen, setPolicyOpen] = useState(false)
  const [nodePolicy, setNodePolicy] = useState<NodeACLPolicyResponse | null>(null)
  const [policyStepUp, setPolicyStepUp] = useState(false)
  const approvalsEnabled = useSiteConfigStore((s) => s.config.features.approvalsEnabled)
  const [policyApproval, setPolicyApproval] = useState(false)
  const [policyCidrs, setPolicyCidrs] = useState('')
  const [savingPolicy, setSavingPolicy] = useState(false)

  // Rule builder
  const [principalKind, setPrincipalKind] = useState<'user' | 'team' | 'role' | 'all_users'>('user')
  const [selectedUser, setSelectedUser] = useState<DirectoryUserCard | null>(null)
  const [selectedTeamId, setSelectedTeamId] = useState('')
  const [selectedRoleId, setSelectedRoleId] = useState('')
  const [teamRoleScope, setTeamRoleScope] = useState<'any' | 'manager_and_above' | 'owner_only'>('any')
  const [teamIncludeSubteams, setTeamIncludeSubteams] = useState(true)
  const [ruleMode, setRuleMode] = useState<'preset' | 'custom'>('preset')
  const [presetKey, setPresetKey] = useState('viewer')
  const presetInitializedRef = useRef(false)
  const [effect, setEffect] = useState<'allow' | 'deny'>('allow')
  const [selectedCaps, setSelectedCaps] = useState<Capability[]>(['browse', 'preview'])
  const [inheritToChildren, setInheritToChildren] = useState(true)
  const [expiresAtInput, setExpiresAtInput] = useState('')
  const [note, setNote] = useState('')
  const [savingRule, setSavingRule] = useState(false)

  // Edit existing rule
  const [editingRule, setEditingRule] = useState<ACLRule | null>(null)
  const [editEffect, setEditEffect] = useState<'allow' | 'deny'>('allow')
  const [editCaps, setEditCaps] = useState<Capability[]>([])
  const [editInherit, setEditInherit] = useState(true)
  const [editNote, setEditNote] = useState('')

  // Explain inspector
  const [explainUser, setExplainUser] = useState<DirectoryUserCard | null>(null)
  const [explainResult, setExplainResult] = useState<ACLExplainResponse | null>(null)
  const [explaining, setExplaining] = useState(false)

  const teamsById = useMemo(() => {
    const map: Record<string, Team> = {}
    for (const tm of teams) map[tm.teamId] = tm
    return map
  }, [teams])

  const rolesById = useMemo(() => {
    const map: Record<string, aclAPI.AclRoleOption> = {}
    for (const r of roles) map[r.roleId] = r
    return map
  }, [roles])

  const selectedPreset = useMemo(
    () => presets.find((p) => p.key === presetKey),
    [presets, presetKey],
  )
  const hasBroadDenyRisk =
    (principalKind === 'all_users' || principalKind === 'team') &&
    ((ruleMode === 'preset' && (selectedPreset?.denyCapabilities?.length ?? 0) > 0) ||
      (ruleMode === 'custom' && effect === 'deny'))

  const runWithStepUpRetry = useCallback(
    async <T,>(fn: () => Promise<T>): Promise<T> => {
      try {
        return await fn()
      } catch (err) {
        if (isStepUpRequiredError(err)) {
          const verified = await promptStepUp('acl_change', node?.nodeId || spaceId)
          if (verified) {
            return await fn()
          }
        }
        throw err
      }
    },
    [promptStepUp, node?.nodeId, spaceId],
  )

  const loadData = useCallback(async () => {
    if (!open || !spaceId) return
    setLoading(true)
    try {
      const [presetList, teamList, roleList, aclRes, policyRes] = await Promise.all([
        aclAPI.listACLPresets(),
        listTeams().catch(() => []),
        aclAPI.listRbacRolesForAcl().catch(() => []),
        node ? aclAPI.getNodeACL(spaceId, node.nodeId) : aclAPI.getSpaceACL(spaceId),
        node ? aclAPI.getNodeACLPolicy(spaceId, node.nodeId).catch(() => null) : Promise.resolve(null),
      ])
      setPresets(presetList)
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
      setTeams(teamList)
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
      void resolveIds(
        fetchedRules
          .filter((r) => r.principalKind === 'user' && r.principalId)
          .map((r) => r.principalId),
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [open, spaceId, node, resolveIds, t])

  useEffect(() => {
    void loadData()
    setExplainResult(null)
    setEditingRule(null)
  }, [loadData])

  const executeToggleInheritance = async (next: boolean) => {
    if (!node) return
    setPendingInheritChange(null)
    try {
      await runWithStepUpRetry(() =>
        aclAPI.setNodeACLInheritance(spaceId, node.nodeId, next),
      )
      setInheritParent(next)
      toast.success(next ? t('acl.inheritActive') : t('acl.inheritBroken'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleSaveNodePolicy = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!node) return
    setSavingPolicy(true)
    try {
      const cidrs = policyCidrs
        .split(',')
        .map((c) => c.trim())
        .filter(Boolean)
      const updated = await runWithStepUpRetry(() =>
        aclAPI.updateNodeACLPolicy(spaceId, node.nodeId, {
          requireStepUp2FA: policyStepUp,
          approvalRequired: policyApproval,
          allowedCidrs: cidrs,
        }),
      )
      setNodePolicy(updated)
      toast.success(t('acl.policySaved'))
    } catch (err) {
      toast.error(mapApiError(err).message)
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
      const payload: aclAPI.CreateACLRuleInput = {
        principalKind,
        principalId: principalKind === 'all_users' ? undefined : targetPrincipalId,
        ...(principalKind === 'team'
          ? { includeSubteams: teamIncludeSubteams, teamRoleScope }
          : {}),
        inheritToChildren,
        expiresAt,
        note: note.trim() || undefined,
        ...(ruleMode === 'preset'
          ? { presetKey }
          : { effect, capabilities: selectedCaps }),
      }
      await runWithStepUpRetry(() =>
        node
          ? aclAPI.createNodeACLRule(spaceId, node.nodeId, payload)
          : aclAPI.createSpaceACLRule(spaceId, payload),
      )
      setNote('')
      setExpiresAtInput('')
      setSelectedUser(null)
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
      await runWithStepUpRetry(() =>
        aclAPI.updateACLRule(spaceId, editingRule.ruleId, {
          effect: editEffect,
          capabilities: editCaps,
          inheritToChildren: editInherit,
          note: editNote.trim(),
        }),
      )
      setEditingRule(null)
      toast.success(t('acl.ruleUpdated'))
      await loadData()
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSavingRule(false)
    }
  }

  const handleDeleteRule = async (ruleId: string) => {
    try {
      await runWithStepUpRetry(() => aclAPI.deleteACLRule(spaceId, ruleId))
      setRules((prev) => prev.filter((r) => r.ruleId !== ruleId))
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
      const res = node
        ? await aclAPI.explainNodeACL(spaceId, node.nodeId, targetAcctId)
        : await aclAPI.explainSpaceACL(spaceId, targetAcctId)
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
      if (idsToResolve.length > 0) void resolveIds(idsToResolve)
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
          {t('acl.principalAuthenticated')}
        </span>
      )
    }
    if (pKind === 'role') {
      const role = pId ? rolesById[pId] : undefined
      return (
        <span className="inline-flex items-center gap-1.5 font-medium">
          <Shield className="size-3.5 text-indigo-600 dark:text-indigo-400" />
          {hydratedName || role?.name || pId || t('acl.principalRole', { defaultValue: 'RBAC Role' })}
        </span>
      )
    }
    if (pKind === 'team') {
      const tm = pId ? teamsById[pId] : undefined
      return (
        <span className="inline-flex items-center gap-1.5 font-medium">
          <Users className="size-3.5 text-amber-600" />
          {hydratedName || tm?.name || t('acl.principalTeam')}
        </span>
      )
    }
    const card = pId ? usersById[pId] : undefined
    const name = hydratedName || card?.nickname || card?.username || t('acl.principalUser')
    return (
      <span className="inline-flex items-center gap-1.5 font-medium">
        <Avatar className="h-5 w-5">
          {card?.avatar && <AvatarImage src={resolveApiUrl(card.avatar)} alt={name} />}
          <AvatarFallback className="text-[10px]">{name[0]?.toUpperCase()}</AvatarFallback>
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

  const renderExplainRuleRow = (raw: ACLRule | Record<string, unknown>, idx: number, tone: 'allow' | 'deny' | 'blocked') => {
    const r = normalizeExplainRule(raw, idx)
    const isDirect =
      (node && r.targetKind === 'node' && r.targetId === node.nodeId) ||
      (!node && r.targetKind === 'space')
    const toneClass =
      tone === 'deny'
        ? 'bg-destructive/10 border-destructive/20'
        : tone === 'blocked'
          ? 'bg-amber-500/10 border-amber-500/20'
          : 'bg-muted-surface/60 border-border/60'
    return (
      <div key={r.id} className={`rounded-lg border px-3 py-2 text-xs space-y-1.5 ${toneClass}`}>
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
    const denied = ALL_CAPABILITIES.filter((c) => deniedSet.has(c) && !allowedSet.has(c))
    const missing = ALL_CAPABILITIES.filter((c) => !allowedSet.has(c) && !deniedSet.has(c))
    return { allowed: ALL_CAPABILITIES.filter((c) => allowedSet.has(c)), denied, missing }
  }, [explainResult])

  return (
    <>
      <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
        <DialogContent
          className="fixed right-0 top-0 left-auto bottom-0 translate-x-0 translate-y-0 flex h-screen max-h-screen w-[min(96vw,700px)] max-w-none flex-col rounded-none sm:rounded-l-2xl overflow-hidden"
          data-testid="acl-drawer"
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 pr-8">
              <Shield className="size-5 text-primary" />
              <span>{t('acl.title')}</span>
            </DialogTitle>
            <p className="text-xs text-muted-foreground">
              {node ? t('acl.targetNode', { name: node.name }) : t('acl.targetSpace')}
            </p>
          </DialogHeader>

          {!node && space && (
            <div
              className="rounded-xl border bg-muted-surface/40 p-3 text-xs space-y-1.5"
              data-testid="acl-space-stewardship-banner"
            >
              <p className="text-muted-foreground">
                {(() => {
                  const stewardNames = [
                    space.ownerTeamName,
                    ...(space.coOwnerTeamNames ?? []),
                  ].filter((v): v is string => Boolean(v))
                  if (stewardNames.length > 1) {
                    return t('acl.coGovernedSpaceBanner', { teams: stewardNames.join(' / ') })
                  }
                  if (stewardNames.length === 1) {
                    return t('acl.deptOwnedSpaceBanner', { team: stewardNames[0] })
                  }
                  return t('acl.independentSpaceBanner')
                })()}
              </p>
              {space.governanceHealth && space.governanceHealth.status !== 'healthy' && (
                <div className="flex flex-wrap items-center justify-between gap-2 text-destructive font-medium">
                  <div className="flex items-center gap-1.5">
                    <ShieldAlert className="size-3.5 shrink-0" />
                    <span>
                      {space.governanceHealth.status === 'orphan'
                        ? t('space.health.orphanTitle')
                        : t('space.health.warningTitle')}
                    </span>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 px-2 text-xs text-foreground"
                    onClick={() => {
                      setPrincipalKind('user')
                      setRuleMode('preset')
                      setPresetKey('manager')
                    }}
                    data-testid="acl-governance-quick-fix-btn"
                  >
                    {t('acl.presets.manager')}
                  </Button>
                </div>
              )}
            </div>
          )}

          {node && (
            <div className="flex items-start justify-between gap-4 rounded-xl border bg-muted-surface/40 p-3.5">
              <div className="space-y-0.5">
                <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
                  <span>{t('acl.inheritParent')}</span>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                      inheritParent
                        ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                        : 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
                    }`}
                  >
                    {inheritParent ? t('acl.inheritActive') : t('acl.inheritBroken')}
                  </span>
                </div>
                <p className="text-xs text-muted-foreground">{t('acl.inheritParentDesc')}</p>
              </div>
              <Switch
                checked={inheritParent}
                onCheckedChange={(checked) => setPendingInheritChange(checked)}
                data-testid="acl-inherit-toggle"
              />
            </div>
          )}

          <Tabs defaultValue="rules" className="flex min-h-0 flex-1 flex-col overflow-hidden">
            <TabsList className="grid w-full grid-cols-2">
              <TabsTrigger value="rules" data-testid="acl-tab-rules">
                {t('acl.rulesTab')} ({rules.length})
              </TabsTrigger>
              <TabsTrigger value="explain" data-testid="acl-tab-explain">
                {t('acl.explainTab')}
              </TabsTrigger>
            </TabsList>

            <TabsContent
              value="rules"
              className="mt-3 flex-1 space-y-4 overflow-y-auto pr-1 custom-scrollbar"
            >
              {loading ? (
                <div className="flex justify-center py-8">
                  <Loader2 className="size-5 animate-spin text-muted-foreground" />
                </div>
              ) : (
                <>
                  {/* Direct Rules List */}
                  <div className="space-y-2">
                    {rules.length === 0 ? (
                      <p className="rounded-lg border border-dashed p-4 text-center text-xs text-muted-foreground">
                        {t('acl.noRules')}
                      </p>
                    ) : (
                      rules.map((rule) => (
                        <div
                          key={rule.ruleId}
                          className="rounded-lg border bg-card p-3 text-sm space-y-2"
                        >
                          {editingRule?.ruleId === rule.ruleId ? (
                            <div className="space-y-2.5">
                              <div className="flex items-center justify-between">
                                {renderPrincipalLabel(rule.principalKind, rule.principalId)}
                                <div className="flex items-center gap-3 text-xs">
                                  <label className="flex items-center gap-1 cursor-pointer">
                                    <input
                                      type="radio"
                                      checked={editEffect === 'allow'}
                                      onChange={() => setEditEffect('allow')}
                                    />
                                    {t('acl.effectAllow')}
                                  </label>
                                  <label className="flex items-center gap-1 cursor-pointer text-destructive">
                                    <input
                                      type="radio"
                                      checked={editEffect === 'deny'}
                                      onChange={() => setEditEffect('deny')}
                                    />
                                    {t('acl.effectDeny')}
                                  </label>
                                </div>
                              </div>
                              <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
                                {ALL_CAPABILITIES.map((cap) => (
                                  <label
                                    key={cap}
                                    className="flex cursor-pointer items-center gap-1.5 rounded border bg-background px-2 py-1 text-xs"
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
                                    <span className="truncate">{t(`acl.caps.${cap}`)}</span>
                                  </label>
                                ))}
                              </div>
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
                            <div className="flex items-start justify-between gap-3">
                              <div className="min-w-0 space-y-1.5">
                                <div className="flex flex-wrap items-center gap-2">
                                  <span
                                    className={`rounded px-1.5 py-0.5 text-[11px] font-semibold ${
                                      rule.effect === 'deny'
                                        ? 'bg-destructive/15 text-destructive'
                                        : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                                    }`}
                                  >
                                    {rule.effect === 'deny'
                                      ? t('acl.effectDeny')
                                      : t('acl.effectAllow')}
                                  </span>
                                  {renderPrincipalLabel(rule.principalKind, rule.principalId, rule.principalName)}
                                  {rule.principalKind === 'team' && rule.teamRoleScope && rule.teamRoleScope !== 'any' && (
                                    <span className="rounded bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-medium text-amber-800 dark:text-amber-300">
                                      {t(`acl.teamRoleScopes.${rule.teamRoleScope}`, {
                                        defaultValue: rule.teamRoleScope,
                                      })}
                                    </span>
                                  )}
                                  {rule.principalKind === 'team' && rule.includeSubteams === false && (
                                    <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                                      {t('acl.directMembersOnly', { defaultValue: 'Direct members only' })}
                                    </span>
                                  )}
                                  {rule.presetKey && (
                                    <span className="rounded bg-primary/10 px-1.5 py-0.5 text-[11px] text-primary">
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
                                      className="rounded bg-muted-surface px-1.5 py-0.5 text-[11px] text-muted-foreground"
                                    >
                                      {t(`acl.caps.${cap}`)}
                                    </span>
                                  ))}
                                </div>
                                {(rule.note || rule.expiresAt) && (
                                  <p className="text-xs text-muted-foreground">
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
                              <div className="flex items-center gap-0.5 shrink-0">
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon"
                                  className="h-7 w-7 text-muted-foreground hover:text-foreground"
                                  title={t('acl.editRule')}
                                  onClick={() => startEditRule(rule)}
                                >
                                  <Pencil className="size-3.5" />
                                </Button>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon"
                                  className="h-7 w-7 text-muted-foreground hover:text-destructive"
                                  onClick={() => void handleDeleteRule(rule.ruleId)}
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

                  {/* Add Rule Builder */}
                  <form
                    onSubmit={(e) => void handleAddRule(e)}
                    className="space-y-3 rounded-xl border bg-muted-surface/20 p-4"
                  >
                    <h3 className="text-sm font-semibold">{t('acl.addRuleTitle')}</h3>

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
                          className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs"
                          data-testid="acl-principal-kind"
                        >
                          <option value="user">{t('acl.principalUser')}</option>
                          <option value="team">{t('acl.principalTeam')}</option>
                          {roles.length > 0 && (
                            <option value="role">{t('acl.principalRole')}</option>
                          )}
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
                            className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs"
                            data-testid="acl-principal-role"
                          >
                            <option value="">{t('acl.selectRolePlaceholder')}</option>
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
                              className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs"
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
                            <Label className="text-xs">
                              {t('acl.teamRoleScopeLabel', { defaultValue: 'Department rank scope' })}
                            </Label>
                            <select
                              value={teamRoleScope}
                              onChange={(e) =>
                                setTeamRoleScope(
                                  e.target.value as 'any' | 'manager_and_above' | 'owner_only',
                                )
                              }
                              className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs"
                              data-testid="acl-team-role-scope"
                            >
                              <option value="any">
                                {t('acl.teamRoleScopes.any', { defaultValue: 'All members' })}
                              </option>
                              <option value="manager_and_above">
                                {t('acl.teamRoleScopes.manager_and_above', {
                                  defaultValue: 'Managers & above',
                                })}
                              </option>
                              <option value="owner_only">
                                {t('acl.teamRoleScopes.owner_only', {
                                  defaultValue: 'Owners only',
                                })}
                              </option>
                            </select>
                          </div>
                          <div className="flex items-center justify-between gap-2 pt-5 text-xs">
                            <span className="text-muted-foreground">
                              {t('acl.includeSubteamsLabel', {
                                defaultValue: 'Include sub-departments',
                              })}
                            </span>
                            <Switch
                              checked={teamIncludeSubteams}
                              onCheckedChange={setTeamIncludeSubteams}
                            />
                          </div>
                        </>
                      )}
                    </div>

                    {hasBroadDenyRisk && (
                      <div
                        className="flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-2.5 text-xs text-amber-900 dark:text-amber-200"
                        data-testid="acl-broad-deny-warning"
                      >
                        <ShieldAlert className="mt-0.5 size-4 shrink-0" />
                        <span>{t('acl.broadDenyConflictWarning')}</span>
                      </div>
                    )}

                    <div className="flex items-center gap-2 pt-1 text-xs">
                      <button
                        type="button"
                        onClick={() => setRuleMode('preset')}
                        className={`rounded-md px-2.5 py-1 font-medium ${
                          ruleMode === 'preset'
                            ? 'bg-primary text-primary-foreground'
                            : 'bg-muted-surface text-muted-foreground'
                        }`}
                      >
                        {t('acl.modePreset')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setRuleMode('custom')}
                        className={`rounded-md px-2.5 py-1 font-medium ${
                          ruleMode === 'custom'
                            ? 'bg-primary text-primary-foreground'
                            : 'bg-muted-surface text-muted-foreground'
                        }`}
                      >
                        {t('acl.modeCustom')}
                      </button>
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
                          return (
                            <button
                              key={p.key}
                              type="button"
                              onClick={() => setPresetKey(p.key)}
                              data-testid={`acl-preset-card-${p.key}`}
                              className={`rounded-lg border p-2.5 text-left transition-all ${
                                selected
                                  ? 'border-primary bg-primary/8 ring-1 ring-primary/40'
                                  : 'bg-background hover:border-primary/40'
                              }`}
                            >
                              <p className="text-xs font-semibold text-foreground">{title}</p>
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
                      <div className="space-y-2">
                        <div className="flex items-center gap-3 text-xs">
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
                        <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
                          {ALL_CAPABILITIES.map((cap) => (
                            <label
                              key={cap}
                              className="flex cursor-pointer items-center gap-1.5 rounded border bg-background px-2 py-1.5 text-xs"
                            >
                              <input
                                type="checkbox"
                                checked={selectedCaps.includes(cap)}
                                onChange={() => toggleCapability(cap)}
                                className="accent-primary"
                              />
                              <span className="truncate">{t(`acl.caps.${cap}`)}</span>
                            </label>
                          ))}
                        </div>
                      </div>
                    )}

                    {(principalKind === 'all_users' || principalKind === 'team') &&
                      ((ruleMode === 'custom' && effect === 'deny') ||
                        (ruleMode === 'preset' &&
                          ((presets.find((p) => p.key === presetKey)?.denyCapabilities?.length ?? 0) >
                            0 ||
                            presetKey === 'online_viewer' ||
                            presetKey === 'hidden'))) &&
                      rules.some(
                        (r) =>
                          r.effect === 'allow' &&
                          (r.capabilities.includes('manage_acl') ||
                            r.capabilities.includes('download')),
                      ) && (
                        <div
                          className="flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2.5 text-[11px] text-amber-900 dark:text-amber-200"
                          data-testid="web-acl-deny-conflict-warning"
                        >
                          <ShieldAlert className="mt-0.5 size-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                          <span>{t('acl.broadDenyConflictWarning')}</span>
                        </div>
                      )}

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 items-center">
                      <label className="flex cursor-pointer items-center gap-2 text-xs">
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
                        className="flex-1 text-xs"
                      />
                      <Button
                        type="submit"
                        size="sm"
                        disabled={savingRule}
                        className="gap-1.5"
                        data-testid="acl-add-rule-btn"
                      >
                        <Plus className="size-3.5" />
                        <span>{t('acl.addRuleButton')}</span>
                      </Button>
                    </div>
                  </form>

                  {/* Collapsible Node Security & Compliance Policy */}
                  {node && nodePolicy && (
                    <div className="rounded-xl border bg-card overflow-hidden">
                      <button
                        type="button"
                        onClick={() => setPolicyOpen((v) => !v)}
                        className="flex w-full items-center justify-between px-4 py-3 text-left text-xs font-semibold hover:bg-muted/40"
                      >
                        <span className="flex items-center gap-2">
                          <ShieldCheck className="size-4 text-primary" />
                          {t('acl.nodePolicyTitle')}
                        </span>
                        {policyOpen ? (
                          <ChevronDown className="size-4 text-muted-foreground" />
                        ) : (
                          <ChevronRight className="size-4 text-muted-foreground" />
                        )}
                      </button>
                      {policyOpen && (
                        <form
                          onSubmit={(e) => void handleSaveNodePolicy(e)}
                          className="border-t p-4 space-y-3 text-xs"
                        >
                          <p className="text-muted-foreground">{t('acl.nodePolicyDesc')}</p>
                          <div className="flex items-center justify-between gap-3">
                            <span>{t('acl.requireStepUp2FA')}</span>
                            <Switch checked={policyStepUp} onCheckedChange={setPolicyStepUp} />
                          </div>
                          <div className="flex items-center justify-between gap-3">
                            <span>{t('acl.approvalRequired')}</span>
                            <Switch checked={policyApproval} disabled={!approvalsEnabled && !policyApproval} onCheckedChange={setPolicyApproval} />
                          </div>
                          <div className="space-y-1">
                            <Label className="text-xs">{t('acl.allowedCidrsLabel')}</Label>
                            <Input
                              value={policyCidrs}
                              onChange={(e) => setPolicyCidrs(e.target.value)}
                              placeholder={t('acl.allowedCidrsPlaceholder')}
                              className="h-8 text-xs font-mono"
                            />
                          </div>
                          <Button type="submit" size="sm" disabled={savingPolicy}>
                            {savingPolicy ? t('common.saving') : t('common.save')}
                          </Button>
                        </form>
                      )}
                    </div>
                  )}
                </>
              )}
            </TabsContent>

            <TabsContent
              value="explain"
              className="mt-3 flex-1 space-y-4 overflow-y-auto pr-1 custom-scrollbar"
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
                    className="h-9 gap-1.5 shrink-0"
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
                <div className="space-y-4 rounded-xl border bg-card p-4 text-sm">
                  {explainResult.inheritanceBrokenAt && (
                    <div className="flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200">
                      <ShieldOff className="size-4 shrink-0" />
                      <span>{t('acl.explainBrokenAt')}</span>
                    </div>
                  )}

                  {(explainResult.blockedByOrgCeilings?.length ?? 0) > 0 && (
                    <div className="space-y-1 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                      <div className="flex items-center gap-1.5 font-semibold">
                        <ShieldAlert className="size-4 shrink-0" />
                        <span>
                          {t('acl.explainOrgCeilings', {
                            defaultValue: 'Restricted by Organizational Safety Ceiling (Org SCP)',
                          })}
                        </span>
                      </div>
                      {(explainResult.blockedByOrgCeilings ?? []).map((hit, idx) => (
                        <div key={`${hit.teamId}-${idx}`} className="text-[11px]">
                          {hit.teamName || hit.teamId} ({hit.pattern}):{' '}
                          {hit.capabilities.map((c) => t(`acl.caps.${c}`)).join(', ')}
                        </div>
                      ))}
                    </div>
                  )}

                  {/* Allowed */}
                  <div className="space-y-1.5">
                    <div className="flex items-center gap-1.5 text-xs font-semibold text-emerald-700 dark:text-emerald-300">
                      <CheckCircle2 className="size-3.5" />
                      <span>
                        {t('acl.explainAllowed')} ({explainSummary.allowed.length})
                      </span>
                    </div>
                    {explainSummary.allowed.length === 0 ? (
                      <p className="text-xs text-muted-foreground">
                        {explainResult.traverseOnly
                          ? t('acl.traverseOnlyResult')
                          : t('acl.noEffectiveCaps')}
                      </p>
                    ) : (
                      <div className="flex flex-wrap gap-1.5">
                        {explainSummary.allowed.map((cap) => (
                          <span
                            key={cap}
                            className="rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:text-emerald-300"
                          >
                            {t(`acl.caps.${cap}`)}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>

                  {/* Denied */}
                  {explainSummary.denied.length > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="flex items-center gap-1.5 text-xs font-semibold text-destructive">
                        <ShieldAlert className="size-3.5" />
                        <span>
                          {t('acl.explainDenied')} ({explainSummary.denied.length})
                        </span>
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {explainSummary.denied.map((cap) => (
                          <span
                            key={cap}
                            className="rounded-full bg-destructive/15 px-2.5 py-0.5 text-xs font-medium text-destructive"
                          >
                            {t(`acl.caps.${cap}`)}
                          </span>
                        ))}
                      </div>
                    </div>
                  )}

                  {/* Not Granted */}
                  {explainSummary.missing.length > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="text-xs font-semibold text-muted-foreground">
                        {t('acl.explainMissing')} ({explainSummary.missing.length})
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {explainSummary.missing.map((cap) => (
                          <span
                            key={cap}
                            className="rounded-full bg-muted px-2.5 py-0.5 text-xs text-muted-foreground"
                          >
                            {t(`acl.caps.${cap}`)}
                          </span>
                        ))}
                      </div>
                    </div>
                  )}

                  {/* Rule Provenance */}
                  {explainResult.matchedDenyRules && explainResult.matchedDenyRules.length > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="flex items-center gap-1.5 text-xs font-semibold text-destructive">
                        <ShieldAlert className="size-3.5" />
                        <span>
                          {t('acl.matchedDeny')} ({explainResult.matchedDenyRules.length})
                        </span>
                      </div>
                      {explainResult.matchedDenyRules.map((raw, idx) =>
                        renderExplainRuleRow(raw, idx, 'deny'),
                      )}
                    </div>
                  )}

                  {explainResult.matchedAllowRules && explainResult.matchedAllowRules.length > 0 && (
                    <div className="space-y-1.5 border-t pt-3">
                      <div className="text-xs font-semibold text-muted-foreground">
                        {t('acl.matchedAllow')} ({explainResult.matchedAllowRules.length})
                      </div>
                      {explainResult.matchedAllowRules.map((raw, idx) =>
                        renderExplainRuleRow(raw, idx, 'allow'),
                      )}
                    </div>
                  )}

                  {explainResult.blockedAncestorRules &&
                    explainResult.blockedAncestorRules.length > 0 && (
                      <div className="space-y-1.5 border-t pt-3">
                        <div className="flex items-center gap-1.5 text-xs font-semibold text-amber-700 dark:text-amber-300">
                          <ShieldOff className="size-3.5" />
                          <span>
                            {t('acl.blockedAncestors')} ({explainResult.blockedAncestorRules.length})
                          </span>
                        </div>
                        {explainResult.blockedAncestorRules.map((raw, idx) =>
                          renderExplainRuleRow(raw, idx, 'blocked'),
                        )}
                      </div>
                    )}
                </div>
              )}
            </TabsContent>
          </Tabs>
        </DialogContent>
      </Dialog>

      {/* Inheritance Toggle Confirmation */}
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
