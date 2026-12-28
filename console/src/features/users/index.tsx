import { useEffect, useRef, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Ban,
  Building2,
  CheckCircle,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Download,
  Eye,
  FileSpreadsheet,
  Flame,
  Landmark,
  Loader2,
  LogOut,
  MoreHorizontal,
  Plus,
  RefreshCw,
  RotateCcw,
  Shield,
  Sparkles,
  Trash2,
  Unlock,
  UserMinus,
  X,
} from 'lucide-react'
import Papa from 'papaparse'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminRoleOptions, fetchAdminTeamOptions } from '@/lib/entity-pickers'
import { formatRelativeTime, formatTimestamp } from '@/lib/format-date'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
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
import { RemoteEntityCombobox, RemoteMultiSelect } from '@/components/remote-entity-combobox'
import { BulkOpResultDialog } from './bulk-op-result-dialog'
import { BulkPurgeDialog } from './bulk-purge-dialog'
import { BulkTeamsDialog } from './bulk-teams-dialog'
import { CsvImportDialog } from './csv-import-dialog'
import { DeleteImpactCard } from './delete-impact-card'
import { OffboardDialog } from './offboard-dialog'
import { generateCompliantPassword } from './password-utils'
import { RecycleBinBanner } from './recycle-bin-banner'
import { UserDetailSheet } from './user-detail-sheet'

type StatusFilter = adminAPI.AdminUserStatusFilter
type SortCol = adminAPI.AdminUserSortBy
type DatePreset = '' | '7d' | '30d' | '90d'

export interface UsersPageSearchState {
  status: StatusFilter
  q: string
  teamId: string
  includeSubteams: boolean
  role: string
  datePreset: DatePreset
  sortBy: SortCol
  sortOrder: 'asc' | 'desc'
  page: number
  pageSize: number
}

const DEFAULT_SEARCH_STATE: UsersPageSearchState = {
  status: '',
  q: '',
  teamId: '',
  includeSubteams: false,
  role: '',
  datePreset: '',
  sortBy: 'uid',
  sortOrder: 'asc',
  page: 1,
  pageSize: 20,
}

interface UsersPageProps {
  searchState?: UsersPageSearchState
  onSearchStateChange?: (patch: Partial<UsersPageSearchState>) => void
  onOpenRetentionConfig?: () => void
}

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

function sanitizeCsvCell(val: string): string {
  if (!val) return ''
  const first = val[0]
  if (first === '=' || first === '+' || first === '-' || first === '@' || first === '\t' || first === '\r') {
    return `'${val}`
  }
  return val
}

function computeCreatedAfter(preset: DatePreset, nowMs: number): string | undefined {
  if (!preset) return undefined
  const days = preset === '7d' ? 7 : preset === '30d' ? 30 : 90
  return new Date(nowMs - days * 86_400_000).toISOString()
}

