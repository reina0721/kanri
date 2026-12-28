import { createSHA256 } from 'hash-wasm'
import { apiRequest, apiRequestWithMeta, resolveApiUrl, unwrapList } from '@/lib/api/client'
import type { PageMeta } from '@/lib/api/types'
import type {
  ACLCapabilityInfo,
  ACLExplainResponse,
  ACLPreset,
  ACLRule,
  AccessRequestItem,
  AccessRequestProbe,
  AccessRequestTier,
  AclRoleOption,
  AiAskResponse,
  AiAssistAction,
  AiAssistResponse,
  AiMyUsage,
  ApprovalDiffPayload,
  ApprovalRequest,
  Capability,
  CommentAttachmentInput,
  CommentStatus,
  CommentStreamGrant,
  DirectoryUserCard,
  DocLifecycleStatus,
  ExtendedSpaceNode,
  LockKind,
  NodeACLPolicyResponse,
  NodeACLResponse,
  NodeComment,
  NodeLink,
  NodeLock,
  NodeVersion,
  ShareAccessPayload,
  ShareLink,
  SharePeekPayload,
  SharePreviewArtifactStatus,
  ShareSpreadsheetMeta,
  ShareSpreadsheetRowsPage,
  ShareTreeNode,
  SpaceACLResponse,
  SpacePropertySchema,
  SpaceRetentionStatus,
  StageSpec,
  TeamItem,
  VersionDiffPayload,
} from './types'

// --- Retention ---

export async function getSpaceRetentionStatus(
  spaceId: string,
  signal?: AbortSignal,
): Promise<SpaceRetentionStatus> {
  const raw = await apiRequest<Partial<SpaceRetentionStatus> & { legalHoldActive?: boolean; wormActive?: boolean }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/retention/status`,
    { signal },
  )
  const holds = Array.isArray(raw?.holds) ? raw.holds : []
  const wormPolicies = Array.isArray(raw?.wormPolicies) ? raw.wormPolicies : []
  return {
    spaceId: raw?.spaceId || spaceId,
    hasLegalHold: Boolean(raw?.hasLegalHold ?? raw?.legalHoldActive ?? holds.length > 0),
    hasWorm: Boolean(raw?.hasWorm ?? raw?.wormActive ?? wormPolicies.length > 0),
    holds,
    wormPolicies,
  }
}

// --- Node Locks ---

export async function getNodeLock(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<{ locked: boolean; lock: NodeLock | null }> {
  const res = await apiRequest<{ locked?: boolean; lock?: NodeLock | null }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { signal },
  )
  return {
    locked: Boolean(res?.locked && res?.lock),
    lock: res?.lock ?? null,
  }
}

export async function acquireNodeLock(
  spaceId: string,
  nodeId: string,
  payload?: { kind?: LockKind; reason?: string; ttlMinutes?: number },
): Promise<NodeLock> {
  return apiRequest<NodeLock>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { method: 'POST', body: payload ?? {} },
  )
}

export async function renewNodeLock(
  spaceId: string,
  nodeId: string,
  ttlMinutes?: number,
): Promise<NodeLock> {
  return apiRequest<NodeLock>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { method: 'PATCH', body: ttlMinutes ? { ttlMinutes } : {} },
  )
}

export async function releaseNodeLock(
  spaceId: string,
  nodeId: string,
  force = false,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/lock`,
    { method: 'DELETE', query: force ? { force: true } : undefined },
  )
}

// --- Node Metadata, Review, Property Schema & Download ---

