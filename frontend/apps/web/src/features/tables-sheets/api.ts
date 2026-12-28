'use client'

import {
  apiRequest,
  apiRequestWithMeta,
  feedbackAPI,
  KanriApiError,
  resolveApiUrl,
  unwrapList,
  type PageMeta,
} from '@/lib/api'

// ── 21 Field Types & 8 View Types ────────────────────────────────────────────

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

export type BitableRowHeight = 'compact' | 'normal' | 'tall' | 'extra'

export type BitableAggregationFn = 'none' | 'count' | 'filled' | 'empty_ratio' | 'sum' | 'avg' | 'min' | 'max'

export interface BitableSelectOption {
  id: string
  label: string
  color?: string
}

export interface BitableAttachmentItem {
  blobHash: string
  name: string
  mimeType?: string
  sizeBytes?: number
  url?: string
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
  docRoomKey?: string
  hasDocBody?: boolean
  docPreviewSnippet?: string
  docUpdatedAt?: string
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

export interface BitableRecordDoc {
  recordId: string
  tableId: string
  spaceId: string
  nodeId: string
  roomKey: string
  docJson: Record<string, unknown>
  plainText?: string
  updatedBy?: string
  updatedAt?: string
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

export type BitableFilterOperator =
  | 'eq'
  | 'neq'
  | 'contains'
  | 'not_contains'
  | 'starts_with'
  | 'is_empty'
  | 'is_not_empty'
  | 'gt'
  | 'gte'
  | 'lt'
  | 'lte'
  | 'before_today'
  | 'after_today'
  | 'contains_me'

export interface BitableViewFilterCondition {
  id?: string
  fieldId: string
  operator: BitableFilterOperator
  value?: unknown
}

export interface BitableViewFilterGroup {
  conjunction: 'and' | 'or'
  conditions: BitableViewFilterCondition[]
  groups?: BitableViewFilterGroup[]
}

export interface BitableViewSortRule {
  fieldId: string
  desc?: boolean
}

export interface BitableRecordGroupSummary {
  key: string
  fieldId: string
  count: number
  recordIds: string[]
}

export interface BitableQueryRequest {
  viewId?: string
  filterGroup?: BitableViewFilterGroup
  sorts?: BitableViewSortRule[]
  groupBy?: string[]
  aggregations?: Record<string, string>
  page?: number
  pageSize?: number
}

export interface BitableQueryResponse {
  items: BitableRecord[]
  total: number
  page: number
  pageSize: number
  groups?: BitableRecordGroupSummary[]
  aggregations?: Record<string, unknown>
}

export interface BitableBatchPatchItem {
  recordId: string
  cells: Record<string, unknown>
  baseCells?: Record<string, unknown>
  expectedVersion?: number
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

export interface BitableImportResult {
  table: BitableTable
  fieldCount: number
  importedRows: number
}

export interface DirectoryUserCard {
  accountId: string
  uid?: number
  username?: string
  nickname?: string
  displayName?: string
  avatar?: string
  department?: string
  jobTitle?: string
  email?: string
}

// ── Route Helpers ────────────────────────────────────────────────────────────

function basePath(spaceId: string, nodeId: string): string {
  return `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable`
}

// ── Snapshot, Tables, Fields, Views ──────────────────────────────────────────

export async function getBitableSnapshot(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<BitableSnapshot> {
  return apiRequest<BitableSnapshot>(basePath(spaceId, nodeId), { signal })
}

export async function createBitableTable(
  spaceId: string,
  nodeId: string,
  payload: { name: string; description?: string; icon?: string },
): Promise<BitableTable> {
  return apiRequest<BitableTable>(`${basePath(spaceId, nodeId)}/tables`, {
    method: 'POST',
    body: payload,
  })
}

export async function deleteBitableTable(
  spaceId: string,
  nodeId: string,
  tableId: string,
): Promise<void> {
  await apiRequest(`${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}`, {
    method: 'DELETE',
  })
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
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/fields`,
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
    `${basePath(spaceId, nodeId)}/fields/${encodeURIComponent(fieldId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteBitableField(
  spaceId: string,
  nodeId: string,
  fieldId: string,
): Promise<void> {
  await apiRequest(`${basePath(spaceId, nodeId)}/fields/${encodeURIComponent(fieldId)}`, {
    method: 'DELETE',
  })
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
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/views`,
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
    `${basePath(spaceId, nodeId)}/views/${encodeURIComponent(viewId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteBitableView(
  spaceId: string,
  nodeId: string,
  viewId: string,
): Promise<void> {
  await apiRequest(`${basePath(spaceId, nodeId)}/views/${encodeURIComponent(viewId)}`, {
    method: 'DELETE',
  })
}

// ── Records, Query & Batch Patch ─────────────────────────────────────────────

export async function listBitableRecords(
  spaceId: string,
  nodeId: string,
  tableId: string,
  params?: { page?: number; pageSize?: number; signal?: AbortSignal },
): Promise<{ items: BitableRecord[]; total: number; page: number; pageSize: number }> {
  return apiRequest(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records`,
    {
      query: { page: params?.page ?? 1, pageSize: params?.pageSize ?? 200 },
      signal: params?.signal,
    },
  )
}

export async function queryBitableRecords(
  spaceId: string,
  nodeId: string,
  tableId: string,
  body: BitableQueryRequest,
  signal?: AbortSignal,
): Promise<BitableQueryResponse> {
  return apiRequest<BitableQueryResponse>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records/query`,
    {
      method: 'POST',
      body: {
        page: body.page ?? 1,
        pageSize: body.pageSize ?? 200,
        ...(body.viewId ? { viewId: body.viewId } : {}),
        ...(body.filterGroup &&
        (body.filterGroup.conditions.length > 0 ||
          (body.filterGroup.groups && body.filterGroup.groups.length > 0))
          ? { filterGroup: body.filterGroup }
          : {}),
        ...(body.sorts && body.sorts.length > 0 ? { sorts: body.sorts } : {}),
        ...(body.groupBy && body.groupBy.length > 0 ? { groupBy: body.groupBy } : {}),
        ...(body.aggregations && Object.keys(body.aggregations).length > 0
          ? { aggregations: body.aggregations }
          : {}),
      },
      signal,
    },
  )
}

export async function createBitableRecord(
  spaceId: string,
  nodeId: string,
  tableId: string,
  payload: { cells?: Record<string, unknown>; sortRank?: string },
): Promise<BitableRecord> {
  return apiRequest<BitableRecord>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records`,
    { method: 'POST', body: payload },
  )
}

export async function patchBitableRecord(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
  payload: {
    cells?: Record<string, unknown>
    baseCells?: Record<string, unknown>
    sortRank?: string
    expectedVersion?: number
  },
): Promise<BitableRecord> {
  return apiRequest<BitableRecord>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function batchPatchBitableRecords(
  spaceId: string,
  nodeId: string,
  tableId: string,
  patches: BitableBatchPatchItem[],
): Promise<BitableRecord[]> {
  const res = await apiRequest<{ items?: BitableRecord[] } | BitableRecord[]>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records/batch-patch`,
    { method: 'POST', body: { patches } },
  )
  return unwrapList(res)
}

export async function deleteBitableRecord(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
): Promise<void> {
  await apiRequest(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}`,
    { method: 'DELETE' },
  )
}

// ── Record Rich Doc & Comments ───────────────────────────────────────────────

export async function getBitableRecordDoc(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
  signal?: AbortSignal,
): Promise<BitableRecordDoc> {
  return apiRequest<BitableRecordDoc>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}/doc`,
    { signal },
  )
}

export async function saveBitableRecordDoc(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
  payload: { docJson: Record<string, unknown>; plainText: string },
): Promise<BitableRecordDoc> {
  return apiRequest<BitableRecordDoc>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}/doc`,
    { method: 'PUT', body: payload },
  )
}

export async function listBitableRecordComments(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
  signal?: AbortSignal,
): Promise<BitableRecordComment[]> {
  const res = await apiRequest<BitableRecordComment[] | { items?: BitableRecordComment[] }>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}/comments`,
    { signal },
  )
  return unwrapList(res)
}

export async function addBitableRecordComment(
  spaceId: string,
  nodeId: string,
  tableId: string,
  recordId: string,
  body: string,
): Promise<BitableRecordComment> {
  return apiRequest<BitableRecordComment>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/records/${encodeURIComponent(recordId)}/comments`,
    { method: 'POST', body: { body } },
  )
}

// ── Automations ──────────────────────────────────────────────────────────────

export async function listBitableAutomations(
  spaceId: string,
  nodeId: string,
  tableId: string,
  signal?: AbortSignal,
): Promise<BitableAutomationRule[]> {
  const res = await apiRequest<{ items?: BitableAutomationRule[] } | BitableAutomationRule[]>(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/automations`,
    { signal },
  )
  return unwrapList(res)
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
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/automations`,
    { method: 'POST', body: payload },
  )
}

export async function deleteBitableAutomation(
  spaceId: string,
  nodeId: string,
  ruleId: string,
): Promise<void> {
  await apiRequest(`${basePath(spaceId, nodeId)}/automations/${encodeURIComponent(ruleId)}`, {
    method: 'DELETE',
  })
}

export async function listBitableAutomationRuns(
  spaceId: string,
  nodeId: string,
  ruleId: string,
  limit = 30,
): Promise<BitableAutomationRun[]> {
  const res = await apiRequest<{ items?: BitableAutomationRun[] } | BitableAutomationRun[]>(
    `${basePath(spaceId, nodeId)}/automations/${encodeURIComponent(ruleId)}/runs`,
    { query: { limit } },
  )
  return unwrapList(res)
}

// ── Import & Export ──────────────────────────────────────────────────────────

export async function importBitableSpreadsheet(
  spaceId: string,
  nodeId: string,
  payload: {
    tableName?: string
    fileName?: string
    contentBase64?: string
    csvText?: string
  },
): Promise<BitableImportResult> {
  return apiRequest<BitableImportResult>(`${basePath(spaceId, nodeId)}/import`, {
    method: 'POST',
    body: payload,
    timeoutMs: 60_000,
  })
}

export async function importBitableFile(
  spaceId: string,
  nodeId: string,
  file: File,
  tableName?: string,
): Promise<BitableImportResult> {
  const fd = new FormData()
  fd.append('file', file)
  if (tableName) fd.append('tableName', tableName)
  return apiRequest<BitableImportResult>(`${basePath(spaceId, nodeId)}/import`, {
    method: 'POST',
    body: fd,
    timeoutMs: 60_000,
  })
}

export function getBitableExportXlsxUrl(spaceId: string, nodeId: string, tableId: string): string {
  return resolveApiUrl(
    `${basePath(spaceId, nodeId)}/tables/${encodeURIComponent(tableId)}/export.xlsx`,
  )
}

export async function downloadBitableTableXlsx(
  spaceId: string,
  nodeId: string,
  tableId: string,
  fallbackFilename: string,
): Promise<void> {
  const url = getBitableExportXlsxUrl(spaceId, nodeId, tableId)
  const res = await fetch(url, {
    method: 'GET',
    credentials: 'include',
    headers: { 'X-Client-Platform': 'web' },
  })
  if (!res.ok) {
    let code = 'bitable.export_failed'
    let message = `Export failed (${res.status})`
    try {
      const json = (await res.json()) as { error?: { code?: string; message?: string } }
      if (json?.error?.code) code = json.error.code
      if (json?.error?.message) message = json.error.message
    } catch {
      // ignore non-JSON error body
    }
    throw new KanriApiError(res.status, code, message)
  }
  const blob = await res.blob()
  const blobUrl = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = blobUrl
  a.download = fallbackFilename
  a.click()
  URL.revokeObjectURL(blobUrl)
}

// ── Directory Users & CAS Attachments ────────────────────────────────────────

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

export async function resolveUserCards(
  accountIds: string[],
): Promise<Record<string, DirectoryUserCard>> {
  const unique = Array.from(new Set(accountIds.map((s) => s.trim()).filter(Boolean)))
  if (unique.length === 0) return {}
  try {
    const res = await apiRequest<{ users?: Record<string, DirectoryUserCard> }>(
      '/api/v1/users/resolve',
      {
        method: 'POST',
        body: { accountIds: unique.slice(0, 100) },
      },
    )
    return res?.users ?? {}
  } catch {
    return {}
  }
}

export async function uploadBitableAttachment(file: File): Promise<BitableAttachmentItem> {
  const blob = await feedbackAPI.uploadBlobQuick(file)
  return {
    blobHash: blob.sha256,
    name: file.name,
    mimeType: blob.mimeType,
    sizeBytes: blob.sizeBytes,
  }
}
