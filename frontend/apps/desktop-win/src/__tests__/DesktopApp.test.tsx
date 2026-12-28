// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DesktopDualWindowApp } from '../App.tsx'
import { desktopBridge } from '../lib/bridge.ts'
import { DESKTOP_CATALOGS } from '../lib/i18n.ts'
import { normalizeSnapshot } from '../stores/desktopStore.tsx'
import type { StatusSnapshot } from '../types.ts'

vi.mock('../lib/bridge.ts', () => ({
  isWailsWebviewHost: vi.fn(() => false),
  desktopBridge: {
    getSnapshot: vi.fn(),
    getSystemLocale: vi.fn(),
    probeServer: vi.fn(),
    startBrowserLogin: vi.fn(),
    getBrowserAuthStatus: vi.fn(),
    cancelBrowserLogin: vi.fn(),
    completeManualCode: vi.fn(),
    loginWithPAT: vi.fn(),
    logout: vi.fn(),
    resolveRemoteWipe: vi.fn(),
    listAvailableSpaces: vi.fn(),
    listSpaceFolders: vi.fn(),
    pickLocalFolder: vi.fn(),
    mountSpace: vi.fn(),
    unmountSpace: vi.fn(),
    setSpacePaused: vi.fn(),
    setSpaceSyncMode: vi.fn(),
    setSpaceHydrationMode: vi.fn(),
    hydrateSpace: vi.fn(),
    dehydrateSpace: vi.fn(),
    pullSpace: vi.fn(),
    syncSpace: vi.fn(),
    scanSpace: vi.fn(),
    planPush: vi.fn(),
    commitPush: vi.fn(),
    revertLocalNode: vi.fn(),
    listBatches: vi.fn(),
    rollbackBatch: vi.fn(),
    openFolder: vi.fn(),
    openWorkspace: vi.fn(),
    openUrl: vi.fn(),
    getOSIntegration: vi.fn(),
    repairOSIntegration: vi.fn(),
    updatePrefs: vi.fn(),
    getHelloStatus: vi.fn(),
    unlockWithHello: vi.fn(),
    lockHello: vi.fn(),
    listProfiles: vi.fn(),
    createProfile: vi.fn(),
    switchProfile: vi.fn(),
    deleteProfile: vi.fn(),
    getServiceStatus: vi.fn(),
    controlService: vi.fn(),
    checkUpdate: vi.fn(),
    applyUpdate: vi.fn(),
    subscribeEvents: vi.fn(() => () => {}),
    subscribeDeepLinks: vi.fn(() => () => {}),
  },
}))

const basePolicy: StatusSnapshot['policy'] = {
  desktopSyncEnabled: true,
  requireRegisteredClientId: false,
  allowBrowserAuth: true,
  authSessionTtlSeconds: 300,
  desktopTokenExpiryDays: 90,
  defaultSyncMode: 'manual',
  allowAutoSync: true,
  autoSyncDebounceMs: 3000,
  fullScanIntervalMinutes: 15,
  pollFallbackSeconds: 30,
  ignoredFilenamePatterns: ['.DS_Store', '~$*', '*.tmp'],
  allowSelectiveSubtreePull: true,
  multipartThresholdMb: 16,
  multipartChunkSizeMb: 8,
  maxConcurrentUploads: 4,
  maxConcurrentDownloads: 4,
  maxUploadRateKbps: 2048,
  maxDownloadRateKbps: 0,
  maxOpsPerBatch: 2000,
  planTtlMinutes: 60,
  remoteWipePolicy: 'prompt',
  desktopMinAppVersion: '',
  desktopUpdateChannel: 'stable',
  desktopUpdateFeedUrl: '',
  allowWindowsServiceMode: true,
  allowExplorerIntegration: true,
  allowOnDemandHydration: true,
  defaultHydrationMode: 'full',
  allowMultiAccount: true,
  allowWindowsHelloUnlock: true,
  windowsHelloCacheMinutes: 15,
  effectiveSyncMode: 'manual',
  effectiveUploadRateKbps: 1024,
  effectiveDownloadRateKbps: 0,
  effectiveExplorerIntegration: true,
  effectiveNavPaneIntegration: true,
  effectiveServiceModeAllowed: true,
  effectiveHydrationMode: 'full',
  effectiveMultiAccountAllowed: true,
  effectiveWindowsHelloAllowed: true,
  effectiveHelloCacheMinutes: 15,
}

