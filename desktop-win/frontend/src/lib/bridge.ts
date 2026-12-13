import type {
  AvailableSpace,
  BrowserAuthStartResult,
  EffectivePolicy,
  FolderTreeNode,
  HelloStatus,
  HydrationActionResult,
  ProfileMutationResponse,
  ProfileSummary,
  PushOp,
  ServiceStatus,
  SiteProbeResult,
  SpacePendingSummary,
  StatusSnapshot,
  SyncBatch,
  UpdateCheckResult,
  UserPrefs,
} from '../types'

async function call<T>(path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/desktop/${path}`, {
    method: body === undefined ? 'GET' : 'POST',
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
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
  completeManualCode: (serverUrl: string, code: string, deviceName: string) =>
    call<StatusSnapshot>('auth/browser/manual', { serverUrl, code, deviceName }),
  loginWithPAT: (serverUrl: string, token: string, deviceName: string) =>
    call<StatusSnapshot>('auth/pat', { serverUrl, token, deviceName }),
  logout: (revokeRemote: boolean) => call<StatusSnapshot>('auth/logout', { revokeRemote }),
  resolveRemoteWipe: (deleteFiles: boolean) =>
    call<StatusSnapshot>('auth/wipe-confirm', { deleteFiles }),

  listAvailableSpaces: () => call<AvailableSpace[]>('spaces/available'),
  listSpaceFolders: (spaceId: string, parentId = '') =>
    call<FolderTreeNode[]>('spaces/folders', { spaceId, parentId }),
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

  listBatches: (spaceId: string, page = 1, pageSize = 20) =>
    call<SyncBatch[]>('spaces/batches', { spaceId, page, pageSize }),
  rollbackBatch: (spaceId: string, batchId: string) =>
    call<StatusSnapshot>('spaces/rollback', { spaceId, batchId }),

  openFolder: (localPath: string) => call<{ ok: boolean }>('shell/open-folder', { localPath }),
  openUrl: (url: string) => call<{ ok: boolean }>('shell/open-url', { url }),

  updatePrefs: (prefs: UserPrefs) => call<EffectivePolicy>('prefs/update', prefs),
  getHelloStatus: () => call<HelloStatus>('security/hello/status'),
  unlockWithHello: (title?: string, message?: string) =>
    call<HelloStatus>('security/hello/unlock', { title: title ?? '', message: message ?? '' }),
  lockHello: () => call<HelloStatus>('security/hello/lock', {}),

  listProfiles: () => call<ProfileSummary[]>('profiles'),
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