export async function patchNodeMetadata(
  spaceId: string,
  nodeId: string,
  payload: {
    name?: string
    parentId?: string
    tags?: string[]
    ownerAccountId?: string
    lifecycleStatus?: DocLifecycleStatus | ''
    effectiveAt?: string | null
    reviewCycleDays?: number
    customProperties?: Record<string, unknown>
  },
): Promise<ExtendedSpaceNode> {
  return apiRequest<ExtendedSpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function markNodeReviewed(
  spaceId: string,
  nodeId: string,
): Promise<ExtendedSpaceNode> {
  return apiRequest<ExtendedSpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/review`,
    { method: 'POST' },
  )
}

export async function getSpacePropertySchema(
  spaceId: string,
  signal?: AbortSignal,
): Promise<SpacePropertySchema> {
  return apiRequest<SpacePropertySchema>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/property-schema`,
    { signal },
  )
}

export async function createControlledDownloadSession(
  spaceId: string,
  nodeId: string,
  versionNo?: number,
): Promise<{ downloadUrl?: string; url?: string; filename?: string; expiresAt?: string }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/download-session`,
    { method: 'POST', query: versionNo ? { versionNo } : undefined },
  )
}

// --- Directory & Teams & Roles ---

export async function searchUserDirectory(params: {
  q?: string
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: DirectoryUserCard[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<DirectoryUserCard[] | { items?: DirectoryUserCard[] }>(
    '/api/v1/users/directory',
    {
      query: {
        q: params.q || undefined,
        page: params.page ?? 1,
        pageSize: params.pageSize ?? 20,
      },
      signal: params.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function resolveDirectoryUsers(
  accountIds: string[],
): Promise<Record<string, DirectoryUserCard>> {
  const unique = Array.from(new Set(accountIds.map((id) => id.trim()).filter(Boolean)))
  if (unique.length === 0) return {}
  const data = await apiRequest<{ users?: Record<string, DirectoryUserCard> }>(
    '/api/v1/users/resolve',
    { method: 'POST', body: { accountIds: unique.slice(0, 100) } },
  )
  return data?.users ?? {}
}

export async function listTeams(params?: {
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<TeamItem[]> {
  const res = await apiRequestWithMeta<TeamItem[] | { items?: TeamItem[] }>('/api/v1/teams', {
    query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 100 },
    signal: params?.signal,
  })
  return unwrapList(res.data)
}

export async function listRbacRolesForAcl(): Promise<AclRoleOption[]> {
  try {
    const data = await apiRequest<AclRoleOption[] | { items?: AclRoleOption[] }>(
      '/api/v1/admin/rbac/roles',
      { query: { page: 1, pageSize: 100 } },
    )
    return unwrapList(data)
  } catch {
    return []
  }
}

// --- Comments & CAS Attachment Upload ---

export async function listNodeComments(
  spaceId: string,
  nodeId: string,
  params?: {
    versionNo?: number
    status?: CommentStatus | ''
    page?: number
    pageSize?: number
    signal?: AbortSignal
  },
): Promise<{ items: NodeComment[]; total: number }> {
  const res = await apiRequest<{ items?: NodeComment[]; total?: number } | NodeComment[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments`,
    {
      query: {
        versionNo: params?.versionNo && params.versionNo > 0 ? params.versionNo : undefined,
        status: params?.status || undefined,
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 100,
      },
      signal: params?.signal,
    },
  )
  if (Array.isArray(res)) {
    return { items: res, total: res.length }
  }
  const items = Array.isArray(res?.items) ? res.items : []
  return {
    items,
    total: typeof res?.total === 'number' ? res.total : items.length,
  }
}

export async function createNodeComment(
  spaceId: string,
  nodeId: string,
  payload: {
    body: string
    attachments?: CommentAttachmentInput[]
    versionNo?: number
    parentCommentId?: string
    anchorType?: string
    anchorRef?: string
  },
): Promise<NodeComment> {
  return apiRequest<NodeComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments`,
    { method: 'POST', body: payload },
  )
}

export async function updateNodeComment(
  spaceId: string,
  nodeId: string,
  commentId: string,
  body: string,
): Promise<NodeComment> {
  return apiRequest<NodeComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}`,
    { method: 'PATCH', body: { body } },
  )
}

