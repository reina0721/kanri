import { sanitizeFilename } from '@/lib/windowsFilename'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { createFile } from './nodes'
import { uploadBlobWithDedup } from './storage'

export interface UploadAssetResponse {
  file: string
  nodeId: string
  spaceId: string
  name: string
}

export interface PageAttachment {
  name: string
  url: string
}

export const KANRI_NODE_URI_PREFIX = 'kanri-node://'

export function buildKanriNodeUri(spaceId: string, nodeId: string): string {
  return `${KANRI_NODE_URI_PREFIX}${encodeURIComponent(spaceId)}/${encodeURIComponent(nodeId)}`
}

export function parseKanriNodeUri(src: string | undefined): { spaceId: string; nodeId: string } | null {
  if (!src || !src.startsWith(KANRI_NODE_URI_PREFIX)) return null
  const rest = src.slice(KANRI_NODE_URI_PREFIX.length)
  const slashIdx = rest.indexOf('/')
  if (slashIdx <= 0) return null
  const spaceId = decodeURIComponent(rest.slice(0, slashIdx))
  const nodeId = decodeURIComponent(rest.slice(slashIdx + 1).split(/[?#]/)[0] ?? '')
  if (!spaceId || !nodeId) return null
  return { spaceId, nodeId }
}

// Uploads an inline attachment via Kanri content-addressed dedup and returns a stable
// workspace node URI that MarkdownImage resolves to a fresh short-lived preview session.
export async function uploadAsset(
  parentFolderId: string,
  file: File,
): Promise<UploadAssetResponse> {
  const activeSpaceId = useSpacesStore.getState().activeSpaceId
  if (!activeSpaceId) {
    throw new Error('No active space selected')
  }
  const portal = useSiteConfigStore.getState().config.portal
  const blob = await uploadBlobWithDedup(file, {
    multipartThresholdBytes: portal.uploadMultipartThresholdMb * 1024 * 1024,
    partSizeBytes: portal.uploadChunkSizeMb * 1024 * 1024,
    concurrency: portal.uploadConcurrency,
  })
  const safeName = sanitizeFilename(`${Date.now()}-${file.name}`)
  const created = await createFile(activeSpaceId, {
    parentId: parentFolderId || undefined,
    name: safeName,
    blobHash: blob.sha256,
    mimeType: blob.mimeType,
    changeNote: `Uploaded attachment ${file.name}`,
  })
  return {
    file: buildKanriNodeUri(activeSpaceId, created.nodeId),
    nodeId: created.nodeId,
    spaceId: activeSpaceId,
    name: created.name,
  }
}
