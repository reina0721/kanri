import type { paths, components } from '@kanri/contracts-sdk/generated'
import type { SiteConfigResponse } from '@kanri/contracts-sdk/site-config'

export type OpenAPIPaths = paths
export type OpenAPIComponents = components
export type OpenAPISchemas = components['schemas']
type GeneratedSiteConfigData = SiteConfigResponse['data']
export type GeneratedSiteConfig = GeneratedSiteConfigData

type GeneratedSitePortal = GeneratedSiteConfigData['portal']
type GeneratedSiteAuth = GeneratedSiteConfigData['auth']
type GeneratedSitePreview = GeneratedSiteConfigData['preview']
type GeneratedSiteSync = GeneratedSiteConfigData['sync']
type GeneratedSiteFeedback = NonNullable<GeneratedSiteConfigData['feedback']>
type GeneratedSiteFeatures = GeneratedSiteConfigData['features']
type GeneratedSpaceStorageUsage = components['schemas']['SpaceStorageUsage']
type GeneratedPageMeta = components['schemas']['PageMeta']
type GeneratedRealtimeTicketGrant = components['schemas']['RealtimeTicketGrant']
type GeneratedSyncClient = components['schemas']['SyncClient']

export type WorkspaceSuiteKey = NonNullable<GeneratedSitePortal['workspaceEnabledSuites']>[number]
export type WorkspaceHomeModuleKey = NonNullable<
  GeneratedSitePortal['workspaceDefaultHomeModules']
>[number]
export type WorkspaceDocWidth = NonNullable<GeneratedSitePortal['workspaceDefaultDocWidth']>

export interface RuntimeEnv {
  consoleUrl: string
  publicUrl: string
}

export interface PageMeta extends Omit<GeneratedPageMeta, 'page' | 'pageSize' | 'total'> {
  page: number
  pageSize: number
  total: number
}

export interface SessionStatus {
  authenticated: boolean
  accountId?: string
  uid?: number
  sessionId?: string
  authMethod?: string
}

export interface UserProfile {
  accountId: string
  uid: number
  email: string
  username: string
  nickname?: string
  avatar?: string
  jobTitle?: string
  department?: string
  signature?: string
  status?: string
  createdAt?: string
  updatedAt?: string
}

export interface UploadIgnoreSettings {
  preflightMode?: 'smart' | 'always' | 'silent'
  respectLocalGitignore?: boolean
  respectSpaceIgnore?: boolean
  enabledPresets?: string[]
  /** @deprecated Legacy read fallback only; never emit on PATCH /api/v1/me/settings */
  presets?: string[]
  globalPatterns?: string
  spacePatterns?: Record<string, string>
}

export interface UserSettings {
  locale?: string
  timezone?: string
  themeType?: 'light' | 'dark' | 'system'
  accentColor?: 'blue' | 'sakura' | 'violet' | 'emerald' | 'amber' | string
  reducedMotion?: boolean
  defaultViewMode?: string
  editorMode?: 'wysiwyg' | 'markdown' | 'split' | string
  uploadIgnore?: UploadIgnoreSettings
}

export interface MeResponse {
  profile: UserProfile
  settings: UserSettings
}

export interface MyEffectivePermissions {
  accountId?: string
  isSuperAdmin?: boolean
  isAdmin?: boolean
  roles?: string[]
  permissions?: string[]
  canAccessConsole?: boolean
}

export interface SsoProviderPublic {
  providerId: string
  name: string
  kind: string
  iconUrl?: string
  buttonText?: string
}

export interface SiteAnnouncement {
  enabled: boolean
  level?: 'info' | 'warning' | 'danger' | string
  title?: string
  message?: string
  linkUrl?: string
  linkLabel?: string
  startsAt?: string
  endsAt?: string
  dismissible?: boolean
  surfaces?: string[]
}

export type SitePortalPolicy = Omit<
  GeneratedSitePortal,
  | 'uploadHashConcurrency'
  | 'uploadMaxTransientRetries'
  | 'realtimeBaseUrl'
  | 'editorPasteUploadEnabled'
  | 'editorDropUploadEnabled'
  | 'editorMaxConcurrentUploads'
  | 'editorMaxFilesPerBatch'
  | 'editorAttachmentSubfolder'
  | 'editorConflictPolicy'
  | 'editorAutoSaveDebounceMs'
  | 'editorAutoSaveMaxWaitMs'
  | 'editorMaxTransientSaveRetries'
  | 'commentsAllowAttachments'
  | 'commentsMaxAttachments'
  | 'commentsMaxAttachmentSizeMb'
  | 'commentsAllowedMimeTypes'
