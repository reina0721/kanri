import { buildKanriNodeUri } from '@/lib/nodeUri'
import { sanitizeFilename } from '@/lib/windowsFilename'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useTreeStore } from '@/stores/tree'
import { isConflictError } from './errors'
import { createFile, createFolder, listTree } from './nodes'
import { uploadBlobWithDedup } from './storage'

export interface AttachmentDestination {
  spaceId: string
  parentId?: string
}

export interface PageAttachment {
  name: string
  url: string
}

export interface UploadAssetOptions {
  signal?: AbortSignal
  onProgress?: (percent: number) => void
}

const subfolderInflight = new Map<string, Promise<string | undefined>>()

async function findChildFolder(
  spaceId: string,
  parentId: string | undefined,
  segment: string,
): Promise<string | undefined> {
  const target = segment.toLowerCase()
  const tree = useTreeStore.getState()
  if (tree.spaceId === spaceId) {
    const cached = Object.values(tree.nodesById).find(
      (n) =>
        n.kind === 'folder' &&
        (n.parentId || '') === (parentId || '') &&
        n.name.toLowerCase() === target,
    )
    if (cached) return cached.nodeId
  }
  let page = 1
  while (page <= 10) {
    const res = await listTree(spaceId, { parentId, page, pageSize: 100 })
    const match = res.items.find(
      (n) => n.kind === 'folder' && n.name.toLowerCase() === target,
    )
    if (match) {
      if (tree.spaceId === spaceId) tree.upsertNode(match)
      return match.nodeId
    }
    if (!res.page?.hasMore || res.items.length === 0) break
    page += 1
  }
  return undefined
}

async function resolveAttachmentParent(
  spaceId: string,
  baseParentId: string | undefined,
  subfolderRaw: string | undefined,
): Promise<string | undefined> {
  const cleaned = (subfolderRaw ?? '').trim().replace(/^\/+|\/+$/g, '')
  if (!cleaned) return baseParentId
  const segments = cleaned
    .split('/')
    .map((s) => sanitizeFilename(s.trim()))
    .filter((s) => s && s !== '.' && s !== '..')
  if (segments.length === 0) return baseParentId

  let currentParent = baseParentId
  for (const segment of segments) {
    const key = `${spaceId}:${currentParent || 'root'}:${segment.toLowerCase()}`
    let task = subfolderInflight.get(key)
    if (!task) {
      task = (async () => {
        const existing = await findChildFolder(spaceId, currentParent, segment)
        if (existing) return existing
        try {
          const created = await createFolder(spaceId, {
            parentId: currentParent,
            name: segment,
          })
          const tree = useTreeStore.getState()
          if (tree.spaceId === spaceId) tree.upsertNode(created)
          return created.nodeId
        } catch (err) {
          if (isConflictError(err)) {
            const retry = await findChildFolder(spaceId, currentParent, segment)
            if (retry) return retry
          }
          throw err
        }
      })().finally(() => {
        subfolderInflight.delete(key)
      })
      subfolderInflight.set(key, task)
    }
    currentParent = await task
  }
  return currentParent
}

export async function uploadAsset(
  destination: AttachmentDestination,
  file: File,
  options?: UploadAssetOptions,
) {
  const { spaceId, parentId } = destination
  const portal = useSiteConfigStore.getState().config.portal
  const blob = await uploadBlobWithDedup(file, {
    multipartThresholdBytes: portal.uploadMultipartThresholdMb * 1024 * 1024,
    partSizeBytes: portal.uploadChunkSizeMb * 1024 * 1024,
    concurrency: portal.uploadConcurrency,
    signal: options?.signal,
    abortOnCancel: true,
    onProgress: options?.onProgress
      ? (pct) => options.onProgress?.(pct)
      : undefined,
  })
  const targetParentId = await resolveAttachmentParent(
    spaceId,
    parentId,
    portal.editorAttachmentSubfolder,
  )
  const create = (name: string) =>
    createFile(spaceId, {
      parentId: targetParentId,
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
