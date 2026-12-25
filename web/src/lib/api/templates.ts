import { apiRequest, unwrapList } from './client'
import type { DocTemplate, LifecycleStatus, SpaceBlueprint, SpaceNode } from '@kanri/contracts-sdk'

export interface CreateTemplatePayload {
  name: string
  description?: string
  category?: string
  defaultFilename?: string
  content: string
  defaultTags?: string[]
  defaultLifecycleStatus?: LifecycleStatus | ''
  defaultCustomProperties?: Record<string, unknown>
}

export interface UpdateTemplatePayload {
  name?: string
  description?: string
  category?: string
  defaultFilename?: string
  content?: string
  defaultTags?: string[]
  defaultLifecycleStatus?: LifecycleStatus | ''
  defaultCustomProperties?: Record<string, unknown>
}

export async function listSpaceTemplates(
  spaceId: string,
  options?: { scope?: 'space' | 'global'; signal?: AbortSignal },
): Promise<DocTemplate[]> {
  const data = await apiRequest<DocTemplate[] | { items?: DocTemplate[] }>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates`,
    {
      query: options?.scope ? { scope: options.scope } : undefined,
      signal: options?.signal,
    },
  )
  return unwrapList(data)
}

export async function createSpaceTemplate(
  spaceId: string,
  payload: CreateTemplatePayload,
): Promise<DocTemplate> {
  return apiRequest<DocTemplate>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function updateSpaceTemplate(
  spaceId: string,
  templateId: string,
  payload: UpdateTemplatePayload,
): Promise<DocTemplate> {
  return apiRequest<DocTemplate>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/templates/${encodeURIComponent(templateId)}`,
    {
      method: 'PATCH',
      body: payload,
    },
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

export async function createNodeFromTemplate(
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
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function listSpaceBlueprints(
  signal?: AbortSignal,
): Promise<SpaceBlueprint[]> {
  const data = await apiRequest<SpaceBlueprint[] | { items?: SpaceBlueprint[] }>(
    '/api/v1/space-blueprints',
    { signal },
  )
  return unwrapList(data)
}

/**
 * Mirrors backend renderTemplateVars for live preview before creating a document.
 */
export function renderTemplatePreview(
  raw: string,
  vars: Record<string, string>,
): string {
  let out = raw
  for (const [k, v] of Object.entries(vars)) {
    out = out.split(`{{${k}}}`).join(v)
  }
  return out
}
