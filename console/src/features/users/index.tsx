import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Ban,
  CheckCircle,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  Eye,
  FileSpreadsheet,
  Loader2,
  LogOut,
  Plus,
  Shield,
  Unlock,
  UserMinus,
  X,
} from 'lucide-react'
import Papa from 'papaparse'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminRoleOptions } from '@/lib/entity-pickers'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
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
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'
import { RemoteMultiSelect } from '@/components/remote-entity-combobox'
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

function triggerBlobDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

export function UsersPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [search, setSearch] = useState('')
  const debouncedSearch = useDebouncedValue(search.trim(), 300)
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

  // Single-row high-risk confirmations
  const [unrestrictTarget, setUnrestrictTarget] = useState<adminAPI.UserProfile | null>(null)
  const [unlockTarget, setUnlockTarget] = useState<adminAPI.UserProfile | null>(null)
  const [singleActionBusy, setSingleActionBusy] = useState(false)

  // Multi-select bulk operations
  const [selectedUsersMap, setSelectedUsersMap] = useState<Record<number, adminAPI.UserProfile>>({})
  const [bulkRolesOpen, setBulkRolesOpen] = useState(false)
  const [bulkRolesMode, setBulkRolesMode] = useState<'add' | 'replace' | 'remove'>('add')
  const [bulkRoleValues, setBulkRoleValues] = useState<string[]>([])
  const [bulkActionConfirm, setBulkActionConfirm] = useState<'ban' | 'unban' | 'unlock' | null>(
    null,
  )
  const [bulkReason, setBulkReason] = useState('')
  const [bulkLogoutOpen, setBulkLogoutOpen] = useState(false)

  // Server CSV Export (Sudo-protected)
  const [exportDialogOpen, setExportDialogOpen] = useState(false)
  const [exportingCsv, setExportingCsv] = useState(false)
  const [lastExport, setLastExport] = useState<{
    filename: string
    sha256: string
    count: number
  } | null>(null)

  const [detailUser, setDetailUser] = useState<adminAPI.UserProfile | null>(null)
  const [offboardUser, setOffboardUser] = useState<adminAPI.UserProfile | null>(null)
  const [nowMs] = useState(() => Date.now())

  const usersQ = useQuery({
    queryKey: ['admin-users', debouncedSearch, statusFilter, page, pageSize],
    queryFn: () =>
      adminAPI.listAdminUsers({
        q: debouncedSearch || undefined,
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

  const reportBulkResult = (res: adminAPI.BulkUserOpResult) => {
    const succeeded = res.succeededUids?.length ?? 0
    const failed = res.failed?.length ?? 0
    if (failed > 0) {
      toast.warning(t('users.bulk.resultToast', { succeeded, failed }))
    } else {
      toast.success(t('users.bulk.resultToast', { succeeded, failed }))
    }
  }

  const bulkRolesMut = useMutation({
    mutationFn: () =>
      adminAPI.bulkAssignUserRoles({
        uids: Object.values(selectedUsersMap).map((u) => u.uid),
        roleIds: bulkRoleValues,
        mode: bulkRolesMode,
      }),
    onSuccess: (res) => {
      reportBulkResult(res)
      setBulkRolesOpen(false)
      setBulkRoleValues([])
      setSelectedUsersMap({})
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const bulkModerationMut = useMutation({
    mutationFn: async (kind: 'ban' | 'unban' | 'unlock') => {
      const uids = Object.values(selectedUsersMap).map((u) => u.uid)
      if (kind === 'unlock') {
        return adminAPI.bulkUnlockUsers(uids)
      }
      return adminAPI.bulkRestrictUsers({
        uids,
        action: kind,
        reason: bulkReason.trim() || undefined,
      })
    },
    onSuccess: (res) => {
      reportBulkResult(res)
      setBulkActionConfirm(null)
      setBulkReason('')
      setSelectedUsersMap({})
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const bulkLogoutMut = useMutation({
    mutationFn: () => {
      const tok = bearerToken.trim()
      if (!tok) return Promise.reject(new Error(t('elevated.unlockRequired')))
      const accountIds = Object.values(selectedUsersMap).map((u) => u.accountId)
      return adminAPI.bulkRevokeOrgSessions(tok, { accountIds })
    },
    onSuccess: (res) => {
      toast.success(t('users.bulk.logoutDoneToast', { count: res.revokedCount }))
      setBulkLogoutOpen(false)
      setSelectedUsersMap({})
      void qc.invalidateQueries({ queryKey: ['admin-org-sessions'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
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

  const handleConfirmUnrestrict = async () => {
    if (!unrestrictTarget) return
    setSingleActionBusy(true)
    try {
      await adminAPI.clearUserRestriction(unrestrictTarget.uid)
      toast.success(t('common.success'))
      setUnrestrictTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSingleActionBusy(false)
    }
  }

  const handleConfirmUnlock = async () => {
    if (!unlockTarget) return
    setSingleActionBusy(true)
    try {
      await adminAPI.adminUnlockUser(unlockTarget.uid)
      toast.success(t('users.unlockedToast'))
      setUnlockTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-users'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSingleActionBusy(false)
    }
  }

  const handleExportSelectedCsv = () => {
    const selected = Object.values(selectedUsersMap)
    if (selected.length === 0) return
    const csv = Papa.unparse(
      selected.map((u) => ({
        uid: u.uid,
        accountId: u.accountId,
        username: u.username,
        nickname: u.nickname || '',
        email: u.email || '',
        department: u.department || '',
        jobTitle: u.jobTitle || '',
        status: u.restrictionState || 'active',
        mfaEnabled: Boolean(u.mfaEnabled),
        roles: (u.roles ?? []).join(';'),
      })),
    )
    triggerBlobDownload(
      new Blob([csv], { type: 'text/csv;charset=utf-8' }),
      'kanri-users-selected.csv',
    )
    toast.success(t('users.bulk.exportSelectedDone', { count: selected.length }))
  }

  const handleExportServerCsv = async () => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setExportingCsv(true)
    try {
      const res = await adminAPI.exportAdminUsersCsv(tok, {
        status: statusFilter || undefined,
        q: debouncedSearch || undefined,
      })
      triggerBlobDownload(res.blob, res.filename)
      setLastExport({ filename: res.filename, sha256: res.sha256, count: res.count })
      setExportDialogOpen(false)
      toast.success(
        t('users.export.successToast', {
          count: res.count,
          sha256: res.sha256 ? res.sha256.slice(0, 16) : '—',
        }),
      )
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setExportingCsv(false)
    }
  }

  const users = usersQ.data?.items ?? []
  const pageMeta = usersQ.data?.page
  const allRoles = rbacRolesQ.data ?? []

  const selectedUsers = Object.values(selectedUsersMap)
  const allVisibleSelected =
    users.length > 0 && users.every((u) => Boolean(selectedUsersMap[u.uid]))

  const toggleSelectUser = (u: adminAPI.UserProfile) => {
    setSelectedUsersMap((prev) => {
      if (prev[u.uid]) {
        const next = { ...prev }
        delete next[u.uid]
        return next
      }
      return { ...prev, [u.uid]: u }
    })
  }

  const toggleSelectAllVisible = () => {
    if (allVisibleSelected) {
      setSelectedUsersMap((prev) => {
        const next = { ...prev }
        for (const u of users) delete next[u.uid]
        return next
      })
    } else {
      setSelectedUsersMap((prev) => {
        const next = { ...prev }
        for (const u of users) next[u.uid] = u
        return next
      })
    }
  }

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
        {u.lifecycleState === 'memorialized' && (
          <Badge
            variant='secondary'
            className='text-[11px] text-purple-700 dark:text-purple-300'
            data-testid={`user-memorialized-${u.username}`}
          >
            {t('users.statusMemorialized')}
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
              onClick={() => setExportDialogOpen(true)}
              className='gap-1.5'
              data-testid='users-export-csv-btn'
            >
              <Download className='size-4' />
              <span>{t('users.exportCsvBtn')}</span>
            </Button>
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

        {lastExport && (
          <div
            className='flex flex-wrap items-center justify-between gap-3 rounded-lg border border-emerald-500/30 bg-emerald-500/5 px-4 py-3 text-xs'
            data-testid='users-export-digest-banner'
          >
            <div className='space-y-0.5'>
              <div className='flex items-center gap-1.5 font-semibold text-emerald-700 dark:text-emerald-300'>
                <CheckCircle2 className='size-4' />
                <span>
                  {t('users.export.bannerTitle', {
                    file: lastExport.filename,
                    count: lastExport.count,
                  })}
                </span>
              </div>
              <p className='font-mono text-[11px] break-all text-muted-foreground'>
                SHA-256: {lastExport.sha256 || '—'}
              </p>
            </div>
            {lastExport.sha256 && (
              <Button
                size='sm'
                variant='outline'
                onClick={() => {
                  void navigator.clipboard.writeText(lastExport.sha256)
                  toast.success(t('common.success'))
                }}
              >
                <Copy className='mr-1.5 size-3.5' />
                {t('auditLogs.copySha256')}
              </Button>
            )}
          </div>
        )}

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
            data-testid='users-search-input'
          />
        </div>

        {selectedUsers.length > 0 && (
          <div
            className='sticky top-2 z-20 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/30 bg-background/95 px-4 py-2.5 text-xs shadow-sm backdrop-blur'
            data-testid='users-bulk-bar'
          >
            <div className='flex items-center gap-2 font-medium'>
              <span>{t('users.bulk.selectedCount', { count: selectedUsers.length })}</span>
              <Button
                type='button'
                size='sm'
                variant='ghost'
                className='h-6 px-2 text-xs'
                onClick={() => setSelectedUsersMap({})}
              >
                <X className='mr-1 size-3' />
                {t('users.bulk.clearSelection')}
              </Button>
            </div>
            <div className='flex flex-wrap items-center gap-1.5'>
              <Button
                type='button'
                size='sm'
                variant='outline'
                className='h-7 gap-1 text-xs'
                onClick={() => {
                  setBulkRolesMode('add')
                  setBulkRoleValues([])
                  setBulkRolesOpen(true)
                }}
                data-testid='users-bulk-roles-btn'
              >
                <Shield className='size-3.5' />
                <span>{t('users.bulk.assignRolesBtn')}</span>
              </Button>
              <Button
                type='button'
                size='sm'
                variant='outline'
                className='h-7 gap-1 text-xs text-destructive'
                onClick={() => {
                  setBulkReason('')
                  setBulkActionConfirm('ban')
                }}
                data-testid='users-bulk-ban-btn'
              >
                <Ban className='size-3.5' />
                <span>{t('users.bulk.banBtn')}</span>
              </Button>
              <Button
                type='button'
                size='sm'
                variant='outline'
                className='h-7 gap-1 text-xs text-emerald-700 dark:text-emerald-300'
                onClick={() => {
                  setBulkReason('')
                  setBulkActionConfirm('unban')
                }}
                data-testid='users-bulk-unban-btn'
              >
                <CheckCircle className='size-3.5' />
                <span>{t('users.bulk.unbanBtn')}</span>
              </Button>
              <Button
                type='button'
                size='sm'
                variant='outline'
                className='h-7 gap-1 text-xs'
                onClick={() => setBulkActionConfirm('unlock')}
                data-testid='users-bulk-unlock-btn'
              >
                <Unlock className='size-3.5' />
                <span>{t('users.bulk.unlockBtn')}</span>
              </Button>
              <Button
                type='button'
                size='sm'
                variant='destructive'
                className='h-7 gap-1 text-xs'
                onClick={() => setBulkLogoutOpen(true)}
                data-testid='users-bulk-logout-btn'
              >
                <LogOut className='size-3.5' />
                <span>{t('users.bulk.forceLogoutBtn')}</span>
              </Button>
              <Button
                type='button'
                size='sm'
                variant='secondary'
                className='h-7 gap-1 text-xs'
                onClick={handleExportSelectedCsv}
                data-testid='users-bulk-export-selected-btn'
              >
                <Download className='size-3.5' />
                <span>{t('users.bulk.exportSelectedBtn')}</span>
              </Button>
            </div>
          </div>
        )}

        <div className='rounded-lg border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className='w-9'>
                  <input
                    type='checkbox'
                    checked={allVisibleSelected}
                    onChange={toggleSelectAllVisible}
                    aria-label={t('users.selectAll')}
                    data-testid='users-select-all'
                  />
                </TableHead>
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
                  <TableCell colSpan={8} className='py-8 text-center text-muted-foreground'>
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
                      <TableCell>
                        <input
                          type='checkbox'
                          checked={Boolean(selectedUsersMap[u.uid])}
                          onChange={() => toggleSelectUser(u)}
                          data-testid={`user-select-${u.username}`}
                        />
                      </TableCell>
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
                              onClick={() => setUnlockTarget(u)}
                              title={t('users.unlock')}
                              data-testid={`user-unlock-btn-${u.username}`}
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
                              onClick={() => setUnrestrictTarget(u)}
                              title={t('users.unrestrict')}
                              data-testid={`user-unrestrict-btn-${u.username}`}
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

        {/* Bulk Assign Roles Dialog */}
        <Dialog open={bulkRolesOpen} onOpenChange={setBulkRolesOpen}>
          <DialogContent className='sm:max-w-md' data-testid='users-bulk-roles-dialog'>
            <DialogHeader>
              <DialogTitle>
                {t('users.bulk.assignRolesTitle', { count: selectedUsers.length })}
              </DialogTitle>
              <DialogDescription>{t('users.bulk.assignRolesDesc')}</DialogDescription>
            </DialogHeader>
            <div className='space-y-4 py-1'>
              <div className='space-y-1.5'>
                <Label>{t('users.bulk.modeLabel')}</Label>
                <select
                  value={bulkRolesMode}
                  onChange={(e) =>
                    setBulkRolesMode(e.target.value as 'add' | 'replace' | 'remove')
                  }
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  data-testid='users-bulk-roles-mode'
                >
                  <option value='add'>{t('users.bulk.modes.add')}</option>
                  <option value='replace'>{t('users.bulk.modes.replace')}</option>
                  <option value='remove'>{t('users.bulk.modes.remove')}</option>
                </select>
              </div>
              <div className='space-y-1.5'>
                <Label>{t('users.bulk.rolesLabel')}</Label>
                <RemoteMultiSelect
                  queryKeyPrefix='users-bulk-roles'
                  fetchPage={fetchAdminRoleOptions}
                  values={bulkRoleValues}
                  placeholder={t('users.bulk.rolesLabel')}
                  searchPlaceholder={t('combobox.searchRoles')}
                  testId='users-bulk-roles-select'
                  onChange={(vals) => setBulkRoleValues(vals)}
                />
              </div>
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setBulkRolesOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='button'
                disabled={
                  bulkRolesMut.isPending ||
                  (bulkRolesMode !== 'replace' && bulkRoleValues.length === 0)
                }
                onClick={() => bulkRolesMut.mutate()}
                data-testid='users-bulk-roles-submit'
              >
                {bulkRolesMut.isPending ? t('common.saving') : t('common.confirm')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Bulk Force Logout Dialog (Sudo) */}
        <Dialog open={bulkLogoutOpen} onOpenChange={setBulkLogoutOpen}>
          <DialogContent className='sm:max-w-lg' data-testid='users-bulk-logout-dialog'>
            <DialogHeader>
              <DialogTitle>
                {t('users.bulk.logoutDialogTitle', { count: selectedUsers.length })}
              </DialogTitle>
              <DialogDescription>{t('users.bulk.logoutDialogDesc')}</DialogDescription>
            </DialogHeader>
            <div className='space-y-3'>
              <ElevatedBearerBar description={t('users.bulk.logoutElevatedDesc')} />
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setBulkLogoutOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='button'
                variant='destructive'
                disabled={!bearerToken.trim() || bulkLogoutMut.isPending}
                onClick={() => bulkLogoutMut.mutate()}
                data-testid='users-bulk-logout-confirm'
              >
                {bulkLogoutMut.isPending && <Loader2 className='mr-1.5 size-4 animate-spin' />}
                {t('users.bulk.forceLogoutBtn')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Server CSV Export Dialog (Sudo) */}
        <Dialog open={exportDialogOpen} onOpenChange={setExportDialogOpen}>
          <DialogContent className='sm:max-w-lg' data-testid='users-export-dialog'>
            <DialogHeader>
              <DialogTitle>{t('users.export.dialogTitle')}</DialogTitle>
              <DialogDescription>{t('users.export.dialogDesc')}</DialogDescription>
            </DialogHeader>
            <div className='space-y-3'>
              <ElevatedBearerBar description={t('users.export.elevatedDesc')} />
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setExportDialogOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='button'
                disabled={!bearerToken.trim() || exportingCsv}
                onClick={() => void handleExportServerCsv()}
                data-testid='users-export-confirm-btn'
              >
                {exportingCsv ? (
                  <Loader2 className='mr-1.5 size-4 animate-spin' />
                ) : (
                  <Download className='mr-1.5 size-4' />
                )}
                {t('users.export.downloadBtn')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Bulk Ban / Unban / Unlock ConfirmDialog */}
        <ConfirmDialog
          open={bulkActionConfirm !== null}
          onOpenChange={(o) => !o && setBulkActionConfirm(null)}
          destructive={bulkActionConfirm === 'ban'}
          title={
            bulkActionConfirm === 'ban'
              ? t('users.bulk.banConfirmTitle')
              : bulkActionConfirm === 'unban'
                ? t('users.bulk.unbanConfirmTitle')
                : t('users.bulk.unlockConfirmTitle')
          }
          desc={
            bulkActionConfirm === 'ban'
              ? t('users.bulk.banConfirmDesc', { count: selectedUsers.length })
              : bulkActionConfirm === 'unban'
                ? t('users.bulk.unbanConfirmDesc', { count: selectedUsers.length })
                : t('users.bulk.unlockConfirmDesc', { count: selectedUsers.length })
          }
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          isLoading={bulkModerationMut.isPending}
          handleConfirm={() => bulkActionConfirm && bulkModerationMut.mutate(bulkActionConfirm)}
        >
          {(bulkActionConfirm === 'ban' || bulkActionConfirm === 'unban') && (
            <div className='space-y-1.5'>
              <Label className='text-xs'>{t('users.restrictionReason')}</Label>
              <Input
                value={bulkReason}
                onChange={(e) => setBulkReason(e.target.value)}
                placeholder={t('users.restrictionReasonPlaceholder')}
                data-testid='users-bulk-reason-input'
              />
            </div>
          )}
        </ConfirmDialog>

        {/* Single-row Unrestrict & Unlock ConfirmDialogs */}
        <ConfirmDialog
          open={unrestrictTarget !== null}
          onOpenChange={(o) => !o && setUnrestrictTarget(null)}
          title={t('users.unrestrictConfirmTitle')}
          desc={t('users.unrestrictConfirmDesc', {
            name: unrestrictTarget?.nickname || unrestrictTarget?.username || '',
          })}
          confirmText={t('users.unrestrict')}
          cancelBtnText={t('common.cancel')}
          isLoading={singleActionBusy}
          handleConfirm={() => void handleConfirmUnrestrict()}
        />

        <ConfirmDialog
          open={unlockTarget !== null}
          onOpenChange={(o) => !o && setUnlockTarget(null)}
          title={t('users.unlockConfirmTitle')}
          desc={t('users.unlockConfirmDesc', {
            name: unlockTarget?.nickname || unlockTarget?.username || '',
          })}
          confirmText={t('users.unlock')}
          cancelBtnText={t('common.cancel')}
          isLoading={singleActionBusy}
          handleConfirm={() => void handleConfirmUnlock()}
        />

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
