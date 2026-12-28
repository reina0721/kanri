import { useAppShell } from '@kanri/app-shell'
import {
  AlertTriangle,
  Badge,
  Button,
  CheckCircle2,
  Download,
  ExternalLink,
  FolderOpen,
  Lock,
  Plus,
  Popover,
  RefreshCw,
  SoftIconButton,
  Switch,
  Tooltip,
  Trash2,
  Upload,
  Users,
} from '@kanri/design-system'
import { useState } from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { formatTransferRate } from '../lib/i18n.ts'
import { ChevronDownIcon, CloudIcon, FingerprintIcon } from '../lib/icons.tsx'
import { useDesktopStore } from '../stores/desktopStore.tsx'
import type { StatusSnapshot, TrayState } from '../types.ts'

interface TrayHeaderProps {
  readonly snapshot: StatusSnapshot
  readonly showWorkspaceLaunch?: boolean
}

function renderTrayStateIcon(state: TrayState) {
  switch (state) {
    case 'synced':
      return <CheckCircle2 size={13} />
    case 'syncing':
      return <RefreshCw size={13} className="kdesk-spin" />
    case 'pending':
      return <Upload size={13} />
    case 'attention':
      return <AlertTriangle size={13} />
    default:
      return <CloudIcon size={13} />
  }
}

