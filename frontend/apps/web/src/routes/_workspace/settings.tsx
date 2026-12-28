import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Bell,
  Camera,
  HardDrive,
  KeyRound,
  Laptop,
  Loader2,
  Maximize2,
  Monitor,
  Moon,
  Palette,
  PanelRightOpen,
  PanelTop,
  Save,
  Shield,
  SlidersHorizontal,
  Sun,
  Trash2,
  User,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  deriveThemePalette,
  normalizeHexColor as normalizeOklabHex,
} from '@kanri/design-system/palette'
import { SUPPORTED_LOCALES, switchLocale } from '@/i18n'
import { useBootstrap } from '@/providers/AppProviders'
import {
  ACCENT_PRESETS,
  useWorkspaceUiStore,
  type AccentPreset,
  type ThemeMode,
} from '@/stores/ui'
import { authAPI, mapApiError, type UserSettings } from '@/lib/api'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { SecurityTab } from '@/components/settings/SecurityTab'
import { SessionsTab, SyncClientsTab, TokensTab } from '@/components/settings/SyncAndTokensTab'
import {
  NotificationsSettingsTab,
  UploadRulesTab,
} from '@/components/settings/NotificationsAndUploadTab'
import {
  useTabStripModePref,
  writeTabStripModePref,
  type TabStripModePref,
} from '@/features/shell-power/tabStripMode'

type DocWidthOption = 'reading' | 'wide' | 'full'

type ExtendedUserSettings = UserSettings & {
  defaultDocWidth?: DocWidthOption
  openInSidePeek?: boolean
}

const DOC_WIDTH_STORAGE_KEY = 'kanri-default-doc-width'
const SIDE_PEEK_PREF_STORAGE_KEY = 'kanri-open-in-side-peek'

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
  'America/New_York',
  'America/Los_Angeles',
] as const