> & {
  announcementText?: string
  workspaceTabStripMode?: 'hidden' | 'compact' | string
  uploadHashConcurrency: number
  uploadMaxTransientRetries: number
  realtimeBaseUrl: string
  editorPasteUploadEnabled: boolean
  editorDropUploadEnabled: boolean
  editorMaxConcurrentUploads: number
  editorMaxFilesPerBatch: number
  editorAttachmentSubfolder: string
  editorConflictPolicy?: 'auto_merge_clean' | 'prompt_always' | 'auto_branch_copy' | string
  editorAutoSaveDebounceMs?: number
  editorAutoSaveMaxWaitMs?: number
  editorMaxTransientSaveRetries?: number
  commentsAllowAttachments: boolean
  commentsMaxAttachments: number
  commentsMaxAttachmentSizeMb: number
  commentsAllowedMimeTypes: string[]
}

export interface PublicSiteConfig
  extends Omit<
    GeneratedSiteConfigData,
    | 'announcementEnabled'
    | 'defaultLocale'
    | 'portal'
    | 'auth'
    | 'preview'
    | 'sync'
    | 'feedback'
    | 'features'
  > {
  defaultLocale?: string
  announcementEnabled?: boolean
  announcement?: SiteAnnouncement | null
  icpNumber?: string
  portal: SitePortalPolicy
  auth: Omit<
    GeneratedSiteAuth,
    | 'allowPasswordReset'
    | 'registrationMode'
    | 'requireEmailVerificationOnPasswordChange'
    | 'requireMfaOnPasswordChange'
    | 'ssoEnabled'
    | 'forceSsoLogin'
    | 'ldapEnabled'
    | 'ssoProviders'
    | 'passkeysEnabled'
  > & {
    allowPasswordReset: boolean
    registrationMode: 'closed' | 'open' | 'invite' | 'invite_only' | 'quiz' | 'quiz_pass' | string
    requireEmailVerificationOnPasswordChange: boolean
    requireMfaOnPasswordChange: boolean
    ssoEnabled: boolean
    forceSsoLogin: boolean
    ldapEnabled: boolean
    ssoProviders: SsoProviderPublic[]
    passkeysEnabled: boolean
  }
  preview: Partial<GeneratedSitePreview> &
    Record<string, unknown> & {
      enabled: boolean
      watermarkEnabled: boolean
    }
  sync: Partial<GeneratedSiteSync> &
    Record<string, unknown> & {
      desktopSyncEnabled: boolean
      desktopDownloadUrl?: string
    }
  feedback: Omit<
    GeneratedSiteFeedback,
    | 'enabled'
    | 'allowAttachments'
    | 'maxAttachmentsPerSubmission'
    | 'maxAttachmentsPerReply'
    | 'maxAttachmentSizeMb'
    | 'allowedAttachmentMimeTypes'
    | 'maxTitleLength'
    | 'maxDescriptionLength'
    | 'allowUserReplies'
    | 'allowContextCapture'
    | 'categories'
  > & {
    enabled: boolean
    allowAttachments: boolean
    maxAttachmentsPerSubmission: number
    maxAttachmentsPerReply: number
    maxAttachmentSizeMb: number
    allowedAttachmentMimeTypes: string[]
    maxTitleLength: number
    maxDescriptionLength: number
    allowUserReplies: boolean
    allowContextCapture: boolean
    categories: string[]
  }
  features: Omit<
    GeneratedSiteFeatures,
    | 'feedbackEnabled'
    | 'importEnabled'
    | 'sensitivityLabelsEnabled'
    | 'webPushConfigured'
    | 'mobileOfflineCacheEnabled'
  > & {
    feedbackEnabled: boolean
    importEnabled: boolean
    sensitivityLabelsEnabled: boolean
    webPushConfigured: boolean
    mobileOfflineCacheEnabled: boolean
  }
}

export type SiteConfig = PublicSiteConfig

export interface SetupStatusSnapshot {
  configured: boolean
  mode: string
  isLoopbackRequest?: boolean
  requiresSetupToken?: boolean
  sessionCookieSecure?: boolean
  defaults?: {
    consoleUrlHint?: string
  }
}

