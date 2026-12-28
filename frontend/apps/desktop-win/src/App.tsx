import { AppShellProvider } from '@kanri/app-shell'
import {
  AlertTriangle,
  Button,
  ErrorState,
  FolderOpen,
  History,
  ProgressBar,
  ProgressRing,
  Settings,
  WifiOff,
} from '@kanri/design-system'
import { createDesktopWinHostPorts } from '@kanri/host-ports'
import { useMemo, useState, type ReactNode } from 'react'
import { DesktopWorkspaceView } from './components/DesktopWorkspaceView.tsx'
import { HistoryView } from './components/HistoryView.tsx'
import { OnboardingView } from './components/OnboardingView.tsx'
import { PendingDiffView } from './components/PendingDiffView.tsx'
import { RemoteWipeDialog } from './components/RemoteWipeDialog.tsx'
import { SettingsView } from './components/SettingsView.tsx'
import { SpacesDashboard } from './components/SpacesDashboard.tsx'
import { TrayHeader } from './components/TrayHeader.tsx'
import { desktopBridge } from './lib/bridge.ts'
import { CompareArrowsIcon } from './lib/icons.tsx'
import { DesktopProvider, useDesktopStore, type DesktopTab } from './stores/desktopStore.tsx'

function DesktopTrayPopoverView() {
  const { snapshot, loading, error, activeTab, setActiveTab, hydrate, t } = useDesktopStore()

  if (loading && !snapshot) {
    return (
      <div className="kdesk-center-state" data-testid="desktop-loading">
        <ProgressRing value={null} size={36} ariaLabel={t('common.loading')} />
      </div>
    )
  }

  if (!snapshot && error) {
    return (
      <div className="kdesk-center-state" data-testid="desktop-load-error">
        <ErrorState
          compact
          title={t('common.actionFailed')}
          description={error}
          retryLabel={t('common.retry')}
          onRetry={() => hydrate()}
        />
      </div>
    )
  }

  const totalPending = snapshot
    ? snapshot.spaces.reduce(
        (acc, sp) => acc + sp.pendingCount + sp.conflictCount + sp.deniedCount + sp.invalidCount,
        0,
      )
    : 0

  const navItems: readonly {
    readonly id: DesktopTab
    readonly label: string
    readonly icon: ReactNode
    readonly badge?: number
  }[] = [
    { id: 'spaces', label: t('nav.spaces'), icon: <FolderOpen size={16} /> },
    {
      id: 'changes',
      label: t('nav.changes'),
      icon: <CompareArrowsIcon size={16} />,
      badge: totalPending > 0 ? totalPending : undefined,
    },
    { id: 'history', label: t('nav.history'), icon: <History size={16} /> },
    { id: 'settings', label: t('nav.settings'), icon: <Settings size={16} /> },
  ]

  return (
    <div className="kdesk-tray-root" data-testid="desktop-tray-popover">
      {snapshot?.outdatedClient ? (
        <div className="kdesk-banner kdesk-banner--danger" data-testid="outdated-client-banner">
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
            <AlertTriangle size={14} style={{ flexShrink: 0 }} />
            <span>
              {t('header.outdatedBanner', {
                current: snapshot.outdatedClient.currentVersion,
                min: snapshot.outdatedClient.minVersion,
              })}
            </span>
          </span>
          {snapshot.outdatedClient.downloadUrl ? (
            <Button
              size="sm"
              variant="primary"
              severity="danger"
              onClick={() =>
                void desktopBridge.openUrl(snapshot.outdatedClient?.downloadUrl ?? '')
              }
            >
              {t('header.downloadUpdateBtn')}
            </Button>
          ) : null}
        </div>
      ) : null}

      {!snapshot || !snapshot.signedIn ? (
        <OnboardingView />
      ) : (
        <>
          <TrayHeader snapshot={snapshot} />

          {snapshot.offlineCount > 0 ? (
            <div className="kdesk-banner kdesk-banner--warning" data-testid="offline-queue-banner">
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <WifiOff size={14} style={{ flexShrink: 0 }} />
                <span>{t('header.offlineQueue', { count: snapshot.offlineCount })}</span>
              </span>
            </div>
          ) : null}

          {snapshot.activeTransfers.length > 0 ? (
            <div className="kdesk-transfers-strip" data-testid="active-transfers-strip">
              {snapshot.activeTransfers.slice(0, 2).map(xf => {
                const pct =
                  xf.bytesTotal > 0
                    ? Math.min(100, Math.round((xf.bytesDone / xf.bytesTotal) * 100))
                    : 0
                return (
                  <div
                    key={`${xf.spaceId}:${xf.direction}:${xf.relPath}`}
                    className="kdesk-transfer-row"
                  >
                    <div className="kdesk-transfer-row__meta">
                      <span className="kdesk-mono kdesk-truncate">
                        {xf.direction === 'upload' ? '↑' : '↓'} {xf.relPath}
                      </span>
                      <span className="kdesk-mono dkf-tabular" style={{ flexShrink: 0 }}>
                        {pct}%
                      </span>
                    </div>
                    <ProgressBar value={pct} height={3} ariaLabel={xf.relPath} />
                  </div>
                )
              })}
            </div>
          ) : null}

          <main className="kdesk-main">
            {activeTab === 'spaces' ? <SpacesDashboard snapshot={snapshot} /> : null}
            {activeTab === 'changes' ? <PendingDiffView snapshot={snapshot} /> : null}
            {activeTab === 'history' ? <HistoryView snapshot={snapshot} /> : null}
            {activeTab === 'settings' ? <SettingsView snapshot={snapshot} /> : null}
          </main>

          <nav className="kdesk-bottom-nav" aria-label={t('common.appTitle')}>
            {navItems.map(item => {
              const active = activeTab === item.id
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setActiveTab(item.id)}
                  data-testid={`nav-${item.id}`}
                  data-active={active ? 'true' : 'false'}
                  aria-current={active ? 'page' : undefined}
                  className="kdesk-nav-item"
                >
                  {item.icon}
                  <span>{item.label}</span>
                  {item.badge !== undefined ? (
                    <span className="kdesk-nav-item__badge">
                      {item.badge > 99 ? '99+' : item.badge}
                    </span>
                  ) : null}
                </button>
              )
            })}
          </nav>
        </>
      )}

      {snapshot?.remoteWipe?.active ? <RemoteWipeDialog notice={snapshot.remoteWipe} /> : null}
    </div>
  )
}

function DesktopWorkspaceContainer() {
  const { snapshot } = useDesktopStore()
  return (
    <>
      <DesktopWorkspaceView />
      {snapshot?.remoteWipe?.active ? <RemoteWipeDialog notice={snapshot.remoteWipe} /> : null}
    </>
  )
}

export function DesktopDualWindowApp() {
  const windowRole = useMemo<'workspace' | 'tray'>(() => {
    if (typeof window === 'undefined') return 'workspace'
    return new URLSearchParams(window.location.search).get('window') === 'tray'
      ? 'tray'
      : 'workspace'
  }, [])

  const [ports] = useState(() => createDesktopWinHostPorts({ windowRole }))

  return (
    <AppShellProvider ports={ports} initialLocale="zh-Hans">
      <DesktopProvider toastPlacement={windowRole === 'tray' ? 'top-center' : 'bottom-right'}>
        {windowRole === 'tray' ? <DesktopTrayPopoverView /> : <DesktopWorkspaceContainer />}
      </DesktopProvider>
    </AppShellProvider>
  )
}

export default DesktopDualWindowApp
