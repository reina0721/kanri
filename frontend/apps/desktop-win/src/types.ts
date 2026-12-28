export type TrayState = 'signed_out' | 'synced' | 'syncing' | 'pending' | 'attention'

export interface ServerPolicy {
  desktopSyncEnabled: boolean
  requireRegisteredClientId: boolean
  allowBrowserAuth: boolean
  authSessionTtlSeconds: number
  desktopTokenExpiryDays: number
  defaultSyncMode: 'manual' | 'auto'
  allowAutoSync: boolean
  autoSyncDebounceMs: number
  fullScanIntervalMinutes: number
  pollFallbackSeconds: number
  ignoredFilenamePatterns: string[]
  allowSelectiveSubtreePull: boolean
  multipartThresholdMb: number
  multipartChunkSizeMb: number
  maxConcurrentUploads: number
  maxConcurrentDownloads: number
  maxUploadRateKbps: number
  maxDownloadRateKbps: number
  maxOpsPerBatch: number
  planTtlMinutes: number
  remoteWipePolicy: 'prompt' | 'wipe_metadata_only' | 'wipe_local_files'
  desktopMinAppVersion: string
  desktopUpdateChannel: 'stable' | 'preview' | 'disabled'
  desktopUpdateFeedUrl: string
  desktopDownloadUrl?: string
  allowWindowsServiceMode: boolean
  allowExplorerIntegration: boolean
  allowOnDemandHydration: boolean
  defaultHydrationMode: 'full' | 'on_demand'
  allowMultiAccount: boolean
  allowWindowsHelloUnlock: boolean
  windowsHelloCacheMinutes: number
}

export interface EffectivePolicy extends ServerPolicy {
  effectiveSyncMode: 'manual' | 'auto'
  effectiveUploadRateKbps: number
  effectiveDownloadRateKbps: number
  effectiveExplorerIntegration: boolean
  effectiveNavPaneIntegration?: boolean
  effectiveServiceModeAllowed: boolean
  effectiveHydrationMode: 'full' | 'on_demand'
  effectiveMultiAccountAllowed: boolean
  effectiveWindowsHelloAllowed: boolean
  effectiveHelloCacheMinutes: number
}

export interface UserPrefs {
  installationId?: string
  language: string
  theme: 'system' | 'light' | 'dark'
  defaultSyncMode: '' | 'manual' | 'auto'
  uploadRateKbps: number
  downloadRateKbps: number
  autoStart: boolean
  explorerIntegration: boolean
  explorerNavPane?: boolean
  notifications: boolean
  autoCheckUpdates: boolean
}

export interface AccountInfo {
  serverUrl: string
  clientId: string
  deviceName: string
  accountId: string
  uid: number
  username: string
  nickname: string
  email: string
  siteName: string
}

export interface SpaceView {
  spaceId: string
  spaceName: string
  localPath: string
  rootNodeId?: string
  prefix?: string
  syncMode: 'manual' | 'auto'
  hydrationMode: 'full' | 'on_demand'
  headRevision: number
  aclEpoch: number
  paused: boolean
  lastSyncedAt: number
  lastError?: string
  pendingCount: number
  invalidCount: number
  conflictCount: number
  deniedCount: number
  syncing: boolean
}

export interface PushOp {
  op: 'create_file' | 'update_file' | 'create_folder' | 'mkdir' | 'upsert_file' | 'move' | 'delete'
  path: string
  oldPath?: string
  nodeId?: string
  baseVersionNo?: number
  blobHash?: string
  sizeBytes?: number
  mimeType?: string
}

export interface PathIssue {
  relPath: string
  segment: string
  reason: string
  message: string
}

export interface SyncConflict {
  op: string
  path: string
  reason: string
  remoteNodeId?: string
  remoteVersionNo?: number
  remoteBlobHash?: string
  remoteSizeBytes?: number
  remoteUpdatedAt?: number
  remoteUpdatedBy?: string
  remoteUpdatedByName?: string
}

export interface SyncDenied {
  op: string
  path: string
  reason: string
}

export interface SpacePendingSummary {
  spaceId: string
  ops: PushOp[]
  invalidPaths: PathIssue[]
  conflicts: SyncConflict[]
  deniedOps: SyncDenied[]
  addedCount: number
  modifiedCount: number
  movedCount: number
  deletedCount: number
  lastPlanId?: string
}

export interface TransferProgress {
  spaceId: string
  relPath: string
  direction: 'upload' | 'download'
  bytesDone: number
  bytesTotal: number
  done: boolean
  error?: string
}

export interface TransferSpeedSample {
  uploadBytesPerSec: number
  downloadBytesPerSec: number
  activeUploadCount: number
  activeDownloadCount: number
}

