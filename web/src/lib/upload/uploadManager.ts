import { isConflictError, mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import {
  abortUploadSession,
  checkBlobs,
  computeFileSHA256,
  uploadBlobWithDedup,
} from '@/lib/api/storage'
import { inferBrowserMimeType } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import i18next from '@/lib/i18n'
import { validateWindowsFilename } from '@/lib/windowsFilename'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useTreeStore } from '@/stores/tree'
import pLimit from 'p-limit'
import { create } from 'zustand'

export interface DroppedFileEntry {
  file: File
  /** Forward-slash separated subdirectory path relative to drop target (empty for top-level files) */
  relativeDir: string
}

export type UploadTaskStatus =
  | 'queued'
  | 'hashing'
  | 'uploading'
  | 'completing'
  | 'done'
  | 'dedup'
  | 'paused'
  | 'conflict'
  | 'failed'

export interface UploadTask {
  id: string
  spaceId: string
  rootParentId?: string
  targetParentId?: string
  relativeDir: string
  file: File
  filename: string
  sizeBytes: number
  status: UploadTaskStatus
  progress: number
  uploadId?: string
  sha256?: string
  mimeType: string
  canOverwrite: boolean
  error?: string
}

interface UploadQueueStore {
  tasks: UploadTask[]
  open: boolean
  setOpen: (open: boolean) => void
  enqueueFiles: (params: {
    spaceId: string
    parentId?: string
    entries: DroppedFileEntry[]
    maxFileSizeBytes?: number
    canOverwrite: boolean
  }) => Promise<void>
  pauseTask: (id: string) => void
  resumeTask: (id: string) => void
  cancelTask: (id: string) => void
  retryTask: (id: string) => void
  resolveConflictOverwrite: (id: string) => Promise<void>
  resolveConflictRename: (id: string, newFilename: string) => Promise<void>
  clearCompleted: () => void
  clearAll: () => void
}

const controllers = new Map<string, AbortController>()

type FsEntry = {
  isFile: boolean
  isDirectory: boolean
  name: string
  file?: (cb: (f: File) => void, err?: (e: unknown) => void) => void
  createReader?: () => {
    readEntries: (cb: (entries: FsEntry[]) => void, err?: (e: unknown) => void) => void
  }
}

async function readDirectoryEntry(entry: FsEntry, prefix: string): Promise<DroppedFileEntry[]> {
  const results: DroppedFileEntry[] = []
  if (entry.isFile && entry.file) {
    const f = await new Promise<File>((resolve, reject) => entry.file!(resolve, reject))
    results.push({ file: f, relativeDir: prefix })
    return results
  }
  if (entry.isDirectory && entry.createReader) {
    const reader = entry.createReader()
    const subEntries: FsEntry[] = []
    while (true) {
      const batch = await new Promise<FsEntry[]>((resolve, reject) =>
        reader.readEntries(resolve, reject),
      )
      if (!batch || batch.length === 0) break
      subEntries.push(...batch)
    }
    const nextPrefix = prefix ? `${prefix}/${entry.name}` : entry.name
    for (const child of subEntries) {
      const nested = await readDirectoryEntry(child, nextPrefix)
      results.push(...nested)
    }
  }
  return results
}

export async function extractDroppedEntries(dataTransfer: DataTransfer): Promise<DroppedFileEntry[]> {
  const items = dataTransfer.items ? Array.from(dataTransfer.items) : []
  const withEntry: FsEntry[] = []
  for (const it of items) {
    const maybe = it as unknown as { webkitGetAsEntry?: () => FsEntry | null }
    const entry = typeof maybe.webkitGetAsEntry === 'function' ? maybe.webkitGetAsEntry() : null
    if (entry) withEntry.push(entry)
  }

  if (withEntry.length > 0) {
    const all: DroppedFileEntry[] = []
    for (const entry of withEntry) {
      const extracted = await readDirectoryEntry(entry, '')
      all.push(...extracted)
    }
    return all
  }

  return Array.from(dataTransfer.files ?? []).map((file) => ({
    file,
    relativeDir: '',
  }))
}

