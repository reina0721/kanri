import {
  apiRequest,
  resolveApiUrl,
  unwrapList,
  type DocTemplate,
  type SpaceNode,
} from '@/lib/api'
import type {
  BitablePublicFormView,
  FormAnalytics,
  FormDefinition,
  FormSharePolicy,
  FormSubmission,
  GuestUploadGrant,
  PublicFormView,
  UpdateFormPolicyPayload,
  UploadedGuestAttachment,
} from './forms/types'

// ============================================================================
// Standalone Forms Studio API
// ============================================================================

function normalizeFormDefinition(res: FormDefinition): FormDefinition {
  return {
    ...res,
    headerConfig: res.headerConfig ?? {},
    pages:
      Array.isArray(res.pages) && res.pages.length > 0
        ? res.pages
        : [{ pageId: 'page_1', title: 'Page 1', orderIndex: 0 }],
    questions: Array.isArray(res.questions) ? res.questions : [],
    logicRules: Array.isArray(res.logicRules) ? res.logicRules : [],
  }
}

function normalizeFormSharePolicy(res: FormSharePolicy): FormSharePolicy {
  return {
    ...res,
    thankYouConfig: res.thankYouConfig ?? {},
  }
}

export async function getFormDefinition(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<FormDefinition> {
  const res = await apiRequest<FormDefinition>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form`,
    { signal },
  )
  return normalizeFormDefinition(res)
}

export async function saveFormDefinition(
  spaceId: string,
  nodeId: string,
  def: FormDefinition,
  options?: { baseSchemaVersion?: number },
): Promise<FormDefinition> {
  const body =
    options?.baseSchemaVersion !== undefined
      ? { ...def, baseSchemaVersion: options.baseSchemaVersion }
      : def
  const res = await apiRequest<FormDefinition>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form`,
    {
      method: 'PUT',
      body,
    },
  )
  return normalizeFormDefinition(res)
}

export async function getFormSharePolicy(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<FormSharePolicy> {
  const res = await apiRequest<FormSharePolicy>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form/policy`,
    { signal },
  )
  return normalizeFormSharePolicy(res)
}

export async function updateFormSharePolicy(
  spaceId: string,
  nodeId: string,
  patch: UpdateFormPolicyPayload,
): Promise<FormSharePolicy> {
  const res = await apiRequest<FormSharePolicy>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form/policy`,
    {
      method: 'PATCH',
      body: patch,
    },
  )
  return normalizeFormSharePolicy(res)
}

export async function regenerateFormShareToken(
  spaceId: string,
  nodeId: string,
): Promise<FormSharePolicy> {
  const res = await apiRequest<FormSharePolicy>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form/policy/regenerate-token`,
    {
      method: 'POST',
    },
  )
  return normalizeFormSharePolicy(res)
}

export async function getFormAnalytics(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<FormAnalytics> {
  const res = await apiRequest<FormAnalytics>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form/analytics`,
    { signal },
  )
  return {
    ...res,
    questions: Array.isArray(res.questions) ? res.questions : [],
  }
}

export async function listFormSubmissions(
  spaceId: string,
  nodeId: string,
  params?: { page?: number; pageSize?: number; signal?: AbortSignal },
): Promise<{ items: FormSubmission[]; total: number }> {
  const res = await apiRequest<{ items?: FormSubmission[]; total?: number }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form/submissions`,
    {
      query: {
        page: params?.page ?? 1,
        pageSize: params?.pageSize ?? 25,
      },
      signal: params?.signal,
    },
  )
  const items = Array.isArray(res?.items) ? res.items : []
  const total = typeof res?.total === 'number' ? res.total : items.length
  return { items, total }
}

export async function deleteFormSubmission(
  spaceId: string,
  nodeId: string,
  submissionId: string,
): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form/submissions/${encodeURIComponent(submissionId)}`,
    { method: 'DELETE' },
  )
}