export async function deleteNodeComment(
  spaceId: string,
  nodeId: string,
  commentId: string,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}`,
    { method: 'DELETE' },
  )
}

export async function resolveNodeComment(
  spaceId: string,
  nodeId: string,
  commentId: string,
): Promise<NodeComment> {
  return apiRequest<NodeComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}/resolve`,
    { method: 'POST' },
  )
}

export async function reopenNodeComment(
  spaceId: string,
  nodeId: string,
  commentId: string,
): Promise<NodeComment> {
  return apiRequest<NodeComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}/reopen`,
    { method: 'POST' },
  )
}

export async function createCommentAttachmentPreviewSession(
  spaceId: string,
  nodeId: string,
  commentId: string,
  blobHash: string,
): Promise<CommentStreamGrant> {
  return apiRequest<CommentStreamGrant>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}/attachments/${encodeURIComponent(blobHash)}/preview-session`,
    { method: 'POST' },
  )
}

export async function createCommentAttachmentDownloadSession(
  spaceId: string,
  nodeId: string,
  commentId: string,
  blobHash: string,
): Promise<CommentStreamGrant> {
  return apiRequest<CommentStreamGrant>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/comments/${encodeURIComponent(commentId)}/attachments/${encodeURIComponent(blobHash)}/download-session`,
    { method: 'POST' },
  )
}

interface UploadGrantResponse {
  url: string
  method?: string
  headers?: Record<string, string>
  fallbackGrant?: UploadGrantResponse
}

interface UploadSessionResponse {
  alreadyExists?: boolean
  blob?: { sha256: string; sizeBytes: number; mimeType: string }
  uploadId?: string
  uploadGrant?: UploadGrantResponse
  fallbackGrant?: UploadGrantResponse
}

async function computeBlobSha256(file: File): Promise<string> {
  const hasher = await createSHA256()
  hasher.init()
  const sliceSize = 4 * 1024 * 1024
  for (let offset = 0; offset < file.size; offset += sliceSize) {
    const buf = await file.slice(offset, Math.min(file.size, offset + sliceSize)).arrayBuffer()
    hasher.update(new Uint8Array(buf))
  }
  return hasher.digest('hex')
}

export async function uploadCommentAttachmentBlob(
  file: File,
): Promise<{ blobHash: string; filename: string; mimeType: string; sizeBytes: number }> {
  const sha256 = await computeBlobSha256(file)
  const mimeType = file.type || 'application/octet-stream'
  const session = await apiRequest<UploadSessionResponse>('/api/v1/storage/uploads', {
    method: 'POST',
    body: {
      expectedSha256: sha256,
      sizeBytes: file.size,
      mimeType,
      filename: file.name,
      multipart: false,
    },
  })

  if (session.alreadyExists) {
    return {
      blobHash: session.blob?.sha256 || sha256,
      filename: file.name,
      mimeType: session.blob?.mimeType || mimeType,
      sizeBytes: session.blob?.sizeBytes ?? file.size,
    }
  }

  if (!session.uploadId || !session.uploadGrant?.url) {
    throw new Error('Upload session missing grant')
  }

  const performPut = async (grant: UploadGrantResponse) => {
    const headers = new Headers(grant.headers ?? {})
    if (!headers.has('content-type')) {
      headers.set('Content-Type', mimeType)
    }
    const res = await fetch(resolveApiUrl(grant.url), {
      method: grant.method || 'PUT',
      headers,
      body: file,
      credentials: grant.url.startsWith('/') ? 'include' : 'omit',
    })
    if (!res.ok) {
      throw new Error(`Upload failed (${res.status})`)
    }
  }

  const fallback = session.fallbackGrant ?? session.uploadGrant.fallbackGrant
  try {
    await performPut(session.uploadGrant)
  } catch (err) {
    if (fallback?.url) {
      await performPut(fallback)
    } else {
      throw err
    }
  }

  const completed = await apiRequest<{ sha256: string; sizeBytes: number; mimeType: string }>(
    `/api/v1/storage/uploads/${encodeURIComponent(session.uploadId)}/complete`,
    { method: 'POST', body: {} },
  )

  return {
    blobHash: completed.sha256 || sha256,
    filename: file.name,
    mimeType: completed.mimeType || mimeType,
    sizeBytes: completed.sizeBytes ?? file.size,
  }
}

// --- Versions & Diff ---

export async function listNodeVersions(
  spaceId: string,
  nodeId: string,
  params?: { page?: number; pageSize?: number; signal?: AbortSignal },
): Promise<{ items: NodeVersion[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<NodeVersion[] | { items?: NodeVersion[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/versions`,
    {
      query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 30 },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function diffNodeVersions(
  spaceId: string,
  nodeId: string,
  fromVersion: number,
  toVersion: number,
): Promise<VersionDiffPayload> {
  return apiRequest<VersionDiffPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/versions/diff`,
    { query: { from: fromVersion, to: toVersion } },
  )
}

export async function restoreNodeVersion(
  spaceId: string,
  nodeId: string,
  versionNo: number,
): Promise<ExtendedSpaceNode> {
  return apiRequest<ExtendedSpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/versions/${versionNo}/restore`,
    { method: 'POST' },
  )
}