export interface BootstrapSnapshot {
  setup: SetupStatusSnapshot
  bootstrapped: boolean
  siteConfig?: Partial<PublicSiteConfig> | null
  session: SessionStatus
  me?: MeResponse | null
  permissions?: MyEffectivePermissions | null
}

export interface SpaceGovernanceHealth {
  status: 'healthy' | 'warning' | 'orphan'
  issues: string[]
}

export interface Space
  extends Pick<GeneratedSpaceStorageUsage, 'spaceId' | 'slug' | 'name' | 'ownerTeamId'> {
  spaceKind?: 'team' | 'personal'
  description?: string
  icon?: string
  cover?: string
  homeAnnouncement?: string
  defaultSortMode?: string
  headRevision?: number
  aclEpoch?: number
  fileCount?: number
  folderCount?: number
  trashRetentionDays?: number
  maxFileSizeBytes?: number
  watermarkEnabled?: boolean
  watermarkOnDownload?: boolean
  watermarkTemplate?: string
  defaultSensitivityLabelId?: string
  uploadIgnorePatterns?: string
  uploadIgnorePresets?: string[]
  uploadIgnoreEnforced?: boolean
  ownerAccountId?: string
  ownerAccountName?: string
  ownerTeamName?: string
  coOwnerTeamIds?: string[]
  coOwnerTeamNames?: string[]
  archived?: boolean
  archivedAt?: string
  governanceHealth?: SpaceGovernanceHealth
  effectiveCapabilities?: string[]
  createdAt?: string
  updatedAt?: string
}

export interface SpaceCreatePolicy {
  canCreateSpace: boolean
  isAdminWriter: boolean
  allowTeamOwnersCreateSpaces: boolean
  allowCrossDepartmentSpaces?: boolean
  autoProvisionDepartmentSpaceRules: boolean
  defaultDepartmentMemberPreset: string
  defaultPublicAccessPreset?: string
  managedTeams: Array<{ teamId: string; name: string; kind: string; parentTeamId?: string }>
}

export interface SpaceBlueprint {
  blueprintId: string
  name: string
  description?: string
  category?: string
  folderCount?: number
  docCount?: number
}

export interface SpaceStorageUsage
  extends Pick<GeneratedSpaceStorageUsage, 'spaceId' | 'fileCount' | 'folderCount'>,
    Partial<Omit<GeneratedSpaceStorageUsage, 'spaceId' | 'fileCount' | 'folderCount'>> {
  usedBytes: number
  trashBytes?: number
  trashCount?: number
}

export type LifecycleStatus = 'draft' | 'active' | 'review' | 'deprecated' | 'archived'

export interface SpaceNode {
  nodeId: string
  spaceId: string
  parentId?: string | null
  kind: 'folder' | 'file' | 'shortcut' | string
  name: string
  path?: string
  mimeType?: string
  sizeBytes?: number
  blobHash?: string
  versionNo?: number
  pinned?: boolean
  tags?: string[]
  lifecycleStatus?: LifecycleStatus | ''
  ownerAccountId?: string
  updatedBy?: string
  updatedByName?: string
  createdAt?: string
  updatedAt?: string
  traverseOnly?: boolean
  hasChildren?: boolean
  effectiveCapabilities?: string[]
  highlightSnippet?: string
  highlightName?: string
  spaceName?: string
  targetSpaceId?: string
  targetNodeId?: string
  lockedBy?: string
  lockedByName?: string
  lockKind?: 'exclusive' | 'advisory' | string
  customProperties?: Record<string, unknown>
}

export type Node = SpaceNode
export type SharedNodeAccess = components['schemas']['SharedNodeAccess']

export interface BreadcrumbItem {
  nodeId: string
  name: string
  kind: string
}

export interface TwoFactorStatus {
  enabled: boolean
  method: 'none' | 'totp' | 'email' | string
}

export interface ActiveSession {
  sessionId: string
  current?: boolean
  trusted?: boolean
  maskedIp?: string
  ipAddress?: string
  userAgent?: string
  platform?: string
  createdAt?: string
  lastSeenAt?: string
  expiresAt?: string
}