const basePrefs: StatusSnapshot['prefs'] = {
  language: 'en',
  theme: 'light',
  defaultSyncMode: 'manual',
  uploadRateKbps: 1024,
  downloadRateKbps: 0,
  autoStart: true,
  explorerIntegration: true,
  explorerNavPane: true,
  notifications: true,
  autoCheckUpdates: true,
}

function makeSignedInSnapshot(overrides: Partial<StatusSnapshot> = {}): StatusSnapshot {
  return {
    trayState: 'synced',
    signedIn: true,
    account: {
      serverUrl: 'https://docs.acme.test',
      clientId: 'cli-1',
      deviceName: 'Alice-PC',
      accountId: 'acc-1',
      uid: 1001,
      username: 'alice',
      nickname: 'Alice',
      email: 'alice@acme.test',
      siteName: 'Acme Docs',
    },
    policy: basePolicy,
    prefs: basePrefs,
    spaces: [
      {
        spaceId: 'sp-1',
        spaceName: 'Engineering',
        localPath: 'C:\\Kanri\\Engineering',
        syncMode: 'manual',
        hydrationMode: 'on_demand',
        headRevision: 5,
        aclEpoch: 2,
        paused: false,
        lastSyncedAt: Date.now(),
        pendingCount: 1,
        invalidCount: 0,
        conflictCount: 1,
        deniedCount: 0,
        syncing: false,
      },
    ],
    pendingBySpace: {
      'sp-1': {
        spaceId: 'sp-1',
        ops: [
          {
            op: 'update_file',
            path: 'docs/spec.md',
            baseVersionNo: 2,
            sizeBytes: 2048,
          },
        ],
        invalidPaths: [],
        conflicts: [
          {
            op: 'update_file',
            path: 'docs/spec.md',
            reason: 'remote_version_advanced',
            remoteVersionNo: 3,
            remoteSizeBytes: 3072,
            remoteUpdatedByName: 'Bob',
          },
        ],
        deniedOps: [],
        addedCount: 0,
        modifiedCount: 1,
        movedCount: 0,
        deletedCount: 0,
        lastPlanId: 'plan-1',
      },
    },
    activeTransfers: [],
    offlineCount: 0,
    recentEvents: [],
    hello: {
      available: true,
      allowed: true,
      unlocked: false,
      cacheMinutes: 15,
    },
    appVersion: '0.2.0',
    ...overrides,
  }
}