// --- Approvals ---

export interface SubmitApprovalPayload {
  nodeId?: string
  parentId?: string
  targetName?: string
  baseVersionNo?: number
  draftBlobHash?: string
  content?: string
  mimeType?: string
  title?: string
  changeNote?: string
  reviewerAccountIds?: string[]
  requiredApprovals?: number
  stages?: StageSpec[]
}

export async function listSpaceApprovals(
  spaceId: string,
  params?: {
    status?: string
    nodeId?: string
    page?: number
    pageSize?: number
    signal?: AbortSignal
  },
): Promise<{ items: ApprovalRequest[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<ApprovalRequest[] | { items?: ApprovalRequest[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals`,
    {
      query: {
        status: params?.status || undefined,
        nodeId: params?.nodeId || undefined,
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 30,
      },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function submitDocumentApproval(
  spaceId: string,
  payload: SubmitApprovalPayload,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals`,
    { method: 'POST', body: payload },
  )
}

export async function getDocumentApproval(
  spaceId: string,
  requestId: string,
  signal?: AbortSignal,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}`,
    { signal },
  )
}

export async function diffDocumentApproval(
  spaceId: string,
  requestId: string,
  signal?: AbortSignal,
): Promise<ApprovalDiffPayload> {
  return apiRequest<ApprovalDiffPayload>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/diff`,
    { signal },
  )
}

export async function approveDocumentApproval(
  spaceId: string,
  requestId: string,
  reviewNote?: string,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/approve`,
    { method: 'POST', body: reviewNote ? { reviewNote } : {} },
  )
}

export async function rejectDocumentApproval(
  spaceId: string,
  requestId: string,
  reviewNote?: string,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/reject`,
    { method: 'POST', body: reviewNote ? { reviewNote } : {} },
  )
}

export async function delegateDocumentApproval(
  spaceId: string,
  requestId: string,
  payload: { fromAccountId?: string; toAccountId: string; reason?: string },
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/delegate`,
    { method: 'POST', body: payload },
  )
}

export async function remindDocumentApproval(
  spaceId: string,
  requestId: string,
  note?: string,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/remind`,
    { method: 'POST', body: note ? { note } : {} },
  )
}

export async function withdrawDocumentApproval(
  spaceId: string,
  requestId: string,
  reviewNote?: string,
): Promise<ApprovalRequest> {
  return apiRequest<ApprovalRequest>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/withdraw`,
    { method: 'POST', body: reviewNote ? { reviewNote } : {} },
  )
}

// --- Links & Backlinks ---

export async function listNodeOutgoingLinks(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<NodeLink[]> {
  const data = await apiRequest<NodeLink[] | { items?: NodeLink[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/links`,
    { signal },
  )
  return unwrapList(data)
}

