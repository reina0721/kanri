import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Shield, ShieldAlert, ShieldBan, Trash2, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminTeamOptions } from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { useAuthStore } from '@/stores/auth-store'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

const SCOPE_OPTIONS: adminAPI.RbacScopeKind[] = ['global', 'team', 'managed_teams', 'subordinates']
const TEAM_ROLES = ['owner', 'manager', 'member'] as const

interface TeamRbacTabProps {
  team: adminAPI.Team
}

export function TeamRbacTab({ team }: TeamRbacTabProps) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const bearer = useAuthStore((s) => s.bearerToken)
  const canWriteRbac = useAuthStore((s) => s.hasPermission('admin.rbac.users.write'))
  const canWriteTeams = useAuthStore((s) => s.hasPermission('admin.teams.write'))

  const rbacCfgQ = useQuery({
    queryKey: ['rc-namespace', 'security.rbac'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('security.rbac'),
    enabled: canWriteRbac,
    retry: false,
  })
  const requireElevatedBearer = Boolean(
    rbacCfgQ.data?.values?.requireElevatedBearerForRbacMutations,
  )

  const [bindOpen, setBindOpen] = useState(false)
  const [selectedRoleId, setSelectedRoleId] = useState('')
  const [includeSubteams, setIncludeSubteams] = useState(true)
  const [memberRoles, setMemberRoles] = useState<string[]>([])
  const [scopeKind, setScopeKind] = useState<adminAPI.RbacScopeKind>('global')
  const [scopeTeamId, setScopeTeamId] = useState('')
  const [scopeTeamLabel, setScopeTeamLabel] = useState('')
  const [expiresAt, setExpiresAt] = useState('')
  const [note, setNote] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<adminAPI.TeamRoleBinding | null>(null)

  // Org SCP ceiling state (null means sync directly from team prop)
  const [scpOverride, setScpOverride] = useState<string[] | null>(null)
  const [scpDraft, setScpDraft] = useState('')
  const scpPatterns = scpOverride ?? team.deniedRbacPermissions ?? []

  const teamRolesQ = useQuery({
    queryKey: ['team-effective-roles', team.teamId],
    queryFn: () => adminAPI.getTeamEffectiveRoles(team.teamId),
  })

  const rolesListQ = useQuery({
    queryKey: ['rbac-roles-all-picker'],
    queryFn: () => adminAPI.listRbacRoles(),
    enabled: bindOpen,
  })

  const createBindingMut = useMutation({
    mutationFn: () =>
      adminAPI.createRbacTeamBinding(
        {
          teamId: team.teamId,
          roleId: selectedRoleId,
          includeSubteams,
          memberRoles,
          scopeKind,
          scopeTeamId: scopeKind === 'team' ? scopeTeamId || team.teamId : undefined,
          expiresAt: expiresAt ? new Date(expiresAt).toISOString() : undefined,
          note: note.trim() || undefined,
        },
        bearer || undefined,
      ),
    onSuccess: () => {
      toast.success(t('common.success'))
      setBindOpen(false)
      setSelectedRoleId('')
      setMemberRoles([])
      setScopeKind('global')
      setScopeTeamId('')
      setScopeTeamLabel('')
      setExpiresAt('')
      setNote('')
      void qc.invalidateQueries({ queryKey: ['team-effective-roles', team.teamId] })
      void qc.invalidateQueries({ queryKey: ['rbac-team-bindings'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteBindingMut = useMutation({
    mutationFn: (bindingId: string) =>
      adminAPI.deleteRbacTeamBinding(bindingId, bearer || undefined),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteTarget(null)
      void qc.invalidateQueries({ queryKey: ['team-effective-roles', team.teamId] })
      void qc.invalidateQueries({ queryKey: ['rbac-team-bindings'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const saveScpMut = useMutation({
    mutationFn: () =>
      adminAPI.updateTeam(team.teamId, {
        deniedRbacPermissions: scpPatterns,
      }),
    onSuccess: () => {
      toast.success(t('teams.scpSaved'))
      setScpOverride(null)
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const addScpPattern = () => {
    const trimmed = scpDraft.trim()
    if (!trimmed) return
    if (!scpPatterns.includes(trimmed)) {
      setScpOverride([...scpPatterns, trimmed])
    }
    setScpDraft('')
  }

  const toggleMemberRole = (r: string) => {
    setMemberRoles((prev) => (prev.includes(r) ? prev.filter((x) => x !== r) : [...prev, r]))
  }

  const data = teamRolesQ.data
  const directBindings = data?.directBindings ?? []
  const inheritedBindings = data?.inheritedBindings ?? []

  return (
    <div className='space-y-5'>
      {canWriteRbac && requireElevatedBearer && (
        <ElevatedBearerBar description={t('rbac.elevatedBearerHint')} />
      )}
      {data?.roleBoundProtected && (
        <div
          className='flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-900 dark:text-amber-200'
          data-testid='team-role-bound-banner'
        >
          <ShieldAlert className='mt-0.5 size-4 shrink-0' />
          <div>
            <div className='font-semibold'>{t('teams.roleBoundProtectedBadge')}</div>
            <p className='mt-0.5 opacity-90'>{t('teams.roleBoundProtectedHint')}</p>
          </div>
        </div>
      )}

      {/* Direct Bindings */}
      <div className='space-y-2.5'>
        <div className='flex items-center justify-between gap-2'>
          <h3 className='text-sm font-semibold'>{t('teams.directBindingsTitle')}</h3>
          {canWriteRbac && (
            <Button
              size='sm'
              onClick={() => setBindOpen(true)}
              className='h-8 gap-1.5 text-xs'
              data-testid='team-bind-role-btn'
            >
              <Plus className='size-3.5' />
              {t('teams.bindRoleBtn')}
            </Button>
          )}
        </div>

        {teamRolesQ.isLoading ? (
          <p className='py-4 text-center text-xs text-muted-foreground'>{t('common.loading')}</p>
        ) : directBindings.length === 0 ? (
          <p className='rounded-md border border-dashed py-6 text-center text-xs text-muted-foreground'>
            {t('teams.noDirectBindings')}
          </p>
        ) : (
          <div className='space-y-2'>
            {directBindings.map((b) => (
              <div
                key={b.bindingId}
                className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2.5 text-xs'
              >
                <div className='space-y-1'>
                  <div className='flex flex-wrap items-center gap-1.5'>
                    <Shield className='size-3.5 text-primary' />
                    <span className='font-semibold'>{b.roleName}</span>
                    <Badge variant='secondary' className='text-[10px]'>
                      {t(`rbac.scopes.${b.scopeKind}`)}
                    </Badge>
                    {b.includeSubteams && (
                      <Badge variant='outline' className='text-[10px]'>
                        {t('rbac.bindingIncludeSubteams')}
                      </Badge>
                    )}
                    {b.memberRoles.length > 0 ? (
                      b.memberRoles.map((mr) => (
                        <Badge key={mr} variant='outline' className='text-[10px]'>
                          {t(`teams.memberRoles.${mr}`)}
                        </Badge>
                      ))
                    ) : (
                      <Badge variant='outline' className='text-[10px]'>
                        {t('rbac.bindingAllMembers')}
                      </Badge>
                    )}
                  </div>
                  <div className='flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground'>
                    <span>
                      {b.expiresAt
                        ? `${t('users.detail.roleExpiry')}: ${formatTimestamp(b.expiresAt, i18n.language)}`
                        : t('rbac.bindingNoExpiry')}
                    </span>
                    {b.note && <span>· {b.note}</span>}
                  </div>
                </div>
                {canWriteRbac && (
                  <Button
                    size='icon'
                    variant='ghost'
                    className='h-7 w-7 text-destructive'
                    onClick={() => setDeleteTarget(b)}
                    aria-label={t('common.delete')}
                    title={t('common.delete')}
                    data-testid={`team-unbind-role-${b.roleName}`}
                  >
                    <Trash2 className='size-3.5' />
                  </Button>
                )}
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Inherited Bindings */}
      <div className='space-y-2'>
        <h3 className='text-sm font-semibold'>{t('teams.inheritedBindingsTitle')}</h3>
        {inheritedBindings.length === 0 ? (
          <p className='text-xs text-muted-foreground'>{t('teams.noInheritedBindings')}</p>
        ) : (
          <div className='space-y-1.5'>
            {inheritedBindings.map((b) => (
              <div
                key={b.bindingId}
                className='flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3 py-2 text-xs'
              >
                <div className='flex flex-wrap items-center gap-1.5'>
                  <Shield className='size-3.5 text-muted-foreground' />
                  <span className='font-medium'>{b.roleName}</span>
                  <Badge variant='outline' className='text-[10px]'>
                    {t('teams.fromTeam', { team: b.teamName || b.teamId })}
                  </Badge>
                  <Badge variant='secondary' className='text-[10px]'>
                    {t(`rbac.scopes.${b.scopeKind}`)}
                  </Badge>
                </div>
                <span className='text-[11px] text-muted-foreground'>
                  {b.memberRoles.length > 0
                    ? b.memberRoles.map((r) => t(`teams.memberRoles.${r}`)).join(', ')
                    : t('rbac.bindingAllMembers')}
                </span>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Org Safety Ceiling (SCP) */}
      <div className='space-y-2.5 rounded-lg border border-destructive/20 bg-destructive/5 p-3.5'>
        <div className='flex items-start justify-between gap-2'>
          <div>
            <div className='flex items-center gap-1.5 text-sm font-semibold'>
              <ShieldBan className='size-4 text-destructive' />
              <span>{t('teams.scpTitle')}</span>
            </div>
            <p className='mt-0.5 text-xs text-muted-foreground'>{t('teams.scpDesc')}</p>
          </div>
          {canWriteTeams && (
            <Button
              size='sm'
              variant='outline'
              className='h-8 shrink-0 text-xs'
              disabled={saveScpMut.isPending}
              onClick={() => saveScpMut.mutate()}
              data-testid='team-scp-save-btn'
            >
              {t('teams.scpSave')}
            </Button>
          )}
        </div>

        {canWriteTeams && (
          <>
            <div className='flex flex-wrap items-center gap-1.5'>
              <span className='text-[11px] text-muted-foreground'>{t('teams.scpQuickPresets')}:</span>
              {(['acl:download', 'acl:share', 'acl:delete', 'acl:*', 'admin.*'] as const).map((pat) => {
                const active = scpPatterns.includes(pat)
                return (
                  <Button
                    key={pat}
                    type='button'
                    size='sm'
                    variant={active ? 'destructive' : 'outline'}
                    className='h-6 px-2 font-mono text-[10px]'
                    onClick={() =>
                      setScpOverride(
                        active ? scpPatterns.filter((x) => x !== pat) : [...scpPatterns, pat],
                      )
                    }
                    data-testid={`team-scp-preset-${pat}`}
                  >
                    {active ? `− ${pat}` : `+ ${pat}`}
                  </Button>
                )
              })}
            </div>

            <div className='flex gap-2'>
              <Input
                value={scpDraft}
                onChange={(e) => setScpDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    addScpPattern()
                  }
                }}
                placeholder={t('teams.scpPlaceholder')}
                className='h-8 bg-background font-mono text-xs'
                data-testid='team-scp-input'
              />
              <Button
                type='button'
                size='sm'
                variant='secondary'
                className='h-8 shrink-0 text-xs'
                onClick={addScpPattern}
                data-testid='team-scp-add-btn'
              >
                {t('teams.scpAdd')}
              </Button>
            </div>
          </>
        )}

        {scpPatterns.length === 0 ? (
          <p className='text-xs text-muted-foreground'>{t('teams.scpEmpty')}</p>
        ) : (
          <div className='flex flex-wrap gap-1.5'>
            {scpPatterns.map((pat) => (
              <Badge key={pat} variant='destructive' className='gap-1 font-mono text-[11px]'>
                <span>{pat}</span>
                {canWriteTeams && (
                  <button
                    type='button'
                    className='rounded hover:bg-white/20'
                    onClick={() => setScpOverride(scpPatterns.filter((x) => x !== pat))}
                    aria-label={t('common.delete')}
                  >
                    <X className='size-3' />
                  </button>
                )}
              </Badge>
            ))}
          </div>
        )}
      </div>

      {/* Create Binding Dialog */}
      <Dialog open={bindOpen} onOpenChange={setBindOpen}>
        <DialogContent className='max-w-md'>
          <DialogHeader>
            <DialogTitle>
              {t('teams.bindRoleBtn')} · {team.name}
            </DialogTitle>
          </DialogHeader>
          <div className='space-y-4'>
            <div className='space-y-1.5'>
              <Label>{t('rbac.bindingRole')}</Label>
              <Select value={selectedRoleId} onValueChange={setSelectedRoleId}>
                <SelectTrigger data-testid='team-bind-role-select'>
                  <SelectValue placeholder={t('rbac.bindingRole')} />
                </SelectTrigger>
                <SelectContent>
                  {(rolesListQ.data ?? []).map((r) => (
                    <SelectItem key={r.roleId} value={r.roleId}>
                      {r.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className='flex items-center justify-between gap-2'>
              <Label htmlFor='bind-subteams'>{t('rbac.bindingIncludeSubteams')}</Label>
              <Switch
                id='bind-subteams'
                checked={includeSubteams}
                onCheckedChange={setIncludeSubteams}
              />
            </div>

            <div className='space-y-1.5'>
              <Label>{t('rbac.bindingMemberRoles')}</Label>
              <div className='flex flex-wrap gap-3 pt-1'>
                {TEAM_ROLES.map((mr) => (
                  <label key={mr} className='flex items-center gap-1.5 text-xs'>
                    <Checkbox
                      checked={memberRoles.includes(mr)}
                      onCheckedChange={() => toggleMemberRole(mr)}
                    />
                    <span>{t(`teams.memberRoles.${mr}`)}</span>
                  </label>
                ))}
              </div>
              <p className='text-[11px] text-muted-foreground'>{t('rbac.bindingAllMembers')}</p>
            </div>

            <div className='space-y-1.5'>
              <Label>{t('rbac.bindingScope')}</Label>
              <Select
                value={scopeKind}
                onValueChange={(v) => setScopeKind(v as adminAPI.RbacScopeKind)}
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {SCOPE_OPTIONS.map((sk) => (
                    <SelectItem key={sk} value={sk}>
                      {t(`rbac.scopes.${sk}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {scopeKind === 'team' && (
              <div className='space-y-1.5'>
                <Label>{t('rbac.bindingScopeTeam')}</Label>
                <RemoteEntityCombobox
                  queryKeyPrefix='binding-scope-team'
                  fetchPage={fetchAdminTeamOptions}
                  value={scopeTeamId || team.teamId}
                  selectedLabel={scopeTeamLabel || team.name}
                  placeholder={team.name}
                  searchPlaceholder={t('combobox.searchTeams')}
                  onChange={(val, opt) => {
                    setScopeTeamId(val)
                    setScopeTeamLabel(opt?.label ?? '')
                  }}
                />
              </div>
            )}

            <div className='space-y-1.5'>
              <Label>{t('rbac.bindingExpiresAt')}</Label>
              <Input
                type='datetime-local'
                value={expiresAt}
                onChange={(e) => setExpiresAt(e.target.value)}
              />
            </div>

            <div className='space-y-1.5'>
              <Label>{t('rbac.bindingNote')}</Label>
              <Input value={note} onChange={(e) => setNote(e.target.value)} maxLength={256} />
            </div>
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setBindOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              disabled={!selectedRoleId || createBindingMut.isPending}
              onClick={() => createBindingMut.mutate()}
              data-testid='team-bind-role-submit'
            >
              {t('common.save')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title={t('common.delete')}
        desc={t('rbac.deleteBindingConfirm', {
          team: team.name,
          role: deleteTarget?.roleName ?? '',
        })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        destructive
        isLoading={deleteBindingMut.isPending}
        handleConfirm={() => deleteTarget && deleteBindingMut.mutate(deleteTarget.bindingId)}
      />
    </div>
  )
}
