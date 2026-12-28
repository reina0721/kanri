import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Building2, ChevronLeft, ChevronRight, Pencil, Plus, Shield, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminTeamOptions } from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
import { QueryErrorBanner } from '@/components/query-error-state'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'

const SCOPE_OPTIONS: adminAPI.RbacScopeKind[] = ['global', 'team', 'managed_teams', 'subordinates']
const TEAM_ROLES = ['owner', 'manager', 'member'] as const

interface TeamBindingsTabProps {
  roles: adminAPI.RbacRole[]
}

export function TeamBindingsTab({ roles }: TeamBindingsTabProps) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const bearer = useAuthStore((s) => s.bearerToken)
  const canWrite = useAuthStore((s) => s.hasPermission('admin.rbac.users.write'))

  const [filterTeamId, setFilterTeamId] = useState('')
  const [filterTeamLabel, setFilterTeamLabel] = useState('')
  const [filterRoleId, setFilterRoleId] = useState('all')
  const [page, setPage] = useState(1)
  const pageSize = 20

  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<adminAPI.TeamRoleBinding | null>(null)
  const [teamId, setTeamId] = useState('')
  const [teamLabel, setTeamLabel] = useState('')
  const [roleId, setRoleId] = useState('')
  const [includeSubteams, setIncludeSubteams] = useState(true)
  const [memberRoles, setMemberRoles] = useState<string[]>([])
  const [scopeKind, setScopeKind] = useState<adminAPI.RbacScopeKind>('global')
  const [scopeTeamId, setScopeTeamId] = useState('')
  const [scopeTeamLabel, setScopeTeamLabel] = useState('')
  const [expiresAt, setExpiresAt] = useState('')
  const [clearExpiry, setClearExpiry] = useState(false)
  const [note, setNote] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<adminAPI.TeamRoleBinding | null>(null)

  const bindingsQ = useQuery({
    queryKey: ['rbac-team-bindings', filterTeamId, filterRoleId, page, pageSize],
    queryFn: () =>
      adminAPI.listRbacTeamBindingsPaged({
        teamId: filterTeamId || undefined,
        roleId: filterRoleId !== 'all' ? filterRoleId : undefined,
        page,
        pageSize,
      }),
  })

  const openCreate = () => {
    setEditing(null)
    setTeamId('')
    setTeamLabel('')
    setRoleId('')
    setIncludeSubteams(true)
    setMemberRoles([])
    setScopeKind('global')
    setScopeTeamId('')
    setScopeTeamLabel('')
    setExpiresAt('')
    setClearExpiry(false)
    setNote('')
    setDialogOpen(true)
  }

  const openEdit = (b: adminAPI.TeamRoleBinding) => {
    setEditing(b)
    setTeamId(b.teamId)
    setTeamLabel(b.teamName || b.teamId)
    setRoleId(b.roleId)
    setIncludeSubteams(b.includeSubteams)
    setMemberRoles([...(b.memberRoles ?? [])])
    setScopeKind(b.scopeKind)
    setScopeTeamId(b.scopeTeamId || '')
    setScopeTeamLabel(b.scopeTeamId || '')
    const toLocalDateTimeInput = (iso: string): string => {
      const d = new Date(iso)
      if (Number.isNaN(d.getTime())) return ''
      const pad = (n: number) => String(n).padStart(2, '0')
      return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
    }
    setExpiresAt(b.expiresAt ? toLocalDateTimeInput(b.expiresAt) : '')
    setClearExpiry(false)
    setNote(b.note || '')
    setDialogOpen(true)
  }

  const saveMut = useMutation({
    mutationFn: async () => {
      if (editing) {
        return adminAPI.updateRbacTeamBinding(
          editing.bindingId,
          {
            includeSubteams,
            memberRoles,
            scopeKind,
            scopeTeamId: scopeKind === 'team' ? scopeTeamId || editing.teamId : '',
            expiresAt: !clearExpiry && expiresAt ? new Date(expiresAt).toISOString() : undefined,
            clearExpiry,
            note: note.trim(),
          },
          bearer || undefined,
        )
      }
      return adminAPI.createRbacTeamBinding(
        {
          teamId,
          roleId,
          includeSubteams,
          memberRoles,
          scopeKind,
          scopeTeamId: scopeKind === 'team' ? scopeTeamId || teamId : undefined,
          expiresAt: expiresAt ? new Date(expiresAt).toISOString() : undefined,
          note: note.trim() || undefined,
        },
        bearer || undefined,
      )
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setDialogOpen(false)
      void qc.invalidateQueries({ queryKey: ['rbac-team-bindings'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
      void qc.invalidateQueries({ queryKey: ['team-effective-roles'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteMut = useMutation({
    mutationFn: (bindingId: string) =>
      adminAPI.deleteRbacTeamBinding(bindingId, bearer || undefined),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteTarget(null)
      void qc.invalidateQueries({ queryKey: ['rbac-team-bindings'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
      void qc.invalidateQueries({ queryKey: ['team-effective-roles'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const toggleMemberRole = (r: string) => {
    setMemberRoles((prev) => (prev.includes(r) ? prev.filter((x) => x !== r) : [...prev, r]))
  }

  const items = bindingsQ.data?.items ?? []
  const pageMeta = bindingsQ.data?.page

  return (
    <Card>
      <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3'>
        <div>
          <CardTitle className='text-base'>{t('rbac.bindingsTitle')}</CardTitle>
          <CardDescription className='text-xs'>{t('rbac.bindingsDesc')}</CardDescription>
        </div>
        {canWrite && (
          <Button
            size='sm'
            onClick={openCreate}
            className='gap-1.5'
            data-testid='rbac-create-binding-btn'
          >
            <Plus className='size-4' />
            <span>{t('rbac.createBindingBtn')}</span>
          </Button>
        )}
      </CardHeader>
      <CardContent className='space-y-4'>
        <div className='flex flex-wrap items-center gap-2'>
          <RemoteEntityCombobox
            queryKeyPrefix='rbac-bindings-filter-team'
            fetchPage={fetchAdminTeamOptions}
            value={filterTeamId}
            selectedLabel={filterTeamLabel}
            placeholder={t('rbac.bindingTeam')}
            searchPlaceholder={t('combobox.searchTeams')}
            clearable
            className='w-[240px]'
            onChange={(val, opt) => {
              setFilterTeamId(val)
              setFilterTeamLabel(opt?.label ?? '')
              setPage(1)
            }}
          />
          <Select
            value={filterRoleId}
            onValueChange={(v) => {
              setFilterRoleId(v)
              setPage(1)
            }}
          >
            <SelectTrigger className='w-[200px]'>
              <SelectValue placeholder={t('rbac.bindingRole')} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value='all'>{t('common.all')}</SelectItem>
              {roles.map((r) => (
                <SelectItem key={r.roleId} value={r.roleId}>
                  {r.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        {bindingsQ.isLoading ? (
          <p className='py-8 text-center text-xs text-muted-foreground'>{t('common.loading')}</p>
        ) : bindingsQ.isError ? (
          <QueryErrorBanner
            error={bindingsQ.error}
            onRetry={() => void bindingsQ.refetch()}
            isRetrying={bindingsQ.isFetching}
            testId='rbac-bindings-error'
          />
        ) : items.length === 0 ? (
          <p className='rounded-md border border-dashed py-10 text-center text-xs text-muted-foreground'>
            {t('common.empty')}
          </p>
        ) : (
          <div className='space-y-2'>
            {items.map((b) => (
              <div
                key={b.bindingId}
                className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3.5 py-2.5 text-xs'
                data-testid={`rbac-binding-row-${b.bindingId}`}
              >
                <div className='space-y-1'>
                  <div className='flex flex-wrap items-center gap-2'>
                    <span className='inline-flex items-center gap-1 font-medium'>
                      <Building2 className='size-3.5 text-muted-foreground' />
                      {b.teamName || b.teamId}
                    </span>
                    <span className='text-muted-foreground'>→</span>
                    <span className='inline-flex items-center gap-1 font-semibold text-primary'>
                      <Shield className='size-3.5' />
                      {b.roleName}
                    </span>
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
                {canWrite && (
                  <div className='flex items-center gap-1'>
                    <Button
                      size='icon'
                      variant='ghost'
                      className='h-7 w-7'
                      onClick={() => openEdit(b)}
                      aria-label={t('common.edit')}
                      title={t('common.edit')}
                    >
                      <Pencil className='size-3.5' />
                    </Button>
                    <Button
                      size='icon'
                      variant='ghost'
                      className='h-7 w-7 text-destructive'
                      onClick={() => setDeleteTarget(b)}
                      aria-label={t('common.delete')}
                      title={t('common.delete')}
                    >
                      <Trash2 className='size-3.5' />
                    </Button>
                  </div>
                )}
              </div>
            ))}
          </div>
        )}

        {pageMeta && pageMeta.total > pageSize && (
          <div className='flex items-center justify-between border-t pt-3 text-xs text-muted-foreground'>
            <span>
              {t('common.paginationSummary', {
                page: pageMeta.page,
                totalPages: Math.max(1, Math.ceil(pageMeta.total / pageMeta.pageSize)),
                total: pageMeta.total,
              })}
            </span>
            <div className='flex items-center gap-1'>
              <Button
                size='icon'
                variant='outline'
                className='h-7 w-7'
                aria-label={t('common.prevPage')}
                title={t('common.prevPage')}
                disabled={page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                <ChevronLeft className='size-3.5' />
              </Button>
              <Button
                size='icon'
                variant='outline'
                className='h-7 w-7'
                aria-label={t('common.nextPage')}
                title={t('common.nextPage')}
                disabled={!pageMeta.hasMore}
                onClick={() => setPage((p) => p + 1)}
              >
                <ChevronRight className='size-3.5' />
              </Button>
            </div>
          </div>
        )}
      </CardContent>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className='max-w-md'>
          <DialogHeader>
            <DialogTitle>
              {editing ? t('rbac.editBindingTitle') : t('rbac.createBindingBtn')}
            </DialogTitle>
          </DialogHeader>
          <div className='space-y-4'>
            {!editing && (
              <>
                <div className='space-y-1.5'>
                  <Label>{t('rbac.bindingTeam')}</Label>
                  <RemoteEntityCombobox
                    queryKeyPrefix='rbac-create-binding-team'
                    fetchPage={fetchAdminTeamOptions}
                    value={teamId}
                    selectedLabel={teamLabel}
                    placeholder={t('rbac.bindingTeam')}
                    searchPlaceholder={t('combobox.searchTeams')}
                    onChange={(val, opt) => {
                      setTeamId(val)
                      setTeamLabel(opt?.label ?? '')
                    }}
                  />
                </div>
                <div className='space-y-1.5'>
                  <Label>{t('rbac.bindingRole')}</Label>
                  <Select value={roleId} onValueChange={setRoleId}>
                    <SelectTrigger>
                      <SelectValue placeholder={t('rbac.bindingRole')} />
                    </SelectTrigger>
                    <SelectContent>
                      {roles.map((r) => (
                        <SelectItem key={r.roleId} value={r.roleId}>
                          {r.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </>
            )}

            <div className='flex items-center justify-between gap-2'>
              <Label htmlFor='rbac-bind-subteams'>{t('rbac.bindingIncludeSubteams')}</Label>
              <Switch
                id='rbac-bind-subteams'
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
                  queryKeyPrefix='rbac-binding-scope-team'
                  fetchPage={fetchAdminTeamOptions}
                  value={scopeTeamId}
                  selectedLabel={scopeTeamLabel}
                  placeholder={t('rbac.bindingScopeTeam')}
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
                disabled={clearExpiry}
                onChange={(e) => setExpiresAt(e.target.value)}
              />
              {editing?.expiresAt && (
                <label className='flex items-center gap-2 text-xs text-muted-foreground'>
                  <Checkbox
                    checked={clearExpiry}
                    onCheckedChange={(v) => setClearExpiry(Boolean(v))}
                  />
                  <span>{t('rbac.bindingClearExpiry')}</span>
                </label>
              )}
            </div>

            <div className='space-y-1.5'>
              <Label>{t('rbac.bindingNote')}</Label>
              <Input value={note} onChange={(e) => setNote(e.target.value)} maxLength={256} />
            </div>
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setDialogOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              disabled={(!editing && (!teamId || !roleId)) || saveMut.isPending}
              onClick={() => saveMut.mutate()}
              data-testid='rbac-binding-save-btn'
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
          team: deleteTarget?.teamName || deleteTarget?.teamId || '',
          role: deleteTarget?.roleName ?? '',
        })}
        confirmText={t('common.delete')}
        cancelBtnText={t('common.cancel')}
        destructive
        isLoading={deleteMut.isPending}
        handleConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget.bindingId)}
      />
    </Card>
  )
}