export async function listNodeBacklinks(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<NodeLink[]> {
  const data = await apiRequest<NodeLink[] | { items?: NodeLink[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/backlinks`,
    { signal },
  )
  return unwrapList(data)
}

// --- AI ---

export async function aiAskRag(payload: {
  question: string
  spaceId?: string
}): Promise<AiAskResponse> {
  return apiRequest<AiAskResponse>('/api/v1/ai/ask', {
    method: 'POST',
    body: payload,
    timeoutMs: 60_000,
  })
}

export async function aiEditorAssist(payload: {
  action: AiAssistAction
  content: string
}): Promise<AiAssistResponse> {
  return apiRequest<AiAssistResponse>('/api/v1/ai/assist', {
    method: 'POST',
    body: payload,
    timeoutMs: 60_000,
  })
}

export async function getMyAiUsage(signal?: AbortSignal): Promise<AiMyUsage> {
  return apiRequest<AiMyUsage>('/api/v1/ai/usage/me', { signal })
}

// --- ACL ---

export async function listACLCapabilities(): Promise<ACLCapabilityInfo[]> {
  const data = await apiRequest<ACLCapabilityInfo[] | { items?: ACLCapabilityInfo[] }>(
    '/api/v1/acl/capabilities',
  )
  return unwrapList(data)
}

export async function listACLPresets(): Promise<ACLPreset[]> {
  const data = await apiRequest<ACLPreset[] | { items?: ACLPreset[] }>('/api/v1/acl/presets')
  return unwrapList(data)
}

export async function getSpaceACL(spaceId: string): Promise<SpaceACLResponse> {
  return apiRequest<SpaceACLResponse>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/acl`)
}

export async function getNodeACL(spaceId: string, nodeId: string): Promise<NodeACLResponse> {
  return apiRequest<NodeACLResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl`,
  )
}

export async function setNodeACLInheritance(
  spaceId: string,
  nodeId: string,
  inheritParent: boolean,
): Promise<{ spaceId: string; nodeId: string; inheritParent: boolean }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/inheritance`,
    { method: 'PUT', body: { inheritParent } },
  )
}

export async function getNodeACLPolicy(
  spaceId: string,
  nodeId: string,
): Promise<NodeACLPolicyResponse> {
  return apiRequest<NodeACLPolicyResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/policy`,
  )
}

export async function updateNodeACLPolicy(
  spaceId: string,
  nodeId: string,
  payload: {
    inheritParent?: boolean
    requireStepUp2FA?: boolean
    approvalRequired?: boolean
    allowedCidrs?: string[]
  },
): Promise<NodeACLPolicyResponse> {
  return apiRequest<NodeACLPolicyResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/policy`,
    { method: 'PUT', body: payload },
  )
}

export interface CreateACLRuleInput {
  principalKind: 'user' | 'team' | 'role' | 'all_users'
  principalId?: string
  includeSubteams?: boolean
  teamRoleScope?: 'any' | 'manager_and_above' | 'owner_only'
  presetKey?: string
  effect?: 'allow' | 'deny'
  capabilities?: Capability[]
  inheritToChildren?: boolean
  expiresAt?: string | null
  note?: string
}

export interface UpdateACLRuleInput {
  effect?: 'allow' | 'deny'
  capabilities?: Capability[]
  inheritToChildren?: boolean
  includeSubteams?: boolean
  teamRoleScope?: 'any' | 'manager_and_above' | 'owner_only'
  expiresAt?: string | null
  note?: string
}

export async function createSpaceACLRule(
  spaceId: string,
  payload: CreateACLRuleInput,
): Promise<{ rules: ACLRule[] }> {
  return apiRequest(`/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules`, {
    method: 'POST',
    body: payload,
  })
}

