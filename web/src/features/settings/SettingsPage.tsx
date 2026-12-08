import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useDesignModeStore, type ThemeMode } from '@/features/designtoggle/designmode'
import * as authAPI from '@/lib/api/auth'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import * as syncAPI from '@/lib/api/syncClients'
import type {
  ActiveSession,
  PATScopeInfo,
  PersonalAccessToken,
  SyncClient,
  TwoFactorStatus,
} from '@/lib/api/types'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { SUPPORTED_LOCALES } from '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserSettingsStore } from '@/stores/userSettings'
import {
  AlertTriangle,
  Camera,
  CheckCircle2,
  Copy,
  KeyRound,
  Laptop,
  Loader2,
  Mail,
  Monitor,
  Moon,
  ShieldCheck,
  Smartphone,
  Sun,
  Trash2,
  User,
} from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export function SettingsPage() {
  const { t, i18n } = useTranslation('kanri')
  const profile = useSessionStore((s) => s.profile)
  const setProfile = useSessionStore((s) => s.setProfile)
  const locale = useUserSettingsStore((s) => s.locale)
  const setLocale = useUserSettingsStore((s) => s.setLocale)
  const themeMode = useDesignModeStore((s) => s.mode)
  const setThemeMode = useDesignModeStore((s) => s.setMode)
  const siteConfig = useSiteConfigStore((s) => s.config)

  const avatarInputRef = useRef<HTMLInputElement | null>(null)
  const scopesInitializedRef = useRef(false)

  // Profile state
  const [nickname, setNickname] = useState(profile?.nickname || '')
  const [jobTitle, setJobTitle] = useState(profile?.jobTitle || '')
  const [department, setDepartment] = useState(profile?.department || '')
  const [signature, setSignature] = useState(profile?.signature || '')
  const [savingProfile, setSavingProfile] = useState(false)
  const [uploadingAvatar, setUploadingAvatar] = useState(false)

  // Security & 2FA state
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [changingPwd, setChangingPwd] = useState(false)
  const [sessions, setSessions] = useState<ActiveSession[]>([])
  const [twoFA, setTwoFA] = useState<TwoFactorStatus | null>(null)
  const [pendingOtpAuth, setPendingOtpAuth] = useState<string | null>(null)
  const [totpConfirmCode, setTotpConfirmCode] = useState('')
  const [backupCodes, setBackupCodes] = useState<string[] | null>(null)
  const [disable2faOpen, setDisable2faOpen] = useState(false)
  const [disablePwd, setDisablePwd] = useState('')
  const [disableCode, setDisableCode] = useState('')
  const [twoFABusy, setTwoFABusy] = useState(false)

  // PAT state
  const [pats, setPats] = useState<PersonalAccessToken[]>([])
  const [scopes, setScopes] = useState<PATScopeInfo[]>([])
  const [patName, setPatName] = useState('')
  const [patScopes, setPatScopes] = useState<string[]>([])
  const [patExpiresDays, setPatExpiresDays] = useState(
    String(siteConfig.pats.defaultTtlDays || 90),
  )
  const [createdToken, setCreatedToken] = useState<string | null>(null)
  const [creatingPat, setCreatingPat] = useState(false)

  // Sync clients state
  const [clients, setClients] = useState<SyncClient[]>([])
  const [revokeDeviceTarget, setRevokeDeviceTarget] = useState<SyncClient | null>(null)

  useEffect(() => {
    setNickname(profile?.nickname || '')
    setJobTitle(profile?.jobTitle || '')
    setDepartment(profile?.department || '')
    setSignature(profile?.signature || '')
  }, [profile])

  const loadSecurityAndSync = useCallback(async () => {
    const [sessRes, twoFARes, patRes, scopeRes, clientRes] = await Promise.all([
      authAPI.listMySessions().catch(() => []),
      authAPI.get2FAStatus().catch(() => null),
      siteConfig.pats.enabled ? syncAPI.listMyPATs().catch(() => []) : Promise.resolve([]),
      siteConfig.pats.enabled ? syncAPI.listPATScopes().catch(() => []) : Promise.resolve([]),
      syncAPI.listMySyncClients().catch(() => []),
    ])
    setSessions(sessRes)
    setTwoFA(twoFARes)
    setPats(patRes)
    setScopes(scopeRes)
    setClients(clientRes)
    if (scopeRes.length > 0 && !scopesInitializedRef.current) {
      scopesInitializedRef.current = true
      setPatScopes(scopeRes.slice(0, 3).map((s) => s.scope))
    }
  }, [siteConfig.pats.enabled])

  useEffect(() => {
    void loadSecurityAndSync()
  }, [loadSecurityAndSync])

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

  const handleChangePassword = async (e: React.FormEvent) => {
    e.preventDefault()
    setChangingPwd(true)
    try {
      await authAPI.changeMyPassword({ oldPassword, newPassword })
      setOldPassword('')
      setNewPassword('')
      toast.success(t('settings.passwordChanged'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setChangingPwd(false)
    }
  }

  const handleStartTOTP = async () => {
    setTwoFABusy(true)
    try {
      const res = await authAPI.provisionTOTP()
      setPendingOtpAuth(res.otpAuth)
      setTotpConfirmCode('')
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setTwoFABusy(false)
    }
  }

  const handleConfirmTOTP = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!pendingOtpAuth || !totpConfirmCode.trim()) return
    setTwoFABusy(true)
    try {
      const res = await authAPI.confirmTOTP({
        otpAuth: pendingOtpAuth,
        totpCode: totpConfirmCode.trim(),
      })
      setBackupCodes(res.backupCodes ?? [])
      setPendingOtpAuth(null)
      setTotpConfirmCode('')
      const st = await authAPI.get2FAStatus().catch(() => ({ enabled: true, method: 'totp' }))
      setTwoFA(st)
      toast.success(t('settings.twoFactorTotpActive'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setTwoFABusy(false)
    }
  }

  const handleEnableEmail2FA = async () => {
    setTwoFABusy(true)
    try {
      await authAPI.enableEmail2FA()
      const st = await authAPI.get2FAStatus().catch(() => ({ enabled: true, method: 'email' }))
      setTwoFA(st)
      toast.success(t('settings.twoFactorEmailActive'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setTwoFABusy(false)
    }
  }

  const handleSendDisableEmailCode = async () => {
    try {
      await authAPI.sendMy2FAEmailCode('disable_2fa')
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

  const handleCreatePat = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!patName.trim() || patScopes.length === 0) return
    setCreatingPat(true)
    try {
      const maxDays = siteConfig.pats.maxTtlDays || 365
      const requested = Number(patExpiresDays) > 0 ? Number(patExpiresDays) : siteConfig.pats.defaultTtlDays || 90
      const res = await syncAPI.createMyPAT({
        name: patName.trim(),
        scopes: patScopes,
        expiresInDays: Math.min(maxDays, requested),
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

  const displayName = profile?.nickname || profile?.username || ''
  const passwordRuleParts: string[] = []
  if (siteConfig.auth.requireUppercase) passwordRuleParts.push('A-Z')
  if (siteConfig.auth.requireNumber) passwordRuleParts.push('0-9')
  if (siteConfig.auth.requireSymbol) passwordRuleParts.push('#!@')

  return (
    <div className="mx-auto w-full max-w-4xl space-y-6 px-4 py-6 sm:px-8">
      <div className="border-b pb-4">
        <h1 className="text-2xl font-semibold tracking-tight">{t('settings.title')}</h1>
        {profile && (
          <p className="mt-1 text-xs text-muted-foreground">
            {displayName}
            {profile.email ? ` · ${profile.email}` : ''}
          </p>
        )}
      </div>

      <Tabs defaultValue="profile" className="space-y-4">
        <TabsList className="grid w-full grid-cols-2 sm:grid-cols-4">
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
        </TabsList>

        {/* PROFILE TAB */}
        <TabsContent value="profile" className="space-y-6 rounded-xl border bg-card p-6">
          {/* Avatar upload */}
          <div className="flex flex-wrap items-center gap-4 border-b pb-5">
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
          </div>

          <form onSubmit={(e) => void handleSaveProfile(e)} className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label>{t('settings.nickname')}</Label>
              <Input value={nickname} onChange={(e) => setNickname(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label>{t('settings.jobTitle')}</Label>
              <Input value={jobTitle} onChange={(e) => setJobTitle(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label>{t('settings.department')}</Label>
              <Input value={department} onChange={(e) => setDepartment(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label>{t('settings.signature')}</Label>
              <Input value={signature} onChange={(e) => setSignature(e.target.value)} />
            </div>
            <div className="sm:col-span-2">
              <Button type="submit" disabled={savingProfile}>
                {savingProfile ? t('common.saving') : t('common.save')}
              </Button>
            </div>
          </form>
        </TabsContent>

        {/* SECURITY TAB */}
        <TabsContent value="security" className="space-y-6">
          {/* Password */}
          <form
            onSubmit={(e) => void handleChangePassword(e)}
            className="space-y-4 rounded-xl border bg-card p-6"
          >
            <div>
              <h3 className="font-semibold">{t('settings.changePassword')}</h3>
              <p className="mt-0.5 text-xs text-muted-foreground">
                {t('settings.passwordPolicyHint', {
                  min: siteConfig.auth.minPasswordLength || 8,
                  rules: passwordRuleParts.length > 0 ? ` (${passwordRuleParts.join(', ')})` : '',
                })}
              </p>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label>{t('settings.oldPassword')}</Label>
                <Input
                  type="password"
                  value={oldPassword}
                  onChange={(e) => setOldPassword(e.target.value)}
                  required
                />
              </div>
              <div className="space-y-1">
                <Label>{t('settings.newPassword')}</Label>
                <Input
                  type="password"
                  value={newPassword}
                  onChange={(e) => setNewPassword(e.target.value)}
                  minLength={siteConfig.auth.minPasswordLength || 8}
                  required
                />
              </div>
            </div>
            <Button type="submit" disabled={changingPwd}>
              {changingPwd ? t('common.saving') : t('settings.changePassword')}
            </Button>
          </form>

          {/* 2FA Self-Service */}
          <div className="space-y-4 rounded-xl border bg-card p-6" data-testid="settings-2fa-card">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="font-semibold">{t('settings.twoFactorTitle')}</h3>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {twoFA?.enabled
                    ? twoFA.method === 'email'
                      ? t('settings.twoFactorEmailActive')
                      : t('settings.twoFactorTotpActive')
                    : t('settings.twoFactorDisabled')}
                </p>
              </div>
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
              ) : (
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    size="sm"
                    disabled={twoFABusy}
                    onClick={() => void handleStartTOTP()}
                    className="gap-1.5"
                  >
                    <Smartphone className="size-3.5" />
                    {t('settings.enableTotp')}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={twoFABusy}
                    onClick={() => void handleEnableEmail2FA()}
                    className="gap-1.5"
                  >
                    <Mail className="size-3.5" />
                    {t('settings.enableEmail2fa')}
                  </Button>
                </div>
              )}
            </div>

            {pendingOtpAuth && (
              <form
                onSubmit={(e) => void handleConfirmTOTP(e)}
                className="space-y-4 rounded-xl border bg-muted/20 p-4"
              >
                <p className="text-xs text-muted-foreground">{t('settings.totpScanHint')}</p>
                <div className="flex flex-col sm:flex-row items-center gap-4">
                  <div className="rounded-xl bg-white p-3 border shadow-xs">
                    <QRCodeSVG value={pendingOtpAuth} size={156} />
                  </div>
                  <div className="flex-1 w-full space-y-2">
                    <Label className="text-xs">{t('settings.totpConfirmCode')}</Label>
                    <Input
                      inputMode="numeric"
                      value={totpConfirmCode}
                      onChange={(e) => setTotpConfirmCode(e.target.value)}
                      placeholder="123456"
                      required
                    />
                    <div className="flex gap-2">
                      <Button type="submit" size="sm" disabled={twoFABusy}>
                        {t('settings.totpConfirmButton')}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        onClick={() => setPendingOtpAuth(null)}
                      >
                        {t('common.cancel')}
                      </Button>
                    </div>
                  </div>
                </div>
              </form>
            )}

            {backupCodes && backupCodes.length > 0 && (
              <div className="space-y-3 rounded-xl border border-emerald-500/40 bg-emerald-500/10 p-4 text-xs">
                <div className="flex items-center gap-2 font-semibold text-emerald-800 dark:text-emerald-200">
                  <CheckCircle2 className="size-4" />
                  <span>{t('settings.totpBackupTitle')}</span>
                </div>
                <p className="text-muted-foreground">{t('settings.totpBackupHint')}</p>
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-1.5 font-mono">
                  {backupCodes.map((code) => (
                    <div key={code} className="rounded border bg-background px-2 py-1 text-center">
                      {code}
                    </div>
                  ))}
                </div>
                <Button size="sm" variant="outline" onClick={() => setBackupCodes(null)}>
                  {t('settings.totpBackupSaved')}
                </Button>
              </div>
            )}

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

          {/* Active Sessions */}
          <div className="space-y-3 rounded-xl border bg-card p-6">
            <h3 className="font-semibold">{t('settings.activeSessions')}</h3>
            <div className="space-y-2">
              {sessions.map((sess) => (
                <div
                  key={sess.sessionId}
                  className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5 text-sm"
                >
                  <div className="min-w-0">
                    <p className="truncate font-medium">
                      {sess.userAgent || 'Web Browser'}
                      {sess.current && (
                        <span className="ml-2 rounded bg-primary/15 px-1.5 py-0.5 text-[11px] text-primary">
                          {t('settings.currentDevice')}
                        </span>
                      )}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {sess.maskedIp || 'localhost'} ·{' '}
                      {formatRelativeTime(sess.lastSeenAt, i18n.language)}
                    </p>
                  </div>
                  {!sess.current && (
                    <Button
                      size="sm"
                      variant="ghost"
                      className="text-destructive"
                      onClick={() => void handleRevokeSession(sess.sessionId)}
                    >
                      {t('settings.revokeSession')}
                    </Button>
                  )}
                </div>
              ))}
            </div>
          </div>
        </TabsContent>

        {/* ACCESS TOKENS TAB */}
        <TabsContent value="tokens" className="space-y-5 rounded-xl border bg-card p-6">
          <div>
            <h3 className="font-semibold">{t('settings.patTitle')}</h3>
            {siteConfig.pats.enabled && (
              <p className="mt-0.5 text-xs text-muted-foreground">
                {t('settings.patLimitHint', {
                  maxPerUser: siteConfig.pats.maxPerUser || 20,
                  maxDays: siteConfig.pats.maxTtlDays || 365,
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
                      max={siteConfig.pats.maxTtlDays || 365}
                      value={patExpiresDays}
                      onChange={(e) => setPatExpiresDays(e.target.value)}
                    />
                  </div>
                </div>
                <div className="space-y-2">
                  <Label className="text-xs">{t('settings.patScopesLabel')}</Label>
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                    {scopes.map((sc) => {
                      const scopeTitle = t(`settings.patScopes.${sc.scope}`, {
                        defaultValue: sc.scope,
                      })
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
                            <span className="font-medium text-foreground block">{scopeTitle}</span>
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
                <Button type="submit" size="sm" disabled={creatingPat || patScopes.length === 0}>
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
                      onClick={() => {
                        void navigator.clipboard
                          .writeText(createdToken)
                          .then(() => toast.success(t('common.copied')))
                          .catch(() => toast.error(t('common.unknownError')))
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
                            {t(`settings.patScopes.${sc}`, { defaultValue: sc })}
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
          <div>
            <h3 className="font-semibold">{t('settings.devicesTitle')}</h3>
            <p className="mt-1 text-xs text-muted-foreground">{t('settings.devicesHint')}</p>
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
        </TabsContent>
      </Tabs>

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
