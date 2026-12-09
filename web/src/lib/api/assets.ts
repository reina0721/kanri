import { buildKanriNodeUri } from '@/lib/nodeUri'
import { sanitizeFilename } from '@/lib/windowsFilename'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useTreeStore } from '@/stores/tree'
import { isConflictError } from './errors'
import { createFile } from './nodes'
import { uploadBlobWithDedup } from './storage'

export interface AttachmentDestination {
  spaceId: string
  parentId?: string
}

export interface PageAttachment {
  name: string
  url: string
}

export async function uploadAsset(
  destination: AttachmentDestination,
  file: File,
) {
  const { spaceId, parentId } = destination
  const portal = useSiteConfigStore.getState().config.portal
  const blob = await uploadBlobWithDedup(file, {
    multipartThresholdBytes: portal.uploadMultipartThresholdMb * 1024 * 1024,
    partSizeBytes: portal.uploadChunkSizeMb * 1024 * 1024,
    concurrency: portal.uploadConcurrency,
  })
  const create = (name: string) =>
    createFile(spaceId, {
      parentId,
      name: sanitizeFilename(name),
      blobHash: blob.sha256,
      mimeType: blob.mimeType,
    })
  let created
  try {
    created = await create(file.name)
  } catch (error) {
    if (!isConflictError(error) || error.params?.reason !== 'name_exists')
      throw error
    const [suffix] = crypto.getRandomValues(new Uint32Array(1))
    created = await create(`${suffix.toString(16)}-${file.name}`)
  }
  const tree = useTreeStore.getState()
  if (tree.spaceId === spaceId) tree.upsertNode(created)
  return {
    file: buildKanriNodeUri(spaceId, created.nodeId),
    name: created.name,
  }
}