export interface PersonalAccessToken {
  tokenId: string
  id?: string
  name: string
  prefix?: string
  tokenPrefix?: string
  scopes: string[]
  allowedSpaceIds?: string[]
  expiresAt?: string | number
  lastUsedAt?: string | number | null
  createdAt?: string | number
  revokedAt?: string | number | null
  status?: string
}

export interface PATScopeInfo {
  scope: string
  label?: string
  description?: string
  group?: string
}

export interface SyncClient
  extends Partial<
    Omit<GeneratedSyncClient, 'clientId' | 'lastSeenAt' | 'createdAt' | 'revokedAt'>
  > {
  clientId: string
  name?: string
  mountedSpaces?: Array<{ spaceId: string; spaceName?: string }>
  lastSeenAt?: string
  createdAt?: string
}

export interface OfflineSession {
  sessionId: string
  deviceLabel?: string
  platform?: string
  createdAt?: string
  lastHeartbeatAt?: string
  expiresAt?: string
}

export interface MyTeamMembership {
  teamId: string
  name: string
  kind?: string
  role: string
  parentTeamId?: string
}

export interface PasskeyCredential {
  credentialId: string
  name: string
  transports?: string[]
  backupEligible?: boolean
  backupState?: boolean
  createdAt: number | string
  lastUsedAt?: number | string
}

export interface DLPStatusResponse {
  clientIp?: string
  downloadAllowed?: boolean
  watermarkRequired?: boolean
  stepUpRequired?: boolean
  ipPolicyMatched?: string
}

export interface NotificationItem {
  notificationId: string
  type?: string
  kind?: string
  title: string
  body?: string
  read: boolean
  readAt?: string | null
  spaceId?: string
  nodeId?: string
  resourceId?: string
  actorAccountId?: string
  actorName?: string
  linkPath?: string
  meta?: Record<string, unknown>
  createdAt: string
}

export interface NotificationPreferences {
  inAppEnabled: boolean
  emailEnabled: boolean
  pushEnabled: boolean
  mutedKinds: string[]
  quietHoursEnabled?: boolean
  quietHoursStart?: string
  quietHoursEnd?: string
  quietHoursTimezone?: string
  digestMode?: 'immediate' | 'hourly' | 'daily' | 'off' | string
  digestHour?: number
  updatedAt?: string
}

export interface PushDevice {
  deviceId: string
  label?: string
  platform?: string
  channel?: string
  endpoint: string
  createdAt?: string
}

export interface TaskItem {
  taskId: string
  title: string
  description?: string
  status: 'todo' | 'in_progress' | 'done' | string
  priority?: 'low' | 'medium' | 'high' | 'urgent' | string
  dueAt?: string
  sourceSpaceId?: string
  sourceNodeId?: string
  sourceBlockRef?: string
  spaceId?: string
  nodeId?: string
  assigneeIds?: string[]
  assigneeAccountId?: string
  createdAt?: string
  updatedAt?: string
}

export interface CalendarEventItem {
  id: string
  title: string
  startAt: string
  endAt?: string
  kind?: string
  spaceId?: string
  nodeId?: string
  allDay?: boolean
}

export interface ShareItem {
  shareId: string
  token: string
  spaceId: string
  spaceName?: string
  nodeId?: string
  nodeName?: string
  nodeKind?: string
  permission?: string
  hasPassword?: boolean
  expiresAt?: string
  viewCount?: number
  createdAt?: string
}

export interface DocTemplate {
  templateId: string
  spaceId?: string
  name: string
  description?: string
  category?: string
  defaultFilename?: string
  content: string
  defaultTags?: string[]
  createdAt?: string
}

export interface BookmarkItem {
  spaceId: string
  nodeId: string
  nodeName: string
  nodeKind?: string
  spaceName?: string
  createdAt?: string
}

export interface RegistrationPolicy {
  mode: string
  requireEmailVerification?: boolean
  quizEnabled?: boolean
}

export interface EntranceQuizQuestion {
  questionId: string
  id?: string
  prompt: string
  options: string[]
}

export interface EntranceQuizSubmitResult {
  passed: boolean
  score: number
  scorePercent?: number
  correct?: number
  total?: number
  quizPassToken?: string
  passToken?: string
  expiresAt?: string
}

export interface RealtimeTicketGrant
  extends Omit<GeneratedRealtimeTicketGrant, 'expiresAt'> {
  expiresAt?: string
}
