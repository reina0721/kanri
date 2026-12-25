import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertTriangle,
  Building2,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  Globe,
  KeyRound,
  Plus,
  SearchCheck,
  Shield,
  ShieldCheck,
  Trash2,
  User,
  Users,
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
  teamRoleScopeLabel,
} from '@/lib/acl-i18n'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminTeamOptions, fetchAdminUserOptions } from '@/lib/entity-pickers'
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
import { ConfirmDialog } from '@/components/confirm-dialog'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

interface SpaceAccessDrawerProps {
  space: adminAPI.Space | null
  onClose: () => void
}

function principalIcon(kind: string) {
  if (kind === 'team') return <Users className='size-3.5 text-primary' />
  if (kind === 'role') return <KeyRound className='size-3.5 text-primary' />
  if (kind === 'all_users' || kind === 'authenticated') {
    return <Globe className='size-3.5 text-primary' />
  }
  return <User className='size-3.5 text-primary' />
}

export function SpaceAccessDrawer({ space, onClose }: SpaceAccessDrawerProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWriteAcl = useAuthStore((s) =>
    s.hasPermission('admin.acl.write', 'admin.spaces.write', 'admin.spaces.override-acl'),
  )
  const open = Boolean(space)
  const spaceId = space?.spaceId ?? ''
  const [pendingPublicPreset, setPendingPublicPreset] = useState<
    null | 'none' | 'viewer' | 'reader' | 'editor'
  >(null)

  const [principalKind, setPrincipalKind] = useState<adminAPI.ACLPrincipalKind>('team')
  const [principalId, setPrincipalId] = useState('')
  const [principalLabel, setPrincipalLabel] = useState('')
  const [teamIncludeSubteams, setTeamIncludeSubteams] = useState(true)
  const [teamRoleScope, setTeamRoleScope] = useState<adminAPI.ACLTeamRoleScope>('any')
  const [ruleMode, setRuleMode] = useState<'preset' | 'custom'>('preset')
  const [presetKey, setPresetKey] = useState('viewer')
  const [effect, setEffect] = useState<'allow' | 'deny'>('allow')
  const [customCaps, setCustomCaps] = useState<adminAPI.Capability[]>(['browse', 'preview'])
  const [showAdvanced, setShowAdvanced] = useState(false)
  const [expiresAt, setExpiresAt] = useState('')
  const [note, setNote] = useState('')

  const [deleteTarget, setDeleteTarget] = useState<adminAPI.ACLRule | null>(null)
  const [deleting, setDeleting] = useState(false)

  // Step-Up 2FA challenge support for high-sensitivity space ACL changes
  const [stepUpOpen, setStepUpOpen] = useState(false)
  const [stepUpMethod, setStepUpMethod] = useState<'totp' | 'email'>('totp')
  const [stepUpCode, setStepUpCode] = useState('')
  const [sendingStepUpEmail, setSendingStepUpEmail] = useState(false)
  const [verifyingStepUp, setVerifyingStepUp] = useState(false)
  const [pendingStepUpAction, setPendingStepUpAction] = useState<(() => void) | null>(null)

  const handleAclMutationError = (err: unknown, retry?: () => void) => {
    const parsed = parseAdminError(err)
    if (parsed.code.includes('step_up') || parsed.code.includes('reauth')) {
      if (retry) {
        setPendingStepUpAction(() => retry)
      }
      setStepUpOpen(true)
      return
    }
    toast.error(parsed.message)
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
        targetId: spaceId || undefined,
      })
      toast.success(t('acl.stepUp.verified'))
      setStepUpCode('')
      setStepUpOpen(false)
      const retry = pendingStepUpAction
      setPendingStepUpAction(null)
      retry?.()
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setVerifyingStepUp(false)
    }
  }

  // Quick inline 5-second Explain tester
  const [explainOpen, setExplainOpen] = useState(false)
  const [explainUserId, setExplainUserId] = useState('')
  const [explainUserLabel, setExplainUserLabel] = useState('')
  const [explainRes, setExplainRes] = useState<adminAPI.ACLExplainResponse | null>(null)
  const [explaining, setExplaining] = useState(false)

  const [prevResetKey, setPrevResetKey] = useState(`${open}:${spaceId}`)
  const resetKey = `${open}:${spaceId}`
  if (resetKey !== prevResetKey) {
    setPrevResetKey(resetKey)
    if (open) {
      setPrincipalId('')
      setPrincipalLabel('')
      setExplainRes(null)
    }
  }

  const aclQ = useQuery({
    queryKey: ['target-acl', spaceId, ''],
    queryFn: () => adminAPI.getSpaceACL(spaceId),
    enabled: Boolean(spaceId),
  })

  const presetsQ = useQuery({
    queryKey: ['acl-presets'],
    queryFn: () => adminAPI.listACLPresets(),
    enabled: open,
  })

  const rolesQ = useQuery({
    queryKey: ['rbac-roles-for-acl-picker'],
    queryFn: () => adminAPI.listRbacRoles(),
    enabled: open && principalKind === 'role',
    retry: false,
  })

  const presets = useMemo(() => presetsQ.data ?? [], [presetsQ.data])
  const rules = useMemo(() => aclQ.data?.rules ?? [], [aclQ.data?.rules])
  const allUsersAllowRules = useMemo(
    () =>
      rules.filter(
        (r) =>
          (r.principalKind === 'all_users' || r.principalKind === 'authenticated') &&
          r.effect === 'allow',
      ),
    [rules],
  )
  const currentPublicPreset = useMemo(() => {
    if (allUsersAllowRules.length === 0) return 'none'
    const pk = allUsersAllowRules[0].presetKey
    if (pk && ['viewer', 'reader', 'editor'].includes(pk)) return pk
    const caps = allUsersAllowRules.flatMap((r) => r.capabilities ?? [])
    if (caps.includes('edit') || caps.includes('create')) return 'editor'
    if (caps.includes('download')) return 'reader'
    if (caps.includes('browse')) return 'viewer'
    return 'custom'
  }, [allUsersAllowRules])

  const quickPublicMut = useMutation({
    mutationFn: async (nextPreset: 'none' | 'viewer' | 'reader' | 'editor') => {
      if (!spaceId) return
      const existingAllUsers = rules.filter(
        (r) => r.principalKind === 'all_users' || r.principalKind === 'authenticated',
      )
      for (const r of existingAllUsers) {
        await adminAPI.deleteACLRule(spaceId, r.ruleId)
      }
      if (nextPreset !== 'none') {
        await adminAPI.createACLRule(spaceId, null, {
          principalKind: 'all_users',
          presetKey: nextPreset,
          inheritToChildren: true,
          note: 'Company-wide public space access',
        })
      }
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setPendingPublicPreset(null)
      void qc.invalidateQueries({ queryKey: ['target-acl', spaceId, ''] })
      void qc.invalidateQueries({ queryKey: ['admin-spaces'] })
      void qc.invalidateQueries({ queryKey: ['admin-space-governance-summary'] })
    },
    onError: (err, nextPreset) =>
      handleAclMutationError(err, () => quickPublicMut.mutate(nextPreset)),
  })

  const effectivePresetKey = useMemo(() => {
    if (presets.length === 0) return presetKey
    if (presets.some((p) => p.key === presetKey)) return presetKey
    return (
      presets.find((p) => p.key === 'viewer')?.key ??
      presets.find((p) => p.key === 'reader')?.key ??
      presets[0].key
    )
  }, [presets, presetKey])

  const denyConflict = useMemo(
    () =>
      hasBroadExplicitDenyConflict({
        principalKind,
        ruleMode,
        presetKey: effectivePresetKey,
        effect,
        presets,
        existingRules: rules,
      }),
    [principalKind, ruleMode, effectivePresetKey, effect, presets, rules],
  )

  const addRuleMut = useMutation({
    mutationFn: () =>
      adminAPI.createACLRule(spaceId, null, {
        principalKind,
        principalId: principalKind === 'all_users' ? undefined : principalId,
        ...(principalKind === 'team'
          ? { includeSubteams: teamIncludeSubteams, teamRoleScope }
          : {}),
        inheritToChildren: true,
        expiresAt: expiresAt ? new Date(expiresAt).toISOString() : undefined,
        note: note.trim() || undefined,
        ...(ruleMode === 'preset'
          ? { presetKey: effectivePresetKey }
          : { effect, capabilities: customCaps }),
      }),
    onSuccess: () => {
      toast.success(t('common.success'))
      setPrincipalId('')
      setPrincipalLabel('')
      setNote('')
      setExpiresAt('')
      void qc.invalidateQueries({ queryKey: ['target-acl', spaceId, ''] })
      void qc.invalidateQueries({ queryKey: ['admin-user-acl-audit'] })
    },
    onError: (err) => handleAclMutationError(err, () => addRuleMut.mutate()),
  })

  const handleConfirmDelete = async () => {
    if (!deleteTarget || !spaceId) return
    setDeleting(true)
    try {
      await adminAPI.deleteACLRule(spaceId, deleteTarget.ruleId)
      toast.success(t('common.success'))
      setDeleteTarget(null)
      void qc.invalidateQueries({ queryKey: ['target-acl', spaceId, ''] })
    } catch (err) {
      handleAclMutationError(err, () => void handleConfirmDelete())
    } finally {
      setDeleting(false)
    }
  }

  const handleRunExplain = async () => {
    if (!spaceId) return
    setExplaining(true)
    try {
      const res = await adminAPI.explainACL(spaceId, null, explainUserId || undefined)
      setExplainRes(res)
    } catch (err) {
      handleAclMutationError(err, () => void handleConfirmDelete())
    } finally {
      setExplaining(false)
    }
  }

  const canSubmit =
    Boolean(spaceId) &&
    (principalKind === 'all_users' || Boolean(principalId)) &&
    (ruleMode === 'preset' ? Boolean(effectivePresetKey) : customCaps.length > 0)

  return (
    <>
      <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
        <SheetContent
          className='flex w-full flex-col gap-0 overflow-y-auto p-0 sm:max-w-2xl'
          data-testid='space-access-drawer'
        >
          <SheetHeader className='border-b px-6 py-4'>
            <div className='flex flex-wrap items-start justify-between gap-2 pr-6'>
              <div className='space-y-1'>
                <SheetTitle className='flex items-center gap-2 text-base'>
                  <Shield className='size-4 text-primary' />
                  <span>{t('spaces.access.title', { name: space?.name ?? '' })}</span>
                </SheetTitle>
                <SheetDescription className='text-xs'>
                  {t('spaces.access.subtitle')}
                </SheetDescription>
              </div>
              {spaceId && (
                <Button asChild size='sm' variant='outline' className='h-7 gap-1 text-xs'>
                  <Link
                    to='/acl'
                    search={{ spaceId }}
                    data-testid='space-access-open-advanced-acl'
                  >
                    <span>{t('spaces.access.openAdvancedAcl')}</span>
                    <ExternalLink className='size-3' />
                  </Link>
                </Button>
              )}
            </div>
          </SheetHeader>

          <div className='space-y-5 p-6'>
            {/* Governance ownership banner */}
            {space && (
              <div className='space-y-2.5'>
                <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/25 px-3.5 py-2.5 text-xs'>
                  <div className='flex items-start gap-2'>
                    <Building2 className='mt-0.5 size-4 shrink-0 text-primary' />
                    <div className='space-y-1'>
                      {space.ownerTeamId || (space.coOwnerTeamIds?.length ?? 0) > 0 ? (
                        <>
                          <div>
                            {space.ownerTeamId
                              ? t('spaces.access.deptOwnedHint', {
                                  team: space.ownerTeamName || space.ownerTeamId,
                                })
                              : t('spaces.access.coGovernedHint', {
                                  teams: (
                                    space.coOwnerTeamNames ??
                                    space.coOwnerTeamIds ??
                                    []
                                  ).join('、'),
                                })}
                          </div>
                          {space.ownerTeamId && (space.coOwnerTeamIds?.length ?? 0) > 0 && (
                            <div className='text-[11px] text-muted-foreground'>
                              {t('spaces.access.coOwnerTeamsList', {
                                teams: (
                                  space.coOwnerTeamNames ??
                                  space.coOwnerTeamIds ??
                                  []
                                ).join('、'),
                              })}
                            </div>
                          )}
                          <Dialog open={stepUpOpen} onOpenChange={setStepUpOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('acl.stepUp.title')}</DialogTitle>
            <DialogDescription>{t('acl.stepUp.description')}</DialogDescription>
          </DialogHeader>
          <form onSubmit={(e) => void handleVerifyStepUp(e)} className='space-y-3'>
            <div className='flex gap-1.5'>
              {(['totp', 'email'] as const).map((m) => (
                <Button
                  key={m}
                  type='button'
                  size='sm'
                  variant={stepUpMethod === m ? 'default' : 'outline'}
                  className='h-7 flex-1 text-xs'
                  onClick={() => setStepUpMethod(m)}
                >
                  {t(`acl.stepUp.method.${m}`, { defaultValue: m })}
                </Button>
              ))}
            </div>
            {stepUpMethod === 'email' && (
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={sendingStepUpEmail}
                onClick={() => void handleSendStepUpEmail()}
              >
                {t('acl.stepUp.sendEmail')}
              </Button>
            )}
            <Input
              value={stepUpCode}
              onChange={(e) => setStepUpCode(e.target.value)}
              placeholder={t('acl.stepUp.codePlaceholder')}
              autoFocus
            />
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setStepUpOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type='submit' disabled={verifyingStepUp || !stepUpCode.trim()}>
                {verifyingStepUp ? t('common.saving') : t('acl.stepUp.verifyBtn')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
                      ) : (
                        <span>{t('spaces.access.sharedCoGovernedHint')}</span>
                      )}
                    </div>
                  </div>
                  <Badge variant='outline' className='font-mono text-[10px]'>
                    /{space.slug}
                  </Badge>
                </div>

                {space.governanceHealth && space.governanceHealth.status !== 'healthy' && (
                  <div
                    className={`flex items-start gap-2 rounded-lg border px-3.5 py-2.5 text-xs ${
                      space.governanceHealth.status === 'orphan'
                        ? 'border-destructive/40 bg-destructive/10 text-destructive'
                        : 'border-amber-500/40 bg-amber-500/10 text-amber-900 dark:text-amber-200'
                    }`}
                    data-testid='space-access-health-alert'
                  >
                    <AlertTriangle className='mt-0.5 size-4 shrink-0' />
                    <div className='space-y-1'>
                      <div className='font-medium'>
                        {space.governanceHealth.status === 'orphan'
                          ? t('spaces.health.orphanBannerTitle')
                          : t('spaces.health.warningBannerTitle')}
                      </div>
                      <div className='flex flex-wrap gap-1'>
                        {space.governanceHealth.issues.map((issue) => (
                          <Badge key={issue} variant='outline' className='text-[10px]'>
                            {t(`spaces.health.issues.${issue}`, { defaultValue: issue })}
                          </Badge>
                        ))}
                      </div>
                    </div>
                  </div>
                )}

                {/* Quick company-wide public access toggle (projects directly to all_users ACL) */}
                <div
                  className='flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card px-3.5 py-2.5 text-xs'
                  data-testid='space-access-public-bar'
                >
                  <div className='flex items-center gap-2'>
                    <Globe className='size-4 shrink-0 text-primary' />
                    <div>
                      <div className='font-medium'>{t('spaces.access.quickPublicTitle')}</div>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('spaces.access.quickPublicDesc')}
                      </div>
                    </div>
                  </div>
                  <select
                    value={currentPublicPreset === 'custom' ? 'viewer' : currentPublicPreset}
                    disabled={!canWriteAcl || quickPublicMut.isPending || aclQ.isLoading}
                    onChange={(e) => {
                      const next = e.target.value as 'none' | 'viewer' | 'reader' | 'editor'
                      if (next === currentPublicPreset) return
                      setPendingPublicPreset(next)
                    }}
                    className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
                    data-testid='space-access-quick-public-select'
                  >
                    <option value='none'>{t('spaces.publicAccess.none')}</option>
                    <option value='viewer'>{t('spaces.publicAccess.viewer')}</option>
                    <option value='reader'>{t('spaces.publicAccess.reader')}</option>
                    <option value='editor'>{t('spaces.publicAccess.editor')}</option>
                  </select>
                </div>
              </div>
            )}

            {/* Quick OpenCloud-style Add Access form */}
            {canWriteAcl && (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                if (!canSubmit) return
                addRuleMut.mutate()
              }}
              className='space-y-3 rounded-lg border bg-card p-4'
              data-testid='space-access-add-form'
            >
              <div className='text-xs font-semibold text-foreground'>
                {t('spaces.access.addTitle')}
              </div>

              <div className='grid gap-2.5 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-[11px] text-muted-foreground'>
                    {t('spaces.access.subjectType')}
                  </Label>
                  <select
                    value={principalKind}
                    onChange={(e) => {
                      setPrincipalKind(e.target.value as adminAPI.ACLPrincipalKind)
                      setPrincipalId('')
                      setPrincipalLabel('')
                    }}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs'
                    data-testid='space-access-principal-kind'
                  >
                    <option value='team'>{t('acl.principalKinds.team')}</option>
                    <option value='user'>{t('acl.principalKinds.user')}</option>
                    <option value='role'>{t('acl.principalKinds.role')}</option>
                    <option value='all_users'>{t('acl.principalKinds.all_users')}</option>
                  </select>
                </div>

                {principalKind !== 'all_users' && (
                  <div className='space-y-1'>
                    <Label className='text-[11px] text-muted-foreground'>
                      {principalKind === 'team'
                        ? t('acl.selectTeam')
                        : principalKind === 'role'
                          ? t('acl.principalKinds.role')
                          : t('teams.selectUser')}
                    </Label>
                    {principalKind === 'user' && (
                      <RemoteEntityCombobox
                        queryKeyPrefix='space-access-users'
                        fetchPage={fetchAdminUserOptions}
                        value={principalId}
                        selectedLabel={principalLabel}
                        placeholder={t('teams.selectUser')}
                        searchPlaceholder={t('combobox.searchUsers')}
                        testId='space-access-principal-user'
                        onChange={(val, opt) => {
                          setPrincipalId(val)
                          setPrincipalLabel(opt?.label ?? '')
                        }}
                      />
                    )}
                    {principalKind === 'team' && (
                      <RemoteEntityCombobox
                        queryKeyPrefix='space-access-teams'
                        fetchPage={fetchAdminTeamOptions}
                        value={principalId}
                        selectedLabel={principalLabel}
                        placeholder={t('acl.selectTeam')}
                        searchPlaceholder={t('combobox.searchTeams')}
                        testId='space-access-principal-team'
                        onChange={(val, opt) => {
                          setPrincipalId(val)
                          setPrincipalLabel(opt?.label ?? '')
                        }}
                      />
                    )}
                    {principalKind === 'role' && (
                      <select
                        value={principalId}
                        onChange={(e) => setPrincipalId(e.target.value)}
                        className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs'
                        data-testid='space-access-principal-role'
                      >
                        <option value=''>{t('acl.selectRole')}</option>
                        {(rolesQ.data ?? []).map((role) => (
                          <option key={role.roleId} value={role.name}>
                            {role.name}
                            {role.description ? ` — ${role.description}` : ''}
                          </option>
                        ))}
                      </select>
                    )}
                  </div>
                )}
              </div>

              {principalKind === 'team' && (
                <div className='space-y-2 rounded-md border bg-muted/20 p-2.5 text-xs'>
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
                        data-testid='space-access-team-role-scope'
                      >
                        <option value='any'>{t('acl.teamRoleScopes.any')}</option>
                        <option value='manager_and_above'>
                          {t('acl.teamRoleScopes.manager_and_above')}
                        </option>
                        <option value='owner_only'>{t('acl.teamRoleScopes.owner_only')}</option>
                      </select>
                    </div>
                    <div className='flex items-center justify-between gap-2 pt-3 sm:pt-5'>
                      <span className='text-[11px] text-muted-foreground'>
                        {t('acl.includeSubteamsLabel')}
                      </span>
                      <Switch
                        checked={teamIncludeSubteams}
                        onCheckedChange={setTeamIncludeSubteams}
                        data-testid='space-access-include-subteams'
                      />
                    </div>
                  </div>
                  <p className='text-[11px] text-muted-foreground' data-testid='space-access-team-scope-preview'>
                    {describeTeamScopeSummary(
                      t,
                      principalLabel,
                      teamIncludeSubteams,
                      teamRoleScope,
                    )}
                  </p>
                </div>
              )}

              {/* Permission level picker */}
              <div className='space-y-1.5'>
                <Label className='text-[11px] text-muted-foreground'>
                  {t('spaces.access.permissionLevel')}
                </Label>
                {ruleMode === 'preset' ? (
                  <select
                    value={effectivePresetKey}
                    onChange={(e) => setPresetKey(e.target.value)}
                    className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-xs'
                    data-testid='space-access-preset-select'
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
                  <div className='space-y-2 rounded-md border bg-muted/15 p-2.5'>
                    <div className='flex flex-wrap gap-4 text-xs'>
                      <label className='flex cursor-pointer items-center gap-1'>
                        <input
                          type='radio'
                          checked={effect === 'allow'}
                          onChange={() => setEffect('allow')}
                        />
                        <span>{t('acl.effects.allowOption')}</span>
                      </label>
                      <label className='flex cursor-pointer items-center gap-1 text-destructive'>
                        <input
                          type='radio'
                          checked={effect === 'deny'}
                          onChange={() => setEffect('deny')}
                        />
                        <span>{t('acl.effects.denyOption')}</span>
                      </label>
                    </div>
                    <div className='grid grid-cols-2 gap-1.5'>
                      {adminAPI.ALL_CAPABILITIES.map((cap) => (
                        <label
                          key={cap}
                          className='flex cursor-pointer items-center gap-1.5 rounded border bg-background px-2 py-1 text-[11px]'
                        >
                          <input
                            type='checkbox'
                            checked={customCaps.includes(cap)}
                            onChange={() =>
                              setCustomCaps((prev) =>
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
              </div>

              {denyConflict && (
                <div
                  className='flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2.5 text-[11px] text-amber-900 dark:text-amber-200'
                  data-testid='space-access-deny-conflict-warning'
                >
                  <AlertTriangle className='mt-0.5 size-3.5 shrink-0 text-amber-600 dark:text-amber-400' />
                  <span>{t('acl.broadDenyConflictWarning')}</span>
                </div>
              )}

              {/* Collapsible low-frequency options */}
              <div className='flex flex-wrap items-center justify-between gap-2 pt-1'>
                <button
                  type='button'
                  className='inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground'
                  onClick={() => setShowAdvanced((v) => !v)}
                >
                  {showAdvanced ? (
                    <ChevronUp className='size-3.5' />
                  ) : (
                    <ChevronDown className='size-3.5' />
                  )}
                  <span>{t('spaces.access.advancedOptions')}</span>
                </button>
                <Button
                  type='submit'
                  size='sm'
                  disabled={!canSubmit || addRuleMut.isPending}
                  className='gap-1'
                  data-testid='space-access-add-submit'
                >
                  <Plus className='size-3.5' />
                  <span>{t('spaces.access.grantBtn')}</span>
                </Button>
              </div>

              {showAdvanced && (
                <div className='space-y-2.5 border-t pt-3'>
                  <div className='flex gap-2'>
                    <Button
                      type='button'
                      size='sm'
                      variant={ruleMode === 'preset' ? 'default' : 'outline'}
                      className='h-7 text-xs'
                      onClick={() => setRuleMode('preset')}
                    >
                      {t('acl.modePreset')}
                    </Button>
                    <Button
                      type='button'
                      size='sm'
                      variant={ruleMode === 'custom' ? 'default' : 'outline'}
                      className='h-7 text-xs'
                      onClick={() => setRuleMode('custom')}
                    >
                      {t('acl.modeCustom')}
                    </Button>
                  </div>
                  <div className='grid gap-2.5 sm:grid-cols-2'>
                    <div className='space-y-1'>
                      <Label className='text-[11px] text-muted-foreground'>
                        {t('acl.noteLabel')}
                      </Label>
                      <Input
                        value={note}
                        onChange={(e) => setNote(e.target.value)}
                        placeholder={t('acl.notePlaceholder')}
                        className='h-8 text-xs'
                      />
                    </div>
                    <div className='space-y-1'>
                      <Label className='text-[11px] text-muted-foreground'>
                        {t('acl.expiresLabel')}
                      </Label>
                      <Input
                        type='datetime-local'
                        value={expiresAt}
                        onChange={(e) => setExpiresAt(e.target.value)}
                        className='h-8 text-xs'
                      />
                    </div>
                  </div>
                </div>
              )}
            </form>
            )}

            {/* Current rules list */}
            <div className='space-y-2.5'>
              <div className='flex items-center justify-between'>
                <h3 className='text-xs font-semibold text-foreground'>
                  {t('spaces.access.currentRulesTitle', { count: rules.length })}
                </h3>
                <span className='text-[11px] text-muted-foreground'>
                  {t('spaces.access.defaultDenyHint')}
                </span>
              </div>

              {aclQ.isLoading ? (
                <div className='rounded-lg border p-6 text-center text-xs text-muted-foreground'>
                  {t('common.loading')}
                </div>
              ) : rules.length === 0 ? (
                <div className='rounded-lg border border-dashed p-6 text-center text-xs text-muted-foreground'>
                  {t('spaces.access.emptyRules')}
                </div>
              ) : (
                <div className='space-y-2' data-testid='space-access-rules-list'>
                  {rules.map((r) => (
                    <div
                      key={r.ruleId}
                      className='flex items-start justify-between gap-3 rounded-lg border bg-card px-3.5 py-2.5 text-xs'
                      data-testid={`space-access-rule-${r.ruleId}`}
                    >
                      <div className='min-w-0 space-y-1'>
                        <div className='flex flex-wrap items-center gap-1.5'>
                          {principalIcon(r.principalKind)}
                          <span className='font-medium text-foreground'>
                            {resolvePrincipalDisplay(
                              t,
                              r.principalKind,
                              r.principalId,
                              [],
                              [],
                              { name: r.principalName, subtitle: r.principalSubtitle },
                            )}
                          </span>
                          <Badge
                            variant={r.effect === 'deny' ? 'destructive' : 'secondary'}
                            className='h-4 px-1.5 text-[10px]'
                          >
                            {effectLabel(t, r.effect)}
                          </Badge>
                          {r.presetKey && (
                            <Badge variant='outline' className='h-4 px-1.5 text-[10px]'>
                              {presetKeyLabel(t, r.presetKey, presets)}
                            </Badge>
                          )}
                          {r.principalKind === 'team' &&
                            r.teamRoleScope &&
                            r.teamRoleScope !== 'any' && (
                              <Badge variant='outline' className='h-4 px-1.5 text-[10px]'>
                                {teamRoleScopeLabel(t, r.teamRoleScope)}
                              </Badge>
                            )}
                          {r.principalKind === 'team' && r.includeSubteams === false && (
                            <Badge variant='outline' className='h-4 px-1.5 text-[10px]'>
                              {t('acl.directMembersOnlyBadge')}
                            </Badge>
                          )}
                        </div>
                        <div className='flex flex-wrap gap-1'>
                          {r.capabilities.map((cap) => (
                            <span
                              key={cap}
                              className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'
                            >
                              {capabilityLabel(t, cap)}
                            </span>
                          ))}
                        </div>
                        {r.note && (
                          <p className='text-[11px] text-muted-foreground'>{r.note}</p>
                        )}
                      </div>
                      {canWriteAcl && (
                        <Button
                          type='button'
                          size='icon'
                          variant='ghost'
                          className='size-7 shrink-0 text-muted-foreground hover:text-destructive'
                          onClick={() => setDeleteTarget(r)}
                          aria-label={t('common.delete')}
                          data-testid={`space-access-delete-${r.ruleId}`}
                        >
                          <Trash2 className='size-3.5' />
                        </Button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>

            {/* Inline 5-second Explain checker */}
            <div className='rounded-lg border bg-muted/15 p-3.5'>
              <button
                type='button'
                className='flex w-full items-center justify-between text-xs font-semibold text-foreground'
                onClick={() => setExplainOpen((v) => !v)}
                data-testid='space-access-explain-toggle'
              >
                <span className='flex items-center gap-1.5'>
                  <SearchCheck className='size-4 text-primary' />
                  <span>{t('spaces.access.quickExplainTitle')}</span>
                </span>
                {explainOpen ? (
                  <ChevronUp className='size-4 text-muted-foreground' />
                ) : (
                  <ChevronDown className='size-4 text-muted-foreground' />
                )}
              </button>

              {explainOpen && (
                <div className='mt-3 space-y-3'>
                  <div className='flex flex-wrap items-center gap-2'>
                    <div className='min-w-[200px] flex-1'>
                      <RemoteEntityCombobox
                        queryKeyPrefix='space-access-explain-users'
                        fetchPage={fetchAdminUserOptions}
                        value={explainUserId}
                        selectedLabel={explainUserLabel}
                        placeholder={t('acl.explainCurrentAdmin')}
                        searchPlaceholder={t('combobox.searchUsers')}
                        testId='space-access-explain-user'
                        onChange={(val, opt) => {
                          setExplainUserId(val)
                          setExplainUserLabel(opt?.label ?? '')
                        }}
                      />
                    </div>
                    <Button
                      type='button'
                      size='sm'
                      variant='secondary'
                      disabled={explaining}
                      onClick={() => void handleRunExplain()}
                      data-testid='space-access-explain-run'
                    >
                      <ShieldCheck className='mr-1 size-3.5' />
                      {t('acl.explainRun')}
                    </Button>
                  </div>

                  {explainRes && (
                    <div
                      className='space-y-2 rounded-md border bg-background p-3 text-xs'
                      data-testid='space-access-explain-result'
                    >
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <span className='font-medium'>{t('acl.explainEffectiveCaps')}</span>
                        {explainRes.superAdminOverride && (
                          <Badge variant='secondary' className='text-[10px]'>
                            {t('acl.explainSuperAdminOverride')}
                          </Badge>
                        )}
                        {explainRes.ownerTeamImplicitManage && (
                          <Badge variant='secondary' className='text-[10px]'>
                            {t('acl.explainOwnerTeamImplicit')}
                          </Badge>
                        )}
                      </div>
                      {explainRes.effective.length === 0 ? (
                        <p className='text-muted-foreground'>{t('acl.explainNoAccess')}</p>
                      ) : (
                        <div className='flex flex-wrap gap-1'>
                          {explainRes.effective.map((cap) => (
                            <Badge key={cap} variant='outline' className='text-[10px]'>
                              {capabilityLabel(t, cap)}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              )}
            </div>
          </div>
        </SheetContent>
      </Sheet>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(next) => !next && setDeleteTarget(null)}
        title={t('acl.deleteRuleConfirmTitle')}
        desc={t('acl.deleteRuleConfirmDesc', {
          principal: deleteTarget
            ? resolvePrincipalDisplay(
                t,
                deleteTarget.principalKind,
                deleteTarget.principalId,
                [],
                [],
                { name: deleteTarget.principalName, subtitle: deleteTarget.principalSubtitle },
              )
            : '',
          effect: deleteTarget ? effectLabel(t, deleteTarget.effect) : '',
        })}
        destructive
        isLoading={deleting}
        handleConfirm={() => void handleConfirmDelete()}
      />

      <ConfirmDialog
        open={pendingPublicPreset !== null}
        onOpenChange={(next) => !next && setPendingPublicPreset(null)}
        title={t('spaces.access.quickPublicConfirmTitle')}
        desc={t('spaces.access.quickPublicConfirmDesc', {
          name: space?.name ?? '',
          level: pendingPublicPreset
            ? t(`spaces.publicAccess.${pendingPublicPreset}`, {
                defaultValue: pendingPublicPreset,
              })
            : '',
        })}
        destructive={pendingPublicPreset === 'editor'}
        isLoading={quickPublicMut.isPending}
        handleConfirm={() => {
          if (pendingPublicPreset !== null) {
            quickPublicMut.mutate(pendingPublicPreset)
          }
        }}
      />
      <Dialog open={stepUpOpen} onOpenChange={setStepUpOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('acl.stepUp.title')}</DialogTitle>
            <DialogDescription>{t('acl.stepUp.description')}</DialogDescription>
          </DialogHeader>
          <form onSubmit={(e) => void handleVerifyStepUp(e)} className='space-y-3'>
            <div className='flex gap-1.5'>
              {(['totp', 'email'] as const).map((m) => (
                <Button
                  key={m}
                  type='button'
                  size='sm'
                  variant={stepUpMethod === m ? 'default' : 'outline'}
                  className='h-7 flex-1 text-xs'
                  onClick={() => setStepUpMethod(m)}
                >
                  {t(`acl.stepUp.method.${m}`, { defaultValue: m })}
                </Button>
              ))}
            </div>
            {stepUpMethod === 'email' && (
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={sendingStepUpEmail}
                onClick={() => void handleSendStepUpEmail()}
              >
                {t('acl.stepUp.sendEmail')}
              </Button>
            )}
            <Input
              value={stepUpCode}
              onChange={(e) => setStepUpCode(e.target.value)}
              placeholder={t('acl.stepUp.codePlaceholder')}
              autoFocus
            />
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setStepUpOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type='submit' disabled={verifyingStepUp || !stepUpCode.trim()}>
                {verifyingStepUp ? t('common.saving') : t('acl.stepUp.verifyBtn')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
