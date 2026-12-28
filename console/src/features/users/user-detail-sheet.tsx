import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowRightLeft,
  Building2,
  Copy,
  Flame,
  KeyRound,
  Landmark,
  Laptop,
  Loader2,
  LogOut,
  Mail,
  Plus,
  RotateCcw,
  ShieldAlert,
  Sparkles,
  Trash2,
  Unlock,
  UserCheck,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { copyTextToClipboard } from '@/lib/clipboard'
import { fetchAdminTeamOptions } from '@/lib/entity-pickers'
import { formatTimestamp } from '@/lib/format-date'
import { randomUUIDv4 } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useAuthStore } from '@/stores/auth-store'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { RemoteEntityCombobox } from '@/components/remote-entity-combobox'
import { DeleteImpactCard } from './delete-impact-card'
import { generateCompliantPassword } from './password-utils'
import { TransferAssetsDialog } from './transfer-assets-dialog'
import { UserOrgRbacPanel } from './user-org-rbac-panel'

interface UserDetailSheetProps {
  user: adminAPI.UserProfile | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onUpdated: () => void
}

export function UserDetailSheet({
  user,
  open,
  onOpenChange,
  onUpdated,
}: UserDetailSheetProps) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const formatDate = (iso?: string | null) => formatTimestamp(iso, i18n.language)

  const canResetFactor = useAuthStore(s => s.isSuperAdmin && s.profile?.uid !== user?.uid)
  const isSelf = useAuthStore((s) => s.profile?.uid === user?.uid)
  const canWriteUsers = useAuthStore((s) => s.hasPermission('admin.users.write'))
  const canDeleteUsers = useAuthStore((s) => s.hasPermission('admin.users.delete'))
  const canPurgeUsers = useAuthStore((s) => s.hasPermission('admin.users.purge'))
  const canModerateAccounts = useAuthStore((s) => s.hasPermission('admin.accounts.moderate'))
  const canWriteSpaces = useAuthStore((s) => s.hasPermission('admin.spaces.write'))
  const canWriteTeams = useAuthStore((s) => s.hasPermission('admin.teams.write'))
  const canWriteAcl = useAuthStore((s) =>
    s.hasPermission('admin.acl.write', 'admin.spaces.write', 'admin.spaces.override-acl'),
  )
  const bearer = useAuthStore(s => s.bearerToken)
  const [tab, setTab] = useState('profile')
  const [username, setUsername] = useState(user?.username || '')
  const [nickname, setNickname] = useState(user?.nickname || '')
  const [jobTitle, setJobTitle] = useState(user?.jobTitle || '')
  const [department, setDepartment] = useState(user?.department || '')
  const [signature, setSignature] = useState(user?.signature || '')

  const [newPassword, setNewPassword] = useState('')
  const [revokeSessionsOverride, setRevokeSessionsOverride] = useState<boolean | null>(null)
  const [mustChangePwdOverride, setMustChangePwdOverride] = useState<boolean | null>(null)
  const [newEmail, setNewEmail] = useState('')
  const [revokeSessionsOnEmail, setRevokeSessionsOnEmail] = useState(true)
  const [transferOpen, setTransferOpen] = useState(false)
  const [memorialReason, setMemorialReason] = useState('')
  const [memorialCommentPolicy, setMemorialCommentPolicy] = useState<'disabled' | 'readonly' | 'open'>(
    'readonly',
  )
  const [addTeamId, setAddTeamId] = useState('')
  const [addTeamLabel, setAddTeamLabel] = useState('')
  const [addTeamRole, setAddTeamRole] = useState<'member' | 'manager' | 'owner'>('member')
  const [deleteReason, setDeleteReason] = useState('')
  const [purgeConfirmName, setPurgeConfirmName] = useState('')
  const [nowMs] = useState(() => Date.now())
  const [confirmAction, setConfirmAction] = useState<
    | null
    | { kind: 'reset-factor'; requestId: string }
    | { kind: 'logout-all' }
    | { kind: 'revoke-single-session'; sessionId: string; label: string }
    | { kind: 'memorialize' }
    | { kind: 'unmemorialize' }
    | { kind: 'soft-delete' }
    | { kind: 'restore' }
    | { kind: 'purge' }
    | { kind: 'revoke-all-pats' }
    | { kind: 'revoke-single-pat'; tokenId: string; tokenName: string }
    | { kind: 'remove-all-teams' }
    | { kind: 'remove-single-team'; teamId: string; teamName: string }
    | { kind: 'revoke-all-acl' }
    | { kind: 'delete-single-acl'; spaceId: string; ruleId: string }
  >(null)
  const [prevUserUid, setPrevUserUid] = useState<number | undefined>(user?.uid)
  if (user?.uid !== prevUserUid) {
    setPrevUserUid(user?.uid)
    setTab('profile')
    setNewPassword('')
    setRevokeSessionsOverride(null)
    setMustChangePwdOverride(null)
    setNewEmail('')
    setRevokeSessionsOnEmail(true)
    setMemorialReason('')
    setAddTeamId('')
    setAddTeamLabel('')
    setDeleteReason('')
    setPurgeConfirmName('')
    setConfirmAction(null)
  }

  const detailUserQ = useQuery({
    queryKey: ['admin-user-detail', user?.uid],
    queryFn: () => adminAPI.getAdminUser(user!.uid),
    enabled: open && Boolean(user),
    retry: false,
  })
  const liveUser = detailUserQ.data ?? user
  const profileSyncKey = liveUser
    ? `${liveUser.uid}:${detailUserQ.dataUpdatedAt}:${liveUser.updatedAt ?? ''}`
    : ''
  const [prevProfileSyncKey, setPrevProfileSyncKey] = useState(profileSyncKey)
  if (profileSyncKey !== prevProfileSyncKey) {
    setPrevProfileSyncKey(profileSyncKey)
    if (liveUser) {
      setUsername(liveUser.username || '')
      setNickname(liveUser.nickname || '')
      setJobTitle(liveUser.jobTitle || '')
      setDepartment(liveUser.department || '')
      setSignature(liveUser.signature || '')
    }
  }

  const loginCfgQ = useQuery({
    queryKey: ['rc-namespace', 'security.login'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('security.login'),
    enabled: open && Boolean(user),
    retry: false,
  })

  const defaultRevokeSessions =
    typeof loginCfgQ.data?.values?.adminPasswordResetRevokeSessions === 'boolean'
      ? loginCfgQ.data.values.adminPasswordResetRevokeSessions
      : true
  const revokeSessionsOnReset = revokeSessionsOverride ?? defaultRevokeSessions

  const defaultMustChangePwd =
    typeof loginCfgQ.data?.values?.requirePasswordChangeOnAdminReset === 'boolean'
      ? loginCfgQ.data.values.requirePasswordChangeOnAdminReset
      : true
  const mustChangeOnReset = mustChangePwdOverride ?? defaultMustChangePwd

  const impactQ = useQuery({
    queryKey: ['admin-user-delete-impact', user?.uid],
    queryFn: () => adminAPI.getUserDeleteImpact(user!.uid),
    enabled: open && Boolean(user) && tab === 'security' && !isSelf && (canDeleteUsers || canPurgeUsers),
    retry: false,
  })

  const sessionsQ = useQuery({
    queryKey: ['admin-user-sessions', user?.uid],
    queryFn: () => adminAPI.adminListUserSessions(user!.uid),
    enabled: open && Boolean(user) && tab === 'security',
  })

  const tokensQ = useQuery({
    queryKey: ['admin-user-tokens', user?.accountId],
    queryFn: () => adminAPI.adminListUserTokens(user!.accountId),
    enabled: open && Boolean(user) && tab === 'pats',
  })

  const teamsQ = useQuery({
    queryKey: ['admin-user-teams', user?.accountId],
    queryFn: () => adminAPI.adminListUserTeams(user!.accountId),
    enabled: open && Boolean(user) && tab === 'access',
  })

  const aclAuditQ = useQuery({
    queryKey: ['admin-user-acl-audit', user?.accountId],
    queryFn: () => adminAPI.auditUserACL(user!.accountId),
    enabled: open && Boolean(user) && tab === 'access',
  })

  const activityQ = useQuery({
    queryKey: ['admin-user-activity', user?.accountId, bearer],
    queryFn: () =>
      adminAPI.queryAuditLogs(bearer.trim(), {
        actor: `uuid:${user!.accountId}`,
        page: 1,
        pageSize: 25,
      }),
    enabled: open && Boolean(user) && tab === 'activity' && Boolean(bearer.trim()),
    retry: false,
  })

  const refreshDetail = () => {
    void qc.invalidateQueries({ queryKey: ['admin-user-detail', user?.uid] })
    void qc.invalidateQueries({ queryKey: ['admin-user-delete-impact', user?.uid] })
    onUpdated()
  }

  const saveProfileMut = useMutation({
    mutationFn: () =>
      adminAPI.adminPatchUserProfile(user!.uid, {
        username: username.trim() || undefined,
        nickname: nickname.trim(),
        jobTitle: jobTitle.trim(),
        department: department.trim(),
        signature: signature.trim(),
      }),
    onSuccess: () => {
      toast.success(t('users.detail.profileSaved'))
      refreshDetail()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const resetPwdMut = useMutation({
    mutationFn: () =>
      adminAPI.adminResetUserPassword(user!.uid, {
        newPassword,
        revokeSessions: revokeSessionsOnReset,
        mustChangePassword: mustChangeOnReset,
      }),
    onSuccess: (res) => {
      setNewPassword('')
      toast.success(
        res.revokedSessions
          ? t('users.detail.passwordResetRevoked')
          : t('users.detail.passwordResetDone'),
      )
      void qc.invalidateQueries({ queryKey: ['admin-user-sessions', user?.uid] })
      refreshDetail()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const changeEmailMut = useMutation({
    mutationFn: () =>
      adminAPI.adminChangeUserEmail(user!.uid, bearer, {
        email: newEmail.trim(),
        revokeSessions: revokeSessionsOnEmail,
      }),
    onSuccess: () => {
      setNewEmail('')
      toast.success(t('users.detail.emailChanged'))
      void qc.invalidateQueries({ queryKey: ['admin-user-sessions', user?.uid] })
      refreshDetail()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const revokeSingleSessionMut = useMutation({
    mutationFn: (sessionId: string) => adminAPI.revokeOrgSession(bearer, sessionId),
    onSuccess: () => {
      toast.success(t('users.detail.sessionRevoked'))
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-sessions', user?.uid] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const resetFactorMut = useMutation({
    mutationFn: (requestId: string) => adminAPI.resetEmployeeFactor(user!.uid, bearer, requestId),
    onSuccess: () => {
      setConfirmAction(null)
      toast.success(t('factorRecovery.resetDone'))
      onUpdated()
    },
    onError: error => toast.error(parseAdminError(error).message),
  })

  const unlockMut = useMutation({
    mutationFn: () => adminAPI.adminUnlockUser(user!.uid),
    onSuccess: () => {
      toast.success(t('users.unlockedToast'))
      onUpdated()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const logoutAllMut = useMutation({
    mutationFn: () => adminAPI.adminLogoutAllUserSessions(user!.uid),
    onSuccess: () => {
      toast.success(t('users.detail.logoutAllDone'))
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-sessions', user?.uid] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const memorializeMut = useMutation({
    mutationFn: () =>
      adminAPI.memorializeUserAccount(user!.uid, {
        reason: memorialReason.trim() || undefined,
        commentPolicy: memorialCommentPolicy,
      }),
    onSuccess: () => {
      toast.success(t('users.detail.memorializeDone'))
      setConfirmAction(null)
      setMemorialReason('')
      onUpdated()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const unmemorializeMut = useMutation({
    mutationFn: () => adminAPI.unmemorializeUserAccount(user!.uid),
    onSuccess: () => {
      toast.success(t('users.detail.unmemorializeDone'))
      setConfirmAction(null)
      onUpdated()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const revokeTokenMut = useMutation({
    mutationFn: (tokenId: string) => adminAPI.adminRevokeUserToken(user!.accountId, tokenId),
    onSuccess: () => {
      toast.success(t('users.detail.patRevoked'))
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-tokens', user?.accountId] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const revokeAllTokensMut = useMutation({
    mutationFn: () => adminAPI.adminRevokeAllUserTokens(user!.accountId),
    onSuccess: (res) => {
      toast.success(t('users.detail.patRevokedAll', { count: res.revokedCount }))
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-tokens', user?.accountId] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const removeAllTeamsMut = useMutation({
    mutationFn: () => adminAPI.adminRemoveAllUserTeams(user!.accountId),
    onSuccess: (res) => {
      toast.success(t('users.detail.teamsCleared', { count: res.removedCount }))
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-teams', user?.accountId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['team-members'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
      onUpdated()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const addTeamMut = useMutation({
    mutationFn: () => adminAPI.upsertTeamMember(addTeamId, user!.accountId, addTeamRole),
    onSuccess: () => {
      toast.success(t('common.success'))
      setAddTeamId('')
      setAddTeamLabel('')
      void qc.invalidateQueries({ queryKey: ['admin-user-teams', user?.accountId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['team-members'] })
      onUpdated()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const removeSingleTeamMut = useMutation({
    mutationFn: (teamId: string) => adminAPI.removeTeamMember(teamId, user!.accountId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-teams', user?.accountId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['team-members'] })
      onUpdated()
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const softDeleteMut = useMutation({
    mutationFn: () => adminAPI.softDeleteUser(user!.uid, { reason: deleteReason.trim() || undefined }),
    onSuccess: () => {
      toast.success(t('users.softDelete.successToast'))
      setConfirmAction(null)
      setDeleteReason('')
      onUpdated()
      onOpenChange(false)
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const restoreMut = useMutation({
    mutationFn: () => adminAPI.restoreUser(user!.uid),
    onSuccess: () => {
      toast.success(t('users.restore.successToast'))
      setConfirmAction(null)
      onUpdated()
      onOpenChange(false)
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const purgeMut = useMutation({
    mutationFn: () => {
      const tok = bearer.trim()
      if (!tok) return Promise.reject(new Error(t('elevated.unlockRequired')))
      return adminAPI.purgeUser(user!.uid, tok, {
        confirmUsername: purgeConfirmName.trim(),
        reason: deleteReason.trim() || undefined,
      })
    },
    onSuccess: () => {
      toast.success(t('users.purge.successToast'))
      setConfirmAction(null)
      setPurgeConfirmName('')
      setDeleteReason('')
      onUpdated()
      onOpenChange(false)
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const revokeAllAclMut = useMutation({
    mutationFn: () => adminAPI.revokeAllUserDirectACL(user!.accountId),
    onSuccess: (res) => {
      toast.success(t('acl.revokedDirectToast', { count: res.revokedCount }))
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-acl-audit', user?.accountId] })
      void qc.invalidateQueries({ queryKey: ['target-acl'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteSingleAclMut = useMutation({
    mutationFn: ({ spaceId, ruleId }: { spaceId: string; ruleId: string }) =>
      adminAPI.deleteACLRule(spaceId, ruleId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setConfirmAction(null)
      void qc.invalidateQueries({ queryKey: ['admin-user-acl-audit', user?.accountId] })
      void qc.invalidateQueries({ queryKey: ['target-acl'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const effectiveNowMs = detailUserQ.dataUpdatedAt || nowMs
  const isLocked = Boolean(liveUser?.lockedUntil && Date.parse(liveUser.lockedUntil) > effectiveNowMs)

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent
          className='flex w-full flex-col overflow-hidden px-6 pb-6 sm:max-w-xl'
          data-testid='user-detail-sheet'
        >
          <SheetHeader className='border-b px-0 pb-4'>
            <SheetTitle className='flex items-center gap-2'>
              <UserCheck className='size-5 text-primary' />
              <span>{liveUser ? liveUser.nickname || liveUser.username : ''}</span>
            </SheetTitle>
            {liveUser && (
              <SheetDescription className='font-mono text-xs'>
                UID {liveUser.uid} · @{liveUser.username} · {liveUser.email || '—'}
              </SheetDescription>
            )}
          </SheetHeader>

          {liveUser && (
            <Tabs
              value={tab}
              onValueChange={setTab}
              className='flex flex-1 flex-col overflow-hidden pt-4'
            >
              <TabsList className='grid w-full grid-cols-5'>
                <TabsTrigger value='profile'>{t('users.detail.profileTab')}</TabsTrigger>
                <TabsTrigger value='security'>{t('users.detail.securityTab')}</TabsTrigger>
                <TabsTrigger value='pats'>{t('users.detail.patsTab')}</TabsTrigger>
                <TabsTrigger value='access'>{t('users.detail.accessTab')}</TabsTrigger>
                <TabsTrigger value='activity'>{t('users.detail.activityTab')}</TabsTrigger>
              </TabsList>

              <div className='flex-1 overflow-y-auto py-4 pr-1'>
                <TabsContent value='profile' className='mt-0 space-y-4'>
                  <div className='grid grid-cols-2 gap-2 rounded-lg border bg-muted/25 p-3 text-xs'>
                    <div>
                      <span className='text-muted-foreground'>{t('users.detail.accountId')}: </span>
                      <span className='font-mono break-all'>{liveUser.accountId}</span>
                    </div>
                    <div>
                      <span className='text-muted-foreground'>{t('users.detail.failedLogins')}: </span>
                      <span className='font-mono'>{liveUser.failedLoginCount ?? 0}</span>
                    </div>
                    <div>
                      <span className='text-muted-foreground'>{t('common.status')}: </span>
                      <Badge variant='outline' className='ml-1 text-[10px]'>
                        {liveUser.restrictionState || 'active'}
                      </Badge>
                    </div>
                    <div>
                      <span className='text-muted-foreground'>{t('users.detail.lockedUntil')}: </span>
                      <span>{isLocked ? formatDate(liveUser.lockedUntil) : '—'}</span>
                    </div>
                    <div data-testid='user-detail-created-at'>
                      <span className='text-muted-foreground'>{t('users.registeredAtCol')}: </span>
                      <span className='font-mono'>{formatDate(liveUser.createdAt)}</span>
                    </div>
                    <div>
                      <span className='text-muted-foreground'>{t('users.detail.lifecycleState')}: </span>
                      <Badge variant='secondary' className='ml-1 text-[10px]'>
                        {liveUser.lifecycleState || 'active'}
                      </Badge>
                    </div>
                    <div>
                      <span className='text-muted-foreground'>{t('users.presence.label')}: </span>
                      <Badge
                        variant='outline'
                        className={`ml-1 text-[10px] ${
                          liveUser.isOnline
                            ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                            : ''
                        }`}
                      >
                        {liveUser.isOnline
                          ? `${t('users.presence.online')} (${(liveUser.onlineSurfaces ?? ['web']).join(', ')})`
                          : t('users.presence.offline')}
                      </Badge>
                    </div>
                    <div>
                      <span className='text-muted-foreground'>{t('users.presence.lastLogin')}: </span>
                      <span className='font-mono'>
                        {liveUser.lastLoginAt ? formatDate(liveUser.lastLoginAt) : '—'}
                      </span>
                    </div>
                    {liveUser.mustChangePassword && (
                      <div className='col-span-2'>
                        <Badge variant='outline' className='border-amber-500/40 bg-amber-500/10 text-[10px] text-amber-700 dark:text-amber-300'>
                          {t('users.detail.mustChangePasswordBadge')}
                        </Badge>
                      </div>
                    )}
                    {liveUser.deletedAt && (
                      <>
                        <div>
                          <span className='text-muted-foreground'>{t('users.detail.deletedAt')}: </span>
                          <span className='font-mono'>{formatDate(liveUser.deletedAt)}</span>
                        </div>
                        <div>
                          <span className='text-muted-foreground'>{t('users.detail.scheduledPurgeAt')}: </span>
                          <span className='font-mono'>{formatDate(liveUser.scheduledPurgeAt)}</span>
                        </div>
                      </>
                    )}
                    {liveUser.deleteReason && (
                      <div className='col-span-2'>
                        <span className='text-muted-foreground'>{t('users.softDelete.reasonLabel')}: </span>
                        <span>{liveUser.deleteReason}</span>
                      </div>
                    )}
                    {liveUser.restrictionReason && (
                      <div className='col-span-2'>
                        <span className='text-muted-foreground'>{t('users.restrictionReason')}: </span>
                        <span>{liveUser.restrictionReason}</span>
                      </div>
                    )}
                  </div>

                  <form
                    onSubmit={(e) => {
                      e.preventDefault()
                      saveProfileMut.mutate()
                    }}
                    className='space-y-3'
                  >
                    <div className='grid gap-3 sm:grid-cols-2'>
                      <div className='space-y-1'>
                        <Label>{t('users.username')}</Label>
                        <Input value={username} onChange={(e) => setUsername(e.target.value)} required />
                      </div>
                      <div className='space-y-1'>
                        <Label>{t('users.nickname')}</Label>
                        <Input value={nickname} onChange={(e) => setNickname(e.target.value)} />
                      </div>
                      <div className='space-y-1'>
                        <Label>{t('users.detail.department')}</Label>
                        <Input value={department} onChange={(e) => setDepartment(e.target.value)} />
                      </div>
                      <div className='space-y-1'>
                        <Label>{t('users.detail.jobTitle')}</Label>
                        <Input value={jobTitle} onChange={(e) => setJobTitle(e.target.value)} />
                      </div>
                    </div>
                    <div className='space-y-1'>
                      <Label>{t('users.detail.signature')}</Label>
                      <Input value={signature} onChange={(e) => setSignature(e.target.value)} />
                    </div>
                    <Button
                      type='submit'
                      disabled={saveProfileMut.isPending || !canWriteUsers}
                      data-testid='user-detail-save-profile'
                    >
                      {saveProfileMut.isPending ? t('common.saving') : t('common.save')}
                    </Button>
                  </form>
                </TabsContent>

                <TabsContent value='security' className='mt-0 space-y-5'>
                  {!isSelf && (canResetFactor || canPurgeUsers || canWriteUsers || canModerateAccounts) && (
                    <ElevatedBearerBar description={t('factorRecovery.resetHint')} />
                  )}
                  {canResetFactor && (
                    <div className='space-y-2 rounded-md border p-3'>
                      <p className='font-medium'>{t('factorRecovery.reset')}</p>
                      <Button
                        variant='destructive'
                        type='button'
                        disabled={!bearer}
                        onClick={() =>
                          setConfirmAction({ kind: 'reset-factor', requestId: randomUUIDv4() })
                        }
                      >
                        {t('factorRecovery.reset')}
                      </Button>
                    </div>
                  )}
                  {isLocked && (
                    <div className='flex items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs'>
                      <div>
                        <p className='font-medium text-amber-800 dark:text-amber-300'>
                          {t('users.statusLocked')}
                        </p>
                        <p className='text-muted-foreground'>
                          {t('users.detail.lockedUntil')}: {formatDate(liveUser.lockedUntil)}
                        </p>
                      </div>
                      {canWriteUsers && (
                        <Button
                          size='sm'
                          variant='outline'
                          onClick={() => unlockMut.mutate()}
                          disabled={unlockMut.isPending}
                          data-testid='user-detail-unlock-btn'
                        >
                          <Unlock className='mr-1.5 size-3.5' />
                          {t('users.unlock')}
                        </Button>
                      )}
                    </div>
                  )}

                  <form
                    onSubmit={(e) => {
                      e.preventDefault()
                      if (newPassword.length < 8) {
                        toast.error(t('setup.passwordTooShort'))
                        return
                      }
                      resetPwdMut.mutate()
                    }}
                    className='space-y-3 rounded-lg border p-4'
                  >
                    <div className='flex items-center gap-2 text-sm font-semibold'>
                      <KeyRound className='size-4 text-primary' />
                      <span>{t('users.detail.resetPasswordTitle')}</span>
                    </div>
                    <div className='space-y-1.5'>
                      <div className='flex items-center justify-between gap-2'>
                        <Label htmlFor='reset-new-pwd'>{t('users.detail.newPassword')}</Label>
                        <div className='flex items-center gap-1'>
                          <Button
                            type='button'
                            size='sm'
                            variant='ghost'
                            className='h-6 px-2 text-[11px]'
                            onClick={() => {
                              const generated = generateCompliantPassword(
                                loginCfgQ.data?.values as Record<string, number | boolean>,
                              )
                              setNewPassword(generated)
                            }}
                            data-testid='user-detail-generate-pwd-btn'
                          >
                            <Sparkles className='mr-1 size-3' />
                            {t('users.detail.generatePassword')}
                          </Button>
                          {newPassword && (
                            <Button
                              type='button'
                              size='sm'
                              variant='ghost'
                              className='h-6 px-2 text-[11px]'
                              onClick={async () => {
                                const ok = await copyTextToClipboard(newPassword)
                                if (ok) toast.success(t('common.copied'))
                                else toast.error(t('common.error'))
                              }}
                            >
                              <Copy className='mr-1 size-3' />
                              {t('common.copy')}
                            </Button>
                          )}
                        </div>
                      </div>
                      <Input
                        id='reset-new-pwd'
                        type='text'
                        autoComplete='new-password'
                        value={newPassword}
                        onChange={(e) => setNewPassword(e.target.value)}
                        minLength={8}
                        required
                        placeholder={t('setup.passwordHint')}
                        data-testid='user-detail-reset-password-input'
                      />
                    </div>
                    <label className='flex cursor-pointer items-center gap-2 text-xs'>
                      <input
                        type='checkbox'
                        checked={revokeSessionsOnReset}
                        onChange={(e) => setRevokeSessionsOverride(e.target.checked)}
                      />
                      <span>{t('users.detail.revokeSessionsOnReset')}</span>
                    </label>
                    <label className='flex cursor-pointer items-center gap-2 text-xs'>
                      <input
                        type='checkbox'
                        checked={mustChangeOnReset}
                        onChange={(e) => setMustChangePwdOverride(e.target.checked)}
                        data-testid='user-detail-must-change-pwd-checkbox'
                      />
                      <span>{t('users.detail.mustChangeOnNextLogin')}</span>
                    </label>
                    <Button
                      type='submit'
                      size='sm'
                      disabled={resetPwdMut.isPending || !canWriteUsers}
                      data-testid='user-detail-reset-password-submit'
                    >
                      {resetPwdMut.isPending ? t('common.saving') : t('users.detail.resetPasswordBtn')}
                    </Button>
                  </form>

                  {canWriteUsers && !isSelf && (
                    <form
                      onSubmit={(e) => {
                        e.preventDefault()
                        if (!newEmail.trim().includes('@')) {
                          toast.error(t('users.csv.errEmail'))
                          return
                        }
                        changeEmailMut.mutate()
                      }}
                      className='space-y-3 rounded-lg border p-4'
                      data-testid='user-detail-change-email-form'
                    >
                      <div className='flex items-center gap-2 text-sm font-semibold'>
                        <Mail className='size-4 text-primary' />
                        <span>{t('users.detail.changeEmailTitle')}</span>
                      </div>
                      <p className='text-[11px] text-muted-foreground'>
                        {t('users.detail.currentEmail')}: <span className='font-mono'>{liveUser?.email || '—'}</span>
                      </p>
                      <Input
                        type='email'
                        value={newEmail}
                        onChange={(e) => setNewEmail(e.target.value)}
                        placeholder='new.email@company.com'
                        required
                        data-testid='user-detail-new-email-input'
                      />
                      <label className='flex cursor-pointer items-center gap-2 text-xs'>
                        <input
                          type='checkbox'
                          checked={revokeSessionsOnEmail}
                          onChange={(e) => setRevokeSessionsOnEmail(e.target.checked)}
                        />
                        <span>{t('users.detail.revokeSessionsOnEmail')}</span>
                      </label>
                      <Button
                        type='submit'
                        size='sm'
                        disabled={changeEmailMut.isPending || !bearer.trim() || !newEmail.trim()}
                        data-testid='user-detail-change-email-submit'
                      >
                        {changeEmailMut.isPending ? t('common.saving') : t('users.detail.changeEmailBtn')}
                      </Button>
                    </form>
                  )}

                  <div className='space-y-3 rounded-lg border p-4'>
                    <div className='flex items-center justify-between gap-2'>
                      <div className='flex items-center gap-2 text-sm font-semibold'>
                        <Laptop className='size-4 text-primary' />
                        <span>
                          {t('users.detail.activeSessionsTitle')} ({(sessionsQ.data ?? []).length})
                        </span>
                      </div>
                      {(canWriteUsers || canModerateAccounts) && (
                        <Button
                          size='sm'
                          variant='destructive'
                          onClick={() => setConfirmAction({ kind: 'logout-all' })}
                          disabled={(sessionsQ.data ?? []).length === 0}
                          data-testid='user-detail-logout-all-btn'
                        >
                          <LogOut className='mr-1.5 size-3.5' />
                          {t('users.detail.logoutAllBtn')}
                        </Button>
                      )}
                    </div>
                    {sessionsQ.isLoading ? (
                      <div className='flex justify-center py-6'>
                        <Loader2 className='size-4 animate-spin text-muted-foreground' />
                      </div>
                    ) : (sessionsQ.data ?? []).length === 0 ? (
                      <p className='py-4 text-center text-xs text-muted-foreground'>
                        {t('common.empty')}
                      </p>
                    ) : (
                      <div className='space-y-2'>
                        {(sessionsQ.data ?? []).map((sess) => (
                          <div
                            key={sess.sessionId}
                            className='space-y-1 rounded-md border bg-muted/20 p-2.5 text-xs'
                          >
                            <div className='flex items-center justify-between gap-2'>
                              <span className='truncate font-medium'>
                                {sess.deviceType || sess.userAgent || sess.sessionId}
                              </span>
                              <div className='flex items-center gap-1.5'>
                                <Badge variant='outline' className='font-mono text-[10px]'>
                                  {sess.ip || '—'}
                                </Badge>
                                {(sess.city || sess.country) && (
                                  <Badge variant='secondary' className='text-[10px]'>
                                    {[sess.city, sess.country].filter(Boolean).join(', ')}
                                  </Badge>
                                )}
                                {canModerateAccounts && (
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='ghost'
                                    className='h-6 px-1.5 text-[11px] text-destructive hover:text-destructive'
                                    disabled={!bearer.trim() || revokeSingleSessionMut.isPending}
                                    onClick={() =>
                                      setConfirmAction({
                                        kind: 'revoke-single-session',
                                        sessionId: sess.sessionId,
                                        label: sess.deviceType || sess.ip || sess.sessionId,
                                      })
                                    }
                                    title={t('users.detail.revokeSessionTitle')}
                                    aria-label={t('users.detail.revokeSessionTitle')}
                                  >
                                    <X className='size-3.5' />
                                  </Button>
                                )}
                              </div>
                            </div>
                            <p className='truncate text-[11px] text-muted-foreground'>
                              {sess.userAgent || '—'}
                            </p>
                            <div className='flex flex-wrap gap-x-3 text-[11px] text-muted-foreground'>
                              <span>
                                {t('users.detail.lastUsed')}: {formatDate(sess.lastUsedAt)}
                              </span>
                              <span>
                                {t('users.detail.expiresAt')}: {formatDate(sess.expiresAt)}
                              </span>
                            </div>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>

                  {/* Account Memorial Protection */}
                  <div
                    className='space-y-3 rounded-lg border p-4'
                    data-testid='user-detail-memorial-card'
                  >
                    <div className='flex items-center justify-between gap-2'>
                      <span className='text-sm font-semibold'>
                        {t('users.detail.memorialTitle')}
                      </span>
                      <Badge
                        variant={liveUser.lifecycleState === 'memorialized' ? 'secondary' : 'outline'}
                        className='text-[10px]'
                      >
                        {liveUser.lifecycleState || 'active'}
                      </Badge>
                    </div>
                    <p className='text-xs text-muted-foreground'>
                      {t('users.detail.memorialDesc')}
                    </p>
                    {canWriteUsers &&
                      (liveUser.lifecycleState === 'memorialized' ? (
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          onClick={() => setConfirmAction({ kind: 'unmemorialize' })}
                          data-testid='user-detail-unmemorialize-btn'
                        >
                          {t('users.detail.unmemorializeBtn')}
                        </Button>
                      ) : (
                        <div className='space-y-2'>
                          <div className='grid gap-2 sm:grid-cols-2'>
                            <Input
                              value={memorialReason}
                              onChange={(e) => setMemorialReason(e.target.value)}
                              placeholder={t('users.detail.memorialReasonPlaceholder')}
                              className='h-8 text-xs'
                              data-testid='user-detail-memorial-reason'
                            />
                            <select
                              value={memorialCommentPolicy}
                              onChange={(e) =>
                                setMemorialCommentPolicy(
                                  e.target.value as 'disabled' | 'readonly' | 'open',
                                )
                              }
                              className='flex h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                            >
                              <option value='readonly'>{t('users.detail.memorialPolicyReadonly')}</option>
                              <option value='disabled'>{t('users.detail.memorialPolicyDisabled')}</option>
                              <option value='open'>{t('users.detail.memorialPolicyOpen')}</option>
                            </select>
                          </div>
                          <Button
                            type='button'
                            size='sm'
                            variant='destructive'
                            onClick={() => setConfirmAction({ kind: 'memorialize' })}
                            data-testid='user-detail-memorialize-btn'
                          >
                            {t('users.detail.memorializeBtn')}
                          </Button>
                        </div>
                      ))}
                  </div>

                  {/* Account Soft Delete / Restore / Hard Delete */}
                  {(canDeleteUsers || canPurgeUsers) && !isSelf && (
                    <div
                      className='space-y-3 rounded-lg border border-destructive/30 p-4'
                      data-testid='user-detail-deletion-card'
                    >
                      <div className='flex items-center justify-between gap-2'>
                        <span className='text-sm font-semibold text-destructive'>
                          {t('users.detail.deletionTitle')}
                        </span>
                        <Badge
                          variant={liveUser.lifecycleState === 'soft_deleted' ? 'destructive' : 'outline'}
                          className='text-[10px]'
                        >
                          {liveUser.lifecycleState || 'active'}
                        </Badge>
                      </div>
                      <p className='text-xs text-muted-foreground'>
                        {t('users.detail.deletionDesc')}
                      </p>
                      <DeleteImpactCard
                        loading={impactQ.isLoading}
                        single={impactQ.data}
                        onTransferAssets={canWriteSpaces ? () => setTransferOpen(true) : undefined}
                      />
                      {canWriteSpaces && (
                        <div className='flex justify-end'>
                          <Button
                            type='button'
                            size='sm'
                            variant='outline'
                            className='h-7 text-xs'
                            onClick={() => setTransferOpen(true)}
                            data-testid='user-detail-transfer-assets-btn'
                          >
                            <ArrowRightLeft className='mr-1.5 size-3.5' />
                            {t('users.transfer.action')}
                          </Button>
                        </div>
                      )}
                      <div className='space-y-2'>
                        <Input
                          value={deleteReason}
                          onChange={(e) => setDeleteReason(e.target.value)}
                          placeholder={t('users.softDelete.reasonPlaceholder')}
                          className='h-8 text-xs'
                        />
                        <div className='flex flex-wrap gap-2'>
                          {liveUser.lifecycleState === 'soft_deleted' ? (
                            canDeleteUsers && (
                              <Button
                                type='button'
                                size='sm'
                                variant='outline'
                                onClick={() => setConfirmAction({ kind: 'restore' })}
                                data-testid='user-detail-restore-btn'
                              >
                                <RotateCcw className='mr-1.5 size-3.5' />
                                {t('users.restore.btn')}
                              </Button>
                            )
                          ) : (
                            canDeleteUsers && (
                              <Button
                                type='button'
                                size='sm'
                                variant='destructive'
                                onClick={() => setConfirmAction({ kind: 'soft-delete' })}
                                data-testid='user-detail-soft-delete-btn'
                              >
                                <Trash2 className='mr-1.5 size-3.5' />
                                {t('users.softDelete.btn')}
                              </Button>
                            )
                          )}
                        </div>
                        {canPurgeUsers && (
                          <div className='space-y-2 border-t pt-3'>
                            <p className='text-[11px] text-muted-foreground'>
                              {t('users.purge.elevatedDesc')}
                            </p>
                            <Input
                              value={purgeConfirmName}
                              onChange={(e) => setPurgeConfirmName(e.target.value)}
                              placeholder={t('users.purge.confirmUsernameLabel', {
                                username: liveUser.username,
                              })}
                              className='h-8 text-xs'
                              data-testid='user-detail-purge-confirm-input'
                            />
                            <Button
                              type='button'
                              size='sm'
                              variant='destructive'
                              disabled={
                                !bearer.trim() ||
                                purgeMut.isPending ||
                                purgeConfirmName.trim().toLowerCase() !==
                                  liveUser.username.toLowerCase()
                              }
                              onClick={() => setConfirmAction({ kind: 'purge' })}
                              data-testid='user-detail-purge-btn'
                            >
                              {purgeMut.isPending ? (
                                <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                              ) : (
                                <Flame className='mr-1.5 size-3.5' />
                              )}
                              {t('users.purge.confirmBtn')}
                            </Button>
                          </div>
                        )}
                      </div>
                    </div>
                  )}
                </TabsContent>

                <TabsContent value='pats' className='mt-0 space-y-3'>
                  <div className='flex items-center justify-between gap-2'>
                    <p className='text-sm font-semibold'>
                      {t('users.detail.patsTitle')} ({(tokensQ.data ?? []).length})
                    </p>
                    {canWriteUsers && (
                      <Button
                        size='sm'
                        variant='destructive'
                        onClick={() => setConfirmAction({ kind: 'revoke-all-pats' })}
                        disabled={(tokensQ.data ?? []).every((tok) => Boolean(tok.revokedAt))}
                        data-testid='user-detail-revoke-all-pats'
                      >
                        <Trash2 className='mr-1.5 size-3.5' />
                        {t('users.detail.revokeAllPats')}
                      </Button>
                    )}
                  </div>

                  {tokensQ.isLoading ? (
                    <div className='flex justify-center py-8'>
                      <Loader2 className='size-4 animate-spin text-muted-foreground' />
                    </div>
                  ) : (tokensQ.data ?? []).length === 0 ? (
                    <p className='py-8 text-center text-xs text-muted-foreground'>
                      {t('common.empty')}
                    </p>
                  ) : (
                    <div className='space-y-2'>
                      {(tokensQ.data ?? []).map((tok) => (
                        <div
                          key={tok.tokenId}
                          className='flex items-start justify-between gap-3 rounded-lg border p-3 text-xs'
                        >
                          <div className='min-w-0 space-y-1'>
                            <div className='flex flex-wrap items-center gap-1.5'>
                              <span className='font-medium'>{tok.name}</span>
                              <Badge variant='outline' className='font-mono text-[10px]'>
                                {tok.prefix}…
                              </Badge>
                              {tok.revokedAt ? (
                                <Badge variant='destructive' className='text-[10px]'>
                                  {t('users.detail.revokedBadge')}
                                </Badge>
                              ) : (
                                <Badge variant='secondary' className='text-[10px]'>
                                  {t('spaces.active')}
                                </Badge>
                              )}
                            </div>
                            <div className='flex flex-wrap gap-1'>
                              {(tok.scopes ?? []).map((sc) => (
                                <Badge key={sc} variant='outline' className='font-mono text-[10px]'>
                                  {sc}
                                </Badge>
                              ))}
                            </div>
                            <p className='text-[11px] text-muted-foreground'>
                              {t('users.detail.lastUsed')}: {formatDate(tok.lastUsedAt)} ·{' '}
                              {t('users.detail.expiresAt')}: {formatDate(tok.expiresAt)}
                            </p>
                          </div>
                          {canWriteUsers && !tok.revokedAt && (
                            <Button
                              size='sm'
                              variant='ghost'
                              className='h-7 shrink-0 text-destructive'
                              disabled={revokeTokenMut.isPending}
                              onClick={() =>
                                setConfirmAction({
                                  kind: 'revoke-single-pat',
                                  tokenId: tok.tokenId,
                                  tokenName: tok.name || tok.prefix,
                                })
                              }
                              data-testid={`user-detail-revoke-pat-${tok.tokenId}`}
                            >
                              <Trash2 className='size-3.5' />
                            </Button>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </TabsContent>

                <TabsContent value='access' className='mt-0 space-y-5'>
                  <UserOrgRbacPanel user={liveUser} onUpdated={refreshDetail} />

                  <div className='space-y-2 rounded-lg border p-4'>
                    <div className='flex items-center justify-between gap-2'>
                      <div className='flex items-center gap-2 text-sm font-semibold'>
                        <Building2 className='size-4 text-primary' />
                        <span>
                          {t('users.detail.teamsTitle')} ({(teamsQ.data ?? []).length})
                        </span>
                      </div>
                      {canWriteTeams && (
                        <Button
                          size='sm'
                          variant='outline'
                          className='text-destructive'
                          disabled={(teamsQ.data ?? []).length === 0}
                          onClick={() => setConfirmAction({ kind: 'remove-all-teams' })}
                        >
                          {t('users.detail.removeAllTeams')}
                        </Button>
                      )}
                    </div>
                    {teamsQ.isLoading ? (
                      <Loader2 className='mx-auto my-4 size-4 animate-spin text-muted-foreground' />
                    ) : (teamsQ.data ?? []).length === 0 ? (
                      <p className='py-3 text-center text-xs text-muted-foreground'>
                        {t('common.empty')}
                      </p>
                    ) : (
                      <div className='flex flex-wrap gap-1.5'>
                        {(teamsQ.data ?? []).map((tm) => (
                          <Badge key={tm.teamId} variant='secondary' className='gap-1 text-xs'>
                            {tm.kind === 'organization' ? (
                              <Landmark className='size-3 text-primary' />
                            ) : (
                              <Building2 className='size-3' />
                            )}
                            <span>{tm.name}</span>
                            <span className='opacity-60'>({tm.kind})</span>
                            {canWriteTeams && (
                              <button
                                type='button'
                                onClick={() =>
                                  setConfirmAction({
                                    kind: 'remove-single-team',
                                    teamId: tm.teamId,
                                    teamName: tm.name,
                                  })
                                }
                                className='ml-0.5 rounded-full hover:text-destructive'
                                aria-label={`Remove ${tm.name}`}
                              >
                                <X className='size-3' />
                              </button>
                            )}
                          </Badge>
                        ))}
                      </div>
                    )}
                    {canWriteTeams && (
                      <div className='flex flex-wrap items-center gap-2 border-t pt-2'>
                        <div className='min-w-[180px] flex-1'>
                          <RemoteEntityCombobox
                            queryKeyPrefix={`user-detail-add-team-${liveUser.accountId}`}
                            fetchPage={fetchAdminTeamOptions}
                            value={addTeamId}
                            selectedLabel={addTeamLabel}
                            placeholder={t('users.teamsPlaceholder')}
                            searchPlaceholder={t('combobox.searchTeams')}
                            testId='user-detail-add-team-select'
                            onChange={(val, opt) => {
                              setAddTeamId(val)
                              setAddTeamLabel(opt?.label ?? '')
                            }}
                          />
                        </div>
                        <select
                          value={addTeamRole}
                          onChange={(e) =>
                            setAddTeamRole(e.target.value as 'member' | 'manager' | 'owner')
                          }
                          className='flex h-9 rounded-md border border-input bg-background px-2 text-xs'
                        >
                          <option value='member'>{t('teams.memberRoles.member')}</option>
                          <option value='manager'>{t('teams.memberRoles.manager')}</option>
                          <option value='owner'>{t('teams.memberRoles.owner')}</option>
                        </select>
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          disabled={!addTeamId || addTeamMut.isPending}
                          onClick={() => addTeamMut.mutate()}
                          data-testid='user-detail-add-team-btn'
                        >
                          <Plus className='mr-1 size-3.5' />
                          {t('common.add')}
                        </Button>
                      </div>
                    )}
                  </div>

                  <div className='space-y-2 rounded-lg border p-4'>
                    <div className='flex items-center justify-between gap-2'>
                      <div className='flex items-center gap-2 text-sm font-semibold'>
                        <ShieldAlert className='size-4 text-primary' />
                        <span>
                          {t('acl.directRules')} ({aclAuditQ.data?.directRules?.length ?? 0})
                        </span>
                      </div>
                      {canWriteAcl && (
                        <Button
                          size='sm'
                          variant='destructive'
                          disabled={(aclAuditQ.data?.directRules?.length ?? 0) === 0}
                          onClick={() => setConfirmAction({ kind: 'revoke-all-acl' })}
                        >
                          {t('acl.revokeAllDirect')}
                        </Button>
                      )}
                    </div>
                    <p className='text-xs text-muted-foreground'>
                      {t('acl.accessibleSpaces')}: {aclAuditQ.data?.accessibleSpaceIds?.length ?? 0}
                    </p>
                    {aclAuditQ.isLoading ? (
                      <Loader2 className='mx-auto my-4 size-4 animate-spin text-muted-foreground' />
                    ) : (aclAuditQ.data?.directRules ?? []).length === 0 ? (
                      <p className='py-3 text-center text-xs text-muted-foreground'>
                        {t('common.empty')}
                      </p>
                    ) : (
                      <div className='space-y-1.5'>
                        {(aclAuditQ.data?.directRules ?? []).map((rule) => (
                          <div
                            key={rule.ruleId}
                            className='flex items-center justify-between gap-2 rounded-md border px-2.5 py-2 text-xs'
                          >
                            <div className='min-w-0 space-y-0.5'>
                              <div className='flex flex-wrap items-center gap-1'>
                                <Badge
                                  variant={rule.effect === 'deny' ? 'destructive' : 'secondary'}
                                  className='text-[10px]'
                                >
                                  {rule.effect}
                                </Badge>
                                <span className='font-mono text-[11px]'>{rule.spaceId}</span>
                                <span className='text-muted-foreground'>
                                  · {rule.targetKind}
                                </span>
                              </div>
                              <p className='truncate text-[11px] text-muted-foreground'>
                                {(rule.capabilities ?? []).join(', ')}
                              </p>
                            </div>
                            {canWriteAcl && (
                              <Button
                                size='icon'
                                variant='ghost'
                                className='h-6 w-6 shrink-0 text-destructive'
                                aria-label={t('common.delete')}
                                title={t('common.delete')}
                                onClick={() =>
                                  setConfirmAction({
                                    kind: 'delete-single-acl',
                                    spaceId: rule.spaceId,
                                    ruleId: rule.ruleId,
                                  })
                                }
                                data-testid={`user-detail-delete-acl-${rule.ruleId}`}
                              >
                                <Trash2 className='size-3.5' />
                              </Button>
                            )}
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                </TabsContent>

                <TabsContent value='activity' className='mt-0 space-y-3'>
                  <ElevatedBearerBar
                    description={t('users.detail.activityBearerNotice')}
                  />
                  {bearer.trim() && (
                    <div className='space-y-2'>
                      <div className='flex items-center justify-between text-xs text-muted-foreground'>
                        <span>{t('users.detail.activityRecentTitle')}</span>
                        <a
                          href={`/audit-logs?actor=${encodeURIComponent(`uuid:${liveUser.accountId}`)}`}
                          className='text-primary hover:underline'
                        >
                          {t('users.detail.openInAuditLogs')}
                        </a>
                      </div>
                      {activityQ.isLoading ? (
                        <Loader2 className='mx-auto my-6 size-4 animate-spin text-muted-foreground' />
                      ) : activityQ.isError ? (
                        <p className='rounded-md border border-destructive/30 p-3 text-xs text-destructive'>
                          {parseAdminError(activityQ.error).message}
                        </p>
                      ) : (activityQ.data?.items ?? []).length === 0 ? (
                        <p className='py-6 text-center text-xs text-muted-foreground'>
                          {t('common.empty')}
                        </p>
                      ) : (
                        <div className='space-y-1.5'>
                          {(activityQ.data?.items ?? []).map((ev) => (
                            <div
                              key={ev.id}
                              className='rounded-md border px-3 py-2 text-xs space-y-0.5'
                            >
                              <div className='flex items-center justify-between gap-2'>
                                <div className='flex items-center gap-1.5 min-w-0'>
                                  {ev.category && (
                                    <Badge variant='outline' className='h-4 px-1 text-[10px]'>
                                      {ev.category}
                                    </Badge>
                                  )}
                                  <span className='font-mono font-medium truncate'>
                                    {ev.action}
                                  </span>
                                </div>
                                <Badge
                                  variant={
                                    ev.outcome === 'denied' || ev.outcome === 'failed'
                                      ? 'destructive'
                                      : 'secondary'
                                  }
                                  className='h-4 px-1.5 text-[10px] shrink-0'
                                >
                                  {ev.outcome}
                                </Badge>
                              </div>
                              {(ev.summary || ev.objectDisplay) && (
                                <p className='text-[11px] text-muted-foreground truncate'>
                                  {ev.summary || ev.objectDisplay}
                                </p>
                              )}
                              <div className='flex items-center justify-between text-[10px] text-muted-foreground font-mono'>
                                <span>{formatDate(ev.occurredAt)}</span>
                                <span>{ev.clientIp || ev.correlationId.slice(0, 12)}</span>
                              </div>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  )}
                </TabsContent>
              </div>
            </Tabs>
          )}
        </SheetContent>
      </Sheet>

      <ConfirmDialog
        open={confirmAction !== null}
        onOpenChange={(o) => !o && setConfirmAction(null)}
        destructive
        title={
          confirmAction?.kind === 'reset-factor'
            ? t('factorRecovery.reset')
            : confirmAction?.kind === 'logout-all'
              ? t('users.detail.logoutAllBtn')
              : confirmAction?.kind === 'revoke-single-session'
                ? t('users.detail.revokeSessionTitle')
                : confirmAction?.kind === 'memorialize'
                  ? t('users.detail.memorializeBtn')
                  : confirmAction?.kind === 'unmemorialize'
                    ? t('users.detail.unmemorializeBtn')
                    : confirmAction?.kind === 'soft-delete'
                      ? t('users.softDelete.confirmTitle')
                      : confirmAction?.kind === 'restore'
                        ? t('users.restore.confirmTitle')
                        : confirmAction?.kind === 'purge'
                          ? t('users.purge.confirmBtn')
                          : confirmAction?.kind === 'revoke-all-pats'
                            ? t('users.detail.revokeAllPats')
                            : confirmAction?.kind === 'revoke-single-pat'
                              ? t('users.detail.revokeSinglePatTitle')
                              : confirmAction?.kind === 'remove-all-teams'
                                ? t('users.detail.removeAllTeams')
                                : confirmAction?.kind === 'remove-single-team'
                                  ? t('teams.removeMember')
                                  : confirmAction?.kind === 'delete-single-acl'
                                    ? t('acl.deleteRuleConfirmTitle')
                                    : t('acl.revokeAllDirect')
        }
        desc={
          confirmAction?.kind === 'revoke-single-pat'
            ? t('users.detail.revokeSinglePatDesc', { name: confirmAction.tokenName })
            : confirmAction?.kind === 'revoke-single-session'
              ? t('users.detail.revokeSingleSessionDesc', { session: confirmAction.label })
              : confirmAction?.kind === 'remove-single-team'
                ? t('users.detail.removeSingleTeamDesc', { team: confirmAction.teamName })
                : t('users.detail.confirmDestructiveDesc', {
                    name: user?.nickname || user?.username || '',
                  })
        }
        confirmText={t('common.confirm')}
        cancelBtnText={t('common.cancel')}
        isLoading={
          resetFactorMut.isPending ||
          logoutAllMut.isPending ||
          revokeSingleSessionMut.isPending ||
          memorializeMut.isPending ||
          unmemorializeMut.isPending ||
          softDeleteMut.isPending ||
          restoreMut.isPending ||
          purgeMut.isPending ||
          revokeTokenMut.isPending ||
          revokeAllTokensMut.isPending ||
          removeAllTeamsMut.isPending ||
          removeSingleTeamMut.isPending ||
          revokeAllAclMut.isPending ||
          deleteSingleAclMut.isPending
        }
        handleConfirm={() => {
          if (!confirmAction) return
          if (confirmAction.kind === 'reset-factor') resetFactorMut.mutate(confirmAction.requestId)
          else if (confirmAction.kind === 'logout-all') logoutAllMut.mutate()
          else if (confirmAction.kind === 'revoke-single-session')
            revokeSingleSessionMut.mutate(confirmAction.sessionId)
          else if (confirmAction.kind === 'memorialize') memorializeMut.mutate()
          else if (confirmAction.kind === 'unmemorialize') unmemorializeMut.mutate()
          else if (confirmAction.kind === 'soft-delete') softDeleteMut.mutate()
          else if (confirmAction.kind === 'restore') restoreMut.mutate()
          else if (confirmAction.kind === 'purge') purgeMut.mutate()
          else if (confirmAction.kind === 'revoke-all-pats') revokeAllTokensMut.mutate()
          else if (confirmAction.kind === 'revoke-single-pat')
            revokeTokenMut.mutate(confirmAction.tokenId)
          else if (confirmAction.kind === 'remove-all-teams') removeAllTeamsMut.mutate()
          else if (confirmAction.kind === 'remove-single-team')
            removeSingleTeamMut.mutate(confirmAction.teamId)
          else if (confirmAction.kind === 'revoke-all-acl') revokeAllAclMut.mutate()
          else if (confirmAction.kind === 'delete-single-acl')
            deleteSingleAclMut.mutate({
              spaceId: confirmAction.spaceId,
              ruleId: confirmAction.ruleId,
            })
        }}
      />

      <TransferAssetsDialog
        open={transferOpen}
        user={liveUser ?? null}
        onOpenChange={setTransferOpen}
        onCompleted={refreshDetail}
      />
    </>
  )
}
