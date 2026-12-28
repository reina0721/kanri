import { apiRequest, apiRequestWithMeta, unwrapList } from './client'
import type {
  BookmarkItem,
  CalendarEventItem,
  DocTemplate,
  PageMeta,
  RealtimeTicketGrant,
  ShareItem,
  SpaceNode,
  TaskItem,
} from './types'

// Search
export async function searchLibraryNodes(params: {
  q?: string
  spaceId?: string
  kind?: 'folder' | 'file'
  tags?: string
  mimePrefix?: string
  updatedAfter?: string
  page?: number
  pageSize?: number
  signal?: AbortSignal
}): Promise<{ items: SpaceNode[]; page?: PageMeta }> {
  const res = await apiRequestWithMeta<SpaceNode[] | { items?: SpaceNode[] }>('/api/v1/search', {
    query: {
      q: params.q?.trim() || undefined,
      spaceId: params.spaceId || undefined,
      kind: params.kind,
      tags: params.tags || undefined,
      mimePrefix: params.mimePrefix || undefined,
      updatedAfter: params.updatedAfter || undefined,
      page: params.page ?? 1,
      pageSize: params.pageSize ?? 25,
    },
    signal: params.signal,
  })
  return { items: unwrapList(res.data), page: res.page }
}

// Bookmarks, Recent, Activity, Shares, Tags
export async function listBookmarks(signal?: AbortSignal): Promise<BookmarkItem[]> {
  const data = await apiRequest<BookmarkItem[] | { items?: BookmarkItem[] }>(
    '/api/v1/me/bookmarks',
    { signal },
  )
  return unwrapList(data)
}

