import {
  AlertDialog,
  Badge,
  Button,
  CheckCircle2,
  CollapsibleRegion,
  Download,
  InlineAlert,
  Lock,
  LogOut,
  NumberField,
  Plus,
  Select,
  Shield,
  SoftIconButton,
  Switch,
  Tag,
  Trash2,
  Users,
} from '@kanri/design-system'
import { useEffect, useState } from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { DESKTOP_LOCALE_LABELS, SUPPORTED_LOCALES } from '../lib/i18n.ts'
import { ChevronDownIcon, FingerprintIcon, ServerIcon, WrenchIcon } from '../lib/icons.tsx'
import { useDesktopStore } from '../stores/desktopStore.tsx'
import type { StatusSnapshot, UpdateCheckStatus, UserPrefs } from '../types.ts'

const AUTO_LOCALE_SENTINEL = '__auto__'

interface SettingsViewProps {
  readonly snapshot: StatusSnapshot
  readonly wideLayout?: boolean
}

function resolveUpdateStatusKey(status: UpdateCheckStatus | undefined): string {
  switch (status) {
    case 'available':
      return 'settings.updateStatusAvailable'
    case 'up_to_date':
      return 'settings.updateStatusUpToDate'
    case 'unconfigured':
      return 'settings.updateStatusUnconfigured'
    case 'disabled':
      return 'settings.updateStatusDisabled'
    case 'error':
      return 'settings.updateStatusError'
    default:
      return 'settings.updateStatusUpToDate'
  }
}

function resolveUpdateStatusTone(
  status: UpdateCheckStatus | undefined,
): 'accent' | 'success' | 'warning' | 'danger' | 'neutral' {
  switch (status) {
    case 'available':
      return 'accent'
    case 'up_to_date':
      return 'success'
    case 'unconfigured':
      return 'warning'
    case 'disabled':
      return 'neutral'
    case 'error':
      return 'danger'
    default:
      return 'neutral'
  }
}

