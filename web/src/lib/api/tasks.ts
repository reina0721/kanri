import { apiRequest } from './client'

export interface CollabTask {
  taskId: string
  title: string
  description?: string
  status: 'open' | 'done'
  priority: 'p0' | 'p1' | 'p2' | 'normal'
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

export async function listMyTasks(params?: {
  scope?: 'assigned' | 'created' | 'all'
  status?: 'open' | 'done' | 'all'
  signal?: AbortSignal
}): Promise<CollabTask[]> {
  return apiRequest<CollabTask[]>('/api/v1/me/tasks', {
    query: {
      scope: params?.scope,
      status: params?.status,
    },
    signal: params?.signal,
  })
}

export async function createTask(payload: {
  title: string
  description?: string
  priority?: 'p0' | 'p1' | 'p2' | 'normal'
  assigneeIds?: string[]
  dueAt?: string
  sourceSpaceId?: string
  sourceNodeId?: string
  sourceBlockRef?: string
}): Promise<CollabTask> {
  return apiRequest<CollabTask>('/api/v1/tasks', {
    method: 'POST',
    body: payload,
  })
}

export async function updateTask(
  taskId: string,
  payload: {
    title?: string
    description?: string
    status?: 'open' | 'done'
    priority?: 'p0' | 'p1' | 'p2' | 'normal'
    assigneeIds?: string[]
    dueAt?: string
  },
): Promise<CollabTask> {
  return apiRequest<CollabTask>(`/api/v1/tasks/${encodeURIComponent(taskId)}`, {
    method: 'PATCH',
    body: payload,
  })
}

export async function deleteTask(taskId: string): Promise<void> {
  await apiRequest<void>(`/api/v1/tasks/${encodeURIComponent(taskId)}`, {
    method: 'DELETE',
  })
}

export async function syncDocTasks(
  spaceId: string,
  nodeId: string,
  items: Array<{ blockRef: string; title: string; checked: boolean; assigneeIds?: string[] }>,
): Promise<CollabTask[]> {
  return apiRequest<CollabTask[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/doc-tasks/sync`,
    { method: 'POST', body: { items } },
  )
}
