export type Capability =
  | 'browse'
  | 'preview'
  | 'download'
  | 'create'
  | 'edit'
  | 'rename_move'
  | 'delete'
  | 'history_view'
  | 'history_restore'
  | 'sync_push'
  | 'share'
  | 'manage_acl'

export interface UserProfile {
  accountId: string
  uid: number
  email?: string
  roles?: string[]
  username: string
  nickname?: string
  avatar?: string
  jobTitle?: string
  department?: string
  signature?: string
  createdAt?: string
  updatedAt?: string
}

export interface DirectoryUserCard {
  accountId: string
  uid: number
  username: string
  nickname?: string
  avatar?: string
  department?: string
  jobTitle?: string
  signature?: string
  email?: string
}

export interface UserSettings {
  locale: string
  timezone: string
  themeType: string
  accentColor?: string
  reducedMotion: boolean
  defaultViewMode: string
  editorMode: string
  updatedAt?: string
}

export interface MeResponse {
  profile: UserProfile
  settings: UserSettings
}

export interface SessionStatus {
  authenticated: boolean
  accountId?: string
  uid?: number
  sessionId?: string
  authMethod?: string
}

export interface ActiveSession {
  sessionId: string
  userAgent?: string
  maskedIp?: string
  geoCountry?: string
  geoRegion?: string
  geoCity?: string
  trusted: boolean
  trustedAt?: string
  createdAt: string
  lastSeenAt: string
  expiresAt: string
  current: boolean
}

export interface TwoFactorStatus {
  enabled: boolean
  method: 'none' | 'totp' | 'email' | string
  createdAt?: string
}

export interface SiteBrandingConfig {
  siteName: string
  tagline: string
  logoUrl: string
  faviconUrl: string
  publicBaseUrl: string
  supportEmail: string
  announcementEnabled: boolean
  announcementText: string
  announcementVariant: 'info' | 'warning' | 'danger' | string
  announcementDismissible: boolean
}

export interface SitePortalConfig {
  consoleUrl: string
  uploadMultipartThresholdMb: number
  uploadChunkSizeMb: number
  uploadConcurrency: number
  avatarMaxSizeMb: number
  avatarAllowedMimeTypes: string[]
  directorySearchEnabled: boolean
  directoryShowEmail: boolean
  allowPublicShares: boolean
  shareDefaultExpiryDays: number
  realtimeEnabled: boolean
  realtimeAutoRefresh: boolean
  realtimeBaseUrl: string
  defaultPageSize: number
  searchDebounceMs: number
}

export interface SiteAuthConfig {
  allowMagicLinkLogin: boolean
  require2FAForAll: boolean
  minPasswordLength: number
  requireUppercase: boolean
  requireNumber: boolean
  requireSymbol: boolean
}

export interface SiteStorageConfig {
  maxFileSizeBytes: number
  defaultSpaceQuotaBytes: number
  quotaWarningPercent: number
}

export interface SitePATsConfig {
  enabled: boolean
  maxPerUser: number
  maxTtlDays: number
  defaultTtlDays: number
}

export interface SitePreviewConfig {
  enabled: boolean
  officeConvertEnabled: boolean
  watermarkOpacity: number
  watermarkRotationDeg: number
  watermarkFontSize: number
  thumbnailMaxWidthPx: number
}

export interface SiteRealtimeConfig {
  enabled: boolean
  heartbeatSeconds: number
}

export interface SiteFeaturesConfig {
  fullTextSearch: boolean
  comments: boolean
  approvals: boolean
  realtimeCollab: boolean
  notifications: boolean
}

export interface PublicSiteConfig {
  branding: SiteBrandingConfig
  portal: SitePortalConfig
  auth: SiteAuthConfig
  storage: SiteStorageConfig
  pats: SitePATsConfig
  preview: SitePreviewConfig
  realtime: SiteRealtimeConfig
  features: SiteFeaturesConfig
}