export function TrayHeader({ snapshot, showWorkspaceLaunch = true }: TrayHeaderProps) {
  const { ports } = useAppShell()
  const {
    profiles,
    setProfiles,
    setSnapshot,
    syncAllSpaces,
    syncingAll,
    toggleGlobalPause,
    togglingGlobalPause,
    transferSpeed,
    locale,
    t,
    notify,
  } = useDesktopStore()

  const [menuOpen, setMenuOpen] = useState(false)
  const [profileBusy, setProfileBusy] = useState(false)
  const [helloBusy, setHelloBusy] = useState(false)

  const hello = snapshot.hello
  const showHelloBtn = snapshot.policy.effectiveWindowsHelloAllowed
  const showProfilesMenu = profiles.length > 1 || snapshot.policy.effectiveMultiAccountAllowed

  const hasSpaces = snapshot.spaces.length > 0
  const allPaused = hasSpaces && snapshot.spaces.every(sp => sp.paused)
  const globalSyncActive = hasSpaces ? !allPaused : true

  const handleSwitchProfile = async (profileId: string) => {
    setProfileBusy(true)
    try {
      const res = await desktopBridge.switchProfile(profileId)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      setMenuOpen(false)
      notify.success(t('profiles.switchedToast'))
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    } finally {
      setProfileBusy(false)
    }
  }

  const handleCreateProfile = async () => {
    setProfileBusy(true)
    try {
      const label = t('profiles.defaultNewLabel', { count: profiles.length + 1 })
      const res = await desktopBridge.createProfile(label)
      setProfiles(res.profiles)
      setSnapshot(res.snapshot)
      setMenuOpen(false)
      notify.success(t('profiles.createdToast'))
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

  const handleHelloToggle = async () => {
    setHelloBusy(true)
    try {
      if (hello?.unlocked) {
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

  const handleOpenWorkspace = async () => {
    try {
      await ports.windowChrome.openWorkspaceWindow()
    } catch {
      if (snapshot.account?.serverUrl) {
        await desktopBridge.openUrl(snapshot.account.serverUrl).catch(() => {})
      }
    }
  }

  const handleOpenLocalWorkspace = async () => {
    try {
      await desktopBridge.openWorkspace()
    } catch (err) {
      notify.error(err instanceof Error ? err.message : t('common.actionFailed'))
    }
  }

  const siteTitle = snapshot.account?.siteName || t('common.appTitle')

  return (
    <header className="kdesk-header">
      <div className="kdesk-header__top">
        <div className="kdesk-header__identity">
          <div className="kdesk-header__title-row">
            <span className={`kdesk-dot kdesk-dot--${snapshot.trayState}`} aria-hidden="true" />
            {showProfilesMenu ? (
              <Popover
                open={menuOpen}
                onOpenChange={setMenuOpen}
                side="bottom"
                align="start"
                testId="profile-switcher-menu"
                trigger={
                  <button
                    type="button"
                    data-testid="profile-switcher-btn"
                    className="kdesk-header__profile-trigger"
                  >
                    <span className="kdesk-truncate">{siteTitle}</span>
                    <ChevronDownIcon size={14} />
                  </button>
                }
              >
                <div className="kdesk-profile-menu">
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      gap: 6,
                      padding: '2px 4px 4px',
                      fontSize: 11.5,
                      fontWeight: 700,
                      color: 'var(--dkf-text-3)',
                    }}
                  >
                    <Users size={13} />
                    <span>{t('profiles.menuHeading')}</span>
                  </div>
                  <div
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 4,
                      maxHeight: 200,
                      overflowY: 'auto',
                    }}
                  >
                    {profiles.map(p => (
                      <div
                        key={p.id}
                        className="kdesk-profile-item"
                        data-active={p.active ? 'true' : 'false'}
                      >
                        <button
                          type="button"
                          disabled={profileBusy || p.active}
                          onClick={() => void handleSwitchProfile(p.id)}
                          data-testid={`switch-profile-${p.id}`}
                          className="kdesk-profile-item__btn"
                        >
                          <div
                            style={{
                              display: 'flex',
                              alignItems: 'center',
                              gap: 6,
                              fontSize: 12.5,
                              fontWeight: 600,
                            }}
                          >
                            <span className="kdesk-truncate">{p.siteName || p.label}</span>
                            {p.active ? (
                              <Badge tone="accent">{t('profiles.activeBadge')}</Badge>
                            ) : null}
                          </div>
                          <div
                            className="kdesk-truncate"
                            style={{ fontSize: 11, color: 'var(--dkf-text-3)' }}
                          >
                            {p.email || p.nickname || t('profiles.notSignedIn')}
                          </div>
                        </button>
                        {profiles.length > 1 ? (
                          <SoftIconButton
                            size="xs"
                            severity="danger"
                            disabled={profileBusy}
                            label={t('profiles.removeBtn')}
                            testId={`delete-profile-${p.id}`}
                            onClick={() => void handleDeleteProfile(p.id)}
                          >
                            <Trash2 size={12} />
                          </SoftIconButton>
                        ) : null}
                      </div>
                    ))}
                  </div>
                  {snapshot.policy.effectiveMultiAccountAllowed ? (
                    <Button
                      size="sm"
                      variant="secondary"
                      loading={profileBusy}
                      leadingIcon={<Plus size={14} />}
                      testId="add-profile-btn"
                      onClick={() => void handleCreateProfile()}
                      style={{ width: '100%' }}
                    >
                      {t('profiles.addAccountBtn')}
                    </Button>
                  ) : null}
                </div>
              </Popover>
            ) : (
              <span
                className="kdesk-truncate"
                style={{ fontSize: 14, fontWeight: 700, color: 'var(--dkf-text-1)' }}
              >
                {siteTitle}
              </span>
            )}
          </div>
          <p className="kdesk-header__subtitle">
            {snapshot.account?.nickname || snapshot.account?.email}
          </p>
        </div>

        <div className="kdesk-header__actions">
          {showHelloBtn ? (
            <Tooltip
              content={hello?.unlocked ? t('hello.lockAction') : t('hello.unlockAction')}
              side="bottom"
            >
              <SoftIconButton
                size="sm"
                active={Boolean(hello?.unlocked)}
                disabled={helloBusy}
                label={hello?.unlocked ? t('hello.lockAction') : t('hello.unlockAction')}
                testId="header-hello-btn"
                onClick={() => void handleHelloToggle()}
              >
                {hello?.unlocked ? <FingerprintIcon size={15} /> : <Lock size={14} />}
              </SoftIconButton>
            </Tooltip>
          ) : null}

          <span
            className={`kdesk-state-pill kdesk-state-pill--${snapshot.trayState}`}
            data-testid="tray-state-badge"
          >
            {renderTrayStateIcon(snapshot.trayState)}
            <span>{t(`trayState.${snapshot.trayState}`)}</span>
          </span>

          <Tooltip content={t('header.syncAll')} side="bottom">
            <SoftIconButton
              size="sm"
              disabled={syncingAll}
              label={t('header.syncAll')}
              testId="header-sync-all-btn"
              onClick={() => void syncAllSpaces()}
            >
              <RefreshCw size={14} className={syncingAll ? 'kdesk-spin' : undefined} />
            </SoftIconButton>
          </Tooltip>
        </div>
      </div>

      {/* Live Telemetry Bar: Up/Down Transfer Speeds + Global Sync Pause Switch + Quick Launch */}
      <div className="kdesk-header__telemetry" data-testid="tray-telemetry-bar">
        <div className="kdesk-speed-group dkf-tabular">
          <span
            className={`kdesk-speed-item${transferSpeed.uploadBytesPerSec > 0 ? ' kdesk-speed-item--active' : ''}`}
            data-testid="transfer-speed-up"
          >
            <Upload size={12} />
            <span>{formatTransferRate(transferSpeed.uploadBytesPerSec, locale)}</span>
          </span>
          <span
            className={`kdesk-speed-item${transferSpeed.downloadBytesPerSec > 0 ? ' kdesk-speed-item--active' : ''}`}
            data-testid="transfer-speed-down"
          >
            <Download size={12} />
            <span>{formatTransferRate(transferSpeed.downloadBytesPerSec, locale)}</span>
          </span>
        </div>

        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <Tooltip content={t('header.openLocalWorkspace')} side="bottom">
            <SoftIconButton
              size="xs"
              label={t('header.openLocalWorkspace')}
              testId="header-open-local-workspace"
              onClick={() => void handleOpenLocalWorkspace()}
            >
              <FolderOpen size={13} />
            </SoftIconButton>
          </Tooltip>

          {showWorkspaceLaunch ? (
            <Tooltip content={t('header.openWorkspace')} side="bottom">
              <SoftIconButton
                size="xs"
                label={t('header.openWorkspace')}
                testId="header-open-workspace"
                onClick={() => void handleOpenWorkspace()}
              >
                <ExternalLink size={13} />
              </SoftIconButton>
            </Tooltip>
          ) : null}

          <div className="kdesk-global-switch">
            <span>
              {globalSyncActive ? t('header.globalActive') : t('header.globalPaused')}
            </span>
            <Switch
              size="sm"
              checked={globalSyncActive}
              disabled={!hasSpaces || togglingGlobalPause}
              ariaLabel={t('header.globalSyncToggle')}
              testId="global-sync-switch"
              onCheckedChange={checked => void toggleGlobalPause(!checked)}
            />
          </div>
        </div>
      </div>
    </header>
  )
}
