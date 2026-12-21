import {
  ArrowUpCircle,
  CheckCircle2,
  Fingerprint,
  Loader2,
  Lock,
  LogOut,
  Plus,
  Server,
  ShieldCheck,
  Trash2,
  Users,
  Wrench,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { desktopBridge } from '../lib/bridge'
import { SUPPORTED_LOCALES } from '../lib/i18n'
import { useDesktopStore } from '../stores/desktopStore'
import type { StatusSnapshot, UserPrefs } from '../types'

interface SettingsViewProps {
  snapshot: StatusSnapshot
}

export function SettingsView({ snapshot }: SettingsViewProps) {
  const { t } = useTranslation('desktop')
  const setSnapshot = useDesktopStore((s) => s.setSnapshot)
  const profiles = useDesktopStore((s) => s.profiles)
  const setProfiles = useDesktopStore((s) => s.setProfiles)
  const refreshProfiles = useDesktopStore((s) => s.refreshProfiles)
  const serviceStatus = useDesktopStore((s) => s.serviceStatus)
  const refreshServiceStatus = useDesktopStore((s) => s.refreshServiceStatus)
  const updateInfo = useDesktopStore((s) => s.updateInfo)
  const checkForUpdates = useDesktopStore((s) => s.checkForUpdates)

  const [draftRates, setDraftRates] = useState<{ up?: number; down?: number }>({})
  const [saving, setSaving] = useState(false)
  const [checkingUpdate, setCheckingUpdate] = useState(false)
  const [applyingUpdate, setApplyingUpdate] = useState(false)
  const [svcBusy, setSvcBusy] = useState(false)
  const [helloBusy, setHelloBusy] = useState(false)
  const [profileBusy, setProfileBusy] = useState(false)
  const [repairBusy, setRepairBusy] = useState(false)

  useEffect(() => {
    void refreshServiceStatus()
    void refreshProfiles()
  }, [refreshServiceStatus, refreshProfiles])

  const pol = snapshot.policy
  const prefs: UserPrefs = {
    ...snapshot.prefs,
    uploadRateKbps: draftRates.up ?? snapshot.prefs.uploadRateKbps,
    downloadRateKbps: draftRates.down ?? snapshot.prefs.downloadRateKbps,
  }

  const savePrefs = async (next: UserPrefs) => {
    setSaving(true)
    try {
      await desktopBridge.updatePrefs(next)
      setDraftRates({})
      const fresh = await desktopBridge.getSnapshot()
      setSnapshot(fresh)
      toast.success(t('settings.savedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setSaving(false)
    }
  }

  const handleServiceAction = async (action: 'install' | 'uninstall' | 'start' | 'stop') => {
    setSvcBusy(true)
    try {
      await desktopBridge.controlService(action)
      await refreshServiceStatus()
      toast.success(t('settings.serviceUpdatedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setSvcBusy(false)
    }
  }

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true)
    try {
      const info = await checkForUpdates()
      if (info?.available) {
        toast.success(t('settings.updateAvailableToast', { version: info.latestVersion }))
      } else if (info?.status === 'error') {
        toast.error(info.error || t('common.actionFailed'))
      } else if (info?.status === 'disabled' || info?.status === 'unconfigured') {
        toast.info(info.status === 'disabled' ? 'Updates are disabled by server policy.' : 'Update feed is not configured.')
      } else {
        toast.info(t('settings.upToDateToast'))
      }
    } finally {
      setCheckingUpdate(false)
    }
  }

  const handleApplyUpdate = async () => {
    if (!updateInfo?.artifact) return
    setApplyingUpdate(true)
    try {
      await desktopBridge.applyUpdate(updateInfo.artifact)
      toast.success(t('settings.updateAppliedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setApplyingUpdate(false)
    }
  }

  const handleLogout = async () => {
    try {
      const snap = await desktopBridge.logout(true)
      setSnapshot(snap)
      void refreshProfiles()
      toast.success(t('settings.unlinkedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    }
  }

  const handleHelloToggle = async () => {
    setHelloBusy(true)
    try {
      if (snapshot.hello?.unlocked) {
        await desktopBridge.lockHello()
        const fresh = await desktopBridge.getSnapshot()
        setSnapshot(fresh)
        toast.info(t('hello.lockedToast'))
      } else {
        await desktopBridge.unlockWithHello(t('hello.promptTitle'), t('hello.promptMessage'))
        const fresh = await desktopBridge.getSnapshot()
        setSnapshot(fresh)
        toast.success(t('hello.unlockedToast'))
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('hello.failedToast'))
    } finally {
      setHelloBusy(false)
    }
  }

  const handleCreateProfile = async () => {
    setProfileBusy(true)
    try {
      const res = await desktopBridge.createProfile(
        t('profiles.defaultNewLabel', { count: profiles.length + 1 }),
      )
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      toast.success(t('profiles.createdToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setProfileBusy(false)
    }
  }

  const handleSwitchProfile = async (profileId: string) => {
    setProfileBusy(true)
    try {
      const res = await desktopBridge.switchProfile(profileId)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      toast.success(t('profiles.switchedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setProfileBusy(false)
    }
  }

  const handleRepairOSIntegration = async () => {
    setRepairBusy(true)
    try {
      await desktopBridge.repairOSIntegration()
      const fresh = await desktopBridge.getSnapshot()
      setSnapshot(fresh)
      toast.success(t('settings.osRepairedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setRepairBusy(false)
    }
  }

  const handleDeleteProfile = async (profileId: string) => {
    setProfileBusy(true)
    try {
      const res = await desktopBridge.deleteProfile(profileId)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      toast.success(t('profiles.deletedToast'))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setProfileBusy(false)
    }
  }

  return (
    <div className="space-y-3.5 p-4 text-xs">
      <section className="space-y-2 rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
        <div className="flex items-center justify-between">
          <div>
            <p className="font-semibold">{snapshot.account?.deviceName}</p>
            <p className="text-[11px] text-slate-500">{snapshot.account?.serverUrl}</p>
          </div>
          <button
            type="button"
            onClick={() => void handleLogout()}
            className="inline-flex items-center gap-1 rounded-lg border border-red-200 px-2.5 py-1 text-[11px] font-medium text-red-600 hover:bg-red-50 dark:border-red-900 dark:hover:bg-red-950/40"
          >
            <LogOut className="size-3" />
            {t('settings.unlinkBtn')}
          </button>
        </div>
      </section>

      <section className="space-y-2.5 rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
        <h3 className="font-semibold">{t('settings.bandwidthHeading')}</h3>
        <div className="space-y-1">
          <div className="flex justify-between">
            <label>{t('settings.uploadLimitLabel')}</label>
            <span className="font-mono text-[11px]">
              {pol.effectiveUploadRateKbps > 0
                ? `${pol.effectiveUploadRateKbps} KB/s`
                : t('settings.unlimited')}
              {pol.maxUploadRateKbps > 0 && ` (cap ${pol.maxUploadRateKbps})`}
            </span>
          </div>
          <input
            type="number"
            min={0}
            max={pol.maxUploadRateKbps > 0 ? pol.maxUploadRateKbps : 1048576}
            value={prefs.uploadRateKbps}
            onChange={(e) => setDraftRates((d) => ({ ...d, up: Number(e.target.value) || 0 }))}
            onBlur={() => void savePrefs(prefs)}
            className="w-full rounded-lg border border-slate-200 bg-transparent px-2.5 py-1 font-mono text-xs dark:border-slate-700"
            data-testid="settings-upload-rate"
          />
        </div>
        <div className="space-y-1">
          <div className="flex justify-between">
            <label>{t('settings.downloadLimitLabel')}</label>
            <span className="font-mono text-[11px]">
              {pol.effectiveDownloadRateKbps > 0
                ? `${pol.effectiveDownloadRateKbps} KB/s`
                : t('settings.unlimited')}
              {pol.maxDownloadRateKbps > 0 && ` (cap ${pol.maxDownloadRateKbps})`}
            </span>
          </div>
          <input
            type="number"
            min={0}
            max={pol.maxDownloadRateKbps > 0 ? pol.maxDownloadRateKbps : 1048576}
            value={prefs.downloadRateKbps}
            onChange={(e) => setDraftRates((d) => ({ ...d, down: Number(e.target.value) || 0 }))}
            onBlur={() => void savePrefs(prefs)}
            className="w-full rounded-lg border border-slate-200 bg-transparent px-2.5 py-1 font-mono text-xs dark:border-slate-700"
            data-testid="settings-download-rate"
          />
        </div>
      </section>

      <section className="space-y-2.5 rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
        <h3 className="font-semibold">{t('settings.osHeading')}</h3>
        <label className="flex items-center justify-between">
          <span>{t('settings.autoStartLabel')}</span>
          <input
            type="checkbox"
            checked={prefs.autoStart}
            disabled={saving}
            onChange={(e) => void savePrefs({ ...prefs, autoStart: e.target.checked })}
            className="size-4 accent-blue-600"
          />
        </label>
        <label className="flex items-center justify-between">
          <span>
            {t('settings.explorerLabel')}
            {!pol.allowExplorerIntegration && (
              <span className="ml-1 text-[10px] text-amber-600">
                ({t('settings.adminDisabled')})
              </span>
            )}
          </span>
          <input
            type="checkbox"
            checked={pol.effectiveExplorerIntegration}
            disabled={saving || !pol.allowExplorerIntegration}
            onChange={(e) => void savePrefs({ ...prefs, explorerIntegration: e.target.checked })}
            className="size-4 accent-blue-600"
          />
        </label>

        <label className="flex items-center justify-between">
          <span>
            {t('settings.navPaneLabel')}
            {!pol.allowExplorerIntegration && (
              <span className="ml-1 text-[10px] text-amber-600">
                ({t('settings.adminDisabled')})
              </span>
            )}
          </span>
          <input
            type="checkbox"
            checked={Boolean(pol.effectiveNavPaneIntegration ?? (prefs.explorerNavPane ?? true))}
            disabled={saving || !pol.allowExplorerIntegration}
            onChange={(e) => void savePrefs({ ...prefs, explorerNavPane: e.target.checked })}
            className="size-4 accent-blue-600"
          />
        </label>
        <label className="flex items-center justify-between">
          <span>{t('settings.notificationsLabel')}</span>
          <input
            type="checkbox"
            checked={prefs.notifications}
            disabled={saving}
            onChange={(e) => void savePrefs({ ...prefs, notifications: e.target.checked })}
            className="size-4 accent-blue-600"
          />
        </label>

        <div className="flex items-center justify-between pt-1">
          <label>{t('settings.themeLabel')}</label>
          <select
            value={prefs.theme || 'system'}
            onChange={(e) =>
              void savePrefs({
                ...prefs,
                theme: e.target.value as 'system' | 'light' | 'dark',
              })
            }
            data-testid="settings-theme-select"
            className="rounded-lg border border-slate-200 bg-transparent px-2 py-1 text-xs dark:border-slate-700"
          >
            <option value="system">{t('settings.themeSystem')}</option>
            <option value="light">{t('settings.themeLight')}</option>
            <option value="dark">{t('settings.themeDark')}</option>
          </select>
        </div>

        <div className="flex items-center justify-between pt-1">
          <label>{t('settings.languageLabel')}</label>
          <select
            value={prefs.language}
            onChange={(e) => void savePrefs({ ...prefs, language: e.target.value })}
            className="rounded-lg border border-slate-200 bg-transparent px-2 py-1 text-xs dark:border-slate-700"
          >
            <option value="">{t('settings.languageAuto')}</option>
            {SUPPORTED_LOCALES.map((loc) => (
              <option key={loc} value={loc}>
                {loc}
              </option>
            ))}
          </select>
        </div>
      </section>

      {snapshot.osIntegration?.supported && (
        <section
          className="space-y-2 rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900"
          data-testid="settings-os-integration-card"
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 font-semibold">
              <ShieldCheck className="size-3.5 text-blue-600" />
              <span>{t('settings.osStatusHeading')}</span>
            </div>
            <span className="rounded bg-slate-100 px-2 py-0.5 text-[10px] font-medium dark:bg-slate-800">
              {snapshot.osIntegration.installed
                ? t('settings.installModeInstalled')
                : t('settings.installModePortable')}
            </span>
          </div>
          {snapshot.osIntegration.installDir && (
            <p className="truncate font-mono text-[10px] text-slate-500">
              {snapshot.osIntegration.installDir}
            </p>
          )}
          <div className="flex flex-wrap gap-1.5 text-[10px]">
            {[
              { ok: snapshot.osIntegration.protocolRegistered, label: 'kanri://' },
              { ok: snapshot.osIntegration.appPathsRegistered, label: 'App Paths' },
              { ok: snapshot.osIntegration.explorerMenuRegistered, label: t('settings.badgeExplorer') },
              { ok: snapshot.osIntegration.navPaneRegistered, label: t('settings.badgeNavPane') },
              { ok: snapshot.osIntegration.autoStartRegistered, label: t('settings.badgeAutoStart') },
            ].map((item) => (
              <span
                key={item.label}
                className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 ${
                  item.ok
                    ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300'
                    : 'bg-slate-100 text-slate-500 dark:bg-slate-800 dark:text-slate-400'
                }`}
              >
                {item.ok && <CheckCircle2 className="size-2.5" />}
                {item.label}
              </span>
            ))}
          </div>
          <button
            type="button"
            disabled={repairBusy}
            onClick={() => void handleRepairOSIntegration()}
            data-testid="settings-repair-os-btn"
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 px-2.5 py-1 text-[11px] font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:hover:bg-slate-800"
          >
            {repairBusy ? <Loader2 className="size-3 animate-spin" /> : <Wrench className="size-3" />}
            {t('settings.repairOsBtn')}
          </button>
        </section>
      )}

      <section
        className="space-y-2 rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900"
        data-testid="settings-hello-card"
      >
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 font-semibold">
            <Fingerprint className="size-3.5 text-blue-600" />
            <span>{t('hello.heading')}</span>
          </div>
          <span className="rounded bg-slate-100 px-2 py-0.5 text-[10px] font-medium dark:bg-slate-800">
            {!pol.effectiveWindowsHelloAllowed
              ? t('settings.adminDisabled')
              : snapshot.hello?.unlocked
                ? t('hello.statusUnlocked')
                : t('hello.statusLocked')}
          </span>
        </div>
        <p className="text-[11px] text-slate-500 dark:text-slate-400">
          {t('hello.description', {
            minutes: snapshot.hello?.cacheMinutes ?? pol.effectiveHelloCacheMinutes,
          })}
        </p>
        <button
          type="button"
          disabled={helloBusy || !pol.effectiveWindowsHelloAllowed}
          onClick={() => void handleHelloToggle()}
          data-testid="settings-hello-toggle"
          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 px-2.5 py-1 text-[11px] font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:hover:bg-slate-800"
        >
          {snapshot.hello?.unlocked ? (
            <Lock className="size-3" />
          ) : (
            <Fingerprint className="size-3" />
          )}
          {snapshot.hello?.unlocked ? t('hello.lockAction') : t('hello.unlockAction')}
        </button>
      </section>

      <section
        className="space-y-2 rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900"
        data-testid="settings-profiles-card"
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-1.5 font-semibold">
            <Users className="size-3.5 text-blue-600" />
            <span>{t('profiles.menuHeading')}</span>
          </div>
          {pol.effectiveMultiAccountAllowed ? (
            <button
              type="button"
              disabled={profileBusy}
              onClick={() => void handleCreateProfile()}
              data-testid="settings-add-profile-btn"
              className="inline-flex items-center gap-1 rounded-md border border-slate-300 px-2 py-0.5 text-[11px] font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700"
            >
              <Plus className="size-3" />
              {t('profiles.addAccountBtn')}
            </button>
          ) : (
            <span className="text-[10px] text-amber-600">{t('settings.adminDisabled')}</span>
          )}
        </div>
        <div className="space-y-1.5">
          {profiles.map((p) => (
            <div
              key={p.id}
              className="flex items-center justify-between gap-2 rounded-lg border border-slate-100 px-2.5 py-1.5 dark:border-slate-800"
            >
              <div className="min-w-0">
                <p className="truncate font-medium">
                  {p.siteName || p.label}
                  {p.active && (
                    <span className="ml-1.5 rounded bg-blue-100 px-1.5 py-0.5 text-[9px] text-blue-700 dark:bg-blue-950 dark:text-blue-300">
                      {t('profiles.activeBadge')}
                    </span>
                  )}
                </p>
                <p className="truncate text-[10px] text-slate-500">
                  {p.email || p.nickname || t('profiles.notSignedIn')} · {t(`trayState.${p.trayState}`)}
                </p>
              </div>
              <div className="flex shrink-0 items-center gap-1">
                {!p.active && (
                  <button
                    type="button"
                    disabled={profileBusy}
                    onClick={() => void handleSwitchProfile(p.id)}
                    className="rounded-md border border-slate-200 px-2 py-0.5 text-[10px] font-medium hover:bg-slate-100 dark:border-slate-700"
                  >
                    {t('profiles.switchBtn')}
                  </button>
                )}
                {profiles.length > 1 && (
                  <button
                    type="button"
                    disabled={profileBusy}
                    onClick={() => void handleDeleteProfile(p.id)}
                    title={t('profiles.removeBtn')}
                    className="rounded p-1 text-slate-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40"
                  >
                    <Trash2 className="size-3" />
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      </section>

      {pol.effectiveServiceModeAllowed && serviceStatus?.supported && (
        <details className="rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
          <summary className="flex cursor-pointer list-none items-center justify-between gap-2 select-none">
            <div className="flex items-center gap-1.5 font-semibold">
              <Server className="size-3.5 text-blue-600" />
              <span>{t('settings.advancedServiceSummary')}</span>
            </div>
            <span className="shrink-0 rounded bg-slate-100 px-2 py-0.5 text-[10px] font-medium dark:bg-slate-800">
              {serviceStatus.state === 'not_installed'
                ? t('settings.serviceStateNotInstalled')
                : serviceStatus.state === 'running'
                  ? t('settings.serviceStateRunning')
                  : serviceStatus.state === 'stopped'
                    ? t('settings.serviceStateStopped')
                    : serviceStatus.state === 'starting'
                      ? t('settings.serviceStateStarting')
                      : serviceStatus.state === 'stopping'
                        ? t('settings.serviceStateStopping')
                        : serviceStatus.state === 'paused'
                          ? t('settings.serviceStatePaused')
                          : t('settings.serviceStateUnknown')}
            </span>
          </summary>
          <div className="mt-2.5 space-y-2 border-t border-slate-100 pt-2.5 dark:border-slate-800">
            <p className="text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
              {t('settings.serviceHint')}
            </p>
            <div className="flex flex-wrap gap-1.5">
              {!serviceStatus.installed ? (
                <button
                  type="button"
                  disabled={svcBusy}
                  onClick={() => void handleServiceAction('install')}
                  className="rounded-md border border-slate-300 px-2.5 py-1 text-[11px] font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700"
                >
                  {t('settings.installServiceBtn')}
                </button>
              ) : (
                <>
                  <button
                    type="button"
                    disabled={svcBusy}
                    onClick={() =>
                      void handleServiceAction(serviceStatus.running ? 'stop' : 'start')
                    }
                    className="rounded-md border border-slate-300 px-2.5 py-1 text-[11px] font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700"
                  >
                    {serviceStatus.running
                      ? t('settings.stopServiceBtn')
                      : t('settings.startServiceBtn')}
                  </button>
                  <button
                    type="button"
                    disabled={svcBusy}
                    onClick={() => void handleServiceAction('uninstall')}
                    className="rounded-md border border-red-200 px-2.5 py-1 text-[11px] text-red-600 hover:bg-red-50 disabled:opacity-50 dark:border-red-900"
                  >
                    {t('settings.uninstallServiceBtn')}
                  </button>
                </>
              )}
            </div>
          </div>
        </details>
      )}

      <section className="flex items-center justify-between rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
        <div>
          <p className="font-semibold">
            Kanri Desktop v{snapshot.appVersion} ({pol.desktopUpdateChannel})
          </p>
          {updateInfo?.available && (
            <p className="text-[11px] text-blue-600">
              {t('settings.newVersionLabel', { version: updateInfo.latestVersion })}
            </p>
          )}
        </div>
        {updateInfo?.available ? (
          <button
            type="button"
            disabled={applyingUpdate}
            onClick={() => void handleApplyUpdate()}
            className="inline-flex items-center gap-1 rounded-lg bg-blue-600 px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-blue-500"
          >
            {applyingUpdate ? (
              <Loader2 className="size-3 animate-spin" />
            ) : (
              <ArrowUpCircle className="size-3.5" />
            )}
            {t('settings.installUpdateBtn')}
          </button>
        ) : (
          <button
            type="button"
            disabled={checkingUpdate || pol.desktopUpdateChannel === 'disabled'}
            onClick={() => void handleCheckUpdate()}
            className="rounded-lg border border-slate-300 px-2.5 py-1 text-[11px] font-medium hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700"
          >
            {checkingUpdate ? t('settings.checkingUpdate') : t('settings.checkUpdateBtn')}
          </button>
        )}
      </section>
    </div>
  )
}