export function SettingsView({ snapshot, wideLayout = false }: SettingsViewProps) {
  const {
    setSnapshot,
    profiles,
    setProfiles,
    refreshProfiles,
    serviceStatus,
    refreshServiceStatus,
    updateInfo,
    checkForUpdates,
    t,
    notify,
  } = useDesktopStore()

  const [draftRates, setDraftRates] = useState<{ up?: number; down?: number }>({})
  const [saving, setSaving] = useState(false)
  const [checkingUpdate, setCheckingUpdate] = useState(false)
  const [applyingUpdate, setApplyingUpdate] = useState(false)
  const [svcBusy, setSvcBusy] = useState(false)
  const [svcOpen, setSvcOpen] = useState(false)
  const [helloBusy, setHelloBusy] = useState(false)
  const [profileBusy, setProfileBusy] = useState(false)
  const [repairBusy, setRepairBusy] = useState(false)
  const [unlinkOpen, setUnlinkOpen] = useState(false)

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
      notify.success(t('settings.savedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setSaving(false)
    }
  }

  const handleServiceAction = async (action: 'install' | 'uninstall' | 'start' | 'stop') => {
    setSvcBusy(true)
    try {
      await desktopBridge.controlService(action)
      await refreshServiceStatus()
      notify.success(t('settings.serviceUpdatedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setSvcBusy(false)
    }
  }

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true)
    try {
      const info = await checkForUpdates()
      if (info?.available || info?.status === 'available') {
        notify.success(t('settings.updateAvailableToast', { version: info.latestVersion }))
      } else if (info?.status === 'error') {
        notify.error(info.error || t('common.actionFailed'))
      } else if (info?.status === 'disabled') {
        notify.info(t('settings.updateDisabledToast'))
      } else if (info?.status === 'unconfigured') {
        notify.info(t('settings.updateUnconfiguredToast'))
      } else {
        notify.info(t('settings.upToDateToast'))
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
      notify.success(t('settings.updateAppliedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setApplyingUpdate(false)
    }
  }

  const handleLogout = async () => {
    try {
      const snap = await desktopBridge.logout(true)
      setSnapshot(snap)
      void refreshProfiles()
      notify.success(t('settings.unlinkedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    }
  }

  const handleHelloToggle = async () => {
    setHelloBusy(true)
    try {
      if (snapshot.hello?.unlocked) {
        await desktopBridge.lockHello()
        const fresh = await desktopBridge.getSnapshot()
        setSnapshot(fresh)
        notify.info(t('hello.lockedToast'))
      } else {
        await desktopBridge.unlockWithHello(t('hello.promptTitle'), t('hello.promptMessage'))
        const fresh = await desktopBridge.getSnapshot()
        setSnapshot(fresh)
        notify.success(t('hello.unlockedToast'))
      }
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('hello.failedToast'))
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
      notify.success(t('profiles.createdToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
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
      notify.success(t('profiles.switchedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setProfileBusy(false)
    }
  }

  const handleDeleteProfile = async (profileId: string) => {
    setProfileBusy(true)
    try {
      const res = await desktopBridge.deleteProfile(profileId)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      notify.success(t('profiles.deletedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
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
      notify.success(t('settings.osRepairedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setRepairBusy(false)
    }
  }

  const serviceStateLabel = (state: string): string => {
    switch (state) {
      case 'not_installed':
        return t('settings.serviceStateNotInstalled')
      case 'running':
        return t('settings.serviceStateRunning')
      case 'stopped':
        return t('settings.serviceStateStopped')
      case 'starting':
        return t('settings.serviceStateStarting')
      case 'stopping':
        return t('settings.serviceStateStopping')
      case 'paused':
        return t('settings.serviceStatePaused')
      default:
        return t('settings.serviceStateUnknown')
    }
  }

  const effectiveUpdateStatus: UpdateCheckStatus | undefined =
    updateInfo?.status ??
    (pol.desktopUpdateChannel === 'disabled'
      ? 'disabled'
      : updateInfo?.available
        ? 'available'
        : undefined)

  return (
    <div
      className={`kdesk-section${wideLayout ? ' kdesk-section--wide' : ''}`}
      style={{ fontSize: 12.5 }}
    >
      {/* Linked Account & Device */}
      <section className="kdesk-card">
        <div className="kdesk-card__row" style={{ alignItems: 'center' }}>
          <div style={{ minWidth: 0, flex: 1 }}>
            <div style={{ fontWeight: 700, fontSize: 13.5 }}>
              {snapshot.account?.deviceName || t('settings.accountHeading')}
            </div>
            <div
              className="kdesk-truncate"
              style={{ fontSize: 11.5, color: 'var(--dkf-text-2)', marginTop: 2 }}
            >
              {snapshot.account?.serverUrl}
            </div>
            {snapshot.account?.clientId ? (
              <div
                className="kdesk-mono kdesk-truncate"
                style={{ fontSize: 10.5, color: 'var(--dkf-text-3)', marginTop: 2 }}
              >
                {t('settings.clientIdLabel')}: {snapshot.account.clientId}
              </div>
            ) : null}
          </div>
          <Button
            size="sm"
            variant="secondary"
            severity="danger"
            leadingIcon={<LogOut size={13} />}
            testId="settings-unlink-btn"
            onClick={() => setUnlinkOpen(true)}
          >
            {t('settings.unlinkBtn')}
          </Button>
        </div>
      </section>

      {/* Bandwidth Limits */}
      <section className="kdesk-card">
        <h3 style={{ margin: 0, fontSize: 13, fontWeight: 700 }}>
          {t('settings.bandwidthHeading')}
        </h3>

        <div className="kdesk-form-field">
          <div className="kdesk-form-label">
            <span>{t('settings.uploadLimitLabel')}</span>
            <span className="kdesk-mono dkf-tabular" style={{ fontSize: 11, color: 'var(--dkf-text-2)' }}>
              {pol.effectiveUploadRateKbps > 0
                ? `${pol.effectiveUploadRateKbps} KB/s`
                : t('settings.unlimited')}
              {pol.maxUploadRateKbps > 0
                ? ` (${t('settings.bandwidthCapNote', { cap: pol.maxUploadRateKbps })})`
                : ''}
            </span>
          </div>
          <div className="kdesk-inline-row">
            <div className="kdesk-grow">
              <NumberField
                size="sm"
                min={0}
                max={pol.maxUploadRateKbps > 0 ? pol.maxUploadRateKbps : 1048576}
                step={128}
                value={prefs.uploadRateKbps}
                ariaLabel={t('settings.uploadLimitLabel')}
                testId="settings-upload-rate"
                onValueChange={val => setDraftRates(d => ({ ...d, up: val ?? 0 }))}
              />
            </div>
            {draftRates.up !== undefined ? (
              <Button
                size="sm"
                variant="primary"
                loading={saving}
                onClick={() => void savePrefs(prefs)}
              >
                {t('common.confirm')}
              </Button>
            ) : null}
          </div>
        </div>

        <div className="kdesk-form-field">
          <div className="kdesk-form-label">
            <span>{t('settings.downloadLimitLabel')}</span>
            <span className="kdesk-mono dkf-tabular" style={{ fontSize: 11, color: 'var(--dkf-text-2)' }}>
              {pol.effectiveDownloadRateKbps > 0
                ? `${pol.effectiveDownloadRateKbps} KB/s`
                : t('settings.unlimited')}
              {pol.maxDownloadRateKbps > 0
                ? ` (${t('settings.bandwidthCapNote', { cap: pol.maxDownloadRateKbps })})`
                : ''}
            </span>
          </div>
          <div className="kdesk-inline-row">
            <div className="kdesk-grow">
              <NumberField
                size="sm"
                min={0}
                max={pol.maxDownloadRateKbps > 0 ? pol.maxDownloadRateKbps : 1048576}
                step={128}
                value={prefs.downloadRateKbps}
                ariaLabel={t('settings.downloadLimitLabel')}
                testId="settings-download-rate"
                onValueChange={val => setDraftRates(d => ({ ...d, down: val ?? 0 }))}
              />
            </div>
            {draftRates.down !== undefined ? (
              <Button
                size="sm"
                variant="primary"
                loading={saving}
                onClick={() => void savePrefs(prefs)}
              >
                {t('common.confirm')}
              </Button>
            ) : null}
          </div>
        </div>
      </section>

      {/* Server-Enforced Ignore Patterns */}
      <section className="kdesk-card" data-testid="settings-ignore-patterns-card">
        <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
          <h3 style={{ margin: 0, fontSize: 13, fontWeight: 700 }}>
            {t('settings.ignorePatternsHeading')}
          </h3>
          <p className="kdesk-form-hint">{t('settings.ignorePatternsDesc')}</p>
        </div>
        {pol.ignoredFilenamePatterns.length === 0 ? (
          <p className="kdesk-form-hint">{t('settings.ignorePatternsEmpty')}</p>
        ) : (
          <div className="kdesk-tags-wrap">
            {pol.ignoredFilenamePatterns.map(pat => (
              <Tag key={pat}>
                <span className="kdesk-mono">{pat}</span>
              </Tag>
            ))}
          </div>
        )}
      </section>

      {/* Windows Integration, Theme & 5-Locale Language */}
      <section className="kdesk-card">
        <h3 style={{ margin: 0, fontSize: 13, fontWeight: 700 }}>{t('settings.osHeading')}</h3>

        <Switch
          size="sm"
          checked={prefs.autoStart}
          disabled={saving}
          label={t('settings.autoStartLabel')}
          onCheckedChange={checked => void savePrefs({ ...prefs, autoStart: checked })}
        />

        <Switch
          size="sm"
          checked={pol.effectiveExplorerIntegration}
          disabled={saving || !pol.allowExplorerIntegration}
          label={t('settings.explorerLabel')}
          description={!pol.allowExplorerIntegration ? t('settings.adminDisabled') : undefined}
          onCheckedChange={checked => void savePrefs({ ...prefs, explorerIntegration: checked })}
        />

        <Switch
          size="sm"
          checked={Boolean(pol.effectiveNavPaneIntegration ?? (prefs.explorerNavPane ?? true))}
          disabled={saving || !pol.allowExplorerIntegration}
          label={t('settings.navPaneLabel')}
          description={!pol.allowExplorerIntegration ? t('settings.adminDisabled') : undefined}
          onCheckedChange={checked => void savePrefs({ ...prefs, explorerNavPane: checked })}
        />

        <Switch
          size="sm"
          checked={prefs.notifications}
          disabled={saving}
          label={t('settings.notificationsLabel')}
          onCheckedChange={checked => void savePrefs({ ...prefs, notifications: checked })}
        />

        <Switch
          size="sm"
          checked={prefs.autoCheckUpdates}
          disabled={saving || pol.desktopUpdateChannel === 'disabled'}
          label={t('settings.autoCheckUpdatesLabel')}
          onCheckedChange={checked => void savePrefs({ ...prefs, autoCheckUpdates: checked })}
        />

        <div
          className="kdesk-card__divider kdesk-inline-row"
          style={{ justifyContent: 'space-between' }}
        >
          <span style={{ fontWeight: 600 }}>{t('settings.themeLabel')}</span>
          <Select
            size="sm"
            value={prefs.theme || 'system'}
            ariaLabel={t('settings.themeLabel')}
            testId="settings-theme-select"
            onValueChange={val =>
              void savePrefs({ ...prefs, theme: val as 'system' | 'light' | 'dark' })
            }
            options={[
              { value: 'system', label: t('settings.themeSystem') },
              { value: 'light', label: t('settings.themeLight') },
              { value: 'dark', label: t('settings.themeDark') },
            ]}
          />
        </div>

        <div className="kdesk-inline-row" style={{ justifyContent: 'space-between' }}>
          <span style={{ fontWeight: 600 }}>{t('settings.languageLabel')}</span>
          <Select
            size="sm"
            value={prefs.language || AUTO_LOCALE_SENTINEL}
            ariaLabel={t('settings.languageLabel')}
            testId="settings-language-select"
            onValueChange={val =>
              void savePrefs({
                ...prefs,
                language: val === AUTO_LOCALE_SENTINEL ? '' : val,
              })
            }
            options={[
              { value: AUTO_LOCALE_SENTINEL, label: t('settings.languageAuto') },
              ...SUPPORTED_LOCALES.map(loc => ({
                value: loc,
                label: DESKTOP_LOCALE_LABELS[loc],
              })),
            ]}
          />
        </div>
      </section>

      {/* Windows Installation & Registry Bindings */}
      {snapshot.osIntegration?.supported ? (
        <section className="kdesk-card" data-testid="settings-os-integration-card">
          <div className="kdesk-inline-row" style={{ justifyContent: 'space-between' }}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 700 }}>
              <Shield size={14} style={{ color: 'var(--dkf-accent-text)' }} />
              {t('settings.osStatusHeading')}
            </span>
            <Badge tone="neutral">
              {snapshot.osIntegration.installed
                ? t('settings.installModeInstalled')
                : t('settings.installModePortable')}
            </Badge>
          </div>
          {snapshot.osIntegration.installDir ? (
            <p
              className="kdesk-mono kdesk-truncate"
              style={{ margin: 0, fontSize: 11, color: 'var(--dkf-text-3)' }}
            >
              {snapshot.osIntegration.installDir}
            </p>
          ) : null}
          <div className="kdesk-tags-wrap">
            {[
              { ok: snapshot.osIntegration.protocolRegistered, label: 'kanri://' },
              { ok: snapshot.osIntegration.appPathsRegistered, label: 'App Paths' },
              {
                ok: snapshot.osIntegration.explorerMenuRegistered,
                label: t('settings.badgeExplorer'),
              },
              {
                ok: snapshot.osIntegration.navPaneRegistered,
                label: t('settings.badgeNavPane'),
              },
              {
                ok: snapshot.osIntegration.autoStartRegistered,
                label: t('settings.badgeAutoStart'),
              },
            ].map(item => (
              <Badge key={item.label} tone={item.ok ? 'success' : 'neutral'}>
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                  {item.ok ? <CheckCircle2 size={11} /> : null}
                  {item.label}
                </span>
              </Badge>
            ))}
          </div>
          <div>
            <Button
              size="sm"
              variant="secondary"
              loading={repairBusy}
              leadingIcon={<WrenchIcon size={13} />}
              testId="settings-repair-os-btn"
              onClick={() => void handleRepairOSIntegration()}
            >
              {t('settings.repairOsBtn')}
            </Button>
          </div>
        </section>
      ) : null}

      {/* Windows Hello Biometric Unlock */}
      <section className="kdesk-card" data-testid="settings-hello-card">
        <div className="kdesk-inline-row" style={{ justifyContent: 'space-between' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 700 }}>
            <FingerprintIcon size={14} />
            {t('hello.heading')}
          </span>
          <Badge
            tone={
              !pol.effectiveWindowsHelloAllowed
                ? 'neutral'
                : snapshot.hello?.unlocked
                  ? 'success'
                  : 'warning'
            }
          >
            {!pol.effectiveWindowsHelloAllowed
              ? t('settings.adminDisabled')
              : snapshot.hello?.unlocked
                ? t('hello.statusUnlocked')
                : t('hello.statusLocked')}
          </Badge>
        </div>
        <p className="kdesk-form-hint">
          {t('hello.description', {
            minutes: snapshot.hello?.cacheMinutes ?? pol.effectiveHelloCacheMinutes,
          })}
        </p>
        <div>
          <Button
            size="sm"
            variant="secondary"
            loading={helloBusy}
            disabled={!pol.effectiveWindowsHelloAllowed}
            leadingIcon={
              snapshot.hello?.unlocked ? <Lock size={13} /> : <FingerprintIcon size={13} />
            }
            testId="settings-hello-toggle"
            onClick={() => void handleHelloToggle()}
          >
            {snapshot.hello?.unlocked ? t('hello.lockAction') : t('hello.unlockAction')}
          </Button>
        </div>
      </section>

      {/* Multi-Account Profiles */}
      <section className="kdesk-card" data-testid="settings-profiles-card">
        <div className="kdesk-inline-row" style={{ justifyContent: 'space-between' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 700 }}>
            <Users size={14} style={{ color: 'var(--dkf-accent-text)' }} />
            {t('profiles.menuHeading')}
          </span>
          {pol.effectiveMultiAccountAllowed ? (
            <Button
              size="sm"
              variant="secondary"
              loading={profileBusy}
              leadingIcon={<Plus size={13} />}
              testId="settings-add-profile-btn"
              onClick={() => void handleCreateProfile()}
            >
              {t('profiles.addAccountBtn')}
            </Button>
          ) : (
            <Badge tone="warning">{t('settings.adminDisabled')}</Badge>
          )}
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          {profiles.map(p => (
            <div
              key={p.id}
              className="kdesk-diff-row"
              style={{ justifyContent: 'space-between' }}
            >
              <div style={{ minWidth: 0, flex: 1 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontWeight: 600 }}>
                  <span className="kdesk-truncate">{p.siteName || p.label}</span>
                  {p.active ? <Badge tone="accent">{t('profiles.activeBadge')}</Badge> : null}
                </div>
                <div
                  className="kdesk-truncate"
                  style={{ fontSize: 11, color: 'var(--dkf-text-3)', marginTop: 1 }}
                >
                  {p.email || p.nickname || t('profiles.notSignedIn')} ·{' '}
                  {t(`trayState.${p.trayState}`)}
                </div>
              </div>
              <div style={{ display: 'inline-flex', alignItems: 'center', gap: 4, flexShrink: 0 }}>
                {!p.active ? (
                  <Button
                    size="sm"
                    variant="tertiary"
                    disabled={profileBusy}
                    onClick={() => void handleSwitchProfile(p.id)}
                  >
                    {t('profiles.switchBtn')}
                  </Button>
                ) : null}
                {profiles.length > 1 ? (
                  <SoftIconButton
                    size="xs"
                    severity="danger"
                    disabled={profileBusy}
                    label={t('profiles.removeBtn')}
                    onClick={() => void handleDeleteProfile(p.id)}
                  >
                    <Trash2 size={13} />
                  </SoftIconButton>
                ) : null}
              </div>
            </div>
          ))}
        </div>
      </section>

      {/* Windows Service Mode (kanri-syncd) */}
      {pol.effectiveServiceModeAllowed && serviceStatus?.supported ? (
        <section className="kdesk-card" data-testid="settings-service-card">
          <button
            type="button"
            className="kdesk-disclosure-trigger"
            aria-expanded={svcOpen}
            onClick={() => setSvcOpen(v => !v)}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <ServerIcon size={14} />
              <span>{t('settings.advancedServiceSummary')}</span>
            </span>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <Badge tone={serviceStatus.running ? 'success' : 'neutral'}>
                {serviceStateLabel(serviceStatus.state)}
              </Badge>
              <ChevronDownIcon size={14} />
            </span>
          </button>

          <CollapsibleRegion open={svcOpen}>
            <div
              className="kdesk-card__divider"
              style={{ display: 'flex', flexDirection: 'column', gap: 10, marginTop: 8 }}
            >
              <p className="kdesk-form-hint">{t('settings.serviceHint')}</p>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                {!serviceStatus.installed ? (
                  <Button
                    size="sm"
                    variant="secondary"
                    loading={svcBusy}
                    testId="service-install-btn"
                    onClick={() => void handleServiceAction('install')}
                  >
                    {t('settings.installServiceBtn')}
                  </Button>
                ) : (
                  <>
                    <Button
                      size="sm"
                      variant="secondary"
                      loading={svcBusy}
                      testId="service-toggle-btn"
                      onClick={() =>
                        void handleServiceAction(serviceStatus.running ? 'stop' : 'start')
                      }
                    >
                      {serviceStatus.running
                        ? t('settings.stopServiceBtn')
                        : t('settings.startServiceBtn')}
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      severity="danger"
                      loading={svcBusy}
                      testId="service-uninstall-btn"
                      onClick={() => void handleServiceAction('uninstall')}
                    >
                      {t('settings.uninstallServiceBtn')}
                    </Button>
                  </>
                )}
              </div>
            </div>
          </CollapsibleRegion>
        </section>
      ) : null}

      {/* Honest 5-State Self-Update Checker */}
      <section className="kdesk-card" data-testid="settings-updater-card">
        <div className="kdesk-card__row" style={{ alignItems: 'center' }}>
          <div style={{ minWidth: 0, flex: 1 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <span className="dkf-tabular" style={{ fontWeight: 700 }}>
                {t('common.appTitle')} v{snapshot.appVersion}
              </span>
              <Badge tone="neutral">{pol.desktopUpdateChannel}</Badge>
              {effectiveUpdateStatus ? (
                <Badge tone={resolveUpdateStatusTone(effectiveUpdateStatus)} testId="updater-status-badge">
                  {t(resolveUpdateStatusKey(effectiveUpdateStatus))}
                </Badge>
              ) : null}
            </div>
            {updateInfo?.available ? (
              <p
                className="dkf-tabular"
                style={{
                  margin: '4px 0 0',
                  fontSize: 11.5,
                  fontWeight: 600,
                  color: 'var(--dkf-accent-text)',
                }}
              >
                {t('settings.newVersionLabel', { version: updateInfo.latestVersion })}
              </p>
            ) : null}
          </div>

          {updateInfo?.available && updateInfo.artifact ? (
            <Button
              size="sm"
              variant="primary"
              loading={applyingUpdate}
              leadingIcon={<Download size={13} />}
              testId="updater-install-btn"
              onClick={() => void handleApplyUpdate()}
            >
              {t('settings.installUpdateBtn')}
            </Button>
          ) : (
            <Button
              size="sm"
              variant="secondary"
              loading={checkingUpdate}
              disabled={pol.desktopUpdateChannel === 'disabled'}
              testId="updater-check-btn"
              onClick={() => void handleCheckUpdate()}
            >
              {checkingUpdate ? t('settings.checkingUpdate') : t('settings.checkUpdateBtn')}
            </Button>
          )}
        </div>

        {updateInfo?.status === 'error' && updateInfo.error ? (
          <InlineAlert tone="danger">{updateInfo.error}</InlineAlert>
        ) : null}
        {updateInfo?.status === 'unconfigured' ? (
          <InlineAlert tone="warning">{t('settings.updateUnconfiguredToast')}</InlineAlert>
        ) : null}
        {updateInfo?.releaseNotes ? (
          <p className="kdesk-form-hint">{updateInfo.releaseNotes}</p>
        ) : null}
      </section>

      {/* Unlink Device Confirmation */}
      <AlertDialog
        open={unlinkOpen}
        onOpenChange={setUnlinkOpen}
        severity="danger"
        title={t('settings.unlinkConfirmTitle')}
        description={t('settings.unlinkConfirmDesc')}
        cancelLabel={t('common.cancel')}
        confirmLabel={t('settings.unlinkConfirmBtn')}
        testId="unlink-confirm-dialog"
        onConfirm={handleLogout}
      />
    </div>
  )
}
