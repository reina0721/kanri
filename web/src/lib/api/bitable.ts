import { apiRequest } from './client'

export type BitableFieldType =
  | 'text'
  | 'number'
  | 'single_select'
  | 'multi_select'
  | 'date'
  | 'checkbox'
  | 'person'
  | 'url'
  | 'email'
  | 'phone'
  | 'attachment'
  | 'rating'
  | 'progress'
  | 'formula'
  | 'relation'
  | 'rollup'
  | 'lookup'
  | 'created_at'
  | 'updated_at'
  | 'created_by'
  | 'auto_number'

export type BitableViewType =
  | 'grid'
  | 'kanban'
  | 'timeline'
  | 'calendar'
  | 'gallery'
  | 'list'
  | 'form'
  | 'dashboard'

export interface BitableSelectOption {
  id: string
  label: string
  color?: string
}

export interface BitableTable {
  tableId: string
  spaceId: string
  nodeId: string
  name: string
  description?: string
  icon?: string
  orderIndex: number
  createdBy?: string
  createdAt: string
  updatedAt: string
}

export interface BitableField {
  fieldId: string
  tableId: string
  name: string
  type: BitableFieldType
  primary?: boolean
  width: number
  orderIndex: number
  config: Record<string, unknown>
  createdAt: string
  updatedAt: string
}

export interface BitableView {
  viewId: string
  tableId: string
  name: string
  type: BitableViewType
  orderIndex: number
  formToken?: string
  formPublic?: boolean
  config: Record<string, unknown>
  createdAt: string
  updatedAt: string
}

export interface BitableRecord {
  recordId: string
  tableId: string
  pageNodeId?: string
  cells: Record<string, unknown>
  computed?: Record<string, unknown>
  sortRank?: string
  version: number
  submittedByFormId?: string
  createdBy?: string
  updatedBy?: string
  createdAt: string
  updatedAt: string
}

export interface BitableAutomationRule {
  ruleId: string
  tableId: string
  name: string
  enabled: boolean
  triggerType: 'record.created' | 'record.updated' | 'field.equals'
  triggerConfig?: Record<string, unknown>
  actionType: 'update_field' | 'notify_assignee' | 'create_record'
  actionConfig?: Record<string, unknown>
  runCount?: number
  lastRunAt?: string
  createdAt: string
}

export interface BitableAutomationRun {
  runId: string
  ruleId: string
  tableId: string
  recordId: string
  status: string
  depth: number
  summary: string
  createdAt: string
}

export interface WorkspaceCalendarEvent {
  eventId: string
  source: string
  spaceId: string
  nodeId: string
  tableId?: string
  recordId?: string
  fieldId?: string
  title: string
  startAt: string
  endAt: string
  status?: string
  color?: string
}

export interface BitableRecordComment {
  commentId: string
  recordId: string
  authorAccountId: string
  body: string
  createdAt: string
}

export interface BitableSnapshot {
  spaceId: string
  nodeId: string
  tables: BitableTable[]
  fields: BitableField[]
  views: BitableView[]
}

export interface BitableRecordsPage {
  items: BitableRecord[]
  total: number
  page: number
  pageSize: number
}

export interface BitableFormPublicView {
  formToken: string
  viewId: string
  tableId: string
  title: string
  description?: string
  fields: BitableField[]
  config: Record<string, unknown>
}

export async function getBitableSnapshot(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<BitableSnapshot> {
  return apiRequest<BitableSnapshot>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable`,
    { signal },
  )
}

export async function createBitableTable(
  spaceId: string,
  nodeId: string,
  payload: { name: string; description?: string; icon?: string },
): Promise<BitableTable> {
  return apiRequest<BitableTable>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables`,
    { method: 'POST', body: payload },
  )
}

export async function deleteBitableTable(
  spaceId: string,
  nodeId: string,
  tableId: string,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}`,
    { method: 'DELETE' },
  )
}

export async function createBitableField(
  spaceId: string,
  nodeId: string,
  tableId: string,
  payload: {
    name: string
    type: BitableFieldType
    width?: number
    orderIndex?: number
    config?: Record<string, unknown>
  },
): Promise<BitableField> {
  return apiRequest<BitableField>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/fields`,
    { method: 'POST', body: payload },
  )
}

