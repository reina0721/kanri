import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from '../App'
import { desktopBridge } from '../lib/bridge'
import en from '../locales/en/desktop.json'
import ja from '../locales/ja/desktop.json'
import ko from '../locales/ko/desktop.json'
import zhHans from '../locales/zh-Hans/desktop.json'
import zhHant from '../locales/zh-Hant/desktop.json'
import { useDesktopStore } from '../stores/desktopStore'
import type { StatusSnapshot } from '../types'

vi.mock('../lib/bridge', () => ({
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
  ignoredFilenamePatterns: ['.DS_Store', '~$*'],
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
  effectiveServiceModeAllowed: true,
  effectiveHydrationMode: 'full',
  effectiveMultiAccountAllowed: true,
  effectiveWindowsHelloAllowed: true,
  effectiveHelloCacheMinutes: 15,
}

const basePrefs: StatusSnapshot['prefs'] = {
  language: 'en',
  theme: 'system',
  defaultSyncMode: 'manual',
  uploadRateKbps: 1024,
  downloadRateKbps: 0,
  autoStart: true,
  explorerIntegration: true,
  notifications: true,
  autoCheckUpdates: true,
}

function flattenKeys(obj: Record<string, unknown>, prefix = ''): string[] {
  const out: string[] = []
  for (const [k, v] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      out.push(...flattenKeys(v as Record<string, unknown>, full))
    } else {
      out.push(full)
    }
  }
  return out.sort()
}

describe('Kanri Desktop React 19 UI', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useDesktopStore.setState({
      snapshot: null,
      profiles: [],
      loading: true,
      error: null,
      activeTab: 'spaces',
      selectedSpaceId: '',
      serviceStatus: null,
      updateInfo: null,
    })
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
    vi.restoreAllMocks()
  })

  it('maintains 100% key parity across all 5 desktop locales', () => {
    const enKeys = flattenKeys(en)
    for (const loc of [zhHans, zhHant, ja, ko]) {
      expect(flattenKeys(loc)).toEqual(enKeys)
    }
  })

  it('probes server and launches browser PKCE login in OnboardingView', async () => {
    vi.mocked(desktopBridge.getSnapshot).mockResolvedValue({
      trayState: 'signed_out',
      signedIn: false,
      policy: basePolicy,
      prefs: basePrefs,
      spaces: [],
      pendingBySpace: {},
      activeTransfers: [],
      offlineCount: 0,
      recentEvents: [],
      appVersion: '0.1.0',
    })
    vi.mocked(desktopBridge.probeServer).mockResolvedValue({
      siteName: 'Acme Docs',
      sync: basePolicy,
    })
    vi.mocked(desktopBridge.startBrowserLogin).mockResolvedValue({
      sessionId: 'sess-1',
      authorizeUrl: 'https://docs.acme.test/auth/desktop?session=sess-1',
      expiresAt: Date.now() + 300_000,
    })
    vi.mocked(desktopBridge.openUrl).mockResolvedValue({ ok: true })

    const user = userEvent.setup()
    render(<App />)

    const input = await screen.findByTestId('onboarding-server-url')
    await user.clear(input)
    await user.type(input, 'https://docs.acme.test')
    await user.click(screen.getByTestId('onboarding-probe-btn'))

    expect(await screen.findByText('Verified server: Acme Docs')).toBeInTheDocument()
    await user.click(screen.getByTestId('onboarding-browser-login-btn'))

    await waitFor(() => {
      expect(desktopBridge.openUrl).toHaveBeenCalledWith(
        'https://docs.acme.test/auth/desktop?session=sess-1',
      )
    })
  })

  it('renders conflict modal with cloud editor and denied-ops revert action', async () => {
    const snapWithAttention: StatusSnapshot = {
      trayState: 'attention',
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
          hydrationMode: 'full',
          headRevision: 5,
          aclEpoch: 2,
          paused: false,
          lastSyncedAt: Date.now(),
          pendingCount: 1,
          invalidCount: 0,
          conflictCount: 1,
          deniedCount: 1,
          syncing: false,
        },
      ],
      pendingBySpace: {
        'sp-1': {
          spaceId: 'sp-1',
          ops: [{ op: 'update_file', path: 'README.md' }],
          invalidPaths: [],
          conflicts: [
            {
              op: 'update_file',
              path: 'README.md',
              reason: 'version_mismatch',
              remoteVersionNo: 8,
              remoteSizeBytes: 2048,
              remoteUpdatedByName: 'Bob',
            },
          ],
          deniedOps: [{ op: 'update_file', path: 'locked.md', reason: 'missing files:write' }],
          addedCount: 0,
          modifiedCount: 1,
          movedCount: 0,
          deletedCount: 0,
        },
      },
      activeTransfers: [],
      offlineCount: 0,
      recentEvents: [],
      appVersion: '0.1.0',
    }

    vi.mocked(desktopBridge.getSnapshot).mockResolvedValue(snapWithAttention)
    vi.mocked(desktopBridge.commitPush).mockResolvedValue({
      ...snapWithAttention,
      trayState: 'synced',
      pendingBySpace: {},
    })
    vi.mocked(desktopBridge.revertLocalNode).mockResolvedValue({
      ...snapWithAttention,
      pendingBySpace: {},
    })

    const user = userEvent.setup()
    render(<App />)

    expect(await screen.findByTestId('tray-state-badge')).toBeInTheDocument()
    await user.click(screen.getByTestId('nav-changes'))

    expect(await screen.findByTestId('denied-ops-banner')).toBeInTheDocument()
    await user.click(screen.getByTestId('open-conflict-modal-btn'))
    expect(await screen.findByText(/Bob/)).toBeInTheDocument()
    await user.click(screen.getByTestId('conflict-keep-renamed'))

    await waitFor(() => {
      expect(desktopBridge.commitPush).toHaveBeenCalledWith(
        expect.objectContaining({
          spaceId: 'sp-1',
          conflictPolicy: 'keep_renamed',
        }),
      )
    })
  })

  it('supports Files On-Demand hydration actions, multi-account profile switching, and Windows Hello unlock', async () => {
    const baseSnap: StatusSnapshot = {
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
          hydrationMode: 'full',
          headRevision: 5,
          aclEpoch: 2,
          paused: false,
          lastSyncedAt: Date.now(),
          pendingCount: 0,
          invalidCount: 0,
          conflictCount: 0,
          deniedCount: 0,
          syncing: false,
        },
      ],
      pendingBySpace: {},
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
    }

    vi.mocked(desktopBridge.getSnapshot).mockResolvedValue(baseSnap)
    vi.mocked(desktopBridge.setSpaceHydrationMode).mockResolvedValue({
      ...baseSnap,
      spaces: [{ ...baseSnap.spaces[0], hydrationMode: 'on_demand' }],
    })
    vi.mocked(desktopBridge.dehydrateSpace).mockResolvedValue({
      spaceId: 'sp-1',
      action: 'dehydrate',
      processed: 3,
      skipped: 0,
    })
    vi.mocked(desktopBridge.unlockWithHello).mockResolvedValue({
      available: true,
      allowed: true,
      unlocked: true,
      unlockedUntil: Date.now() + 900_000,
      cacheMinutes: 15,
    })
    vi.mocked(desktopBridge.createProfile).mockResolvedValue({
      profile: {
        id: 'prof-2',
        label: 'Account 2',
        active: true,
        signedIn: false,
        trayState: 'signed_out',
      },
      profiles: [
        {
          id: 'default',
          label: 'Default',
          active: false,
          signedIn: true,
          siteName: 'Acme Docs',
          email: 'alice@acme.test',
          trayState: 'synced',
        },
        {
          id: 'prof-2',
          label: 'Account 2',
          active: true,
          signedIn: false,
          trayState: 'signed_out',
        },
      ],
      snapshot: { ...baseSnap, signedIn: false, trayState: 'signed_out', spaces: [] },
    })

    const user = userEvent.setup()
    render(<App />)

    // 1. Files On-Demand mode switch + Free Up Space (dehydrate)
    // In Full local mode, dehydrate button should be hidden to keep the UI clean.
    const hydrationSelect = await screen.findByTestId('hydration-mode-sp-1')
    expect(screen.queryByTestId('dehydrate-space-sp-1')).not.toBeInTheDocument()
    await user.selectOptions(hydrationSelect, 'on_demand')
    await waitFor(() => {
      expect(desktopBridge.setSpaceHydrationMode).toHaveBeenCalledWith('sp-1', 'on_demand')
    })

    await user.click(await screen.findByTestId('dehydrate-space-sp-1'))
    await waitFor(() => {
      expect(desktopBridge.dehydrateSpace).toHaveBeenCalledWith('sp-1')
    })

    // 2. Windows Hello biometric unlock from tray header
    await user.click(screen.getByTestId('header-hello-btn'))
    await waitFor(() => {
      expect(desktopBridge.unlockWithHello).toHaveBeenCalled()
    })

    // 3. Multi-account profile creation from profile switcher menu
    await user.click(screen.getByTestId('profile-switcher-btn'))
    await user.click(screen.getByTestId('add-profile-btn'))
    await waitFor(() => {
      expect(desktopBridge.createProfile).toHaveBeenCalled()
    })
    expect(await screen.findByTestId('onboarding-profile-select')).toBeInTheDocument()
  })

  it('transitions into signed-in dashboard even if snapshot JSON contains null slices', async () => {
    const nullSliceSnapshot = {
      trayState: 'synced',
      signedIn: true,
      account: {
        serverUrl: 'http://198.13.52.209:5173',
        clientId: 'cli_null_slice_test',
        deviceName: 'DESKTOP-TEST',
        accountId: 'acc-rin',
        uid: 30,
        username: 'rin',
        nickname: 'rin',
        email: 'rin@example.com',
        siteName: 'Gates - 资料库',
      },
      policy: { ...basePolicy, ignoredFilenamePatterns: null },
      prefs: basePrefs,
      spaces: null,
      pendingBySpace: null,
      activeTransfers: null,
      offlineCount: 0,
      recentEvents: null,
      appVersion: '0.1.0-rc.19',
    } as unknown as StatusSnapshot

    vi.mocked(desktopBridge.getSnapshot).mockResolvedValue(nullSliceSnapshot)

    render(<App />)

    expect(await screen.findByTestId('mount-space-btn')).toBeInTheDocument()
    expect(screen.getByTestId('nav-spaces')).toBeInTheDocument()
  })
})
