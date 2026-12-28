import type { Space, SpaceNode } from '@/lib/api/types'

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

export const ALL_CAPABILITIES: readonly Capability[] = [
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
] as const

export function hasCapability(
  capabilities: readonly string[] | undefined | null,
  cap: Capability,
): boolean {
  if (!capabilities || capabilities.length === 0) return false
  return capabilities.includes(cap) || capabilities.includes('*')
}

export type DocLifecycleStatus = 'draft' | 'in_review' | 'published' | 'archived'

export interface ExtendedSpaceNode extends SpaceNode {
  currentVersionNo?: number
  ancestorIds?: string[]
  previewKind?: string
  effectiveAt?: string | null
  reviewCycleDays?: number
  nextReviewAt?: string | null
  lastReviewedAt?: string | null
  lastReviewedBy?: string
  createdBy?: string
}

export function getNodeVersionNo(node: SpaceNode | null | undefined): number | undefined {
  if (!node) return undefined
  const ext = node as ExtendedSpaceNode
  return ext.currentVersionNo ?? ext.versionNo
}

// --- Directory & Teams ---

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

export interface TeamItem {
  teamId: string
  slug: string
  name: string
  description?: string
  kind: 'organization' | 'department' | 'group' | string
  parentTeamId?: string
  ancestorTeamIds?: string[]
  memberCount?: number
}

export interface AclRoleOption {
  roleId: string
  name: string
  description?: string
}

// --- Retention ---

export interface LegalHoldItem {
  holdId: string
  caseNumber?: string
  name: string
  reason?: string
  scopeType?: string
  spaceId?: string
  targetId?: string
  status?: string
  createdAt?: string
}

export interface WORMPolicyItem {
  policyId: string
  name: string
  description?: string
  scopeType?: string
  spaceId?: string
  targetId?: string
  retentionDays: number
  mode?: string
  immutableEdits?: boolean
  enabled?: boolean
}

export interface SpaceRetentionStatus {
  spaceId: string
  hasLegalHold: boolean
  hasWorm: boolean
  holds: LegalHoldItem[]
  wormPolicies: WORMPolicyItem[]
}

// --- Locks ---

export type LockKind = 'exclusive' | 'advisory'

export interface NodeLock {
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  holderId: string
  holderName?: string
  kind: LockKind | string
  reason?: string
  acquiredAt: string
  renewedAt?: string
  expiresAt: string
}

// --- Structured Properties ---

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

// --- Comments ---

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
  method?: string
  headers?: Record<string, string>
  expiresAt?: string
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
  mentions?: string[]
  status: CommentStatus | string
  authorAccountId: string
  resolvedBy?: string
  resolvedAt?: string | null
  createdAt: string
  updatedAt: string
}

// --- Versions & Diff ---

export interface NodeVersion {
  versionId: string
  versionNo: number
  revisionNo?: number
  blobHash: string
  sizeBytes: number
  mimeType?: string
  actorAccountId?: string
  source: string
  changeNote?: string
  createdAt: string
}

export interface DiffLine {
  op: 'equal' | 'insert' | 'delete' | '=' | '+' | '-' | string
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

// --- Approvals ---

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
  delegatedBy?: string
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
  delegations?: DelegationRecord[]
  slaHours?: number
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

// --- Links & Backlinks ---

export interface NodeLink {
  linkId: string
  spaceId: string
  sourceNodeId: string
  sourceNodeName?: string
  sourcePath?: string
  targetSpaceId?: string
  targetNodeId?: string
  targetNodeName?: string
  linkKind?: 'node_uri' | 'wikilink' | string
  rawTarget: string
  anchor?: string
  displayText?: string
  broken: boolean
  updatedAt?: string
}

// --- AI ---

export interface AiCitation {
  index?: number
  spaceId: string
  nodeId: string
  title: string
  snippet?: string
  score?: number
}

export interface AiAskResponse {
  answer: string
  citations: AiCitation[]
  promptTokens?: number
  completionTokens?: number
  model?: string
}

export type AiAssistAction = 'summarize' | 'polish' | 'suggest_tags'

export interface AiAssistResponse {
  action: string
  result: string
  tags?: string[]
  promptTokens?: number
  completionTokens?: number
  model?: string
}

export interface AiMyUsage {
  day: string
  promptTokens: number
  completionTokens: number
  totalTokens: number
  requests: number
  dailyQuota: number
}

// --- ACL ---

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
  createdAt?: string
  updatedAt?: string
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
  createdAt?: string
  updatedAt?: string
}

