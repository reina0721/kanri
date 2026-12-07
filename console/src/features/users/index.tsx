import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ban, CheckCircle, Plus, Shield, UserMinus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

export function UsersPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [search, setSearch] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [username, setUsername] = useState('')
  const [nickname, setNickname] = useState('')
  const [password, setPassword] = useState('')
  const [selectedRoles, setSelectedRoles] = useState<string[]>([])

  const [rolesModalUser, setRolesModalUser] = useState<adminAPI.UserProfile | null>(null)
  const [editRoleNames, setEditRoleNames] = useState<string[]>([])

  const usersQ = useQuery({
    queryKey: ['admin-users', search],
    queryFn: () => adminAPI.listAdminUsers({ q: search.trim() || undefined, page: 1, pageSize: 100 }),
  })

  const rbacRolesQ = useQuery({
    queryKey: ['rbac-roles'],
    queryFn: () => adminAPI.listRbacRoles(),
  })

  const createMut = useMutation({
    mutationFn: adminAPI.adminCreateUser,
    onSuccess: () => {
      toast.success(t('users.created'))
      setCreateOpen(false)
      setEmail('')
      setUsername('')
      setNickname('')
      setPassword('')
      setSelectedRoles([])
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    },
  })

  const handleOpenRoles = async (user: adminAPI.UserProfile) => {
    setRolesModalUser(user)
    try {
      const data = await adminAPI.getUserRoles(user.uid)
      setEditRoleNames(data.roleNames ?? [])
    } catch {
      setEditRoleNames(user.roles ?? [])
    }
  }

  const handleSaveRoles = async () => {
    if (!rolesModalUser) return
    await adminAPI.setUserRoles(rolesModalUser.uid, editRoleNames)
    toast.success(t('common.success'))
    setRolesModalUser(null)
    void qc.invalidateQueries({ queryKey: ['admin-users'] })
  }

  const handleRestrict = async (user: adminAPI.UserProfile) => {
    await adminAPI.setUserRestriction(user.uid, {
      state: 'banned',
      reason: 'Restricted by console admin',
    })
    toast.success(t('common.success'))
    void qc.invalidateQueries({ queryKey: ['admin-users'] })
  }

  const handleUnrestrict = async (user: adminAPI.UserProfile) => {
    await adminAPI.clearUserRestriction(user.uid)
    toast.success(t('common.success'))
    void qc.invalidateQueries({ queryKey: ['admin-users'] })
  }

  const handleOffboard = async (user: adminAPI.UserProfile) => {
    const name = user.nickname || user.username
    if (!window.confirm(t('users.offboardConfirm', { name }))) return
    try {
      await adminAPI.setUserRestriction(user.uid, {
        state: 'banned',
        reason: 'Employee offboarding',
      })
      const clients = await adminAPI.adminListSyncClients({ accountId: user.accountId })
      let revokedClients = 0
      for (const c of clients.items) {
        if (!c.revokedAt) {
          await adminAPI.adminRevokeSyncClient(c.clientId)
          revokedClients++
        }
      }
      const aclRes = await adminAPI.revokeAllUserDirectACL(user.accountId)
      toast.success(
        t('users.offboardSuccess', {
          clients: revokedClients,
          rules: aclRes.revokedCount,
        }),
      )
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Offboarding failed')
    }
  }

  const users = usersQ.data?.items ?? []
  const allRoles = rbacRolesQ.data ?? []

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('users.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('users.subtitle')}</p>
          </div>
          <Button onClick={() => setCreateOpen(true)} className='gap-1.5' data-testid='users-create-btn'>
            <Plus className='size-4' />
            <span>{t('users.createUser')}</span>
          </Button>
        </div>

        <div className='flex items-center gap-2'>
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t('users.searchPlaceholder')}
            className='max-w-sm'
          />
        </div>

        <div className='rounded-lg border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className='w-20'>{t('users.uidCol')}</TableHead>
                <TableHead>{t('users.accountCol')}</TableHead>
                <TableHead>{t('users.deptCol')}</TableHead>
                <TableHead>{t('users.rolesCol')}</TableHead>
                <TableHead className='text-right'>{t('common.actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {users.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className='py-8 text-center text-muted-foreground'>
                    {usersQ.isLoading ? t('common.loading') : t('common.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                users.map((u) => (
                  <TableRow key={u.accountId} data-testid={`user-row-${u.username}`}>
                    <TableCell className='font-mono text-xs'>{u.uid}</TableCell>
                    <TableCell>
                      <div className='font-medium'>{u.nickname || u.username}</div>
                      <div className='text-xs text-muted-foreground'>
                        @{u.username} · {u.email}
                      </div>
                      <div className='font-mono text-[11px] text-muted-foreground'>{u.accountId}</div>
                    </TableCell>
                    <TableCell className='text-xs text-muted-foreground'>
                      {[u.department, u.jobTitle].filter(Boolean).join(' / ') || '—'}
                    </TableCell>
                    <TableCell>
                      <div className='flex flex-wrap gap-1'>
                        {(u.roles ?? []).length === 0 ? (
                          <Badge variant='outline' className='text-xs'>
                            employee
                          </Badge>
                        ) : (
                          (u.roles ?? []).map((r) => (
                            <Badge key={r} variant='secondary' className='text-xs'>
                              {r}
                            </Badge>
                          ))
                        )}
                      </div>
                    </TableCell>
                    <TableCell className='text-right'>
                      <div className='flex justify-end gap-1'>
                        <Button
                          size='sm'
                          variant='outline'
                          className='h-7 gap-1 text-xs'
                          onClick={() => void handleOpenRoles(u)}
                        >
                          <Shield className='size-3.5' />
                          <span>{t('users.editRoles')}</span>
                        </Button>
                        <Button
                          size='sm'
                          variant='ghost'
                          className='h-7 text-xs'
                          onClick={() => void handleRestrict(u)}
                          title={t('users.restrict')}
                        >
                          <Ban className='size-3.5' />
                        </Button>
                        <Button
                          size='sm'
                          variant='ghost'
                          className='h-7 text-xs'
                          onClick={() => void handleUnrestrict(u)}
                          title={t('users.unrestrict')}
                        >
                          <CheckCircle className='size-3.5' />
                        </Button>
                        <Button
                          size='sm'
                          variant='destructive'
                          className='h-7 gap-1 text-xs'
                          onClick={() => void handleOffboard(u)}
                        >
                          <UserMinus className='size-3.5' />
                          <span>{t('users.offboard')}</span>
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </div>

        <Dialog open={createOpen} onOpenChange={setCreateOpen}>
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>{t('users.createTitle')}</DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                createMut.mutate({
                  email: email.trim(),
                  username: username.trim(),
                  nickname: nickname.trim() || undefined,
                  password,
                  roles: selectedRoles.length > 0 ? selectedRoles : undefined,
                })
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label>{t('users.email')}</Label>
                <Input
                  type='email'
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  required
                  data-testid='create-user-email'
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('users.username')}</Label>
                <Input
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  required
                  data-testid='create-user-username'
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('users.nickname')}</Label>
                <Input
                  value={nickname}
                  onChange={(e) => setNickname(e.target.value)}
                  data-testid='create-user-nickname'
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('users.password')}</Label>
                <Input
                  type='password'
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  minLength={8}
                  data-testid='create-user-password'
                />
              </div>
              {allRoles.length > 0 && (
                <div className='space-y-1.5'>
                  <Label>{t('users.roles')}</Label>
                  <div className='flex flex-wrap gap-2'>
                    {allRoles.map((r) => (
                      <label key={r.roleId} className='flex cursor-pointer items-center gap-1.5 text-xs'>
                        <input
                          type='checkbox'
                          checked={selectedRoles.includes(r.name)}
                          onChange={() =>
                            setSelectedRoles((prev) =>
                              prev.includes(r.name)
                                ? prev.filter((x) => x !== r.name)
                                : [...prev, r.name],
                            )
                          }
                        />
                        <span>{r.name}</span>
                      </label>
                    ))}
                  </div>
                </div>
              )}
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setCreateOpen(false)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={createMut.isPending} data-testid='create-user-submit'>
                  {createMut.isPending ? t('common.saving') : t('common.create')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        <Dialog open={rolesModalUser !== null} onOpenChange={(o) => !o && setRolesModalUser(null)}>
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>
                {t('users.editRoles')} · {rolesModalUser?.username}
              </DialogTitle>
            </DialogHeader>
            <div className='space-y-2 py-2'>
              {allRoles.map((r) => (
                <label key={r.roleId} className='flex cursor-pointer items-center gap-2 text-sm'>
                  <input
                    type='checkbox'
                    checked={editRoleNames.includes(r.name)}
                    onChange={() =>
                      setEditRoleNames((prev) =>
                        prev.includes(r.name)
                          ? prev.filter((x) => x !== r.name)
                          : [...prev, r.name],
                      )
                    }
                  />
                  <span className='font-medium'>{r.name}</span>
                  <span className='text-xs text-muted-foreground'>{r.description}</span>
                </label>
              ))}
            </div>
            <DialogFooter>
              <Button variant='outline' onClick={() => setRolesModalUser(null)}>
                {t('common.cancel')}
              </Button>
              <Button onClick={() => void handleSaveRoles()}>{t('common.save')}</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </Main>
    </>
  )
}