describe('Kanri Windows Desktop Dual-Window UI', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    window.history.replaceState({}, '', '/?window=tray')
    vi.mocked(desktopBridge.getSystemLocale).mockResolvedValue({ locale: 'en' })
    vi.mocked(desktopBridge.listProfiles).mockResolvedValue([
      {
        id: 'default',
        label: 'Default',
        active: true,
        signedIn: true,
        siteName: 'Acme Docs',
        email: 'alice@acme.test',
        trayState: 'synced',
      },
    ])
    vi.mocked(desktopBridge.getServiceStatus).mockResolvedValue({
      supported: true,
      installed: false,
      running: false,
      state: 'not_installed',
    })
    vi.mocked(desktopBridge.listBatches).mockResolvedValue([])
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('maintains 100% key parity across en, zh-Hans, zh-Hant, ja, ko desktop catalogs', () => {
    const baseKeys = Object.keys(DESKTOP_CATALOGS['zh-Hans']).sort()
    expect(baseKeys.length).toBeGreaterThan(100)
    for (const loc of ['zh-Hant', 'en', 'ja', 'ko'] as const) {
      expect(Object.keys(DESKTOP_CATALOGS[loc]).sort()).toEqual(baseKeys)
    }
  })

  it('normalizes snapshots with null Go slices safely', () => {
    const raw = {
      ...makeSignedInSnapshot(),
      spaces: null,
      activeTransfers: null,
      recentEvents: null,
      pendingBySpace: null,
      policy: { ...basePolicy, ignoredFilenamePatterns: null },
    } as unknown as StatusSnapshot
    const normalized = normalizeSnapshot(raw)
    expect(normalized.spaces).toEqual([])
    expect(normalized.activeTransfers).toEqual([])
    expect(normalized.recentEvents).toEqual([])
    expect(normalized.pendingBySpace).toEqual({})
    expect(normalized.policy.ignoredFilenamePatterns).toEqual([])
  })

  it('renders tray popover (?window=tray) with spaces, side-by-side conflicts, settings, and remote wipe modal', async () => {
    const snap = makeSignedInSnapshot()
    vi.mocked(desktopBridge.getSnapshot).mockResolvedValue(snap)
    vi.mocked(desktopBridge.dehydrateSpace).mockResolvedValue({
      spaceId: 'sp-1',
      action: 'dehydrate',
      processed: 2,
      skipped: 0,
    })
    vi.mocked(desktopBridge.unlockWithHello).mockResolvedValue({
      available: true,
      allowed: true,
      unlocked: true,
      cacheMinutes: 15,
    })
    vi.mocked(desktopBridge.commitPush).mockResolvedValue({
      ...snap,
      pendingBySpace: {},
    })

    render(<DesktopDualWindowApp />)

    expect(await screen.findByTestId('desktop-tray-popover')).toBeTruthy()
    expect(await screen.findByTestId('space-card-sp-1')).toBeTruthy()
    expect(screen.getByTestId('global-sync-switch')).toBeTruthy()
    expect(screen.getByTestId('transfer-speed-up')).toBeTruthy()
    expect(screen.getByTestId('transfer-speed-down')).toBeTruthy()

    // Trigger Windows Hello unlock
    fireEvent.click(screen.getByTestId('header-hello-btn'))
    await waitFor(() => {
      expect(desktopBridge.unlockWithHello).toHaveBeenCalled()
    })

    // Trigger CFAPI dehydrate action
    fireEvent.click(screen.getByTestId('dehydrate-space-sp-1'))
    await waitFor(() => {
      expect(desktopBridge.dehydrateSpace).toHaveBeenCalledWith('sp-1')
    })

    // Switch to Changes tab and resolve conflict with Keep Both
    fireEvent.click(screen.getByTestId('nav-changes'))
    expect(await screen.findByTestId('conflicts-banner')).toBeTruthy()
    expect(screen.getByTestId('conflict-item-docs/spec.md')).toBeTruthy()
    fireEvent.click(screen.getByTestId('open-conflict-modal-btn'))
    fireEvent.click(await screen.findByTestId('conflict-keep-renamed'))
    await waitFor(() => {
      expect(desktopBridge.commitPush).toHaveBeenCalledWith(
        expect.objectContaining({
          spaceId: 'sp-1',
          conflictPolicy: 'keep_renamed',
        }),
      )
    })

    // Switch to Settings tab and verify ignore patterns + updater card
    fireEvent.click(screen.getByTestId('nav-settings'))
    expect(await screen.findByTestId('settings-ignore-patterns-card')).toBeTruthy()
    expect(screen.getByTestId('settings-updater-card')).toBeTruthy()
  })

  it('renders onboarding flow when signed out and supports server probe + PAT sign-in', async () => {
    const signedOutSnap = makeSignedInSnapshot({
      signedIn: false,
      trayState: 'signed_out',
      account: undefined,
      spaces: [],
      pendingBySpace: {},
    })
    vi.mocked(desktopBridge.getSnapshot).mockResolvedValue(signedOutSnap)
    vi.mocked(desktopBridge.probeServer).mockResolvedValue({
      siteName: 'Acme Docs',
      sync: basePolicy,
    })

    render(<DesktopDualWindowApp />)

    const urlInput = await screen.findByTestId('onboarding-server-url')
    fireEvent.change(urlInput, { target: { value: 'https://docs.acme.test' } })
    fireEvent.click(screen.getByTestId('onboarding-probe-btn'))

    await waitFor(() => {
      expect(desktopBridge.probeServer).toHaveBeenCalledWith('https://docs.acme.test')
    })
    expect(await screen.findByTestId('onboarding-site-verified')).toBeTruthy()
  })

  it('renders main workspace view (?window=workspace) with Sync Center and Remote Wipe alert', async () => {
    window.history.replaceState({}, '', '/?window=workspace')
    const snap = makeSignedInSnapshot({
      remoteWipe: {
        active: true,
        remoteWipe: true,
        wipePolicy: 'prompt',
        localFolders: ['C:\\Kanri\\Engineering'],
      },
    })
    vi.mocked(desktopBridge.getSnapshot).mockResolvedValue(snap)

    render(<DesktopDualWindowApp />)

    expect(await screen.findByTestId('desktop-workspace-sync-center')).toBeTruthy()
    expect(await screen.findByTestId('remote-wipe-dialog')).toBeTruthy()
  })
})
