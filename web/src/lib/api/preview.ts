import { apiRequest, resolveApiUrl } from './client'
import type { PreviewArtifactStatus } from './types'

export async function getNodePreviewStatus(
  spaceId: string,
  nodeId: string,
): Promise<PreviewArtifactStatus> {
  return apiRequest<PreviewArtifactStatus>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/status`,
  )
}

export async function triggerNodePreviewRender(
  spaceId: string,
  nodeId: string,
  force = false,
): Promise<PreviewArtifactStatus> {
  return apiRequest<PreviewArtifactStatus>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/render`,
    {
      method: 'POST',
      body: force ? { force: true } : {},
    },
  )
}

export function getNodeThumbnailUrl(spaceId: string, nodeId: string): string {
  return resolveApiUrl(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/thumbnail`,
  )
}

export function getNodePreviewPageUrl(spaceId: string, nodeId: string, page: number): string {
  return resolveApiUrl(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/preview/pages/${page}`,
  )
}
