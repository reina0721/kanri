import { FactorEnrollment } from '@/features/auth/FactorEnrollment'
import { isPasswordPolicySatisfied } from '@/features/auth/passwordPolicy'
import { PasswordPolicyChecklist } from '@/features/auth/PasswordPolicyChecklist'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kanri/design-system/office'
import { Avatar, AvatarFallback, AvatarImage } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import { Checkbox } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Switch } from '@kanri/design-system/office'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kanri/design-system/office'
import { useDesignModeStore, type ThemeMode } from '@/features/designtoggle/designmode'
import { NotificationSettingsTab } from '@/features/settings/NotificationSettingsTab'
import { OfflineCacheCard, PasskeysCard } from '@/features/settings/PasskeysAndOfflineCard'
import { UploadRulesSettingsTab } from '@/features/settings/UploadRulesSettingsTab'
import * as authAPI from '@/lib/api/auth'
import { resolveApiUrl } from '@/lib/api/client'
import * as dlpAPI from '@/lib/api/dlp'
import { mapApiError } from '@/lib/api/errors'
import * as syncAPI from '@/lib/api/syncClients'
import type {
  ActiveSession,
  DLPStatusResponse,
  MyTeamMembership,
  OfflineSession,
  PATScopeInfo,
  PersonalAccessToken,
  SyncClient,
  TwoFactorStatus,
} from '@kanri/contracts-sdk'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { SUPPORTED_LOCALES } from '@/lib/i18n'
import { useFileDropPaste } from '@/lib/upload/fileDropPaste'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import {
  ACCENT_COLOR_PRESETS,
  useUserSettingsStore,
  type EditorMode,
} from '@/stores/userSettings'
import {
  AlertTriangle,
  Bell,
  Building2,
  Camera,
  CheckCircle2,
  Copy,
  HardDrive,
  KeyRound,
  Laptop,
  Loader2,
  LogOut,
  Mail,
  Monitor,
  Moon,
  Shield,
  ShieldCheck,
  SlidersHorizontal,
  Smartphone,
  Sun,
  Trash2,
  User,
  XCircle,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import { queryClient } from '@/lib/queryClient'

const COMMON_TIMEZONES = [
  'UTC',
  'Asia/Shanghai',
  'Asia/Hong_Kong',
  'Asia/Taipei',
  'Asia/Tokyo',
  'Asia/Seoul',
  'Asia/Singapore',
  'Europe/London',
  'Europe/Berlin',
  'Europe/Paris',
  'America/New_York',
  'America/Chicago',
  'America/Denver',
  'America/Los_Angeles',
  'Australia/Sydney',
] as const

export function SettingsPage() {
  const { t, i18n } = useTranslation('kanri')
  const profile = useSessionStore((s) => s.profile)
  const setProfile = useSessionStore((s) => s.setProfile)
  const locale = useUserSettingsStore((s) => s.locale)
  const setLocale = useUserSettingsStore((s) => s.setLocale)
  const timezone = useUserSettingsStore((s) => s.timezone)
  const setTimezone = useUserSettingsStore((s) => s.setTimezone)
  const accentColor = useUserSettingsStore((s) => s.accentColor)
  const setAccentColor = useUserSettingsStore((s) => s.setAccentColor)
  const reducedMotion = useUserSettingsStore((s) => s.reducedMotion)
  const setReducedMotion = useUserSettingsStore((s) => s.setReducedMotion)
  const editorMode = useUserSettingsStore((s) => s.editorMode)
  const setEditorMode = useUserSettingsStore((s) => s.setEditorMode)
  const themeMode = useDesignModeStore((s) => s.mode)
  const setThemeMode = useDesignModeStore((s) => s.setMode)
  const siteConfig = useSiteConfigStore((s) => s.config)
  const spaces = useSpacesStore((s) => s.spaces)
  const notificationsEnabled = siteConfig.features.notificationsEnabled
  const mobileOfflineCacheEnabled = siteConfig.features.mobileOfflineCacheEnabled

  const detectedTz = useMemo(() => {
    try {
      return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
    } catch {
      return 'UTC'
    }
  }, [])
  const timezoneOptions = useMemo(() => {
    const set = new Set<string>(COMMON_TIMEZONES)
    if (detectedTz) set.add(detectedTz)
    if (timezone) set.add(timezone)
    return Array.from(set)
  }, [detectedTz, timezone])
  const effectiveTimezone = timezone || detectedTz

  const avatarInputRef = useRef<HTMLInputElement | null>(null)
  const scopesInitializedRef = useRef(false)

  // Profile & Teams & Change Email state
  const [nickname, setNickname] = useState(profile?.nickname || '')
  const [jobTitle, setJobTitle] = useState(profile?.jobTitle || '')
  const [department, setDepartment] = useState(profile?.department || '')
  const [signature, setSignature] = useState(profile?.signature || '')
  const [savingProfile, setSavingProfile] = useState(false)
  const [uploadingAvatar, setUploadingAvatar] = useState(false)
  const [myTeams, setMyTeams] = useState<MyTeamMembership[]>([])
  const [changeEmailOpen, setChangeEmailOpen] = useState(false)
  const [ceNewEmail, setCeNewEmail] = useState('')
  const [cePassword, setCePassword] = useState('')
  const [ceOldCode, setCeOldCode] = useState('')
  const [ceNewCode, setCeNewCode] = useState('')
  const [ceBusy, setCeBusy] = useState(false)

  // Security, DLP & 2FA state
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmNewPassword, setConfirmNewPassword] = useState('')
  const [pwdVerificationCode, setPwdVerificationCode] = useState('')
  const [sendingPwdCode, setSendingPwdCode] = useState(false)
  const [pwdCodeCooldown, setPwdCodeCooldown] = useState(0)
  const [changingPwd, setChangingPwd] = useState(false)
  const [sessions, setSessions] = useState<ActiveSession[]>([])
  const [dlpStatus, setDlpStatus] = useState<DLPStatusResponse | null>(null)
  const [logoutAllOpen, setLogoutAllOpen] = useState(false)
  const [logoutAllKeepCurrent, setLogoutAllKeepCurrent] = useState(true)
  const [loggingOutAll, setLoggingOutAll] = useState(false)
  const [twoFA, setTwoFA] = useState<TwoFactorStatus | null>()
  const [disable2faOpen, setDisable2faOpen] = useState(false)
  const [disablePwd, setDisablePwd] = useState('')
  const [disableCode, setDisableCode] = useState('')
  const [twoFABusy, setTwoFABusy] = useState(false)

  // PAT state
  const [pats, setPats] = useState<PersonalAccessToken[]>([])
  const [scopes, setScopes] = useState<PATScopeInfo[]>([])
  const [patName, setPatName] = useState('')
  const [patScopes, setPatScopes] = useState<string[]>([])
  const [patExpiresDays, setPatExpiresDays] = useState('')
  const [createdToken, setCreatedToken] = useState<string | null>(null)
  const [creatingPat, setCreatingPat] = useState(false)

  // Sync clients & Offline leases state
  const [clients, setClients] = useState<SyncClient[]>([])
  const [revokeDeviceTarget, setRevokeDeviceTarget] = useState<SyncClient | null>(null)
  const [offlineSessions, setOfflineSessions] = useState<OfflineSession[]>([])
  const [revokeOfflineTarget, setRevokeOfflineTarget] = useState<OfflineSession | null>(null)

  useEffect(() => {
    setNickname(profile?.nickname || '')
    setJobTitle(profile?.jobTitle || '')
    setDepartment(profile?.department || '')
    setSignature(profile?.signature || '')
  }, [profile])

  const loadSecurityAndSync = useCallback(async () => {
    const [sessRes, twoFARes, patRes, clientRes, teamsRes, dlpRes, offlineRes] = await Promise.all([
      authAPI.listMySessions().catch(() => []),
      authAPI.get2FAStatus().catch(() => null),
      siteConfig.pats.enabled ? syncAPI.listMyPATs().catch(() => []) : Promise.resolve([]),
      syncAPI.listMySyncClients().catch(() => []),
      typeof authAPI.listMyTeams === 'function'
        ? authAPI.listMyTeams().catch(() => [])
        : Promise.resolve([]),
      typeof dlpAPI.getDLPStatus === 'function'
        ? dlpAPI.getDLPStatus().catch(() => null)
        : Promise.resolve(null),
      mobileOfflineCacheEnabled && typeof syncAPI.listOfflineSessions === 'function'
        ? syncAPI.listOfflineSessions().catch(() => [])
        : Promise.resolve([]),
    ])
    setSessions(sessRes)
    setTwoFA(twoFARes)
    setPats(patRes)
    setClients(clientRes)
    setMyTeams(teamsRes)
    setDlpStatus(dlpRes)
    setOfflineSessions(offlineRes)
  }, [siteConfig.pats.enabled, mobileOfflineCacheEnabled])

  useEffect(() => {
    void loadSecurityAndSync()
  }, [loadSecurityAndSync])

  useEffect(() => {
    if (!siteConfig.pats.enabled) return
    const request = new AbortController()
    void syncAPI.listPATScopes(request.signal).then((items) => {
      if (request.signal.aborted) return
      setScopes(items)
      if (items.length > 0 && !scopesInitializedRef.current) {
        scopesInitializedRef.current = true
        setPatScopes(items.slice(0, 3).map((s) => s.scope))
      }
    }).catch(() => {
      if (!request.signal.aborted) setScopes([])
    })
    return () => request.abort()
  }, [i18n.language, siteConfig.pats.enabled])

  const handleAvatarSelected = async (file: File | undefined) => {
    if (!file) return
    const maxMb = siteConfig.portal.avatarMaxSizeMb || 5
    const allowed = siteConfig.portal.avatarAllowedMimeTypes
    if (file.size > maxMb * 1024 * 1024) {
      toast.error(t('settings.avatarTooLarge', { maxMb }))
      return
    }
    if (allowed.length > 0 && file.type && !allowed.includes(file.type)) {
      toast.error(t('settings.avatarInvalidType'))
      return
    }
    setUploadingAvatar(true)
    try {
      const updated = await authAPI.uploadMyAvatar(file)
      setProfile(updated)
      toast.success(t('settings.avatarUpdated'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setUploadingAvatar(false)
      if (avatarInputRef.current) avatarInputRef.current.value = ''
    }
  }

  const {
    dragActive: avatarDragActive,
    dropHandlers: avatarDropHandlers,
    pasteHandler: avatarPasteHandler,
  } = useFileDropPaste({
    disabled: uploadingAvatar,
    maxFiles: 1,
    onFiles: (files) => {
      if (files[0]) void handleAvatarSelected(files[0])
    },
  })

  const handleSaveProfile = async (e: React.FormEvent) => {
    e.preventDefault()
    setSavingProfile(true)
    try {
      const updated = await authAPI.patchMyProfile({
        nickname: nickname.trim() || undefined,
        jobTitle: jobTitle.trim() || undefined,
        department: department.trim() || undefined,
        signature: signature.trim() || undefined,
      })
      setProfile(updated)
      toast.success(t('settings.profileSaved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSavingProfile(false)
    }
  }

  useEffect(() => {
    if (pwdCodeCooldown <= 0) return
    const timer = window.setInterval(() => {
      setPwdCodeCooldown((c) => (c > 0 ? c - 1 : 0))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [pwdCodeCooldown])

  const requireMfaOnPwdChange = siteConfig.auth.requireMfaOnPasswordChange ?? true
  const requireEmailVerifyOnPwdChange =
    siteConfig.auth.requireEmailVerificationOnPasswordChange ?? false
  const pwdNeedsTotp = Boolean(
    twoFA?.enabled && twoFA.method === 'totp' && requireMfaOnPwdChange,
  )
  const pwdNeedsEmailCode = Boolean(
    !pwdNeedsTotp &&
      ((twoFA?.enabled && twoFA.method === 'email' && requireMfaOnPwdChange) ||
        requireEmailVerifyOnPwdChange),
  )
  const pwdMismatch =
    confirmNewPassword.length > 0 && newPassword !== confirmNewPassword
  const pwdPolicyOk = isPasswordPolicySatisfied(newPassword, siteConfig.auth)

  const handleSendPasswordEmailCode = async () => {
    setSendingPwdCode(true)
    try {
      const res = await authAPI.sendBoundEmailCode('update-password')
      setPwdCodeCooldown(res.cooldownSeconds ?? 60)
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSendingPwdCode(false)
    }
  }

  const handleChangePassword = async (e: React.FormEvent) => {
    e.preventDefault()
    if (newPassword !== confirmNewPassword) {
      toast.error(t('auth.passwordMismatch'))
      return
    }
    if (!pwdPolicyOk) {
      toast.error(t('errors.passwordPolicyFailed'))
      return
    }
    const trimmedCode = pwdVerificationCode.trim()
    if ((pwdNeedsTotp || pwdNeedsEmailCode) && !trimmedCode) {
      toast.error(
        pwdNeedsTotp
          ? t('errors.totpCodeRequired')
          : t('errors.verificationCodeRequired'),
      )
      return
    }
    setChangingPwd(true)
    try {
      await authAPI.changeMyPassword({
        oldPassword,
        newPassword,
        ...(pwdNeedsTotp || pwdNeedsEmailCode ? { verificationCode: trimmedCode } : {}),
      })
      setOldPassword('')
      setNewPassword('')
      setConfirmNewPassword('')
      setPwdVerificationCode('')
      toast.success(t('settings.passwordChanged'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setChangingPwd(false)
    }
  }

  const handleSendDisableEmailCode = async () => {
    try {
      await authAPI.sendMy2FAEmailCode('delete-email-2fa')
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleDisable2FA = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!twoFA) return
    setTwoFABusy(true)
    try {
      if (twoFA.method === 'email') {
        await authAPI.disableEmail2FA({ password: disablePwd, verificationCode: disableCode.trim() })
      } else {
        await authAPI.disableTOTP({ password: disablePwd, totpCode: disableCode.trim() })
      }
      setDisable2faOpen(false)
      setDisablePwd('')
      setDisableCode('')
      setTwoFA({ enabled: false, method: 'none' })
      toast.success(t('settings.twoFactorDisabled'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setTwoFABusy(false)
    }
  }

  const handleRevokeSession = async (sessionId: string) => {
    try {
      await authAPI.revokeMySession(sessionId)
      setSessions((prev) => prev.filter((s) => s.sessionId !== sessionId))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleToggleTrustSession = async (sess: ActiveSession) => {
    try {
      const res = sess.trusted
        ? await authAPI.untrustSession(sess.sessionId)
        : await authAPI.trustSession(sess.sessionId)
      setSessions((prev) =>
        prev.map((item) =>
          item.sessionId === sess.sessionId ? { ...item, trusted: res.trusted } : item,
        ),
      )
      toast.success(
        res.trusted ? t('settings.sessionTrustedToast') : t('settings.sessionUntrustedToast'),
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const executeLogoutAll = async () => {
    setLoggingOutAll(true)
    try {
      await authAPI.logoutAll(logoutAllKeepCurrent)
      setLogoutAllOpen(false)
      if (!logoutAllKeepCurrent) {
        queryClient.clear()
        setProfile(null)
      } else {
        toast.success(t('settings.logoutAllSuccess'))
        await loadSecurityAndSync()
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoggingOutAll(false)
    }
  }

  const handleSendOldEmailCode = async () => {
    try {
      await authAPI.sendBoundEmailCode('update-email')
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleSendNewEmailCode = async () => {
    const clean = ceNewEmail.trim()
    if (!clean.includes('@')) {
      toast.error(t('auth.magicLinkPlaceholder'))
      return
    }
    try {
      await authAPI.sendVerificationEmailCode({ email: clean, purpose: 'update-email' })
      toast.success(t('stepUp.emailSent'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleChangeEmailSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!profile?.email) return
    setCeBusy(true)
    try {
      const res = await authAPI.changeMyEmail({
        oldEmail: profile.email,
        newEmail: ceNewEmail.trim(),
        password: cePassword,
        oldVerificationCode: ceOldCode.trim(),
        newVerificationCode: ceNewCode.trim(),
      })
      setProfile({ ...profile, email: res.email })
      setChangeEmailOpen(false)
      setCeNewEmail('')
      setCePassword('')
      setCeOldCode('')
      setCeNewCode('')
      toast.success(t('settings.emailChangedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCeBusy(false)
    }
  }

  const executeRevokeOffline = async (lease: OfflineSession) => {
    setRevokeOfflineTarget(null)
    try {
      await syncAPI.revokeOfflineSession(lease.sessionId)
      setOfflineSessions((prev) => prev.filter((item) => item.sessionId !== lease.sessionId))
      toast.success(t('settings.offlineRevokedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleCreatePat = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!patName.trim() || patScopes.length === 0) return
    setCreatingPat(true)
    try {
      const res = await syncAPI.createMyPAT({
        name: patName.trim(),
        scopes: patScopes,
        expiresInDays: patExpiresDays ? Number(patExpiresDays) : undefined,
      })
      setCreatedToken(res.token)
      setPatName('')
      setPats((prev) => [res.item, ...prev])
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreatingPat(false)
    }
  }

  const handleRevokePat = async (id: string) => {
    try {
      await syncAPI.revokeMyPAT(id)
      setPats((prev) => prev.filter((p) => p.id !== id))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const executeRevokeClient = async (client: SyncClient) => {
    setRevokeDeviceTarget(null)
    try {
      await syncAPI.revokeMySyncClient(client.clientId)
      setClients((prev) => prev.filter((c) => c.clientId !== client.clientId))
      toast.success(t('settings.devicesRevoked'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const scopeTitle = (scope: string) => t(`settings.patScopes.${scope}`, {
    nsSeparator: false,
    defaultValue: t('settings.patCustomScope'),
  })
  const scopeDescriptions = new Map(scopes.map((s) => [s.scope, s.description]))
  const displayName = profile?.nickname || profile?.username || ''
  const passwordRuleParts: string[] = []
  if (siteConfig.auth.passwordRequireUppercase) passwordRuleParts.push('A-Z')
  if (siteConfig.auth.passwordRequireLowercase) passwordRuleParts.push('a-z')
  if (siteConfig.auth.passwordRequireDigit) passwordRuleParts.push('0-9')
  if (siteConfig.auth.passwordRequireSymbol) passwordRuleParts.push('#!@')

  let factorStatusLabel = t('common.loading')
  if (twoFA === null) factorStatusLabel = t('factorRecovery.statusUnavailable')
  if (twoFA) {
    factorStatusLabel = t('settings.twoFactorDisabled')
    if (twoFA.enabled) {
      factorStatusLabel = twoFA.method === 'email' ? t('settings.twoFactorEmailActive') : t('settings.twoFactorTotpActive')
    }
  }

  return (
    <div className="mx-auto w-full max-w-4xl space-y-6 px-4 py-6 sm:px-8">
      <div className="border-b pb-4">
        <h1 className="text-2xl font-semibold tracking-tight">{t('settings.title')}</h1>
        {profile && (
          <p className="mt-1 text-xs text-muted-foreground">
            {displayName}
            {profile.email ? ` · ${profile.email}` : ''}
            {profile.createdAt && (
              <span data-testid="settings-registered-at">
                {' · '}
                {t('settings.registeredAt')}: {formatDateTime(profile.createdAt, i18n.language)}
              </span>
            )}
          </p>
        )}
      </div>

      <Tabs defaultValue="profile" className="space-y-4">
        <TabsList
          className={`grid w-full grid-cols-2 ${
            notificationsEnabled ? 'sm:grid-cols-6' : 'sm:grid-cols-5'
          }`}
        >
          <TabsTrigger value="profile" className="gap-1.5">
            <User className="size-3.5" />
            <span>{t('settings.profileTab')}</span>
          </TabsTrigger>
          <TabsTrigger value="security" className="gap-1.5">
            <ShieldCheck className="size-3.5" />
            <span>{t('settings.securityTab')}</span>
          </TabsTrigger>
          <TabsTrigger value="tokens" className="gap-1.5">
            <KeyRound className="size-3.5" />
            <span>{t('settings.tokensTab')}</span>
          </TabsTrigger>
          <TabsTrigger value="devices" className="gap-1.5">
            <Laptop className="size-3.5" />
            <span>{t('settings.devicesTab')}</span>
          </TabsTrigger>
          <TabsTrigger
            value="upload-rules"
            className="gap-1.5"
            data-testid="settings-upload-rules-tab"
          >
            <SlidersHorizontal className="size-3.5" />
            <span>{t('uploadRules.tabLabel')}</span>
          </TabsTrigger>
          {notificationsEnabled && (
            <TabsTrigger
              value="notifications"
              className="gap-1.5"
              data-testid="settings-notifications-tab"
            >
              <Bell className="size-3.5" />
              <span>{t('settings.notificationsTab')}</span>
            </TabsTrigger>
          )}
        </TabsList>

        {/* PROFILE TAB */}
        <TabsContent value="profile" className="space-y-6 rounded-xl border bg-card p-6">
          {/* Avatar upload (click, drag-drop, or paste) */}
          <div
            tabIndex={0}
            className={`flex flex-wrap items-center gap-4 rounded-lg border-b pb-5 transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring ${
              avatarDragActive
                ? 'border-2 border-dashed border-primary bg-primary/5 p-3'
                : ''
            }`}
            data-testid="avatar-drop-zone"
            {...avatarDropHandlers}
            onPaste={avatarPasteHandler}
          >
            <Avatar className="h-16 w-16 border">
              {profile?.avatar && (
                <AvatarImage src={resolveApiUrl(profile.avatar)} alt={displayName} />
              )}
              <AvatarFallback className="text-lg font-semibold">
                {(displayName[0] || 'K').toUpperCase()}
              </AvatarFallback>
            </Avatar>
            <div className="space-y-1.5">
              <p className="text-sm font-medium">{t('settings.avatarTitle')}</p>
              <p className="text-xs text-muted-foreground">
                {t('settings.avatarHint', { maxMb: siteConfig.portal.avatarMaxSizeMb || 5 })}
              </p>
              <div className="pt-0.5">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={uploadingAvatar}
                  onClick={() => avatarInputRef.current?.click()}
                  className="gap-1.5"
                  data-testid="avatar-upload-btn"
                >
                  {uploadingAvatar ? (
                    <Loader2 className="size-3.5 animate-spin" />
                  ) : (
                    <Camera className="size-3.5" />
                  )}
                  {uploadingAvatar ? t('settings.avatarUploading') : t('settings.avatarUpload')}
                </Button>
                <input
                  ref={avatarInputRef}
                  type="file"
                  accept={siteConfig.portal.avatarAllowedMimeTypes.join(',')}
                  className="hidden"
                  onChange={(e) => void handleAvatarSelected(e.target.files?.[0])}
                />
              </div>
            </div>
          </div>

          {/* Language & 3-way Theme */}
          <div className="grid gap-4 sm:grid-cols-2 border-b pb-5">
            <div className="space-y-1.5">
              <Label>{t('settings.language')}</Label>
              <select
                value={locale}
                onChange={(e) => void setLocale(e.target.value, true)}
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
              >
                {SUPPORTED_LOCALES.map((loc) => (
                  <option key={loc.code} value={loc.code}>
                    {loc.name}
                  </option>
                ))}
              </select>
            </div>

            <div className="space-y-1.5">
              <Label>{t('settings.themeLabel')}</Label>
              <div className="grid grid-cols-3 gap-1.5">
                {(
                  [
                    { id: 'light', label: t('settings.themeLight'), icon: Sun },
                    { id: 'dark', label: t('settings.themeDark'), icon: Moon },
                    { id: 'system', label: t('settings.themeSystem'), icon: Monitor },
                  ] as Array<{ id: ThemeMode; label: string; icon: typeof Sun }>
                ).map((opt) => {
                  const Icon = opt.icon
                  const active = themeMode === opt.id
                  return (
                    <Button
                      key={opt.id}
                      type="button"
                      size="sm"
                      variant={active ? 'default' : 'outline'}
                      className="h-9 gap-1.5 text-xs"
                      onClick={() => setThemeMode(opt.id, true)}
                    >
                      <Icon className="size-3.5" />
                      {opt.label}
                    </Button>
                  )
                })}
              </div>
            </div>

            <div className="space-y-1.5">
              <Label>{t('settings.timezoneLabel')}</Label>
              <select
                value={effectiveTimezone}
                onChange={(e) => {
                  setTimezone(e.target.value, true)
                  toast.success(t('settings.profileSaved'))
                }}
                aria-label={t('settings.timezoneLabel')}
                data-testid="settings-timezone-select"
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
              >
                {timezoneOptions.map((tz) => (
                  <option key={tz} value={tz}>
                    {tz}
                  </option>
                ))}
              </select>
            </div>

            <div className="space-y-1.5">
              <Label>{t('settings.editorModeLabel')}</Label>
              <select
                value={editorMode}
                onChange={(e) => setEditorMode(e.target.value as EditorMode, true)}
                data-testid="settings-editor-mode-select"
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
              >
                <option value="wysiwyg">{t('settings.editorModeWysiwyg')}</option>
                <option value="split">{t('settings.editorModeSplit')}</option>
                <option value="markdown">{t('settings.editorModeMarkdown')}</option>
              </select>
            </div>

            <div className="space-y-1.5">
              <Label>{t('settings.accentColorLabel')}</Label>
              <div className="flex flex-wrap items-center gap-2">
                {ACCENT_COLOR_PRESETS.map((preset) => {
                  const active = (accentColor || 'default') === preset
                  const swatchClasses: Record<string, string> = {
                    default: 'bg-[#3370ff]',
                    emerald: 'bg-emerald-600',
                    blue: 'bg-[#3370ff]',
                    violet: 'bg-violet-600',
                    rose: 'bg-rose-600',
                    amber: 'bg-amber-600',
                    teal: 'bg-teal-600',
                  }
                  return (
                    <button
                      key={preset}
                      type="button"
                      onClick={() => setAccentColor(preset === 'default' ? '' : preset, true)}
                      aria-label={t(`settings.accentColors.${preset}`)}
                      data-testid={`accent-preset-${preset}`}
                      className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors ${
                        active
                          ? 'border-primary bg-primary/10 font-medium text-foreground'
                          : 'border-border text-muted-foreground hover:bg-muted/40'
                      }`}
                    >
                      <span
                        className={`h-3 w-3 rounded-full ${swatchClasses[preset] || 'bg-emerald-600'}`}
                      />
                      <span>{t(`settings.accentColors.${preset}`)}</span>
                    </button>
                  )
                })}
              </div>
            </div>

            <div className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2">
              <div>
                <Label className="text-xs font-medium">{t('settings.reducedMotionLabel')}</Label>
                <p className="text-[11px] text-muted-foreground">
                  {t('settings.reducedMotionDesc')}
                </p>
              </div>
              <Switch
                checked={reducedMotion}
                onCheckedChange={(v) => setReducedMotion(v, true)}
                aria-label={t('settings.reducedMotionLabel')}
                data-testid="settings-reduced-motion-switch"
              />
            </div>
          </div>

          <form onSubmit={(e) => void handleSaveProfile(e)} className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="settings-nickname">{t('settings.nickname')}</Label>
              <Input id="settings-nickname" value={nickname} onChange={(e) => setNickname(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="settings-job-title">{t('settings.jobTitle')}</Label>
              <Input id="settings-job-title" value={jobTitle} onChange={(e) => setJobTitle(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="settings-department">{t('settings.department')}</Label>
              <Input id="settings-department" value={department} onChange={(e) => setDepartment(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="settings-signature">{t('settings.signature')}</Label>
              <Input id="settings-signature" value={signature} onChange={(e) => setSignature(e.target.value)} />
            </div>
            <div className="sm:col-span-2 flex flex-wrap items-center gap-2">
              <Button type="submit" disabled={savingProfile}>
                {savingProfile ? t('common.saving') : t('common.save')}
              </Button>
              {profile?.email && (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setChangeEmailOpen(true)}
                  className="gap-1.5"
                  data-testid="settings-change-email-btn"
                >
                  <Mail className="size-3.5" />
                  <span>{t('settings.changeEmailButton')}</span>
                </Button>
              )}
            </div>
          </form>

          {/* My Teams / Departments */}
          <div className="space-y-3 border-t pt-5" data-testid="settings-my-teams">
            <h3 className="flex items-center gap-2 text-sm font-semibold">
              <Building2 className="size-4 text-primary" />
              <span>{t('settings.myTeamsTitle')}</span>
            </h3>
            {myTeams.length === 0 ? (
              <p className="text-xs text-muted-foreground">{t('settings.myTeamsEmpty')}</p>
            ) : (
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {myTeams.map(({ team, role }) => (
                  <div
                    key={team.teamId}
                    className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
                  >
                    <div className="min-w-0">
                      <p className="truncate font-medium text-foreground">{team.name}</p>
                      <p className="text-[11px] text-muted-foreground">
                        {team.kind === 'organization'
                          ? t('settings.teamKindOrganization')
                          : team.kind === 'department'
                            ? t('settings.teamKindDepartment')
                            : t('settings.teamKindGroup')}{' '}
                        · {t('settings.teamMembersCount', { count: team.memberCount })}
                      </p>
                    </div>
                    {role && (
                      <span className="shrink-0 rounded-full bg-primary/10 px-2 py-0.5 text-[10px] font-medium text-primary">
                        {role}
                      </span>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        </TabsContent>

        {/* SECURITY TAB */}
        <TabsContent value="security" className="space-y-6">
          {/* Password */}
          <form
            onSubmit={(e) => void handleChangePassword(e)}
            className="space-y-4 rounded-xl border bg-card p-6"
            data-testid="settings-password-form"
          >
            <div>
              <h3 className="font-semibold">{t('settings.changePassword')}</h3>
              <p className="mt-0.5 text-xs text-muted-foreground">
                {t('settings.passwordPolicyHint', {
                  min: siteConfig.auth.passwordMinLength,
                  rules: passwordRuleParts.length > 0 ? ` (${passwordRuleParts.join(', ')})` : '',
                })}
              </p>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1 sm:col-span-2">
                <Label htmlFor="settings-old-password">{t('settings.oldPassword')}</Label>
                <Input
                  id="settings-old-password"
                  type="password"
                  autoComplete="current-password"
                  value={oldPassword}
                  onChange={(e) => setOldPassword(e.target.value)}
                  required
                  data-testid="settings-old-password"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="settings-new-password">{t('settings.newPassword')}</Label>
                <Input
                  id="settings-new-password"
                  type="password"
                  autoComplete="new-password"
                  value={newPassword}
                  onChange={(e) => setNewPassword(e.target.value)}
                  minLength={siteConfig.auth.passwordMinLength}
                  required
                  data-testid="settings-new-password"
                />
                <PasswordPolicyChecklist password={newPassword} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="settings-confirm-password">{t('auth.confirmPasswordLabel')}</Label>
                <Input
                  id="settings-confirm-password"
                  type="password"
                  autoComplete="new-password"
                  value={confirmNewPassword}
                  onChange={(e) => setConfirmNewPassword(e.target.value)}
                  minLength={siteConfig.auth.passwordMinLength}
                  required
                  data-testid="settings-confirm-password"
                />
                {pwdMismatch && (
                  <p
                    className="text-[11px] text-destructive"
                    data-testid="settings-pwd-mismatch"
                  >
                    {t('auth.passwordMismatch')}
                  </p>
                )}
              </div>
            </div>
            {pwdNeedsTotp && (
              <div className="space-y-1">
                <Label htmlFor="settings-pwd-totp">{t('stepUp.totpLabel')}</Label>
                <Input
                  id="settings-pwd-totp"
                  type="text"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  placeholder={t('stepUp.codePlaceholder')}
                  value={pwdVerificationCode}
                  onChange={(e) => setPwdVerificationCode(e.target.value)}
                  required
                  data-testid="settings-pwd-totp-code"
                />
              </div>
            )}
            {pwdNeedsEmailCode && (
              <div className="space-y-1.5">
                <Label htmlFor="settings-pwd-email-code">{t('stepUp.emailCodeLabel')}</Label>
                {!siteConfig.auth.mailDeliveryEnabled && (
                  <p
                    className="text-xs text-amber-700 dark:text-amber-300"
                    data-testid="settings-pwd-mail-unavailable"
                  >
                    {t('factorRecovery.mailUnavailable')}
                  </p>
                )}
                <div className="flex gap-2">
                  <Input
                    id="settings-pwd-email-code"
                    type="text"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    placeholder={t('stepUp.codePlaceholder')}
                    value={pwdVerificationCode}
                    onChange={(e) => setPwdVerificationCode(e.target.value)}
                    required
                    data-testid="settings-pwd-email-code"
                  />
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="shrink-0"
                    disabled={
                      !siteConfig.auth.mailDeliveryEnabled ||
                      sendingPwdCode ||
                      pwdCodeCooldown > 0
                    }
                    onClick={() => void handleSendPasswordEmailCode()}
                    data-testid="settings-pwd-send-code-btn"
                  >
                    {sendingPwdCode && <Loader2 className="mr-1 size-3.5 animate-spin" />}
                    {pwdCodeCooldown > 0
                      ? t('auth.resendIn', { seconds: pwdCodeCooldown })
                      : t('auth.sendEmailCode')}
                  </Button>
                </div>
              </div>
            )}
            <Button
              type="submit"
              disabled={changingPwd || pwdMismatch}
              data-testid="settings-pwd-submit"
            >
              {changingPwd ? t('common.saving') : t('settings.changePassword')}
            </Button>
          </form>

          {/* 2FA Self-Service */}
          <div className="space-y-4 rounded-xl border bg-card p-6" data-testid="settings-2fa-card">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="font-semibold">{t('settings.twoFactorTitle')}</h3>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {factorStatusLabel}
                </p>
              </div>
              {twoFA === null && (
                <Button type="button" size="sm" variant="outline" onClick={() => { setTwoFA(undefined); void loadSecurityAndSync() }}>{t('common.refresh')}</Button>
              )}
              {twoFA?.enabled ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="text-destructive"
                  onClick={() => setDisable2faOpen((v) => !v)}
                >
                  {t('settings.disable2fa')}
                </Button>
              ) : twoFA && (
                <FactorEnrollment
                  emailAvailable={siteConfig.auth.mailDeliveryEnabled}
                  onComplete={(method) => {
                    setTwoFA({ enabled: true, method })
                    toast.success(method === 'email' ? t('settings.twoFactorEmailActive') : t('settings.twoFactorTotpActive'))
                  }}
                />
              )}
            </div>

            {disable2faOpen && twoFA?.enabled && (
              <form
                onSubmit={(e) => void handleDisable2FA(e)}
                className="space-y-3 rounded-xl border border-destructive/30 bg-destructive/5 p-4"
              >
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="space-y-1">
                    <Label className="text-xs">{t('settings.oldPassword')}</Label>
                    <Input
                      type="password"
                      value={disablePwd}
                      onChange={(e) => setDisablePwd(e.target.value)}
                      required
                    />
                  </div>
                  <div className="space-y-1">
                    <Label className="text-xs">
                      {twoFA.method === 'email'
                        ? t('stepUp.emailCodeLabel')
                        : t('stepUp.totpLabel')}
                    </Label>
                    <div className="flex gap-1.5">
                      <Input
                        value={disableCode}
                        onChange={(e) => setDisableCode(e.target.value)}
                        required
                      />
                      {twoFA.method === 'email' && (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          onClick={() => void handleSendDisableEmailCode()}
                        >
                          {t('settings.email2faSendCode')}
                        </Button>
                      )}
                    </div>
                  </div>
                </div>
                <div className="flex gap-2">
                  <Button type="submit" size="sm" variant="destructive" disabled={twoFABusy}>
                    {t('settings.disable2fa')}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    onClick={() => setDisable2faOpen(false)}
                  >
                    {t('common.cancel')}
                  </Button>
                </div>
              </form>
            )}
          </div>

          {/* Personal DLP & Current IP Status */}
          {dlpStatus && (
            <div
              className="space-y-3 rounded-xl border bg-card p-6"
              data-testid="settings-dlp-status-card"
            >
              <div className="flex items-center gap-2">
                <Shield className="size-4 text-primary" />
                <h3 className="font-semibold">{t('settings.dlpStatusTitle')}</h3>
              </div>
              <div className="grid gap-3 sm:grid-cols-3 text-xs">
                <div className="rounded-lg border bg-muted/20 p-3 space-y-1">
                  <p className="text-muted-foreground">{t('settings.dlpClientIp')}</p>
                  <p className="font-mono font-medium text-foreground">
                    {dlpStatus.clientIp || '—'}
                  </p>
                </div>
                <div className="rounded-lg border bg-muted/20 p-3 space-y-1">
                  <p className="text-muted-foreground">{t('settings.dlpDownloadPolicy')}</p>
                  <p className="inline-flex items-center gap-1 font-medium">
                    {dlpStatus.downloadIpAllowed ? (
                      <>
                        <CheckCircle2 className="size-3.5 text-emerald-600" />
                        <span>{t('acl.explainAllowed')}</span>
                      </>
                    ) : (
                      <>
                        <XCircle className="size-3.5 text-destructive" />
                        <span>{t('acl.explainDenied')}</span>
                      </>
                    )}
                  </p>
                </div>
                <div className="rounded-lg border bg-muted/20 p-3 space-y-1">
                  <p className="text-muted-foreground">{t('settings.dlpSyncPolicy')}</p>
                  <p className="inline-flex items-center gap-1 font-medium">
                    {dlpStatus.syncIpAllowed ? (
                      <>
                        <CheckCircle2 className="size-3.5 text-emerald-600" />
                        <span>{t('acl.explainAllowed')}</span>
                      </>
                    ) : (
                      <>
                        <XCircle className="size-3.5 text-destructive" />
                        <span>{t('acl.explainDenied')}</span>
                      </>
                    )}
                  </p>
                </div>
              </div>
            </div>
          )}

          {/* Active Sessions */}
          <div className="space-y-3 rounded-xl border bg-card p-6">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="font-semibold">{t('settings.activeSessions')}</h3>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="gap-1.5 text-destructive hover:text-destructive"
                onClick={() => setLogoutAllOpen(true)}
                data-testid="settings-logout-all-btn"
              >
                <LogOut className="size-3.5" />
                <span>{t('settings.logoutAllButton')}</span>
              </Button>
            </div>
            <div className="space-y-2">
              {sessions.map((sess) => (
                <div
                  key={sess.sessionId}
                  className="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3 py-2.5 text-sm"
                  data-testid={`session-row-${sess.sessionId}`}
                >
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5 font-medium">
                      <span className="truncate">{sess.userAgent || 'Web Browser'}</span>
                      {sess.current && (
                        <span className="rounded bg-primary/15 px-1.5 py-0.5 text-[11px] text-primary">
                          {t('settings.currentDevice')}
                        </span>
                      )}
                      {sess.trusted && (
                        <span
                          className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[11px] text-emerald-700 dark:text-emerald-300"
                          data-testid={`session-trusted-badge-${sess.sessionId}`}
                        >
                          {t('settings.trustedBadge')}
                        </span>
                      )}
                    </div>
                    <p className="text-xs text-muted-foreground">
                      {sess.maskedIp || 'localhost'} ·{' '}
                      {formatRelativeTime(sess.lastSeenAt, i18n.language)}
                    </p>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 text-xs"
                      onClick={() => void handleToggleTrustSession(sess)}
                      data-testid={`session-trust-toggle-${sess.sessionId}`}
                    >
                      {sess.trusted ? t('settings.untrustDevice') : t('settings.trustDevice')}
                    </Button>
                    {!sess.current && (
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-7 text-destructive"
                        onClick={() => void handleRevokeSession(sess.sessionId)}
                      >
                        {t('settings.revokeSession')}
                      </Button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </div>

          <PasskeysCard />
          <OfflineCacheCard />
        </TabsContent>

        {/* ACCESS TOKENS TAB */}
        <TabsContent value="tokens" className="space-y-5 rounded-xl border bg-card p-6">
          <div>
            <h3 className="font-semibold">{t('settings.patTitle')}</h3>
            {siteConfig.pats.enabled && (
              <p className="mt-0.5 text-xs text-muted-foreground">
                {t('settings.patLimitHint', {
                  maxPerUser: siteConfig.pats.maxTokensPerUser,
                  maxDays: siteConfig.pats.maxExpiryDays,
                })}
              </p>
            )}
          </div>

          {!siteConfig.pats.enabled ? (
            <p className="rounded-lg border border-dashed py-10 text-center text-xs text-muted-foreground">
              {t('settings.patDisabled')}
            </p>
          ) : (
            <>
              <form
                onSubmit={(e) => void handleCreatePat(e)}
                className="space-y-4 rounded-lg border bg-muted-surface/20 p-4"
              >
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="pat-name-input" className="text-xs">
                      {t('settings.patNameLabel')}
                    </Label>
                    <Input
                      id="pat-name-input"
                      value={patName}
                      onChange={(e) => setPatName(e.target.value)}
                      placeholder={t('settings.patNamePlaceholder')}
                      required
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="pat-expires-input" className="text-xs">
                      {t('settings.patExpiresLabel')}
                    </Label>
                    <Input
                      id="pat-expires-input"
                      type="number"
                      min="1"
                      max={siteConfig.pats.maxExpiryDays}
                      value={patExpiresDays}
                      onChange={(e) => setPatExpiresDays(e.target.value)}
                    />
                  </div>
                </div>
                <div className="space-y-2">
                  <Label className="text-xs">{t('settings.patScopesLabel')}</Label>
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                    {scopes.map((sc) => {
                      const checked = patScopes.includes(sc.scope)
                      return (
                        <label
                          key={sc.scope}
                          title={sc.scope}
                          className={`flex cursor-pointer items-start gap-2.5 rounded-lg border p-2.5 text-xs transition-colors ${
                            checked
                              ? 'border-primary/40 bg-primary/5'
                              : 'border-border/70 bg-background hover:bg-muted-surface/40'
                          }`}
                        >
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() =>
                              setPatScopes((prev) =>
                                prev.includes(sc.scope)
                                  ? prev.filter((x) => x !== sc.scope)
                                  : [...prev, sc.scope],
                              )
                            }
                            className="mt-0.5 accent-primary"
                          />
                          <div className="min-w-0 space-y-0.5">
                            <span className="font-medium text-foreground block">{scopeTitle(sc.scope)}</span>
                            <code className="text-[10px] text-muted-foreground">{sc.scope}</code>
                            {sc.description && (
                              <p className="text-[11px] leading-relaxed text-muted-foreground">
                                {sc.description}
                              </p>
                            )}
                          </div>
                        </label>
                      )
                    })}
                  </div>
                </div>
                <Button type="submit" size="sm" disabled={creatingPat || patScopes.length === 0 || pats.filter((p) => p.status === 'active').length >= siteConfig.pats.maxTokensPerUser}>
                  {t('settings.patCreate')}
                </Button>
              </form>

              {createdToken && (
                <div className="space-y-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
                  <p className="font-medium text-emerald-800 dark:text-emerald-200">
                    {t('settings.patTokenOnce')}
                  </p>
                  <div className="flex items-center gap-2">
                    <Input
                      readOnly
                      value={createdToken}
                      className="h-8 bg-background font-mono text-xs"
                    />
                    <Button
                      size="sm"
                      variant="outline"
                      className="h-8 gap-1"
                      onClick={async () => {
                        const ok = await copyTextToClipboard(createdToken)
                        if (ok) toast.success(t('common.copied'))
                        else toast.error(t('common.unknownError'))
                      }}
                    >
                      <Copy className="size-3.5" />
                      <span>{t('common.copy')}</span>
                    </Button>
                  </div>
                </div>
              )}

              <div className="space-y-2">
                {pats.map((p) => (
                  <div
                    key={p.id}
                    className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm"
                  >
                    <div className="space-y-1">
                      <p className="font-medium">
                        {p.name}{' '}
                        <code className="ml-1 rounded bg-muted-surface px-1 text-xs">
                          {p.tokenPrefix}...
                        </code>
                      </p>
                      <div className="flex flex-wrap gap-1">
                        {p.scopes.map((sc) => (
                          <span
                            key={sc}
                            className="rounded bg-muted-surface px-1.5 py-0.5 text-[11px] text-muted-foreground"
                          >
                            <span className="block font-medium text-foreground">{scopeTitle(sc)}</span>
                            <code className="text-[10px]">{sc}</code>
                            {scopeDescriptions.get(sc) && (
                              <span className="block">{scopeDescriptions.get(sc)}</span>
                            )}
                          </span>
                        ))}
                      </div>
                      <p className="text-[11px] text-muted-foreground">
                        {formatDateTime(p.createdAt, i18n.language)}
                        {p.expiresAt ? ` → ${formatDateTime(p.expiresAt, i18n.language)}` : ''}
                      </p>
                    </div>
                    <Button
                      size="sm"
                      variant="ghost"
                      className="text-destructive"
                      onClick={() => void handleRevokePat(p.id)}
                    >
                      <Trash2 className="mr-1 size-3.5" />
                      {t('settings.patRevoke')}
                    </Button>
                  </div>
                ))}
              </div>
            </>
          )}
        </TabsContent>

        {/* DESKTOP SYNC DEVICES TAB */}
        <TabsContent value="devices" className="space-y-4 rounded-xl border bg-card p-6">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h3 className="font-semibold">{t('settings.devicesTitle')}</h3>
              <p className="mt-1 text-xs text-muted-foreground">{t('settings.devicesHint')}</p>
            </div>
            {siteConfig.sync.desktopSyncEnabled && siteConfig.sync.desktopDownloadUrl && (
              <Button asChild size="sm" variant="outline" data-testid="settings-download-desktop-btn">
                <a
                  href={siteConfig.sync.desktopDownloadUrl}
                  target="_blank"
                  rel="noreferrer"
                >
                  <Laptop className="mr-1.5 size-3.5" />
                  {t('settings.devicesDownloadBtn')}
                </a>
              </Button>
            )}
          </div>
          {clients.length === 0 ? (
            <p className="rounded-lg border border-dashed py-10 text-center text-xs text-muted-foreground">
              {t('settings.devicesEmpty')}
            </p>
          ) : (
            <div className="space-y-2">
              {clients.map((c) => (
                <div
                  key={c.clientId}
                  className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3.5 text-sm"
                >
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2 font-medium">
                      {c.deviceKind === 'mobile' ? (
                        <Smartphone className="size-4 text-primary" />
                      ) : (
                        <Laptop className="size-4 text-primary" />
                      )}
                      <span>{c.deviceName}</span>
                      <span className="rounded bg-muted-surface px-1.5 py-0.5 text-xs text-muted-foreground">
                        {[c.platform, c.osVersion, c.arch].filter(Boolean).join(' ')} · v
                        {c.appVersion}
                      </span>
                      {c.remoteWipePending && (
                        <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:text-amber-300">
                          <AlertTriangle className="size-3" />
                          {t('settings.deviceWipePending')}
                        </span>
                      )}
                    </div>
                    <p className="text-xs text-muted-foreground">
                      {[
                        c.rootPathHint,
                        c.lastIp ? `${t('settings.deviceLastIp')}: ${c.lastIp}` : '',
                        c.lastSeenAt
                          ? `${t('settings.deviceLastSync')}: ${formatRelativeTime(c.lastSeenAt, i18n.language)}`
                          : '',
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </p>
                    {c.spaceIds.length > 0 && (
                      <div className="flex flex-wrap gap-1 pt-0.5">
                        {c.spaceIds.map((sid) => (
                          <span
                            key={sid}
                            title={sid}
                            className="rounded-md bg-secondary px-2 py-0.5 text-[11px] text-secondary-foreground"
                          >
                            {c.spaceNames?.[sid] || sid}
                            {c.cursors?.[sid]?.lastRevision
                              ? ` · Rev #${c.cursors[sid].lastRevision}`
                              : ''}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    className="text-destructive hover:text-destructive"
                    onClick={() => setRevokeDeviceTarget(c)}
                  >
                    {t('settings.devicesRevoke')}
                  </Button>
                </div>
              ))}
            </div>
          )}
          {mobileOfflineCacheEnabled && (
            <div className="space-y-3 border-t pt-5" data-testid="settings-offline-leases">
              <div className="flex items-center gap-2">
                <HardDrive className="size-4 text-primary" />
                <div>
                  <h3 className="font-semibold">{t('settings.offlineLeasesTitle')}</h3>
                  <p className="text-xs text-muted-foreground">
                    {t('settings.offlineLeasesDesc')}
                  </p>
                </div>
              </div>
              {offlineSessions.length === 0 ? (
                <p className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
                  {t('settings.offlineLeasesEmpty')}
                </p>
              ) : (
                <div className="space-y-2">
                  {offlineSessions.map((lease) => {
                    const spaceName =
                      spaces.find((sp) => sp.spaceId === lease.spaceId)?.name || lease.spaceId
                    return (
                      <div
                        key={lease.sessionId}
                        className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3 text-xs"
                        data-testid={`offline-lease-${lease.sessionId}`}
                      >
                        <div className="space-y-0.5">
                          <p className="font-medium text-sm text-foreground">{spaceName}</p>
                          <p className="text-muted-foreground">
                            {t('settings.offlineLeaseMeta', {
                              nodes: lease.nodeIds?.length ?? 0,
                              expiresAt: formatDateTime(lease.expiresAt, i18n.language),
                            })}
                          </p>
                        </div>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="text-destructive hover:text-destructive"
                          onClick={() => setRevokeOfflineTarget(lease)}
                          data-testid={`offline-revoke-${lease.sessionId}`}
                        >
                          {t('settings.offlineRevoke')}
                        </Button>
                      </div>
                    )
                  })}
                </div>
              )}
            </div>
          )}
        </TabsContent>

        <TabsContent value="upload-rules">
          <UploadRulesSettingsTab />
        </TabsContent>

        {notificationsEnabled && (
          <TabsContent value="notifications">
            <NotificationSettingsTab />
          </TabsContent>
        )}
      </Tabs>

      {/* Change Email Dialog */}
      <Dialog open={changeEmailOpen} onOpenChange={setChangeEmailOpen}>
        <DialogContent className="sm:max-w-md" data-testid="change-email-dialog">
          <DialogHeader>
            <DialogTitle>{t('settings.changeEmailTitle')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleChangeEmailSubmit(e)} className="space-y-3">
            {!siteConfig.auth.mailDeliveryEnabled && (
              <div
                className="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-2.5 text-xs text-amber-800 dark:text-amber-200"
                data-testid="ce-mail-unavailable-notice"
              >
                <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                <p>{t('factorRecovery.mailUnavailable')}</p>
              </div>
            )}
            <div className="space-y-1">
              <Label className="text-xs">{t('settings.currentEmailLabel')}</Label>
              <Input readOnly value={profile?.email ?? ''} className="bg-muted/40 text-xs" />
            </div>
            <div className="space-y-1">
              <Label className="text-xs">
                {twoFA?.enabled && twoFA.method === 'totp'
                  ? t('stepUp.totpLabel')
                  : t('settings.oldEmailCodeLabel')}
              </Label>
              <div className="flex gap-1.5">
                <Input
                  value={ceOldCode}
                  onChange={(e) => setCeOldCode(e.target.value)}
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  required
                  data-testid="ce-old-code"
                />
                {!(twoFA?.enabled && twoFA.method === 'totp') && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="shrink-0"
                    disabled={!siteConfig.auth.mailDeliveryEnabled}
                    onClick={() => void handleSendOldEmailCode()}
                    data-testid="ce-send-old-code-btn"
                  >
                    {t('auth.sendEmailCode')}
                  </Button>
                )}
              </div>
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t('settings.newEmailLabel')}</Label>
              <Input
                type="email"
                value={ceNewEmail}
                onChange={(e) => setCeNewEmail(e.target.value)}
                required
                data-testid="ce-new-email"
              />
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t('settings.newEmailCodeLabel')}</Label>
              <div className="flex gap-1.5">
                <Input
                  value={ceNewCode}
                  onChange={(e) => setCeNewCode(e.target.value)}
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  required
                  data-testid="ce-new-code"
                />
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="shrink-0"
                  disabled={!siteConfig.auth.mailDeliveryEnabled}
                  onClick={() => void handleSendNewEmailCode()}
                  data-testid="ce-send-new-code-btn"
                >
                  {t('auth.sendEmailCode')}
                </Button>
              </div>
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t('settings.oldPassword')}</Label>
              <Input
                type="password"
                value={cePassword}
                onChange={(e) => setCePassword(e.target.value)}
                required
                data-testid="ce-password"
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setChangeEmailOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={ceBusy} data-testid="ce-submit">
                {ceBusy ? t('common.saving') : t('common.confirm')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Log Out All Devices AlertDialog */}
      <AlertDialog open={logoutAllOpen} onOpenChange={setLogoutAllOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('settings.logoutAllConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('settings.logoutAllConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <label className="flex cursor-pointer items-center gap-2 text-xs">
            <Checkbox
              checked={logoutAllKeepCurrent}
              onCheckedChange={(v) => setLogoutAllKeepCurrent(Boolean(v))}
              data-testid="logout-all-keep-current"
            />
            <span>{t('settings.logoutAllKeepCurrent')}</span>
          </label>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={loggingOutAll}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={loggingOutAll}
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => void executeLogoutAll()}
              data-testid="logout-all-confirm"
            >
              {t('settings.logoutAllButton')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Revoke Offline Cache Lease AlertDialog */}
      <AlertDialog
        open={revokeOfflineTarget !== null}
        onOpenChange={(o) => !o && setRevokeOfflineTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('settings.offlineRevokeConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('settings.offlineRevokeConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() =>
                revokeOfflineTarget && void executeRevokeOffline(revokeOfflineTarget)
              }
              data-testid="offline-revoke-confirm"
            >
              {t('settings.offlineRevoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={revokeDeviceTarget !== null}
        onOpenChange={(o) => !o && setRevokeDeviceTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('settings.deviceRevokeConfirmTitle', {
                name: revokeDeviceTarget?.deviceName ?? '',
              })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t('settings.deviceRevokeConfirmDesc')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => revokeDeviceTarget && void executeRevokeClient(revokeDeviceTarget)}
            >
              {t('settings.devicesRevoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
