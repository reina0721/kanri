import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Building2, Plus, Trash2, UserPlus, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

export function TeamsPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [selectedTeamId, setSelectedTeamId] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [kind, setKind] = useState<'department' | 'group'>('department')
  const [parentTeamId, setParentTeamId] = useState('')
  const [addAccountId, setAddAccountId] = useState('')

  const teamsQ = useQuery({
    queryKey: ['admin-teams'],
    queryFn: () => adminAPI.listTeams(),
  })

  const usersQ = useQuery({
    queryKey: ['admin-users-for-teams'],
    queryFn: () => adminAPI.listAdminUsers({ page: 1, pageSize: 100 }),
  })

  const membersQ = useQuery({
    queryKey: ['team-members', selectedTeamId],
    queryFn: () => adminAPI.listTeamMembers(selectedTeamId!),
    enabled: Boolean(selectedTeamId),
  })

  const createMut = useMutation({
    mutationFn: adminAPI.createTeam,
    onSuccess: (created) => {
      toast.success(t('common.success'))
      setCreateOpen(false)
      setName('')
      setSlug('')
      setParentTeamId('')
      setSelectedTeamId(created.teamId)
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
    },
  })

  const teams = teamsQ.data ?? []
  const users = usersQ.data?.items ?? []
  const usersById = useMemo(
    () => Object.fromEntries(users.map((u) => [u.accountId, u])),
    [users],
  )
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
    // Append any orphans if parent wasn't loaded
    for (const tm of teams) {
      if (!out.some((x) => x.team.teamId === tm.teamId)) {
        out.push({ team: tm, depth: 0 })
      }
    }
    return out
  }, [teams])

  const handleAddMember = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!selectedTeamId || !addAccountId) return
    await adminAPI.upsertTeamMember(selectedTeamId, addAccountId, 'member')
    toast.success(t('common.success'))
    setAddAccountId('')
    void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
    void qc.invalidateQueries({ queryKey: ['admin-teams'] })
  }

  const handleRemoveMember = async (accountId: string) => {
    if (!selectedTeamId) return
    await adminAPI.removeTeamMember(selectedTeamId, accountId)
    toast.success(t('common.success'))
    void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
    void qc.invalidateQueries({ queryKey: ['admin-teams'] })
  }

  const handleDeleteTeam = async (teamId: string) => {
    await adminAPI.deleteTeam(teamId)
    toast.success(t('common.success'))
    if (selectedTeamId === teamId) setSelectedTeamId(null)
    void qc.invalidateQueries({ queryKey: ['admin-teams'] })
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('teams.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('teams.subtitle')}</p>
          </div>
          <Button onClick={() => setCreateOpen(true)} className='gap-1.5' data-testid='teams-create-btn'>
            <Plus className='size-4' />
            <span>{t('teams.createTeam')}</span>
          </Button>
        </div>

        <div className='grid gap-4 lg:grid-cols-12'>
          <Card className='lg:col-span-5'>
            <CardHeader>
              <CardTitle className='text-base'>{t('teams.title')}</CardTitle>
            </CardHeader>
            <CardContent className='space-y-1'>
              {orderedTeams.length === 0 ? (
                <p className='py-8 text-center text-sm text-muted-foreground'>
                  {t('common.empty')}
                </p>
              ) : (
                orderedTeams.map(({ team, depth }) => (
                  <div
                    key={team.teamId}
                    onClick={() => setSelectedTeamId(team.teamId)}
                    style={{ paddingLeft: `${depth * 18 + 10}px` }}
                    className={`flex cursor-pointer items-center justify-between gap-2 rounded-md py-2 pr-2 text-sm transition-colors ${
                      selectedTeamId === team.teamId
                        ? 'bg-primary/10 font-medium text-primary'
                        : 'hover:bg-muted'
                    }`}
                    data-testid={`team-item-${team.slug}`}
                  >
                    <div className='flex min-w-0 items-center gap-2'>
                      {team.kind === 'department' ? (
                        <Building2 className='size-4 shrink-0' />
                      ) : (
                        <Users className='size-4 shrink-0' />
                      )}
                      <span className='truncate'>{team.name}</span>
                      <Badge variant='outline' className='text-[10px]'>
                        {team.kind}
                      </Badge>
                    </div>
                    <div className='flex items-center gap-1'>
                      <span className='text-xs text-muted-foreground'>{team.memberCount}</span>
                      <Button
                        size='icon'
                        variant='ghost'
                        className='h-6 w-6 text-muted-foreground hover:text-destructive'
                        onClick={(e) => {
                          e.stopPropagation()
                          void handleDeleteTeam(team.teamId)
                        }}
                      >
                        <Trash2 className='size-3.5' />
                      </Button>
                    </div>
                  </div>
                ))
              )}
            </CardContent>
          </Card>

          <Card className='lg:col-span-7'>
            <CardHeader>
              <CardTitle className='text-base'>
                {selectedTeam ? `${selectedTeam.name} · ${t('teams.members')}` : t('teams.members')}
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-4'>
              {!selectedTeam ? (
                <p className='py-12 text-center text-sm text-muted-foreground'>
                  {t('teams.selectTeamHint')}
                </p>
              ) : (
                <>
                  <form onSubmit={(e) => void handleAddMember(e)} className='flex items-center gap-2'>
                    <select
                      value={addAccountId}
                      onChange={(e) => setAddAccountId(e.target.value)}
                      className='flex h-9 flex-1 rounded-md border border-input bg-background px-3 text-sm'
                      data-testid='team-add-member-select'
                    >
                      <option value=''>{t('teams.selectUser')}</option>
                      {users.map((u) => (
                        <option key={u.accountId} value={u.accountId}>
                          {u.nickname || u.username} ({u.email})
                        </option>
                      ))}
                    </select>
                    <Button type='submit' size='sm' className='gap-1.5' data-testid='team-add-member-btn'>
                      <UserPlus className='size-4' />
                      <span>{t('teams.addMember')}</span>
                    </Button>
                  </form>

                  <div className='space-y-2'>
                    {(membersQ.data ?? []).length === 0 ? (
                      <p className='py-6 text-center text-xs text-muted-foreground'>
                        {t('common.empty')}
                      </p>
                    ) : (
                      (membersQ.data ?? []).map((m) => {
                        const info = usersById[m.accountId]
                        return (
                          <div
                            key={m.accountId}
                            className='flex items-center justify-between rounded-lg border px-3 py-2 text-sm'
                          >
                            <div>
                              <p className='font-medium'>
                                {info ? info.nickname || info.username : m.accountId}
                              </p>
                              <p className='text-xs text-muted-foreground'>
                                {info?.email || m.accountId} · {m.role}
                              </p>
                            </div>
                            <Button
                              size='sm'
                              variant='ghost'
                              className='text-destructive'
                              onClick={() => void handleRemoveMember(m.accountId)}
                            >
                              {t('teams.removeMember')}
                            </Button>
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

        <Dialog open={createOpen} onOpenChange={setCreateOpen}>
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>{t('teams.createTeam')}</DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                createMut.mutate({
                  name: name.trim(),
                  slug: slug.trim().toLowerCase().replace(/[^a-z0-9-]/g, '-'),
                  kind,
                  parentTeamId: parentTeamId || undefined,
                })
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
                  {teams.map((tm) => (
                    <option key={tm.teamId} value={tm.teamId}>
                      {tm.name} ({tm.kind})
                    </option>
                  ))}
                </select>
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setCreateOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={createMut.isPending} data-testid='create-team-submit'>
                  {createMut.isPending ? t('common.saving') : t('common.create')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </Main>
    </>
  )
}