export async function addBookmark(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/me/bookmarks/${encodeURIComponent(spaceId)}/${encodeURIComponent(nodeId)}`,
    { method: 'PUT' },
  )
}

export async function removeBookmark(spaceId: string, nodeId: string): Promise<void> {
  await apiRequest(
    `/api/v1/me/bookmarks/${encodeURIComponent(spaceId)}/${encodeURIComponent(nodeId)}`,
    { method: 'DELETE' },
  )
}

export async function listMyRecent(signal?: AbortSignal): Promise<SpaceNode[]> {
  const data = await apiRequest<SpaceNode[] | { items?: SpaceNode[] }>('/api/v1/me/recent', {
    signal,
  })
  return unwrapList(data)
}

export async function listMyActivity(
  signal?: AbortSignal,
): Promise<Array<{ id?: string; action: string; targetName?: string; spaceId?: string; nodeId?: string; actorName?: string; createdAt: string }>> {
  const data = await apiRequest<
    | Array<{ id?: string; action: string; targetName?: string; spaceId?: string; nodeId?: string; actorName?: string; createdAt: string }>
    | { items?: Array<{ id?: string; action: string; targetName?: string; spaceId?: string; nodeId?: string; actorName?: string; createdAt: string }> }
  >('/api/v1/me/activity', { signal })
  return unwrapList(data)
}

export async function listMyShares(signal?: AbortSignal): Promise<ShareItem[]> {
  const data = await apiRequest<ShareItem[] | { items?: ShareItem[] }>('/api/v1/me/shares', {
    signal,
  })
  return unwrapList(data)
}

export async function listSharedWithMe(signal?: AbortSignal): Promise<ShareItem[]> {
  const data = await apiRequest<ShareItem[] | { items?: ShareItem[] }>(
    '/api/v1/me/shared-with-me',
    { signal },
  )
  return unwrapList(data)
}

export async function listGlobalTags(
  signal?: AbortSignal,
): Promise<Array<{ tag: string; count: number }>> {
  const data = await apiRequest<
    Array<{ tag: string; count: number }> | { items?: Array<{ tag: string; count: number }> }
  >('/api/v1/tags', { signal })
  return unwrapList(data)
}

// Tasks, Calendar, Templates, Approvals, Access Requests
export async function listMyTasks(signal?: AbortSignal): Promise<TaskItem[]> {
  const data = await apiRequest<TaskItem[] | { items?: TaskItem[] }>('/api/v1/me/tasks', {
    signal,
  })
  return unwrapList(data)
}

export async function createTask(payload: {
  title: string
  description?: string
  priority?: string
  assigneeIds?: string[]
  dueAt?: string
  sourceSpaceId?: string
  sourceNodeId?: string
  sourceBlockRef?: string
}): Promise<TaskItem> {
  const body: Record<string, unknown> = { title: payload.title }
  if (payload.description) body.description = payload.description
  if (payload.priority) body.priority = payload.priority
  if (payload.assigneeIds) body.assigneeIds = payload.assigneeIds
  if (payload.dueAt) body.dueAt = payload.dueAt
  if (payload.sourceSpaceId) body.sourceSpaceId = payload.sourceSpaceId
  if (payload.sourceNodeId) body.sourceNodeId = payload.sourceNodeId
  if (payload.sourceBlockRef) body.sourceBlockRef = payload.sourceBlockRef
  return apiRequest<TaskItem>('/api/v1/tasks', { method: 'POST', body })
}

export async function updateTask(
  taskId: string,
  payload: Partial<Pick<TaskItem, 'title' | 'status' | 'priority' | 'dueAt'>>,
): Promise<TaskItem> {
  return apiRequest<TaskItem>(`/api/v1/tasks/${encodeURIComponent(taskId)}`, {
    method: 'PATCH',
    body: payload,
  })
}

export async function listCalendarEvents(params?: {
  from?: string
  to?: string
  spaceIds?: string
  limit?: number
  signal?: AbortSignal
}): Promise<CalendarEventItem[]> {
  const data = await apiRequest<CalendarEventItem[] | { items?: CalendarEventItem[] }>(
    '/api/v1/calendar/events',
    {
      query: {
        from: params?.from,
        to: params?.to,
        spaceIds: params?.spaceIds,
        limit: params?.limit ?? 100,
      },
      signal: params?.signal,
    },
  )
  return unwrapList(data)
}

export async function listGlobalTemplates(signal?: AbortSignal): Promise<DocTemplate[]> {
  const data = await apiRequest<DocTemplate[] | { items?: DocTemplate[] }>('/api/v1/templates', {
    signal,
  })
  return unwrapList(data)
}

export async function listMyApprovals(signal?: AbortSignal): Promise<unknown[]> {
  const data = await apiRequest<unknown[] | { items?: unknown[] }>('/api/v1/me/approvals', {
    signal,
  })
  return unwrapList(data)
}

export async function listAccessRequestsInbox(signal?: AbortSignal): Promise<unknown[]> {
  const data = await apiRequest<unknown[] | { items?: unknown[] }>(
    '/api/v1/access-requests/inbox',
    { signal },
  )
  return unwrapList(data)
}

// AI & MCP
export async function askAi(payload: {
  question: string
  spaceId?: string
}): Promise<{ answer: string; citations?: Array<{ spaceId: string; nodeId: string; title: string; snippet?: string }> }> {
  const body: { question: string; spaceId?: string } = {
    question: payload.question,
  }
  if (payload.spaceId) {
    body.spaceId = payload.spaceId
  }
  return apiRequest('/api/v1/ai/ask', { method: 'POST', body })
}

export async function getAiUsageMe(signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiRequest('/api/v1/ai/usage/me', { signal })
}

export async function getMcpLogs(signal?: AbortSignal): Promise<unknown[]> {
  const data = await apiRequest<unknown[] | { items?: unknown[] }>('/api/v1/mcp/logs', { signal })
  return unwrapList(data)
}

// Public Share & Public Form
export async function getPublicShareMeta(token: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiRequest(`/api/v1/shares/${encodeURIComponent(token)}`, { signal })
}

export async function getPublicFormMeta(shareToken: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiRequest(`/api/v1/forms/public/${encodeURIComponent(shareToken)}`, { signal })
}

// Realtime Ticket
export async function issueRealtimeTicket(channels?: string[]): Promise<RealtimeTicketGrant> {
  return apiRequest<RealtimeTicketGrant>('/api/v1/realtime/tickets', {
    method: 'POST',
    body: channels && channels.length > 0 ? { channels } : {},
  })
}
