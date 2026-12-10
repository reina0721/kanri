import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus, Trash2, UserPlus, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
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
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { TeamTree } from './team-tree'

const MEMBER_ROLES = ['member', 'manager', 'owner'] as const

export function TeamsPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [selectedTeamId, setSelectedTeamId] = useState<string | null>(null)
  const [formOpen, setFormOpen] = useState(false)
  const [editingTeam, setEditingTeam] = useState<adminAPI.Team | null>(null)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [description, setDescription] = useState('')
  const [kind, setKind] = useState<'department' | 'group'>('department')
  const [parentTeamId, setParentTeamId] = useState('')

  const [addAccountId, setAddAccountId] = useState('')
  const [addRole, setAddRole] = useState<string>('member')

  const [batchAddOpen, setBatchAddOpen] = useState(false)
  const [batchSearch, setBatchSearch] = useState('')
  const [batchAddIds, setBatchAddIds] = useState<string[]>([])
  const [batchAddRole, setBatchAddRole] = useState<string>('member')
  const [selectedMemberIds, setSelectedMemberIds] = useState<string[]>([])

  const [deleteTeamTarget, setDeleteTeamTarget] = useState<adminAPI.Team | null>(null)
  const [confirmBatchRemove, setConfirmBatchRemove] = useState(false)

  const teamsQ = useQuery({
    queryKey: ['admin-teams'],
    queryFn: () => adminAPI.listTeams(),
  })

  const usersQ = useQuery({
    queryKey: ['admin-users', 'lookup'],
    queryFn: () => adminAPI.listAdminUsers({ page: 1, pageSize: 100 }),
  })

  const membersQ = useQuery({
    queryKey: ['team-members', selectedTeamId],
    queryFn: () => adminAPI.listTeamMembers(selectedTeamId!),
    enabled: Boolean(selectedTeamId),
  })

  const saveTeamMut = useMutation({
    mutationFn: async () => {
      const normalizedSlug = slug.trim().toLowerCase().replace(/[^a-z0-9-]/g, '-')
      if (editingTeam) {
        return adminAPI.updateTeam(editingTeam.teamId, {
          name: name.trim(),
          slug: normalizedSlug,
          description: description.trim(),
          kind,
          parentTeamId,
        })
      }
      return adminAPI.createTeam({
        name: name.trim(),
        slug: normalizedSlug,
        description: description.trim() || undefined,
        kind,
        parentTeamId: parentTeamId || undefined,
      })
    },
    onSuccess: (saved) => {
      toast.success(t('common.success'))
      setFormOpen(false)
      setSelectedTeamId(saved.teamId)
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteTeamMut = useMutation({
    mutationFn: (teamId: string) => adminAPI.deleteTeam(teamId),
    onSuccess: (_, deletedId) => {
      toast.success(t('common.success'))
      if (selectedTeamId === deletedId) setSelectedTeamId(null)
      setDeleteTeamTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const batchMut = useMutation({
    mutationFn: (payload: { add?: { accountId: string; role?: string }[]; remove?: string[] }) =>
      adminAPI.batchMutateTeamMembers(selectedTeamId!, payload),
    onSuccess: (res) => {
      toast.success(t('teams.batchDone', { added: res.added, removed: res.removed }))
      setBatchAddOpen(false)
      setBatchAddIds([])
      setSelectedMemberIds([])
      setConfirmBatchRemove(false)
      void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const teams = useMemo(() => teamsQ.data ?? [], [teamsQ.data])
  const users = useMemo(() => usersQ.data?.items ?? [], [usersQ.data?.items])
  const members = useMemo(() => membersQ.data ?? [], [membersQ.data])
  const usersById = useMemo(
    () => Object.fromEntries(users.map((u) => [u.accountId, u])),
    [users],
  )
  const memberIdSet = useMemo(() => new Set(members.map((m) => m.accountId)), [members])
  const selectedTeam = teams.find((tm) => tm.teamId === selectedTeamId) ?? null

  const orderedTeams = useMemo(() => {
    const byParent = new Map<string, adminAPI.Team[]>()
    for (const tm of teams) {
      const key = tm.parentTeamId || ''
      const arr = byParent.get(key) ?? []
      arr.push(tm)
      byParent.set(key, arr)
    }
    const out: Array<{ team: adminAPI.Team; depth: number }> = []
    const walk = (parentId: string, depth: number) => {
      for (const child of byParent.get(parentId) ?? []) {
        out.push({ team: child, depth })
        walk(child.teamId, depth + 1)
      }
    }
    walk('', 0)
    for (const tm of teams) {
      if (!out.some((x) => x.team.teamId === tm.teamId)) {
        out.push({ team: tm, depth: 0 })
      }
    }
    return out
  }, [teams])

  const openCreate = () => {
    setEditingTeam(null)
    setName('')
    setSlug('')
    setDescription('')
    setKind('department')
    setParentTeamId('')
    setFormOpen(true)
  }

  const openEdit = (tm: adminAPI.Team) => {
    setEditingTeam(tm)
    setName(tm.name)
    setSlug(tm.slug)
    setDescription(tm.description || '')
    setKind(tm.kind)
    setParentTeamId(tm.parentTeamId || '')
    setFormOpen(true)
  }

  const handleReparent = async (teamId: string, newParentTeamId: string) => {
    if (newParentTeamId) {
      const target = teams.find((tm) => tm.teamId === newParentTeamId)
      if (target && (target.ancestorTeamIds ?? []).includes(teamId)) {
        toast.error(t('teams.cycleError'))
        return
      }
    }
    try {
      await adminAPI.updateTeam(teamId, { parentTeamId: newParentTeamId })
      toast.success(t('teams.reparentSuccess'))
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleAddMember = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!selectedTeamId || !addAccountId) return
    try {
      await adminAPI.upsertTeamMember(selectedTeamId, addAccountId, addRole)
      toast.success(t('common.success'))
      setAddAccountId('')
      void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleRoleChange = async (accountId: string, nextRole: string) => {
    if (!selectedTeamId) return
    try {
      await adminAPI.upsertTeamMember(selectedTeamId, accountId, nextRole)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleRemoveMember = async (accountId: string) => {
    if (!selectedTeamId) return
    try {
      await adminAPI.removeTeamMember(selectedTeamId, accountId)
      toast.success(t('common.success'))
      setSelectedMemberIds((prev) => prev.filter((id) => id !== accountId))
      void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const eligibleParentTeams = useMemo(() => {
    if (!editingTeam) return teams
    return teams.filter(
      (tm) =>
        tm.teamId !== editingTeam.teamId && !(tm.ancestorTeamIds ?? []).includes(editingTeam.teamId),
    )
  }, [teams, editingTeam])

  const batchCandidates = useMemo(() => {
    const q = batchSearch.trim().toLowerCase()
    return users.filter((u) => {
      if (memberIdSet.has(u.accountId)) return false
      if (!q) return true
      return (
        u.username.toLowerCase().includes(q) ||
        (u.nickname || '').toLowerCase().includes(q) ||
        (u.email || '').toLowerCase().includes(q)
      )
    })
  }, [users, memberIdSet, batchSearch])

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('teams.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('teams.subtitle')}</p>
          </div>
          <Button onClick={openCreate} className='gap-1.5' data-testid='teams-create-btn'>
            <Plus className='size-4' />
            <span>{t('teams.createTeam')}</span>
          </Button>
        </div>

        <div className='grid gap-4 lg:grid-cols-12'>
          <Card className='lg:col-span-5'>
            <CardHeader>
              <CardTitle className='text-base'>{t('teams.title')}</CardTitle>
              <CardDescription>{t('teams.treeCardDesc')}</CardDescription>
            </CardHeader>
            <CardContent>
              {orderedTeams.length === 0 ? (
                <p className='py-8 text-center text-sm text-muted-foreground'>
                  {t('common.empty')}
                </p>
              ) : (
                <TeamTree
                  nodes={orderedTeams}
                  selectedTeamId={selectedTeamId}
                  onSelect={(id) => {
                    setSelectedTeamId(id)
                    setSelectedMemberIds([])
                  }}
                  onEdit={openEdit}
                  onDelete={setDeleteTeamTarget}
                  onReparent={(tid, pid) => void handleReparent(tid, pid)}
                />
              )}
            </CardContent>
          </Card>

          <Card className='lg:col-span-7'>
            <CardHeader>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div>
                  <CardTitle className='text-base'>
                    {selectedTeam ? `${selectedTeam.name} · ${t('teams.members')}` : t('teams.members')}
                  </CardTitle>
                  {selectedTeam && (
                    <CardDescription className='mt-0.5 flex flex-wrap items-center gap-2 text-xs'>
                      <span className='font-mono'>/{selectedTeam.slug}</span>
                      <Badge variant='outline' className='text-[10px]'>
                        {selectedTeam.kind === 'department'
                          ? t('teams.department')
                          : t('teams.group')}
                      </Badge>
                      {selectedTeam.description && <span>{selectedTeam.description}</span>}
                    </CardDescription>
                  )}
                </div>
                {selectedTeam && (
                  <div className='flex items-center gap-1.5'>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => openEdit(selectedTeam)}
                    >
                      <Pencil className='mr-1.5 size-3.5' />
                      {t('common.edit')}
                    </Button>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => {
                        setBatchAddIds([])
                        setBatchSearch('')
                        setBatchAddOpen(true)
                      }}
                      data-testid='team-batch-add-btn'
                    >
                      <Users className='mr-1.5 size-3.5' />
                      {t('teams.batchAddBtn')}
                    </Button>
                  </div>
                )}
              </div>
            </CardHeader>
            <CardContent className='space-y-4'>
              {!selectedTeam ? (
                <p className='py-12 text-center text-sm text-muted-foreground'>
                  {t('teams.selectTeamHint')}
                </p>
              ) : (
                <>
                  <form
                    onSubmit={(e) => void handleAddMember(e)}
                    className='flex flex-wrap items-center gap-2'
                  >
                    <select
                      value={addAccountId}
                      onChange={(e) => setAddAccountId(e.target.value)}
                      className='flex h-9 min-w-[200px] flex-1 rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='team-add-member-select'
                    >
                      <option value=''>{t('teams.selectUser')}</option>
                      {users.map((u) => (
                        <option key={u.accountId} value={u.accountId}>
                          {u.nickname || u.username} ({u.email})
                        </option>
                      ))}
                    </select>
                    <select
                      value={addRole}
                      onChange={(e) => setAddRole(e.target.value)}
                      className='h-9 rounded-md border border-input bg-background px-2.5 text-sm'
                      aria-label={t('teams.memberRole')}
                    >
                      {MEMBER_ROLES.map((r) => (
                        <option key={r} value={r}>
                          {t(`teams.memberRoles.${r}`)}
                        </option>
                      ))}
                    </select>
                    <Button
                      type='submit'
                      size='sm'
                      className='gap-1.5'
                      data-testid='team-add-member-btn'
                    >
                      <UserPlus className='size-4' />
                      <span>{t('teams.addMember')}</span>
                    </Button>
                  </form>

                  {selectedMemberIds.length > 0 && (
                    <div className='flex items-center justify-between rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs'>
                      <span>
                        {t('teams.selectedMembersCount', { count: selectedMemberIds.length })}
                      </span>
                      <Button
                        size='sm'
                        variant='destructive'
                        onClick={() => setConfirmBatchRemove(true)}
                        data-testid='team-batch-remove-btn'
                      >
                        <Trash2 className='mr-1.5 size-3.5' />
                        {t('teams.batchRemoveBtn')}
                      </Button>
                    </div>
                  )}

                  <div className='space-y-2'>
                    {members.length === 0 ? (
                      <p className='py-6 text-center text-xs text-muted-foreground'>
                        {t('common.empty')}
                      </p>
                    ) : (
                      members.map((m) => {
                        const info = usersById[m.accountId]
                        const checked = selectedMemberIds.includes(m.accountId)
                        return (
                          <div
                            key={m.accountId}
                            className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm'
                          >
                            <div className='flex items-center gap-2.5'>
                              <input
                                type='checkbox'
                                checked={checked}
                                onChange={() =>
                                  setSelectedMemberIds((prev) =>
                                    prev.includes(m.accountId)
                                      ? prev.filter((id) => id !== m.accountId)
                                      : [...prev, m.accountId],
                                  )
                                }
                              />
                              <div>
                                <p className='font-medium'>
                                  {info ? info.nickname || info.username : m.accountId}
                                </p>
                                <p className='text-xs text-muted-foreground'>
                                  {info?.email || m.accountId}
                                </p>
                              </div>
                            </div>
                            <div className='flex items-center gap-2'>
                              <select
                                value={m.role || 'member'}
                                onChange={(e) => void handleRoleChange(m.accountId, e.target.value)}
                                className='h-8 rounded-md border border-input bg-background px-2 text-xs'
                                aria-label={t('teams.memberRole')}
                              >
                                {MEMBER_ROLES.map((r) => (
                                  <option key={r} value={r}>
                                    {t(`teams.memberRoles.${r}`)}
                                  </option>
                                ))}
                              </select>
                              <Button
                                size='sm'
                                variant='ghost'
                                className='text-destructive'
                                onClick={() => void handleRemoveMember(m.accountId)}
                              >
                                {t('teams.removeMember')}
                              </Button>
                            </div>
                          </div>
                        )
                      })
                    )}
                  </div>
                </>
              )}
            </CardContent>
          </Card>
        </div>

        <Dialog open={formOpen} onOpenChange={setFormOpen}>
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>
                {editingTeam ? `${t('common.edit')} · ${editingTeam.name}` : t('teams.createTeam')}
              </DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                saveTeamMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label>{t('teams.name')}</Label>
                <Input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  data-testid='create-team-name'
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('teams.slug')}</Label>
                <Input
                  value={slug}
                  onChange={(e) => setSlug(e.target.value)}
                  required
                  placeholder='eng-backend'
                  data-testid='create-team-slug'
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('teams.kind')}</Label>
                <select
                  value={kind}
                  onChange={(e) => setKind(e.target.value as 'department' | 'group')}
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  data-testid='create-team-kind'
                >
                  <option value='department'>{t('teams.kindDepartment')}</option>
                  <option value='group'>{t('teams.kindGroup')}</option>
                </select>
              </div>
              <div className='space-y-1'>
                <Label>{t('teams.parentTeam')}</Label>
                <select
                  value={parentTeamId}
                  onChange={(e) => setParentTeamId(e.target.value)}
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  data-testid='create-team-parent'
                >
                  <option value=''>{t('teams.rootTeam')}</option>
                  {eligibleParentTeams.map((tm) => (
                    <option key={tm.teamId} value={tm.teamId}>
                      {tm.name} ({tm.kind})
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
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setFormOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button
                  type='submit'
                  disabled={saveTeamMut.isPending}
                  data-testid='create-team-submit'
                >
                  {saveTeamMut.isPending
                    ? t('common.saving')
                    : editingTeam
                      ? t('common.save')
                      : t('common.create')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        <Dialog open={batchAddOpen} onOpenChange={setBatchAddOpen}>
          <DialogContent className='sm:max-w-lg'>
            <DialogHeader>
              <DialogTitle>
                {t('teams.batchAddTitle', { team: selectedTeam?.name || '' })}
              </DialogTitle>
            </DialogHeader>
            <div className='space-y-3'>
              <div className='flex items-center gap-2'>
                <Input
                  value={batchSearch}
                  onChange={(e) => setBatchSearch(e.target.value)}
                  placeholder={t('users.searchPlaceholder')}
                  className='flex-1'
                />
                <select
                  value={batchAddRole}
                  onChange={(e) => setBatchAddRole(e.target.value)}
                  className='h-9 rounded-md border border-input bg-background px-2.5 text-sm'
                >
                  {MEMBER_ROLES.map((r) => (
                    <option key={r} value={r}>
                      {t(`teams.memberRoles.${r}`)}
                    </option>
                  ))}
                </select>
              </div>
              <div className='max-h-64 space-y-1 overflow-y-auto rounded-md border p-2'>
                {batchCandidates.length === 0 ? (
                  <p className='py-6 text-center text-xs text-muted-foreground'>
                    {t('common.empty')}
                  </p>
                ) : (
                  batchCandidates.map((u) => (
                    <label
                      key={u.accountId}
                      className='flex cursor-pointer items-center justify-between rounded px-2 py-1.5 text-xs hover:bg-muted'
                    >
                      <div className='flex items-center gap-2'>
                        <input
                          type='checkbox'
                          checked={batchAddIds.includes(u.accountId)}
                          onChange={() =>
                            setBatchAddIds((prev) =>
                              prev.includes(u.accountId)
                                ? prev.filter((id) => id !== u.accountId)
                                : [...prev, u.accountId],
                            )
                          }
                        />
                        <span className='font-medium'>{u.nickname || u.username}</span>
                        <span className='text-muted-foreground'>{u.email}</span>
                      </div>
                      <span className='font-mono text-[10px] text-muted-foreground'>UID {u.uid}</span>
                    </label>
                  ))
                )}
              </div>
            </div>
            <DialogFooter>
              <Button variant='outline' onClick={() => setBatchAddOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                disabled={batchAddIds.length === 0 || batchMut.isPending}
                onClick={() =>
                  batchMut.mutate({
                    add: batchAddIds.map((accountId) => ({ accountId, role: batchAddRole })),
                  })
                }
                data-testid='team-batch-add-confirm'
              >
                {t('teams.batchAddConfirm', { count: batchAddIds.length })}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <ConfirmDialog
          open={deleteTeamTarget !== null}
          onOpenChange={(o) => !o && setDeleteTeamTarget(null)}
          destructive
          title={t('teams.deleteConfirmTitle')}
          desc={t('teams.deleteConfirmDesc', { name: deleteTeamTarget?.name || '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deleteTeamMut.isPending}
          handleConfirm={() => deleteTeamTarget && deleteTeamMut.mutate(deleteTeamTarget.teamId)}
        />

        <ConfirmDialog
          open={confirmBatchRemove}
          onOpenChange={setConfirmBatchRemove}
          destructive
          title={t('teams.batchRemoveBtn')}
          desc={t('teams.batchRemoveConfirmDesc', { count: selectedMemberIds.length })}
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          isLoading={batchMut.isPending}
          handleConfirm={() => batchMut.mutate({ remove: selectedMemberIds })}
        />
      </Main>
    </>
  )
}