export function extractInputEntries(files: FileList | File[]): DroppedFileEntry[] {
  return Array.from(files).map((file) => {
    const rel = (file as File & { webkitRelativePath?: string }).webkitRelativePath || ''
    if (!rel || !rel.includes('/')) {
      return { file, relativeDir: '' }
    }
    const parts = rel.split('/')
    parts.pop()
    return { file, relativeDir: parts.join('/') }
  })
}

async function findChildNodeByName(
  spaceId: string,
  parentId: string | undefined,
  kind: 'folder' | 'file',
  name: string,
) {
  const target = name.toLowerCase()
  let page = 1
  const maxPages = 50
  while (page <= maxPages) {
    const res = await nodesAPI.listTree(spaceId, {
      parentId,
      page,
      pageSize: 100,
    })
    const match = res.items.find((n) => n.kind === kind && n.name.toLowerCase() === target)
    if (match) return match
    if (!res.page?.hasMore || res.items.length === 0) break
    page += 1
  }
  return null
}

async function ensureFolderHierarchy(
  spaceId: string,
  rootParentId: string | undefined,
  relativeDirs: string[],
): Promise<Map<string, string | undefined>> {
  const dirToNodeId = new Map<string, string | undefined>()
  dirToNodeId.set('', rootParentId)

  const uniquePaths = new Set<string>()
  for (const dir of relativeDirs) {
    if (!dir) continue
    const segments = dir.split('/').filter(Boolean)
    let acc = ''
    for (const seg of segments) {
      acc = acc ? `${acc}/${seg}` : seg
      uniquePaths.add(acc)
    }
  }

  const ordered = Array.from(uniquePaths).sort(
    (a, b) => a.split('/').length - b.split('/').length || a.localeCompare(b),
  )

  for (const fullPath of ordered) {
    const parts = fullPath.split('/')
    const name = parts[parts.length - 1]!
    const parentPath = parts.slice(0, -1).join('/')
    const parentId = dirToNodeId.get(parentPath)
    if (validateWindowsFilename(name)) {
      continue
    }
    try {
      const created = await nodesAPI.createFolder(spaceId, { parentId, name })
      dirToNodeId.set(fullPath, created.nodeId)
      useTreeStore.getState().upsertNode(created)
    } catch (err) {
      if (isConflictError(err)) {
        const match = await findChildNodeByName(spaceId, parentId, 'folder', name)
        if (match) {
          dirToNodeId.set(fullPath, match.nodeId)
        }
      } else {
        throw err
      }
    }
  }

  return dirToNodeId
}

