import { createFile, createPreviewSession } from './nodes'
import { uploadBlobWithDedup } from './storage'
import { useSpacesStore } from '@/stores/spaces'

export interface UploadAssetResponse {
  file: string
}

export interface PageAttachment {
  name: string
  url: string
}

// Adapter for LeafWiki's MarkdownEditor paste/drop image uploader:
// uploads via Kanri CAS dedup and attaches as a file inside the current space/folder.
export async function uploadAsset(
  parentFolderOrPageId: string,
  file: File,
): Promise<UploadAssetResponse> {
  const activeSpaceId = useSpacesStore.getState().activeSpaceId
  if (!activeSpaceId) {
    throw new Error('No active space selected')
  }
  const blob = await uploadBlobWithDedup(file)
  const safeName = `${Date.now()}-${file.name.replace(/[<>:"/\\|?*]/g, '_')}`
  const created = await createFile(activeSpaceId, {
    parentId: parentFolderOrPageId || undefined,
    name: safeName,
    blobHash: blob.sha256,
    mimeType: blob.mimeType,
    changeNote: `Uploaded attachment ${file.name}`,
  })
  const preview = await createPreviewSession(activeSpaceId, created.nodeId)
  return { file: preview.streamUrl }
}