export async function createNodeACLRule(
  spaceId: string,
  nodeId: string,
  payload: CreateACLRuleInput,
): Promise<{ rules: ACLRule[] }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/rules`,
    { method: 'POST', body: payload },
  )
}

export async function updateACLRule(
  spaceId: string,
  ruleId: string,
  payload: UpdateACLRuleInput,
): Promise<ACLRule> {
  return apiRequest<ACLRule>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules/${encodeURIComponent(ruleId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteACLRule(spaceId: string, ruleId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules/${encodeURIComponent(ruleId)}`,
    { method: 'DELETE' },
  )
}

export async function explainSpaceACL(
  spaceId: string,
  accountId?: string,
): Promise<ACLExplainResponse> {
  return apiRequest<ACLExplainResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/effective`,
    { query: { accountId: accountId || undefined } },
  )
}

export async function explainNodeACL(
  spaceId: string,
  nodeId: string,
  accountId?: string,
): Promise<ACLExplainResponse> {
  return apiRequest<ACLExplainResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/effective`,
    { query: { accountId: accountId || undefined } },
  )
}

// --- Access Requests ---

export async function probeAccessRequestTarget(
  spaceId: string,
  nodeId?: string,
  signal?: AbortSignal,
): Promise<AccessRequestProbe> {
  return apiRequest<AccessRequestProbe>('/api/v1/access-requests/probe', {
    query: { spaceId, nodeId: nodeId || undefined },
    signal,
  })
}

export async function createAccessRequest(payload: {
  spaceId: string
  nodeId?: string
  requestedTier: AccessRequestTier
  reason?: string
}): Promise<AccessRequestItem> {
  return apiRequest<AccessRequestItem>('/api/v1/access-requests', {
    method: 'POST',
    body: payload,
  })
}

export async function remindAccessRequest(requestId: string): Promise<AccessRequestItem> {
  return apiRequest<AccessRequestItem>(
    `/api/v1/access-requests/${encodeURIComponent(requestId)}/remind`,
    { method: 'POST', body: {} },
  )
}

// --- Shares ---

export async function listSpaceShares(spaceId: string, nodeId?: string): Promise<ShareLink[]> {
  const items: ShareLink[] = []
  for (let page = 1; page <= 20; page += 1) {
    const res = await apiRequestWithMeta<ShareLink[] | { items?: ShareLink[] }>(
      `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`,
      { query: { nodeId: nodeId || undefined, page } },
    )
    items.push(...unwrapList(res.data))
    if (!res.page?.hasMore) break
  }
  return items
}

export async function createShareLink(
  spaceId: string,
  payload: {
    nodeId: string
    mode?: 'preview_only' | 'preview_and_download'
    accessScope?: 'internal' | 'public'
    password?: string
    expiresAt?: string
    maxViews?: number
  },
): Promise<ShareLink> {
  return apiRequest<ShareLink>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/shares`, {
    method: 'POST',
    body: payload,
  })
}

export async function revokeShareLink(spaceId: string, shareId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/shares/${encodeURIComponent(shareId)}`,
    { method: 'DELETE' },
  )
}

export async function peekShareLink(
  token: string,
  signal?: AbortSignal,
): Promise<SharePeekPayload> {
  return apiRequest<SharePeekPayload>(`/api/v1/shares/${encodeURIComponent(token)}`, { signal })
}

export async function accessShareLink(
  token: string,
  password?: string,
  openingId?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(`/api/v1/shares/${encodeURIComponent(token)}/access`, {
    method: 'POST',
    body: { password: password || undefined, openingId: openingId || undefined },
  })
}