export interface Space {
  spaceId: string
  slug: string
  name: string
  description?: string
  icon?: string
  headRevision: number
  aclEpoch: number
  trashRetentionDays: number
  maxFileSizeBytes?: number
  watermarkEnabled: boolean
  watermarkTemplate?: string
  ownerAccountId: string
  ownerTeamId?: string
  quotaBytes?: number
  quotaWarningPercent?: number
  logicalUsedBytes?: number
  trashUsedBytes?: number
  historyUsedBytes?: number
  uniquePhysicalBytes?: number
  fileCount?: number
  folderCount?: number
  archivedAt?: string | null
  createdAt: string
  updatedAt: string
  effectiveCapabilities: Capability[]
}

export interface SpaceNode {
  nodeId: string
  spaceId: string
  parentId?: string
  ancestorIds: string[]
  name: string
  kind: 'folder' | 'file'
  currentVersionNo?: number
  blobHash?: string
  sizeBytes?: number
  mimeType?: string
  previewKind?: string
  tags: string[]
  createdBy?: string
  createdAt: string
  updatedBy?: string
  updatedAt: string
  deletedAt?: string | null
  deletedBy?: string
  originalPath?: string
  traverseOnly: boolean
  effectiveCapabilities: Capability[]
}

export interface BreadcrumbItem {
  nodeId: string
  name: string
  traverseOnly: boolean
}

export interface TextContentPayload {
  nodeId: string
  versionNo: number
  name: string
  mimeType: string
  previewKind: string
  sizeBytes: number
  content: string
  canEdit: boolean
  canDownload: boolean
}

export interface PreviewSessionPayload {
  nodeId: string
  versionNo: number
  filename: string
  mimeType: string
  previewKind: string
  sizeBytes: number
  streamUrl: string
  expiresAt: string
  watermarkEnabled: boolean
  watermarkText?: string
  canDownload: boolean
}

export interface PreviewArtifactStatus {
  sourceSha256: string
  status: 'none' | 'pending' | 'processing' | 'ready' | 'failed' | string
  pdfBlobHash?: string
  thumbBlobHash?: string
  pageCount: number
  errorCode?: string
  updatedAt?: string
}

export interface DownloadSessionPayload {
  nodeId: string
  versionNo: number
  filename: string
  mimeType: string
  sha256: string
  sizeBytes: number
  downloadUrl: string
  expiresAt: string
}

export interface NodeVersion {
  versionId: string
  versionNo: number
  revisionNo: number
  blobHash: string
  sizeBytes: number
  mimeType: string
  actorAccountId?: string
  source: string
  changeNote?: string
  createdAt: string
}

export interface DiffLine {
  op: 'equal' | 'insert' | 'delete' | string
  text: string
  oldLine?: number
  newLine?: number
}

export interface VersionDiffPayload {
  nodeId: string
  fromVersion: number
  toVersion: number
  lines: DiffLine[]
}

export interface SpaceRevisionChange {
  op?: string
  nodeId?: string
  kind?: string
  path?: string
  oldPath?: string
  versionNo?: number
}

export interface SpaceRevision {
  spaceId: string
  revisionNo: number
  actorAccountId?: string
  source: string
  clientId?: string
  summary: string
  changes?: SpaceRevisionChange[]
  createdAt: string
}

export interface RecentActivityItem {
  spaceId: string
  spaceName?: string
  revisionNo: number
  actorAccountId?: string
  source: string
  summary: string
  createdAt: string
}

export interface ACLCapabilityInfo {
  capability: Capability
  description: string
}

export interface ACLPreset {
  presetId: string
  key: string
  name: string
  description?: string
  builtin: boolean
  allowCapabilities: Capability[]
  denyCapabilities: Capability[]
  createdAt: string
  updatedAt: string
}