export async function downloadFormSubmissionsCsv(
  spaceId: string,
  nodeId: string,
  fallbackFilename: string,
): Promise<void> {
  const url = resolveApiUrl(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/form/submissions/export`,
  )
  const res = await fetch(url, {
    method: 'GET',
    credentials: 'include',
    cache: 'no-store',
  })
  if (!res.ok) {
    throw new Error(`Export failed (${res.status})`)
  }
  const blob = await res.blob()
  const cd = res.headers.get('content-disposition') ?? ''
  const match = cd.match(/filename\*?=(?:UTF-8''|")?([^";]+)/i)
  const filename = match?.[1] ? decodeURIComponent(match[1].replace(/"$/g, '')) : fallbackFilename
  triggerBrowserDownload(blob, filename)
}

// ============================================================================
// Public Standalone Form & Bitable Form API
// ============================================================================

export async function getPublicStandaloneForm(
  shareToken: string,
  password?: string,
  preview?: boolean,
  signal?: AbortSignal,
): Promise<PublicFormView> {
  const headers: Record<string, string> = {}
  if (password) {
    headers['X-Form-Password'] = password
  }
  const res = await apiRequest<PublicFormView>(
    `/api/v1/forms/public/${encodeURIComponent(shareToken)}`,
    {
      headers,
      query: preview ? { preview: '1' } : undefined,
      signal,
    },
  )
  return {
    ...res,
    headerConfig: res.headerConfig ?? {},
    pages:
      Array.isArray(res.pages) && res.pages.length > 0
        ? res.pages
        : [{ pageId: 'page_1', title: 'Page 1', orderIndex: 0 }],
    questions: Array.isArray(res.questions) ? res.questions : [],
    logicRules: Array.isArray(res.logicRules) ? res.logicRules : [],
    thankYouConfig: res.thankYouConfig ?? {},
  }
}

export async function submitPublicStandaloneForm(
  shareToken: string,
  payload: {
    password?: string
    guestTicket?: string
    answers: Record<string, unknown>
    durationSeconds: number
  },
): Promise<FormSubmission> {
  return apiRequest<FormSubmission>(
    `/api/v1/forms/public/${encodeURIComponent(shareToken)}`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function listMyPublicFormSubmissions(
  shareToken: string,
  password?: string,
  signal?: AbortSignal,
): Promise<FormSubmission[]> {
  const headers: Record<string, string> = {}
  if (password) {
    headers['X-Form-Password'] = password
  }
  const res = await apiRequest<FormSubmission[] | { items?: FormSubmission[] }>(
    `/api/v1/forms/public/${encodeURIComponent(shareToken)}/my-submissions`,
    { headers, signal },
  )
  return unwrapList(res)
}

export async function issueFormGuestUploadGrant(
  shareToken: string,
  questionId: string,
  password?: string,
): Promise<GuestUploadGrant> {
  const headers: Record<string, string> = {}
  if (password) {
    headers['X-Form-Password'] = password
  }
  return apiRequest<GuestUploadGrant>(
    `/api/v1/forms/public/${encodeURIComponent(shareToken)}/upload-grant`,
    {
      method: 'POST',
      headers,
      body: { questionId },
    },
  )
}

export async function uploadGuestFormAttachment(
  shareToken: string,
  grantToken: string,
  file: File,
  password?: string,
): Promise<UploadedGuestAttachment> {
  const formData = new FormData()
  formData.append('file', file)
  formData.append('grantToken', grantToken)
  const headers: Record<string, string> = {
    'X-Form-Upload-Grant': grantToken,
  }
  if (password) {
    headers['X-Form-Password'] = password
  }
  return apiRequest<UploadedGuestAttachment>(
    `/api/v1/forms/public/${encodeURIComponent(shareToken)}/attachments`,
    {
      method: 'POST',
      headers,
      body: formData,
    },
  )
}

export async function getPublicBitableForm(
  formToken: string,
  signal?: AbortSignal,
): Promise<BitablePublicFormView> {
  const res = await apiRequest<BitablePublicFormView>(
    `/api/v1/bitable/forms/${encodeURIComponent(formToken)}`,
    { signal },
  )
  return {
    ...res,
    fields: Array.isArray(res.fields) ? res.fields : [],
  }
}

export async function submitPublicBitableForm(
  formToken: string,
  cells: Record<string, unknown>,
): Promise<{ recordId: string; createdAt?: string }> {
  return apiRequest(`/api/v1/bitable/forms/${encodeURIComponent(formToken)}/submit`, {
    method: 'POST',
    body: { cells },
  })
}

// ============================================================================
// AI Assist API (for Forms smart question drafting)
// ============================================================================

export async function callAiEditorAssist(payload: {
  action: 'summarize' | 'polish' | 'suggest_tags'
  content: string
}): Promise<{ action: string; result: string; tags?: string[] }> {
  return apiRequest('/api/v1/ai/assist', {
    method: 'POST',
    body: payload,
  })
}

// ============================================================================
// Templates & Bitable Bootstrap API
// ============================================================================

export interface ExtendedDocTemplate extends DocTemplate {
  scope?: 'global' | 'space' | string
  createdBy?: string
  updatedAt?: string
}

export interface SaveTemplatePayload {
  name: string
  description?: string
  category?: string
  defaultFilename?: string
  content: string
  defaultTags?: string[]
}

export async function listGlobalTemplates(
  signal?: AbortSignal,
): Promise<ExtendedDocTemplate[]> {
  const data = await apiRequest<ExtendedDocTemplate[] | { items?: ExtendedDocTemplate[] }>(
    '/api/v1/templates',
    { signal },
  )
  return unwrapList(data)
}

export async function createGlobalTemplate(
  payload: SaveTemplatePayload,
): Promise<ExtendedDocTemplate> {
  return apiRequest<ExtendedDocTemplate>('/api/v1/templates', {
    method: 'POST',
    body: payload,
  })
}

export async function updateGlobalTemplate(
  templateId: string,
  payload: Partial<SaveTemplatePayload>,
): Promise<ExtendedDocTemplate> {
  return apiRequest<ExtendedDocTemplate>(
    `/api/v1/templates/${encodeURIComponent(templateId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteGlobalTemplate(templateId: string): Promise<void> {
  await apiRequest(`/api/v1/templates/${encodeURIComponent(templateId)}`, {
    method: 'DELETE',
  })
}

export async function listSpaceTemplates(
  spaceId: string,
  scope?: 'space' | 'global' | '',
  signal?: AbortSignal,
): Promise<ExtendedDocTemplate[]> {
  const data = await apiRequest<ExtendedDocTemplate[] | { items?: ExtendedDocTemplate[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates`,
    {
      query: scope ? { scope } : undefined,
      signal,
    },
  )
  return unwrapList(data)
}

export async function createSpaceTemplate(
  spaceId: string,
  payload: SaveTemplatePayload,
): Promise<ExtendedDocTemplate> {
  return apiRequest<ExtendedDocTemplate>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates`,
    { method: 'POST', body: payload },
  )
}

export async function updateSpaceTemplate(
  spaceId: string,
  templateId: string,
  payload: Partial<SaveTemplatePayload>,
): Promise<ExtendedDocTemplate> {
  return apiRequest<ExtendedDocTemplate>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates/${encodeURIComponent(templateId)}`,
    { method: 'PATCH', body: payload },
  )
}

export async function deleteSpaceTemplate(
  spaceId: string,
  templateId: string,
): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates/${encodeURIComponent(templateId)}`,
    { method: 'DELETE' },
  )
}

export async function createNodeFromBackendTemplate(
  spaceId: string,
  payload: {
    templateId: string
    parentId?: string
    title?: string
    filename?: string
    variables?: Record<string, string>
  },
): Promise<SpaceNode> {
  return apiRequest<SpaceNode>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/from-template`,
    { method: 'POST', body: payload },
  )
}

export async function getBitableSnapshot(
  spaceId: string,
  nodeId: string,
): Promise<{
  tables: Array<{ tableId: string; name: string }>
  fields: Array<{ fieldId: string; tableId: string; name: string; type: string; primary?: boolean }>
}> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable`,
  )
}

export async function createBitableTable(
  spaceId: string,
  nodeId: string,
  payload: { name: string; description?: string; icon?: string },
): Promise<{ tableId: string; name: string }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables`,
    { method: 'POST', body: payload },
  )
}

export async function createBitableField(
  spaceId: string,
  nodeId: string,
  tableId: string,
  payload: { name: string; type: string; width?: number; config?: Record<string, unknown> },
): Promise<{ fieldId: string; name: string }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/fields`,
    { method: 'POST', body: payload },
  )
}

export async function createBitableRecord(
  spaceId: string,
  nodeId: string,
  tableId: string,
  cells: Record<string, unknown>,
): Promise<{ recordId: string }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/bitable/tables/${encodeURIComponent(tableId)}/records`,
    { method: 'POST', body: { cells } },
  )
}

export function triggerBrowserDownload(blob: Blob, filename: string): void {
  if (typeof window === 'undefined') return
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
