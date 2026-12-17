import type {
  AuthFlowStatus,
  AvailableSpace,
  BrowserAuthStartResult,
  EffectivePolicy,
  FolderTreeNode,
  HelloStatus,
  HydrationActionResult,
  OSIntegrationStatus,
  ProfileMutationResponse,
  ProfileSummary,
  PushOp,
  ServiceStatus,
  SiteProbeResult,
  SpacePendingSummary,
  StatusSnapshot,
  SyncBatch,
  SyncSpaceResponse,
  UpdateCheckResult,
  UserPrefs,
} from '../types'

interface WailsRuntimeEvent {
  data?: unknown
}

interface WailsRuntimeModule {
  Events?: {
    On: (eventName: string, callback: (ev: WailsRuntimeEvent | StatusSnapshot) => void) => () => void
  }
}

function isWailsWebviewHost(): boolean {
  if (typeof window === 'undefined') return false
  const host = window.location.hostname.toLowerCase()
  return host === 'wails.localhost' || host.endsWith('.wails.localhost') || window.location.protocol === 'wails:'
}

function extractSnapshotPayload(ev: unknown): StatusSnapshot | null {
  const candidate =
    ev && typeof ev === 'object' && 'data' in ev
      ? Array.isArray((ev as WailsRuntimeEvent).data)
        ? ((ev as WailsRuntimeEvent).data as unknown[])[0]
        : (ev as WailsRuntimeEvent).data
      : ev
  if (candidate && typeof candidate === 'object' && 'trayState' in candidate) {
    return candidate as StatusSnapshot
  }
  return null
}