export async function listShareTree(
  token: string,
  payload?: {
    password?: string
    viewToken?: string
    parentId?: string
    page?: number
    pageSize?: number
  },
): Promise<{ items: ShareTreeNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<ShareTreeNode[] | { items?: ShareTreeNode[] }>(
    `/api/v1/shares/${encodeURIComponent(token)}/tree`,
    {
      method: 'POST',
      query: { page: payload?.page ?? 1, pageSize: payload?.pageSize ?? 100 },
      body: {
        password: payload?.password || undefined,
        viewToken: payload?.viewToken || undefined,
        parentId: payload?.parentId || undefined,
      },
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function accessShareNode(
  token: string,
  nodeId: string,
  password?: string,
  viewToken?: string,
): Promise<ShareAccessPayload> {
  return apiRequest<ShareAccessPayload>(
    `/api/v1/shares/${encodeURIComponent(token)}/nodes/${encodeURIComponent(nodeId)}/access`,
    {
      method: 'POST',
      body: { password: password || undefined, viewToken: viewToken || undefined },
    },
  )
}

export function getShareArchiveZipUrl(token: string, password?: string): string {
  const base = resolveApiUrl(`/api/v1/shares/${encodeURIComponent(token)}/archive.zip`)
  if (!password) return base
  return `${base}?${new URLSearchParams({ password }).toString()}`
}

export interface SharePreviewAuth {
  nodeId?: string
  viewToken?: string
  password?: string
  signal?: AbortSignal
}

function shareAuthHeaders(auth?: SharePreviewAuth): Record<string, string> | undefined {
  const headers: Record<string, string> = {}
  if (auth?.viewToken) headers['X-Kanri-Share-View-Token'] = auth.viewToken
  if (auth?.password) headers['X-Kanri-Share-Password'] = auth.password
  return Object.keys(headers).length > 0 ? headers : undefined
}

export async function getSharePreviewStatus(
  token: string,
  auth?: SharePreviewAuth,
): Promise<SharePreviewArtifactStatus> {
  return apiRequest<SharePreviewArtifactStatus>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/status`,
    {
      query: auth?.nodeId ? { nodeId: auth.nodeId } : undefined,
      headers: shareAuthHeaders(auth),
      signal: auth?.signal,
    },
  )
}

export async function triggerSharePreviewRender(
  token: string,
  force = false,
  auth?: SharePreviewAuth,
): Promise<SharePreviewArtifactStatus> {
  return apiRequest<SharePreviewArtifactStatus>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/render`,
    {
      method: 'POST',
      body: {
        force: force || undefined,
        nodeId: auth?.nodeId || undefined,
        viewToken: auth?.viewToken || undefined,
        password: auth?.password || undefined,
      },
      headers: shareAuthHeaders(auth),
      signal: auth?.signal,
    },
  )
}

export function getSharePreviewDocumentUrl(
  token: string,
  auth?: { nodeId?: string; viewToken?: string; password?: string; cacheKey?: string },
): string {
  const base = resolveApiUrl(`/api/v1/shares/${encodeURIComponent(token)}/preview/document`)
  const params = new URLSearchParams()
  if (auth?.nodeId) params.set('nodeId', auth.nodeId)
  if (auth?.viewToken) params.set('viewToken', auth.viewToken)
  if (auth?.password) params.set('password', auth.password)
  if (auth?.cacheKey) params.set('v', auth.cacheKey)
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

export async function getShareSpreadsheetMeta(
  token: string,
  auth?: SharePreviewAuth,
): Promise<ShareSpreadsheetMeta> {
  return apiRequest<ShareSpreadsheetMeta>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/spreadsheet/meta`,
    {
      query: auth?.nodeId ? { nodeId: auth.nodeId } : undefined,
      headers: shareAuthHeaders(auth),
      signal: auth?.signal,
    },
  )
}

export async function getShareSpreadsheetRows(
  token: string,
  sheetIndex: number,
  options?: SharePreviewAuth & { offset?: number; limit?: number; q?: string },
): Promise<ShareSpreadsheetRowsPage> {
  return apiRequest<ShareSpreadsheetRowsPage>(
    `/api/v1/shares/${encodeURIComponent(token)}/preview/spreadsheet/sheets/${sheetIndex}/rows`,
    {
      query: {
        nodeId: options?.nodeId,
        offset: options?.offset,
        limit: options?.limit,
        q: options?.q || undefined,
      },
      headers: shareAuthHeaders(options),
      signal: options?.signal,
    },
  )
}