export interface SyncEventItem {
  id: number
  spaceId?: string
  level: 'info' | 'warn' | 'error'
  code: string
  message: string
  createdAt: number
}

export interface RemoteWipeNotice {
  active: boolean
  remoteWipe: boolean
  wipePolicy: string
  localFolders: string[]
}

export interface HelloStatus {
  available: boolean
  allowed: boolean
  unlocked: boolean
  unlockedUntil?: number
  cacheMinutes: number
}

export interface HydrationActionResult {
  spaceId: string
  action: 'hydrate' | 'dehydrate'
  processed: number
  skipped: number
  message?: string
}

export interface SyncSpaceResult {
  spaceId: string
  syncMode: string
  pulled: number
  removed: number
  pendingLocal: number
  pushed: number
  conflicts: number
  denied: number
  headRevision: number
}

export interface SyncSpaceResponse {
  result: SyncSpaceResult
  snapshot: StatusSnapshot
}

export interface AuthFlowStatus {
  state: 'idle' | 'waiting' | 'exchanging' | 'failed'
  sessionId?: string
  authorizeUrl?: string
  expiresAt?: number
  error?: string
}

export interface OutdatedClientNotice {
  minVersion: string
  currentVersion: string
  downloadUrl?: string
}

export interface OSIntegrationStatus {
  supported: boolean
  installed: boolean
  installDir?: string
  installScope?: 'user' | 'machine' | 'portable'
  executablePath?: string
  protocolRegistered: boolean
  appPathsRegistered: boolean
  explorerMenuRegistered: boolean
  navPaneRegistered: boolean
  autoStartRegistered: boolean
  preconfiguredServerUrl?: string
  workspaceRoot?: string
}

export interface ProfileSummary {
  id: string
  label: string
  active: boolean
  signedIn: boolean
  serverUrl?: string
  siteName?: string
  email?: string
  nickname?: string
  trayState: TrayState
}

export interface ProfileMutationResponse {
  profile?: ProfileSummary
  profiles: ProfileSummary[]
  snapshot: StatusSnapshot
}

export interface StatusSnapshot {
  trayState: TrayState
  signedIn: boolean
  account?: AccountInfo
  policy: EffectivePolicy
  prefs: UserPrefs
  spaces: SpaceView[]
  pendingBySpace: Record<string, SpacePendingSummary>
  activeTransfers: TransferProgress[]
  offlineCount: number
  recentEvents: SyncEventItem[]
  remoteWipe?: RemoteWipeNotice
  authFlow?: AuthFlowStatus
  outdatedClient?: OutdatedClientNotice
  osIntegration?: OSIntegrationStatus
  hello?: HelloStatus
  appVersion: string
}

export interface SiteProbeResult {
  siteName: string
  logoUrl?: string
  defaultLocale?: string
  sync?: ServerPolicy
}

export interface BrowserAuthStartResult {
  sessionId: string
  authorizeUrl: string
  expiresAt: number
}

export interface AvailableSpace {
  spaceId: string
  name: string
  description?: string
}

export interface FolderTreeNode {
  nodeId: string
  parentId?: string
  name: string
  kind: string
  hasChildren?: boolean
}

export interface SyncBatch {
  batchId: string
  spaceId: string
  revisionNo: number
  summary: string
  conflictPolicy: string
  addedCount: number
  modifiedCount: number
  movedCount: number
  deletedCount: number
  skippedCount: number
  createdAt: number
  rolledBackAt?: number
  rollbackRevisionNo?: number
}

export interface ServiceStatus {
  supported: boolean
  installed: boolean
  running: boolean
  state: string
}

export type UpdateCheckStatus = 'available' | 'up_to_date' | 'unconfigured' | 'disabled' | 'error'

export interface UpdateArtifactRef {
  os: string
  arch: string
  kind?: string
  name?: string
  url: string
  sha256: string
  signature: string
}

export interface UpdateCheckResult {
  status?: UpdateCheckStatus
  available: boolean
  currentVersion: string
  latestVersion: string
  channel: string
  source?: string
  releaseNotes?: string
  error?: string
  artifact?: UpdateArtifactRef
}

export interface MountSpaceRequest {
  spaceId: string
  spaceName: string
  localPath: string
  rootNodeId?: string
  prefix?: string
  syncMode?: 'manual' | 'auto'
  hydrationMode?: 'full' | 'on_demand'
}

export type ConflictResolutionPolicy =
  | 'abort'
  | 'skip_conflicts'
  | 'overwrite_remote'
  | 'keep_renamed'

export interface CommitPushRequest {
  spaceId: string
  planId?: string
  operations: PushOp[]
  summary: string
  conflictPolicy: ConflictResolutionPolicy
}

export interface PlanPushResult {
  planId: string
  conflicts: SyncConflict[]
  deniedOps: SyncDenied[]
}