export async function updateBitableField(
  spaceId: string,
  nodeId: string,
  fieldId: string,
  payload: {
    name?: string
    width?: number
    orderIndex?: number
    config?: Record<string, unknown>
  },
): Promise<BitableField> {
  return apiRequest<BitableField>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/fields/${encodeURIComponent(fieldId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteBitableField(
  spaceId: string,
  nodeId: string,
  fieldId: string,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/fields/${encodeURIComponent(fieldId)}`,
    { method: 'DELETE' },
  )
}

export async function createBitableView(
  spaceId: string,
  nodeId: string,
  tableId: string,
  payload: {
    name: string
    type: BitableViewType
    formPublic?: boolean
    config?: Record<string, unknown>
  },
): Promise<BitableView> {
  return apiRequest<BitableView>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/views`,
    { method: 'POST', body: payload },
  )
}

export async function updateBitableView(
  spaceId: string,
  nodeId: string,
  viewId: string,
  payload: {
    name?: string
    formPublic?: boolean
    config?: Record<string, unknown>
  },
): Promise<BitableView> {
  return apiRequest<BitableView>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/views/${encodeURIComponent(viewId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteBitableView(
  spaceId: string,
  nodeId: string,
  viewId: string,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/views/${encodeURIComponent(viewId)}`,
    { method: 'DELETE' },
  )
}

export async function listBitableRecords(
  spaceId: string,
  nodeId: string,
  tableId: string,
  params?: { page?: number; pageSize?: number; signal?: AbortSignal },
): Promise<BitableRecordsPage> {
  return apiRequest<BitableRecordsPage>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/records`,
    {
      query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 200 },
      signal: params?.signal,
    },
  )
}

export async function createBitableRecord(
  spaceId: string,
  nodeId: string,
  tableId: string,
  cells: Record<string, unknown>,
  sortRank?: string,
  pageNodeId?: string,
): Promise<BitableRecord> {
  return apiRequest<BitableRecord>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/records`,
    { method: 'POST', body: { cells, sortRank, pageNodeId } },
  )
}

export async function patchBitableRecord(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
  payload: {
    cells: Record<string, unknown>
    sortRank?: string
    pageNodeId?: string
    expectedVersion?: number
  },
): Promise<BitableRecord> {
  return apiRequest<BitableRecord>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteBitableRecord(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}`,
    { method: 'DELETE' },
  )
}

export async function listBitableRecordComments(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
): Promise<BitableRecordComment[]> {
  return apiRequest<BitableRecordComment[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}/comments`,
  )
}

export async function addBitableRecordComment(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
  body: string,
): Promise<BitableRecordComment> {
  return apiRequest<BitableRecordComment>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}/comments`,
    { method: 'POST', body: { body } },
  )
}

export async function getPublicBitableForm(
  formToken: string,
  signal?: AbortSignal,
): Promise<BitableFormPublicView> {
  return apiRequest<BitableFormPublicView>(
    `/api/v1/bitable/forms/${encodeURIComponent(formToken)}`,
    { signal },
  )
}

export async function submitPublicBitableForm(
  formToken: string,
  cells: Record<string, unknown>,
): Promise<{ recordId: string; createdAt: string }> {
  return apiRequest<{ recordId: string; createdAt: string }>(
    `/api/v1/bitable/forms/${encodeURIComponent(formToken)}/submit`,
    { method: 'POST', body: { cells } },
  )
}

export async function listBitableAutomations(
  spaceId: string,
  nodeId: string,
  tableId: string,
): Promise<BitableAutomationRule[]> {
  const res = await apiRequest<{ items: BitableAutomationRule[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/automations`,
  )
  return res.items ?? []
}

export async function createBitableAutomation(
  spaceId: string,
  nodeId: string,
  tableId: string,
  payload: {
    name: string
    enabled?: boolean
    triggerType: 'record.created' | 'record.updated' | 'field.equals'
    triggerConfig?: Record<string, unknown>
    actionType: 'update_field' | 'notify_assignee' | 'create_record'
    actionConfig?: Record<string, unknown>
  },
): Promise<BitableAutomationRule> {
  return apiRequest<BitableAutomationRule>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/automations`,
    { method: 'POST', body: payload },
  )
}

export async function deleteBitableAutomation(
  spaceId: string,
  nodeId: string,
  ruleId: string,
): Promise<void> {
  await apiRequest<void>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/automations/${encodeURIComponent(ruleId)}`,
    { method: 'DELETE' },
  )
}

export async function listBitableAutomationRuns(
  spaceId: string,
  nodeId: string,
  ruleId: string,
  limit = 30,
): Promise<BitableAutomationRun[]> {
  const res = await apiRequest<{ items: BitableAutomationRun[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/automations/${encodeURIComponent(ruleId)}/runs?limit=${limit}`,
  )
  return res.items ?? []
}

export async function importBitableSpreadsheet(
  spaceId: string,
  nodeId: string,
  payload: { tableName?: string; fileName: string; contentBase64?: string; csvText?: string },
): Promise<{ table: BitableTable; fieldCount: number; importedRows: number }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/import`,
    { method: 'POST', body: payload },
  )
}

export function buildBitableExportXlsxUrl(spaceId: string, nodeId: string, tableId: string): string {
  return `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/export.xlsx`
}

export async function listWorkspaceCalendarEvents(params?: {
  spaceIds?: string[]
  from?: string
  to?: string
  limit?: number
}): Promise<WorkspaceCalendarEvent[]> {
  const qs = new URLSearchParams()
  if (params?.spaceIds?.length) qs.set('spaceIds', params.spaceIds.join(','))
  if (params?.from) qs.set('from', params.from)
  if (params?.to) qs.set('to', params.to)
  if (params?.limit) qs.set('limit', String(params.limit))
  const suffix = qs.toString() ? `?${qs.toString()}` : ''
  const res = await apiRequest<{ items: WorkspaceCalendarEvent[] }>(`/api/v1/calendar/events${suffix}`)
  return res.items ?? []
}