export interface SpaceACLResponse {
  spaceId: string
  aclEpoch?: number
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
  teamName?: string
  pattern: string
  capabilities: Capability[]
}

export interface ACLExplainResponse {
  spaceId: string
  nodeId?: string
  accountId: string
  effective: Capability[]
  traverseOnly?: boolean
  inheritParent?: boolean
  inheritanceBrokenAt?: string
  superAdminOverride?: boolean
  ownerTeamImplicitManage?: boolean
  matchedAllowRules?: ACLRule[]
  matchedDenyRules?: ACLRule[]
  blockedAncestorRules?: ACLRule[]
  blockedByOrgCeilings?: ACLOrgCeilingHit[]
}

// --- Access Requests ---

export type AccessRequestTier = 'viewer' | 'commenter' | 'download' | 'editor' | 'manager'
export type AccessRequestStatus = 'pending' | 'approved' | 'rejected' | 'cancelled'

export interface AccessRequestActorSummary {
  accountId: string
  uid?: number
  username?: string
  nickname?: string
  avatar?: string
  department?: string
}

export interface AccessRequestItem {
  requestId: string
  spaceId: string
  spaceName?: string
  targetKind: 'space' | 'node'
  targetId: string
  targetName?: string
  targetNodeKind?: string
  requesterAccountId: string
  requester?: AccessRequestActorSummary
  requestedTier: AccessRequestTier
  reason?: string
  status: AccessRequestStatus
  approverAccountIds: string[]
  grantedTier?: AccessRequestTier
  grantedRuleId?: string
  grantedExpiresAt?: string
  reviewerAccountId?: string
  reviewer?: AccessRequestActorSummary
  reviewNote?: string
  reviewedAt?: string
  remindCount: number
  lastRemindedAt?: string
  createdAt: string
  updatedAt: string
}

export interface AccessRequestProbe {
  spaceId: string
  spaceName?: string
  targetKind: 'space' | 'node'
  targetId: string
  targetName?: string
  targetNodeKind?: string
  currentCapabilities: string[]
  hasPreviewAccess: boolean
  hasEditAccess: boolean
  canRequest: boolean
  approverCount: number
  pendingRequest?: AccessRequestItem
}

// --- Shares ---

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
  revision?: number
  attachmentNodeIds?: string[]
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
  updatedAt?: string
}

export interface SharePreviewArtifactStatus {
  sourceSha256?: string
  status: 'none' | 'pending' | 'processing' | 'ready' | 'failed' | 'unsupported' | string
  pageCount?: number
  errorCode?: string
  errorDetail?: string
}

export interface ShareSpreadsheetMeta {
  format?: string
  totalSheets: number
  sheets: Array<{
    index: number
    name: string
    hidden?: boolean
    rowCount: number
    colCount: number
  }>
}

export interface ShareSpreadsheetRowsPage {
  sheetIndex: number
  sheetName: string
  offset: number
  limit: number
  totalRows: number
  matchedRows: number
  colCount: number
  hasMore: boolean
  rows: Array<{
    rowNumber: number
    cells: Array<{
      col: number
      value: string
      align?: string
      bold?: boolean
    }>
  }>
}

export type DockPanelTab = 'comments' | 'history' | 'approvals' | 'info' | 'ai'

export type { Space, SpaceNode }