export function UsersPage({
  searchState,
  onSearchStateChange,
  onOpenRetentionConfig,
}: UsersPageProps = {}) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const currentUserUid = useAuthStore((s) => s.profile?.uid)
  const canWriteUsers = useAuthStore((s) => s.hasPermission('admin.users.write'))
  const canDeleteUsers = useAuthStore((s) => s.hasPermission('admin.users.delete'))
  const canPurgeUsers = useAuthStore((s) => s.hasPermission('admin.users.purge'))
  const canAssignRoles = useAuthStore(
    (s) => s.hasPermission('admin.rbac.users.write') || s.hasPermission('admin.rbac.write'),
  )
  const canModerateAccounts = useAuthStore((s) => s.hasPermission('admin.accounts.moderate'))
  const canManageTeams = useAuthStore((s) => s.hasPermission('admin.teams.write'))

  const [localSearch, setLocalSearch] = useState<UsersPageSearchState>(DEFAULT_SEARCH_STATE)
  const state = searchState ?? localSearch
  const patchState = (patch: Partial<UsersPageSearchState>) => {
    if (onSearchStateChange) {
      onSearchStateChange(patch)
    } else {
      setLocalSearch((prev) => ({ ...prev, ...patch }))
    }
  }

  const [searchInput, setSearchInput] = useState(state.q)
  const searchDebounceRef = useRef<number | null>(null)
  const [filterTeamLabel, setFilterTeamLabel] = useState('')

  useEffect(() => {
    return () => {
      if (searchDebounceRef.current !== null) {
        window.clearTimeout(searchDebounceRef.current)
      }
    }
  }, [])

  const handleSearchInputChange = (val: string) => {
    setSearchInput(val)
    if (searchDebounceRef.current !== null) {
      window.clearTimeout(searchDebounceRef.current)
    }
    searchDebounceRef.current = window.setTimeout(() => {
      patchState({ q: val.trim(), page: 1 })
    }, 300)
  }

  const [nowMs, setNowMs] = useState(() => Date.now())
  useEffect(() => {
    const timer = window.setInterval(() => setNowMs(Date.now()), 60_000)
    return () => window.clearInterval(timer)
  }, [])

  // Create user modal state
  const [createOpen, setCreateOpen] = useState(false)
  const [csvOpen, setCsvOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [username, setUsername] = useState('')
  const [nickname, setNickname] = useState('')
  const [password, setPassword] = useState('')
  const [createMustChangeOverride, setCreateMustChangeOverride] = useState<boolean | null>(null)
  const [selectedRoles, setSelectedRoles] = useState<string[]>([])
  const [selectedTeamIds, setSelectedTeamIds] = useState<string[]>([])
  const [selectedTeamLabels, setSelectedTeamLabels] = useState<Record<string, string>>({})
  const [teamRole, setTeamRole] = useState<'member' | 'manager' | 'owner'>('member')
  const [createDepartment, setCreateDepartment] = useState('')
  const [createJobTitle, setCreateJobTitle] = useState('')

  const resetCreateForm = () => {
    setEmail('')
    setUsername('')
    setNickname('')
    setPassword('')
    setCreateMustChangeOverride(null)
    setSelectedRoles([])
    setSelectedTeamIds([])
    setSelectedTeamLabels({})
    setTeamRole('member')
    setCreateDepartment('')
    setCreateJobTitle('')
  }

  const [rolesModalUser, setRolesModalUser] = useState<adminAPI.UserProfile | null>(null)
  const [editRoleNames, setEditRoleNames] = useState<string[]>([])

  const [restrictModalUser, setRestrictModalUser] = useState<adminAPI.UserProfile | null>(null)
  const [restrictState, setRestrictState] = useState<'banned' | 'muted'>('banned')
  const [restrictDuration, setRestrictDuration] = useState('0')
  const [restrictReason, setRestrictReason] = useState('')

  // Single-row high-risk confirmations
  const [unrestrictTarget, setUnrestrictTarget] = useState<adminAPI.UserProfile | null>(null)
  const [unlockTarget, setUnlockTarget] = useState<adminAPI.UserProfile | null>(null)
  const [softDeleteTarget, setSoftDeleteTarget] = useState<adminAPI.UserProfile | null>(null)
  const [softDeleteReason, setSoftDeleteReason] = useState('')
  const [restoreTarget, setRestoreTarget] = useState<adminAPI.UserProfile | null>(null)
  const [purgeTarget, setPurgeTarget] = useState<adminAPI.UserProfile | null>(null)
  const [purgeConfirmUsername, setPurgeConfirmUsername] = useState('')
  const [purgeReason, setPurgeReason] = useState('')
  const [singleActionBusy, setSingleActionBusy] = useState(false)

  // Multi-select bulk operations
  const [selectedUsersMap, setSelectedUsersMap] = useState<Record<number, adminAPI.UserProfile>>({})
  const [bulkRolesOpen, setBulkRolesOpen] = useState(false)
  const [bulkRolesMode, setBulkRolesMode] = useState<'add' | 'replace' | 'remove'>('add')
  const [bulkRoleValues, setBulkRoleValues] = useState<string[]>([])
  const [bulkTeamsOpen, setBulkTeamsOpen] = useState(false)
  const [bulkPurgeOpen, setBulkPurgeOpen] = useState(false)
  const [bulkActionConfirm, setBulkActionConfirm] = useState<
    'ban' | 'mute' | 'unban' | 'unmute' | 'unlock' | 'soft_delete' | 'restore' | null
  >(null)
  const [bulkReason, setBulkReason] = useState('')
  const [bulkDuration, setBulkDuration] = useState('0')
  const [bulkLogoutOpen, setBulkLogoutOpen] = useState(false)

  // Actionable bulk operation result dialog
  const [bulkResultModal, setBulkResultModal] = useState<{
    title: string
    result: adminAPI.BulkUserOpResult
    labels: Record<number, string>
  } | null>(null)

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
  const [onlineOnly, setOnlineOnly] = useState(false)

  const isRecycleBin = state.status === 'soft_deleted'

  const presenceQ = useQuery({
    queryKey: ['admin-online-presence'],
    queryFn: () => adminAPI.getAdminOnlinePresence(),
    refetchInterval: 30_000,
    retry: false,
  })

  const usersQ = useQuery({
    queryKey: [
      'admin-users',
      state.q,
      state.status,
      state.teamId,
      state.includeSubteams,
      state.role,
      state.datePreset,
      state.sortBy,
      state.sortOrder,
      state.page,
      state.pageSize,
      onlineOnly,
    ],
    queryFn: () =>
      adminAPI.listAdminUsers({
        q: state.q || undefined,
        status: state.status || undefined,
        teamId: state.teamId || undefined,
        includeSubteams: state.teamId && state.includeSubteams ? true : undefined,
        role: state.role || undefined,
        online: onlineOnly || undefined,
        createdAfter: computeCreatedAfter(state.datePreset, Date.now()),
        sortBy: state.sortBy,
        sortOrder: state.sortOrder,
        page: state.page,
        pageSize: state.pageSize,
      }),
    placeholderData: keepPreviousData,
  })

  const loginCfgQ = useQuery({
    queryKey: ['rc-namespace', 'security.login'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('security.login'),
    enabled: createOpen || purgeTarget !== null || bulkPurgeOpen,
    retry: false,
  })
  const requireTeamOnAdminCreate = Boolean(loginCfgQ.data?.values?.requireTeamOnAdminCreate)
  const defaultRequirePwdChangeOnCreate =
    typeof loginCfgQ.data?.values?.requirePasswordChangeOnAdminCreate === 'boolean'
      ? loginCfgQ.data.values.requirePasswordChangeOnAdminCreate
      : true
  const createMustChangePassword = createMustChangeOverride ?? defaultRequirePwdChangeOnCreate
  const maxBatchPurgeUsers =
    typeof loginCfgQ.data?.values?.adminBatchPurgeMaxUsers === 'number' &&
    loginCfgQ.data.values.adminBatchPurgeMaxUsers > 0
      ? loginCfgQ.data.values.adminBatchPurgeMaxUsers
      : 50

  const purgeImpactQ = useQuery({
    queryKey: ['admin-user-delete-impact', purgeTarget?.uid],
    queryFn: () => adminAPI.getUserDeleteImpact(purgeTarget!.uid),
    enabled: purgeTarget !== null,
    retry: false,
  })

  const rbacRolesQ = useQuery({
    queryKey: ['rbac-roles'],
    queryFn: () => adminAPI.listRbacRoles(),
  })

  const invalidateUserLists = () => {
    void qc.invalidateQueries({ queryKey: ['admin-users'] })
    void qc.invalidateQueries({ queryKey: ['admin-recycle-bin-summary'] })
    void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
  }

  const handleBulkResult = (title: string, res: adminAPI.BulkUserOpResult) => {
    const succeeded = res.succeededUids?.length ?? 0
    const failed = res.failed?.length ?? 0
    const labels: Record<number, string> = {}
    for (const u of Object.values(selectedUsersMap)) {
      labels[u.uid] = u.nickname || u.username
    }
    if (failed > 0) {
      toast.warning(t('users.bulk.resultToast', { succeeded, failed }))
      setBulkResultModal({ title, result: res, labels })
    } else {
      toast.success(t('users.bulk.resultToast', { succeeded, failed }))
    }
  }

  const createMut = useMutation({
    mutationFn: adminAPI.adminCreateUser,
    onSuccess: () => {
      toast.success(t('users.created'))
      setCreateOpen(false)
      resetCreateForm()
      invalidateUserLists()
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const softDeleteMut = useMutation({
    mutationFn: ({ uid, reason }: { uid: number; reason?: string }) =>
      adminAPI.softDeleteUser(uid, { reason }),
    onSuccess: () => {
      toast.success(t('users.softDelete.successToast'))
      setSoftDeleteTarget(null)
      setSoftDeleteReason('')
      invalidateUserLists()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const restoreMut = useMutation({
    mutationFn: (uid: number) => adminAPI.restoreUser(uid),
    onSuccess: () => {
      toast.success(t('users.restore.successToast'))
      setRestoreTarget(null)
      invalidateUserLists()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const purgeMut = useMutation({
    mutationFn: ({
      uid,
      confirmUsername,
      reason,
    }: {
      uid: number
      confirmUsername: string
      reason?: string
    }) => {
      const tok = bearerToken.trim()
      if (!tok) return Promise.reject(new Error(t('elevated.unlockRequired')))
      return adminAPI.purgeUser(uid, tok, { confirmUsername, reason })
    },
    onSuccess: () => {
      toast.success(t('users.purge.successToast'))
      setPurgeTarget(null)
      setPurgeConfirmUsername('')
      setPurgeReason('')
      invalidateUserLists()
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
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
      invalidateUserLists()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const bulkRolesMut = useMutation({
    mutationFn: () =>
      adminAPI.bulkAssignUserRoles({
        uids: Object.values(selectedUsersMap).map((u) => u.uid),
        roleIds: bulkRoleValues,
        mode: bulkRolesMode,
      }),
    onSuccess: (res) => {
      handleBulkResult(t('users.bulk.assignRolesBtn'), res)
      setBulkRolesOpen(false)
      setBulkRoleValues([])
      if ((res.failed?.length ?? 0) === 0) setSelectedUsersMap({})
      invalidateUserLists()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const bulkModerationMut = useMutation({
    mutationFn: async (
      kind: 'ban' | 'mute' | 'unban' | 'unmute' | 'unlock' | 'soft_delete' | 'restore',
    ) => {
      const uids = Object.values(selectedUsersMap).map((u) => u.uid)
      if (kind === 'unlock') return adminAPI.bulkUnlockUsers(uids)
      if (kind === 'soft_delete') {
        return adminAPI.bulkSoftDeleteUsers({
          uids,
          reason: bulkReason.trim() || undefined,
        })
      }
      if (kind === 'restore') return adminAPI.bulkRestoreUsers(uids)
      return adminAPI.bulkRestrictUsers({
        uids,
        action: kind,
        reason: bulkReason.trim() || undefined,
        ...((kind === 'ban' || kind === 'mute') && Number(bulkDuration) > 0
          ? { expiresAt: new Date(Date.now() + Number(bulkDuration) * 1000).toISOString() }
          : {}),
      })
    },
    onSuccess: (res, kind) => {
      const labelMap: Record<typeof kind, string> = {
        ban: t('users.bulk.banBtn'),
        mute: t('users.bulk.muteBtn'),
        unban: t('users.bulk.unbanBtn'),
        unmute: t('users.bulk.unmuteBtn'),
        unlock: t('users.bulk.unlockBtn'),
        soft_delete: t('users.bulk.softDeleteBtn'),
        restore: t('users.bulkRestore.btn'),
      }
      handleBulkResult(labelMap[kind], res)
      setBulkActionConfirm(null)
      setBulkReason('')
      setBulkDuration('0')
      if ((res.failed?.length ?? 0) === 0) setSelectedUsersMap({})
      invalidateUserLists()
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
      invalidateUserLists()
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
      invalidateUserLists()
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
      invalidateUserLists()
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
        username: sanitizeCsvCell(u.username),
        nickname: sanitizeCsvCell(u.nickname || ''),
        email: sanitizeCsvCell(u.email || ''),
        teams: sanitizeCsvCell((u.teams ?? []).map((tm) => tm.name).join(';')),
        department: sanitizeCsvCell(u.department || ''),
        jobTitle: sanitizeCsvCell(u.jobTitle || ''),
        status: u.restrictionState || 'active',
        lifecycleState: u.lifecycleState || 'active',
        mfaEnabled: Boolean(u.mfaEnabled),
        roles: sanitizeCsvCell((u.roles ?? []).join(';')),
        createdAt: u.createdAt || '',
        deletedAt: u.deletedAt || '',
        scheduledPurgeAt: u.scheduledPurgeAt || '',
      })),
    )
    triggerBlobDownload(
      new Blob(['\uFEFF' + csv], { type: 'text/csv;charset=utf-8' }),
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
        status: state.status || undefined,
        q: state.q || undefined,
        role: state.role || undefined,
        teamId: state.teamId || undefined,
        includeSubteams: state.teamId && state.includeSubteams ? true : undefined,
        createdAfter: computeCreatedAfter(state.datePreset, Date.now()),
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
  const visibleSelectedCount = users.filter((u) => Boolean(selectedUsersMap[u.uid])).length
  const allVisibleSelected = users.length > 0 && visibleSelectedCount === users.length
  const someVisibleSelected = visibleSelectedCount > 0 && !allVisibleSelected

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

  const handleSelectFailedRows = (failedUids: number[]) => {
    const failedSet = new Set(failedUids)
    setSelectedUsersMap((prev) => {
      const next: Record<number, adminAPI.UserProfile> = {}
      for (const [k, v] of Object.entries(prev)) {
        if (failedSet.has(Number(k))) next[Number(k)] = v
      }
      for (const u of users) {
        if (failedSet.has(u.uid)) next[u.uid] = u
      }
      return next
    })
  }

  const filterOptions: Array<{ value: StatusFilter; label: string }> = [
    { value: '', label: t('users.filterAll') },
    { value: 'active', label: t('users.statusActive') },
    { value: 'muted', label: t('users.statusMuted') },
    { value: 'banned', label: t('users.statusBanned') },
    { value: 'locked', label: t('users.statusLocked') },
    { value: 'mfa_enabled', label: t('users.statusMfaEnabled') },
    { value: 'mfa_disabled', label: t('users.statusMfaDisabled') },
    { value: 'deactivating', label: t('users.statusDeactivating') },
    { value: 'memorialized', label: t('users.statusMemorialized') },
    { value: 'soft_deleted', label: t('users.statusSoftDeleted') },
    { value: 'anonymized', label: t('users.statusAnonymized') },
    { value: 'all', label: t('users.filterIncludeDeleted') },
  ]

  const hasActiveFilters = Boolean(
    state.q || state.teamId || state.role || state.datePreset || onlineOnly,
  )

  const handleStatusSwitch = (nextStatus: StatusFilter) => {
    const switchingBin = (nextStatus === 'soft_deleted') !== (state.status === 'soft_deleted')
    if (switchingBin) {
      setSelectedUsersMap({})
    }
    const nextSortBy: SortCol =
      nextStatus === 'soft_deleted' && (state.sortBy === 'uid' || state.sortBy === 'createdAt')
        ? 'deletedAt'
        : nextStatus !== 'soft_deleted' &&
            (state.sortBy === 'deletedAt' || state.sortBy === 'scheduledPurgeAt')
          ? 'uid'
          : state.sortBy
    const nextSortOrder: 'asc' | 'desc' =
      nextStatus === 'soft_deleted' && nextSortBy === 'deletedAt' ? 'desc' : state.sortOrder
    patchState({ status: nextStatus, sortBy: nextSortBy, sortOrder: nextSortOrder, page: 1 })
  }

  const toggleSort = (col: SortCol) => {
    if (state.sortBy === col) {
      patchState({ sortOrder: state.sortOrder === 'asc' ? 'desc' : 'asc', page: 1 })
    } else {
      patchState({
        sortBy: col,
        sortOrder: col === 'createdAt' || col === 'deletedAt' ? 'desc' : 'asc',
        page: 1,
      })
    }
  }

  const renderSortIcon = (col: SortCol) => {
    if (state.sortBy !== col) return <ArrowUpDown className='size-3 opacity-50' />
    return state.sortOrder === 'asc' ? <ArrowUp className='size-3' /> : <ArrowDown className='size-3' />
  }

  const renderPurgeCountdown = (scheduledPurgeAt?: string | null) => {
    if (!scheduledPurgeAt) return <span className='text-muted-foreground'>—</span>
    const ts = Date.parse(scheduledPurgeAt)
    if (Number.isNaN(ts)) return <span className='font-mono text-[11px]'>{scheduledPurgeAt}</span>
    const diffMs = ts - nowMs
    const daysLeft = Math.ceil(diffMs / 86_400_000)
    const expired = diffMs <= 0
    const urgent = !expired && daysLeft <= 7
    return (
      <div className='space-y-0.5'>
        <div className='font-mono text-[11px] text-foreground'>
          {formatTimestamp(scheduledPurgeAt, i18n.language)}
        </div>
        {expired ? (
          <Badge variant='destructive' className='h-4 px-1.5 text-[10px]'>
            {t('users.recycleBin.expiredLabel')}
          </Badge>
        ) : urgent ? (
          <Badge
            variant='outline'
            className='h-4 border-amber-500/40 bg-amber-500/10 px-1.5 text-[10px] text-amber-800 dark:text-amber-300'
          >
            <Clock className='mr-0.5 size-2.5' />
            {t('users.recycleBin.daysLeft', { days: daysLeft })}
          </Badge>
        ) : (
          <div className='text-[10px] text-muted-foreground'>
            {t('users.recycleBin.daysLeft', { days: daysLeft })}
          </div>
        )}
      </div>
    )
  }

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
    const stateVal = u.restrictionState || 'none'
    const lifecycle = u.lifecycleState || 'active'
    return (
      <div className='flex flex-wrap items-center gap-1'>
        {lifecycle === 'soft_deleted' ? (
          <Badge
            variant='destructive'
            className='text-[11px]'
            data-testid={`user-soft-deleted-${u.username}`}
          >
            {t('users.statusSoftDeleted')}
          </Badge>
        ) : lifecycle === 'anonymized' ? (
          <Badge variant='outline' className='text-[11px] text-muted-foreground'>
            {t('users.statusAnonymized')}
          </Badge>
        ) : stateVal === 'banned' ? (
          <Badge variant='destructive' className='text-[11px]'>
            {t('users.statusBanned')}
          </Badge>
        ) : stateVal === 'muted' ? (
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
        {u.mustChangePassword && lifecycle === 'active' && (
          <Badge
            variant='outline'
            className='border-amber-500/40 bg-amber-500/10 text-[10px] text-amber-700 dark:text-amber-300'
          >
            {t('users.detail.mustChangePasswordBadge')}
          </Badge>
        )}
        {lifecycle === 'deactivating' && (
          <Badge variant='secondary' className='text-[11px] text-amber-700 dark:text-amber-300'>
            {t('users.statusDeactivating')}
          </Badge>
        )}
        {lifecycle === 'memorialized' && (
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

  const colCount = isRecycleBin ? 10 : 9

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-5'>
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
            {canWriteUsers && (
              <>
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
              </>
            )}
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
                onClick={async () => {
                  const ok = await copyTextToClipboard(lastExport.sha256)
                  if (ok) toast.success(t('common.copied'))
                  else toast.error(t('common.error'))
                }}
              >
                <Copy className='mr-1.5 size-3.5' />
                {t('auditLogs.copySha256')}
              </Button>
            )}
          </div>
        )}

        {/* Status pills */}
        <div className='space-y-3'>
          <div className='flex flex-wrap items-center gap-1.5' data-testid='users-status-filters'>
            {filterOptions.map((opt) => (
              <Button
                key={opt.value || 'default'}
                size='sm'
                variant={state.status === opt.value ? 'default' : 'outline'}
                onClick={() => handleStatusSwitch(opt.value)}
              >
                {opt.label}
              </Button>
            ))}
          </div>

          {/* Search + Team + Role + DateRange filter bar */}
          <div className='flex flex-wrap items-center gap-2'>
            <Input
              value={searchInput}
              onChange={(e) => handleSearchInputChange(e.target.value)}
              placeholder={t('users.searchPlaceholder')}
              className='h-9 w-full sm:w-64'
              data-testid='users-search-input'
            />
            <div className='w-52'>
              <RemoteEntityCombobox
                queryKeyPrefix='users-filter-team'
                fetchPage={fetchAdminTeamOptions}
                value={state.teamId}
                selectedLabel={filterTeamLabel}
                onChange={(val, opt) => {
                  setFilterTeamLabel(opt?.label ?? '')
                  patchState({ teamId: val, includeSubteams: val ? state.includeSubteams : false, page: 1 })
                }}
                placeholder={t('users.filters.teamPlaceholder')}
                searchPlaceholder={t('combobox.searchTeams')}
                testId='users-filter-team'
              />
            </div>
            {state.teamId && (
              <label className='flex cursor-pointer items-center gap-1.5 rounded-md border px-2.5 py-1.5 text-xs'>
                <Switch
                  checked={state.includeSubteams}
                  onCheckedChange={(checked) => patchState({ includeSubteams: checked, page: 1 })}
                  data-testid='users-filter-subteams'
                />
                <span>{t('users.filters.includeSubteams')}</span>
              </label>
            )}
            {allRoles.length > 0 && (
              <Select
                value={state.role || '__all__'}
                onValueChange={(v) => patchState({ role: v === '__all__' ? '' : v, page: 1 })}
              >
                <SelectTrigger className='h-9 w-40' data-testid='users-filter-role'>
                  <SelectValue placeholder={t('users.filters.rolePlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='__all__'>{t('users.filters.allRoles')}</SelectItem>
                  {allRoles.map((r) => (
                    <SelectItem key={r.roleId} value={r.name}>
                      {r.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            <Select
              value={state.datePreset || '__all__'}
              onValueChange={(v) =>
                patchState({ datePreset: (v === '__all__' ? '' : v) as DatePreset, page: 1 })
              }
            >
              <SelectTrigger className='h-9 w-40' data-testid='users-filter-date'>
                <SelectValue placeholder={t('users.filters.datePlaceholder')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value='__all__'>{t('users.filters.dateAll')}</SelectItem>
                <SelectItem value='7d'>{t('users.filters.date7d')}</SelectItem>
                <SelectItem value='30d'>{t('users.filters.date30d')}</SelectItem>
                <SelectItem value='90d'>{t('users.filters.date90d')}</SelectItem>
              </SelectContent>
            </Select>
            <Button
              type='button'
              size='sm'
              variant={onlineOnly ? 'default' : 'outline'}
              className='h-9 gap-1.5 text-xs'
              onClick={() => {
                setOnlineOnly((prev) => !prev)
                patchState({ page: 1 })
              }}
              data-testid='users-online-only-btn'
            >
              <span
                className={`inline-block size-2 rounded-full ${
                  onlineOnly ? 'bg-emerald-300' : 'bg-emerald-500'
                }`}
              />
              <span className='tabular-nums'>
                {t('users.presence.onlineOnly', {
                  count: presenceQ.isSuccess && presenceQ.data ? presenceQ.data.totalOnlineUsers : '—',
                })}
              </span>
            </Button>
            {hasActiveFilters && (
              <Button
                type='button'
                size='sm'
                variant='ghost'
                className='h-9 gap-1 text-xs text-muted-foreground'
                onClick={() => {
                  setSearchInput('')
                  setFilterTeamLabel('')
                  setOnlineOnly(false)
                  patchState({ q: '', teamId: '', includeSubteams: false, role: '', datePreset: '', page: 1 })
                }}
                data-testid='users-clear-filters-btn'
              >
                <X className='size-3.5' />
                <span>{t('users.filters.clearAll')}</span>
              </Button>
            )}
          </div>
        </div>

        {/* Recycle Bin Summary Banner */}
        {isRecycleBin && (
          <RecycleBinBanner
            canPurgeUsers={canPurgeUsers}
            onOpenRetentionConfig={onOpenRetentionConfig}
            onCompleted={(res) => {
              handleBulkResult(t('users.recycleBin.purgeExpiredTitle'), res)
              if ((res.failed?.length ?? 0) === 0) setSelectedUsersMap({})
            }}
          />
        )}

        {/* Query error banner */}
        {usersQ.isError && (
          <Alert variant='destructive' data-testid='users-error-alert'>
            <AlertCircle className='size-4' />
            <AlertTitle>{t('common.error')}</AlertTitle>
            <AlertDescription className='flex flex-wrap items-center justify-between gap-2'>
              <span>{parseAdminError(usersQ.error).message}</span>
              <Button size='sm' variant='outline' onClick={() => void usersQ.refetch()}>
                <RefreshCw className='mr-1.5 size-3.5' />
                {t('common.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        )}

        {/* Context-Aware Sticky Bulk Action Bar */}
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
              {isRecycleBin ? (
                <>
                  {canDeleteUsers && (
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      className='h-7 gap-1 text-xs text-emerald-700 dark:text-emerald-300'
                      onClick={() => setBulkActionConfirm('restore')}
                      data-testid='users-bulk-restore-btn'
                    >
                      <RotateCcw className='size-3.5' />
                      <span>{t('users.bulkRestore.btn')}</span>
                    </Button>
                  )}
                  {canPurgeUsers && (
                    <Button
                      type='button'
                      size='sm'
                      variant='destructive'
                      className='h-7 gap-1 text-xs'
                      onClick={() => setBulkPurgeOpen(true)}
                      data-testid='users-bulk-purge-btn'
                    >
                      <Flame className='size-3.5' />
                      <span>{t('users.bulkPurge.btn')}</span>
                    </Button>
                  )}
                </>
              ) : (
                <>
                  {canAssignRoles && (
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
                  )}
                  {canManageTeams && (
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      className='h-7 gap-1 text-xs'
                      onClick={() => setBulkTeamsOpen(true)}
                      data-testid='users-bulk-teams-btn'
                    >
                      <Building2 className='size-3.5' />
                      <span>{t('users.bulkTeams.btn')}</span>
                    </Button>
                  )}
                  {canModerateAccounts && (
                    <>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        className='h-7 gap-1 text-xs text-destructive'
                        onClick={() => {
                          setBulkReason('')
                          setBulkDuration('0')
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
                        className='h-7 gap-1 text-xs text-amber-700 dark:text-amber-300'
                        onClick={() => {
                          setBulkReason('')
                          setBulkDuration('0')
                          setBulkActionConfirm('mute')
                        }}
                        data-testid='users-bulk-mute-btn'
                      >
                        <Ban className='size-3.5' />
                        <span>{t('users.bulk.muteBtn')}</span>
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
                    </>
                  )}
                  {canDeleteUsers && (
                    <Button
                      type='button'
                      size='sm'
                      variant='destructive'
                      className='h-7 gap-1 text-xs'
                      onClick={() => {
                        setBulkReason('')
                        setBulkActionConfirm('soft_delete')
                      }}
                      data-testid='users-bulk-soft-delete-btn'
                    >
                      <Trash2 className='size-3.5' />
                      <span>{t('users.bulk.softDeleteBtn')}</span>
                    </Button>
                  )}
                </>
              )}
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
                  <Checkbox
                    checked={
                      allVisibleSelected
                        ? true
                        : someVisibleSelected
                          ? 'indeterminate'
                          : false
                    }
                    onCheckedChange={toggleSelectAllVisible}
                    aria-label={t('users.selectAll')}
                    data-testid='users-select-all'
                  />
                </TableHead>
                <TableHead className='w-20'>
                  <button
                    type='button'
                    onClick={() => toggleSort('uid')}
                    className='inline-flex items-center gap-1 hover:text-foreground'
                    data-testid='users-sort-uid'
                  >
                    <span>{t('users.uidCol')}</span>
                    {renderSortIcon('uid')}
                  </button>
                </TableHead>
                <TableHead>{t('users.accountCol')}</TableHead>
                <TableHead>{t('common.status')}</TableHead>
                <TableHead>{t('users.mfaCol')}</TableHead>
                <TableHead>{t('users.deptCol')}</TableHead>
                <TableHead>{t('users.rolesCol')}</TableHead>
                {isRecycleBin ? (
                  <>
                    <TableHead>
                      <button
                        type='button'
                        onClick={() => toggleSort('deletedAt')}
                        className='inline-flex items-center gap-1 hover:text-foreground'
                        data-testid='users-sort-deleted-at'
                      >
                        <span>{t('users.detail.deletedAt')}</span>
                        {renderSortIcon('deletedAt')}
                      </button>
                    </TableHead>
                    <TableHead>
                      <button
                        type='button'
                        onClick={() => toggleSort('scheduledPurgeAt')}
                        className='inline-flex items-center gap-1 hover:text-foreground'
                        data-testid='users-sort-scheduled-purge'
                      >
                        <span>{t('users.detail.scheduledPurgeAt')}</span>
                        {renderSortIcon('scheduledPurgeAt')}
                      </button>
                    </TableHead>
                  </>
                ) : (
                  <TableHead>
                    <button
                      type='button'
                      onClick={() => toggleSort('createdAt')}
                      className='inline-flex items-center gap-1 hover:text-foreground'
                      data-testid='users-sort-created-at'
                    >
                      <span>{t('users.registeredAtCol')}</span>
                      {renderSortIcon('createdAt')}
                    </button>
                  </TableHead>
                )}
                <TableHead className='text-right'>{t('common.actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody
              className={cn(
                'transition-opacity duration-150',
                usersQ.isFetching && !usersQ.isLoading && 'opacity-70',
              )}
            >
              {usersQ.isLoading ? (
                Array.from({ length: 5 }).map((_, idx) => (
                  <TableRow key={`skeleton-${idx}`}>
                    {Array.from({ length: colCount }).map((__, cellIdx) => (
                      <TableCell key={`sk-${idx}-${cellIdx}`}>
                        <Skeleton className='h-5 w-full' />
                      </TableCell>
                    ))}
                  </TableRow>
                ))
              ) : users.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={colCount} className='py-10 text-center text-muted-foreground'>
                    <div className='flex flex-col items-center gap-2'>
                      <span>{isRecycleBin ? t('users.recycleBin.empty') : t('common.empty')}</span>
                      {hasActiveFilters && (
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          onClick={() => {
                            setSearchInput('')
                            setFilterTeamLabel('')
                            setOnlineOnly(false)
                            patchState({
                              q: '',
                              teamId: '',
                              includeSubteams: false,
                              role: '',
                              datePreset: '',
                              page: 1,
                            })
                          }}
                        >
                          {t('users.filters.clearAll')}
                        </Button>
                      )}
                    </div>
                  </TableCell>
                </TableRow>
              ) : (
                users.map((u) => {
                  const isLocked = Boolean(u.lockedUntil && Date.parse(u.lockedUntil) > nowMs)
                  const isRestricted =
                    u.restrictionState === 'banned' || u.restrictionState === 'muted'
                  const isSoftDeleted = u.lifecycleState === 'soft_deleted'
                  const isSelf = currentUserUid === u.uid
                  return (
                    <TableRow key={u.accountId} data-testid={`user-row-${u.username}`}>
                      <TableCell>
                        <Checkbox
                          checked={Boolean(selectedUsersMap[u.uid])}
                          onCheckedChange={() => toggleSelectUser(u)}
                          aria-label={u.username}
                          data-testid={`user-select-${u.username}`}
                        />
                      </TableCell>
                      <TableCell className='font-mono text-xs tabular-nums'>{u.uid}</TableCell>
                      <TableCell>
                        <button
                          type='button'
                          onClick={() => setDetailUser(u)}
                          className='text-left hover:underline'
                        >
                          <div className='flex items-center gap-1.5 font-medium'>
                            <span
                              className={`inline-block size-2 shrink-0 rounded-full ${
                                u.isOnline ? 'bg-emerald-500' : 'bg-muted-foreground/30'
                              }`}
                              title={
                                u.isOnline
                                  ? t('users.presence.onlineTooltip', {
                                      surfaces: (u.onlineSurfaces ?? ['web']).join(', '),
                                      connections: u.onlineConnections ?? 1,
                                    })
                                  : t('users.presence.offline')
                              }
                            />
                            <span>{u.nickname || u.username}</span>
                            {u.isOnline && (u.onlineSurfaces?.length ?? 0) > 0 && (
                              <Badge
                                variant='outline'
                                className='h-4 border-emerald-500/40 bg-emerald-500/10 px-1 text-[9px] text-emerald-700 dark:text-emerald-300'
                              >
                                {u.onlineSurfaces!.join('·')}
                              </Badge>
                            )}
                          </div>
                        </button>
                        <div
                          className='text-xs text-muted-foreground'
                          title={u.accountId}
                        >
                          @{u.username} · {u.email}
                        </div>
                        {u.lastLoginAt && (
                          <div className='text-[11px] text-muted-foreground/80'>
                            {t('users.presence.lastLogin')}:{' '}
                            {formatTimestamp(u.lastLoginAt, i18n.language)}
                            {u.activeSessionCount ? ` · ${u.activeSessionCount}` : ''}
                          </div>
                        )}
                      </TableCell>
                      <TableCell>
                        {renderStatusBadges(u)}
                        {u.deleteReason && isSoftDeleted && (
                          <p className='mt-0.5 max-w-[180px] truncate text-[11px] text-destructive/80'>
                            {u.deleteReason}
                          </p>
                        )}
                        {u.restrictionReason && !isSoftDeleted && (
                          <p className='mt-0.5 max-w-[180px] truncate text-[11px] text-muted-foreground'>
                            {u.restrictionReason}
                          </p>
                        )}
                      </TableCell>
                      <TableCell>{renderMfaBadge(u)}</TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        {(u.teams ?? []).length > 0 ? (
                          <div className='flex flex-wrap gap-1'>
                            {(u.teams ?? []).map((tm) => (
                              <Badge
                                key={tm.teamId}
                                variant='outline'
                                className='gap-1 text-[10px]'
                              >
                                {tm.kind === 'organization' ? (
                                  <Landmark className='size-2.5 text-primary' />
                                ) : (
                                  <Building2 className='size-2.5' />
                                )}
                                <span>{tm.name}</span>
                              </Badge>
                            ))}
                          </div>
                        ) : (
                          <span>{[u.department, u.jobTitle].filter(Boolean).join(' / ') || '—'}</span>
                        )}
                      </TableCell>
                      <TableCell>
                        <div className='flex flex-wrap gap-1'>
                          {(u.roles ?? []).length === 0 ? (
                            <Badge variant='outline' className='text-xs' title='user'>
                              {t('rbac.builtinRoles.user', { defaultValue: 'user' })}
                            </Badge>
                          ) : (
                            (u.roles ?? []).map((r) => (
                              <Badge key={r} variant='secondary' className='text-xs' title={r}>
                                {t(`rbac.builtinRoles.${r}`, { defaultValue: r })}
                              </Badge>
                            ))
                          )}
                        </div>
                      </TableCell>
                      {isRecycleBin ? (
                        <>
                          <TableCell className='whitespace-nowrap text-xs text-muted-foreground'>
                            <div className='font-mono text-[11px] text-foreground'>
                              {formatTimestamp(u.deletedAt, i18n.language)}
                            </div>
                            {u.deletedAt && (
                              <div className='text-[10px] text-muted-foreground'>
                                {formatRelativeTime(u.deletedAt, i18n.language)}
                              </div>
                            )}
                          </TableCell>
                          <TableCell className='whitespace-nowrap text-xs'>
                            {renderPurgeCountdown(u.scheduledPurgeAt)}
                          </TableCell>
                        </>
                      ) : (
                        <TableCell
                          className='whitespace-nowrap text-xs text-muted-foreground'
                          title={u.createdAt || undefined}
                          data-testid={`user-created-at-${u.username}`}
                        >
                          <div className='font-mono text-[11px] text-foreground'>
                            {formatTimestamp(u.createdAt, i18n.language)}
                          </div>
                          {u.createdAt && (
                            <div className='text-[10px] text-muted-foreground'>
                              {formatRelativeTime(u.createdAt, i18n.language)}
                            </div>
                          )}
                        </TableCell>
                      )}
                      <TableCell className='text-right'>
                        <div className='flex flex-wrap justify-end gap-1'>
                          <Button
                            size='sm'
                            variant='ghost'
                            className='h-7 gap-1 text-xs'
                            onClick={() => setDetailUser(u)}
                            title={t('users.detail.openBtn')}
                            aria-label={t('users.detail.openBtn')}
                            data-testid={`user-detail-btn-${u.username}`}
                          >
                            <Eye className='size-3.5' />
                          </Button>
                          {isSoftDeleted ? (
                            <>
                              {canDeleteUsers && (
                                <Button
                                  size='sm'
                                  variant='outline'
                                  className='h-7 gap-1 text-xs text-emerald-700 dark:text-emerald-300'
                                  onClick={() => setRestoreTarget(u)}
                                  data-testid={`user-restore-btn-${u.username}`}
                                >
                                  <RotateCcw className='size-3.5' />
                                  <span>{t('users.restore.btn')}</span>
                                </Button>
                              )}
                              {canPurgeUsers && !isSelf && (
                                <Button
                                  size='sm'
                                  variant='destructive'
                                  className='h-7 gap-1 text-xs'
                                  onClick={() => {
                                    setPurgeTarget(u)
                                    setPurgeConfirmUsername('')
                                    setPurgeReason('')
                                  }}
                                  data-testid={`user-purge-btn-${u.username}`}
                                >
                                  <Flame className='size-3.5' />
                                  <span>{t('users.purge.btn')}</span>
                                </Button>
                              )}
                            </>
                          ) : (
                            <>
                              {canAssignRoles && (
                                <Button
                                  size='sm'
                                  variant='outline'
                                  className='h-7 gap-1 text-xs'
                                  onClick={() => void handleOpenRoles(u)}
                                >
                                  <Shield className='size-3.5' />
                                  <span>{t('users.editRoles')}</span>
                                </Button>
                              )}
                              {canModerateAccounts && !isSelf && (
                                <Button
                                  size='sm'
                                  variant='outline'
                                  className='h-7 gap-1 text-xs'
                                  onClick={() => setOffboardUser(u)}
                                  data-testid={`user-offboard-btn-${u.username}`}
                                >
                                  <UserMinus className='size-3.5' />
                                  <span>{t('users.offboard')}</span>
                                </Button>
                              )}
                              {canDeleteUsers && !isSelf && (
                                <Button
                                  size='sm'
                                  variant='ghost'
                                  className='h-7 text-xs text-destructive'
                                  onClick={() => {
                                    setSoftDeleteTarget(u)
                                    setSoftDeleteReason('')
                                  }}
                                  title={t('users.softDelete.btn')}
                                  aria-label={t('users.softDelete.btn')}
                                  data-testid={`user-soft-delete-btn-${u.username}`}
                                >
                                  <Trash2 className='size-3.5' />
                                </Button>
                              )}
                              {canModerateAccounts && !isSelf && (
                                <DropdownMenu>
                                  <DropdownMenuTrigger asChild>
                                    <Button
                                      size='sm'
                                      variant='ghost'
                                      className='h-7 w-7 p-0'
                                      aria-label={t('common.actions')}
                                      data-testid={`user-more-btn-${u.username}`}
                                    >
                                      <MoreHorizontal className='size-3.5' />
                                    </Button>
                                  </DropdownMenuTrigger>
                                  <DropdownMenuContent align='end'>
                                    <DropdownMenuItem onClick={() => handleOpenRestrict(u)}>
                                      <Ban className='mr-2 size-3.5' />
                                      <span>{t('users.restrict')}</span>
                                    </DropdownMenuItem>
                                    {isRestricted && (
                                      <DropdownMenuItem
                                        onClick={() => setUnrestrictTarget(u)}
                                        data-testid={`user-unrestrict-btn-${u.username}`}
                                      >
                                        <CheckCircle className='mr-2 size-3.5 text-emerald-600' />
                                        <span>{t('users.unrestrict')}</span>
                                      </DropdownMenuItem>
                                    )}
                                    {isLocked && (
                                      <DropdownMenuItem
                                        onClick={() => setUnlockTarget(u)}
                                        data-testid={`user-unlock-btn-${u.username}`}
                                      >
                                        <Unlock className='mr-2 size-3.5' />
                                        <span>{t('users.unlock')}</span>
                                      </DropdownMenuItem>
                                    )}
                                    {canPurgeUsers && (
                                      <>
                                        <DropdownMenuSeparator />
                                        <DropdownMenuItem
                                          className='text-destructive focus:text-destructive'
                                          onClick={() => {
                                            setPurgeTarget(u)
                                            setPurgeConfirmUsername('')
                                            setPurgeReason('')
                                          }}
                                        >
                                          <Flame className='mr-2 size-3.5' />
                                          <span>{t('users.purge.btn')}</span>
                                        </DropdownMenuItem>
                                      </>
                                    )}
                                  </DropdownMenuContent>
                                </DropdownMenu>
                              )}
                            </>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  )
                })
              )}
            </TableBody>
          </Table>
        </div>

        {/* Pagination + Page Size */}
        {pageMeta && (
          <div className='flex flex-wrap items-center justify-between gap-3 text-xs text-muted-foreground'>
            <div className='flex items-center gap-3'>
              <span>
                {t('common.paginationSummary', {
                  page: pageMeta.page,
                  total: pageMeta.total,
                })}
              </span>
              <Select
                value={String(state.pageSize)}
                onValueChange={(v) => patchState({ pageSize: Number(v), page: 1 })}
              >
                <SelectTrigger className='h-7 w-24 text-xs' data-testid='users-page-size'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='20'>20 / {t('users.pagination.page')}</SelectItem>
                  <SelectItem value='50'>50 / {t('users.pagination.page')}</SelectItem>
                  <SelectItem value='100'>100 / {t('users.pagination.page')}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            {pageMeta.total > state.pageSize && (
              <div className='flex items-center gap-2'>
                <Button
                  size='sm'
                  variant='outline'
                  disabled={state.page <= 1}
                  onClick={() => patchState({ page: Math.max(1, state.page - 1) })}
                >
                  <ChevronLeft className='mr-1 size-3.5' />
                  {t('common.prevPage')}
                </Button>
                <Button
                  size='sm'
                  variant='outline'
                  disabled={!pageMeta.hasMore && state.page * state.pageSize >= pageMeta.total}
                  onClick={() => patchState({ page: state.page + 1 })}
                >
                  {t('common.nextPage')}
                  <ChevronRight className='ml-1 size-3.5' />
                </Button>
              </div>
            )}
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
                <Select
                  value={bulkRolesMode}
                  onValueChange={(v) => setBulkRolesMode(v as 'add' | 'replace' | 'remove')}
                >
                  <SelectTrigger data-testid='users-bulk-roles-mode'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='add'>{t('users.bulk.modes.add')}</SelectItem>
                    <SelectItem value='replace'>{t('users.bulk.modes.replace')}</SelectItem>
                    <SelectItem value='remove'>{t('users.bulk.modes.remove')}</SelectItem>
                  </SelectContent>
                </Select>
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

        {/* Bulk Assign Teams Dialog */}
        <BulkTeamsDialog
          open={bulkTeamsOpen}
          users={selectedUsers}
          onOpenChange={setBulkTeamsOpen}
          onCompleted={(res) => {
            const labels: Record<number, string> = {}
            const accountToUid: Record<string, number> = {}
            for (const u of selectedUsers) {
              labels[u.uid] = u.nickname || u.username
              accountToUid[u.accountId] = u.uid
            }
            const normalized: adminAPI.BulkUserOpResult = {
              succeededUids: res.succeededAccountIds.map((id) => accountToUid[id] ?? 0).filter((n) => n > 0),
              failed: res.failed.map((f) => ({
                uid: accountToUid[f.accountId] ?? 0,
                code: f.code,
                message: f.message,
              })),
            }
            handleBulkResult(t('users.bulkTeams.btn'), normalized)
            if (res.failed.length === 0) setSelectedUsersMap({})
            invalidateUserLists()
            void qc.invalidateQueries({ queryKey: ['admin-teams'] })
          }}
        />

        {/* Bulk Hard Delete / Purge Dialog */}
        <BulkPurgeDialog
          open={bulkPurgeOpen}
          users={selectedUsers}
          maxBatchUsers={maxBatchPurgeUsers}
          onOpenChange={setBulkPurgeOpen}
          onCompleted={(res) => {
            handleBulkResult(t('users.bulkPurge.btn'), res)
            if ((res.failed?.length ?? 0) === 0) setSelectedUsersMap({})
            invalidateUserLists()
            void qc.invalidateQueries({ queryKey: ['admin-teams'] })
          }}
        />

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

        {/* Bulk Ban / Mute / Unban / Unmute / Unlock / Soft Delete / Restore ConfirmDialog */}
        <ConfirmDialog
          open={bulkActionConfirm !== null}
          onOpenChange={(o) => !o && setBulkActionConfirm(null)}
          destructive={
            bulkActionConfirm === 'ban' ||
            bulkActionConfirm === 'mute' ||
            bulkActionConfirm === 'soft_delete'
          }
          title={
            bulkActionConfirm === 'ban'
              ? t('users.bulk.banConfirmTitle')
              : bulkActionConfirm === 'mute'
                ? t('users.bulk.muteConfirmTitle')
                : bulkActionConfirm === 'unban'
                  ? t('users.bulk.unbanConfirmTitle')
                  : bulkActionConfirm === 'unmute'
                    ? t('users.bulk.unmuteConfirmTitle')
                    : bulkActionConfirm === 'soft_delete'
                      ? t('users.bulk.softDeleteConfirmTitle')
                      : bulkActionConfirm === 'restore'
                        ? t('users.bulkRestore.confirmTitle')
                        : t('users.bulk.unlockConfirmTitle')
          }
          desc={
            bulkActionConfirm === 'ban'
              ? t('users.bulk.banConfirmDesc', { count: selectedUsers.length })
              : bulkActionConfirm === 'mute'
                ? t('users.bulk.muteConfirmDesc', { count: selectedUsers.length })
                : bulkActionConfirm === 'unban'
                  ? t('users.bulk.unbanConfirmDesc', { count: selectedUsers.length })
                  : bulkActionConfirm === 'unmute'
                    ? t('users.bulk.unmuteConfirmDesc', { count: selectedUsers.length })
                    : bulkActionConfirm === 'soft_delete'
                      ? t('users.bulk.softDeleteConfirmDesc', { count: selectedUsers.length })
                      : bulkActionConfirm === 'restore'
                        ? t('users.bulkRestore.confirmDesc', { count: selectedUsers.length })
                        : t('users.bulk.unlockConfirmDesc', { count: selectedUsers.length })
          }
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          isLoading={bulkModerationMut.isPending}
          handleConfirm={() => bulkActionConfirm && bulkModerationMut.mutate(bulkActionConfirm)}
        >
          {(bulkActionConfirm === 'ban' || bulkActionConfirm === 'mute') && (
            <div className='space-y-1.5'>
              <Label className='text-xs'>{t('users.restrictionDuration')}</Label>
              <Select value={bulkDuration} onValueChange={setBulkDuration}>
                <SelectTrigger className='h-9 text-xs'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {DURATION_OPTIONS.map((opt) => (
                    <SelectItem key={opt.value} value={opt.value}>
                      {t(opt.labelKey)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          {(bulkActionConfirm === 'ban' ||
            bulkActionConfirm === 'mute' ||
            bulkActionConfirm === 'unban' ||
            bulkActionConfirm === 'unmute' ||
            bulkActionConfirm === 'soft_delete') && (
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

        {/* Actionable Partial Failure Result Dialog */}
        <BulkOpResultDialog
          open={bulkResultModal !== null}
          title={bulkResultModal?.title ?? ''}
          result={bulkResultModal?.result ?? null}
          userLabels={bulkResultModal?.labels}
          onOpenChange={(o) => !o && setBulkResultModal(null)}
          onSelectFailed={handleSelectFailedRows}
        />

        {/* Single-row Soft Delete / Restore / Hard Delete Dialogs */}
        <ConfirmDialog
          open={softDeleteTarget !== null}
          onOpenChange={(o) => !o && setSoftDeleteTarget(null)}
          destructive
          title={t('users.softDelete.confirmTitle')}
          desc={t('users.softDelete.confirmDesc', {
            name: softDeleteTarget?.nickname || softDeleteTarget?.username || '',
          })}
          confirmText={t('users.softDelete.btn')}
          cancelBtnText={t('common.cancel')}
          isLoading={softDeleteMut.isPending}
          handleConfirm={() =>
            softDeleteTarget &&
            softDeleteMut.mutate({
              uid: softDeleteTarget.uid,
              reason: softDeleteReason.trim() || undefined,
            })
          }
        >
          <div className='space-y-1.5'>
            <Label className='text-xs'>{t('users.softDelete.reasonLabel')}</Label>
            <Input
              value={softDeleteReason}
              onChange={(e) => setSoftDeleteReason(e.target.value)}
              placeholder={t('users.softDelete.reasonPlaceholder')}
              data-testid='users-soft-delete-reason'
            />
          </div>
        </ConfirmDialog>

        <ConfirmDialog
          open={restoreTarget !== null}
          onOpenChange={(o) => !o && setRestoreTarget(null)}
          title={t('users.restore.confirmTitle')}
          desc={t('users.restore.confirmDesc', {
            name: restoreTarget?.nickname || restoreTarget?.username || '',
          })}
          confirmText={t('users.restore.btn')}
          cancelBtnText={t('common.cancel')}
          isLoading={restoreMut.isPending}
          handleConfirm={() => restoreTarget && restoreMut.mutate(restoreTarget.uid)}
        />

        <Dialog open={purgeTarget !== null} onOpenChange={(o) => !o && setPurgeTarget(null)}>
          <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-lg' data-testid='users-purge-dialog'>
            <DialogHeader>
              <DialogTitle className='text-destructive'>
                {t('users.purge.dialogTitle', {
                  name: purgeTarget?.nickname || purgeTarget?.username || '',
                })}
              </DialogTitle>
              <DialogDescription>{t('users.purge.dialogDesc')}</DialogDescription>
            </DialogHeader>
            <div className='space-y-3'>
              <DeleteImpactCard loading={purgeImpactQ.isLoading} single={purgeImpactQ.data} />
              <ElevatedBearerBar description={t('users.purge.elevatedDesc')} />
              <div className='space-y-1'>
                <Label className='text-xs'>
                  {t('users.purge.confirmUsernameLabel', {
                    username: purgeTarget?.username || '',
                  })}
                </Label>
                <Input
                  value={purgeConfirmUsername}
                  onChange={(e) => setPurgeConfirmUsername(e.target.value)}
                  placeholder={purgeTarget?.username || ''}
                  data-testid='users-purge-confirm-username'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('users.softDelete.reasonLabel')}</Label>
                <Input
                  value={purgeReason}
                  onChange={(e) => setPurgeReason(e.target.value)}
                  placeholder={t('users.purge.reasonPlaceholder')}
                  data-testid='users-purge-reason'
                />
              </div>
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setPurgeTarget(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='button'
                variant='destructive'
                disabled={
                  !purgeTarget ||
                  !bearerToken.trim() ||
                  purgeConfirmUsername.trim().toLowerCase() !==
                    purgeTarget.username.toLowerCase() ||
                  purgeMut.isPending
                }
                onClick={() =>
                  purgeTarget &&
                  purgeMut.mutate({
                    uid: purgeTarget.uid,
                    confirmUsername: purgeConfirmUsername.trim(),
                    reason: purgeReason.trim() || undefined,
                  })
                }
                data-testid='users-purge-confirm-btn'
              >
                {purgeMut.isPending && <Loader2 className='mr-1.5 size-4 animate-spin' />}
                {t('users.purge.confirmBtn')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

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

        {/* Create User Dialog */}
        <Dialog
          open={createOpen}
          onOpenChange={(o) => {
            if (!o && !createMut.isPending) resetCreateForm()
            setCreateOpen(o)
          }}
        >
          <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-lg'>
            <DialogHeader>
              <DialogTitle>{t('users.createTitle')}</DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                if (requireTeamOnAdminCreate && selectedTeamIds.length === 0) {
                  toast.error(t('users.teamRequiredError'))
                  return
                }
                createMut.mutate({
                  email: email.trim(),
                  username: username.trim(),
                  nickname: nickname.trim() || undefined,
                  password,
                  mustChangePassword: createMustChangePassword,
                  roles: selectedRoles.length > 0 ? selectedRoles : undefined,
                  teamIds: selectedTeamIds.length > 0 ? selectedTeamIds : undefined,
                  teamRole: selectedTeamIds.length > 0 ? teamRole : undefined,
                  department: createDepartment.trim() || undefined,
                  jobTitle: createJobTitle.trim() || undefined,
                })
              }}
              className='space-y-3'
            >
              <div className='grid gap-3 sm:grid-cols-2'>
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
                  <div className='flex items-center justify-between gap-1'>
                    <Label>{t('users.password')}</Label>
                    <div className='flex items-center gap-0.5'>
                      <Button
                        type='button'
                        size='sm'
                        variant='ghost'
                        className='h-5 px-1.5 text-[11px]'
                        onClick={() =>
                          setPassword(
                            generateCompliantPassword(
                              loginCfgQ.data?.values as Record<string, number | boolean>,
                            ),
                          )
                        }
                        data-testid='create-user-generate-pwd'
                      >
                        <Sparkles className='mr-0.5 size-3' />
                        {t('users.detail.generatePassword')}
                      </Button>
                      {password && (
                        <Button
                          type='button'
                          size='sm'
                          variant='ghost'
                          className='h-5 px-1.5 text-[11px]'
                          onClick={async () => {
                            const ok = await copyTextToClipboard(password)
                            if (ok) toast.success(t('common.copied'))
                            else toast.error(t('common.error'))
                          }}
                        >
                          <Copy className='size-3' />
                        </Button>
                      )}
                    </div>
                  </div>
                  <Input
                    type='text'
                    autoComplete='new-password'
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    required
                    minLength={8}
                    data-testid='create-user-password'
                  />
                </div>
              </div>
              <label className='flex cursor-pointer items-center gap-2 text-xs'>
                <Checkbox
                  checked={createMustChangePassword}
                  onCheckedChange={(v) => setCreateMustChangeOverride(Boolean(v))}
                  data-testid='create-user-must-change-pwd'
                />
                <span>{t('users.detail.mustChangeOnNextLogin')}</span>
              </label>
              <div className='space-y-1.5'>
                <Label>
                  {t('users.teamsLabel')}{' '}
                  <span className='text-xs font-normal text-muted-foreground'>
                    {requireTeamOnAdminCreate ? `(${t('common.required')})` : `(${t('common.optional')})`}
                  </span>
                </Label>
                <RemoteMultiSelect
                  queryKeyPrefix='create-user-teams'
                  fetchPage={fetchAdminTeamOptions}
                  values={selectedTeamIds}
                  selectedLabels={selectedTeamLabels}
                  placeholder={t('users.teamsPlaceholder')}
                  searchPlaceholder={t('combobox.searchTeams')}
                  testId='create-user-teams'
                  onChange={(vals, opts) => {
                    setSelectedTeamIds(vals)
                    if (opts.length > 0) {
                      setSelectedTeamLabels((prev) => {
                        const next = { ...prev }
                        for (const o of opts) next[o.value] = o.label
                        return next
                      })
                    }
                  }}
                />
                {selectedTeamIds.length > 0 && (
                  <div className='flex items-center gap-2 pt-1'>
                    <Label className='shrink-0 text-xs'>{t('teams.memberRole')}</Label>
                    <Select
                      value={teamRole}
                      onValueChange={(v) => setTeamRole(v as 'member' | 'manager' | 'owner')}
                    >
                      <SelectTrigger className='h-8 w-36 text-xs' data-testid='create-user-team-role'>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value='member'>{t('teams.memberRoles.member')}</SelectItem>
                        <SelectItem value='manager'>{t('teams.memberRoles.manager')}</SelectItem>
                        <SelectItem value='owner'>{t('teams.memberRoles.owner')}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                )}
              </div>
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label>
                    {t('users.detail.department')}{' '}
                    <span className='text-xs font-normal text-muted-foreground'>({t('common.optional')})</span>
                  </Label>
                  <Input
                    value={createDepartment}
                    onChange={(e) => setCreateDepartment(e.target.value)}
                    data-testid='create-user-department'
                  />
                </div>
                <div className='space-y-1'>
                  <Label>
                    {t('users.detail.jobTitle')}{' '}
                    <span className='text-xs font-normal text-muted-foreground'>({t('common.optional')})</span>
                  </Label>
                  <Input
                    value={createJobTitle}
                    onChange={(e) => setCreateJobTitle(e.target.value)}
                    data-testid='create-user-job-title'
                  />
                </div>
              </div>
              {allRoles.length > 0 && (
                <div className='space-y-1.5'>
                  <Label>{t('users.roles')}</Label>
                  <p className='text-[11px] text-muted-foreground'>{t('users.defaultRoleHint')}</p>
                  <div className='flex flex-wrap gap-2'>
                    {allRoles.map((r) => (
                      <label key={r.roleId} className='flex cursor-pointer items-center gap-1.5 text-xs'>
                        <Checkbox
                          checked={selectedRoles.includes(r.name)}
                          onCheckedChange={() =>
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
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => {
                    resetCreateForm()
                    setCreateOpen(false)
                  }}
                >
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
                  <Checkbox
                    checked={editRoleNames.includes(r.name)}
                    onCheckedChange={() =>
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
                <Select
                  value={restrictState}
                  onValueChange={(v) => setRestrictState(v as 'banned' | 'muted')}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='banned'>{t('users.statusBanned')}</SelectItem>
                    <SelectItem value='muted'>{t('users.statusMuted')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className='space-y-1'>
                <Label>{t('users.restrictionDuration')}</Label>
                <Select value={restrictDuration} onValueChange={setRestrictDuration}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {DURATION_OPTIONS.map((opt) => (
                      <SelectItem key={opt.value} value={opt.value}>
                        {t(opt.labelKey)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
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
          onUpdated={invalidateUserLists}
        />

        <CsvImportDialog
          open={csvOpen}
          onOpenChange={setCsvOpen}
          onCompleted={invalidateUserLists}
        />

        <OffboardDialog
          key={`offboard-${offboardUser?.accountId ?? 'closed'}`}
          user={offboardUser}
          open={offboardUser !== null}
          onOpenChange={(o) => !o && setOffboardUser(null)}
          onCompleted={() => {
            invalidateUserLists()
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
