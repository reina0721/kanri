// OpenAPI-derived contracts SDK (single machine source of truth from backend/extensions/catalog/serverfull/openapi.generated.json)
export type { paths, components, operations } from './generated.d.ts'

import type { components as PublicSiteComponents } from '../../../../backend/extensions/domains/site/runtimeconfig/site-config.generated'
import type { components as ApiComponents } from './generated.d.ts'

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

export interface UploadIgnoreSettingsDTO {
  enabledPresets?: string[]
  globalPatterns?: string
  spacePatterns?: Record<string, string>
  respectLocalGitignore?: boolean
  respectSpaceIgnore?: boolean
  preflightMode?: 'smart' | 'always' | 'silent' | string
}

export interface UserSettings {
  locale: string
  timezone: string
  themeType: string
  accentColor?: string
  reducedMotion: boolean
  defaultViewMode: string
  editorMode: string
  uploadIgnore?: UploadIgnoreSettingsDTO
  updatedAt?: string
}

export interface MeResponse {
  profile: UserProfile
  settings: UserSettings
}

export interface MyEffectivePermissions {
  accountId: string
  roleNames: string[]
  permissions: string[]
  isSuperAdmin: boolean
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

type BasePublicSiteConfig = PublicSiteComponents['schemas']['SiteConfigView']

export type PublicSiteConfig = Omit<BasePublicSiteConfig, 'portal' | 'auth'> & {
  portal: BasePublicSiteConfig['portal'] & {
    uploadHashConcurrency?: number
    uploadMaxTransientRetries?: number
  }
  auth: BasePublicSiteConfig['auth'] & {
    requireEmailVerificationOnPasswordChange?: boolean
    requireMfaOnPasswordChange?: boolean
  }
}

export interface SpaceGovernanceHealth {
  status: 'healthy' | 'warning' | 'orphan'
  issues: string[]
}

export interface Space {
  spaceId: string
  slug: string
  name: string
  spaceKind?: 'team' | 'personal'
  description?: string
  icon?: string
  cover?: string
  homeAnnouncement?: string
  defaultSortMode?: 'name' | 'manual' | 'updated' | string
  headRevision: number
  aclEpoch: number
  trashRetentionDays: number
  maxFileSizeBytes?: number
  watermarkEnabled: boolean
  watermarkOnDownload?: boolean
  watermarkTemplate?: string
  defaultSensitivityLabelId?: string
  uploadIgnorePatterns?: string
  uploadIgnorePresets?: string[]
  uploadIgnoreEnforced?: boolean
  ownerAccountId: string
  ownerAccountName?: string
  ownerAccountUsername?: string
  ownerAccountStatus?: string
  ownerTeamId?: string
  ownerTeamName?: string
  coOwnerTeamIds?: string[]
  coOwnerTeamNames?: string[]
  publicAccessLevel?: 'none' | 'viewer' | 'reader' | 'editor' | string
  governanceHealth?: SpaceGovernanceHealth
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
  kind: 'folder' | 'file' | 'shortcut'
  targetSpaceId?: string
  targetNodeId?: string
  targetMissing?: boolean
  targetName?: string
  targetKind?: string
  targetPreviewKind?: string
  sortRank?: string
  pinnedAt?: string | null
  icon?: string
  cover?: string
  hasChildren?: boolean
  currentVersionNo?: number
  blobHash?: string
  sizeBytes?: number
  mimeType?: string
  previewKind?: string
  tags: string[]
  ownerAccountId?: string
  lifecycleStatus?: LifecycleStatus
  effectiveAt?: string | null
  reviewCycleDays?: number
  nextReviewAt?: string | null
  lastReviewedAt?: string | null
  lastReviewedBy?: string
  customProperties?: Record<string, unknown>
  createdBy?: string
  createdAt: string
  updatedBy?: string
  updatedAt: string
  deletedAt?: string | null
  deletedBy?: string
  originalPath?: string
  path?: string
  snippet?: string
  score?: number
  traverseOnly: boolean
  effectiveCapabilities: Capability[]
}

export interface BreadcrumbItem {
  nodeId: string
  name: string
  traverseOnly: boolean
}

export interface TextContentPayload {
  watermarkEnabled?: boolean
  watermarkText?: string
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
  rawStreamUrl?: string
  expiresAt: string
  watermarkEnabled: boolean
  watermarkText?: string
  canDownload: boolean
}

export interface OutlineItem {
  title: string
  level: number
  page?: number
}

export interface DocumentMeta {
  title?: string
  author?: string
  subject?: string
  formatGroup?: string
  pageCount?: number
  sheetCount?: number
  slideCount?: number
  sheetNames?: string[]
  outline?: OutlineItem[]
  passwordProtected?: boolean
}

export interface PreviewArtifactStatus {
  sourceSha256: string
  status: 'none' | 'pending' | 'processing' | 'ready' | 'failed' | 'unsupported' | string
  pdfBlobHash?: string
  thumbBlobHash?: string
  pageCount: number
  converterEngine?: string
  engineVersion?: string
  renderProfileHash?: string
  errorCode?: string
  errorDetail?: string
  sourceFilename?: string
  sourceMimeType?: string
  docMeta?: DocumentMeta
  rasterEnforced?: boolean
  deliveryMode?: 'pdf_range' | 'paged_pdf' | 'paged_raster' | string
  updatedAt?: string
}

export interface MergedRange {
  startRow: number
  startCol: number
  endRow: number
  endCol: number
}

export interface FrozenPane {
  rows: number
  cols: number
}

export interface SheetInfo {
  index: number
  name: string
  hidden?: boolean
  rowCount: number
  colCount: number
  truncated?: boolean
  frozen: FrozenPane
  mergedRanges?: MergedRange[]
  colWidths?: number[]
}

export interface SpreadsheetMeta {
  format: string
  totalSheets: number
  hiddenSheetCount?: number
  sheets: SheetInfo[]
}

export interface SpreadsheetCell {
  col: number
  value: string
  formula?: string
  align?: string
  bold?: boolean
  bgColor?: string
  fgColor?: string
  type?: string
}

export interface SpreadsheetRow {
  rowNumber: number
  cells: SpreadsheetCell[]
}

export interface SpreadsheetRowsPage {
  sheetIndex: number
  sheetName: string
  offset: number
  limit: number
  totalRows: number
  matchedRows: number
  colCount: number
  hasMore: boolean
  truncated?: boolean
  rows: SpreadsheetRow[]
}

export interface SlideMeta {
  index: number
  title?: string
  notes?: string
}

export interface SlidesMeta {
  format: string
  slideCount: number
  aspectRatio: string
  widthPt?: number
  heightPt?: number
  slides: SlideMeta[]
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
  spaceName?: string
  targetKind: 'space' | 'node' | string
  targetId: string
  principalKind: 'user' | 'team' | 'role' | 'all_users' | string
  principalId?: string
  principalName?: string
  principalSubtitle?: string
  includeSubteams?: boolean
  teamRoleScope?: 'any' | 'manager_and_above' | 'owner_only' | string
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

export interface ACLOrgCeilingHit {
  teamId: string
  teamName: string
  pattern: string
  capabilities: Capability[]
}

export interface ACLExplainResponse {
  spaceId: string
  nodeId?: string
  accountId: string
  effective: Capability[]
  traverseOnly: boolean
  inheritParent: boolean
  inheritanceBrokenAt?: string
  superAdminOverride?: boolean
  ownerTeamImplicitManage?: boolean
  matchedAllowRules: ACLRule[]
  matchedDenyRules: ACLRule[]
  blockedAncestorRules: ACLRule[]
  blockedByOrgCeilings?: ACLOrgCeilingHit[]
}

export interface AttachmentCandidate {
  nodeId: string
  name: string
  mimeType?: string
  canDownload: boolean
}

export interface ShareLink {
  revision?: number
  attachmentNodeIds?: string[]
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
  viewToken?: string
  viewExpiresAt?: string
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
  rawStreamUrl?: string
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
  kind: 'organization' | 'department' | 'group'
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
  installationId?: string
  accountId: string
  accountName?: string
  accountUsername?: string
  deviceName: string
  deviceKind?: 'desktop' | 'mobile' | string
  platform: string
  osVersion?: string
  arch?: string
  appVersion: string
  rootPathHint?: string
  fsCapabilities?: string[]
  spaceIds: string[]
  spaceNames?: Record<string, string>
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

// --- Structured Metadata, Lifecycle & Reviews ---

export type LifecycleStatus = 'draft' | 'in_review' | 'published' | 'archived'

export type PropertyFieldType =
  | 'text'
  | 'number'
  | 'select'
  | 'date'
  | 'boolean'
  | 'user'
  | 'enum'
  | 'multi_enum'

export interface PropertyFieldDef {
  key: string
  label: string
  type: PropertyFieldType | string
  required?: boolean
  options?: string[]
  defaultValue?: unknown
}

export interface SpacePropertySchema {
  spaceId: string
  fields: PropertyFieldDef[]
  updatedBy?: string
  updatedAt?: string
}

export interface ReviewDueItem {
  spaceId: string
  spaceName?: string
  nodeId: string
  name: string
  path?: string
  ownerAccountId?: string
  lifecycleStatus?: LifecycleStatus | string
  reviewCycleDays: number
  nextReviewAt: string
  lastReviewedAt?: string | null
  overdue: boolean
}

// --- Batch Operations & Streaming ZIP ---

export interface BatchItemFailure {
  nodeId: string
  code: string
  reason: string
}

export interface BatchOpResult {
  spaceId: string
  revisionNo: number
  processed: number
  nodeIds: string[]
  failures: BatchItemFailure[]
}

export interface ZipArchiveSession {
  spaceId: string
  downloadUrl: string
  archiveName: string
  estimatedFiles: number
  estimatedBytes: number
  skippedCount: number
  expiresAt: string
}

// --- Approvals Workbench ---

export type ApprovalStatus =
  | 'pending'
  | 'publishing'
  | 'approved'
  | 'rejected'
  | 'withdrawn'
  | 'expired'

export type ApprovalStageStatus =
  | 'pending'
  | 'active'
  | 'approved'
  | 'rejected'
  | 'escalated'
  | 'skipped'

export interface ApprovalRecord {
  accountId: string
  reviewNote?: string
  approvedAt: string
}

export interface DelegationRecord {
  fromAccountId: string
  toAccountId: string
  reason?: string
  delegatedBy: string
  delegatedAt: string
}

export interface StageSpec {
  name?: string
  reviewerAccountIds?: string[]
  requiredApprovals?: number
  slaHours?: number
  escalationAccountIds?: string[]
}

export interface ApprovalStage {
  index: number
  name: string
  status: ApprovalStageStatus | string
  reviewerAccountIds: string[]
  requiredApprovals: number
  approvals: ApprovalRecord[]
  delegations: DelegationRecord[]
  slaHours: number
  dueAt?: string
  escalationAccountIds?: string[]
  escalatedAt?: string | null
  escalatedTo?: string[]
  completedAt?: string | null
}

export interface ApprovalRequest {
  requestId: string
  spaceId: string
  nodeId?: string
  parentId?: string
  targetName?: string
  baseVersionNo?: number
  draftBlobHash?: string
  draftSizeBytes?: number
  draftMimeType?: string
  title?: string
  changeNote?: string
  status: ApprovalStatus | string
  submitterAccountId: string
  reviewerAccountIds: string[]
  requiredApprovals: number
  approvals: ApprovalRecord[]
  stages: ApprovalStage[]
  currentStageIndex: number
  escalationCount: number
  decidedBy?: string
  reviewNote?: string
  publishedNodeId?: string
  publishedVersionNo?: number
  publishedRevisionNo?: number
  expiresAt?: string
  createdAt: string
  updatedAt: string
  decidedAt?: string | null
}

export interface ApprovalDiffPayload {
  requestId: string
  nodeId?: string
  baseVersionNo: number
  lines: DiffLine[]
}

// --- Bidirectional Links & Backlinks ---

export interface NodeLink {
  linkId: string
  spaceId: string
  sourceNodeId: string
  sourceNodeName?: string
  sourcePath?: string
  targetSpaceId?: string
  targetNodeId?: string
  targetNodeName?: string
  linkKind: 'node_uri' | 'wikilink' | string
  rawTarget: string
  anchor?: string
  displayText?: string
  broken: boolean
  updatedAt: string
}

export interface LinkSuggestion {
  spaceId: string
  spaceName?: string
  nodeId: string
  name: string
  path?: string
  kind: 'folder' | 'file' | string
  mimeType?: string
}

// --- Document Templates & Space Blueprints ---

export interface DocTemplate {
  templateId: string
  scope: 'global' | 'space' | string
  spaceId?: string
  name: string
  description?: string
  category?: string
  defaultFilename?: string
  content: string
  defaultTags?: string[]
  defaultLifecycleStatus?: LifecycleStatus | string
  defaultCustomProperties?: Record<string, unknown>
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface BlueprintSeedDoc {
  path: string
  title?: string
  content: string
  tags?: string[]
  properties?: Record<string, unknown>
}

export interface SpaceBlueprint {
  blueprintId: string
  name: string
  description?: string
  icon?: string
  defaultTrashRetentionDays?: number
  defaultQuotaBytes?: number
  defaultWatermarkEnabled?: boolean
  defaultWatermarkOnDownload?: boolean
  defaultWatermarkTemplate?: string
  folders: string[]
  seedDocs: BlueprintSeedDoc[]
  propertyFields: PropertyFieldDef[]
  createdBy?: string
  createdAt: string
  updatedAt: string
}

// --- Compliance Retention Status ---

export interface LegalHoldItem {
  holdId: string
  caseNumber?: string
  name: string
  reason?: string
  scopeType: string
  spaceId?: string
  targetId: string
  status: string
  createdBy?: string
  createdAt: string
  releasedBy?: string
  releasedAt?: string
  releaseReason?: string
}

export interface WORMPolicyItem {
  policyId: string
  name: string
  description?: string
  scopeType: string
  spaceId: string
  targetId: string
  retentionDays: number
  mode: string
  immutableEdits: boolean
  enabled: boolean
  effectiveFrom: string
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface SpaceRetentionStatus {
  spaceId: string
  hasLegalHold: boolean
  hasWorm: boolean
  holds: LegalHoldItem[]
  wormPolicies: WORMPolicyItem[]
}

// --- Document Comments & Annotations ---

export type CommentStatus = 'open' | 'resolved'

export interface CommentAttachmentRef {
  blobHash: string
  filename: string
  mimeType: string
  sizeBytes: number
}

export interface CommentAttachmentInput {
  blobHash: string
  filename: string
}

export interface CommentStreamGrant {
  url: string
  method: string
  headers?: Record<string, string>
  expiresAt: string
}

export interface NodeComment {
  commentId: string
  spaceId: string
  nodeId: string
  versionNo?: number
  parentCommentId?: string
  anchorType?: string
  anchorRef?: string
  body: string
  attachments?: CommentAttachmentRef[]
  mentions: string[]
  status: CommentStatus | string
  authorAccountId: string
  resolvedBy?: string
  resolvedAt?: string | null
  createdAt: string
  updatedAt: string
}

// --- Binary & File Checkout Locks ---

export type LockKind = 'exclusive' | 'advisory'

export interface NodeLock {
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  holderId: string
  kind: LockKind | string
  reason?: string
  acquiredAt: string
  renewedAt: string
  expiresAt: string
}

// --- Multimodal Yjs CRDT Real-Time Collaboration ---

export type CollabModality = NonNullable<
  ApiComponents['schemas']['CollabSessionRequest']['modality']
>

export type CollabSessionRequest = ApiComponents['schemas']['CollabSessionRequest']

export type CollabSessionContract = ApiComponents['schemas']['CollabSessionPayload']

/**
 * OpenAPI-derived multimodal collaboration session payload.
 * `modality`, `docField`, `offlineCacheAllow`, and `baseVersionNo` remain optional in this
 * compatibility alias until downstream test fixtures outside `web/src/lib` populate all fields;
 * `createCollabSession()` returns the strict `CollabSessionContract` with every field required.
 */
export type CollabSessionPayload = Omit<
  CollabSessionContract,
  'modality' | 'docField' | 'offlineCacheAllow' | 'baseVersionNo'
> &
  Partial<
    Pick<
      CollabSessionContract,
      'modality' | 'docField' | 'offlineCacheAllow' | 'baseVersionNo'
    >
  >

export type CollabArchiveRequest = ApiComponents['schemas']['CollabArchiveRequest']

export type CollabArchiveResult = ApiComponents['schemas']['CollabArchivePayload']

export type CollabPeerPresence = ApiComponents['schemas']['CollabPeerPresence']

export interface CollabPresencePayload {
  participants: CollabPeerPresence[]
}

// --- In-App Notification Center, Preferences & Web Push ---

export interface NotificationItem {
  notificationId: string
  kind: string
  title: string
  body: string
  spaceId?: string
  nodeId?: string
  resourceId?: string
  actorAccountId?: string
  readAt?: string | null
  createdAt: string
}

export type NotificationDigestMode = 'immediate' | 'hourly' | 'daily' | 'off'

export interface NotificationPreferences {
  inAppEnabled: boolean
  emailEnabled: boolean
  pushEnabled: boolean
  mutedKinds: string[]
  quietHoursEnabled: boolean
  quietHoursStart: string
  quietHoursEnd: string
  quietHoursTimezone: string
  digestMode: NotificationDigestMode | string
  digestHour: number
  updatedAt?: string
}

export interface PushDevice {
  deviceId: string
  channel: string
  platform: string
  label?: string
  endpoint: string
  createdAt: string
  lastUsedAt: string
}

export interface PushDeliveryAttempt {
  deviceId?: string
  channelId?: string
  channel: string
  delivered: boolean
  expired?: boolean
  statusCode?: number
  latencyMs?: number
  errorText?: string
}

export interface WebPushPublicKey {
  configured: boolean
  vapidPublicKey: string
}

// --- Recent, Tags & Personal Shares ---

export interface RecentNodeItem {
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName: string
  nodeKind: 'folder' | 'file' | string
  mimeType?: string
  path?: string
  action: 'view' | 'edit' | string
  accessedAt: string
  updatedAt: string
}

export interface TagFacetItem {
  tag: string
  count: number
}

export interface MyShareItem {
  shareId: string
  token?: string
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  nodeKind?: 'folder' | 'file' | string
  mode: 'preview_only' | 'preview_and_download' | string
  accessScope: 'internal' | 'public' | string
  hasPassword: boolean
  active: boolean
  attachmentNodeIds?: string[]
  revision?: number
  expiresAt?: string | null
  maxViews?: number
  viewCount?: number
  createdBy?: string
  createdAt: string
  revokedAt?: string | null
}

export interface SharedWithMeItem {
  shareId: string
  token?: string
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  nodeKind?: 'folder' | 'file' | string
  mode: 'preview_only' | 'preview_and_download' | string
  accessScope: 'internal' | 'public' | string
  createdBy?: string
  expiresAt?: string | null
  lastAccessedAt: string
}

// --- Space Usage, DLP Sensitivity Labels & Space Webhooks ---

export interface SpaceStorageUsage {
  spaceId: string
  slug: string
  name: string
  ownerTeamId?: string
  quotaBytes: number
  effectiveQuotaBytes: number
  quotaWarningPercent: number
  logicalUsedBytes: number
  trashUsedBytes: number
  historyUsedBytes: number
  uniquePhysicalBytes: number
  totalLogicalBytes: number
  usagePercent: number
  warningTriggered: boolean
  usageReconciledAt?: string
}

export interface SensitivityLabel {
  labelId: string
  key: string
  name: string
  description?: string
  color: string
  rank: number
  enabled: boolean
  forceWatermark: boolean
  forbidPublicShare: boolean
  forbidAnyShare: boolean
  requireStepUp2FA: boolean
  disableDownload: boolean
  allowedCidrs: string[]
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface WebhookSubscription {
  webhookId: string
  scope: 'space' | 'global' | string
  spaceId?: string
  name: string
  url: string
  secret?: string
  secretPrefix: string
  events: string[]
  enabled: boolean
  consecutiveFailures: number
  lastError?: string
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface WebhookDelivery {
  deliveryId: string
  webhookId: string
  eventId: string
  eventType: string
  payloadJson?: string
  status: 'pending' | 'succeeded' | 'failed' | 'dead_letter' | string
  attempts: number
  statusCode?: number
  durationMs?: number
  responseSnip?: string
  errorMessage?: string
  createdAt: string
  completedAt?: string | null
}

// --- Personal Self-Service, Auth Registration & Offline Leases ---

export interface MyTeamMembership {
  team: Team
  role: string
}

export interface RegistrationPolicy {
  mode: 'open' | 'invite_only' | 'quiz_pass' | 'closed' | string
  updatedAt?: string
}

export interface EntranceQuizQuestion {
  questionId: string
  prompt: string
  options: string[]
}

export interface EntranceQuizSubmitResult {
  passed: boolean
  score: number
  correct: number
  total: number
  quizPassToken?: string
  expiresAt?: string
}

export interface OfflineSession {
  sessionId: string
  clientId?: string
  spaceId: string
  nodeIds: string[]
  aclEpoch: number
  keyFingerprint?: string
  createdAt: number
  lastHeartbeat: number
  expiresAt: number
}