function SettingsPage() {
  const { t, i18n } = useTranslation('kanri')
  const { profile, settings, siteConfig, setProfileLocal, setSettingsLocal } = useBootstrap()

  const themeMode = useWorkspaceUiStore((s) => s.themeMode)
  const setThemeMode = useWorkspaceUiStore((s) => s.setThemeMode)
  const accentColor = useWorkspaceUiStore((s) => s.accentColor)
  const setAccentColor = useWorkspaceUiStore((s) => s.setAccentColor)
  const customAccentHex = useWorkspaceUiStore((s) => s.customAccentHex)
  const setCustomAccentHex = useWorkspaceUiStore((s) => s.setCustomAccentHex)
  const reducedMotion = useWorkspaceUiStore((s) => s.reducedMotion)
  const setReducedMotion = useWorkspaceUiStore((s) => s.setReducedMotion)
  const editorMode = useWorkspaceUiStore((s) => s.editorMode)
  const setEditorMode = useWorkspaceUiStore((s) => s.setEditorMode)

  const extSettings = settings as ExtendedUserSettings | null
  const [customHexDraft, setCustomHexDraft] = useState<string>(customAccentHex || '#f06e8e')
  const [defaultDocWidth, setDefaultDocWidth] = useState<DocWidthOption>(
    extSettings?.defaultDocWidth ||
      (siteConfig?.portal?.workspaceDefaultDocWidth as DocWidthOption | undefined) ||
      'reading',
  )
  const [openInSidePeek, setOpenInSidePeek] = useState<boolean>(
    Boolean(extSettings?.openInSidePeek),
  )
  const tabStripModePref = useTabStripModePref()

  const effectiveDark =
    themeMode === 'dark' ||
    (themeMode === 'system' &&
      typeof window !== 'undefined' &&
      Boolean(window.matchMedia?.('(prefers-color-scheme: dark)').matches))

  const derivedCustomPalette = useMemo(
    () => deriveThemePalette(normalizeOklabHex(customHexDraft, '#f06e8e'), effectiveDark),
    [customHexDraft, effectiveDark],
  )

  useEffect(() => {
    if (customAccentHex) setCustomHexDraft(customAccentHex)
  }, [customAccentHex])

  useEffect(() => {
    if (extSettings?.defaultDocWidth) {
      setDefaultDocWidth(extSettings.defaultDocWidth)
    } else if (typeof window !== 'undefined') {
      const saved = window.localStorage.getItem(DOC_WIDTH_STORAGE_KEY)
      if (saved === 'reading' || saved === 'wide' || saved === 'full') {
        setDefaultDocWidth(saved)
      }
    }
  }, [extSettings?.defaultDocWidth])

  useEffect(() => {
    if (typeof extSettings?.openInSidePeek === 'boolean') {
      setOpenInSidePeek(extSettings.openInSidePeek)
    } else if (typeof window !== 'undefined') {
      const saved = window.localStorage.getItem(SIDE_PEEK_PREF_STORAGE_KEY)
      if (saved === 'true' || saved === 'false') {
        setOpenInSidePeek(saved === 'true')
      }
    }
  }, [extSettings?.openInSidePeek])

  const teamsQuery = useQuery({
    queryKey: ['me', 'teams'],
    queryFn: ({ signal }) => authAPI.listMyTeams(signal),
  })

  // Profile form state
  const [nickname, setNickname] = useState(profile?.nickname ?? '')
  const [username, setUsername] = useState(profile?.username ?? '')
  const [jobTitle, setJobTitle] = useState(profile?.jobTitle ?? '')
  const [department, setDepartment] = useState(profile?.department ?? '')
  const [signature, setSignature] = useState(profile?.signature ?? '')
  const [savingProfile, setSavingProfile] = useState(false)
  const [uploadingAvatar, setUploadingAvatar] = useState(false)
  const avatarInputRef = useRef<HTMLInputElement>(null)

  const [timezone, setTimezone] = useState(settings?.timezone || 'Asia/Shanghai')

  useEffect(() => {
    if (profile) {
      setNickname(profile.nickname ?? '')
      setUsername(profile.username ?? '')
      setJobTitle(profile.jobTitle ?? '')
      setDepartment(profile.department ?? '')
      setSignature(profile.signature ?? '')
    }
  }, [profile])

  useEffect(() => {
    if (settings?.timezone) setTimezone(settings.timezone)
  }, [settings?.timezone])

  const handleSaveProfile = async (e: FormEvent) => {
    e.preventDefault()
    setSavingProfile(true)
    try {
      const updated = await authAPI.patchMyProfile({
        nickname: nickname.trim(),
        username: username.trim(),
        jobTitle: jobTitle.trim(),
        department: department.trim(),
        signature: signature.trim(),
      })
      setProfileLocal(updated)
      toast.success(t('common.saved'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSavingProfile(false)
    }
  }

  const handleAvatarFile = async (file?: File | null) => {
    if (!file) return
    setUploadingAvatar(true)
    try {
      const updated = await authAPI.uploadMyAvatar(file)
      setProfileLocal(updated)
      toast.success(t('common.saved'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setUploadingAvatar(false)
    }
  }

  const persistServerSettings = async (patch: Record<string, unknown>) => {
    try {
      const updated = await authAPI.patchMySettings(patch)
      setSettingsLocal(updated)
    } catch {
      // keep optimistic local preference even if offline
    }
  }

  const handleWipeOfflineCache = async () => {
    try {
      if (typeof indexedDB !== 'undefined' && typeof indexedDB.databases === 'function') {
        const dbs = await indexedDB.databases()
        for (const db of dbs) {
          if (db.name && db.name.toLowerCase().includes('kanri')) {
            indexedDB.deleteDatabase(db.name)
          }
        }
      }
      if (typeof caches !== 'undefined') {
        const keys = await caches.keys()
        await Promise.all(keys.map((k) => caches.delete(k)))
      }
      toast.success(t('pwa.cacheCleared'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const displayName = profile?.nickname || profile?.username || profile?.email || 'User'

  return (
    <div className="mx-auto max-w-5xl space-y-6 px-4 py-6 sm:px-8" data-testid="settings-page">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{t('shell.rail.settings')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{profile?.email}</p>
      </div>

      <Tabs defaultValue="profile" className="space-y-6">
        <TabsList className="flex h-auto flex-wrap justify-start gap-1 bg-muted/60 p-1">
          <TabsTrigger value="profile" className="gap-1.5">
            <User className="size-3.5" />
            <span>{t('settings.profileTab')}</span>
          </TabsTrigger>
          <TabsTrigger value="security" className="gap-1.5">
            <Shield className="size-3.5" />
            <span>{t('settings.securityTab')}</span>
          </TabsTrigger>
          <TabsTrigger value="sessions" className="gap-1.5">
            <Laptop className="size-3.5" />
            <span>{t('settings.activeSessions')}</span>
          </TabsTrigger>
          <TabsTrigger value="tokens" className="gap-1.5">
            <KeyRound className="size-3.5" />
            <span>{t('settings.tokensTab')}</span>
          </TabsTrigger>
          <TabsTrigger value="sync" className="gap-1.5">
            <HardDrive className="size-3.5" />
            <span>{t('settings.devicesTab')}</span>
          </TabsTrigger>
          <TabsTrigger value="notifications" className="gap-1.5">
            <Bell className="size-3.5" />
            <span>{t('settings.notificationsTab')}</span>
          </TabsTrigger>
          <TabsTrigger value="upload-rules" className="gap-1.5">
            <SlidersHorizontal className="size-3.5" />
            <span>{t('uploadRules.settingsTitle')}</span>
          </TabsTrigger>
          <TabsTrigger value="appearance" className="gap-1.5">
            <Palette className="size-3.5" />
            <span>{t('settings.themeLabel')}</span>
          </TabsTrigger>
        </TabsList>

        {/* Profile Tab */}
        <TabsContent value="profile" className="space-y-6">
          <Card>
            <CardHeader>
              <CardTitle>{t('settings.profileTab')}</CardTitle>
              <CardDescription>{profile?.email}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-6">
              {/* Avatar Upload */}
              <div
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  e.preventDefault()
                  void handleAvatarFile(e.dataTransfer.files?.[0])
                }}
                onPaste={(e) => {
                  const file = Array.from(e.clipboardData.files)[0]
                  if (file) void handleAvatarFile(file)
                }}
                className="flex flex-wrap items-center gap-4 rounded-xl border border-dashed p-4"
              >
                <Avatar className="size-16">
                  {profile?.avatar && <AvatarImage src={profile.avatar} alt={displayName} />}
                  <AvatarFallback className="text-lg">
                    {displayName.slice(0, 2).toUpperCase()}
                  </AvatarFallback>
                </Avatar>
                <div className="space-y-1.5">
                  <input
                    ref={avatarInputRef}
                    type="file"
                    accept="image/*"
                    className="hidden"
                    onChange={(e) => {
                      void handleAvatarFile(e.target.files?.[0])
                      e.target.value = ''
                    }}
                  />
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={uploadingAvatar}
                    onClick={() => avatarInputRef.current?.click()}
                  >
                    {uploadingAvatar ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Camera className="size-3.5" />
                    )}
                    <span>{t('settings.avatarUpload')}</span>
                  </Button>
                  <p className="text-xs text-muted-foreground">
                    {t('settings.avatarHint', { maxMb: siteConfig.portal.avatarMaxSizeMb || 5 })}
                  </p>
                </div>
              </div>

              <form onSubmit={(e) => void handleSaveProfile(e)} className="space-y-4">
                <div className="grid gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="prof-nickname">{t('settings.nickname')}</Label>
                    <Input
                      id="prof-nickname"
                      value={nickname}
                      onChange={(e) => setNickname(e.target.value)}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="prof-username">{t('auth.usernameLabel')}</Label>
                    <Input
                      id="prof-username"
                      value={username}
                      onChange={(e) => setUsername(e.target.value)}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="prof-job">{t('settings.jobTitle')}</Label>
                    <Input
                      id="prof-job"
                      value={jobTitle}
                      onChange={(e) => setJobTitle(e.target.value)}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="prof-dept">{t('settings.department')}</Label>
                    <Input
                      id="prof-dept"
                      value={department}
                      onChange={(e) => setDepartment(e.target.value)}
                    />
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="prof-sig">{t('settings.signature')}</Label>
                  <Textarea
                    id="prof-sig"
                    rows={2}
                    value={signature}
                    onChange={(e) => setSignature(e.target.value)}
                  />
                </div>
                <Button type="submit" disabled={savingProfile}>
                  {savingProfile ? (
                    <Loader2 className="size-4 animate-spin" />
                  ) : (
                    <Save className="size-4" />
                  )}
                  <span>{t('common.save')}</span>
                </Button>
              </form>

              {(teamsQuery.data?.length ?? 0) > 0 && (
                <div className="space-y-2 border-t pt-4">
                  <Label className="text-xs text-muted-foreground">{t('settings.myTeamsTitle')}</Label>
                  <div className="flex flex-wrap gap-2">
                    {(teamsQuery.data ?? []).map((tm) => (
                      <Badge key={tm.teamId} variant="secondary">
                        {tm.name} · {tm.role}
                      </Badge>
                    ))}
                  </div>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="security">
          <SecurityTab />
        </TabsContent>

        <TabsContent value="sessions">
          <SessionsTab />
        </TabsContent>

        <TabsContent value="tokens">
          <TokensTab />
        </TabsContent>

        <TabsContent value="sync">
          <SyncClientsTab />
        </TabsContent>

        <TabsContent value="notifications">
          <NotificationsSettingsTab />
        </TabsContent>

        <TabsContent value="upload-rules">
          <UploadRulesTab />
        </TabsContent>

        {/* Appearance & Language Tab */}
        <TabsContent value="appearance" className="space-y-6">
          <Card>
            <CardHeader>
              <CardTitle>{t('settings.themeLabel')}</CardTitle>
            </CardHeader>
            <CardContent className="space-y-6">
              {/* Theme Mode */}
              <div className="space-y-2">
                <Label>{t('settings.themeLabel')}</Label>
                <div className="grid max-w-md grid-cols-3 gap-2">
                  {(
                    [
                      ['light', Sun],
                      ['dark', Moon],
                      ['system', Monitor],
                    ] as Array<[ThemeMode, React.ComponentType<{ className?: string }>]>
                  ).map(([mode, Icon]) => (
                    <Button
                      key={mode}
                      type="button"
                      variant={themeMode === mode ? 'default' : 'outline'}
                      size="sm"
                      onClick={() => {
                        setThemeMode(mode)
                        void persistServerSettings({ themeType: mode })
                      }}
                    >
                      <Icon className="size-3.5" />
                      <span>{t(`shell.theme.${mode}`)}</span>
                    </Button>
                  ))}
                </div>
              </div>

              {/* Accent Color: 5 Presets + Custom OKLab Picker */}
              <div className="space-y-3">
                <Label>{t('settings.accentColorLabel')}</Label>
                <div className="flex flex-wrap items-center gap-2">
                  {ACCENT_PRESETS.map((preset) => (
                    <button
                      key={preset.id}
                      type="button"
                      onClick={() => {
                        setAccentColor(preset.id as AccentPreset)
                        void persistServerSettings({ accentColor: preset.id })
                      }}
                      className={`flex items-center gap-2 rounded-lg border px-3 py-1.5 text-xs font-medium transition cursor-pointer ${
                        accentColor === preset.id
                          ? 'border-primary bg-primary/10 text-primary'
                          : 'hover:bg-muted'
                      }`}
                    >
                      <span
                        className="size-3.5 rounded-full"
                        style={{ backgroundColor: preset.swatch }}
                      />
                      <span>{t(`shell.accents.${preset.id}`)}</span>
                    </button>
                  ))}
                </div>

                {/* Custom OKLab Accent Seed Picker */}
                <div
                  className={`flex max-w-lg flex-wrap items-center justify-between gap-3 rounded-xl border px-3.5 py-2.5 transition ${
                    accentColor === 'custom'
                      ? 'border-primary/50 bg-primary/[0.04]'
                      : 'bg-muted/25'
                  }`}
                  data-testid="settings-custom-oklab-accent"
                >
                  <div className="flex items-center gap-2.5">
                    <label
                      htmlFor="custom-accent-color-input"
                      className="relative flex size-8 shrink-0 cursor-pointer items-center justify-center overflow-hidden rounded-lg border shadow-2xs"
                      style={{ backgroundColor: derivedCustomPalette.accentHex }}
                      title={t('settings.customAccentLabel', {
                        defaultValue: 'Custom OKLab Accent',
                      })}
                    >
                      <input
                        id="custom-accent-color-input"
                        type="color"
                        value={derivedCustomPalette.accentHex}
                        onChange={(e) => {
                          const nextHex = normalizeOklabHex(e.target.value, '#f06e8e')
                          setCustomHexDraft(nextHex)
                          setCustomAccentHex(nextHex)
                          void persistServerSettings({ accentColor: nextHex })
                        }}
                        className="absolute inset-0 cursor-pointer opacity-0"
                        aria-label={t('settings.customAccentLabel', {
                          defaultValue: 'Custom OKLab Accent',
                        })}
                      />
                    </label>
                    <div className="space-y-0.5">
                      <p className="text-xs font-medium text-foreground">
                        {t('settings.customAccentLabel', {
                          defaultValue: 'Custom OKLab Accent',
                        })}
                      </p>
                      <div className="flex items-center gap-1.5">
                        <span
                          className="inline-block size-2.5 rounded-full"
                          style={{ backgroundColor: derivedCustomPalette.accentHoverHex }}
                          title={t('settings.customAccentHover')}
                        />
                        <span
                          className="inline-block size-2.5 rounded-full"
                          style={{ backgroundColor: derivedCustomPalette.accentPressedHex }}
                          title={t('settings.customAccentPressed')}
                        />
                        <span
                          className="inline-flex items-center rounded px-1.5 py-0.2 font-mono text-[10px]"
                          style={{
                            backgroundColor: derivedCustomPalette.accentHex,
                            color: derivedCustomPalette.onAccentHex,
                          }}
                        >
                          {derivedCustomPalette.accentHex.toUpperCase()}
                        </span>
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center gap-1.5">
                    <Input
                      value={customHexDraft}
                      onChange={(e) => {
                        const raw = e.target.value
                        setCustomHexDraft(raw)
                        if (/^#?[0-9a-f]{6}$/i.test(raw.trim())) {
                          const normalized = normalizeOklabHex(raw, '#f06e8e')
                          setCustomAccentHex(normalized)
                          void persistServerSettings({ accentColor: normalized })
                        }
                      }}
                      placeholder="#f06e8e"
                      className="h-8 w-24 font-mono text-xs uppercase"
                      aria-label={t('settings.customAccentHexLabel')}
                    />
                  </div>
                </div>
              </div>

              {/* Language & Timezone */}
              <div className="grid max-w-lg gap-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="app-locale">{t('settings.language')}</Label>
                  <select
                    id="app-locale"
                    value={i18n.language}
                    onChange={(e) => {
                      const next = e.target.value
                      void switchLocale(next, true)
                      void persistServerSettings({ locale: next })
                    }}
                    className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
                  >
                    {SUPPORTED_LOCALES.map((loc) => (
                      <option key={loc.code} value={loc.code}>
                        {loc.name}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="app-tz">{t('settings.timezoneLabel')}</Label>
                  <select
                    id="app-tz"
                    value={timezone}
                    onChange={(e) => {
                      setTimezone(e.target.value)
                      void persistServerSettings({ timezone: e.target.value })
                    }}
                    className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
                  >
                    {COMMON_TIMEZONES.map((tz) => (
                      <option key={tz} value={tz}>
                        {tz}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              {/* Editor Mode */}
              <div className="space-y-2">
                <Label>{t('settings.editorModeLabel')}</Label>
                <div className="flex flex-wrap gap-2">
                  {(
                    [
                      ['wysiwyg', 'settings.editorModeWysiwyg'],
                      ['markdown', 'settings.editorModeMarkdown'],
                      ['split', 'settings.editorModeSplit'],
                    ] as const
                  ).map(([m, labelKey]) => (
                    <Button
                      key={m}
                      type="button"
                      size="sm"
                      variant={editorMode === m ? 'default' : 'outline'}
                      onClick={() => {
                        setEditorMode(m)
                        void persistServerSettings({ editorMode: m })
                      }}
                    >
                      {t(labelKey)}
                    </Button>
                  ))}
                </div>
              </div>

              {/* Default Cloud Doc Width */}
              <div className="space-y-2" data-testid="settings-default-doc-width">
                <Label className="flex items-center gap-1.5">
                  <Maximize2 className="size-3.5 text-muted-foreground" />
                  <span>
                    {t('settings.defaultDocWidthLabel', {
                      defaultValue: 'Default Cloud Doc Width',
                    })}
                  </span>
                </Label>
                <div className="flex flex-wrap gap-2">
                  {(
                    [
                      ['reading', 'settings.docWidthReading', 'Reading'],
                      ['wide', 'settings.docWidthWide', 'Wide'],
                      ['full', 'settings.docWidthFull', 'Full Width'],
                    ] as const
                  ).map(([width, labelKey, fallback]) => (
                    <Button
                      key={width}
                      type="button"
                      size="sm"
                      variant={defaultDocWidth === width ? 'default' : 'outline'}
                      onClick={() => {
                        setDefaultDocWidth(width)
                        try {
                          window.localStorage.setItem(DOC_WIDTH_STORAGE_KEY, width)
                        } catch {
                          // ignore
                        }
                        void persistServerSettings({ defaultDocWidth: width })
                      }}
                    >
                      {t(labelKey, { defaultValue: fallback })}
                    </Button>
                  ))}
                </div>
              </div>

              {/* Workspace Tab Bar Mode */}
              <div className="space-y-2" data-testid="settings-tab-strip-mode">
                <Label className="flex items-center gap-1.5">
                  <PanelTop className="size-3.5 text-muted-foreground" />
                  <span>{t('settings.tabStripModeLabel')}</span>
                </Label>
                <p className="text-xs text-muted-foreground">{t('settings.tabStripModeHint')}</p>
                <div className="flex flex-wrap gap-2">
                  {(
                    [
                      ['site', 'settings.tabStripModeSite'],
                      ['hidden', 'settings.tabStripModeHidden'],
                      ['compact', 'settings.tabStripModeCompact'],
                    ] as ReadonlyArray<[TabStripModePref, string]>
                  ).map(([mode, labelKey]) => (
                    <Button
                      key={mode}
                      type="button"
                      size="sm"
                      variant={tabStripModePref === mode ? 'default' : 'outline'}
                      onClick={() => writeTabStripModePref(mode)}
                      data-testid={`settings-tab-strip-mode-${mode}`}
                    >
                      {t(labelKey)}
                    </Button>
                  ))}
                </div>
              </div>

              {/* Open linked items in Side Peek */}
              <div
                className="flex max-w-lg items-center justify-between gap-4 rounded-lg border px-4 py-3"
                data-testid="settings-open-in-side-peek"
              >
                <div className="space-y-0.5">
                  <Label className="flex items-center gap-1.5 text-sm">
                    <PanelRightOpen className="size-3.5 text-muted-foreground" />
                    <span>
                      {t('settings.openInSidePeekLabel', {
                        defaultValue: 'Open linked items in Side Peek',
                      })}
                    </span>
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    {siteConfig?.portal?.workspaceSidePeekEnabled === false
                      ? t('settings.sidePeekDisabledByAdmin', {
                          defaultValue: 'Disabled by workspace administrator policy.',
                        })
                      : t('settings.openInSidePeekHint', {
                          defaultValue:
                            'Preview linked documents from Inbox, Tasks, and Workbench without leaving your current view.',
                        })}
                  </p>
                </div>
                <Switch
                  checked={openInSidePeek}
                  disabled={siteConfig?.portal?.workspaceSidePeekEnabled === false}
                  onCheckedChange={(v) => {
                    setOpenInSidePeek(v)
                    try {
                      window.localStorage.setItem(SIDE_PEEK_PREF_STORAGE_KEY, String(v))
                    } catch {
                      // ignore
                    }
                    void persistServerSettings({ openInSidePeek: v })
                  }}
                />
              </div>

              {/* Reduced Motion */}
              <div className="flex max-w-lg items-center justify-between rounded-lg border px-4 py-3">
                <Label className="text-sm">{t('settings.reducedMotionLabel')}</Label>
                <Switch
                  checked={reducedMotion}
                  onCheckedChange={(v) => {
                    setReducedMotion(v)
                    void persistServerSettings({ reducedMotion: v })
                  }}
                />
              </div>

              {/* Wipe Offline Cache */}
              <div className="border-t pt-4">
                <Button variant="outline" size="sm" onClick={() => void handleWipeOfflineCache()}>
                  <Trash2 className="size-3.5 text-destructive" />
                  <span>{t('pwa.clearCacheBtn')}</span>
                </Button>
              </div>
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>
    </div>
  )
}

export const Route = createFileRoute('/_workspace/settings')({
  component: SettingsPage,
})
