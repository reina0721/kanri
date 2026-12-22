import { apiRequest, apiRequestWithMeta, http, parseAdminError, unwrapList, type PageMeta } from './api-client'
import type { paths as OpenAPIPaths } from './api-generated'

/** Compile-time path validator bound to backend OpenAPI spec (`api-generated.d.ts`). */
function openapiPath<P extends keyof OpenAPIPaths>(
  template: P,
  params?: Record<string, string>,
): string {
  if (!params) return template
  return template.replace(/\{([^}]+)\}/g, (_, key: string) =>
    encodeURIComponent(params[key] ?? ''),
  )
}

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

export const ALL_CAPABILITIES: Capability[] = [
  'browse',
  'preview',
  'download',
  'create',
  'edit',
  'rename_move',
  'delete',
  'history_view',
  'history_restore',
  'sync_push',
  'share',
  'manage_acl',
]

export type TeamKind = 'organization' | 'department' | 'group'

export interface UserTeamBadge {
  teamId: string
  slug: string
  name: string
  kind: TeamKind | string
}

export interface UserProfile {
  accountId: string
  uid: number
  email?: string
  roles?: string[]
  inheritedRoles?: string[]
  effectiveRoles?: string[]
  managerAccountId?: string
  primaryTeamId?: string
  username: string
  nickname?: string
  avatar?: string
  jobTitle?: string
  department?: string
  signature?: string
  restrictionState?: 'none' | 'muted' | 'banned' | string
  mutedUntil?: string | null
  bannedUntil?: string | null
  restrictionReason?: string
  lockedUntil?: string | null
  failedLoginCount?: number
  lifecycleState?: string
  deletedAt?: string | null
  deletedBy?: string
  deleteReason?: string
  scheduledPurgeAt?: string | null
  authenticatorType?: 'none' | 'totp' | 'email' | string
  mfaEnabled?: boolean
  mustChangePassword?: boolean
  lastLoginAt?: string
  lastLoginIp?: string
  activeSessionCount?: number
  isOnline?: boolean
  onlineConnections?: number
  onlineSurfaces?: string[]
  lastActivityAt?: string
  teams?: UserTeamBadge[]
  createdAt?: string
  updatedAt?: string
}

export interface OnlinePresenceItem {
  accountId: string
  uid?: number
  username?: string
  nickname?: string
  avatar?: string
  department?: string
  connections: number
  surfaces?: string[]
  connectedAt?: string
  lastActivityAt?: string
}

export interface OnlinePresenceResponse {
  totalOnlineUsers: number
  totalActiveConnections: number
  items: OnlinePresenceItem[]
}

export interface UserSessionInfo {
  sessionId: string
  userAgent?: string
  deviceType?: string
  ip?: string
  country?: string
  city?: string
  trusted?: boolean
  createdAt: string
  lastUsedAt: string
  expiresAt: string
}

export interface UserPATInfo {
  tokenId: string
  name: string
  prefix: string
  scopes: string[]
  expiresAt?: string | null
  lastUsedAt?: string | null
  revokedAt?: string | null
  createdAt: string
}

export interface MyEffectivePermissions {
  accountId: string
  roleNames: string[]
  permissions: string[]
  isSuperAdmin: boolean
}

export interface Team {
  teamId: string
  slug: string
  name: string
  description?: string
  kind: TeamKind
  parentTeamId?: string
  ancestorTeamIds: string[]
  leadAccountId?: string
  deniedRbacPermissions?: string[]
  memberCount: number
  memberRole?: string
  createdAt: string
  updatedAt: string
}

export interface TeamMember {
  teamId: string
  accountId: string
  role: string
  uid?: number
  username?: string
  nickname?: string
  avatar?: string
  email?: string
  jobTitle?: string
  department?: string
  fromTeamName?: string
  addedBy?: string
  addedAt: string
}

export interface TeamDeleteImpact {
  teamId: string
  teamName: string
  childTeamCount: number
  memberCount: number
  rbacBindingsCount: number
  aclRuleCount: number
  ownedSpacesCount?: number
  coOwnedSpacesCount?: number
  domainCounts?: Record<string, number>
  canDelete: boolean
  blocks: string[]
}

export interface TeamACLSummary {
  teamId: string
  directRules: ACLRule[]
  inheritedRules: ACLRule[]
  spaceIds: string[]
}

export interface ReportingLine {
  accountId: string
  managerAccountId?: string
  manager?: SubordinateItem
  ancestorManagerIds: string[]
  ancestorChain?: SubordinateItem[]
  primaryTeamId?: string
  primaryTeamName?: string
  directReports?: SubordinateItem[]
  directReportsCount?: number
  updatedBy?: string
  updatedAt?: string
}

export interface SubordinateItem {
  accountId: string
  managerAccountId?: string
  primaryTeamId?: string
  uid?: number
  username?: string
  nickname?: string
  email?: string
  jobTitle?: string
  department?: string
}

export interface SpaceGovernanceHealth {
  status: 'healthy' | 'warning' | 'orphan'
  issues: string[]
}

export interface SpaceGovernanceSummaryStats {
  totalActive: number
  departmentOwned: number
  coGoverned: number
  independent: number
  publicOpen: number
  orphanCount: number
  warningCount: number
  needsAttention: number
}

