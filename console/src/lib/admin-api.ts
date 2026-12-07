import { apiRequest, apiRequestWithMeta, unwrapList, type PageMeta } from './api-client'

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

export interface TeamMember {
  teamId: string
  accountId: string
  role: string
  addedBy?: string
  addedAt: string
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

export interface ACLRule {
  ruleId: string
  spaceId: string
  targetKind: string
  targetId: string
  principalKind: string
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

export interface UserACLAudit {
  accountId: string
  accessibleSpaceIds: string[]
  directRules: ACLRule[]
}

export interface SyncClient {
  clientId: string
  accountId: string
  deviceName: string
  platform: string
  appVersion: string
  rootPathHint?: string
  spaceIds: string[]
  lastSeenAt: number
  createdAt: number
  revokedAt?: number
}

export interface RbacRole {
  roleId: string
  name: string
  category?: string
  color?: string
  description?: string
  permissions: string[]
  createdAt: string
  updatedAt: string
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
}

export interface RuntimeConfigSchema {
  namespace: string
  owner: string
  fields: Array<{
    key: string
    type: string
    default?: unknown
    sensitive?: boolean
    hotReload: boolean
    descriptionKey?: string
  }>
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

export interface FeatureFlag {
  key: string
  description?: string
  enabled: boolean
  killSwitch: boolean
  rolloutPercent: number
  allowRoles?: string[]
  variant?: string
  version: number
  updatedAt: string
}

export interface SystemUpdateStatus {
  mode: string
  activeVersion: string
  phase: string
  cachedVersions: string[]
  stamp?: {
    version: string
    channel: string
    os: string
    arch: string
    goVersion: string
  }
}

// --- Auth & Bootstrap ---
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
export async function listAdminUsers(params?: {
  q?: string
  page?: number
  pageSize?: number
}): Promise<{ items: UserProfile[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<UserProfile[] | { items?: UserProfile[] }>({
    method: 'GET',
    url: '/api/v1/admin/users',
    params: { q: params?.q || undefined, page: params?.page ?? 1, pageSize: params?.pageSize ?? 50 },
  })
  return { items: unwrapList(res.data), page: res.page }
}

export const adminCreateUser = (body: {
  email: string
  password: string
  username: string
  nickname?: string
  roles?: string[]
}) =>
  apiRequest<{ accountId: string; uid: number; email: string; username: string; roles: string[] }>({
    method: 'POST',
    url: '/api/v1/admin/users',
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
  apiRequest<{ accountId: string; uid: number; roleNames: string[]; roles: RbacRole[] }>({
    method: 'GET',
    url: `/api/v1/admin/users/${uid}/roles`,
  })

export const setUserRoles = (uid: number, roles: string[]) =>
  apiRequest<unknown>({
    method: 'PUT',
    url: `/api/v1/admin/users/${uid}/roles`,
    data: { roles },
  })

// --- Teams ---
export async function listTeams(params?: { page?: number; pageSize?: number }): Promise<Team[]> {
  const data = await apiRequest<Team[] | { items?: Team[] }>({
    method: 'GET',
    url: '/api/v1/teams',
    params: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 100 },
  })
  return unwrapList(data)
}

export const createTeam = (body: {
  slug: string
  name: string
  description?: string
  kind: 'department' | 'group'
  parentTeamId?: string
}) =>
  apiRequest<Team>({
    method: 'POST',
    url: '/api/v1/admin/teams',
    data: body,
  })

export const updateTeam = (
  teamId: string,
  body: { name?: string; description?: string; kind?: 'department' | 'group'; parentTeamId?: string },
) =>
  apiRequest<Team>({
    method: 'PATCH',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}`,
    data: body,
  })

export const deleteTeam = (teamId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/teams/${encodeURIComponent(teamId)}`,
  })

export async function listTeamMembers(teamId: string): Promise<TeamMember[]> {
  const data = await apiRequest<TeamMember[] | { items?: TeamMember[] }>({
    method: 'GET',
    url: `/api/v1/teams/${encodeURIComponent(teamId)}/members`,
    params: { page: 1, pageSize: 100 },
  })
  return unwrapList(data)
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
export async function adminListSpaces(includeArchived = true): Promise<Space[]> {
  const data = await apiRequest<Space[] | { items?: Space[] }>({
    method: 'GET',
    url: '/api/v1/admin/spaces',
    params: { page: 1, pageSize: 100, includeArchived: includeArchived ? 'true' : undefined },
  })
  return unwrapList(data)
}

export const createSpace = (body: {
  slug: string
  name: string
  description?: string
  trashRetentionDays?: number
  maxFileSizeBytes?: number
  watermarkEnabled?: boolean
  watermarkTemplate?: string
}) =>
  apiRequest<Space>({
    method: 'POST',
    url: '/api/v1/spaces',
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
    watermarkTemplate?: string
  },
) =>
  apiRequest<Space>({
    method: 'PATCH',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}`,
    data: body,
  })

export const archiveSpace = (spaceId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}`,
  })

export async function listSpaceTree(spaceId: string, parentId?: string): Promise<SpaceNode[]> {
  const data = await apiRequest<SpaceNode[] | { items?: SpaceNode[] }>({
    method: 'GET',
    url: `/api/v1/spaces/${encodeURIComponent(spaceId)}/tree`,
    params: { parentId: parentId || undefined, page: 1, pageSize: 100 },
  })
  return unwrapList(data)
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

export const deleteACLPreset = (presetId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/acl/presets/${encodeURIComponent(presetId)}`,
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
    principalKind: 'user' | 'team' | 'authenticated'
    principalId?: string
    presetKey?: string
    effect?: 'allow' | 'deny'
    capabilities?: Capability[]
    inheritToChildren?: boolean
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
  apiRequest<{ accountId: string; revokedCount: number }>({
    method: 'DELETE',
    url: `/api/v1/admin/users/${encodeURIComponent(accountId)}/acl-audit`,
  })

// --- Sync Clients Fleet ---
export async function adminListSyncClients(params?: {
  accountId?: string
  page?: number
  pageSize?: number
}): Promise<{ items: SyncClient[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<{ items?: SyncClient[] } | SyncClient[]>({
    method: 'GET',
    url: '/api/v1/admin/sync/clients',
    params: {
      accountId: params?.accountId || undefined,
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

// --- RBAC ---
export async function listRbacRoles(): Promise<RbacRole[]> {
  const data = await apiRequest<RbacRole[] | { items?: RbacRole[] }>({
    method: 'GET',
    url: '/api/v1/admin/rbac/roles',
    params: { page: 1, pageSize: 100 },
  })
  return unwrapList(data)
}

export const createRbacRole = (body: { name: string; category?: string; description?: string }) =>
  apiRequest<RbacRole>({
    method: 'POST',
    url: '/api/v1/admin/rbac/roles',
    data: body,
  })

export const deleteRbacRole = (roleId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/rbac/roles/${encodeURIComponent(roleId)}`,
  })

export const setRolePermissions = (roleId: string, permissions: string[]) =>
  apiRequest<RbacRole>({
    method: 'PUT',
    url: `/api/v1/admin/rbac/roles/${encodeURIComponent(roleId)}/permissions`,
    data: { permissions },
  })

export async function listRbacPermissions(): Promise<RbacPermission[]> {
  const data = await apiRequest<RbacPermission[] | { items?: RbacPermission[] }>({
    method: 'GET',
    url: '/api/v1/admin/rbac/permissions',
    params: { page: 1, pageSize: 100 },
  })
  return unwrapList(data)
}

export const createRbacPermission = (body: { code: string; category?: string; description?: string }) =>
  apiRequest<RbacPermission>({
    method: 'POST',
    url: '/api/v1/admin/rbac/permissions',
    data: body,
  })

export const deleteRbacPermission = (permissionId: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/rbac/permissions/${encodeURIComponent(permissionId)}`,
  })

// --- Audit Logs (Bearer-only compliance endpoints) ---
export async function queryAuditLogs(
  bearerToken: string,
  params?: { action?: string; actor?: string; outcome?: string; page?: number; pageSize?: number },
): Promise<{ items: AuditFact[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<{ items?: AuditFact[] } | AuditFact[]>({
    method: 'GET',
    url: '/api/v1/admin/audit-logs',
    bearerToken,
    params: {
      action: params?.action || undefined,
      actor: params?.actor || undefined,
      outcome: params?.outcome || undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
  })
  return { items: unwrapList(res.data), page: res.page }
}

// Helper to mint a short-lived admin PAT for Bearer-only compliance queries right from session
export const createCompliancePAT = (name: string) =>
  apiRequest<{ item: { id: string }; token: string }>({
    method: 'POST',
    url: '/api/v1/me/tokens',
    data: {
      name,
      scopes: ['admin:read', 'admin:write'],
      expiresInDays: 1,
    },
  })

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

export async function listFeatureFlags(): Promise<FeatureFlag[]> {
  const data = await apiRequest<FeatureFlag[]>({
    method: 'GET',
    url: '/api/v1/admin/feature-flags',
    params: { page: 1, pageSize: 100 },
  })
  return unwrapList(data)
}

export const createFeatureFlag = (body: {
  key: string
  description?: string
  enabled: boolean
  rolloutPercent: number
  reason?: string
}) =>
  apiRequest<FeatureFlag>({
    method: 'POST',
    url: '/api/v1/admin/feature-flags',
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

export const inspectInvitation = (code: string) =>
  apiRequest<{ code: string; assigneeAccountId: string; assigneeUid: number; usedAt?: string }>({
    method: 'GET',
    url: `/api/v1/admin/invitations/${encodeURIComponent(code)}`,
  })

export const disableInvitation = (code: string) =>
  apiRequest<void>({
    method: 'DELETE',
    url: `/api/v1/admin/invitations/${encodeURIComponent(code)}`,
  })

// ---------- Initial Setup & Runtime Overview ----------
export interface SetupDefaults {
  dataDir: string
  configPath: string
  dbMode: 'embedded' | 'mongodb'
  embeddedPath: string
  dbName: string
  cacheMode: 'memory' | 'redis'
  storageDriver: 'local' | 's3'
  localRoot: string
  consoleUrlHint?: string
}

export interface SetupStatus {
  configured: boolean
  mode: 'setup' | 'running'
  isLoopbackRequest: boolean
  requiresSetupToken: boolean
  dbMode?: string
  cacheMode?: string
  storageDriver?: string
  configuredAt?: string
  defaults?: SetupDefaults
}

export interface SetupProbeResult {
  ok: boolean
  code: string
  message: string
  latencyMs: number
  details?: Record<string, unknown>
}

export interface SetupDatabaseConfig {
  mode: 'embedded' | 'mongodb'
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
  database: SetupDatabaseConfig
  cache: SetupCacheConfig
  objectStorage: SetupObjectStorageConfig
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

export const getSetupStatus = () =>
  apiRequest<SetupStatus>({
    method: 'GET',
    url: '/api/v1/system/setup/status',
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