export const useUploadQueueStore = create<UploadQueueStore>((set, get) => {
  const updateTask = (id: string, patch: Partial<UploadTask>) => {
    set((s) => ({
      tasks: s.tasks.map((t) => (t.id === id ? { ...t, ...patch } : t)),
    }))
  }

  const runSingleTask = async (id: string, preExistingHashes?: Set<string>) => {
    const task = get().tasks.find((t) => t.id === id)
    if (!task || task.status === 'paused' || task.status === 'done' || task.status === 'dedup') {
      return
    }
    const ctrl = new AbortController()
    controllers.set(id, ctrl)

    const portal = useSiteConfigStore.getState().config.portal
    try {
      let sha256 = task.sha256
      let deduplicated = false

      if (sha256 && preExistingHashes?.has(sha256)) {
        deduplicated = true
        updateTask(id, { status: 'completing', progress: 95 })
      } else {
        updateTask(id, { status: 'hashing', progress: 5, error: undefined })
        const res = await uploadBlobWithDedup(task.file, {
          multipartThresholdBytes: portal.uploadMultipartThresholdMb * 1024 * 1024,
          partSizeBytes: portal.uploadChunkSizeMb * 1024 * 1024,
          concurrency: portal.uploadConcurrency,
          precomputedSha256: sha256,
          resumeUploadId: task.uploadId,
          signal: ctrl.signal,
          abortOnCancel: false,
          onUploadId: (uploadId) => updateTask(id, { uploadId }),
          onProgress: (percent, phase) => {
            updateTask(id, {
              progress: percent,
              status:
                phase === 'hashing'
                  ? 'hashing'
                  : phase === 'dedup'
                    ? 'completing'
                    : phase === 'completing'
                      ? 'completing'
                      : 'uploading',
            })
          },
        })
        sha256 = res.sha256
        deduplicated = res.deduplicated
        updateTask(id, { sha256 })
      }

      const latest = get().tasks.find((t) => t.id === id)
      if (!latest || ctrl.signal.aborted) return

      const created = await nodesAPI.createFile(latest.spaceId, {
        parentId: latest.targetParentId,
        name: latest.filename,
        blobHash: sha256,
        mimeType: latest.mimeType,
        changeNote: `Uploaded ${latest.filename}`,
      })
      useTreeStore.getState().upsertNode(created)
      updateTask(id, {
        status: deduplicated ? 'dedup' : 'done',
        progress: 100,
        sha256,
        error: undefined,
      })
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') {
        const current = get().tasks.find((t) => t.id === id)
        if (current && current.status !== 'paused') {
          updateTask(id, { status: 'paused' })
        }
        return
      }
      if (isConflictError(err)) {
        updateTask(id, {
          status: 'conflict',
          progress: 95,
          error: undefined,
        })
        return
      }
      const mapped = mapApiError(err)
      console.error('[Kanri Upload Failed]', {
        filename: task.filename,
        sizeBytes: task.sizeBytes,
        uploadId: task.uploadId,
        code: mapped.code,
        status: mapped.status,
        message: mapped.message,
        err,
      })
      updateTask(id, {
        status: 'failed',
        error: mapped.message,
      })
    } finally {
      controllers.delete(id)
    }
  }

  return {
    tasks: [],
    open: false,
    setOpen: (open) => set({ open }),

    enqueueFiles: async ({ spaceId, parentId, entries, maxFileSizeBytes, canOverwrite }) => {
      if (entries.length === 0) return

      const cfg = useSiteConfigStore.getState().config
      const limitBytes = Math.min(maxFileSizeBytes || Infinity, cfg.storage.globalMaxFileBytes || Infinity)
      const createdTasks: UploadTask[] = []

      for (const entry of entries) {
        const id = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
        const nameErr = validateWindowsFilename(entry.file.name)
        const tooLarge = limitBytes > 0 && entry.file.size > limitBytes
        const initialStatus: UploadTaskStatus = nameErr || tooLarge ? 'failed' : 'queued'
        const errorMsg = nameErr
          ? i18next.t(`tree.filenameError.${nameErr}`, { ns: 'kanri' })
          : tooLarge
            ? i18next.t('upload.tooLarge', { ns: 'kanri', maxSize: formatBytes(limitBytes) })
            : undefined

        createdTasks.push({
          id,
          spaceId,
          rootParentId: parentId,
          targetParentId: parentId,
          relativeDir: entry.relativeDir,
          file: entry.file,
          filename: entry.file.name,
          sizeBytes: entry.file.size,
          status: initialStatus,
          progress: 0,
          mimeType: inferBrowserMimeType(entry.file.name, entry.file.type),
          canOverwrite,
          error: errorMsg,
        })
      }

      set((s) => ({
        tasks: [...createdTasks, ...s.tasks],
        open: true,
      }))

      const runnable = createdTasks.filter((t) => t.status === 'queued')
      if (runnable.length === 0) return

      // Ensure nested folder hierarchy if directories were dropped
      const hasDirs = runnable.some((t) => Boolean(t.relativeDir))
      if (hasDirs) {
        try {
          const dirMap = await ensureFolderHierarchy(
            spaceId,
            parentId,
            runnable.map((t) => t.relativeDir),
          )
          for (const task of runnable) {
            const resolvedParent = dirMap.get(task.relativeDir)
            updateTask(task.id, { targetParentId: resolvedParent })
          }
        } catch (err) {
          const msg = mapApiError(err).message
          for (const task of runnable) {
            updateTask(task.id, { status: 'failed', error: msg })
          }
          return
        }
      }

      // Batch streaming SHA-256 + dedup check for multi-file batches
      const existingHashes = new Set<string>()
      if (runnable.length > 1) {
        const hashLimit = pLimit(2)
        const hashes: string[] = []
        await Promise.all(
          runnable.map((t) =>
            hashLimit(async () => {
              try {
                updateTask(t.id, { status: 'hashing', progress: 3 })
                const digest = await computeFileSHA256(t.file, (pct) => {
                  updateTask(t.id, { progress: Math.max(3, Math.round(pct * 0.14)) })
                })
                updateTask(t.id, { sha256: digest })
                hashes.push(digest)
              } catch {
                // Individual task will retry hashing
              }
            }),
          ),
        )
        if (hashes.length > 0) {
          try {
            const check = await checkBlobs(hashes)
            for (const h of Object.keys(check.existing ?? {})) {
              existingHashes.add(h)
            }
          } catch {
            // Fall through to per-file session check
          }
        }
      }

      const fileConcurrency = Math.max(1, Math.min(4, cfg.portal.uploadConcurrency || 3))
      const limit = pLimit(fileConcurrency)
      await Promise.all(runnable.map((t) => limit(() => runSingleTask(t.id, existingHashes))))
    },

    pauseTask: (id) => {
      updateTask(id, { status: 'paused' })
      controllers.get(id)?.abort()
    },

    resumeTask: (id) => {
      updateTask(id, { status: 'queued', error: undefined })
      void runSingleTask(id)
    },

    cancelTask: (id) => {
      const task = get().tasks.find((t) => t.id === id)
      controllers.get(id)?.abort()
      if (task?.uploadId) {
        void abortUploadSession(task.uploadId).catch(() => {})
      }
      set((s) => ({ tasks: s.tasks.filter((t) => t.id !== id) }))
    },

    retryTask: (id) => {
      updateTask(id, { status: 'queued', error: undefined, progress: 0 })
      void runSingleTask(id)
    },

    resolveConflictOverwrite: async (id) => {
      const task = get().tasks.find((t) => t.id === id)
      if (!task || !task.sha256) return
      updateTask(id, { status: 'completing', error: undefined })
      try {
        const existing = await findChildNodeByName(
          task.spaceId,
          task.targetParentId,
          'file',
          task.filename,
        )
        if (!existing) {
          throw new Error('Target file no longer exists')
        }
        const updated = await nodesAPI.updateFileContent(task.spaceId, existing.nodeId, {
          baseVersionNo: existing.currentVersionNo,
          blobHash: task.sha256,
          mimeType: task.mimeType,
          changeNote: `Uploaded new version of ${task.filename}`,
        })
        useTreeStore.getState().upsertNode(updated)
        updateTask(id, { status: 'done', progress: 100, error: undefined })
      } catch (err) {
        updateTask(id, { status: 'failed', error: mapApiError(err).message })
      }
    },

    resolveConflictRename: async (id, newFilename) => {
      const task = get().tasks.find((t) => t.id === id)
      if (!task || !task.sha256) return
      const clean = newFilename.trim()
      if (validateWindowsFilename(clean)) return
      updateTask(id, { filename: clean, status: 'completing', error: undefined })
      try {
        const created = await nodesAPI.createFile(task.spaceId, {
          parentId: task.targetParentId,
          name: clean,
          blobHash: task.sha256,
          mimeType: task.mimeType,
          changeNote: `Uploaded ${clean}`,
        })
        useTreeStore.getState().upsertNode(created)
        updateTask(id, { status: 'done', progress: 100, error: undefined })
      } catch (err) {
        if (isConflictError(err)) {
          updateTask(id, { status: 'conflict' })
        } else {
          updateTask(id, { status: 'failed', error: mapApiError(err).message })
        }
      }
    },

    clearCompleted: () =>
      set((s) => ({
        tasks: s.tasks.filter((t) => t.status !== 'done' && t.status !== 'dedup'),
      })),

    clearAll: () => {
      for (const ctrl of controllers.values()) ctrl.abort()
      controllers.clear()
      set({ tasks: [], open: false })
    },
  }
})