export interface InitialTeamGrantInput {
  teamId: string
  presetKey: string
  teamRoleScope?: ACLTeamRoleScope
  includeSubteams?: boolean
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
  watermarkOnDownload?: boolean
  watermarkTemplate?: string
  defaultSensitivityLabelId?: string
  ownerAccountId: string
  ownerAccountName?: string
  ownerAccountUsername?: string
  ownerAccountStatus?: 'active' | 'banned' | 'deleted' | 'missing'
  ownerTeamId?: string
  ownerTeamName?: string
  coOwnerTeamIds?: string[]
  coOwnerTeamNames?: string[]
  publicAccessLevel?: 'none' | 'viewer' | 'reader' | 'editor' | 'custom'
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

export interface SpaceBreadcrumb {
  nodeId: string
  name: string
  traverseOnly?: boolean
}

export interface SpaceUsage {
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

export interface GlobalStorageUsage {
  totalSpaces: number
  logicalUsedBytes: number
  trashUsedBytes: number
  historyUsedBytes: number
  uniquePhysicalBytes: number
  blobCount: number
  globalQuotaBytes: number
  warningPercent: number
  usagePercent: number
  warningTriggered: boolean
  deduplicationRatio: number
}

export interface DepartmentStorageUsage {
  teamId: string
  slug: string
  name: string
  kind: string
  parentTeamId?: string
  memberCount: number
  spaceCount: number
  directLogicalBytes: number
  directTrashBytes: number
  directHistoryBytes: number
  directUniquePhysicalBytes: number
  subtreeLogicalBytes: number
  subtreeTrashBytes: number
  subtreeHistoryBytes: number
  subtreeUniquePhysicalBytes: number
}

export interface StorageGCStats {
  readyBlobCount: number
  readyBytes: number
  pendingGcCount: number
  pendingGcBytes: number
  oldestPendingAt?: string | null
  gcGraceHours: number
  gcSweepIntervalHours: number
}

export interface SpaceNode {
  nodeId: string
  spaceId: string
  parentId?: string
  ancestorIds: string[]
  name: string
  kind: 'folder' | 'file'
  currentVersionNo?: number
  sizeBytes?: number
  mimeType?: string
  traverseOnly: boolean
  effectiveCapabilities: Capability[]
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

export type ACLPrincipalKind = 'user' | 'team' | 'role' | 'all_users'
export type ACLTeamRoleScope = 'any' | 'manager_and_above' | 'owner_only'

export interface ACLRule {
  ruleId: string
  spaceId: string
  spaceName?: string
  targetKind: string
  targetId: string
  principalKind: string
  principalId?: string
  principalName?: string
  principalSubtitle?: string
  principalAvatar?: string
  includeSubteams?: boolean
  teamRoleScope?: ACLTeamRoleScope | string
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

export interface ACLRuleMatch {
  ruleId: string
  targetKind: string
  targetId: string
  principalKind: string
  principalId?: string
  principalName?: string
  principalSubtitle?: string
  includeSubteams?: boolean
  teamRoleScope?: ACLTeamRoleScope | string
  effect: 'allow' | 'deny'
  capabilities: Capability[]
  presetKey?: string
  inheritToChildren: boolean
  blockedByNodeId?: string
}

export interface ACLOrgCeilingHit {
  teamId: string
  teamName: string
  pattern: string
  capabilities: Capability[]
}

export interface RoleACLSummary {
  roleName: string
  rules: ACLRule[]
  spaceIds: string[]
}

export interface RbacRoleImpact {
  roleId: string
  roleName: string
  assignedUsers: number
  teamBindings: number
  childRoles: string[]
  domainImpacts: Array<{
    domain: string
    counts: Record<string, number>
    blocks: string[]
  }>
}

export interface NodeACLPolicy {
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

export interface DLPStatus {
  clientIp: string
  downloadIpAllowed: boolean
  syncIpAllowed: boolean
  requireStepUpOnAclChange: boolean
  requireStepUpOnSensitiveDownload: boolean
  stepUpTtlMinutes: number
  activeGrants: Array<{
    scope: string
    targetId: string
    method: string
    expiresAt: string
  }>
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
  matchedAllowRules: ACLRuleMatch[]
  matchedDenyRules: ACLRuleMatch[]
  blockedAncestorRules: ACLRuleMatch[]
  blockedByOrgCeilings?: ACLOrgCeilingHit[]
}

export interface UserACLAudit {
  accountId: string
  accessibleSpaceIds: string[]
  directRules: ACLRule[]
}

export interface SyncClientCursor {
  lastRevision: number
  headRevision?: number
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
  deviceKind?: string
  platform: string
  osVersion?: string
  arch?: string
  appVersion: string
  rootPathHint?: string
  fsCapabilities?: string[]
  spaceIds: string[]
  spaceNames?: Record<string, string>
  cursors?: Record<string, SyncClientCursor>
  lastIp?: string
  lastSeenAt: number
  createdAt: number
  revokedAt?: number | null
  remoteWipePending?: boolean
  remoteWipeRequestedAt?: number | null
}

export type RbacScopeKind = 'global' | 'team' | 'managed_teams' | 'subordinates'

export interface RbacRole {
  roleId: string
  name: string
  category?: string
  color?: string
  description?: string
  permissions: string[]
  effectivePermissions?: string[]
  parentRoleIds?: string[]
  assignedUserCount?: number
  assignedTeamCount?: number
  createdAt: string
  updatedAt: string
}

export interface RbacRoleTemplate {
  key: string
  name: string
  category: string
  permissions: string[]
}

export interface UserRoleAssignmentInput {
  roleName: string
  scopeKind?: RbacScopeKind
  scopeTeamId?: string
  expiresAt?: string | null
  note?: string
}

export interface UserRoleAssignment {
  roleId: string
  roleName: string
  scopeKind: RbacScopeKind
  scopeTeamId?: string
  expiresAt?: string | null
  note?: string
  grantedBy?: string
  updatedAt?: string
}

export interface UserRolesDetail {
  accountId: string
  uid: number
  email?: string
  roleNames: string[]
  inheritedRoles?: string[]
  effectiveRoles?: string[]
  assignments?: UserRoleAssignment[]
  roles: RbacRole[]
}

export interface TeamRoleBinding {
  bindingId: string
  teamId: string
  teamName?: string
  roleId: string
  roleName: string
  includeSubteams: boolean
  memberRoles: string[]
  scopeKind: RbacScopeKind
  scopeTeamId?: string
  expiresAt?: string | null
  note?: string
  createdBy?: string
  createdAt: string
  updatedAt: string
  inherited?: boolean
}

export interface TeamEffectiveRoles {
  teamId: string
  teamName?: string
  directBindings: TeamRoleBinding[]
  inheritedBindings: TeamRoleBinding[]
  roleBoundProtected: boolean
}

export interface RoleUserAssignee {
  accountId: string
  uid: number
  email: string
  scopeKind: RbacScopeKind
  scopeTeamId?: string
  expiresAt?: string | null
  note?: string
  updatedAt?: string
}

export interface RoleAssignments {
  roleId: string
  roleName: string
  users: RoleUserAssignee[]
  usersTotal: number
  teamBindings: TeamRoleBinding[]
  teamsTotal: number
}

export interface RbacPermissionSource {
  sourceKind: 'direct' | 'team' | 'role_inherit' | 'builtin' | string
  roleName: string
  viaRoleName?: string
  teamId?: string
  teamName?: string
  bindingId?: string
  scopeKind?: RbacScopeKind | string
  scopeTeamId?: string
  expiresAt?: string | null
}

export interface RbacExplainResult {
  accountId: string
  uid: number
  email?: string
  isSuperAdmin: boolean
  directRoles: Array<{
    roleId: string
    roleName: string
    scopeKind: RbacScopeKind | string
    scopeTeamId?: string
    expiresAt?: string | null
    note?: string
  }>
  inheritedTeamRoles: Array<{
    bindingId: string
    teamId: string
    teamName?: string
    roleId: string
    roleName: string
    includeSubteams: boolean
    memberRoles: string[]
    scopeKind: RbacScopeKind | string
    scopeTeamId?: string
    expiresAt?: string | null
    note?: string
  }>
  inheritedRoleChain: Array<{
    childRoleName: string
    parentRoleName: string
  }>
  effectiveRoleNames: string[]
  effectivePermissions: Array<{
    code: string
    sources: RbacPermissionSource[]
  }>
  deniedByOrgCeiling: Array<{
    teamId: string
    teamName?: string
    pattern: string
    permission: string
  }>
  expiredGrants: Array<{
    sourceKind: string
    roleName: string
    teamId?: string
    teamName?: string
    expiresAt?: string
  }>
  sodConflicts: Array<{
    roleA: string
    roleB: string
  }>
  targetPermission?: string
  targetAllowed?: boolean
  targetSources?: RbacPermissionSource[]
  targetDeniedBy?: Array<{
    teamId: string
    teamName?: string
    pattern: string
    permission: string
  }>
}

export interface RbacPermission {
  permissionId: string
  code: string
  category?: string
  color?: string
  description?: string
  assigned: boolean
  createdAt: string
  updatedAt: string
}

export interface AuditFact {
  id: string
  correlationId: string
  action: string
  actor: string
  object: string
  outcome: string
  occurredAt: string
  chainStream?: string
  chainSeq?: number
  prevHash?: string
  entryHash?: string
  hashVersion?: number
  category?: string
  actorDisplay?: string
  objectDisplay?: string
  clientIp?: string
  userAgent?: string
  sessionId?: string
  summary?: string
  details?: string
}

export interface AuditChainAnomaly {
  seq: number
  factId: string
  kind: string
  expected?: string
  actual?: string
  message: string
}

export interface AuditChainVerifyResult {
  stream: string
  valid: boolean
  checkedCount: number
  firstSeq: number
  lastSeq: number
  lastHash?: string
  anchorSeq?: number
  anchorHash?: string
  anomalies: AuditChainAnomaly[]
}

export type AuditSIEMSinkKind = 'syslog_rfc5424' | 'cef' | 'webhook' | 's3_archive'

export interface AuditSIEMSink {
  sinkId: string
  name: string
  kind: AuditSIEMSinkKind
  enabled: boolean
  endpoint?: string
  protocol?: 'tcp' | 'udp' | 'tcp+tls' | string
  tlsSkipVerify?: boolean
  authHeaderName?: string
  hasSecret: boolean
  bucketPrefix?: string
  actionPrefixes: string[]
  lastSeq: number
  deliveredTotal: number
  failedTotal: number
  lastDeliveredAt?: string | null
  lastError?: string
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface CreateAuditSIEMSinkInput {
  name: string
  kind: AuditSIEMSinkKind
  enabled?: boolean
  endpoint?: string
  protocol?: string
  tlsSkipVerify?: boolean
  authHeaderName?: string
  secret?: string
  bucketPrefix?: string
  actionPrefixes?: string[]
}

export interface UpdateAuditSIEMSinkInput {
  name?: string
  enabled?: boolean
  endpoint?: string
  protocol?: string
  tlsSkipVerify?: boolean
  authHeaderName?: string
  secret?: string
  clearSecret?: boolean
  bucketPrefix?: string
  actionPrefixes?: string[]
  hasActionPrefixes?: boolean
}

export interface AuditSIEMDLQEntry {
  dlqId: string
  sinkId: string
  fromSeq: number
  toSeq: number
  eventCount: number
  lastError: string
  attempts: number
  createdAt: string
  updatedAt: string
}

export interface RuntimeConfigFieldSchema {
  key: string
  type: string
  default?: unknown
  enum?: string[]
  min?: number
  max?: number
  required?: boolean
  sensitive?: boolean
  hotReload: boolean
  descriptionKey?: string
}

export interface RuntimeConfigSchema {
  namespace: string
  owner: string
  fields: RuntimeConfigFieldSchema[]
}

export interface RuntimeConfigNamespaceView {
  namespace: string
  version: number
  values: Record<string, unknown>
  defaults: Record<string, unknown>
  schema: RuntimeConfigSchema
  updatedBy?: string
  changeNote?: string
  updatedAt?: string
}

export interface RuntimeConfigRevision {
  namespace: string
  version: number
  values: Record<string, unknown>
  actorAccountId?: string
  changeNote?: string
  action: string
  restoredFrom?: number
  createdAt: string
}

export interface FeatureFlag {
  key: string
  description?: string
  enabled: boolean
  killSwitch: boolean
  rolloutPercent: number
  allowRoles?: string[]
  denyRoles?: string[]
  allowUids?: number[]
  denyUids?: number[]
  variant?: string
  version: number
  updatedAt: string
}

export interface SystemUpdateStatus {
  mode: string
  activeVersion: string
  activeMinRollback?: string
  previousVersion?: string
  phase: string
  pendingVersion?: string
  pendingOperationId?: string
  lastTransitionAt?: string
  lastRolledBackFrom?: string
  lastFailureReason?: string
  cachedVersions: string[]
  stamp?: {
    version: string
    channel: string
    os: string
    arch: string
    goVersion: string
  }
}

export interface SystemUpdateSource {
  mode: 'default' | 'custom' | 'disabled' | string
  effectiveUrl?: string
  customFeedUrl?: string
  channel: string
  authMode: 'none' | 'bearer' | 'secret_ref' | string
  secretResource?: string
  hasCredentials: boolean
  trustedKeyIds: string[]
  lastSequence: number
  updatedAt?: string
}

export interface SaveSystemUpdateSourceInput {
  mode: 'default' | 'custom' | 'disabled'
  customFeedUrl?: string
  channel: string
  authMode: 'none' | 'bearer' | 'secret_ref'
  bearerToken?: string
  secretResource?: string
}

export interface VerifySystemUpdateSourceResult {
  channel: string
  sequence: number
  latestVersion: string
  matchedKeyId: string
  targetPlatform: string
  targetPresent: boolean
  releaseCount: number
}

export interface SystemUpdateCandidate {
  version: string
  publishedAt: string
  action: 'upgrade' | 'rollback' | 'current' | string
  allowed: boolean
  blockReason?: string
  minUpgradeFrom?: string
  minRollbackVersion?: string
  migrationNotice?: string
  releaseNote?: string
  targetAvailable: boolean
  locallyCached: boolean
}

export interface SystemUpdateCheckResult {
  channel: string
  sequence: number
  latestVersion: string
  activeVersion: string
  targetPlatform: string
  releases: SystemUpdateCandidate[]
}

export interface SystemUpdateStageResult {
  version: string
  channel: string
  targetPlatform: string
  archiveSha256: string
  archiveBytes: number
  binaryCount: number
}

export interface SystemUpdateOperation {
  operationId: string
  action: string
  fromVersion: string
  targetVersion: string
  status: string
  failureReason?: string
  actorAccountId: string
  createdAt: string
  completedAt?: string
}

export interface AdminSecretPayload {
  resource: string
  values: Record<string, unknown>
}

export interface SecretResourceStatus {
  resource: string
  bound: boolean
  rotationEnabled: boolean
  lastRotatedAt?: string | null
  nextRotationAt?: string | null
  lastChangedAt?: string | null
  createdAt?: string | null
  versionCount: number
  currentVersion?: string
  status: string
  error?: string
}

export interface SecretsEncryptionStatus {
  enabled: boolean
  activeKeyId?: string
  keyCount: number
  source: string
  rotators: string[]
}

export interface AdminSecretsOverview {
  configured: boolean
  provider: string
  resources: SecretResourceStatus[]
  localSigningSecret: {
    configured: boolean
    source: string
  }
  encryption?: SecretsEncryptionStatus
}

export interface EnvelopeRotationTargetResult {
  target: string
  scanned: number
  rotated: number
  failed: number
  error?: string
}

export interface RotateEnvelopesResult {
  activeKeyId: string
  totalScanned: number
  totalRotated: number
  totalFailed: number
  results: EnvelopeRotationTargetResult[]
}

export interface AdminInvitationItem {
  invitationId?: string
  code: string
  status: 'available' | 'used' | 'disabled' | string
  creatorUid?: number
  creatorAccountId?: string
  note?: string
  disabled: boolean
  createdAt?: string
  assigneeUid?: number | null
  assigneeAccountId?: string
  usedAt?: string
}

export interface JobScheduleRecord {
  scheduleId: string
  queue: string
  kind: string
  intervalMs: number
  cronExpr?: string
  lastRunAt?: string | null
  nextRunAt: string
  lastJobId?: string
  updatedAt: string
}

export interface AdminJobRecord {
  id: string
  queue: string
  kind: string
  dedupeKey?: string
  state: 'pending' | 'running' | 'succeeded' | 'failed' | 'manual' | 'canceled' | string
  attempts: number
  maxAttempts: number
  progressPct: number
  stage?: string
  lastError?: string
  result?: Record<string, unknown>
  runAt: string
  createdAt: string
  updatedAt: string
  finishedAt?: string | null
}

export interface ClusterNodeRecord {
  nodeId: string
  role: string
  hostname: string
  pid: number
  goVersion: string
  os: string
  arch: string
  status: 'online' | 'stale' | 'offline' | string
  startedAt: string
  lastHeartbeatAt: string
}

export interface ClusterNodesOverview {
  onlineCount: number
  staleCount: number
  offlineCount: number
  totalCount: number
  staleThresholdSeconds: number
  heartbeatIntervalSeconds: number
  nodes: ClusterNodeRecord[]
}

export interface ClusterProbeStatus {
  id: string
  owner: string
  ok: boolean
  latencyMs: number
  error?: string
}

export interface ClusterHealthOverview {
  live: boolean
  ready: boolean
  checkedAt: string
  probes: ClusterProbeStatus[]
}

export interface MaintenanceTargetDescriptor {
  id: string
  version: number
  explicit?: boolean
}

export interface MaintenanceCheckpointSummary {
  id: string
  version: number
  status: string
  checked: number
  pending: number
  changed: number
  invalid: number
  leaseUntil?: string | null
}

export interface MaintenanceTargetsCatalog {
  inspections: MaintenanceTargetDescriptor[]
  repairs: MaintenanceTargetDescriptor[]
  retentions: MaintenanceTargetDescriptor[]
  checkpoints: MaintenanceCheckpointSummary[]
}

export interface MaintenanceReportRecord {
  reportId: string
  mode: 'inspect' | 'plan' | 'apply' | 'verify' | 'retention' | string
  source: 'cli' | 'console' | string
  target?: string
  actorAccountId?: string
  failure?: string
  durationMs: number
  inspections?: { id: string; class: string; field?: string; type?: string; count: number }[]
  asOf?: string | null
  retention?: { owner: string; view: string; class: string; count: number }[]
  repairs?: { id: string; version: number; state: string; checked: number; pending: number; changed: number; invalid: number }[]
  createdAt: string
}

export interface RedactedInfrastructureConfig {
  version: number
  configuredAt?: string
  configPath: string
  envOverrides: string[]
  database: {
    mode: 'embedded' | 'mongodb' | 'postgres' | string
    embeddedPath?: string
    uri?: string
    name?: string
    username?: string
    hasPassword: boolean
    hasTls: boolean
  }
  cache: {
    mode: 'memory' | 'redis' | string
    addr?: string
    db?: number
    keyPrefix?: string
    hasPassword: boolean
  }
  objectStorage: {
    driver: 'local' | 's3' | string
    localRoot?: string
    endpoint?: string
    bucket?: string
    region?: string
    accessKeyId?: string
    hasSecretAccessKey: boolean
    pathStyle?: boolean
    publicBaseUrl?: string
  }
}

// --- Auth & Bootstrap ---
export const getBootstrapStatus = () =>
  apiRequest<{ bootstrapped: boolean }>({
    method: 'GET',
    url: '/api/v1/auth/bootstrap/status',
  })

export const getMyPermissions = () =>
  apiRequest<MyEffectivePermissions>({
    method: 'GET',
    url: '/api/v1/me/permissions',
  })

export const getSessionStatus = () =>
  apiRequest<{ authenticated: boolean; accountId?: string; uid?: number }>({
    method: 'GET',
    url: '/api/v1/auth/session',
  })

export const getMe = () =>
  apiRequest<{ profile: UserProfile; settings: Record<string, unknown> }>({
    method: 'GET',
    url: '/api/v1/me',
  })

export const bootstrapAdmin = (body: {
  email: string
  password: string
  username: string
  nickname?: string
}) =>
  apiRequest<{ accountId: string; uid: number; sessionId: string }>({
    method: 'POST',
    url: '/api/v1/auth/bootstrap',
    data: body,
  })

export const login = (body: {
  email?: string
  identifier?: string
  password: string
  totpCode?: string
  verificationCode?: string
}) =>
  apiRequest<{ accountId: string; uid: number; sessionId: string }>({
    method: 'POST',
    url: '/api/v1/auth/login',
    data: body,
  })

export const logout = () =>
  apiRequest<void>({
    method: 'POST',
    url: '/api/v1/auth/logout',
  })

// --- Probes ---
export const checkHealthz = () =>
  apiRequest<Record<string, unknown>>({ method: 'GET', url: '/healthz' })

export const checkReadyz = () =>
  apiRequest<Record<string, unknown>>({ method: 'GET', url: '/readyz' })

// --- Employees ---
export type AdminUserStatusFilter =
  | ''
  | 'all'
  | 'active'
  | 'banned'
  | 'muted'
  | 'locked'
  | 'mfa_enabled'
  | 'mfa_disabled'
  | 'memorialized'
  | 'deactivating'
  | 'soft_deleted'
  | 'anonymized'

export type AdminUserSortBy =
  | 'uid'
  | 'createdAt'
  | 'username'
  | 'deletedAt'
  | 'scheduledPurgeAt'

export async function listAdminUsers(params?: {
  q?: string
  status?: AdminUserStatusFilter
  teamId?: string
  includeSubteams?: boolean
  role?: string
  department?: string
  online?: boolean
  sortBy?: AdminUserSortBy
  sortOrder?: 'asc' | 'desc'
  createdAfter?: string
  createdBefore?: string
  page?: number
  pageSize?: number
}): Promise<{ items: UserProfile[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<UserProfile[] | { items?: UserProfile[] }>({
    method: 'GET',
    url: '/api/v1/admin/users',
    params: {
      q: params?.q || undefined,
      status: params?.status || undefined,
      teamId: params?.teamId || undefined,
      includeSubteams: params?.teamId ? (params?.includeSubteams ?? true) : undefined,
      role: params?.role || undefined,
      department: params?.department || undefined,
      online: params?.online ? 'true' : undefined,
      sortBy: params?.sortBy || undefined,
      sortOrder: params?.sortOrder || undefined,
      createdAfter: params?.createdAfter || undefined,
      createdBefore: params?.createdBefore || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const getAdminOnlinePresence = () =>
  apiRequest<OnlinePresenceResponse>({
    method: 'GET',
    url: openapiPath('/api/v1/admin/presence/online'),
  })

export const getAdminUser = (uid: number) =>
  apiRequest<UserProfile>({
    method: 'GET',
    url: `/api/v1/admin/users/${uid}`,
  })

export const adminUnlockUser = (uid: number) =>
  apiRequest<unknown>({
    method: 'POST',
    url: `/api/v1/admin/users/${uid}/unlock`,
  })

export async function adminResetUserPassword(
  uid: number,
  body: { newPassword: string; revokeSessions?: boolean; mustChangePassword?: boolean },
): Promise<{ uid: number; revokedSessions: boolean; mustChangePassword: boolean }> {
  const res = await apiRequest<{
    uid: number
    revokedSessions?: boolean
    sessionsRevoked?: boolean
    mustChangePassword?: boolean
  }>({
    method: 'POST',
    url: `/api/v1/admin/users/${uid}/password-reset`,
    data: body,
  })
  return {
    uid: res.uid,
    revokedSessions: Boolean(res.revokedSessions ?? res.sessionsRevoked),
    mustChangePassword: Boolean(res.mustChangePassword),
  }
}

export const adminChangeUserEmail = (
  uid: number,
  bearerToken: string,
  body: { email: string; revokeSessions?: boolean; reason?: string },
) =>
  apiRequest<{ accountId: string; uid: number; email: string; sessionsRevoked: boolean }>({
    method: 'PATCH',
    url: `/api/v1/admin/users/${uid}/email`,
    data: body,
    headers: { Authorization: `Bearer ${bearerToken}` },
  })

export const completeForcedPasswordChange = (body: { changeToken: string; newPassword: string }) =>
  apiRequest<{ updated: boolean }>({
    method: 'POST',
    url: '/api/v1/auth/password-change-required',
    data: body,
  })

interface RawUserSessionDTO extends Partial<UserSessionInfo> {
  maskedIp?: string
  lastSeenAt?: string
  geoCountry?: string
  geoCity?: string
}

export async function adminListUserSessions(uid: number): Promise<UserSessionInfo[]> {
  const data = await apiRequest<RawUserSessionDTO[] | { items?: RawUserSessionDTO[] }>({
    method: 'GET',
    url: `/api/v1/admin/users/${uid}/sessions`,
  })
  return unwrapList(data).map((item) => ({
    sessionId: item.sessionId ?? '',
    userAgent: item.userAgent,
    deviceType: item.deviceType,
    ip: item.ip ?? item.maskedIp,
    country: item.country ?? item.geoCountry,
    city: item.city ?? item.geoCity,
    trusted: item.trusted,
    createdAt: item.createdAt ?? '',
    lastUsedAt: item.lastUsedAt ?? item.lastSeenAt ?? item.createdAt ?? '',
    expiresAt: item.expiresAt ?? '',
  }))
}

export const adminLogoutAllUserSessions = (uid: number) =>
  apiRequest<{ uid: number; revokedAll: boolean }>({
    method: 'POST',
    url: `/api/v1/admin/users/${uid}/logout-all`,
  })

interface RawUserPATDTO extends Partial<UserPATInfo> {
  id?: string
  tokenPrefix?: string
}

export async function adminListUserTokens(accountId: string): Promise<UserPATInfo[]> {
  const data = await apiRequest<RawUserPATDTO[] | { items?: RawUserPATDTO[] }>({
    method: 'GET',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/tokens`,
  })
  return unwrapList(data).map((item) => ({
    tokenId: item.tokenId ?? item.id ?? '',
    name: item.name ?? '',
    prefix: item.prefix ?? item.tokenPrefix ?? '',
    scopes: item.scopes ?? [],
    expiresAt: item.expiresAt ?? null,
    lastUsedAt: item.lastUsedAt ?? null,
    revokedAt: item.revokedAt ?? null,
    createdAt: item.createdAt ?? '',
  }))
}

export const adminRevokeUserToken = (accountId: string, tokenId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/tokens/${encodeURIComponent(tokenId)}`,
  })

export const adminRevokeAllUserTokens = (accountId: string) =>
  apiRequest<{ accountId: string; revokedCount: number }>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/tokens`,
  })

export const adminCreateUser = (body: {
  email: string
  password: string
  username: string
  nickname?: string
  roles?: string[]
  teamIds?: string[]
  teamRole?: 'member' | 'manager' | 'owner'
  department?: string
  jobTitle?: string
  mustChangePassword?: boolean
}) =>
  apiRequest<{
    accountId: string
    uid: number
    email: string
    username: string
    roles: string[]
    teamIds?: string[]
    createdAt?: string
  }>({
    method: 'POST',
    url: '/api/v1/admin/users',
    data: body,
  })

interface SoftDeleteRecord {
  accountId: string
  uid: number
  lifecycleState: string
  deletedAt?: string | null
  deletedBy?: string
  deleteReason?: string
  scheduledPurgeAt?: string | null
}

interface HardDeleteResult {
  accountId: string
  uid: number
  purged: boolean
}

export const softDeleteUser = (uid: number, body?: { reason?: string }) =>
  apiRequest<SoftDeleteRecord>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${uid}`,
    data: body ?? {},
  })

export const restoreUser = (uid: number) =>
  apiRequest<SoftDeleteRecord>({
    method: 'POST',
    url: `/api/v1/admin/users/${uid}/restore`,
  })

export const purgeUser = (
  uid: number,
  bearerToken: string,
  body: { confirmUsername: string; reason?: string },
) =>
  apiRequest<HardDeleteResult>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${uid}/purge`,
    data: body,
    headers: {
      Authorization: `Bearer ${bearerToken}`,
    },
  })

export const bulkSoftDeleteUsers = (body: { uids: number[]; reason?: string }) =>
  apiRequest<BulkUserOpResult>({
    method: 'POST',
    url: '/api/v1/admin/users/bulk-soft-delete',
    data: body,
  })

export const bulkRestoreUsers = (uids: number[]) =>
  apiRequest<BulkUserOpResult>({
    method: 'POST',
    url: '/api/v1/admin/users/bulk-restore',
    data: { uids },
  })

export const bulkPurgeUsers = (
  bearerToken: string,
  body: { uids: number[]; reason?: string; confirmPhrase: string },
) =>
  apiRequest<BulkUserOpResult>({
    method: 'POST',
    url: '/api/v1/admin/users/bulk-purge',
    data: body,
    headers: { Authorization: `Bearer ${bearerToken}` },
  })

export interface RecycleBinSummary {
  totalSoftDeleted: number
  expiredReadyToPurge: number
  expiringWithin7Days: number
  retentionDays: number
  autoPurgeEnabled: boolean
  allowAdminHardDelete: boolean
  requireSoftDeleteBeforeHardDelete: boolean
  batchPurgeMaxUsers: number
}

export const getRecycleBinSummary = () =>
  apiRequest<RecycleBinSummary>({
    method: 'GET',
    url: '/api/v1/admin/users/recycle-bin/summary',
  })

export interface PurgeExpiredRecycleBinResult {
  purgedUids: number[]
  skippedLegalHoldUids: number[]
  failed: BulkUserOpFailure[]
  remainingExpired: number
}

export const purgeExpiredRecycleBin = (
  bearerToken: string,
  body: { reason?: string; confirmPhrase: string },
) =>
  apiRequest<PurgeExpiredRecycleBinResult>({
    method: 'POST',
    url: '/api/v1/admin/users/recycle-bin/purge-expired',
    data: body,
    headers: { Authorization: `Bearer ${bearerToken}` },
  })

export interface AccountDeleteImpact {
  accountId: string
  uid: number
  email: string
  username?: string
  lifecycleState: string
  isSuperAdmin: boolean
  isLastSuperAdmin: boolean
  legalHoldActive: boolean
  legalHoldReason?: string
  activeSessions: number
  domainCounts: Record<string, Record<string, number>>
  blocks: string[]
}

export interface BulkDeleteImpactSummary {
  totalAccounts: number
  legalHoldCount: number
  lastSuperAdminCount: number
  memorializedCount: number
  activeSessions: number
  ownedSpaces: number
  ownedNodes: number
  activeShares: number
  teamMemberships: number
  activePats: number
  syncClients: number
  activeLocks: number
  items: AccountDeleteImpact[]
}

export const getUserDeleteImpact = (uid: number) =>
  apiRequest<AccountDeleteImpact>({
    method: 'GET',
    url: `/api/v1/admin/users/${uid}/delete-impact`,
  })

export const getBulkDeleteImpact = (uids: number[]) =>
  apiRequest<BulkDeleteImpactSummary>({
    method: 'POST',
    url: '/api/v1/admin/users/delete-impact',
    data: { uids },
  })

export interface BulkUsersTeamsResult {
  succeededAccountIds: string[]
  failed: { accountId: string; code: string; message: string }[]
}

export const bulkMutateUsersTeams = (body: {
  accountIds: string[]
  teamIds: string[]
  mode: 'add' | 'remove' | 'replace'
  role?: 'member' | 'manager' | 'owner'
}) =>
  apiRequest<BulkUsersTeamsResult>({
    method: 'POST',
    url: '/api/v1/admin/teams/users/bulk',
    data: body,
  })

export const transferSpaceOwner = (
  spaceId: string,
  body: { targetAccountId: string; keepPreviousAs?: 'editor' | 'viewer' | 'none' },
) =>
  apiRequest<{
    spaceId: string
    previousOwnerId: string
    newOwnerId: string
    keepPreviousAs: string
    transferredSpaceName: string
  }>({
    method: 'POST',
    url: `/api/v1/admin/spaces/${encodeURIComponent(spaceId)}/transfer-owner`,
    data: body,
  })

export const transferUserSpaceAssets = (
  accountId: string,
  body: {
    targetAccountId: string
    keepPreviousAs?: 'editor' | 'viewer' | 'none'
    includeNodes?: boolean
    scope?: 'all' | 'independent_only'
  },
) =>
  apiRequest<{
    fromAccountId: string
    targetAccountId: string
    transferredSpaces: number
    transferredNodes: number
    spaceIds: string[]
  }>({
    method: 'POST',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/transfer-assets`,
    data: body,
  })

export const adminPatchUserProfile = (
  uid: number,
  body: Partial<Pick<UserProfile, 'username' | 'nickname' | 'jobTitle' | 'department' | 'signature'>>,
) =>
  apiRequest<UserProfile>({
    method: 'PATCH',
    url: `/api/v1/admin/users/${uid}/profile`,
    data: body,
  })

export const setUserRestriction = (
  uid: number,
  body: { state: 'banned' | 'muted'; reason?: string; durationSeconds?: number },
) =>
  apiRequest<unknown>({
    method: 'PUT',
    url: `/api/v1/admin/users/${uid}/restriction`,
    data: body,
  })

export const clearUserRestriction = (uid: number) =>
  apiRequest<unknown>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${uid}/restriction`,
  })

export const getUserRoles = (uid: number) =>
  apiRequest<UserRolesDetail>({
    method: 'GET',
    url: `/api/v1/admin/users/${uid}/roles`,
  })

export const setUserRoles = (
  uid: number,
  roles: string[],
  options?: { assignments?: UserRoleAssignmentInput[]; bearerToken?: string },
) =>
  apiRequest<unknown>({
    method: 'PUT',
    url: `/api/v1/admin/users/${uid}/roles`,
    bearerToken: options?.bearerToken || undefined,
    data: options?.assignments ? { assignments: options.assignments } : { roles },
  })

export const explainUserRbac = (uid: number, permission?: string) =>
  apiRequest<RbacExplainResult>({
    method: 'GET',
    url: `/api/v1/admin/users/${uid}/rbac-effective`,
    params: { permission: permission?.trim() || undefined },
  })

interface BulkUserOpFailure {
  uid: number
  code: string
  message: string
}

export interface BulkUserOpResult {
  succeededUids: number[]
  failed: BulkUserOpFailure[]
}

export const bulkRestrictUsers = (body: {
  uids: number[]
  action: 'ban' | 'unban' | 'mute' | 'unmute'
  reason?: string
  expiresAt?: string
}) =>
  apiRequest<BulkUserOpResult>({
    method: 'POST',
    url: '/api/v1/admin/users/bulk-restriction',
    data: body,
  })

export const bulkUnlockUsers = (uids: number[]) =>
  apiRequest<BulkUserOpResult>({
    method: 'POST',
    url: '/api/v1/admin/users/bulk-unlock',
    data: { uids },
  })

export const bulkAssignUserRoles = (body: {
  uids: number[]
  roleIds: string[]
  mode?: 'add' | 'remove' | 'replace'
}) =>
  apiRequest<BulkUserOpResult>({
    method: 'POST',
    url: '/api/v1/admin/rbac/users/bulk-roles',
    data: body,
  })

export async function exportAdminUsersCsv(
  bearerToken: string,
  params?: {
    status?: string
    q?: string
    teamId?: string
    includeSubteams?: boolean
    role?: string
    department?: string
    createdAfter?: string
    createdBefore?: string
  },
): Promise<{ blob: Blob; filename: string; sha256: string; count: number }> {
  try {
    const res = await http.request<Blob>({
      method: 'GET',
      url: '/api/v1/admin/users/export',
      params: {
        status: params?.status || undefined,
        q: params?.q || undefined,
        teamId: params?.teamId || undefined,
        includeSubteams: params?.includeSubteams ? 'true' : undefined,
        role: params?.role || undefined,
        department: params?.department || undefined,
        createdAfter: params?.createdAfter || undefined,
        createdBefore: params?.createdBefore || undefined,
      },
      responseType: 'blob',
      headers: {
        Authorization: `Bearer ${bearerToken}`,
        Accept: 'text/csv, */*',
      },
    })
    const disp = String(res.headers['content-disposition'] || '')
    const match = disp.match(/filename="?([^";]+)"?/i)
    const filename = match?.[1] || 'kanri-users.csv'
    const sha256 = String(res.headers['x-export-sha256'] || '')
    const count = Number(res.headers['x-export-count'] || 0)
    return { blob: res.data, filename, sha256, count }
  } catch (err) {
    throw parseAdminError(err)
  }
}

// --- Teams ---
export async function listTeams(params?: { page?: number; pageSize?: number }): Promise<Team[]> {
  const data = await apiRequest<Team[] | { items?: Team[] }>({
    method: 'GET',
    url: '/api/v1/teams',
    params: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 100 },
  })
  return unwrapList(data)
}

export async function listTeamsPaged(params?: {
  q?: string
  kind?: TeamKind
  parentTeamId?: string
  page?: number
  pageSize?: number
}): Promise<{ items: Team[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<Team[] | { items?: Team[] }>({
    method: 'GET',
    url: '/api/v1/teams',
    params: {
      q: params?.q || undefined,
      kind: params?.kind || undefined,
      parentTeamId: params?.parentTeamId || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const createTeam = (body: {
  slug: string
  name: string
  description?: string
  kind: TeamKind
  parentTeamId?: string
  leadAccountId?: string
  deniedRbacPermissions?: string[]
}) =>
  apiRequest<Team>({
    method: 'POST',
    url: '/api/v1/admin/teams',
    data: body,
  })

export const updateTeam = (
  teamId: string,
  body: {
    slug?: string
    name?: string
    description?: string
    kind?: TeamKind
    parentTeamId?: string
    leadAccountId?: string
    deniedRbacPermissions?: string[]
  },
) =>
  apiRequest<Team>({
    method: 'PATCH',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}`,
    data: body,
  })

export const getTeamDeleteImpact = (teamId: string) =>
  apiRequest<TeamDeleteImpact>({
    method: 'GET',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}/delete-impact`,
  })

export const getTeamACLSummary = (teamId: string) =>
  apiRequest<TeamACLSummary>({
    method: 'GET',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}/acl-summary`,
  })

export const getUserReportingLine = (accountId: string) =>
  apiRequest<ReportingLine>({
    method: 'GET',
    url: openapiPath('/api/v1/admin/org/reporting-lines/{accountId}', { accountId }),
  })

export const setUserReportingLine = (
  accountId: string,
  body: { managerAccountId?: string; primaryTeamId?: string },
) =>
  apiRequest<ReportingLine>({
    method: 'PUT',
    url: openapiPath('/api/v1/admin/org/reporting-lines/{accountId}', { accountId }),
    data: body,
  })

export const listUserSubordinates = async (
  accountId: string,
  _directOnly = false,
): Promise<SubordinateItem[]> => {
  void _directOnly
  const line = await getUserReportingLine(accountId)
  return Array.isArray(line?.directReports) ? line.directReports : []
}

export const transferDirectReports = (accountId: string, toManagerAccountId: string) =>
  apiRequest<{ fromManagerAccountId: string; toManagerAccountId: string; transferredCount: number }>({
    method: 'POST',
    url: openapiPath('/api/v1/admin/org/reporting-lines/{accountId}/transfer-reports', { accountId }),
    data: { toManagerAccountId },
  })

export const batchMutateTeamMembers = (
  teamId: string,
  body: { add?: { accountId: string; role?: string }[]; remove?: string[] },
) =>
  apiRequest<{ teamId: string; added: number; removed: number }>({
    method: 'POST',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}/members/batch`,
    data: body,
  })

type RawUserTeamDTO = Team | { team: Team; role?: string }

export async function adminListUserTeams(accountId: string): Promise<Team[]> {
  const data = await apiRequest<RawUserTeamDTO[] | { items?: RawUserTeamDTO[] }>({
    method: 'GET',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/teams`,
  })
  return unwrapList(data).map((item) =>
    'team' in item && item.team
      ? { ...item.team, memberRole: item.role ?? item.team.memberRole }
      : (item as Team),
  )
}

export const adminRemoveAllUserTeams = (accountId: string) =>
  apiRequest<{ accountId: string; removedCount: number }>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/teams`,
  })

export const deleteTeam = (teamId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}`,
  })

export async function listTeamMembersPaged(
  teamId: string,
  params?: { q?: string; includeSubteams?: boolean; page?: number; pageSize?: number },
): Promise<{ items: TeamMember[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<TeamMember[] | { items?: TeamMember[] }>({
    method: 'GET',
    url: `/api/v1/teams/${encodeURIComponent(teamId)}/members`,
    params: {
      q: params?.q || undefined,
      includeSubteams: params?.includeSubteams ? 'true' : undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const upsertTeamMember = (teamId: string, accountId: string, role = 'member') =>
  apiRequest<TeamMember>({
    method: 'PUT',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(accountId)}`,
    data: { role },
  })

export const removeTeamMember = (teamId: string, accountId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(accountId)}`,
  })

// --- Spaces ---
export interface WatermarkPreview {
  defaultTemplate: string
  variables: string[]
  text: string
}

export const previewSpaceWatermark = (data: { template?: string; spaceName?: string }, signal?: AbortSignal) =>
  apiRequest<WatermarkPreview>({ method: 'POST', url: '/api/v1/admin/spaces/watermark-preview', data, signal })

export async function adminListSpaces(includeArchived = true): Promise<Space[]> {
  const data = await apiRequest<Space[] | { items?: Space[] }>({
    method: 'GET',
    url: '/api/v1/admin/spaces',
    params: { page: 1, pageSize: 100, includeArchived: includeArchived ? 'true' : undefined },
  })
  return unwrapList(data)
}

export const getSpaceById = (spaceId: string) =>
  apiRequest<Space>({
    method: 'GET',
    url: openapiPath('/api/v1/spaces/{spaceId}', { spaceId }),
  })

export const getSpaceGovernanceSummary = () =>
  apiRequest<SpaceGovernanceSummaryStats>({
    method: 'GET',
    url: '/api/v1/admin/spaces/governance-summary',
  })

export async function adminListSpacesPaged(params?: {
  q?: string
  page?: number
  pageSize?: number
  includeArchived?: boolean
  status?: 'all' | 'active' | 'archived'
  ownership?: 'all' | 'department' | 'co_governed' | 'independent'
  health?: 'all' | 'healthy' | 'needs_attention' | 'orphan' | 'warning'
  ownerTeamId?: string
}): Promise<{ items: Space[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<Space[] | { items?: Space[] }>({
    method: 'GET',
    url: '/api/v1/admin/spaces',
    params: {
      q: params?.q || undefined,
      status: params?.status || undefined,
      includeArchived:
        params?.status ? undefined : params?.includeArchived === false ? undefined : 'true',
      ownership: params?.ownership && params.ownership !== 'all' ? params.ownership : undefined,
      health: params?.health && params.health !== 'all' ? params.health : undefined,
      ownerTeamId: params?.ownerTeamId || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const createSpace = (body: {
  slug: string
  name: string
  description?: string
  trashRetentionDays?: number
  maxFileSizeBytes?: number
  watermarkEnabled?: boolean
  watermarkOnDownload?: boolean
  watermarkTemplate?: string
  defaultSensitivityLabelId?: string
  ownerTeamId?: string
  coOwnerTeamIds?: string[]
  ownerTeamMemberPreset?: string
  publicAccessPreset?: string
  sharedTeamGrants?: InitialTeamGrantInput[]
  quotaBytes?: number
  quotaWarningPercent?: number
  blueprintId?: string
}) =>
  apiRequest<Space>({
    method: 'POST',
    url: '/api/v1/admin/spaces',
    data: body,
  })

export const updateSpace = (
  spaceId: string,
  body: {
    name?: string
    description?: string
    trashRetentionDays?: number
    maxFileSizeBytes?: number
    watermarkEnabled?: boolean
    watermarkOnDownload?: boolean
    watermarkTemplate?: string
    defaultSensitivityLabelId?: string | null
    ownerTeamId?: string
    coOwnerTeamIds?: string[]
    syncDepartmentAcl?: 'add_new' | 'replace_old' | 'none'
    ownerTeamMemberPreset?: string
    quotaBytes?: number
    quotaWarningPercent?: number
  },
) =>
  apiRequest<Space>({
    method: 'PATCH',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}`,
    data: body,
  })

// --- Space Blueprints, Global Templates & Property Schemas ---
export type PropertyFieldType = 'text' | 'number' | 'select' | 'date' | 'boolean' | 'user'

export interface PropertyFieldDef {
  key: string
  label: string
  type: PropertyFieldType
  required: boolean
  options?: string[]
  defaultValue?: unknown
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
  defaultTrashRetentionDays: number
  defaultQuotaBytes: number
  defaultWatermarkEnabled: boolean
  defaultWatermarkOnDownload: boolean
  defaultWatermarkTemplate?: string
  folders: string[]
  seedDocs: BlueprintSeedDoc[]
  propertyFields: PropertyFieldDef[]
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface SpaceBlueprintInput {
  name: string
  description?: string
  icon?: string
  defaultTrashRetentionDays?: number
  defaultQuotaBytes?: number
  defaultWatermarkEnabled?: boolean
  defaultWatermarkOnDownload?: boolean
  defaultWatermarkTemplate?: string
  folders?: string[]
  seedDocs?: BlueprintSeedDoc[]
  propertyFields?: PropertyFieldDef[]
}

export interface GlobalDocTemplate {
  templateId: string
  scope: string
  spaceId?: string
  name: string
  description?: string
  category?: string
  defaultFilename?: string
  content: string
  defaultTags?: string[]
  defaultLifecycleStatus?: string
  defaultCustomProperties?: Record<string, unknown>
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface GlobalDocTemplateInput {
  name: string
  description?: string
  category?: string
  defaultFilename?: string
  content: string
  defaultTags?: string[]
  defaultLifecycleStatus?: string
  defaultCustomProperties?: Record<string, unknown>
}

export interface SpacePropertySchema {
  spaceId: string
  fields: PropertyFieldDef[]
  updatedBy?: string
  updatedAt?: string
}

export async function listSpaceBlueprints(): Promise<SpaceBlueprint[]> {
  const data = await apiRequest<SpaceBlueprint[] | { items?: SpaceBlueprint[] }>({
    method: 'GET',
    url: '/api/v1/admin/space-blueprints',
  })
  return unwrapList(data)
}

export const createSpaceBlueprint = (body: SpaceBlueprintInput) =>
  apiRequest<SpaceBlueprint>({
    method: 'POST',
    url: '/api/v1/admin/space-blueprints',
    data: body,
  })

export const updateSpaceBlueprint = (blueprintId: string, body: Partial<SpaceBlueprintInput>) =>
  apiRequest<SpaceBlueprint>({
    method: 'PATCH',
    url: `/api/v1/admin/space-blueprints/${encodeURIComponent(blueprintId)}`,
    data: body,
  })

export const deleteSpaceBlueprint = (blueprintId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/space-blueprints/${encodeURIComponent(blueprintId)}`,
  })

export async function listGlobalDocTemplates(): Promise<GlobalDocTemplate[]> {
  const data = await apiRequest<GlobalDocTemplate[] | { items?: GlobalDocTemplate[] }>({
    method: 'GET',
    url: '/api/v1/templates',
  })
  return unwrapList(data)
}

export const createGlobalDocTemplate = (body: GlobalDocTemplateInput) =>
  apiRequest<GlobalDocTemplate>({
    method: 'POST',
    url: '/api/v1/templates',
    data: body,
  })

export const updateGlobalDocTemplate = (
  templateId: string,
  body: Partial<GlobalDocTemplateInput>,
) =>
  apiRequest<GlobalDocTemplate>({
    method: 'PATCH',
    url: `/api/v1/templates/${encodeURIComponent(templateId)}`,
    data: body,
  })

export const deleteGlobalDocTemplate = (templateId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/templates/${encodeURIComponent(templateId)}`,
  })

export const getSpacePropertySchema = (spaceId: string) =>
  apiRequest<SpacePropertySchema>({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/property-schema`,
  })

export const putSpacePropertySchema = (spaceId: string, fields: PropertyFieldDef[]) =>
  apiRequest<SpacePropertySchema>({
    method: 'PUT',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/property-schema`,
    data: { fields },
  })

export const archiveSpace = (spaceId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}`,
  })

export const unarchiveSpace = (spaceId: string) =>
  apiRequest<Space>({
    method: 'POST',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/unarchive`,
  })

export const getSpaceUsage = (spaceId: string) =>
  apiRequest<SpaceUsage>({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/usage`,
  })

export async function getNodeBreadcrumbs(spaceId: string, nodeId: string): Promise<SpaceBreadcrumb[]> {
  const data = await apiRequest<SpaceBreadcrumb[] | { items?: SpaceBreadcrumb[] }>({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/breadcrumbs`,
  })
  return unwrapList(data)
}

export async function listSpaceTreePaged(
  spaceId: string,
  params?: { parentId?: string; page?: number; pageSize?: number },
): Promise<{ items: SpaceNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceNode[] | { items?: SpaceNode[] }>({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/tree`,
    params: {
      parentId: params?.parentId || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

// --- ACL ---
export async function listACLPresets(): Promise<ACLPreset[]> {
  const data = await apiRequest<ACLPreset[] | { items?: ACLPreset[] }>({
    method: 'GET',
    url: '/api/v1/acl/presets',
  })
  return unwrapList(data)
}

export const createACLPreset = (body: {
  key: string
  name: string
  description?: string
  allowCapabilities: Capability[]
  denyCapabilities: Capability[]
}) =>
  apiRequest<ACLPreset>({
    method: 'POST',
    url: '/api/v1/admin/acl/presets',
    data: body,
  })

export const updateACLPreset = (
  presetId: string,
  body: {
    name?: string
    description?: string
    allowCapabilities?: Capability[]
    denyCapabilities?: Capability[]
  },
) =>
  apiRequest<ACLPreset>({
    method: 'PATCH',
    url: `/api/v1/admin/acl/presets/${encodeURIComponent(presetId)}`,
    data: body,
  })

export const deleteACLPreset = (presetId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/acl/presets/${encodeURIComponent(presetId)}`,
  })

export const getNodeACLPolicy = (spaceId: string, nodeId: string) =>
  apiRequest<NodeACLPolicy>({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/policy`,
  })

export const updateNodeACLPolicy = (
  spaceId: string,
  nodeId: string,
  body: {
    inheritParent?: boolean
    requireStepUp2FA?: boolean
    approvalRequired?: boolean
    allowedCidrs?: string[]
  },
) =>
  apiRequest<NodeACLPolicy>({
    method: 'PUT',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/policy`,
    data: body,
  })

export const updateACLRule = (
  spaceId: string,
  ruleId: string,
  body: {
    effect?: 'allow' | 'deny'
    capabilities?: Capability[]
    inheritToChildren?: boolean
    includeSubteams?: boolean
    teamRoleScope?: ACLTeamRoleScope
    expiresAt?: string | null
    note?: string
  },
) =>
  apiRequest<ACLRule>({
    method: 'PATCH',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules/${encodeURIComponent(ruleId)}`,
    data: body,
  })

export const getSpaceACL = (spaceId: string) =>
  apiRequest<{ spaceId: string; aclEpoch: number; rules: ACLRule[] }>({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl`,
  })

export const getNodeACL = (spaceId: string, nodeId: string) =>
  apiRequest<{ spaceId: string; nodeId: string; inheritParent: boolean; rules: ACLRule[] }>({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl`,
  })

export const setNodeACLInheritance = (spaceId: string, nodeId: string, inheritParent: boolean) =>
  apiRequest<unknown>({
    method: 'PUT',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/inheritance`,
    data: { inheritParent },
  })

export const createACLRule = (
  spaceId: string,
  nodeId: string | null,
  body: {
    principalKind: ACLPrincipalKind
    principalId?: string
    includeSubteams?: boolean
    teamRoleScope?: ACLTeamRoleScope
    presetKey?: string
    effect?: 'allow' | 'deny'
    capabilities?: Capability[]
    inheritToChildren?: boolean
    expiresAt?: string | null
    note?: string
  },
) =>
  apiRequest<{ rules: ACLRule[] }>({
    method: 'POST',
    url: nodeId
      ? `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/rules`
      : `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules`,
    data: body,
  })

export const getRoleAclSummary = (roleName: string) =>
  apiRequest<RoleACLSummary>({
    method: 'GET',
    url: `/api/v1/admin/rbac/roles/${encodeURIComponent(roleName)}/acl-summary`,
  })

export const getRbacRoleImpact = (roleId: string) =>
  apiRequest<RbacRoleImpact>({
    method: 'GET',
    url: `/api/v1/admin/rbac/roles/${encodeURIComponent(roleId)}/impact`,
  })

export const deleteACLRule = (spaceId: string, ruleId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules/${encodeURIComponent(ruleId)}`,
  })

export const explainACL = (spaceId: string, nodeId: string | null, accountId?: string) =>
  apiRequest<ACLExplainResponse>({
    method: 'GET',
    url: nodeId
      ? `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/effective`
      : `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/effective`,
    params: { accountId: accountId || undefined },
  })

export const auditUserACL = (accountId: string) =>
  apiRequest<UserACLAudit>({
    method: 'GET',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/acl-audit`,
  })

export const revokeAllUserDirectACL = (accountId: string) =>
  apiRequest<{ accountId: string; revokedCount: number; unmanagedSpaceIds?: string[] }>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/acl-audit`,
  })

export const getDLPStatus = () =>
  apiRequest<DLPStatus>({
    method: 'GET',
    url: '/api/v1/security/dlp/status',
  })

export const sendStepUpEmailCode = () =>
  apiRequest<{ sent: boolean; expiresAt?: string }>({
    method: 'POST',
    url: '/api/v1/security/step-up/email-code',
  })

export const verifyStepUpChallenge = (body: {
  method: 'totp' | 'email'
  code: string
  scope?: string
  targetId?: string
}) =>
  apiRequest<{ verified?: boolean; expiresAt?: string; activeGrants?: DLPStatus['activeGrants'] }>({
    method: 'POST',
    url: '/api/v1/security/step-up/verify',
    data: body,
  })

// --- Sync Clients Fleet ---
export async function adminListSyncClients(params?: {
  q?: string
  platform?: string
  deviceKind?: string
  accountId?: string
  includeRevoked?: boolean
  page?: number
  pageSize?: number
}): Promise<{ items: SyncClient[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<{ items?: SyncClient[] } | SyncClient[]>({
    method: 'GET',
    url: '/api/v1/admin/sync/clients',
    params: {
      q: params?.q || undefined,
      platform: params?.platform || undefined,
      deviceKind: params?.deviceKind || undefined,
      accountId: params?.accountId || undefined,
      includeRevoked: params?.includeRevoked ? 'true' : undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const adminRevokeSyncClient = (clientId: string) =>
  apiRequest<{ revoked: boolean; clientId: string }>({
    method: 'DELETE',
    url: `/api/v1/admin/sync/clients/${encodeURIComponent(clientId)}`,
  })

export const adminRemoteWipeSyncClient = (clientId: string) =>
  apiRequest<{ wiped: boolean; clientId: string }>({
    method: 'POST',
    url: `/api/v1/admin/sync/clients/${encodeURIComponent(clientId)}/remote-wipe`,
  })

// --- RBAC ---
export async function listRbacRoles(): Promise<RbacRole[]> {
  const data = await apiRequest<RbacRole[] | { items?: RbacRole[] }>({
    method: 'GET',
    url: '/api/v1/admin/rbac/roles',
    params: { page: 1, pageSize: 100 },
  })
  return unwrapList(data)
}

export async function listRbacRolesPaged(params?: {
  q?: string
  category?: string
  page?: number
  pageSize?: number
}): Promise<{ items: RbacRole[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<RbacRole[] | { items?: RbacRole[] }>({
    method: 'GET',
    url: '/api/v1/admin/rbac/roles',
    params: {
      q: params?.q || undefined,
      category: params?.category || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const createRbacRole = (
  body: {
    name: string
    category?: string
    color?: string
    description?: string
    parentRoleIds?: string[]
  },
  bearerToken?: string,
) =>
  apiRequest<RbacRole>({
    method: 'POST',
    url: '/api/v1/admin/rbac/roles',
    bearerToken: bearerToken || undefined,
    data: body,
  })

export const updateRbacRole = (
  roleId: string,
  body: {
    name?: string
    category?: string
    color?: string
    description?: string
    parentRoleIds?: string[]
  },
  bearerToken?: string,
) =>
  apiRequest<RbacRole>({
    method: 'PATCH',
    url: `/api/v1/admin/rbac/roles/${encodeURIComponent(roleId)}`,
    bearerToken: bearerToken || undefined,
    data: body,
  })

export const deleteRbacRole = (roleId: string, bearerToken?: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/rbac/roles/${encodeURIComponent(roleId)}`,
    bearerToken: bearerToken || undefined,
  })

export const setRolePermissions = (roleId: string, permissions: string[], bearerToken?: string) =>
  apiRequest<RbacRole>({
    method: 'PUT',
    url: `/api/v1/admin/rbac/roles/${encodeURIComponent(roleId)}/permissions`,
    bearerToken: bearerToken || undefined,
    data: { permissions },
  })

export const listRbacTemplates = () =>
  apiRequest<RbacRoleTemplate[]>({
    method: 'GET',
    url: '/api/v1/admin/rbac/templates',
  })

export const listRbacRoleAssignments = (
  roleId: string,
  params?: { page?: number; pageSize?: number },
) =>
  apiRequest<RoleAssignments>({
    method: 'GET',
    url: `/api/v1/admin/rbac/roles/${encodeURIComponent(roleId)}/assignments`,
    params: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 20 },
  })

export async function listRbacTeamBindingsPaged(params?: {
  teamId?: string
  roleId?: string
  page?: number
  pageSize?: number
}): Promise<{ items: TeamRoleBinding[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<TeamRoleBinding[] | { items?: TeamRoleBinding[] }>({
    method: 'GET',
    url: '/api/v1/admin/rbac/team-bindings',
    params: {
      teamId: params?.teamId || undefined,
      roleId: params?.roleId || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const createRbacTeamBinding = (
  body: {
    teamId: string
    roleId?: string
    roleName?: string
    includeSubteams?: boolean
    memberRoles?: string[]
    scopeKind?: RbacScopeKind
    scopeTeamId?: string
    expiresAt?: string | null
    note?: string
  },
  bearerToken?: string,
) =>
  apiRequest<TeamRoleBinding>({
    method: 'POST',
    url: '/api/v1/admin/rbac/team-bindings',
    bearerToken: bearerToken || undefined,
    data: body,
  })

export const updateRbacTeamBinding = (
  bindingId: string,
  body: {
    includeSubteams?: boolean
    memberRoles?: string[]
    scopeKind?: RbacScopeKind
    scopeTeamId?: string
    expiresAt?: string | null
    clearExpiry?: boolean
    note?: string
  },
  bearerToken?: string,
) =>
  apiRequest<TeamRoleBinding>({
    method: 'PATCH',
    url: `/api/v1/admin/rbac/team-bindings/${encodeURIComponent(bindingId)}`,
    bearerToken: bearerToken || undefined,
    data: body,
  })

export const deleteRbacTeamBinding = (bindingId: string, bearerToken?: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/rbac/team-bindings/${encodeURIComponent(bindingId)}`,
    bearerToken: bearerToken || undefined,
  })

export const getTeamEffectiveRoles = (teamId: string) =>
  apiRequest<TeamEffectiveRoles>({
    method: 'GET',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}/roles`,
  })

export async function listRbacPermissionsPaged(params?: {
  q?: string
  category?: string
  page?: number
  pageSize?: number
}): Promise<{ items: RbacPermission[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<RbacPermission[] | { items?: RbacPermission[] }>({
    method: 'GET',
    url: '/api/v1/admin/rbac/permissions',
    params: {
      q: params?.q || undefined,
      category: params?.category || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const createRbacPermission = (
  body: { code: string; category?: string; description?: string },
  bearerToken?: string,
) =>
  apiRequest<RbacPermission>({
    method: 'POST',
    url: '/api/v1/admin/rbac/permissions',
    bearerToken: bearerToken || undefined,
    data: body,
  })

export const deleteRbacPermission = (permissionId: string, bearerToken?: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/rbac/permissions/${encodeURIComponent(permissionId)}`,
    bearerToken: bearerToken || undefined,
  })

// --- Audit Logs (Bearer-only compliance endpoints) ---
export async function queryAuditLogs(
  bearerToken: string,
  params?: {
    action?: string
    actionPrefix?: string
    category?: string
    actor?: string
    object?: string
    outcome?: string
    clientIp?: string
    correlationId?: string
    sessionId?: string
    from?: string
    to?: string
    page?: number
    pageSize?: number
  },
): Promise<{ items: AuditFact[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<{ items?: AuditFact[] } | AuditFact[]>({
    method: 'GET',
    url: '/api/v1/admin/audit-logs',
    bearerToken,
    params: {
      action: params?.action || undefined,
      actionPrefix: params?.actionPrefix || undefined,
      category: params?.category || undefined,
      actor: params?.actor || undefined,
      object: params?.object || undefined,
      outcome: params?.outcome || undefined,
      clientIp: params?.clientIp || undefined,
      correlationId: params?.correlationId || undefined,
      sessionId: params?.sessionId || undefined,
      from: params?.from || undefined,
      to: params?.to || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export async function exportAuditLogs(
  bearerToken: string,
  body: {
    format: 'json' | 'csv' | 'ndjson'
    action?: string
    actionPrefix?: string
    category?: string
    actor?: string
    object?: string
    outcome?: string
    clientIp?: string
    correlationId?: string
    sessionId?: string
    from?: string
    to?: string
    maxRecords?: number
    reason?: string
  },
): Promise<{ blob: Blob; filename: string; sha256: string; count: number }> {
  try {
    const res = await http.request<Blob>({
      method: 'POST',
      url: '/api/v1/admin/audit-logs/export',
      data: body,
      responseType: 'blob',
      headers: {
        Authorization: `Bearer ${bearerToken}`,
        Accept: '*/*',
      },
    })
    const disp = String(res.headers['content-disposition'] || '')
    const match = disp.match(/filename="?([^";]+)"?/i)
    const ext = body.format === 'csv' ? 'csv' : body.format === 'json' ? 'json' : 'ndjson'
    const filename = match?.[1] || `audit-logs.${ext}`
    const sha256 = String(res.headers['x-export-sha256'] || '')
    const count = Number(res.headers['x-export-count'] || 0)
    return { blob: res.data, filename, sha256, count }
  } catch (err) {
    throw parseAdminError(err)
  }
}

export const verifyAuditChain = (
  bearerToken: string,
  body?: {
    stream?: string
    fromSeq?: number
    toSeq?: number
    from?: string
    to?: string
    maxItems?: number
  },
) =>
  apiRequest<AuditChainVerifyResult>({
    method: 'POST',
    url: '/api/v1/admin/audit-logs/verify',
    bearerToken,
    data: body ?? {},
  })

export async function listAuditSIEMSinks(bearerToken: string): Promise<AuditSIEMSink[]> {
  const data = await apiRequest<AuditSIEMSink[] | { items?: AuditSIEMSink[] }>({
    method: 'GET',
    url: '/api/v1/admin/audit-siem/sinks',
    bearerToken,
  })
  return unwrapList(data)
}

export const createAuditSIEMSink = (bearerToken: string, body: CreateAuditSIEMSinkInput) =>
  apiRequest<AuditSIEMSink>({
    method: 'POST',
    url: '/api/v1/admin/audit-siem/sinks',
    bearerToken,
    data: body,
  })

export const updateAuditSIEMSink = (
  bearerToken: string,
  sinkId: string,
  body: UpdateAuditSIEMSinkInput,
) =>
  apiRequest<AuditSIEMSink>({
    method: 'PATCH',
    url: `/api/v1/admin/audit-siem/sinks/${encodeURIComponent(sinkId)}`,
    bearerToken,
    data: body,
  })

export const deleteAuditSIEMSink = (bearerToken: string, sinkId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/audit-siem/sinks/${encodeURIComponent(sinkId)}`,
    bearerToken,
  })

export const testAuditSIEMSink = (bearerToken: string, sinkId: string) =>
  apiRequest<{ ok: boolean; sinkId: string }>({
    method: 'POST',
    url: `/api/v1/admin/audit-siem/sinks/${encodeURIComponent(sinkId)}/test`,
    bearerToken,
  })

export async function listAuditSIEMDLQ(
  bearerToken: string,
  params?: { sinkId?: string; limit?: number },
): Promise<AuditSIEMDLQEntry[]> {
  const data = await apiRequest<AuditSIEMDLQEntry[] | { items?: AuditSIEMDLQEntry[] }>({
    method: 'GET',
    url: '/api/v1/admin/audit-siem/dlq',
    bearerToken,
    params: {
      sinkId: params?.sinkId || undefined,
      limit: params?.limit ?? 50,
    },
  })
  return unwrapList(data)
}

export const retryAuditSIEMDLQ = (bearerToken: string, dlqId: string) =>
  apiRequest<{ ok: boolean; dlqId: string }>({
    method: 'POST',
    url: `/api/v1/admin/audit-siem/dlq/${encodeURIComponent(dlqId)}/retry`,
    bearerToken,
  })

// Re-verify current password (Sudo Mode) to mint a short-lived (15m) session Bearer token
// for RequireBearerOnly compliance/ops endpoints (audit logs, system update writes, secrets, infra).
export interface ElevatedBearerResponse {
  token: string
  sessionId: string
  expiresAt: string
}

export const issueElevatedBearer = (password: string, verificationCode?: string) =>
  apiRequest<ElevatedBearerResponse>({
    method: 'POST',
    url: '/api/v1/auth/elevated-bearer',
    data: { password, verificationCode },
  })

export const getMyFactor = () =>
  apiRequest<{ enabled: boolean; method: string }>({ url: '/api/v1/me/2fa' })

export const sendStepUpCode = () =>
  apiRequest<{ sent: boolean }>({ method: 'POST', url: '/api/v1/me/2fa/email-codes', data: { purpose: 'step-up' } })

export const sendLoginCode = (email: string) =>
  apiRequest<{ sent: boolean }>({ method: 'POST', url: '/api/v1/verification/email-codes', data: { email, purpose: 'login' } })

export const resetEmployeeFactor = (uid: number, bearerToken: string, requestId: string) =>
  apiRequest<{ reset: boolean }>({ method: 'POST', url: `/api/v1/admin/users/${uid}/2fa/reset`, data: { requestId }, bearerToken })

// --- Runtime Config & Feature Flags & System Update ---
export async function listRuntimeConfigSchemas(): Promise<RuntimeConfigSchema[]> {
  const data = await apiRequest<RuntimeConfigSchema[]>({
    method: 'GET',
    url: '/api/v1/admin/runtime-config/schemas',
  })
  return unwrapList(data)
}

export const getRuntimeConfigNamespace = (namespace: string) =>
  apiRequest<RuntimeConfigNamespaceView>({
    method: 'GET',
    url: `/api/v1/admin/runtime-config/${encodeURIComponent(namespace)}`,
  })

export const putRuntimeConfigNamespace = (
  namespace: string,
  values: Record<string, unknown>,
  changeNote: string,
) =>
  apiRequest<RuntimeConfigNamespaceView>({
    method: 'PUT',
    url: `/api/v1/admin/runtime-config/${encodeURIComponent(namespace)}`,
    data: { values, changeNote },
  })

export async function listRuntimeConfigRevisions(
  namespace: string,
  page = 1,
  pageSize = 20,
): Promise<{ items: RuntimeConfigRevision[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<RuntimeConfigRevision[] | { items?: RuntimeConfigRevision[] }>({
    method: 'GET',
    url: `/api/v1/admin/runtime-config/${encodeURIComponent(namespace)}/revisions`,
    params: { page, pageSize },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const rollbackRuntimeConfigNamespace = (
  namespace: string,
  targetVersion: number,
  changeNote: string,
) =>
  apiRequest<RuntimeConfigNamespaceView>({
    method: 'POST',
    url: `/api/v1/admin/runtime-config/${encodeURIComponent(namespace)}/rollback`,
    data: { targetVersion, changeNote },
  })

export async function listFeatureFlagsPaged(params?: {
  q?: string
  page?: number
  pageSize?: number
}): Promise<{ items: FeatureFlag[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<FeatureFlag[] | { items?: FeatureFlag[] }>({
    method: 'GET',
    url: '/api/v1/admin/feature-flags',
    params: {
      q: params?.q || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const createFeatureFlag = (body: {
  key: string
  description?: string
  enabled: boolean
  rolloutPercent: number
  allowRoles?: string[]
  denyRoles?: string[]
  allowUids?: number[]
  denyUids?: number[]
  variant?: string
  reason?: string
}) =>
  apiRequest<FeatureFlag>({
    method: 'POST',
    url: '/api/v1/admin/feature-flags',
    data: body,
  })

export const patchFeatureFlag = (
  key: string,
  body: {
    description?: string
    enabled?: boolean
    rolloutPercent?: number
    allowRoles?: string[]
    denyRoles?: string[]
    allowUids?: number[]
    denyUids?: number[]
    variant?: string
    reason?: string
  },
) =>
  apiRequest<FeatureFlag>({
    method: 'PATCH',
    url: `/api/v1/admin/feature-flags/${encodeURIComponent(key)}`,
    data: body,
  })

export const toggleFeatureFlagKillSwitch = (key: string, active: boolean, reason: string) =>
  apiRequest<FeatureFlag>({
    method: 'POST',
    url: `/api/v1/admin/feature-flags/${encodeURIComponent(key)}/kill-switch`,
    data: { active, reason },
  })

export const deleteFeatureFlag = (key: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/feature-flags/${encodeURIComponent(key)}`,
  })

export const getSystemUpdateStatus = () =>
  apiRequest<SystemUpdateStatus>({
    method: 'GET',
    url: '/api/v1/admin/system-update/status',
  })

export const getSystemUpdateSource = () =>
  apiRequest<SystemUpdateSource>({
    method: 'GET',
    url: '/api/v1/admin/system-update/source',
  })

export const saveSystemUpdateSource = (
  bearerToken: string,
  body: SaveSystemUpdateSourceInput,
) =>
  apiRequest<SystemUpdateSource>({
    method: 'PUT',
    url: '/api/v1/admin/system-update/source',
    bearerToken,
    data: body,
  })

export const verifySystemUpdateSource = (
  bearerToken: string,
  body: SaveSystemUpdateSourceInput,
) =>
  apiRequest<VerifySystemUpdateSourceResult>({
    method: 'POST',
    url: '/api/v1/admin/system-update/source/verify',
    bearerToken,
    data: body,
  })

export const checkSystemUpdates = () =>
  apiRequest<SystemUpdateCheckResult>({
    method: 'POST',
    url: '/api/v1/admin/system-update/check',
  })

export const stageSystemUpdate = (bearerToken: string, version: string) =>
  apiRequest<SystemUpdateStageResult>({
    method: 'POST',
    url: '/api/v1/admin/system-update/stage',
    bearerToken,
    data: { version },
  })

export const applySystemUpdate = (
  bearerToken: string,
  action: 'upgrade' | 'rollback',
  version: string,
) =>
  apiRequest<SystemUpdateOperation>({
    method: 'POST',
    url: '/api/v1/admin/system-update/apply',
    bearerToken,
    data: { action, version },
  })

export async function listSystemUpdateOperations(
  page = 1,
  pageSize = 20,
): Promise<{ items: SystemUpdateOperation[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<
    SystemUpdateOperation[] | { items?: SystemUpdateOperation[] }
  >({
    method: 'GET',
    url: '/api/v1/admin/system-update/operations',
    params: { page, pageSize },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const getAdminSecretsOverview = (bearerToken: string) =>
  apiRequest<AdminSecretsOverview>({
    method: 'GET',
    url: '/api/v1/admin/secrets',
    bearerToken,
  })

export const getAdminSecret = (bearerToken: string, resource: string) =>
  apiRequest<AdminSecretPayload>({
    method: 'GET',
    url: `/api/v1/admin/secrets/${encodeURIComponent(resource)}`,
    bearerToken,
  })

export const rotateAdminSecretEnvelopes = (bearerToken: string) =>
  apiRequest<RotateEnvelopesResult>({
    method: 'POST',
    url: '/api/v1/admin/secrets/rotate-envelopes',
    bearerToken,
  })

export const testMailDelivery = (bearerToken: string, recipient: string) =>
  apiRequest<{ accepted: boolean; stage: string; recipient: string }>({
    method: 'POST',
    url: '/api/v1/admin/mail/test',
    bearerToken,
    data: { recipient },
  })

export async function listPATScopes(): Promise<{ scope: string; description: string }[]> {
  const data = await apiRequest<{ scope: string; description: string }[] | { scopes?: { scope: string; description: string }[] }>({
    method: 'GET',
    url: '/api/v1/pats/scopes',
  })
  if (Array.isArray(data)) return data
  return Array.isArray(data?.scopes) ? data.scopes : []
}

export interface AdminSearchStatus {
  enabled?: boolean
  driver?: string
  ready?: boolean
  indexExists?: boolean
  docCount?: number
  serverVersion?: string
  latencyMs?: number
  healthMessage?: string
  status?: string
  lastReindexJob?: string
  lastReindexAt?: string
  lastReindexDocs?: number
  [key: string]: unknown
}

export interface AdminSearchProbeResult {
  driver: string
  healthy: boolean
  indexExists?: boolean
  docCount?: number
  serverVersion?: string
  latencyMs: number
  message?: string
}

export const getAdminSearchStatus = () =>
  apiRequest<AdminSearchStatus>({
    method: 'GET',
    url: '/api/v1/admin/search/status',
  })

export const triggerAdminSearchReindex = (spaceId?: string) =>
  apiRequest<{ queued?: boolean; jobId?: string; indexed?: number }>({
    method: 'POST',
    url: '/api/v1/admin/search/reindex',
    data: spaceId ? { spaceId } : {},
  })

export const probeAdminSearch = (body: {
  driver?: string
  endpoint?: string
  apiKey?: string
  username?: string
  password?: string
  indexName?: string
  dataDir?: string
  analyzer?: string
  allowedInternalCidrs?: string[]
}) =>
  apiRequest<AdminSearchProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/search/probe',
    data: body,
  })

export const getAdminInfrastructure = () =>
  apiRequest<RedactedInfrastructureConfig>({
    method: 'GET',
    url: '/api/v1/admin/system/infrastructure',
  })

export const testAdminInfrastructureDatabase = (
  bearerToken: string,
  database: SetupDatabaseConfig,
) =>
  apiRequest<SetupProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/system/infrastructure/test-database',
    bearerToken,
    data: { database },
  })

export const testAdminInfrastructureCache = (
  bearerToken: string,
  cache: SetupCacheConfig,
) =>
  apiRequest<SetupProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/system/infrastructure/test-cache',
    bearerToken,
    data: { cache },
  })

export const testAdminInfrastructureStorage = (
  bearerToken: string,
  objectStorage: SetupObjectStorageConfig,
) =>
  apiRequest<SetupProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/system/infrastructure/test-storage',
    bearerToken,
    data: { objectStorage },
  })

export const updateAdminInfrastructure = (
  bearerToken: string,
  payload: {
    database: SetupDatabaseConfig
    cache: SetupCacheConfig
    objectStorage: SetupObjectStorageConfig
  },
) =>
  apiRequest<{
    saved: boolean
    requiresRestart: boolean
    config: RedactedInfrastructureConfig
  }>({
    method: 'PUT',
    url: '/api/v1/admin/system/infrastructure',
    bearerToken,
    data: payload,
  })

export async function listAdminInvitations(params?: {
  status?: 'all' | 'available' | 'used' | 'disabled' | ''
  q?: string
  page?: number
  pageSize?: number
}): Promise<{ items: AdminInvitationItem[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<AdminInvitationItem[] | { items?: AdminInvitationItem[] }>({
    method: 'GET',
    url: '/api/v1/admin/invitations',
    params: {
      status: params?.status && params.status !== 'all' ? params.status : undefined,
      q: params?.q || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const createAdminInvitations = (body: { count: number; note?: string }) =>
  apiRequest<{ invitationId: string; code: string; note?: string; createdAt: string }[]>({
    method: 'POST',
    url: '/api/v1/admin/invitations',
    data: body,
  })

export const inspectInvitation = (code: string) =>
  apiRequest<AdminInvitationItem>({
    method: 'GET',
    url: `/api/v1/admin/invitations/${encodeURIComponent(code)}`,
  })

export const disableInvitation = (code: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/invitations/${encodeURIComponent(code)}`,
  })

// --- Storage Usage, GC Stats & Background Jobs ---
export const getGlobalStorageUsage = () =>
  apiRequest<GlobalStorageUsage>({
    method: 'GET',
    url: '/api/v1/admin/storage/usage',
  })

export interface StorageUsageHistoryPoint {
  date: string
  totalSpaces: number
  logicalUsedBytes: number
  trashUsedBytes: number
  historyUsedBytes: number
  uniquePhysicalBytes: number
  blobCount: number
  recordedAt: string
}

export async function getStorageUsageHistory(days = 30): Promise<StorageUsageHistoryPoint[]> {
  const data = await apiRequest<StorageUsageHistoryPoint[] | { items?: StorageUsageHistoryPoint[] }>({
    method: 'GET',
    url: '/api/v1/admin/storage/usage/history',
    params: { days },
  })
  return unwrapList(data)
}

export async function getDepartmentStorageUsage(): Promise<DepartmentStorageUsage[]> {
  const data = await apiRequest<DepartmentStorageUsage[] | { items?: DepartmentStorageUsage[] }>({
    method: 'GET',
    url: '/api/v1/admin/storage/usage/departments',
  })
  return unwrapList(data)
}

export const reconcileStorageUsage = () =>
  apiRequest<{ reconciledSpaces: number }>({
    method: 'POST',
    url: '/api/v1/admin/storage/usage/reconcile',
  })

export const getStorageGCStats = () =>
  apiRequest<StorageGCStats>({
    method: 'GET',
    url: '/api/v1/admin/storage/gc-stats',
  })

export async function listJobSchedules(): Promise<JobScheduleRecord[]> {
  const data = await apiRequest<JobScheduleRecord[] | { items?: JobScheduleRecord[] }>({
    method: 'GET',
    url: '/api/v1/admin/jobs/schedules',
  })
  return unwrapList(data)
}

export async function listAdminJobs(params?: {
  queue?: string
  kind?: string
  state?: string
  page?: number
  pageSize?: number
}): Promise<{ items: AdminJobRecord[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<AdminJobRecord[] | { items?: AdminJobRecord[] }>({
    method: 'GET',
    url: '/api/v1/admin/jobs',
    params: {
      queue: params?.queue || undefined,
      kind: params?.kind || undefined,
      state: params?.state || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const triggerJobSchedule = (scheduleId: string) =>
  apiRequest<{ scheduleId: string; jobId: string; queued: boolean }>({
    method: 'POST',
    url: `/api/v1/admin/jobs/schedules/${encodeURIComponent(scheduleId)}/trigger`,
  })

export const getAdminJob = (jobId: string) =>
  apiRequest<AdminJobRecord>({
    method: 'GET',
    url: `/api/v1/admin/jobs/${encodeURIComponent(jobId)}`,
  })

export const cancelAdminJob = (jobId: string) =>
  apiRequest<AdminJobRecord>({
    method: 'POST',
    url: `/api/v1/admin/jobs/${encodeURIComponent(jobId)}/cancel`,
  })

export const retryAdminJob = (jobId: string, resetAttempts = true) =>
  apiRequest<AdminJobRecord>({
    method: 'POST',
    url: `/api/v1/admin/jobs/${encodeURIComponent(jobId)}/retry`,
    data: { resetAttempts },
  })

// --- Cluster Health & Nodes ---
export const listClusterNodes = () =>
  apiRequest<ClusterNodesOverview>({
    method: 'GET',
    url: '/api/v1/admin/cluster/nodes',
  })

export interface DashboardSummary {
  usersCount?: number
  teamsCount?: number
  spacesCount?: number
  syncClientsCount?: number
  publicSharesCount?: number
  mfaCoveragePercent?: number
  activeSessionsCount?: number
  lockedAccountsCount?: number
  openFeedbackCount?: number
  storage?: {
    totalSpaces: number
    uniquePhysicalBytes: number
    logicalUsedBytes: number
    trashUsedBytes: number
    historyUsedBytes: number
    blobCount: number
    deduplicationRatio: number
    globalQuotaBytes: number
    usagePercent: number
    warningPercent: number
    warningTriggered: boolean
  }
  cluster?: {
    onlineCount: number
    staleCount: number
    offlineCount: number
    totalCount: number
  }
  health: {
    live: boolean
    ready: boolean
    checkedAt: string
  }
}

export const getDashboardSummary = () =>
  apiRequest<DashboardSummary>({
    method: 'GET',
    url: '/api/v1/admin/dashboard/summary',
  })

// --- Analytics, Security Posture, Active Sessions & Approvals ---
export interface TopSpaceAnalyticsItem {
  spaceId: string
  spaceName: string
  views: number
  downloads: number
  edits: number
  totalHits: number
}

export interface TopNodeAnalyticsItem {
  spaceId: string
  spaceName: string
  nodeId: string
  nodeName: string
  views: number
  downloads: number
  edits: number
  totalHits: number
}

export interface TopSpaceAnalytics {
  days: number
  spaces: TopSpaceAnalyticsItem[]
  nodes: TopNodeAnalyticsItem[]
}

export const getTopSpaceAnalytics = (days = 30, limit = 10) =>
  apiRequest<TopSpaceAnalytics>({
    method: 'GET',
    url: '/api/v1/admin/analytics/spaces/top',
    params: { days, limit },
  })

export interface ActivityAnalyticsPoint {
  date: string
  dau: number
  mauRolling30d: number
}

export interface ActivityAnalytics {
  days: number
  todayDau: number
  wau7d: number
  mau30d: number
  totalAccounts: number
  activeSessionsCount: number
  series: ActivityAnalyticsPoint[]
}

export const getActivityAnalytics = (days = 30) =>
  apiRequest<ActivityAnalytics>({
    method: 'GET',
    url: '/api/v1/admin/analytics/activity',
    params: { days },
  })

export interface SecurityPostureDailyMetric {
  date: string
  loginSuccesses: number
  loginFailures: number
  lockoutsTriggered: number
}

export interface SecurityPosture {
  days: number
  totalAccounts: number
  mfaEnabledCount: number
  mfaTotpCount: number
  mfaEmailCount: number
  mfaCoveragePercent: number
  currentlyLockedCount: number
  activeSessionsCount: number
  dailyMetrics: SecurityPostureDailyMetric[]
}

export const getSecurityPosture = (days = 30) =>
  apiRequest<SecurityPosture>({
    method: 'GET',
    url: '/api/v1/admin/security/posture',
    params: { days },
  })

export interface OrgActiveSession {
  sessionId: string
  accountId: string
  uid: number
  email: string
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

export async function listOrgActiveSessions(params?: {
  accountId?: string
  uid?: number
  email?: string
  geoCountry?: string
  trusted?: boolean
  page?: number
  pageSize?: number
}): Promise<{ items: OrgActiveSession[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<OrgActiveSession[] | { items?: OrgActiveSession[] }>({
    method: 'GET',
    url: '/api/v1/admin/sessions',
    params: {
      accountId: params?.accountId || undefined,
      uid: params?.uid || undefined,
      email: params?.email || undefined,
      geoCountry: params?.geoCountry || undefined,
      trusted: params?.trusted === undefined ? undefined : String(params.trusted),
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 30,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const revokeOrgSession = (bearerToken: string, sessionId: string) =>
  apiRequest<{ sessionId: string; accountId: string; revoked: boolean }>({
    method: 'DELETE',
    url: `/api/v1/admin/sessions/${encodeURIComponent(sessionId)}`,
    bearerToken,
  })

export const bulkRevokeOrgSessions = (
  bearerToken: string,
  body: {
    sessionIds?: string[]
    accountIds?: string[]
    inactiveBeforeMs?: number
  },
) =>
  apiRequest<{ revokedCount: number }>({
    method: 'POST',
    url: '/api/v1/admin/sessions/revoke-bulk',
    bearerToken,
    data: body,
  })

export interface ApprovalSummary {
  pendingCount: number
  approvedCount: number
  rejectedCount: number
  withdrawnCount: number
  expiredCount: number
  escalatedPendingCount: number
  overduePendingCount: number
  avgTurnaroundMs: number
}

export const getApprovalSummary = () =>
  apiRequest<ApprovalSummary>({
    method: 'GET',
    url: '/api/v1/admin/approvals/summary',
  })

// --- Compliance Governance (Legal Hold & WORM Retention) ---
export type LegalHoldScopeType = 'space' | 'folder' | 'node' | 'account'

export interface LegalHold {
  holdId: string
  caseNumber?: string
  name: string
  reason?: string
  scopeType: LegalHoldScopeType | string
  spaceId?: string
  targetId: string
  status: 'active' | 'released' | string
  createdBy?: string
  createdAt: string
  releasedBy?: string
  releasedAt?: string
  releaseReason?: string
}

export interface CreateLegalHoldInput {
  caseNumber?: string
  name: string
  reason?: string
  scopeType: LegalHoldScopeType
  spaceId?: string
  targetId: string
}

export type WORMMode = 'governance' | 'compliance'

export interface WORMPolicy {
  policyId: string
  name: string
  description?: string
  scopeType: 'space' | 'folder' | string
  spaceId: string
  targetId: string
  retentionDays: number
  mode: WORMMode | string
  immutableEdits: boolean
  enabled: boolean
  effectiveFrom: string
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface CreateWORMPolicyInput {
  name: string
  description?: string
  scopeType: 'space' | 'folder'
  spaceId: string
  targetId: string
  retentionDays: number
  mode?: WORMMode
  immutableEdits?: boolean
  enabled?: boolean
}

export interface UpdateWORMPolicyInput {
  name?: string
  description?: string
  retentionDays?: number
  immutableEdits?: boolean
  enabled?: boolean
}

export async function listLegalHolds(params?: {
  status?: 'active' | 'released' | ''
  scopeType?: LegalHoldScopeType | ''
  spaceId?: string
  page?: number
  pageSize?: number
}): Promise<{ items: LegalHold[]; total: number; page: number; pageSize: number }> {
  const res = await apiRequest<
    LegalHold[] | { items?: LegalHold[]; total?: number; page?: number; pageSize?: number }
  >({
    method: 'GET',
    url: '/api/v1/admin/retention/legal-holds',
    params: {
      status: params?.status || undefined,
      scopeType: params?.scopeType || undefined,
      spaceId: params?.spaceId || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  const items = unwrapList(res)
  const total = !Array.isArray(res) && typeof res?.total === 'number' ? res.total : items.length
  const page = !Array.isArray(res) && typeof res?.page === 'number' ? res.page : (params?.page ?? 1)
  const pageSize =
    !Array.isArray(res) && typeof res?.pageSize === 'number' ? res.pageSize : (params?.pageSize ?? 50)
  return { items, total, page, pageSize }
}

export const createLegalHold = (bearerToken: string, body: CreateLegalHoldInput) =>
  apiRequest<LegalHold>({
    method: 'POST',
    url: '/api/v1/admin/retention/legal-holds',
    bearerToken,
    data: body,
  })

export const releaseLegalHold = (bearerToken: string, holdId: string, reason?: string) =>
  apiRequest<LegalHold>({
    method: 'POST',
    url: `/api/v1/admin/retention/legal-holds/${encodeURIComponent(holdId)}/release`,
    bearerToken,
    data: reason?.trim() ? { reason: reason.trim() } : {},
  })

export async function listWORMPolicies(params?: {
  spaceId?: string
  page?: number
  pageSize?: number
}): Promise<{ items: WORMPolicy[]; total: number; page: number; pageSize: number }> {
  const res = await apiRequest<
    WORMPolicy[] | { items?: WORMPolicy[]; total?: number; page?: number; pageSize?: number }
  >({
    method: 'GET',
    url: '/api/v1/admin/retention/worm-policies',
    params: {
      spaceId: params?.spaceId || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  const items = unwrapList(res)
  const total = !Array.isArray(res) && typeof res?.total === 'number' ? res.total : items.length
  const page = !Array.isArray(res) && typeof res?.page === 'number' ? res.page : (params?.page ?? 1)
  const pageSize =
    !Array.isArray(res) && typeof res?.pageSize === 'number' ? res.pageSize : (params?.pageSize ?? 50)
  return { items, total, page, pageSize }
}

export const createWORMPolicy = (bearerToken: string, body: CreateWORMPolicyInput) =>
  apiRequest<WORMPolicy>({
    method: 'POST',
    url: '/api/v1/admin/retention/worm-policies',
    bearerToken,
    data: body,
  })

export const updateWORMPolicy = (
  bearerToken: string,
  policyId: string,
  body: UpdateWORMPolicyInput,
) =>
  apiRequest<WORMPolicy>({
    method: 'PATCH',
    url: `/api/v1/admin/retention/worm-policies/${encodeURIComponent(policyId)}`,
    bearerToken,
    data: body,
  })

export const deleteWORMPolicy = (bearerToken: string, policyId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/retention/worm-policies/${encodeURIComponent(policyId)}`,
    bearerToken,
  })

// --- Document Sensitivity Labels & Compliance Posture / Review Exports ---
export interface SensitivityLabel {
  labelId: string
  key: string
  name: string
  description?: string
  color: string
  rank: number
  enabled: boolean
  forceWatermark: boolean
  forceRasterPreview?: boolean
  forbidPublicShare: boolean
  forbidAnyShare: boolean
  requireStepUp2FA: boolean
  disableDownload: boolean
  allowedCidrs: string[]
  createdBy?: string
  createdAt: string
  updatedAt: string
}

interface CreateSensitivityLabelInput {
  key: string
  name: string
  description?: string
  color?: string
  rank?: number
  enabled?: boolean
  forceWatermark?: boolean
  forceRasterPreview?: boolean
  forbidPublicShare?: boolean
  forbidAnyShare?: boolean
  requireStepUp2FA?: boolean
  disableDownload?: boolean
  allowedCidrs?: string[]
}

interface UpdateSensitivityLabelInput {
  name?: string
  description?: string
  color?: string
  rank?: number
  enabled?: boolean
  forceWatermark?: boolean
  forceRasterPreview?: boolean
  forbidPublicShare?: boolean
  forbidAnyShare?: boolean
  requireStepUp2FA?: boolean
  disableDownload?: boolean
  allowedCidrs?: string[]
}

interface ComplianceReviewRow {
  section: string
  category: string
  resourceType: string
  resourceId: string
  resourceName?: string
  spaceId?: string
  spaceName?: string
  subject?: string
  status?: string
  detail?: string
  expiresAt?: number
  updatedAt?: number
  metadata?: Record<string, string>
}

interface ComplianceSectionSnapshot {
  section: string
  summary?: Record<string, unknown>
  rows?: ComplianceReviewRow[]
}

export interface CompliancePosture {
  generatedAt: string
  sections: ComplianceSectionSnapshot[]
  summary: Record<string, unknown>
}

export async function listAdminSensitivityLabels(): Promise<{
  enabled: boolean
  items: SensitivityLabel[]
}> {
  const res = await apiRequest<
    SensitivityLabel[] | { enabled?: boolean; items?: SensitivityLabel[] }
  >({
    method: 'GET',
    url: '/api/v1/admin/dlp/sensitivity-labels',
  })
  if (Array.isArray(res)) {
    return { enabled: true, items: res }
  }
  return {
    enabled: Boolean(res?.enabled ?? true),
    items: unwrapList(res),
  }
}

export const createSensitivityLabel = (body: CreateSensitivityLabelInput) =>
  apiRequest<SensitivityLabel>({
    method: 'POST',
    url: '/api/v1/admin/dlp/sensitivity-labels',
    data: body,
  })

export const updateSensitivityLabel = (labelId: string, body: UpdateSensitivityLabelInput) =>
  apiRequest<SensitivityLabel>({
    method: 'PATCH',
    url: `/api/v1/admin/dlp/sensitivity-labels/${encodeURIComponent(labelId)}`,
    data: body,
  })

export const deleteSensitivityLabel = (labelId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/dlp/sensitivity-labels/${encodeURIComponent(labelId)}`,
  })

export const getCompliancePosture = (spaceId?: string) =>
  apiRequest<CompliancePosture>({
    method: 'GET',
    url: '/api/v1/admin/compliance/posture',
    params: { spaceId: spaceId || undefined },
  })

export async function exportComplianceReport(
  bearerToken: string,
  body: {
    format?: 'json' | 'csv'
    spaceId?: string
    sections?: string[]
    since?: string
    until?: string
  },
): Promise<{ blob: Blob; filename: string; sha256: string; count: number }> {
  try {
    const res = await http.request<Blob>({
      method: 'POST',
      url: '/api/v1/admin/compliance/reports/export',
      data: body,
      responseType: 'blob',
      headers: {
        Authorization: `Bearer ${bearerToken}`,
        Accept: '*/*',
      },
    })
    const disp = String(res.headers['content-disposition'] || '')
    const match = disp.match(/filename="?([^";]+)"?/i)
    const ext = body.format === 'csv' ? 'csv' : 'json'
    const filename = match?.[1] || `kanri-compliance-review.${ext}`
    const sha256 = String(res.headers['x-export-sha256'] || '')
    const count = Number(res.headers['x-export-count'] || 0)
    return { blob: res.data, filename, sha256, count }
  } catch (err) {
    throw parseAdminError(err)
  }
}

export const getClusterHealth = () =>
  apiRequest<ClusterHealthOverview>({
    method: 'GET',
    url: '/api/v1/admin/cluster/health',
  })

// --- Data Maintenance ---
export const listMaintenanceTargets = () =>
  apiRequest<MaintenanceTargetsCatalog>({
    method: 'GET',
    url: '/api/v1/admin/maintenance/targets',
  })

export async function listMaintenanceReports(params?: {
  mode?: string
  source?: string
  page?: number
  pageSize?: number
}): Promise<{ items: MaintenanceReportRecord[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<MaintenanceReportRecord[] | { items?: MaintenanceReportRecord[] }>({
    method: 'GET',
    url: '/api/v1/admin/maintenance/reports',
    params: {
      mode: params?.mode || undefined,
      source: params?.source || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const getMaintenanceReport = (reportId: string) =>
  apiRequest<MaintenanceReportRecord>({
    method: 'GET',
    url: `/api/v1/admin/maintenance/reports/${encodeURIComponent(reportId)}`,
  })

export const runMaintenanceAction = (
  mode: 'inspect' | 'plan' | 'apply' | 'verify' | 'retention',
  body?: { repair?: string; report?: string },
  bearerToken?: string,
) =>
  apiRequest<MaintenanceReportRecord>({
    method: 'POST',
    url: `/api/v1/admin/maintenance/${mode}`,
    bearerToken: mode === 'apply' ? bearerToken : undefined,
    data: body ?? {},
  })

export interface BackupStoreArtifact {
  roles: string[]
  storeId: string
  driver: string
  format: string
  key: string
  sizeBytes: number
  sha256: string
  collections?: string[]
  docCount: number
}

export interface BackupRecord {
  backupId: string
  status: 'completed' | 'failed' | string
  targetBlobStoreId: string
  includeBlobs: boolean
  artifacts: BackupStoreArtifact[]
  manifestKey: string
  manifestSha256: string
  totalBytes: number
  actorAccountId?: string
  errorMessage?: string
  createdAt: string
  completedAt?: string | null
}

export interface BackupVerifyResult {
  backupId: string
  valid: boolean
  verifiedArtifacts: number
  missingArtifacts?: string[]
  corruptedArtifacts?: string[]
  checkedAt: string
}

export const createMaintenanceBackup = (
  bearerToken: string,
  body?: { targetBlobStoreId?: string; includeBlobs?: boolean },
) =>
  apiRequest<BackupRecord>({
    method: 'POST',
    url: '/api/v1/admin/maintenance/backup',
    bearerToken,
    data: body ?? {},
  })

export async function listMaintenanceBackups(params?: {
  page?: number
  pageSize?: number
}): Promise<{ items: BackupRecord[]; total: number }> {
  const res = await apiRequest<{ items?: BackupRecord[]; total?: number } | BackupRecord[]>({
    method: 'GET',
    url: '/api/v1/admin/maintenance/backups',
    params: {
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  const items = unwrapList(res)
  const total = !Array.isArray(res) && typeof res?.total === 'number' ? res.total : items.length
  return { items, total }
}

export const verifyMaintenanceRestore = (bearerToken: string, backupId: string) =>
  apiRequest<BackupVerifyResult>({
    method: 'POST',
    url: '/api/v1/admin/maintenance/restore/verify',
    bearerToken,
    data: { backupId },
  })

// ---------- Multi-Store Storage Topology ----------
export type StorageKind = 'datastore' | 'cache' | 'blob' | 'pubsub'

export type StorageRole =
  | 'config'
  | 'data'
  | 'audit'
  | 'jobs'
  | 'cache'
  | 'blob'
  | 'pubsub'

export interface DriverFieldSpec {
  key: string
  type: 'string' | 'int' | 'bool' | 'enum' | 'secret' | 'multiline' | string
  required?: boolean
  sensitive?: boolean
  default?: unknown
  placeholder?: string
  options?: string[]
}

export interface DriverMeta {
  driver: string
  kind: StorageKind
  displayName: string
  description?: string
  secretFields?: string[]
  fields?: DriverFieldSpec[]
}

export type StoreLifecycleState =
  | 'idle'
  | 'active'
  | 'replica'
  | 'syncing'
  | 'migrating'
  | 'draining'
  | string

export type BlobGroupMode = 'single_active' | 'active_standby' | 'read_fallback'

export interface BlobGroupSpec {
  mode: BlobGroupMode
  primaryStoreId: string
  replicaStoreIds?: string[]
  fallbackStoreIds?: string[]
  readFailover?: boolean
  replicationMode?: 'async' | 'sync' | string
  writeFenceTimeoutMs?: number
}

export type DatastoreReadPreference =
  | 'primary'
  | 'prefer_replica'
  | 'replica_only_fallback_primary'

export interface DatastoreGroupSpec {
  primaryStoreId: string
  readReplicaStoreIds?: string[]
  standbyStoreId?: string
  readPreference?: DatastoreReadPreference
  standbySyncIntervalMins?: number
}

export interface StoreSpec {
  kind: StorageKind
  driver: string
  label?: string
  config?: Record<string, unknown>
  budgetBytes?: number
  warnThresholdPct?: number
  critThresholdPct?: number
}

export interface StoreHealth {
  state: 'ready' | 'degraded' | 'idle' | 'error' | string
  message?: string
  latencyMs?: number
  engineVersion?: string
  checkedAt?: string
}

export interface RedactedStoreSpec {
  id: string
  kind: StorageKind
  driver: string
  label?: string
  config?: Record<string, unknown>
  hasSecrets?: Record<string, boolean>
  budgetBytes?: number
  warnThresholdPct?: number
  critThresholdPct?: number
  locked: boolean
  lockReason?: string
  usedByRoles?: StorageRole[]
  usedByOwners?: string[]
  lifecycle?: StoreLifecycleState
  health: StoreHealth
}

export interface RoleBindings {
  config: string
  data: string
  audit: string
  jobs?: string
  cache: string
  blob: string
  pubsub: string
}

export interface DomainBinding {
  datastore?: string
  cache?: string
  blob?: string
  pubsub?: string
}

export type ConsistencyMode = 'standalone' | 'native_acid' | 'split_saga'

export interface ResolvedDomainView {
  ownerId: string
  group: string
  defaultRole: StorageRole
  needs: StorageKind[]
  collections?: string[]
  txPartners?: string[]
  effective: Partial<Record<StorageKind, string>>
  overridden: Partial<Record<StorageKind, boolean>>
  locked: boolean
  consistencyMode: ConsistencyMode
  splitPartners?: string[]
}

export interface TopologyDocument {
  version: number
  configuredAt?: string
  localKeys?: string[]
  stores: Record<string, StoreSpec>
  roles: RoleBindings
  bindings?: Record<string, DomainBinding>
  signingSecret?: string
}

export interface TopologySnapshot {
  version: number
  configuredAt?: string
  configPath: string
  localKeys: string[]
  envOverrides: string[]
  roles: RoleBindings
  roleLocks: Partial<Record<StorageRole, boolean>>
  blobGroups?: Record<string, BlobGroupSpec>
  datastoreGroups?: Record<string, DatastoreGroupSpec>
  stores: RedactedStoreSpec[]
  domains: ResolvedDomainView[]
  drivers: DriverMeta[]
}

export interface LiveTrafficStats {
  ingressBytesTotal: number
  egressBytesTotal: number
  readOpsTotal: number
  writeOpsTotal: number
  deleteOpsTotal: number
  errorTotal: number
  ewmaLatencyMs: number
  circuitState?: string
}

export interface BlobCompositionStats {
  casBytes: number
  casCount: number
  stagingBytes: number
  stagingCount: number
  avatarBytes: number
  avatarCount: number
  previewBytes: number
  previewCount: number
  orphanBytes: number
  orphanCount: number
  incompleteMultiparts: number
  orphanSampleKeys?: string[]
}

export interface StoreTelemetry {
  storeId: string
  kind: StorageKind
  driver: string
  lifecycle: StoreLifecycleState
  health: StoreHealth
  budgetBytes?: number
  usedBytes: number
  utilizationPct?: number
  warnThresholdPct?: number
  critThresholdPct?: number
  volume?: {
    totalBytes: number
    freeBytes: number
    usedBytes: number
    inodesTotal?: number
    inodesFree?: number
  }
  engine?: {
    totalBytes: number
    dataBytes: number
    indexBytes: number
    walBytes?: number
    activeConns?: number
    idleConns?: number
    maxConns?: number
    collectionBytes?: Record<string, number>
  }
  cacheStats?: {
    usedMemoryBytes: number
    maxMemoryBytes: number
    keyCount: number
    hits?: number
    misses?: number
    evictions?: number
  }
  brokerStats?: {
    activeSubscribers: number
    activeChannels: number
    publishedTotal: number
    deliveredTotal: number
    droppedTotal?: number
  }
  composition?: BlobCompositionStats
  traffic: LiveTrafficStats
  lastScannedAt?: string
  collectedAt: string
}

export type MobilityJobKind =
  | 'blob_delta_clone'
  | 'blob_online_migrate'
  | 'blob_replica_sync'
  | 'blob_bitrot_scrub'
  | 'blob_tier_rebalance'
  | 'datastore_snapshot_clone'
  | 'datastore_online_migrate'
  | 'datastore_standby_sync'
  | 'cache_switch'
  | 'pubsub_switch'

export type MobilityJobStatus =
  | 'queued'
  | 'planning'
  | 'copying'
  | 'catching_up'
  | 'verifying'
  | 'cutting_over'
  | 'draining'
  | 'completed'
  | 'paused'
  | 'failed'
  | 'cancelled'
  | 'rolled_back'
  | string

export interface MobilityJobOptions {
  owners?: string[]
  bindRole?: StorageRole | ''
  groupId?: string
  redactPii?: boolean
  deleteSourceAfter?: boolean
  allowSplitTxPartners?: boolean
  maxMBps?: number
  maxIOPS?: number
  concurrency?: number
  coldThresholdDays?: number
  autoCutover?: boolean
  overwriteTarget?: boolean
}

export interface MobilityJobProgress {
  totalItems: number
  processedItems: number
  skippedItems: number
  failedItems: number
  totalBytes: number
  processedBytes: number
  verifiedItems: number
  healedItems?: number
  currentPhase?: string
  currentItem?: string
  lastCursor?: string
  sourceHashes?: Record<string, string>
  targetHashes?: Record<string, string>
  corruptKeys?: string[]
  backoffEvents?: number
}

export interface MobilityJobRecord {
  jobId: string
  kind: MobilityJobKind
  status: MobilityJobStatus
  sourceStoreId: string
  targetStoreId?: string
  options: MobilityJobOptions
  progress: MobilityJobProgress
  rollbackRoles?: RoleBindings | null
  rollbackBindings?: Record<string, DomainBinding>
  canPause?: boolean
  canResume?: boolean
  canCancel?: boolean
  canCutover?: boolean
  canRollback?: boolean
  actorAccountId?: string
  errorMessage?: string
  createdAt: number
  startedAt?: number | null
  updatedAt: number
  completedAt?: number | null
}

export interface MobilityPreviewResult {
  allowed: boolean
  blockedReasons?: string[]
  warnings?: string[]
  txPartnerWarnings?: string[]
  collections?: string[]
  estimatedItems: number
  estimatedBytes: number
  recommendedMode?: string
  targetHasData?: boolean
  targetDocCount?: number
  targetCollections?: Array<{
    name?: string
    exists?: boolean
    estimatedCount?: number
  }>
}

export interface CreateMobilityJobInput {
  kind: MobilityJobKind
  sourceStoreId: string
  targetStoreId?: string
  options?: MobilityJobOptions
}

export interface StorageProbeResult {
  ok: boolean
  code: string
  message: string
  latencyMs: number
  engineVersion?: string
  details?: Record<string, unknown>
}

export interface CollectionStat {
  name: string
  exists: boolean
  estimatedCount: number
}

export interface BindingChangeImpact {
  ownerId: string
  kind: StorageKind
  fromStoreId: string
  toStoreId: string
  targetProbe: StorageProbeResult
  targetCollections?: CollectionStat[]
  targetHasData: boolean
  consistencyBefore?: ConsistencyMode
  consistencyAfter?: ConsistencyMode
  splitPartners?: string[]
  requiresRestart: boolean
  locked: boolean
  lockReason?: string
}

export interface BindingPreviewResult {
  allowed: boolean
  requiresRestart: boolean
  blockedReasons?: string[]
  impacts: BindingChangeImpact[]
}

export interface BindingApplyResult {
  applied: boolean
  hotSwapped: boolean
  requiresRestart: boolean
  switchedOwners?: string[]
  topology: TopologySnapshot
}

export const getAdminStorageTopology = () =>
  apiRequest<TopologySnapshot>({
    method: 'GET',
    url: '/api/v1/admin/storage/topology',
  })

export async function listAdminStorageDrivers(): Promise<DriverMeta[]> {
  const data = await apiRequest<DriverMeta[] | { items?: DriverMeta[] }>({
    method: 'GET',
    url: '/api/v1/admin/storage/drivers',
  })
  return unwrapList(data)
}

export const probeAdminStorageStore = (
  bearerToken: string,
  body: { storeId?: string; spec: StoreSpec },
) =>
  apiRequest<StorageProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/storage/stores/probe',
    bearerToken,
    data: body,
  })

export const createAdminStorageStore = (
  bearerToken: string,
  body: { id: string; spec: StoreSpec },
) =>
  apiRequest<RedactedStoreSpec>({
    method: 'POST',
    url: '/api/v1/admin/storage/stores',
    bearerToken,
    data: body,
  })

export const upsertAdminStorageStore = (
  bearerToken: string,
  storeId: string,
  body: { spec: StoreSpec },
) =>
  apiRequest<RedactedStoreSpec>({
    method: 'PUT',
    url: `/api/v1/admin/storage/stores/${encodeURIComponent(storeId)}`,
    bearerToken,
    data: body,
  })

export const deleteAdminStorageStore = (bearerToken: string, storeId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/storage/stores/${encodeURIComponent(storeId)}`,
    bearerToken,
  })

export const previewAdminStorageBindings = (
  bearerToken: string,
  body: { roles: RoleBindings; bindings: Record<string, DomainBinding> },
) =>
  apiRequest<BindingPreviewResult>({
    method: 'POST',
    url: '/api/v1/admin/storage/bindings/preview',
    bearerToken,
    data: body,
  })

export const applyAdminStorageBindings = (
  bearerToken: string,
  body: { roles: RoleBindings; bindings: Record<string, DomainBinding> },
) =>
  apiRequest<BindingApplyResult>({
    method: 'PUT',
    url: '/api/v1/admin/storage/bindings',
    bearerToken,
    data: body,
  })

export const getAdminStorageStoreTelemetry = (storeId: string) =>
  apiRequest<StoreTelemetry>({
    method: 'GET',
    url: `/api/v1/admin/storage/stores/${encodeURIComponent(storeId)}/telemetry`,
  })

export const triggerAdminStorageInventoryScan = (
  bearerToken: string,
  storeId: string,
  sync = false,
) =>
  apiRequest<{
    queued: boolean
    jobId?: string
    storeId: string
    composition?: BlobCompositionStats
  }>({
    method: 'POST',
    url: `/api/v1/admin/storage/stores/${encodeURIComponent(storeId)}/inventory-scan`,
    bearerToken,
    params: sync ? { sync: 'true' } : undefined,
  })

export const cleanupAdminStorageStoreOrphans = (bearerToken: string, storeId: string) =>
  apiRequest<{
    storeId: string
    deletedObjects: number
    reclaimedBytes: number
    abortedMultiparts: number
  }>({
    method: 'POST',
    url: openapiPath('/api/v1/admin/storage/stores/{storeId}/cleanup-orphans', { storeId }),
    bearerToken,
  })

export async function listAdminStorageBlobGroups(): Promise<Record<string, BlobGroupSpec>> {
  const res = await apiRequest<{ items?: Record<string, BlobGroupSpec> }>({
    method: 'GET',
    url: '/api/v1/admin/storage/blob-groups',
  })
  return res.items ?? {}
}

export const upsertAdminStorageBlobGroup = (
  bearerToken: string,
  groupId: string,
  spec: BlobGroupSpec,
) =>
  apiRequest<TopologySnapshot>({
    method: 'PUT',
    url: `/api/v1/admin/storage/blob-groups/${encodeURIComponent(groupId)}`,
    bearerToken,
    data: spec,
  })

export const deleteAdminStorageBlobGroup = (bearerToken: string, groupId: string) =>
  apiRequest<TopologySnapshot>({
    method: 'DELETE',
    url: `/api/v1/admin/storage/blob-groups/${encodeURIComponent(groupId)}`,
    bearerToken,
  })

export async function listDatastoreGroups(): Promise<Record<string, DatastoreGroupSpec>> {
  const res = await apiRequest<{ items?: Record<string, DatastoreGroupSpec> }>({
    method: 'GET',
    url: openapiPath('/api/v1/admin/storage/datastore-groups'),
  })
  return res.items ?? {}
}

export const upsertDatastoreGroup = (
  bearerToken: string,
  groupId: string,
  spec: DatastoreGroupSpec,
) =>
  apiRequest<TopologySnapshot>({
    method: 'PUT',
    url: openapiPath('/api/v1/admin/storage/datastore-groups/{groupId}', { groupId }),
    bearerToken,
    data: spec,
  })

export const deleteDatastoreGroup = (bearerToken: string, groupId: string) =>
  apiRequest<TopologySnapshot>({
    method: 'DELETE',
    url: openapiPath('/api/v1/admin/storage/datastore-groups/{groupId}', { groupId }),
    bearerToken,
  })

export const promoteDatastoreStandby = (bearerToken: string, groupId: string) =>
  apiRequest<TopologySnapshot>({
    method: 'POST',
    url: openapiPath('/api/v1/admin/storage/datastore-groups/{groupId}/promote-standby', {
      groupId,
    }),
    bearerToken,
  })

export const previewAdminStorageMobility = (
  bearerToken: string,
  body: CreateMobilityJobInput,
) =>
  apiRequest<MobilityPreviewResult>({
    method: 'POST',
    url: '/api/v1/admin/storage/mobility/preview',
    bearerToken,
    data: body,
  })

export const createAdminStorageMobilityJob = (
  bearerToken: string,
  body: CreateMobilityJobInput,
) =>
  apiRequest<MobilityJobRecord>({
    method: 'POST',
    url: '/api/v1/admin/storage/mobility/jobs',
    bearerToken,
    data: body,
  })

export async function listAdminStorageMobilityJobs(params?: {
  status?: string
  kind?: string
  page?: number
  pageSize?: number
}): Promise<{ items: MobilityJobRecord[]; total: number }> {
  const res = await apiRequest<{ items?: MobilityJobRecord[]; total?: number } | MobilityJobRecord[]>({
    method: 'GET',
    url: '/api/v1/admin/storage/mobility/jobs',
    params: {
      status: params?.status || undefined,
      kind: params?.kind || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  const items = unwrapList(res)
  const total = !Array.isArray(res) && typeof res?.total === 'number' ? res.total : items.length
  return { items, total }
}

export const getAdminStorageMobilityJob = (jobId: string) =>
  apiRequest<MobilityJobRecord>({
    method: 'GET',
    url: `/api/v1/admin/storage/mobility/jobs/${encodeURIComponent(jobId)}`,
  })

export const pauseAdminStorageMobilityJob = (bearerToken: string, jobId: string) =>
  apiRequest<MobilityJobRecord>({
    method: 'POST',
    url: `/api/v1/admin/storage/mobility/jobs/${encodeURIComponent(jobId)}/pause`,
    bearerToken,
  })

export const resumeAdminStorageMobilityJob = (bearerToken: string, jobId: string) =>
  apiRequest<MobilityJobRecord>({
    method: 'POST',
    url: `/api/v1/admin/storage/mobility/jobs/${encodeURIComponent(jobId)}/resume`,
    bearerToken,
  })

export const cancelAdminStorageMobilityJob = (bearerToken: string, jobId: string) =>
  apiRequest<MobilityJobRecord>({
    method: 'POST',
    url: `/api/v1/admin/storage/mobility/jobs/${encodeURIComponent(jobId)}/cancel`,
    bearerToken,
  })

export const cutoverAdminStorageMobilityJob = (bearerToken: string, jobId: string) =>
  apiRequest<MobilityJobRecord>({
    method: 'POST',
    url: `/api/v1/admin/storage/mobility/jobs/${encodeURIComponent(jobId)}/cutover`,
    bearerToken,
  })

export const rollbackAdminStorageMobilityJob = (bearerToken: string, jobId: string) =>
  apiRequest<MobilityJobRecord>({
    method: 'POST',
    url: `/api/v1/admin/storage/mobility/jobs/${encodeURIComponent(jobId)}/rollback`,
    bearerToken,
  })

// ---------- Initial Setup & Runtime Overview ----------
export interface SetupDefaults {
  dataDir: string
  configPath: string
  dbMode: 'embedded' | 'mongodb' | 'postgres'
  embeddedPath: string
  dbName: string
  cacheMode: 'memory' | 'redis'
  storageDriver: 'local' | 's3'
  localRoot: string
  consoleUrlHint?: string
}

export interface SetupTimeoutPolicy {
  probePerStoreSeconds: number
  startupSeconds: number
  finalizeSeconds: number
  maxTimeoutSeconds: number
  cleanupGraceSeconds: number
}

export interface SetupStatus {
  configured: boolean
  mode: 'setup' | 'running'
  isLoopbackRequest: boolean
  requiresSetupToken: boolean
  sessionCookieSecure?: boolean
  dbMode?: string
  cacheMode?: string
  storageDriver?: string
  configuredAt?: string
  storeCount?: number
  roles?: RoleBindings
  defaults?: SetupDefaults
  defaultTopology?: TopologyDocument
  timeoutPolicy?: SetupTimeoutPolicy
}

export interface SetupProbeResult {
  ok: boolean
  code: string
  message: string
  latencyMs: number
  details?: Record<string, unknown>
}

export interface SetupDatabaseConfig {
  mode: 'embedded' | 'mongodb' | 'postgres'
  embeddedPath?: string
  uri?: string
  name?: string
  username?: string
  password?: string
  tlsCaBase64?: string
  tlsCertBase64?: string
  tlsKeyBase64?: string
}

export interface SetupCacheConfig {
  mode: 'memory' | 'redis'
  addr?: string
  password?: string
  db?: number
  keyPrefix?: string
}

export interface SetupObjectStorageConfig {
  driver: 'local' | 's3'
  localRoot?: string
  endpoint?: string
  bucket?: string
  region?: string
  accessKeyId?: string
  secretAccessKey?: string
  pathStyle?: boolean
  publicBaseUrl?: string
}

export interface SetupApplyPayload {
  timeoutSeconds?: number
  database?: SetupDatabaseConfig
  cache?: SetupCacheConfig
  objectStorage?: SetupObjectStorageConfig
  topology?: TopologyDocument
  admin: {
    email: string
    username: string
    password: string
    nickname?: string
  }
}

export interface SetupApplyResult {
  applied: boolean
  mode: 'running'
  adminCreated: boolean
  alreadyBootstrapped: boolean
  accountId?: string
  uid?: number
  sessionId?: string
  expiresAt?: string
}

function setupHeaders(setupToken?: string): Record<string, string> | undefined {
  const trimmed = setupToken?.trim()
  return trimmed ? { 'X-Kanri-Setup-Token': trimmed } : undefined
}

export interface BootstrapSnapshot {
  setup: SetupStatus
  bootstrapped: boolean
  siteConfig: import('./site-config').PublicSiteConfig | null
  session: {
    authenticated: boolean
    accountId?: string
    uid?: number
    sessionId?: string
    authMethod?: string
  }
  me: {
    profile: UserProfile
    settings?: Record<string, unknown>
  } | null
  permissions: {
    accountId: string
    roleNames: string[]
    permissions: string[]
    isSuperAdmin: boolean
  } | null
}

export const getBootstrapSnapshot = () =>
  apiRequest<BootstrapSnapshot>({
    method: 'GET',
    url: '/api/v1/bootstrap',
  })

export const getSetupStatus = () =>
  apiRequest<SetupStatus>({
    method: 'GET',
    url: '/api/v1/system/setup/status',
  })

export async function listSetupStorageDrivers(): Promise<DriverMeta[]> {
  const data = await apiRequest<DriverMeta[] | { items?: DriverMeta[] }>({
    method: 'GET',
    url: '/api/v1/system/setup/drivers',
  })
  return unwrapList(data)
}

export const probeSetupStorageStore = (body: { setupToken?: string; spec: StoreSpec }) =>
  apiRequest<StorageProbeResult>({
    method: 'POST',
    url: '/api/v1/system/setup/probe-store',
    headers: setupHeaders(body.setupToken),
    data: {
      setupToken: body.setupToken?.trim() || undefined,
      spec: body.spec,
    },
  })

export const testSetupDatabase = (database: SetupDatabaseConfig, setupToken?: string) =>
  apiRequest<SetupProbeResult>({
    method: 'POST',
    url: '/api/v1/system/setup/test-database',
    headers: setupHeaders(setupToken),
    data: { database },
  })

export const testSetupCache = (cache: SetupCacheConfig, setupToken?: string) =>
  apiRequest<SetupProbeResult>({
    method: 'POST',
    url: '/api/v1/system/setup/test-cache',
    headers: setupHeaders(setupToken),
    data: { cache },
  })

export const testSetupStorage = (objectStorage: SetupObjectStorageConfig, setupToken?: string) =>
  apiRequest<SetupProbeResult>({
    method: 'POST',
    url: '/api/v1/system/setup/test-storage',
    headers: setupHeaders(setupToken),
    data: { objectStorage },
  })

export const applySetup = (payload: SetupApplyPayload, setupToken?: string) =>
  apiRequest<SetupApplyResult>({
    method: 'POST',
    url: '/api/v1/system/setup/apply',
    headers: setupHeaders(setupToken),
    data: payload,
  })

// ---------- Webhooks (Global & Space) ----------
export interface WebhookSubscription {
  webhookId: string
  scope: 'global' | 'space' | string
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

interface WebhookCreateBody {
  name: string
  url: string
  events?: string[]
  enabled?: boolean
}

interface WebhookUpdateBody {
  name?: string
  url?: string
  events?: string[]
  enabled?: boolean
}

interface WebhookDeliveryQuery {
  page?: number
  pageSize?: number
  status?: string
  eventType?: string
}

function unwrapWebhooks(
  data: WebhookSubscription[] | { webhooks?: WebhookSubscription[]; items?: WebhookSubscription[] },
): WebhookSubscription[] {
  if (Array.isArray(data)) return data
  if (Array.isArray(data?.webhooks)) return data.webhooks
  return unwrapList(data)
}

function unwrapDeliveries(
  data:
    | WebhookDelivery[]
    | { deliveries?: WebhookDelivery[]; items?: WebhookDelivery[]; total?: number },
): { items: WebhookDelivery[]; total: number } {
  if (Array.isArray(data)) return { items: data, total: data.length }
  const items = Array.isArray(data?.deliveries) ? data.deliveries : unwrapList(data)
  const total = typeof data?.total === 'number' ? data.total : items.length
  return { items, total }
}

export async function listAdminWebhooks(params?: {
  scope?: 'global' | 'space' | 'all'
  spaceId?: string
}): Promise<WebhookSubscription[]> {
  const data = await apiRequest<
    WebhookSubscription[] | { webhooks?: WebhookSubscription[]; items?: WebhookSubscription[] }
  >({
    method: 'GET',
    url: '/api/v1/admin/webhooks',
    params: {
      scope: params?.scope || undefined,
      spaceId: params?.spaceId || undefined,
    },
  })
  return unwrapWebhooks(data)
}

export const createAdminWebhook = (body: WebhookCreateBody) =>
  apiRequest<WebhookSubscription>({
    method: 'POST',
    url: '/api/v1/admin/webhooks',
    data: body,
  })

export const updateAdminWebhook = (webhookId: string, body: WebhookUpdateBody) =>
  apiRequest<WebhookSubscription>({
    method: 'PATCH',
    url: `/api/v1/admin/webhooks/${encodeURIComponent(webhookId)}`,
    data: body,
  })

export const deleteAdminWebhook = (webhookId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/webhooks/${encodeURIComponent(webhookId)}`,
  })

export const rotateAdminWebhookSecret = (webhookId: string) =>
  apiRequest<WebhookSubscription>({
    method: 'POST',
    url: `/api/v1/admin/webhooks/${encodeURIComponent(webhookId)}/rotate-secret`,
  })

export const testAdminWebhook = (webhookId: string) =>
  apiRequest<WebhookDelivery>({
    method: 'POST',
    url: `/api/v1/admin/webhooks/${encodeURIComponent(webhookId)}/test`,
  })

export async function listAdminWebhookDeliveries(
  webhookId: string,
  params?: WebhookDeliveryQuery,
): Promise<{ items: WebhookDelivery[]; total: number }> {
  const data = await apiRequest<
    | WebhookDelivery[]
    | { deliveries?: WebhookDelivery[]; items?: WebhookDelivery[]; total?: number }
  >({
    method: 'GET',
    url: `/api/v1/admin/webhooks/${encodeURIComponent(webhookId)}/deliveries`,
    params: {
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
      status: params?.status || undefined,
      eventType: params?.eventType || undefined,
    },
  })
  return unwrapDeliveries(data)
}

export const redeliverAdminWebhookDelivery = (webhookId: string, deliveryId: string) =>
  apiRequest<WebhookDelivery>({
    method: 'POST',
    url: `/api/v1/admin/webhooks/${encodeURIComponent(webhookId)}/deliveries/${encodeURIComponent(deliveryId)}/redeliver`,
  })

export async function listSpaceWebhooks(spaceId: string): Promise<WebhookSubscription[]> {
  const data = await apiRequest<
    WebhookSubscription[] | { webhooks?: WebhookSubscription[]; items?: WebhookSubscription[] }
  >({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks`,
  })
  return unwrapWebhooks(data)
}

export const createSpaceWebhook = (spaceId: string, body: WebhookCreateBody) =>
  apiRequest<WebhookSubscription>({
    method: 'POST',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks`,
    data: body,
  })

export const updateSpaceWebhook = (spaceId: string, webhookId: string, body: WebhookUpdateBody) =>
  apiRequest<WebhookSubscription>({
    method: 'PATCH',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}`,
    data: body,
  })

export const deleteSpaceWebhook = (spaceId: string, webhookId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}`,
  })

export const rotateSpaceWebhookSecret = (spaceId: string, webhookId: string) =>
  apiRequest<WebhookSubscription>({
    method: 'POST',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/rotate-secret`,
  })

export const testSpaceWebhook = (spaceId: string, webhookId: string) =>
  apiRequest<WebhookDelivery>({
    method: 'POST',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/test`,
  })

export async function listSpaceWebhookDeliveries(
  spaceId: string,
  webhookId: string,
  params?: WebhookDeliveryQuery,
): Promise<{ items: WebhookDelivery[]; total: number }> {
  const data = await apiRequest<
    | WebhookDelivery[]
    | { deliveries?: WebhookDelivery[]; items?: WebhookDelivery[]; total?: number }
  >({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/deliveries`,
    params: {
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
      status: params?.status || undefined,
      eventType: params?.eventType || undefined,
    },
  })
  return unwrapDeliveries(data)
}

export const redeliverSpaceWebhookDelivery = (
  spaceId: string,
  webhookId: string,
  deliveryId: string,
) =>
  apiRequest<WebhookDelivery>({
    method: 'POST',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/webhooks/${encodeURIComponent(webhookId)}/deliveries/${encodeURIComponent(deliveryId)}/redeliver`,
  })

// ---------- Cross-Space Share Governance ----------
export interface AdminShareItem {
  shareId: string
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  nodeKind?: 'file' | 'folder' | string
  mode: string
  accessScope: 'public' | 'internal' | string
  hasPassword: boolean
  active: boolean
  attachmentNodeIds?: string[]
  revision?: number
  expiresAt?: string | null
  maxViews?: number
  viewCount: number
  createdBy: string
  createdAt: string
  revokedAt?: string | null
}

export async function listAdminShares(params?: {
  spaceId?: string
  createdBy?: string
  accessScope?: 'public' | 'internal' | ''
  status?: 'active' | 'revoked' | 'expired' | 'all' | ''
  hasPassword?: boolean
  expiresBefore?: string
  minViews?: number
  q?: string
  page?: number
  pageSize?: number
}): Promise<{ items: AdminShareItem[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<AdminShareItem[] | { items?: AdminShareItem[] }>({
    method: 'GET',
    url: '/api/v1/admin/shares',
    params: {
      spaceId: params?.spaceId || undefined,
      createdBy: params?.createdBy || undefined,
      accessScope: params?.accessScope || undefined,
      status: params?.status || undefined,
      hasPassword: params?.hasPassword === undefined ? undefined : String(params.hasPassword),
      expiresBefore: params?.expiresBefore || undefined,
      minViews: params?.minViews !== undefined && params.minViews > 0 ? params.minViews : undefined,
      q: params?.q || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 25,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const revokeAdminShare = (shareId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/shares/${encodeURIComponent(shareId)}`,
  })

export const bulkRevokeAdminShares = (shareIds: string[]) =>
  apiRequest<{ revokedCount: number; failedIds: string[] }>({
    method: 'POST',
    url: '/api/v1/admin/shares/revoke-bulk',
    data: { shareIds },
  })

// ---------- DLP IP Tester & Protected Nodes ----------
export interface DlpIpTestResult {
  clientIp: string
  scope: 'download' | 'sync' | string
  allowed: boolean
  matchedRule?: string
  matchKind?: string
  reason?: string
}

export interface DlpProtectedNode {
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  nodeKind?: string
  inheritParent: boolean
  requireStepUp2FA: boolean
  approvalRequired: boolean
  allowedCidrs: string[]
  updatedBy?: string
  updatedAt?: string
}

export const testDlpIp = (body: {
  clientIp: string
  scope: 'download' | 'sync'
  nodeAllowedCidrs?: string[]
  allowedCidrs?: string[]
  deniedCidrs?: string[]
  trustedInternalCidrs?: string[]
}) =>
  apiRequest<DlpIpTestResult>({
    method: 'POST',
    url: '/api/v1/admin/dlp/ip-test',
    data: body,
  })

export async function listDlpProtectedNodes(params?: {
  spaceId?: string
  filter?: 'all' | 'step_up' | 'approval' | 'ip_restricted' | 'broken_inheritance'
  page?: number
  pageSize?: number
}): Promise<{ items: DlpProtectedNode[]; total: number; page: number; pageSize: number }> {
  const res = await apiRequest<
    | DlpProtectedNode[]
    | { items?: DlpProtectedNode[]; total?: number; page?: number; pageSize?: number }
  >({
    method: 'GET',
    url: '/api/v1/admin/dlp/protected-nodes',
    params: {
      spaceId: params?.spaceId || undefined,
      filter: params?.filter || 'all',
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 25,
    },
  })
  const items = unwrapList(res)
  const total = !Array.isArray(res) && typeof res?.total === 'number' ? res.total : items.length
  const page = !Array.isArray(res) && typeof res?.page === 'number' ? res.page : (params?.page ?? 1)
  const pageSize =
    !Array.isArray(res) && typeof res?.pageSize === 'number'
      ? res.pageSize
      : (params?.pageSize ?? 25)
  return { items, total, page, pageSize }
}

// ---------- Cross-Space Approvals & Document Locks ----------
interface ApprovalVote {
  accountId: string
  reviewNote?: string
  approvedAt: string
}

interface ApprovalStage {
  index: number
  name?: string
  status: string
  reviewerAccountIds: string[]
  requiredApprovals: number
  approvals: ApprovalVote[]
  slaHours?: number
  dueAt?: string
  escalatedAt?: string | null
  escalatedTo?: string[]
  completedAt?: string | null
}

export interface AdminApprovalItem {
  requestId: string
  spaceId: string
  spaceName?: string
  nodeId?: string
  nodeName?: string
  parentId?: string
  targetName?: string
  baseVersionNo?: number
  title?: string
  changeNote?: string
  status: 'pending' | 'approved' | 'rejected' | 'withdrawn' | 'expired' | string
  submitterAccountId: string
  reviewerAccountIds?: string[]
  requiredApprovals?: number
  approvals?: ApprovalVote[]
  stages?: ApprovalStage[]
  currentStageIndex?: number
  escalationCount?: number
  lastRemindedAt?: string | null
  remindCount?: number
  decidedBy?: string
  reviewNote?: string
  expiresAt?: string
  createdAt: string
  updatedAt: string
  decidedAt?: string | null
}

export interface ApprovalDiff {
  requestId: string
  nodeId?: string
  baseVersionNo?: number
  lines: Array<{
    op: string
    text: string
    oldLine?: number
    newLine?: number
  }>
}

export interface AdminLockItem {
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  holderId: string
  kind: 'exclusive' | 'advisory' | string
  reason?: string
  acquiredAt: string
  renewedAt?: string
  expiresAt: string
}

export async function listAdminApprovals(params?: {
  spaceId?: string
  status?: string
  overdueOnly?: boolean
  escalatedOnly?: boolean
  submitterAccountId?: string
  reviewerAccountId?: string
  page?: number
  pageSize?: number
}): Promise<{ items: AdminApprovalItem[]; summary?: ApprovalSummary; page?: PageMeta }> {
  const res = await apiRequestWithMeta<
    AdminApprovalItem[] | { items?: AdminApprovalItem[]; summary?: ApprovalSummary }
  >({
    method: 'GET',
    url: '/api/v1/admin/approvals',
    params: {
      spaceId: params?.spaceId || undefined,
      status: params?.status || undefined,
      overdueOnly: params?.overdueOnly ? 'true' : undefined,
      escalatedOnly: params?.escalatedOnly ? 'true' : undefined,
      submitterAccountId: params?.submitterAccountId || undefined,
      reviewerAccountId: params?.reviewerAccountId || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 25,
    },
  })
  const summary =
    !Array.isArray(res.data) && res.data && 'summary' in res.data ? res.data.summary : undefined
  return { items: unwrapList(res.data), summary, page: res.page }
}

export const getAdminApprovalDiff = (requestId: string) =>
  apiRequest<ApprovalDiff>({
    method: 'GET',
    url: `/api/v1/admin/approvals/${encodeURIComponent(requestId)}/diff`,
  })

export const remindAdminApproval = (requestId: string, note?: string) =>
  apiRequest<AdminApprovalItem>({
    method: 'POST',
    url: `/api/v1/admin/approvals/${encodeURIComponent(requestId)}/remind`,
    data: note?.trim() ? { note: note.trim() } : {},
  })

export const delegateAdminApproval = (
  requestId: string,
  body: { fromAccountId?: string; toAccountId: string; reason?: string },
) =>
  apiRequest<AdminApprovalItem>({
    method: 'POST',
    url: `/api/v1/admin/approvals/${encodeURIComponent(requestId)}/delegate`,
    data: body,
  })

export async function listAdminLocks(params?: {
  spaceId?: string
  holderId?: string
  kind?: 'exclusive' | 'advisory' | ''
  page?: number
  pageSize?: number
  sortBy?: 'acquiredAt' | 'expiresAt'
  sortOrder?: 'asc' | 'desc'
}): Promise<{ items: AdminLockItem[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<AdminLockItem[] | { items?: AdminLockItem[] }>({
    method: 'GET',
    url: '/api/v1/admin/locks',
    params: {
      spaceId: params?.spaceId || undefined,
      holderId: params?.holderId || undefined,
      kind: params?.kind || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 25,
      sortBy: params?.sortBy || undefined,
      sortOrder: params?.sortOrder || undefined,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const forceUnlockAdminLock = (spaceId: string, nodeId: string, reason?: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/locks/${encodeURIComponent(spaceId)}/${encodeURIComponent(nodeId)}`,
    params: reason?.trim() ? { reason: reason.trim() } : undefined,
    data: reason?.trim() ? { reason: reason.trim() } : undefined,
  })

// ---------- Preview, Watermark, OCR & Notifications/Push/IM Diagnostics ----------
export interface AdminPreviewFormatSupportEntry {
  extension: string
  group: string
  enabled: boolean
  extractText: boolean
  builtinPdf: boolean
  externalPdf: boolean
  structuredViewer: boolean
  clientNative: boolean
  engines?: string[]
}

export interface AdminPreviewStatus {
  enabled: boolean
  externalConfigured: boolean
  externalEnabled: boolean
  externalUrl: string
  conversionStrategy?: string
  libreofficeConfigured?: boolean
  libreofficeBinPath?: string
  rasterizerDriver?: string
  secureRasterMode?: string
  officeClientViewerMode?: string
  watermarkDeliveryMode?: string
  gotenbergImageMaxDpi?: number
  gotenbergImageQuality?: number
  cacheEnabled?: boolean
  linearizerAvailable?: boolean
  sheetSnapshotCount?: number
  rasterPageCount?: number
  cjkFontConfigured: boolean
  watermarkEnabled: boolean
  watermarkTiled: boolean
  watermarkOpacity: number
  watermarkRotation: number
  watermarkFontSize: number
  ocrEnabled: boolean
  ocrDriver: string
  artifactCount: number
  artifactTotalBytes: number
  failedCount?: number
  byEngine?: Record<string, number>
  byStatus?: Record<string, number>
  formatMatrix?: AdminPreviewFormatSupportEntry[]
}

export interface AdminPreviewExternalProbeResult {
  configured: boolean
  healthy: boolean
  statusCode?: number
  latencyMs: number
  engine?: string
  version?: string
  message?: string
  submodules?: Record<string, string>
}

export interface AdminPreviewFailedItem {
  sourceSha256: string
  status: string
  converterEngine?: string
  errorCode?: string
  errorDetail?: string
  sourceFilename?: string
  sourceMimeType?: string
  updatedAt?: string
}

export interface AdminPreviewFailedPage {
  items: AdminPreviewFailedItem[]
  total: number
}

export interface AdminPreviewPurgeResult {
  deletedCount: number
}

export interface AdminPreviewRetryResult {
  retriedCount: number
}

export interface AdminPreviewSmokeTestResult {
  format: string
  filename: string
  healthy: boolean
  engine: string
  engineVersion?: string
  latencyMs: number
  pageCount: number
  pdfSizeBytes: number
  extractedTextSnippet?: string
  previewDataBase64?: string
  errorCode?: string
  message?: string
  warnings?: string[]
}

export interface AdminPreviewOcrProbeResult {
  driver: string
  healthy: boolean
  latencyMs: number
  sampleOut?: string
  message?: string
}

export interface AdminWatermarkSampleResult {
  mimeType: string
  dataBase64: string
  width: number
  height: number
  text: string
}

export interface AdminNotificationsStatus {
  vapidConfigured: boolean
  vapidPublicKey?: string
  fcmConfigured: boolean
  apnsConfigured: boolean
  apnsProduction?: boolean
  mobileGatewayConfigured: boolean
  inAppEnabled: boolean
  emailEnabled: boolean
  pushEnabled: boolean
  imEnabled: boolean
  imChannelCount: number
  imEnabledChannelCount: number
  activePushDeviceCount: number
  digestPendingCount: number
  digestIntervalMinutes?: number
  defaultQuietHoursTimezone?: string
  retentionDays?: number
  maxPerUser?: number
  maxImChannels?: number
}

export interface AdminVapidKeypairResult {
  vapidPublicKey: string
  vapidPrivateKey: string
  vapidSubject?: string
  applied: boolean
}

export interface AdminNotificationDeliveryAttempt {
  deviceId?: string
  channelId?: string
  channel: string
  delivered: boolean
  expired?: boolean
  statusCode?: number
  latencyMs?: number
  errorText?: string
}

export interface AdminPushTestResult {
  attempted: number
  delivered: number
  failed: number
  results: AdminNotificationDeliveryAttempt[]
}

export type AdminImProvider = 'feishu' | 'dingtalk' | 'wecom' | 'slack' | 'teams'

export interface AdminImChannel {
  channelId: string
  name: string
  provider: AdminImProvider | string
  webhookUrl: string
  hasSecret: boolean
  spaceId?: string
  events: string[]
  enabled: boolean
  lastStatus?: string
  lastError?: string
  lastSentAt?: string | null
  createdAt: string
  updatedAt: string
}

export const getAdminPreviewStatus = () =>
  apiRequest<AdminPreviewStatus>({
    method: 'GET',
    url: '/api/v1/admin/preview/status',
  })

export const probeAdminPreviewExternal = (body?: {
  externalServiceUrl?: string
  externalServiceToken?: string
  externalTimeoutSeconds?: number
  allowedInternalCidrs?: string[]
}) =>
  apiRequest<AdminPreviewExternalProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/preview/probe',
    data: body ?? {},
  })

export const probeAdminPreviewLibreOffice = (body?: { libreofficeBinPath?: string }) =>
  apiRequest<AdminPreviewExternalProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/preview/libreoffice/probe',
    data: body ?? {},
  })

export const probeAdminPreviewRasterizer = (body?: {
  driver?: string
  binPath?: string
  endpoint?: string
  token?: string
  allowedInternalCidrs?: string[]
}) =>
  apiRequest<AdminPreviewExternalProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/preview/rasterizer/probe',
    data: body ?? {},
  })

export const listAdminPreviewFailed = (limit = 50) =>
  apiRequest<AdminPreviewFailedPage>({
    method: 'GET',
    url: '/api/v1/admin/preview/failed',
    params: { limit },
  })

export const purgeAdminPreviewArtifacts = (scope: 'builtin_only' | 'failed_only' | 'all') =>
  apiRequest<AdminPreviewPurgeResult>({
    method: 'POST',
    url: '/api/v1/admin/preview/purge',
    data: { scope },
  })

export const retryAdminPreviewFailed = (limit = 50) =>
  apiRequest<AdminPreviewRetryResult>({
    method: 'POST',
    url: '/api/v1/admin/preview/retry-failed',
    data: { limit },
  })

export const runAdminPreviewSmokeTest = (body?: {
  format?: 'docx' | 'xlsx' | 'pptx' | string
  filename?: string
  dataBase64?: string
}) =>
  apiRequest<AdminPreviewSmokeTestResult>({
    method: 'POST',
    url: '/api/v1/admin/preview/smoke-test',
    data: body ?? {},
  })

export const probeAdminPreviewOcr = (body?: {
  driver?: 'disabled' | 'http' | 'tesseract_cli' | string
  endpoint?: string
  apiToken?: string
  httpFormat?: 'multipart' | 'json_base64' | string
  acceptsPdf?: boolean
  tesseractBin?: string
  languages?: string
  timeoutSeconds?: number
  allowedInternalCidrs?: string[]
}) =>
  apiRequest<AdminPreviewOcrProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/preview/ocr/probe',
    data: body ?? {},
  })

export const generateAdminWatermarkSample = (body?: {
  text?: string
  opacity?: number
  rotation?: number
  fontSize?: number
  tiled?: boolean
}) =>
  apiRequest<AdminWatermarkSampleResult>({
    method: 'POST',
    url: '/api/v1/admin/preview/watermark-sample',
    data: body ?? {},
  })

export interface AdminOfficeEditorHealthSnapshot {
  providerId: string
  configured: boolean
  healthy: boolean
  circuitState: 'closed' | 'half_open' | 'open' | string
  latencyMs?: number
  lastError?: string
  checkedAtUnix?: number
}

export interface AdminOfficeEditorStatus {
  enabled: boolean
  provider: string
  editableFormats: string[]
  maxFileSizeMb: number
  autoLockMode: 'exclusive' | 'advisory' | 'none' | string
  conflictPolicy: 'save_conflict_copy' | 'reject' | string
  activeSessions: number
  health: AdminOfficeEditorHealthSnapshot
}

export interface AdminOfficeEditorProbeResult {
  providerId: string
  configured: boolean
  reachable: boolean
  circuitState: 'closed' | 'half_open' | 'open' | string
  latencyMs: number
  statusCode?: number
  message?: string
}

export const getAdminOfficeEditorStatus = () =>
  apiRequest<AdminOfficeEditorStatus>({
    method: 'GET',
    url: '/api/v1/admin/office-editor/status',
  })

export const probeAdminOfficeEditor = (body?: { force?: boolean }) =>
  apiRequest<AdminOfficeEditorProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/office-editor/probe',
    data: body ?? { force: true },
  })

export const getAdminNotificationsStatus = () =>
  apiRequest<AdminNotificationsStatus>({
    method: 'GET',
    url: '/api/v1/admin/notifications/status',
  })

export const generateAdminVapidKeys = (body?: { apply?: boolean; subject?: string }) =>
  apiRequest<AdminVapidKeypairResult>({
    method: 'POST',
    url: '/api/v1/admin/notifications/vapid/generate',
    data: body ?? {},
  })

export const testAdminPush = (body?: {
  deviceId?: string
  title?: string
  body?: string
  subscription?: {
    channel?: string
    platform?: string
    endpoint: string
    p256dh?: string
    authSecret?: string
  }
}) =>
  apiRequest<AdminPushTestResult>({
    method: 'POST',
    url: '/api/v1/admin/notifications/push/test',
    data: body ?? {},
  })

export async function listAdminImChannels(spaceId?: string): Promise<AdminImChannel[]> {
  const data = await apiRequest<AdminImChannel[] | { items?: AdminImChannel[] }>({
    method: 'GET',
    url: '/api/v1/admin/notifications/im-channels',
    params: spaceId ? { spaceId } : undefined,
  })
  return unwrapList(data)
}

export const createAdminImChannel = (body: {
  name: string
  provider: AdminImProvider
  webhookUrl: string
  secret?: string
  spaceId?: string
  events?: string[]
  enabled?: boolean
}) =>
  apiRequest<AdminImChannel>({
    method: 'POST',
    url: '/api/v1/admin/notifications/im-channels',
    data: body,
  })

export const updateAdminImChannel = (
  channelId: string,
  body: {
    name?: string
    provider?: AdminImProvider
    webhookUrl?: string
    secret?: string
    spaceId?: string
    events?: string[]
    enabled?: boolean
  },
) =>
  apiRequest<AdminImChannel>({
    method: 'PATCH',
    url: `/api/v1/admin/notifications/im-channels/${encodeURIComponent(channelId)}`,
    data: body,
  })

export const deleteAdminImChannel = (channelId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/notifications/im-channels/${encodeURIComponent(channelId)}`,
  })

export const testAdminImChannel = (channelId: string, body?: { title?: string; body?: string }) =>
  apiRequest<AdminNotificationDeliveryAttempt>({
    method: 'POST',
    url: `/api/v1/admin/notifications/im-channels/${encodeURIComponent(channelId)}/test`,
    data: body ?? {},
  })

// --- Enterprise Identity Federation, Guests, Service Accounts, Registration & Memorialize ---

export interface IdentityVendorPreset {
  preset: string
  label: string
  kind: 'oidc' | 'saml' | 'ldap' | string
  defaultIssuer?: string
  scopes?: string[]
  emailClaim: string
  nameClaim: string
  groupsClaim: string
}

export interface IdentityProvider {
  providerId: string
  kind: 'oidc' | 'saml' | 'ldap'
  preset?: string
  name: string
  enabled: boolean
  issuerUrl?: string
  clientId?: string
  hasClientSecret?: boolean
  scopes?: string[]
  redirectUrl?: string
  samlMetadataUrl?: string
  hasSamlIdpCert?: boolean
  samlSsoUrl?: string
  samlEntityId?: string
  ldapUrl?: string
  ldapBindDn?: string
  hasLdapPassword?: boolean
  ldapBaseDn?: string
  ldapUserFilter?: string
  ldapGroupFilter?: string
  ldapUseTls?: boolean
  emailClaim?: string
  nameClaim?: string
  groupsClaim?: string
  departmentClaim?: string
  roleMapping?: Record<string, string[]>
  autoProvision: boolean
  allowedCidrs?: string[]
  createdAt?: number
  updatedAt?: number
}

export interface IdentityProviderPayload {
  kind: 'oidc' | 'saml' | 'ldap'
  preset?: string
  name: string
  enabled: boolean
  issuerUrl?: string
  clientId?: string
  clientSecret?: string
  scopes?: string[]
  redirectUrl?: string
  samlMetadataUrl?: string
  samlIdpCertPem?: string
  samlSsoUrl?: string
  samlEntityId?: string
  ldapUrl?: string
  ldapBindDn?: string
  ldapBindPassword?: string
  ldapBaseDn?: string
  ldapUserFilter?: string
  ldapGroupFilter?: string
  ldapUseTls?: boolean
  emailClaim?: string
  nameClaim?: string
  groupsClaim?: string
  departmentClaim?: string
  roleMapping?: Record<string, string[]>
  autoProvision: boolean
  allowedCidrs?: string[]
}

export interface IdentityProviderTestResult {
  ok: boolean
  sampleEntries?: number
  errorCode?: string
}

export interface LDAPSyncResult {
  usersSynced: number
  groupsSynced: number
}

export interface IdentitySyncLog {
  logId: string
  source: string
  action: string
  target: string
  status: string
  message: string
  createdAt: number
}

export interface SCIMToken {
  tokenId: string
  name: string
  tokenPrefix: string
  enabled: boolean
  lastUsedAt?: number
  createdBy?: string
  createdAt: number
  revokedAt?: number
}

export interface CreatedSCIMToken {
  tokenId: string
  name: string
  tokenPrefix: string
  token: string
  createdAt: number
}

export interface ExternalGuest {
  guestId: string
  accountId: string
  uid: number
  email: string
  domain: string
  nickname?: string
  invitedBy?: string
  spaceIds?: string[]
  requireMfa: boolean
  status: 'active' | 'expired' | 'revoked' | string
  expiresAt: number
  createdAt: number
  updatedAt: number
}

export interface ServiceAccount {
  serviceAccountId: string
  name: string
  description?: string
  clientId: string
  secretPrefix: string
  scopes: string[]
  enabled: boolean
  createdBy?: string
  lastUsedAt?: number
  createdAt: number
  revokedAt?: number
}

export interface CreatedServiceAccount extends ServiceAccount {
  clientSecret: string
}

export interface RotatedServiceAccountSecret {
  serviceAccountId: string
  secretPrefix: string
  clientSecret: string
}

export interface RegistrationPolicyView {
  mode: 'open' | 'invite_only' | 'quiz_pass' | 'closed' | string
  updatedAt?: string
}

export interface EntranceQuizQuestion {
  questionId: string
  prompt: string
  options: string[]
  correctIndex?: number
  active?: boolean
}

export interface MemorializeResult {
  accountId: string
  uid: number
  lifecycleState: string
  memorializedAt?: string
  memorialReason?: string
  memorialCommentPolicy?: string
}

export async function listIdentityPresets(): Promise<IdentityVendorPreset[]> {
  const data = await apiRequest<{ items?: IdentityVendorPreset[] }>({
    method: 'GET',
    url: '/api/v1/admin/identity/presets',
  })
  return unwrapList(data)
}

export async function listIdentityProviders(): Promise<IdentityProvider[]> {
  const data = await apiRequest<{ items?: IdentityProvider[] }>({
    method: 'GET',
    url: '/api/v1/admin/identity/providers',
  })
  return unwrapList(data)
}

export const createIdentityProvider = (body: IdentityProviderPayload) =>
  apiRequest<IdentityProvider>({
    method: 'POST',
    url: '/api/v1/admin/identity/providers',
    data: body,
  })

export const updateIdentityProvider = (providerId: string, body: IdentityProviderPayload) =>
  apiRequest<IdentityProvider>({
    method: 'PUT',
    url: `/api/v1/admin/identity/providers/${encodeURIComponent(providerId)}`,
    data: body,
  })

export const deleteIdentityProvider = (providerId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/identity/providers/${encodeURIComponent(providerId)}`,
  })

export const testIdentityProvider = (providerId: string) =>
  apiRequest<IdentityProviderTestResult>({
    method: 'POST',
    url: `/api/v1/admin/identity/providers/${encodeURIComponent(providerId)}/test`,
  })

export const syncLDAPProvider = (providerId: string) =>
  apiRequest<LDAPSyncResult>({
    method: 'POST',
    url: `/api/v1/admin/identity/providers/${encodeURIComponent(providerId)}/sync`,
  })

export async function listIdentitySyncLogs(limit = 50): Promise<IdentitySyncLog[]> {
  const data = await apiRequest<{ items?: IdentitySyncLog[] }>({
    method: 'GET',
    url: '/api/v1/admin/identity/sync-logs',
    params: { limit },
  })
  return unwrapList(data)
}

export async function listSCIMTokens(): Promise<SCIMToken[]> {
  const data = await apiRequest<{ items?: SCIMToken[] }>({
    method: 'GET',
    url: '/api/v1/admin/identity/scim/tokens',
  })
  return unwrapList(data)
}

export const createSCIMToken = (name: string) =>
  apiRequest<CreatedSCIMToken>({
    method: 'POST',
    url: '/api/v1/admin/identity/scim/tokens',
    data: { name },
  })

export const revokeSCIMToken = (tokenId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/identity/scim/tokens/${encodeURIComponent(tokenId)}`,
  })

export async function listExternalGuests(): Promise<ExternalGuest[]> {
  const data = await apiRequest<{ items?: ExternalGuest[] }>({
    method: 'GET',
    url: '/api/v1/admin/identity/guests',
  })
  return unwrapList(data)
}

export const createExternalGuest = (body: {
  email: string
  nickname?: string
  spaceIds?: string[]
  expiryDays?: number
  requireMfa?: boolean
}) =>
  apiRequest<ExternalGuest>({
    method: 'POST',
    url: '/api/v1/admin/identity/guests',
    data: body,
  })

export const updateExternalGuest = (
  guestId: string,
  body: { spaceIds?: string[]; extendDays?: number; requireMfa?: boolean },
) =>
  apiRequest<ExternalGuest>({
    method: 'PATCH',
    url: `/api/v1/admin/identity/guests/${encodeURIComponent(guestId)}`,
    data: body,
  })

export const revokeExternalGuest = (guestId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/identity/guests/${encodeURIComponent(guestId)}`,
  })

export async function listServiceAccounts(): Promise<ServiceAccount[]> {
  const data = await apiRequest<{ items?: ServiceAccount[] }>({
    method: 'GET',
    url: '/api/v1/admin/identity/service-accounts',
  })
  return unwrapList(data)
}

export const createServiceAccount = (body: {
  name: string
  description?: string
  scopes: string[]
}) =>
  apiRequest<CreatedServiceAccount>({
    method: 'POST',
    url: '/api/v1/admin/identity/service-accounts',
    data: body,
  })

export const rotateServiceAccountSecret = (saId: string) =>
  apiRequest<RotatedServiceAccountSecret>({
    method: 'POST',
    url: `/api/v1/admin/identity/service-accounts/${encodeURIComponent(saId)}/rotate-secret`,
  })

export const revokeServiceAccount = (saId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/identity/service-accounts/${encodeURIComponent(saId)}`,
  })

export const getRegistrationPolicy = () =>
  apiRequest<RegistrationPolicyView>({
    method: 'GET',
    url: '/api/v1/auth/registration-policy',
  })

export const updateRegistrationPolicy = (mode: 'open' | 'invite_only' | 'quiz_pass' | 'closed') =>
  apiRequest<RegistrationPolicyView>({
    method: 'PUT',
    url: '/api/v1/admin/auth/registration-policy',
    data: { mode },
  })

export async function getEntranceQuiz(): Promise<EntranceQuizQuestion[]> {
  const data = await apiRequest<{ questions?: EntranceQuizQuestion[] }>({
    method: 'GET',
    url: '/api/v1/auth/entrance-quiz',
  })
  return data.questions ?? []
}

export const updateEntranceQuizBank = (
  questions: Array<{
    questionId: string
    prompt: string
    options: string[]
    correctIndex: number
    active: boolean
  }>,
) =>
  apiRequest<{ questions?: EntranceQuizQuestion[] }>({
    method: 'PUT',
    url: '/api/v1/admin/auth/entrance-quiz',
    data: { questions },
  })

export const memorializeUserAccount = (
  uid: number,
  body?: { reason?: string; commentPolicy?: string },
) =>
  apiRequest<MemorializeResult>({
    method: 'POST',
    url: `/api/v1/admin/users/${uid}/memorialize`,
    data: body ?? {},
  })

export const unmemorializeUserAccount = (uid: number) =>
  apiRequest<MemorializeResult>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${uid}/memorialize`,
  })

// --- Content DLP Scanner, Antivirus Gate & Quarantine ---

export interface DlpScanFinding {
  rule: string
  category: string
  severity: string
  snippet?: string
}

export interface DlpScanEvent {
  eventId: string
  scanner: string
  sha256: string
  filename?: string
  mimeType?: string
  sizeBytes: number
  actorId?: string
  action: 'allow' | 'alert' | 'block' | 'quarantine' | string
  summary: string
  findings?: DlpScanFinding[]
  createdAt: number
}

export interface DlpAvProbeResult {
  ok: boolean
  provider: string
  endpoint: string
  version?: string
  latencyMs: number
  error?: string
}

export interface DlpQuarantinedBlob {
  sha256: string
  sizeBytes: number
  mimeType?: string
  reason?: string
  createdBy?: string
  createdAt: number
  updatedAt: number
}

export async function listDlpScanEvents(params?: {
  scanner?: string
  action?: string
  limit?: number
}): Promise<DlpScanEvent[]> {
  const data = await apiRequest<{ items?: DlpScanEvent[] }>({
    method: 'GET',
    url: '/api/v1/admin/dlp/scans',
    params,
  })
  return unwrapList(data)
}

export const probeDlpAntivirus = (body?: { provider?: string; endpoint?: string }) =>
  apiRequest<DlpAvProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/dlp/av/probe',
    data: body ?? {},
  })

export async function listDlpQuarantine(limit = 50): Promise<DlpQuarantinedBlob[]> {
  const data = await apiRequest<{ items?: DlpQuarantinedBlob[] }>({
    method: 'GET',
    url: '/api/v1/admin/dlp/quarantine',
    params: { limit },
  })
  return unwrapList(data)
}

export const releaseDlpQuarantineBlob = (sha256: string) =>
  apiRequest<{ sha256: string; status: string }>({
    method: 'POST',
    url: `/api/v1/admin/dlp/quarantine/${encodeURIComponent(sha256)}/release`,
  })

export const purgeDlpQuarantineBlob = (sha256: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/dlp/quarantine/${encodeURIComponent(sha256)}`,
  })

// --- AI Knowledge Engine (Hybrid Semantic Search & RAG) ---

export interface AdminAIStats {
  totalChunks: number
  indexedDocuments: number
  indexedSpaces: number
}

export interface AdminAIUsageRow {
  accountId: string
  day: string
  promptTokens: number
  completionTokens: number
  totalTokens: number
  requests: number
}

export interface AdminAIStatus {
  enabled: boolean
  chatProvider: string
  chatModel: string
  embeddingProvider: string
  embeddingModel: string
  vectorBackend: string
  redactPiiBeforeLlm: boolean
  dailyTokenQuotaPerUser: number
  stats: AdminAIStats
  todayUsage: AdminAIUsageRow[]
}

export interface AdminAIProbeResult {
  chatOk: boolean
  chatError?: string
  embeddingOk: boolean
  embeddingError?: string
  vectorOk: boolean
  vectorError?: string
  latencyMs: number
}

export interface AdminAIReindexResult {
  queued: boolean
  jobId?: string
  indexedDocuments?: number
}

export const getAdminAIStatus = () =>
  apiRequest<AdminAIStatus>({
    method: 'GET',
    url: '/api/v1/admin/ai/status',
  })

export const probeAdminAIProviders = () =>
  apiRequest<AdminAIProbeResult>({
    method: 'POST',
    url: '/api/v1/admin/ai/probe',
  })

export const triggerAdminAIReindex = (spaceId?: string) =>
  apiRequest<AdminAIReindexResult>({
    method: 'POST',
    url: '/api/v1/admin/ai/reindex',
    data: spaceId ? { spaceId } : {},
  })

// --- User Feedback Triage ---

export type FeedbackStatus = 'open' | 'triaging' | 'in_progress' | 'resolved' | 'closed' | 'wont_fix'
export type FeedbackPriority = 'low' | 'medium' | 'high' | 'urgent'

export interface FeedbackAttachment {
  blobHash: string
  filename: string
  mimeType: string
  sizeBytes: number
}

export interface FeedbackClientContext {
  app?: string
  appVersion?: string
  pageUrl?: string
  spaceId?: string
  nodeId?: string
  locale?: string
  viewport?: string
  userAgent?: string
}

export interface FeedbackActorSummary {
  accountId: string
  username?: string
  nickname?: string
  avatar?: string
}

export interface AdminFeedbackItem {
  feedbackId: string
  ticketCode: string
  reporterAccountId: string
  reporter?: FeedbackActorSummary
  category: string
  priority: FeedbackPriority | string
  status: FeedbackStatus | string
  title: string
  description: string
  attachments: FeedbackAttachment[]
  clientContext?: FeedbackClientContext
  assigneeAccountId?: string
  assignee?: FeedbackActorSummary
  tags: string[]
  replyCount: number
  lastReplyAt?: string
  resolutionNote?: string
  resolvedAt?: string
  closedAt?: string
  createdAt: string
  updatedAt: string
}

export interface AdminFeedbackReply {
  replyId: string
  feedbackId: string
  authorAccountId: string
  author?: FeedbackActorSummary
  authorRole: 'reporter' | 'admin'
  isInternal: boolean
  body: string
  attachments: FeedbackAttachment[]
  createdAt: string
}

export interface AdminFeedbackDetail {
  item: AdminFeedbackItem
  replies: AdminFeedbackReply[]
}

export interface AdminFeedbackSummary {
  total: number
  open: number
  triaging: number
  inProgress: number
  resolved: number
  closed: number
  wontFix: number
  unassigned?: number
}

export interface FeedbackStreamGrant {
  url: string
  method: string
  headers?: Record<string, string>
  expiresAt: string
}

export const listAdminFeedback = async (params?: {
  status?: string
  category?: string
  priority?: string
  assigneeAccountId?: string
  reporterAccountId?: string
  unassigned?: boolean
  q?: string
  sortBy?: 'createdAt' | 'updatedAt' | 'priority'
  sortOrder?: 'asc' | 'desc'
  page?: number
  pageSize?: number
}): Promise<{ items: AdminFeedbackItem[]; total: number; page?: PageMeta }> => {
  const assigneeAccountId = params?.unassigned
    ? '__unassigned__'
    : params?.assigneeAccountId || undefined
  const res = await apiRequestWithMeta<{ items?: AdminFeedbackItem[]; total?: number }>({
    method: 'GET',
    url: openapiPath('/api/v1/admin/feedback'),
    params: {
      status: params?.status || undefined,
      category: params?.category || undefined,
      priority: params?.priority || undefined,
      assigneeAccountId,
      reporterAccountId: params?.reporterAccountId || undefined,
      q: params?.q || undefined,
      sortBy: params?.sortBy || undefined,
      sortOrder: params?.sortOrder || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 20,
    },
  })
  const items = Array.isArray(res.data?.items) ? res.data.items : []
  const total =
    typeof res.page?.total === 'number'
      ? res.page.total
      : typeof res.data?.total === 'number'
        ? res.data.total
        : items.length
  return { items, total, page: res.page }
}

export const getAdminFeedbackSummary = () =>
  apiRequest<AdminFeedbackSummary>({
    method: 'GET',
    url: '/api/v1/admin/feedback/summary',
  })

export const getAdminFeedback = (feedbackId: string) =>
  apiRequest<AdminFeedbackDetail>({
    method: 'GET',
    url: `/api/v1/admin/feedback/${encodeURIComponent(feedbackId)}`,
  })

export const updateAdminFeedback = (
  feedbackId: string,
  payload: {
    status?: string
    priority?: string
    category?: string
    assigneeAccountId?: string
    tags?: string[]
    resolutionNote?: string
  },
) =>
  apiRequest<AdminFeedbackItem>({
    method: 'PATCH',
    url: `/api/v1/admin/feedback/${encodeURIComponent(feedbackId)}`,
    data: payload,
  })

export const replyAdminFeedback = (
  feedbackId: string,
  payload: {
    body?: string
    isInternal?: boolean
    attachments?: Array<{ blobHash: string; filename: string }>
  },
) =>
  apiRequest<AdminFeedbackReply>({
    method: 'POST',
    url: `/api/v1/admin/feedback/${encodeURIComponent(feedbackId)}/replies`,
    data: payload,
  })

export const bulkUpdateAdminFeedback = (payload: {
  feedbackIds: string[]
  action: 'update' | 'delete'
  status?: string
  priority?: string
  assigneeAccountId?: string
}) =>
  apiRequest<{ affected: number }>({
    method: 'POST',
    url: '/api/v1/admin/feedback/bulk',
    data: payload,
  })

export const deleteAdminFeedback = (feedbackId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/feedback/${encodeURIComponent(feedbackId)}`,
  })

export const createAdminFeedbackAttachmentPreviewSession = (
  feedbackId: string,
  blobHash: string,
) =>
  apiRequest<FeedbackStreamGrant>({
    method: 'POST',
    url: `/api/v1/admin/feedback/${encodeURIComponent(feedbackId)}/attachments/${encodeURIComponent(blobHash)}/preview-session`,
  })

export const createAdminFeedbackAttachmentDownloadSession = (
  feedbackId: string,
  blobHash: string,
) =>
  apiRequest<FeedbackStreamGrant>({
    method: 'POST',
    url: `/api/v1/admin/feedback/${encodeURIComponent(feedbackId)}/attachments/${encodeURIComponent(blobHash)}/download-session`,
  })

export interface DesktopReleaseArtifact {
  os: string
  arch: string
  kind?: string
  name?: string
  url: string
  sha256?: string
  sizeBytes?: number
}

export interface DesktopReleaseSummary {
  tag: string
  version: string
  name: string
  prerelease: boolean
  publishedAt: string
  htmlUrl: string
  releaseNotes?: string
  artifacts: DesktopReleaseArtifact[]
}

export interface AdminDesktopReleasesResponse {
  sourceMode: string
  channel: string
  githubRepo: string
  mirrorPrefix: string
  proxyDownload: boolean
  requireSignature: boolean
  checkIntervalMinutes: number
  effectiveFeedUrl: string
  fetchedAt: string
  syncError: string
  items: DesktopReleaseSummary[]
}

export const listAdminDesktopReleases = () =>
  apiRequest<AdminDesktopReleasesResponse>({
    method: 'GET',
    url: '/api/v1/admin/sync/desktop/releases',
  })

export const refreshAdminDesktopReleases = () =>
  apiRequest<AdminDesktopReleasesResponse>({
    method: 'POST',
    url: '/api/v1/admin/sync/desktop/releases/refresh',
  })

// --- Runtime Logs & Diagnostic Console ---

export interface DiagnosticLogEntry {
  seq: number
  time: string
  level: 'DEBUG' | 'INFO' | 'WARN' | 'ERROR' | string
  category?: string
  operation?: string
  correlationId?: string
  traceId?: string
  message: string
  attrs?: Record<string, unknown>
}

export interface DiagnosticLogBufferStats {
  capacity: number
  buffered: number
  totalCaptured: number
  dropped: number
  subscribers: number
  currentLevel: string
  baseLevel: string
  levelExpiresAt?: string
}

export interface DiagnosticLogsResponse {
  items: DiagnosticLogEntry[]
  latestSeq: number
  stats: DiagnosticLogBufferStats
}

export interface DiagnosticCommandDescriptor {
  name: string
  usage: string
  description: string
  category: string
  mutating: boolean
}

export interface DiagnosticCommandsResponse {
  enabled: boolean
  allowMutatingCommands: boolean
  commands: DiagnosticCommandDescriptor[]
}

export interface DiagnosticCommandResult {
  command: string
  ok: boolean
  output: string
  data?: unknown
  durationMs: number
  executedAt: string
}

export interface DiagnosticBundleResponse {
  generatedAt: string
  format: string
  markdown: string
  snapshot: Record<string, unknown>
}

export interface DiagnosticLogQueryParams {
  level?: string
  q?: string
  category?: string
  operation?: string
  correlationId?: string
  traceId?: string
  sinceSeq?: number
  limit?: number
}

export const listAdminDiagnosticLogs = (params?: DiagnosticLogQueryParams) =>
  apiRequest<DiagnosticLogsResponse>({
    method: 'GET',
    url: openapiPath('/api/v1/admin/diagnostics/logs'),
    params,
  })

export const getAdminDiagnosticLogLevel = () =>
  apiRequest<DiagnosticLogBufferStats>({
    method: 'GET',
    url: openapiPath('/api/v1/admin/diagnostics/logs/level'),
  })

export const setAdminDiagnosticLogLevel = (payload: {
  level: string
  ttlSeconds?: number
}) =>
  apiRequest<DiagnosticLogBufferStats>({
    method: 'PUT',
    url: openapiPath('/api/v1/admin/diagnostics/logs/level'),
    data: payload,
  })

export const listAdminDiagnosticCommands = () =>
  apiRequest<DiagnosticCommandsResponse>({
    method: 'GET',
    url: openapiPath('/api/v1/admin/diagnostics/commands'),
  })

export const execAdminDiagnosticCommand = (
  command: string,
  bearerToken?: string,
) =>
  apiRequest<DiagnosticCommandResult>({
    method: 'POST',
    url: openapiPath('/api/v1/admin/diagnostics/commands/exec'),
    data: { command },
    bearerToken,
  })

export const generateAdminDiagnosticBundle = (payload?: {
  includeLogs?: boolean
  includeProbes?: boolean
  includeRuntime?: boolean
  minLevel?: string
  format?: 'markdown' | 'json'
}) =>
  apiRequest<DiagnosticBundleResponse>({
    method: 'POST',
    url: openapiPath('/api/v1/admin/diagnostics/bundle'),
    data: payload ?? {},
  })

export function openAdminDiagnosticLogStream(
  params: DiagnosticLogQueryParams,
  handlers: {
    onEntry: (entry: DiagnosticLogEntry) => void
    onOpen?: () => void
    onError?: (err: Error) => void
  },
): () => void {
  const controller = new AbortController()
  const qs = new URLSearchParams()
  if (params.level) qs.set('level', params.level)
  if (params.q) qs.set('q', params.q)
  if (params.category) qs.set('category', params.category)
  if (params.operation) qs.set('operation', params.operation)
  if (params.correlationId) qs.set('correlationId', params.correlationId)
  if (params.traceId) qs.set('traceId', params.traceId)
  if (params.sinceSeq) qs.set('sinceSeq', String(params.sinceSeq))
  if (params.limit) qs.set('limit', String(params.limit))
  const query = qs.toString()
  const url = `${openapiPath('/api/v1/admin/diagnostics/logs/stream')}${query ? `?${query}` : ''}`

  void (async () => {
    try {
      const res = await fetch(url, {
        method: 'GET',
        credentials: 'include',
        headers: {
          Accept: 'text/event-stream',
          'X-Kanri-Surface': 'console',
        },
        signal: controller.signal,
      })
      if (!res.ok || !res.body) {
        throw new Error(`HTTP ${res.status}`)
      }
      handlers.onOpen?.()
      const reader = res.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      while (true) {
        const { value, done } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        let splitIdx = buffer.indexOf('\n\n')
        while (splitIdx !== -1) {
          const rawEvent = buffer.slice(0, splitIdx)
          buffer = buffer.slice(splitIdx + 2)
          splitIdx = buffer.indexOf('\n\n')
          const dataLines = rawEvent
            .split('\n')
            .filter((line) => line.startsWith('data:'))
            .map((line) => line.slice(5).trim())
          if (dataLines.length === 0) continue
          try {
            const parsed = JSON.parse(dataLines.join('\n')) as DiagnosticLogEntry
            handlers.onEntry(parsed)
          } catch {
            // Ignore malformed SSE comment/heartbeat frames
          }
        }
      }
    } catch (err) {
      if (controller.signal.aborted) return
      handlers.onError?.(err instanceof Error ? err : new Error(String(err)))
    }
  })()

  return () => controller.abort()
}
