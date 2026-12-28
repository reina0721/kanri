import {
  apiRequest,
  apiRequestWithMeta,
  resolveApiUrl,
  unwrapList,
  type PageMeta,
  type Space,
} from '@/lib/api'

// ---------------------------------------------------------------------------
// 1. Actionable Inbox (Notifications + Approvals + Access Requests)
// ---------------------------------------------------------------------------

export interface NormalizedNotification {
  notificationId: string
  kind: string
  title: string
  body?: string
  read: boolean
  readAt?: string
  spaceId?: string
  nodeId?: string
  resourceId?: string
  actorAccountId?: string
  linkPath?: string
  createdAt: string
}

interface RawNotification {
  notificationId: string
  kind?: string
  type?: string
  title: string
  body?: string
  read?: boolean
  readAt?: string | null
  spaceId?: string
  nodeId?: string
  resourceId?: string
  actorAccountId?: string
  linkPath?: string
  createdAt: string
}

export async function fetchNotifications(params?: {
  unreadOnly?: boolean
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: NormalizedNotification[]; total: number; unreadCount: number }> {
  const res = await apiRequest<
    | RawNotification[]
    | { items?: RawNotification[]; total?: number; unread?: number; unreadCount?: number }
  >('/api/v1/me/notifications', {
    query: {
      unreadOnly: params?.unreadOnly ? 'true' : undefined,
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
    signal: params?.signal,
  })
  const rawItems = unwrapList(res)
  const items: NormalizedNotification[] = rawItems.map((it) => {
    const isRead = typeof it.read === 'boolean' ? it.read : Boolean(it.readAt)
    return {
      notificationId: it.notificationId,
      kind: it.kind || it.type || 'system',
      title: it.title,
      body: it.body,
      read: isRead,
      readAt: it.readAt || undefined,
      spaceId: it.spaceId,
      nodeId: it.nodeId,
      resourceId: it.resourceId,
      actorAccountId: it.actorAccountId,
      linkPath: it.linkPath,
      createdAt: it.createdAt,
    }
  })
  const total = !Array.isArray(res) && typeof res?.total === 'number' ? res.total : items.length
  const unreadCount =
    !Array.isArray(res) && typeof res?.unread === 'number'
      ? res.unread
      : !Array.isArray(res) && typeof res?.unreadCount === 'number'
        ? res.unreadCount
        : items.filter((n) => !n.read).length
  return { items, total, unreadCount }
}

export async function markNotificationRead(notificationId: string): Promise<void> {
  await apiRequest(`/api/v1/me/notifications/${encodeURIComponent(notificationId)}/read`, {
    method: 'POST',
  })
}

export async function markAllNotificationsRead(): Promise<void> {
  await apiRequest('/api/v1/me/notifications/read-all', { method: 'POST' })
}

export interface ApprovalStage {
  index: number
  name?: string
  status: string
  reviewerAccountIds?: string[]
  requiredApprovals?: number
  approvals?: Array<{ accountId: string; reviewNote?: string; approvedAt?: string }>
  slaHours?: number
  dueAt?: string
}

export interface ApprovalRequestItem {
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
  status: string
  submitterAccountId: string
  reviewerAccountIds?: string[]
  requiredApprovals?: number
  stages?: ApprovalStage[]
  currentStageIndex?: number
  createdAt: string
  updatedAt?: string
  expiresAt?: string
}

export interface ApprovalDiffLine {
  op: 'equal' | 'insert' | 'delete' | string
  text: string
  oldLine?: number
  newLine?: number
}

export interface ApprovalDiffResult {
  requestId: string
  nodeId?: string
  baseVersionNo?: number
  lines: ApprovalDiffLine[]
}

export async function fetchPendingApprovals(params?: {
  role?: 'pending_my_review' | 'submitted' | 'all'
  status?: string
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: ApprovalRequestItem[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<ApprovalRequestItem[] | { items?: ApprovalRequestItem[] }>(
    '/api/v1/me/approvals',
    {
      query: {
        role: params?.role ?? 'pending_my_review',
        status: params?.status ?? 'pending',
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 50,
      },
      signal: params?.signal,
    },
  )
  return { items: unwrapList(res.data), page: res.page }
}

export async function fetchApprovalDiff(
  spaceId: string,
  requestId: string,
  signal?: AbortSignal,
): Promise<ApprovalDiffResult> {
  return apiRequest<ApprovalDiffResult>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/diff`,
    { signal },
  )
}

export async function approveDocApproval(
  spaceId: string,
  requestId: string,
  reviewNote?: string,
): Promise<ApprovalRequestItem> {
  return apiRequest<ApprovalRequestItem>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/approve`,
    {
      method: 'POST',
      body: reviewNote?.trim() ? { reviewNote: reviewNote.trim() } : {},
    },
  )
}

export async function rejectDocApproval(
  spaceId: string,
  requestId: string,
  reviewNote?: string,
): Promise<ApprovalRequestItem> {
  return apiRequest<ApprovalRequestItem>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/approvals/${encodeURIComponent(requestId)}/reject`,
    {
      method: 'POST',
      body: reviewNote?.trim() ? { reviewNote: reviewNote.trim() } : {},
    },
  )
}

export type AccessRequestTier = 'viewer' | 'commenter' | 'download' | 'editor' | 'manager'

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
  targetKind: 'space' | 'node' | string
  targetId: string
  targetName?: string
  targetNodeKind?: string
  requesterAccountId: string
  requester?: AccessRequestActorSummary
  requestedTier: AccessRequestTier
  reason?: string
  status: string
  approverAccountIds?: string[]
  grantedTier?: AccessRequestTier
  reviewNote?: string
  createdAt: string
  updatedAt?: string
}

export async function fetchAccessRequestsInbox(params?: {
  scope?: 'review' | 'mine'
  status?: 'pending' | 'approved' | 'rejected' | 'cancelled'
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: AccessRequestItem[]; total: number }> {
  const res = await apiRequest<
    AccessRequestItem[] | { items?: AccessRequestItem[]; total?: number }
  >('/api/v1/access-requests/inbox', {
    query: {
      scope: params?.scope ?? 'review',
      status: params?.status ?? 'pending',
      page: params?.page ?? 1,
      pageSize: params?.pageSize ?? 50,
    },
    signal: params?.signal,
  })
  const items = unwrapList(res)
  const total = !Array.isArray(res) && typeof res?.total === 'number' ? res.total : items.length
  return { items, total }
}

export async function approveAccessRequest(
  requestId: string,
  payload: {
    grantedTier?: AccessRequestTier
    expiresAt?: string
    inheritToChildren?: boolean
    reviewNote?: string
  } = {},
): Promise<AccessRequestItem> {
  return apiRequest<AccessRequestItem>(
    `/api/v1/access-requests/${encodeURIComponent(requestId)}/approve`,
    { method: 'POST', body: payload },
  )
}

export async function rejectAccessRequest(
  requestId: string,
  payload: { reviewNote?: string } = {},
): Promise<AccessRequestItem> {
  return apiRequest<AccessRequestItem>(
    `/api/v1/access-requests/${encodeURIComponent(requestId)}/reject`,
    { method: 'POST', body: payload },
  )
}

// ---------------------------------------------------------------------------
// 2. Tasks Center & User Directory
// ---------------------------------------------------------------------------

export type BackendTaskStatus = 'open' | 'done'
export type BackendTaskPriority = 'p0' | 'p1' | 'p2' | 'normal'
export type UiTaskPriority = 'urgent' | 'high' | 'medium' | 'low'
export type KanbanColumnId = 'todo' | 'in_progress' | 'done'

export interface CollabTask {
  taskId: string
  title: string
  description?: string
  status: BackendTaskStatus
  priority: BackendTaskPriority
  creatorAccountId: string
  assigneeIds: string[]
  dueAt?: string
  completedAt?: string
  sourceSpaceId?: string
  sourceNodeId?: string
  sourceBlockRef?: string
  createdAt: string
  updatedAt: string
}

export function uiPriorityToBackend(p: UiTaskPriority | BackendTaskPriority): BackendTaskPriority {
  switch (p) {
    case 'urgent':
    case 'p0':
      return 'p0'
    case 'high':
    case 'p1':
      return 'p1'
    case 'medium':
    case 'p2':
      return 'p2'
    default:
      return 'normal'
  }
}

export function backendPriorityToUi(p?: string): UiTaskPriority {
  switch ((p || '').toLowerCase()) {
    case 'p0':
    case 'urgent':
      return 'urgent'
    case 'p1':
    case 'high':
      return 'high'
    case 'p2':
    case 'medium':
      return 'medium'
    default:
      return 'low'
  }
}

export async function fetchMyTasks(params?: {
  scope?: 'assigned' | 'created' | 'all'
  status?: 'open' | 'done' | 'all'
  signal?: AbortSignal
}): Promise<CollabTask[]> {
  const data = await apiRequest<CollabTask[] | { items?: CollabTask[] }>('/api/v1/me/tasks', {
    query: {
      scope: params?.scope,
      status: params?.status,
    },
    signal: params?.signal,
  })
  return unwrapList(data).map((t) => ({
    ...t,
    status: t.status === 'done' ? 'done' : 'open',
    priority: uiPriorityToBackend(t.priority as BackendTaskPriority),
    assigneeIds: Array.isArray(t.assigneeIds) ? t.assigneeIds : [],
  }))
}

export async function createCollabTask(payload: {
  title: string
  description?: string
  priority?: BackendTaskPriority
  assigneeIds?: string[]
  dueAt?: string
  sourceSpaceId?: string
  sourceNodeId?: string
}): Promise<CollabTask> {
  return apiRequest<CollabTask>('/api/v1/tasks', {
    method: 'POST',
    body: payload,
  })
}

export async function updateCollabTask(
  taskId: string,
  payload: {
    title?: string
    description?: string
    status?: BackendTaskStatus
    priority?: BackendTaskPriority
    assigneeIds?: string[]
    dueAt?: string
  },
): Promise<CollabTask> {
  return apiRequest<CollabTask>(`/api/v1/tasks/${encodeURIComponent(taskId)}`, {
    method: 'PATCH',
    body: payload,
  })
}

export async function deleteCollabTask(taskId: string): Promise<void> {
  await apiRequest<void>(`/api/v1/tasks/${encodeURIComponent(taskId)}`, {
    method: 'DELETE',
  })
}

export interface DirectoryUserCard {
  accountId: string
  uid?: number
  username?: string
  nickname?: string
  email?: string
  avatar?: string
  department?: string
  jobTitle?: string
}

export async function searchUserDirectory(params: {
  q?: string
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<DirectoryUserCard[]> {
  const res = await apiRequestWithMeta<DirectoryUserCard[] | { items?: DirectoryUserCard[] }>(
    '/api/v1/users/directory',
    {
      query: {
        q: params.q?.trim() || undefined,
        page: params.page ?? 1,
        pageSize: params.pageSize ?? 20,
      },
      signal: params.signal,
    },
  )
  return unwrapList(res.data)
}

export async function resolveDirectoryUsers(
  accountIds: string[],
  signal?: AbortSignal,
): Promise<Record<string, DirectoryUserCard>> {
  const unique = Array.from(new Set(accountIds.map((id) => id.trim()).filter(Boolean)))
  if (unique.length === 0) return {}
  try {
    const data = await apiRequest<{ users?: Record<string, DirectoryUserCard> }>(
      '/api/v1/users/resolve',
      {
        method: 'POST',
        body: { accountIds: unique.slice(0, 100) },
        signal,
      },
    )
    return data?.users ?? {}
  } catch {
    return {}
  }
}

// ---------------------------------------------------------------------------
// 3. Space Calendar & Reviews Due
// ---------------------------------------------------------------------------

export interface WorkspaceCalendarEvent {
  eventId: string
  source?: string
  spaceId?: string
  nodeId?: string
  tableId?: string
  recordId?: string
  fieldId?: string
  title: string
  startAt: string
  endAt?: string
  status?: string
  color?: string
}

export async function fetchCalendarEvents(params?: {
  from?: string
  to?: string
  spaceIds?: string[]
  limit?: number
  signal?: AbortSignal
}): Promise<WorkspaceCalendarEvent[]> {
  const data = await apiRequest<
    WorkspaceCalendarEvent[] | { items?: WorkspaceCalendarEvent[] }
  >('/api/v1/calendar/events', {
    query: {
      from: params?.from,
      to: params?.to,
      spaceIds: params?.spaceIds?.length ? params.spaceIds.join(',') : undefined,
      limit: params?.limit ?? 200,
    },
    signal: params?.signal,
  })
  return unwrapList(data).map((ev, idx) => ({
    ...ev,
    eventId: ev.eventId || (ev as unknown as { id?: string }).id || `ev-${idx}`,
  }))
}

export interface ReviewDueItem {
  spaceId: string
  spaceName?: string
  nodeId: string
  name: string
  path?: string
  ownerAccountId?: string
  lifecycleStatus?: string
  reviewCycleDays?: number
  nextReviewAt: string
  lastReviewedAt?: string | null
  overdue: boolean
}

export async function fetchMyDueReviews(
  days?: number,
  signal?: AbortSignal,
): Promise<ReviewDueItem[]> {
  const data = await apiRequest<ReviewDueItem[] | { items?: ReviewDueItem[] }>(
    '/api/v1/me/reviews-due',
    {
      query: days !== undefined ? { days } : undefined,
      signal,
    },
  )
  return unwrapList(data)
}

export async function markDocumentReviewed(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/review`,
    { method: 'POST' },
  )
}

// ---------------------------------------------------------------------------
// 4. AI Assistant & Visual MCP Hub
// ---------------------------------------------------------------------------

export interface AiCitation {
  index: number
  spaceId: string
  nodeId: string
  title: string
  snippet: string
  score: number
}

export interface AiAskResult {
  answer: string
  citations: AiCitation[]
  promptTokens: number
  completionTokens: number
  model: string
}

export interface AiSearchHit {
  spaceId: string
  nodeId: string
  title: string
  path?: string
  snippet: string
  score: number
  vectorScore?: number
  keywordScore?: number
}

export interface AiDailyUsage {
  day: string
  promptTokens: number
  completionTokens: number
  totalTokens: number
  requests: number
  dailyQuota: number
}

export interface McpCallLog {
  logId: string
  accountId?: string
  tokenId?: string
  toolName: string
  spaceId?: string
  nodeId?: string
  status: string
  durationMs: number
  summary?: string
  createdAt: string
}

export async function askAiRag(payload: {
  question: string
  spaceId?: string
}): Promise<AiAskResult> {
  return apiRequest<AiAskResult>('/api/v1/ai/ask', {
    method: 'POST',
    body: payload,
    timeoutMs: 60_000,
  })
}

export async function searchAiSemantic(payload: {
  query: string
  spaceId?: string
  limit?: number
}): Promise<AiSearchHit[]> {
  const data = await apiRequest<{ items?: AiSearchHit[] } | AiSearchHit[]>('/api/v1/ai/search', {
    method: 'POST',
    body: payload,
  })
  return unwrapList(data)
}

export async function fetchMyAiUsage(signal?: AbortSignal): Promise<AiDailyUsage> {
  return apiRequest<AiDailyUsage>('/api/v1/ai/usage/me', { signal })
}

export async function fetchMcpLogs(limit = 50, signal?: AbortSignal): Promise<McpCallLog[]> {
  const data = await apiRequest<{ items?: McpCallLog[] } | McpCallLog[]>('/api/v1/mcp/logs', {
    query: { limit },
    signal,
  })
  return unwrapList(data)
}

export async function mintMcpToken(payload: {
  name: string
  scopes: string[]
  allowedSpaceIds?: string[]
  expiresInDays?: number
}): Promise<{ token: string; tokenPrefix?: string; name: string }> {
  const res = await apiRequest<{
    token?: string
    rawToken?: string
    item?: { name?: string; tokenPrefix?: string }
  }>('/api/v1/me/tokens', {
    method: 'POST',
    body: {
      name: payload.name,
      scopes: payload.scopes,
      allowedSpaceIds:
        payload.allowedSpaceIds && payload.allowedSpaceIds.length > 0
          ? payload.allowedSpaceIds
          : undefined,
      expiresInDays: payload.expiresInDays ?? 90,
    },
  })
  return {
    token: res.token || res.rawToken || '',
    tokenPrefix: res.item?.tokenPrefix,
    name: res.item?.name || payload.name,
  }
}

export function resolveMcpEndpointUrl(publicUrl?: string): string {
  const path = resolveApiUrl('/api/v1/mcp')
  if (/^https?:\/\//i.test(path)) return path
  const base =
    (publicUrl || '').replace(/\/+$/, '') ||
    (typeof window !== 'undefined' ? window.location.origin : 'http://localhost:5173')
  return `${base}${path.startsWith('/') ? '' : '/'}${path}`
}

// ---------------------------------------------------------------------------
// 5. Personal Workbench Helpers
// ---------------------------------------------------------------------------

export interface EnrichedSpace extends Space {
  publicAccessLevel?: string
  fileCount?: number
  folderCount?: number
  logicalUsedBytes?: number
  quotaBytes?: number
}

export async function fetchEnrichedSpaces(signal?: AbortSignal): Promise<EnrichedSpace[]> {
  const res = await apiRequestWithMeta<EnrichedSpace[] | { items?: EnrichedSpace[] }>(
    '/api/v1/spaces',
    {
      query: { page: 1, pageSize: 100 },
      signal,
    },
  )
  return unwrapList(res.data)
}

export interface RecentDocItem {
  spaceId: string
  spaceName?: string
  nodeId: string
  name: string
  kind?: string
  mimeType?: string
  path?: string
  action?: string
  accessedAt?: string
  updatedAt?: string
}

interface RawRecentItem {
  spaceId: string
  spaceName?: string
  nodeId: string
  nodeName?: string
  name?: string
  nodeKind?: string
  kind?: string
  mimeType?: string
  path?: string
  action?: string
  accessedAt?: string
  updatedAt?: string
}

export async function fetchMyRecentDocs(
  limit = 12,
  signal?: AbortSignal,
): Promise<RecentDocItem[]> {
  const data = await apiRequest<RawRecentItem[] | { items?: RawRecentItem[] }>(
    '/api/v1/me/recent',
    {
      query: { limit },
      signal,
    },
  )
  return unwrapList(data).map((it) => ({
    spaceId: it.spaceId,
    spaceName: it.spaceName,
    nodeId: it.nodeId,
    name: it.nodeName || it.name || it.nodeId,
    kind: it.nodeKind || it.kind || 'file',
    mimeType: it.mimeType,
    path: it.path,
    action: it.action,
    accessedAt: it.accessedAt || it.updatedAt,
    updatedAt: it.updatedAt || it.accessedAt,
  }))
}

export interface ActivityFeedItem {
  spaceId: string
  spaceName?: string
  revisionNo?: number
  actorAccountId?: string
  actorName?: string
  source?: string
  summary?: string
  op?: string
  action?: string
  nodeId?: string
  nodeName?: string
  targetName?: string
  createdAt: string
}

export async function fetchMyActivityFeed(
  limit = 15,
  signal?: AbortSignal,
): Promise<ActivityFeedItem[]> {
  const data = await apiRequest<ActivityFeedItem[] | { items?: ActivityFeedItem[] }>(
    '/api/v1/me/activity',
    {
      query: { limit },
      signal,
    },
  )
  return unwrapList(data)
}