async function call<T>(path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/desktop/${path}`, {
    method: body === undefined ? 'GET' : 'POST',
    cache: 'no-store',
    headers: body === undefined ? { 'Cache-Control': 'no-cache' } : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await res.text()
  let parsed: unknown
  try {
    parsed = text ? JSON.parse(text) : null
  } catch {
    parsed = { error: text }
  }
  if (!res.ok) {
    const msg =
      typeof parsed === 'object' && parsed !== null && 'error' in parsed
        ? String((parsed as { error: unknown }).error)
        : `Request failed (${res.status})`
    throw new Error(msg)
  }
  return parsed as T
}

export const desktopBridge = {
  getSnapshot: () => call<StatusSnapshot>('snapshot'),
  getSystemLocale: () => call<{ locale: string }>('system-locale'),
  probeServer: (serverUrl: string) => call<SiteProbeResult>('probe-server', { serverUrl }),
  startBrowserLogin: (serverUrl: string, deviceName: string) =>
    call<BrowserAuthStartResult>('auth/browser/start', { serverUrl, deviceName }),
  getBrowserAuthStatus: () => call<AuthFlowStatus>('auth/browser/status'),
  cancelBrowserLogin: () => call<StatusSnapshot>('auth/browser/cancel', {}),
  completeManualCode: (serverUrl: string, code: string, deviceName: string) =>
    call<StatusSnapshot>('auth/browser/manual', { serverUrl, code, deviceName }),
  loginWithPAT: (serverUrl: string, token: string, deviceName: string) =>
    call<StatusSnapshot>('auth/pat', { serverUrl, token, deviceName }),
  logout: (revokeRemote: boolean) => call<StatusSnapshot>('auth/logout', { revokeRemote }),
  resolveRemoteWipe: (deleteFiles: boolean) =>
    call<StatusSnapshot>('auth/wipe-confirm', { deleteFiles }),

  listAvailableSpaces: async () => {
    const res = await call<AvailableSpace[] | null>('spaces/available')
    return Array.isArray(res) ? res : []
  },
  listSpaceFolders: async (spaceId: string, parentId = '') => {
    const res = await call<FolderTreeNode[] | null>('spaces/folders', { spaceId, parentId })
    return Array.isArray(res) ? res : []
  },
  pickLocalFolder: () => call<{ path: string }>('pick-folder', {}),
  mountSpace: (req: {
    spaceId: string
    spaceName: string
    localPath: string
    rootNodeId?: string
    prefix?: string
    syncMode?: string
    hydrationMode?: 'full' | 'on_demand'
  }) => call<StatusSnapshot>('spaces/mount', req),
  unmountSpace: (spaceId: string, deleteLocal: boolean) =>
    call<StatusSnapshot>('spaces/unmount', { spaceId, deleteLocal }),
  setSpacePaused: (spaceId: string, paused: boolean) =>
    call<StatusSnapshot>('spaces/pause', { spaceId, paused }),
  setSpaceSyncMode: (spaceId: string, syncMode: 'manual' | 'auto') =>
    call<StatusSnapshot>('spaces/mode', { spaceId, syncMode }),
  setSpaceHydrationMode: (spaceId: string, hydrationMode: 'full' | 'on_demand') =>
    call<StatusSnapshot>('spaces/hydration-mode', { spaceId, hydrationMode }),
  hydrateSpace: (spaceId: string) =>
    call<HydrationActionResult>('spaces/hydrate', { spaceId }),
  dehydrateSpace: (spaceId: string) =>
    call<HydrationActionResult>('spaces/dehydrate', { spaceId }),
  pullSpace: (spaceId: string) => call<StatusSnapshot>('spaces/pull', { spaceId }),
  syncSpace: (spaceId: string) => call<SyncSpaceResponse>('spaces/sync', { spaceId }),
  scanSpace: (spaceId: string) => call<SpacePendingSummary>('spaces/scan', { spaceId }),
  planPush: (spaceId: string, operations: PushOp[]) =>
    call<{ planId: string; conflicts: unknown[]; deniedOps: unknown[] }>('spaces/plan', {
      spaceId,
      operations,
    }),
  commitPush: (req: {
    spaceId: string
    planId?: string
    operations: PushOp[]
    summary: string
    conflictPolicy: 'abort' | 'skip_conflicts' | 'overwrite_remote' | 'keep_renamed'
  }) => call<StatusSnapshot>('spaces/commit', req),
  revertLocalNode: (spaceId: string, relPath: string) =>
    call<StatusSnapshot>('spaces/revert-local', { spaceId, relPath }),

  listBatches: async (spaceId: string, page = 1, pageSize = 20) => {
    const res = await call<SyncBatch[] | null>('spaces/batches', { spaceId, page, pageSize })
    return Array.isArray(res) ? res : []
  },
  rollbackBatch: (spaceId: string, batchId: string) =>
    call<StatusSnapshot>('spaces/rollback', { spaceId, batchId }),

  openFolder: (localPath: string) => call<{ ok: boolean }>('shell/open-folder', { localPath }),
  openWorkspace: () => call<{ ok: boolean; path?: string }>('shell/open-workspace', {}),
  openUrl: (url: string) => call<{ ok: boolean }>('shell/open-url', { url }),

  getOSIntegration: () => call<OSIntegrationStatus>('os-integration/status'),
  repairOSIntegration: () => call<OSIntegrationStatus>('os-integration/repair', {}),

  updatePrefs: (prefs: UserPrefs) => call<EffectivePolicy>('prefs/update', prefs),
  getHelloStatus: () => call<HelloStatus>('security/hello/status'),
  unlockWithHello: (title?: string, message?: string) =>
    call<HelloStatus>('security/hello/unlock', { title: title ?? '', message: message ?? '' }),
  lockHello: () => call<HelloStatus>('security/hello/lock', {}),

  listProfiles: async () => {
    const res = await call<ProfileSummary[] | null>('profiles')
    return Array.isArray(res) ? res : []
  },
  createProfile: (label: string) => call<ProfileMutationResponse>('profiles/create', { label }),
  switchProfile: (profileId: string) =>
    call<ProfileMutationResponse>('profiles/switch', { profileId }),
  deleteProfile: (profileId: string) =>
    call<ProfileMutationResponse>('profiles/delete', { profileId }),

  getServiceStatus: () => call<ServiceStatus>('service/status'),
  controlService: (action: 'install' | 'uninstall' | 'start' | 'stop') =>
    call<ServiceStatus>('service/control', { action }),

  checkUpdate: () => call<UpdateCheckResult>('updater/check'),
  applyUpdate: (artifact: NonNullable<UpdateCheckResult['artifact']>) =>
    call<{ ok: boolean }>('updater/apply', { artifact }),

  subscribeEvents: (onStatus: (snap: StatusSnapshot) => void) => {
    let disposed = false
    let cleanup: (() => void) | null = null

    if (isWailsWebviewHost()) {
      // Wails v3 serves /wails/runtime.js as an ES module exporting Events.On.
      // Never fall back to EventSource('/api/desktop/events') inside Wails WebView2
      // because the Windows AssetServer buffers streaming HTTP responses.
      const runtimeUrl = '/wails/runtime.js'
      void (import(/* @vite-ignore */ runtimeUrl) as Promise<WailsRuntimeModule>)
        .then((mod) => {
          if (disposed) return
          if (mod?.Events?.On) {
            cleanup = mod.Events.On('status:updated', (ev) => {
              const snap = extractSnapshotPayload(ev)
              if (snap) onStatus(snap)
            })
          }
        })
        .catch(() => {
          // Fallback periodic sync if runtime module is unavailable
          if (disposed) return
          const timer = window.setInterval(() => {
            void desktopBridge
              .getSnapshot()
              .then(onStatus)
              .catch(() => {})
          }, 3000)
          cleanup = () => window.clearInterval(timer)
        })
      return () => {
        disposed = true
        cleanup?.()
      }
    }

    if (typeof EventSource === 'undefined') return () => {}
    const es = new EventSource('/api/desktop/events')
    es.addEventListener('status:updated', (ev) => {
      try {
        const snap = JSON.parse((ev as MessageEvent).data) as StatusSnapshot
        onStatus(snap)
      } catch {
        // ignore malformed event
      }
    })
    return () => es.close()
  },
}