export interface ACLRule {
  ruleId: string
  spaceId: string
  targetKind: 'space' | 'node' | string
  targetId: string
  principalKind: 'user' | 'team' | 'authenticated' | string
  principalId?: string
  effect: 'allow' | 'deny'
  capabilities: Capability[]
  presetKey?: string
  inheritToChildren: boolean
  expiresAt?: string | null
  note?: string
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface SpaceACLResponse {
  spaceId: string
  aclEpoch: number
  rules: ACLRule[]
}

export interface NodeACLResponse {
  spaceId: string
  nodeId: string
  inheritParent: boolean
  rules: ACLRule[]
}

export interface NodeACLPolicyResponse {
  spaceId: string
  nodeId: string
  inheritParent: boolean
  requireStepUp2FA: boolean
  approvalRequired: boolean
  allowedCidrs: string[]
  updatedAt?: string
  effective?: {
    inheritParent: boolean
    requireStepUp2FA: boolean
    approvalRequired: boolean
    allowedCidrs: string[]
  }
}

export interface ACLExplainResponse {
  spaceId: string
  nodeId?: string
  accountId: string
  effective: Capability[]
  traverseOnly: boolean
  inheritParent: boolean
  inheritanceBrokenAt?: string
  matchedAllowRules: ACLRule[]
  matchedDenyRules: ACLRule[]
  blockedAncestorRules: ACLRule[]
}

export interface ShareLink {
  shareId: string
  token?: string
  spaceId: string
  nodeId: string
  mode: 'preview_only' | 'preview_and_download'
  accessScope: 'internal' | 'public'
  hasPassword: boolean
  expiresAt?: string | null
  maxViews?: number
  viewCount?: number
  createdAt?: string
}

export interface SharePeekPayload {
  shareId: string
  mode: 'preview_only' | 'preview_and_download'
  accessScope: 'internal' | 'public'
  requiresAuth: boolean
  hasPassword: boolean
  expired: boolean
  kind?: 'folder' | 'file'
  name?: string
  expiresAt?: string | null
  maxViews?: number
  viewCount?: number
}

export interface ShareAccessPayload {
  shareId: string
  spaceId: string
  nodeId: string
  name: string
  kind: 'folder' | 'file'
  mode: 'preview_only' | 'preview_and_download'
  mimeType?: string
  previewKind?: string
  sizeBytes?: number
  previewUrl?: string
  downloadUrl?: string
  watermarkEnabled?: boolean
  watermarkText?: string
  expiresAt?: string
}

export interface ShareTreeNode {
  nodeId: string
  parentId?: string
  name: string
  kind: 'folder' | 'file'
  sizeBytes?: number
  mimeType?: string
  previewKind?: string
  updatedAt: string
}

export interface BookmarkItem {
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName: string
  nodeKind: 'folder' | 'file'
  createdAt: string
}

export interface Team {
  teamId: string
  slug: string
  name: string
  description?: string
  kind: 'department' | 'group'
  parentTeamId?: string
  ancestorTeamIds: string[]
  memberCount: number
  createdAt: string
  updatedAt: string
}

export interface PersonalAccessToken {
  id: string
  name: string
  tokenPrefix: string
  scopes: string[]
  expiresAt: number
  lastUsedAt?: number
  createdAt: number
  revokedAt?: number
  status: string
}

export interface PATScopeInfo {
  scope: string
  description: string
}

export interface SyncClientCursor {
  lastRevision: number
  lastAclEpoch: number
  updatedAt: number
}

export interface SyncClient {
  clientId: string
  accountId: string
  deviceName: string
  deviceKind?: 'desktop' | 'mobile' | string
  platform: string
  osVersion?: string
  arch?: string
  appVersion: string
  rootPathHint?: string
  fsCapabilities?: string[]
  spaceIds: string[]
  cursors: Record<string, SyncClientCursor>
  lastIp?: string
  lastSeenAt: number
  createdAt: number
  revokedAt?: number
  remoteWipePending?: boolean
  remoteWipeRequestedAt?: number
}

export interface SyncBatch {
  batchId: string
  spaceId: string
  clientId?: string
  accountId: string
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

export interface DLPStatusResponse {
  clientIp: string
  downloadIpAllowed: boolean
  syncIpAllowed: boolean
  requireStepUpOnAclChange: boolean
  requireStepUpOnSensitiveDownload: boolean
  stepUpTtlMinutes: number
  activeGrants: Array<{
    scope: string
    targetId?: string
    method: string
    expiresAt: string
  }>
}

export interface RealtimeTicketGrant {
  ticket: string
  expiresAt: string
  channels?: string[]
}
