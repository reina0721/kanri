import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import * as authAPI from '@/lib/api/auth'
import { mapApiError } from '@/lib/api/errors'
import * as syncAPI from '@/lib/api/syncClients'
import type {
  ActiveSession,
  PATScopeInfo,
  PersonalAccessToken,
  SyncClient,
} from '@/lib/api/types'
import { SUPPORTED_LOCALES } from '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useUserSettingsStore } from '@/stores/userSettings'
import { formatDistanceToNow } from 'date-fns'
import { Copy, KeyRound, Laptop, ShieldCheck, Trash2, User } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export function SettingsPage() {
  const { t } = useTranslation('kanri')
  const profile = useSessionStore((s) => s.profile)
  const setProfile = useSessionStore((s) => s.setProfile)
  const locale = useUserSettingsStore((s) => s.locale)
  const setLocale = useUserSettingsStore((s) => s.setLocale)

  // Profile state
  const [nickname, setNickname] = useState(profile?.nickname || '')
  const [jobTitle, setJobTitle] = useState(profile?.jobTitle || '')
  const [department, setDepartment] = useState(profile?.department || '')
  const [signature, setSignature] = useState(profile?.signature || '')
  const [savingProfile, setSavingProfile] = useState(false)

  // Security state
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [changingPwd, setChangingPwd] = useState(false)
  const [sessions, setSessions] = useState<ActiveSession[]>([])

  // PAT state
  const [pats, setPats] = useState<PersonalAccessToken[]>([])
  const [scopes, setScopes] = useState<PATScopeInfo[]>([])
  const [patName, setPatName] = useState('')
  const [patScopes, setPatScopes] = useState<string[]>([])
  const [patExpiresDays, setPatExpiresDays] = useState('90')
  const [createdToken, setCreatedToken] = useState<string | null>(null)
  const [creatingPat, setCreatingPat] = useState(false)

  // Desktop Sync clients state
  const [clients, setClients] = useState<SyncClient[]>([])

  useEffect(() => {
    setNickname(profile?.nickname || '')
    setJobTitle(profile?.jobTitle || '')
    setDepartment(profile?.department || '')
    setSignature(profile?.signature || '')
  }, [profile])

  const loadSecurityAndSync = useCallback(async () => {
    const [sessRes, patRes, scopeRes, clientRes] = await Promise.all([
      authAPI.listMySessions().catch(() => []),
      syncAPI.listMyPATs().catch(() => []),
      syncAPI.listPATScopes().catch(() => []),
      syncAPI.listMySyncClients().catch(() => []),
    ])
    setSessions(sessRes)
    setPats(patRes)
    setScopes(scopeRes)
    setClients(clientRes)
    if (scopeRes.length > 0 && patScopes.length === 0) {
      setPatScopes(scopeRes.slice(0, 3).map((s) => s.scope))
    }
  }, [patScopes.length])

  useEffect(() => {
    void loadSecurityAndSync()
  }, [loadSecurityAndSync])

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
      const res = await syncAPI.createMyPAT({
        name: patName.trim(),
        scopes: patScopes,
        expiresInDays: Number(patExpiresDays) > 0 ? Number(patExpiresDays) : 90,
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

  const handleRevokeClient = async (clientId: string) => {
    try {
      await syncAPI.revokeMySyncClient(clientId)
      setClients((prev) => prev.filter((c) => c.clientId !== clientId))
      toast.success(t('settings.devicesRevoked'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  return (
    <div className="mx-auto w-full max-w-4xl space-y-6 px-4 py-6 sm:px-8">
      <div className="border-b pb-4">
        <h1 className="text-2xl font-semibold tracking-tight">{t('settings.title')}</h1>
        {profile && (
          <p className="mt-1 text-xs text-muted-foreground">
            {profile.email} · AccountID: <code className="font-mono">{profile.accountId}</code>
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

        <TabsContent value="profile" className="space-y-6 rounded-xl border bg-card p-6">
          <div className="space-y-1.5">
            <Label>{t('settings.language')}</Label>
            <select
              value={locale}
              onChange={(e) => void setLocale(e.target.value, true)}
              className="flex h-9 w-full max-w-xs rounded-md border border-input bg-background px-3 text-sm"
            >
              {SUPPORTED_LOCALES.map((loc) => (
                <option key={loc.code} value={loc.code}>
                  {loc.name}
                </option>
              ))}
            </select>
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

        <TabsContent value="security" className="space-y-6">
          <form
            onSubmit={(e) => void handleChangePassword(e)}
            className="space-y-4 rounded-xl border bg-card p-6"
          >
            <h3 className="font-semibold">{t('settings.changePassword')}</h3>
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
                  required
                />
              </div>
            </div>
            <Button type="submit" disabled={changingPwd}>
              {changingPwd ? t('common.saving') : t('settings.changePassword')}
            </Button>
          </form>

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
                      {sess.lastSeenAt
                        ? formatDistanceToNow(new Date(sess.lastSeenAt), { addSuffix: true })
                        : ''}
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

        <TabsContent value="tokens" className="space-y-5 rounded-xl border bg-card p-6">
          <h3 className="font-semibold">{t('settings.patTitle')}</h3>

          <form onSubmit={(e) => void handleCreatePat(e)} className="space-y-4 rounded-lg border bg-muted-surface/20 p-4">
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
                  max="365"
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
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-medium text-foreground">{scopeTitle}</span>
                          <span className="rounded bg-muted-surface px-1 py-0.5 font-mono text-[10px] text-muted-foreground">
                            {sc.scope}
                          </span>
                        </div>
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
            <Button type="submit" size="sm" disabled={creatingPat}>
              {t('settings.patCreate')}
            </Button>
          </form>

          {createdToken && (
            <div className="space-y-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
              <p className="font-medium text-emerald-800 dark:text-emerald-200">
                {t('settings.patTokenOnce')}
              </p>
              <div className="flex items-center gap-2">
                <Input readOnly value={createdToken} className="h-8 bg-background font-mono text-xs" />
                <Button
                  size="sm"
                  variant="outline"
                  className="h-8 gap-1"
                  onClick={() => {
                    void navigator.clipboard.writeText(createdToken)
                    toast.success(t('common.copied'))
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
                <div>
                  <p className="font-medium">
                    {p.name}{' '}
                    <code className="ml-1 rounded bg-muted-surface px-1 text-xs">{p.tokenPrefix}...</code>
                  </p>
                  <div className="mt-1 flex flex-wrap gap-1">
                    {p.scopes.map((sc) => (
                      <span
                        key={sc}
                        title={sc}
                        className="rounded bg-muted-surface px-1.5 py-0.5 text-[11px] text-muted-foreground"
                      >
                        {t(`settings.patScopes.${sc}`, { defaultValue: sc })}
                      </span>
                    ))}
                  </div>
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
        </TabsContent>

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
                  className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3 text-sm"
                >
                  <div className="space-y-0.5">
                    <div className="flex items-center gap-2 font-medium">
                      <Laptop className="size-4 text-primary" />
                      <span>{c.deviceName}</span>
                      <span className="rounded bg-muted-surface px-1.5 py-0.5 text-xs text-muted-foreground">
                        {c.platform} {c.appVersion}
                      </span>
                    </div>
                    <p className="text-xs text-muted-foreground">
                      {c.rootPathHint || c.clientId} ·{' '}
                      {c.lastSeenAt
                        ? formatDistanceToNow(new Date(c.lastSeenAt), { addSuffix: true })
                        : ''}
                    </p>
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    className="text-destructive hover:text-destructive"
                    onClick={() => void handleRevokeClient(c.clientId)}
                  >
                    {t('settings.devicesRevoke')}
                  </Button>
                </div>
              ))}
            </div>
          )}
        </TabsContent>
      </Tabs>
    </div>
  )
}
