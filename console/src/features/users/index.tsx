import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Ban,
  CheckCircle,
  ChevronLeft,
  ChevronRight,
  Eye,
  FileSpreadsheet,
  Plus,
  Shield,
  Unlock,
  UserMinus,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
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
import { CsvImportDialog } from './csv-import-dialog'
import { OffboardDialog } from './offboard-dialog'
import { UserDetailSheet } from './user-detail-sheet'

type StatusFilter =
  | ''
  | 'active'
  | 'muted'
  | 'banned'
  | 'locked'
  | 'mfa_enabled'
  | 'mfa_disabled'

const DURATION_OPTIONS = [
  { value: '0', labelKey: 'users.durationPermanent' },
  { value: '3600', labelKey: 'users.duration1h' },
  { value: '86400', labelKey: 'users.duration24h' },
  { value: '604800', labelKey: 'users.duration7d' },
  { value: '2592000', labelKey: 'users.duration30d' },
] as const

export function UsersPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('')
  const [page, setPage] = useState(1)
  const pageSize = 20

  const [createOpen, setCreateOpen] = useState(false)
  const [csvOpen, setCsvOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [username, setUsername] = useState('')
  const [nickname, setNickname] = useState('')
  const [password, setPassword] = useState('')
  const [selectedRoles, setSelectedRoles] = useState<string[]>([])

  const [rolesModalUser, setRolesModalUser] = useState<adminAPI.UserProfile | null>(null)
  const [editRoleNames, setEditRoleNames] = useState<string[]>([])

  const [restrictModalUser, setRestrictModalUser] = useState<adminAPI.UserProfile | null>(null)
  const [restrictState, setRestrictState] = useState<'banned' | 'muted'>('banned')
  const [restrictDuration, setRestrictDuration] = useState('0')
  const [restrictReason, setRestrictReason] = useState('')

  const [detailUser, setDetailUser] = useState<adminAPI.UserProfile | null>(null)
  const [offboardUser, setOffboardUser] = useState<adminAPI.UserProfile | null>(null)
  const [nowMs] = useState(() => Date.now())

  const usersQ = useQuery({
    queryKey: ['admin-users', search, statusFilter, page, pageSize],
    queryFn: () =>
      adminAPI.listAdminUsers({
        q: search.trim() || undefined,
        status: statusFilter || undefined,
        page,
        pageSize,
      }),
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
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const restrictMut = useMutation({
    mutationFn: () =>
      adminAPI.setUserRestriction(restrictModalUser!.uid, {
        state: restrictState,
        reason: restrictReason.trim() || undefined,
        durationSeconds: Number(restrictDuration) > 0 ? Number(restrictDuration) : undefined,
      }),
    onSuccess: () => {
      toast.success(t('common.success'))
      setRestrictModalUser(null)
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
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
    try {
      await adminAPI.setUserRoles(rolesModalUser.uid, editRoleNames)
      toast.success(t('common.success'))
      setRolesModalUser(null)
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleOpenRestrict = (user: adminAPI.UserProfile) => {
    setRestrictModalUser(user)
    setRestrictState(user.restrictionState === 'muted' ? 'muted' : 'banned')
    setRestrictDuration('0')
    setRestrictReason(user.restrictionReason || '')
  }

  const handleUnrestrict = async (user: adminAPI.UserProfile) => {
    try {
      await adminAPI.clearUserRestriction(user.uid)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleUnlock = async (user: adminAPI.UserProfile) => {
    try {
      await adminAPI.adminUnlockUser(user.uid)
      toast.success(t('users.unlockedToast'))
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const users = usersQ.data?.items ?? []
  const pageMeta = usersQ.data?.page
  const allRoles = rbacRolesQ.data ?? []

  const filterOptions: Array<{ value: StatusFilter; label: string }> = [
    { value: '', label: t('users.filterAll') },
    { value: 'active', label: t('users.statusActive') },
    { value: 'muted', label: t('users.statusMuted') },
    { value: 'banned', label: t('users.statusBanned') },
    { value: 'locked', label: t('users.statusLocked') },
    { value: 'mfa_enabled', label: t('users.statusMfaEnabled') },
    { value: 'mfa_disabled', label: t('users.statusMfaDisabled') },
  ]

  const renderMfaBadge = (u: adminAPI.UserProfile) => {
    const kind = (u.authenticatorType || '').toLowerCase()
    if (kind === 'totp') {
      return (
        <Badge
          variant='secondary'
          className='text-[11px] text-emerald-700 dark:text-emerald-300'
          data-testid={`user-mfa-${u.username}`}
        >
          {t('users.mfaTotp')}
        </Badge>
      )
    }
    if (kind === 'email') {
      return (
        <Badge
          variant='secondary'
          className='text-[11px] text-blue-700 dark:text-blue-300'
          data-testid={`user-mfa-${u.username}`}
        >
          {t('users.mfaEmail')}
        </Badge>
      )
    }
    if (u.mfaEnabled) {
      return (
        <Badge
          variant='secondary'
          className='text-[11px] text-emerald-700 dark:text-emerald-300'
          data-testid={`user-mfa-${u.username}`}
        >
          {t('users.statusMfaEnabled')}
        </Badge>
      )
    }
    return (
      <Badge
        variant='outline'
        className='text-[11px] text-muted-foreground'
        data-testid={`user-mfa-${u.username}`}
      >
        {t('users.mfaDisabled')}
      </Badge>
    )
  }

  const renderStatusBadges = (u: adminAPI.UserProfile) => {
    const isLocked = Boolean(u.lockedUntil && Date.parse(u.lockedUntil) > nowMs)
    const state = u.restrictionState || 'none'
    return (
      <div className='flex flex-wrap items-center gap-1'>
        {state === 'banned' ? (
          <Badge variant='destructive' className='text-[11px]'>
            {t('users.statusBanned')}
          </Badge>
        ) : state === 'muted' ? (
          <Badge className='bg-amber-500/15 text-[11px] text-amber-800 hover:bg-amber-500/20 dark:text-amber-300'>
            {t('users.statusMuted')}
          </Badge>
        ) : (
          <Badge variant='outline' className='text-[11px] text-emerald-700 dark:text-emerald-300'>
            {t('users.statusActive')}
          </Badge>
        )}
        {isLocked && (
          <Badge variant='secondary' className='text-[11px] text-amber-700 dark:text-amber-300'>
            {t('users.statusLocked')}
          </Badge>
        )}
      </div>
    )
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('users.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('users.subtitle')}</p>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <Button
              variant='outline'
              onClick={() => setCsvOpen(true)}
              className='gap-1.5'
              data-testid='users-csv-import-btn'
            >
              <FileSpreadsheet className='size-4' />
              <span>{t('users.importCsvBtn')}</span>
            </Button>
            <Button
              onClick={() => setCreateOpen(true)}
              className='gap-1.5'
              data-testid='users-create-btn'
            >
              <Plus className='size-4' />
              <span>{t('users.createUser')}</span>
            </Button>
          </div>
        </div>

        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div className='flex flex-wrap items-center gap-1.5' data-testid='users-status-filters'>
            {filterOptions.map((opt) => (
              <Button
                key={opt.value || 'all'}
                size='sm'
                variant={statusFilter === opt.value ? 'default' : 'outline'}
                onClick={() => {
                  setStatusFilter(opt.value)
                  setPage(1)
                }}
              >
                {opt.label}
              </Button>
            ))}
          </div>
          <Input
            value={search}
            onChange={(e) => {
              setSearch(e.target.value)
              setPage(1)
            }}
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
                <TableHead>{t('common.status')}</TableHead>
                <TableHead>{t('users.mfaCol')}</TableHead>
                <TableHead>{t('users.deptCol')}</TableHead>
                <TableHead>{t('users.rolesCol')}</TableHead>
                <TableHead className='text-right'>{t('common.actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {users.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={7} className='py-8 text-center text-muted-foreground'>
                    {usersQ.isLoading ? t('common.loading') : t('common.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                users.map((u) => {
                  const isLocked = Boolean(u.lockedUntil && Date.parse(u.lockedUntil) > nowMs)
                  const isRestricted =
                    u.restrictionState === 'banned' || u.restrictionState === 'muted'
                  return (
                    <TableRow key={u.accountId} data-testid={`user-row-${u.username}`}>
                      <TableCell className='font-mono text-xs'>{u.uid}</TableCell>
                      <TableCell>
                        <button
                          type='button'
                          onClick={() => setDetailUser(u)}
                          className='text-left hover:underline'
                        >
                          <div className='font-medium'>{u.nickname || u.username}</div>
                        </button>
                        <div className='text-xs text-muted-foreground'>
                          @{u.username} · {u.email}
                        </div>
                        <div className='font-mono text-[11px] text-muted-foreground'>
                          {u.accountId}
                        </div>
                      </TableCell>
                      <TableCell>
                        {renderStatusBadges(u)}
                        {u.restrictionReason && (
                          <p className='mt-0.5 max-w-[180px] truncate text-[11px] text-muted-foreground'>
                            {u.restrictionReason}
                          </p>
                        )}
                      </TableCell>
                      <TableCell>{renderMfaBadge(u)}</TableCell>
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
                        <div className='flex flex-wrap justify-end gap-1'>
                          <Button
                            size='sm'
                            variant='ghost'
                            className='h-7 gap-1 text-xs'
                            onClick={() => setDetailUser(u)}
                            title={t('users.detail.openBtn')}
                            data-testid={`user-detail-btn-${u.username}`}
                          >
                            <Eye className='size-3.5' />
                          </Button>
                          <Button
                            size='sm'
                            variant='outline'
                            className='h-7 gap-1 text-xs'
                            onClick={() => void handleOpenRoles(u)}
                          >
                            <Shield className='size-3.5' />
                            <span>{t('users.editRoles')}</span>
                          </Button>
                          {isLocked && (
                            <Button
                              size='sm'
                              variant='outline'
                              className='h-7 text-xs'
                              onClick={() => void handleUnlock(u)}
                              title={t('users.unlock')}
                            >
                              <Unlock className='size-3.5' />
                            </Button>
                          )}
                          <Button
                            size='sm'
                            variant='ghost'
                            className='h-7 text-xs'
                            onClick={() => handleOpenRestrict(u)}
                            title={t('users.restrict')}
                          >
                            <Ban className='size-3.5' />
                          </Button>
                          {isRestricted && (
                            <Button
                              size='sm'
                              variant='ghost'
                              className='h-7 text-xs text-emerald-600'
                              onClick={() => void handleUnrestrict(u)}
                              title={t('users.unrestrict')}
                            >
                              <CheckCircle className='size-3.5' />
                            </Button>
                          )}
                          <Button
                            size='sm'
                            variant='destructive'
                            className='h-7 gap-1 text-xs'
                            onClick={() => setOffboardUser(u)}
                            data-testid={`user-offboard-btn-${u.username}`}
                          >
                            <UserMinus className='size-3.5' />
                            <span>{t('users.offboard')}</span>
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  )
                })
              )}
            </TableBody>
          </Table>
        </div>

        {pageMeta && pageMeta.total > pageSize && (
          <div className='flex items-center justify-between text-xs text-muted-foreground'>
            <span>
              {t('common.paginationSummary', {
                page: pageMeta.page,
                total: pageMeta.total,
              })}
            </span>
            <div className='flex items-center gap-2'>
              <Button
                size='sm'
                variant='outline'
                disabled={page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                <ChevronLeft className='mr-1 size-3.5' />
                {t('common.prevPage')}
              </Button>
              <Button
                size='sm'
                variant='outline'
                disabled={!pageMeta.hasMore && page * pageSize >= pageMeta.total}
                onClick={() => setPage((p) => p + 1)}
              >
                {t('common.nextPage')}
                <ChevronRight className='ml-1 size-3.5' />
              </Button>
            </div>
          </div>
        )}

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

        <Dialog
          open={restrictModalUser !== null}
          onOpenChange={(o) => !o && setRestrictModalUser(null)}
        >
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>
                {t('users.restrictDialogTitle', {
                  name: restrictModalUser?.nickname || restrictModalUser?.username || '',
                })}
              </DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                restrictMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label>{t('users.restrictionType')}</Label>
                <select
                  value={restrictState}
                  onChange={(e) => setRestrictState(e.target.value as 'banned' | 'muted')}
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                >
                  <option value='banned'>{t('users.statusBanned')}</option>
                  <option value='muted'>{t('users.statusMuted')}</option>
                </select>
              </div>
              <div className='space-y-1'>
                <Label>{t('users.restrictionDuration')}</Label>
                <select
                  value={restrictDuration}
                  onChange={(e) => setRestrictDuration(e.target.value)}
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                >
                  {DURATION_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {t(opt.labelKey)}
                    </option>
                  ))}
                </select>
              </div>
              <div className='space-y-1'>
                <Label>{t('users.restrictionReason')}</Label>
                <Input
                  value={restrictReason}
                  onChange={(e) => setRestrictReason(e.target.value)}
                  placeholder={t('users.restrictionReasonPlaceholder')}
                />
              </div>
              <DialogFooter>
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => setRestrictModalUser(null)}
                >
                  {t('common.cancel')}
                </Button>
                <Button type='submit' variant='destructive' disabled={restrictMut.isPending}>
                  {restrictMut.isPending ? t('common.saving') : t('common.confirm')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        <UserDetailSheet
          key={`detail-${detailUser?.accountId ?? 'closed'}`}
          user={detailUser}
          open={detailUser !== null}
          onOpenChange={(o) => !o && setDetailUser(null)}
          onUpdated={() => void qc.invalidateQueries({ queryKey: ['admin-users'] })}
        />

        <CsvImportDialog
          open={csvOpen}
          onOpenChange={setCsvOpen}
          onCompleted={() => {
            void qc.invalidateQueries({ queryKey: ['admin-users'] })
            void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
          }}
        />

        <OffboardDialog
          key={`offboard-${offboardUser?.accountId ?? 'closed'}`}
          user={offboardUser}
          open={offboardUser !== null}
          onOpenChange={(o) => !o && setOffboardUser(null)}
          onCompleted={() => {
            void qc.invalidateQueries({ queryKey: ['admin-users'] })
            void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
            void qc.invalidateQueries({ queryKey: ['admin-user-sessions'] })
            void qc.invalidateQueries({ queryKey: ['admin-user-tokens'] })
            void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
            void qc.invalidateQueries({ queryKey: ['admin-user-acl-audit'] })
            void qc.invalidateQueries({ queryKey: ['admin-teams'] })
            void qc.invalidateQueries({ queryKey: ['team-members'] })
            void qc.invalidateQueries({ queryKey: ['admin-sync-clients'] })
            void qc.invalidateQueries({ queryKey: ['target-acl'] })
          }}
        />
      </Main>
    </>
  )
}
