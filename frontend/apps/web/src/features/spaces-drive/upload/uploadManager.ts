'use client'

import pLimit from 'p-limit'
import { create } from 'zustand'
import i18next from '@/i18n'
import { DEFAULT_PUBLIC_SITE_CONFIG, mapApiError, nodesAPI, type PublicSiteConfig } from '@/lib/api'
import { formatBytes, validateWindowsFilename } from '@/lib/utils'
import {
  abortUploadSession,
  checkBlobs,
  computeFileSHA256,
  uploadBlobWithDedup,
} from '../api'
import {
  getNodeVersionNo,
  inferBrowserMimeType,
  isConflictError,
  type SpaceNodeExtended,
} from '../types'
import { MAX_RULES_BYTES, type IgnoreMatchResult } from './ignoreRules'

export interface DroppedFileEntry {
  file: File
  /** Forward-slash separated subdirectory path relative to drop target */
  relativeDir: string
}

export interface PrunedDirectoryEntry {
  relativeDir: string
  match: IgnoreMatchResult
}

export interface DroppedBatchScanResult {
  entries: DroppedFileEntry[]
  prunedDirs: PrunedDirectoryEntry[]
  hasDirectory: boolean
}

export interface LocalIgnoreFileEntry {
  baseDir: string
  filename: string
  content: string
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
  dirResolved?: boolean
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

export interface UploadRuntimeConfig {
  uploadMultipartThresholdMb: number
  uploadChunkSizeMb: number
  uploadConcurrency: number
  uploadHashConcurrency: number
  uploadMaxTransientRetries: number
  globalMaxFileBytes: number
}

const defaultRuntimeConfig: UploadRuntimeConfig = {
  uploadMultipartThresholdMb: DEFAULT_PUBLIC_SITE_CONFIG.portal.uploadMultipartThresholdMb,
  uploadChunkSizeMb: DEFAULT_PUBLIC_SITE_CONFIG.portal.uploadChunkSizeMb,
  uploadConcurrency: DEFAULT_PUBLIC_SITE_CONFIG.portal.uploadConcurrency,
  uploadHashConcurrency: DEFAULT_PUBLIC_SITE_CONFIG.portal.uploadHashConcurrency,
  uploadMaxTransientRetries: DEFAULT_PUBLIC_SITE_CONFIG.portal.uploadMaxTransientRetries,
  globalMaxFileBytes: DEFAULT_PUBLIC_SITE_CONFIG.storage.globalMaxFileBytes,
}

let activeRuntimeConfig: UploadRuntimeConfig = { ...defaultRuntimeConfig }

export function configureUploadRuntimeFromSiteConfig(siteConfig?: PublicSiteConfig | null): void {
  if (!siteConfig) return
  activeRuntimeConfig = {
    uploadMultipartThresholdMb:
      siteConfig.portal?.uploadMultipartThresholdMb ||
      defaultRuntimeConfig.uploadMultipartThresholdMb,
    uploadChunkSizeMb:
      siteConfig.portal?.uploadChunkSizeMb || defaultRuntimeConfig.uploadChunkSizeMb,
    uploadConcurrency:
      siteConfig.portal?.uploadConcurrency || defaultRuntimeConfig.uploadConcurrency,
    uploadHashConcurrency:
      siteConfig.portal?.uploadHashConcurrency || defaultRuntimeConfig.uploadHashConcurrency,
    uploadMaxTransientRetries:
      siteConfig.portal?.uploadMaxTransientRetries ??
      defaultRuntimeConfig.uploadMaxTransientRetries,
    globalMaxFileBytes:
      siteConfig.storage?.globalMaxFileBytes ?? defaultRuntimeConfig.globalMaxFileBytes,
  }
}

type UploadCompletedListener = (spaceId: string, parentId?: string) => void
const completedListeners = new Set<UploadCompletedListener>()

export function subscribeUploadCompleted(listener: UploadCompletedListener): () => void {
  completedListeners.add(listener)
  return () => {
    completedListeners.delete(listener)
  }
}

function notifySpaceMutated(spaceId: string, parentId?: string): void {
  for (const listener of completedListeners) {
    try {
      listener(spaceId, parentId)
    } catch {
      // ignore listener errors
    }
  }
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
    siteConfig?: PublicSiteConfig | null
  }) => Promise<void>
  pauseTask: (id: string) => void
  resumeTask: (id: string) => void
  cancelTask: (id: string) => void
  retryTask: (id: string) => void
  pauseAll: () => void
  resumeAll: () => void
  retryAllFailed: () => void
  cancelAll: () => void
  resolveConflictOverwrite: (id: string) => Promise<void>
  resolveConflictRename: (id: string, newFilename: string) => Promise<void>
  clearCompleted: () => void
  clearAll: () => void
}

const MICRO_BATCH_SIZE = 25
const PROGRESS_THROTTLE_MS = 100

const controllers = new Map<string, AbortController>()
const activeBatchControllers = new Set<AbortController>()
const lastProgressAt = new Map<string, number>()

function isRunningStatus(status: UploadTaskStatus): boolean {
  return (
    status === 'queued' ||
    status === 'hashing' ||
    status === 'uploading' ||
    status === 'completing'
  )
}

function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}

function createLinkedController(parentSignal?: AbortSignal): {
  controller: AbortController
  cleanup: () => void
} {
  const controller = new AbortController()
  if (!parentSignal) return { controller, cleanup: () => {} }
  if (parentSignal.aborted) {
    controller.abort()
    return { controller, cleanup: () => {} }
  }
  const onParentAbort = () => controller.abort()
  parentSignal.addEventListener('abort', onParentAbort, { once: true })
  return {
    controller,
    cleanup: () => parentSignal.removeEventListener('abort', onParentAbort),
  }
}

type FsEntry = {
  isFile: boolean
  isDirectory: boolean
  name: string
  file?: (cb: (f: File) => void, err?: (e: unknown) => void) => void
  createReader?: () => {
    readEntries: (cb: (entries: FsEntry[]) => void, err?: (e: unknown) => void) => void
  }
}

async function readDirectoryEntry(
  entry: FsEntry,
  prefix: string,
  pruner?: (relDir: string) => IgnoreMatchResult | null,
  prunedOut?: PrunedDirectoryEntry[],
): Promise<DroppedFileEntry[]> {
  const results: DroppedFileEntry[] = []
  if (entry.isFile && entry.file) {
    const f = await new Promise<File>((resolve, reject) => entry.file!(resolve, reject))
    results.push({ file: f, relativeDir: prefix })
    return results
  }
  if (entry.isDirectory && entry.createReader) {
    const nextPrefix = prefix ? `${prefix}/${entry.name}` : entry.name
    if (pruner) {
      const prunedMatch = pruner(nextPrefix)
      if (prunedMatch && prunedMatch.ignored) {
        prunedOut?.push({ relativeDir: nextPrefix, match: prunedMatch })
        return results
      }
    }
    const reader = entry.createReader()
    const subEntries: FsEntry[] = []
    while (true) {
      const batch = await new Promise<FsEntry[]>((resolve, reject) =>
        reader.readEntries(resolve, reject),
      )
      if (!batch || batch.length === 0) break
      subEntries.push(...batch)
    }
    for (const child of subEntries) {
      const nested = await readDirectoryEntry(child, nextPrefix, pruner, prunedOut)
      results.push(...nested)
    }
  }
  return results
}

export async function extractDroppedEntriesWithPrune(
  dataTransfer: DataTransfer,
  pruner?: (relDir: string) => IgnoreMatchResult | null,
): Promise<DroppedBatchScanResult> {
  const items = dataTransfer.items ? Array.from(dataTransfer.items) : []
  const withEntry: FsEntry[] = []
  for (const it of items) {
    const maybe = it as unknown as { webkitGetAsEntry?: () => FsEntry | null }
    const entry = typeof maybe.webkitGetAsEntry === 'function' ? maybe.webkitGetAsEntry() : null
    if (entry) withEntry.push(entry)
  }

  if (withEntry.length > 0) {
    const all: DroppedFileEntry[] = []
    const prunedDirs: PrunedDirectoryEntry[] = []
    const hasDirectory = withEntry.some((e) => e.isDirectory)
    for (const entry of withEntry) {
      const extracted = await readDirectoryEntry(entry, '', pruner, prunedDirs)
      all.push(...extracted)
    }
    return { entries: all, prunedDirs, hasDirectory }
  }

  const entries = Array.from(dataTransfer.files ?? []).map((file) => ({
    file,
    relativeDir: '',
  }))
  return { entries, prunedDirs: [], hasDirectory: false }
}

export async function extractDroppedEntries(
  dataTransfer: DataTransfer,
): Promise<DroppedFileEntry[]> {
  const scanned = await extractDroppedEntriesWithPrune(dataTransfer)
  return scanned.entries
}

function normalizeRelativeDir(dir: string): string {
  return dir.split('/').filter(Boolean).join('/')
}

export async function extractLocalIgnoreFiles(
  entries: readonly DroppedFileEntry[],
): Promise<LocalIgnoreFileEntry[]> {
  const found: LocalIgnoreFileEntry[] = []
  const MAX_IGNORE_FILES = 30
  for (const entry of entries) {
    if (found.length >= MAX_IGNORE_FILES) break
    const lower = entry.file.name.toLowerCase()
    if (lower !== '.gitignore' && lower !== '.kanriignore') continue
    if (entry.file.size > MAX_RULES_BYTES) continue
    try {
      const content = await entry.file.text()
      found.push({
        baseDir: normalizeRelativeDir(entry.relativeDir),
        filename: entry.file.name,
        content,
      })
    } catch {
      // ignore unreadable local ignore file
    }
  }
  return found
}

export function extractInputEntries(files: FileList | File[]): DroppedFileEntry[] {
  return Array.from(files).map((file) => {
    const rel = (file as File & { webkitRelativePath?: string }).webkitRelativePath || ''
    if (!rel || !rel.includes('/')) return { file, relativeDir: '' }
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
  signal?: AbortSignal,
): Promise<SpaceNodeExtended | null> {
  const target = name.toLowerCase()
  let page = 1
  const maxPages = 50
  while (page <= maxPages) {
    if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
    const res = await nodesAPI.listTree(spaceId, {
      parentId,
      page,
      pageSize: 100,
      signal,
    })
    const match = res.items.find((n) => n.kind === kind && n.name.toLowerCase() === target)
    if (match) return match as SpaceNodeExtended
    if (!res.page?.hasMore || res.items.length === 0) break
    page += 1
  }
  return null
}

interface FolderHierarchyResult {
  dirToNodeId: Map<string, string | undefined>
  invalidDirs: Map<string, string>
}

async function ensureFolderHierarchy(
  spaceId: string,
  rootParentId: string | undefined,
  relativeDirs: string[],
  signal?: AbortSignal,
): Promise<FolderHierarchyResult> {
  const dirToNodeId = new Map<string, string | undefined>()
  const invalidDirs = new Map<string, string>()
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
    if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
    const parts = fullPath.split('/')
    const name = parts[parts.length - 1]!
    const parentPath = parts.slice(0, -1).join('/')

    const parentInvalid = invalidDirs.get(parentPath)
    if (parentInvalid) {
      invalidDirs.set(fullPath, parentInvalid)
      continue
    }

    const nameErr = validateWindowsFilename(name)
    if (nameErr) {
      invalidDirs.set(fullPath, i18next.t(`tree.filenameError.${nameErr}`, { ns: 'kanri' }))
      continue
    }

    const parentId = dirToNodeId.get(parentPath)
    try {
      const created = await nodesAPI.createFolder(spaceId, { parentId, name })
      dirToNodeId.set(fullPath, created.nodeId)
      notifySpaceMutated(spaceId, parentId)
    } catch (err) {
      if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
      if (isConflictError(err)) {
        const match = await findChildNodeByName(spaceId, parentId, 'folder', name, signal)
        if (match) {
          dirToNodeId.set(fullPath, match.nodeId)
        } else {
          invalidDirs.set(fullPath, mapApiError(err).message)
        }
      } else {
        throw err
      }
    }
  }

  return { dirToNodeId, invalidDirs }
}

export const useUploadQueueStore = create<UploadQueueStore>((set, get) => {
  const updateTask = (id: string, patch: Partial<UploadTask>) => {
    set((s) => ({
      tasks: s.tasks.map((t) => (t.id === id ? { ...t, ...patch } : t)),
    }))
  }

  const updateTasksBatch = (patches: Map<string, Partial<UploadTask>>) => {
    if (patches.size === 0) return
    set((s) => ({
      tasks: s.tasks.map((t) => {
        const p = patches.get(t.id)
        return p ? { ...t, ...p } : t
      }),
    }))
  }

  const updateTaskProgressThrottled = (
    id: string,
    progress: number,
    status?: UploadTaskStatus,
  ) => {
    const existing = get().tasks.find((t) => t.id === id)
    if (!existing) return
    const now = Date.now()
    const statusChanged = status !== undefined && existing.status !== status
    const isBoundary = progress <= 0 || progress >= 100
    const last = lastProgressAt.get(id) ?? 0
    if (!statusChanged && !isBoundary && now - last < PROGRESS_THROTTLE_MS) return
    lastProgressAt.set(id, now)
    updateTask(id, status ? { progress, status } : { progress })
  }

  const runSingleTask = async (
    id: string,
    preExistingHashes?: Set<string>,
    batchSignal?: AbortSignal,
  ) => {
    if (batchSignal?.aborted) return
    const task = get().tasks.find((t) => t.id === id)
    if (!task || task.status === 'paused' || task.status === 'done' || task.status === 'dedup') {
      return
    }
    const { controller: ctrl, cleanup } = createLinkedController(batchSignal)
    controllers.set(id, ctrl)

    const cfg = activeRuntimeConfig
    try {
      let sha256 = task.sha256
      let deduplicated = false

      if (sha256 && preExistingHashes?.has(sha256)) {
        deduplicated = true
        updateTask(id, { status: 'completing', progress: 95 })
      } else {
        updateTask(id, { status: 'hashing', progress: 5, error: undefined })
        const res = await uploadBlobWithDedup(task.file, {
          multipartThresholdBytes: cfg.uploadMultipartThresholdMb * 1024 * 1024,
          partSizeBytes: cfg.uploadChunkSizeMb * 1024 * 1024,
          concurrency: cfg.uploadConcurrency,
          maxTransientRetries: cfg.uploadMaxTransientRetries,
          precomputedSha256: sha256,
          resumeUploadId: task.uploadId,
          signal: ctrl.signal,
          abortOnCancel: false,
          onUploadId: (uploadId) => updateTask(id, { uploadId }),
          onProgress: (percent, phase) => {
            const nextStatus: UploadTaskStatus =
              phase === 'hashing'
                ? 'hashing'
                : phase === 'dedup' || phase === 'completing'
                  ? 'completing'
                  : 'uploading'
            updateTaskProgressThrottled(id, percent, nextStatus)
          },
        })
        sha256 = res.sha256
        deduplicated = res.deduplicated
        updateTask(id, { sha256 })
      }

      const latest = get().tasks.find((t) => t.id === id)
      if (!latest || ctrl.signal.aborted || batchSignal?.aborted) return

      await nodesAPI.createFile(latest.spaceId, {
        parentId: latest.targetParentId,
        name: latest.filename,
        blobHash: sha256,
        mimeType: latest.mimeType,
        changeNote: `Uploaded ${latest.filename}`,
      })
      notifySpaceMutated(latest.spaceId, latest.targetParentId)
      updateTask(id, {
        status: deduplicated ? 'dedup' : 'done',
        progress: 100,
        sha256,
        error: undefined,
      })
    } catch (err) {
      if (isAbortError(err)) {
        const current = get().tasks.find((t) => t.id === id)
        if (current && current.status !== 'paused' && !batchSignal?.aborted) {
          updateTask(id, { status: 'paused' })
        }
        return
      }
      if (isConflictError(err)) {
        updateTask(id, { status: 'conflict', progress: 95, error: undefined })
        return
      }
      const mapped = mapApiError(err)
      updateTask(id, { status: 'failed', error: mapped.message })
    } finally {
      cleanup()
      controllers.delete(id)
      lastProgressAt.delete(id)
    }
  }

  const resolveTaskDirIfNeeded = async (
    task: UploadTask,
    signal?: AbortSignal,
  ): Promise<boolean> => {
    const cleanDir = normalizeRelativeDir(task.relativeDir)
    if (!cleanDir || task.dirResolved) return true
    try {
      const { dirToNodeId, invalidDirs } = await ensureFolderHierarchy(
        task.spaceId,
        task.rootParentId,
        [cleanDir],
        signal,
      )
      const invalidMsg = invalidDirs.get(cleanDir)
      if (invalidMsg) {
        updateTask(task.id, { status: 'failed', error: invalidMsg })
        return false
      }
      updateTask(task.id, { targetParentId: dirToNodeId.get(cleanDir), dirResolved: true })
      return true
    } catch (err) {
      if (!isAbortError(err)) {
        updateTask(task.id, { status: 'failed', error: mapApiError(err).message })
      }
      return false
    }
  }

  return {
    tasks: [],
    open: false,
    setOpen: (open) => set({ open }),

    enqueueFiles: async ({
      spaceId,
      parentId,
      entries,
      maxFileSizeBytes,
      canOverwrite,
      siteConfig,
    }) => {
      if (entries.length === 0) return
      if (siteConfig) configureUploadRuntimeFromSiteConfig(siteConfig)

      const cfg = activeRuntimeConfig
      const limitBytes = Math.min(
        maxFileSizeBytes && maxFileSizeBytes > 0 ? maxFileSizeBytes : Infinity,
        cfg.globalMaxFileBytes && cfg.globalMaxFileBytes > 0 ? cfg.globalMaxFileBytes : Infinity,
      )

      const createdTasks: UploadTask[] = []
      for (const entry of entries) {
        const id = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
        const nameErr = validateWindowsFilename(entry.file.name)
        const tooLarge = Number.isFinite(limitBytes) && entry.file.size > limitBytes
        const initialStatus: UploadTaskStatus = nameErr || tooLarge ? 'failed' : 'queued'
        const errorMsg = nameErr
          ? i18next.t(`tree.filenameError.${nameErr}`, { ns: 'kanri' })
          : tooLarge
            ? i18next.t('upload.tooLarge', { ns: 'kanri', maxSize: formatBytes(limitBytes) })
            : undefined
        const cleanDir = normalizeRelativeDir(entry.relativeDir)

        createdTasks.push({
          id,
          spaceId,
          rootParentId: parentId,
          targetParentId: parentId,
          dirResolved: !cleanDir,
          relativeDir: cleanDir,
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

      const batchCtrl = new AbortController()
      activeBatchControllers.add(batchCtrl)

      try {
        let validRunnable = runnable
        const hasDirs = runnable.some((t) => Boolean(t.relativeDir))
        if (hasDirs) {
          try {
            const { dirToNodeId, invalidDirs } = await ensureFolderHierarchy(
              spaceId,
              parentId,
              runnable.map((t) => t.relativeDir),
              batchCtrl.signal,
            )
            if (batchCtrl.signal.aborted) return

            const dirPatches = new Map<string, Partial<UploadTask>>()
            const stillValid: UploadTask[] = []
            for (const task of runnable) {
              const invalidMsg = task.relativeDir ? invalidDirs.get(task.relativeDir) : undefined
              if (invalidMsg) {
                dirPatches.set(task.id, { status: 'failed', error: invalidMsg })
              } else {
                const resolvedParent = task.relativeDir
                  ? dirToNodeId.get(task.relativeDir)
                  : parentId
                dirPatches.set(task.id, { targetParentId: resolvedParent, dirResolved: true })
                stillValid.push(task)
              }
            }
            updateTasksBatch(dirPatches)
            validRunnable = stillValid
          } catch (err) {
            if (isAbortError(err) || batchCtrl.signal.aborted) return
            const msg = mapApiError(err).message
            const failPatches = new Map<string, Partial<UploadTask>>()
            for (const task of runnable) {
              failPatches.set(task.id, { status: 'failed', error: msg })
            }
            updateTasksBatch(failPatches)
            return
          }
        }

        if (validRunnable.length === 0 || batchCtrl.signal.aborted) return

        const fileConcurrency = Math.max(1, Math.min(4, cfg.uploadConcurrency || 3))
        const hashConcurrency = Math.max(1, Math.min(8, cfg.uploadHashConcurrency || 4))
        const uploadLimit = pLimit(fileConcurrency)
        const hashLimit = pLimit(hashConcurrency)
        const uploadPromises: Promise<void>[] = []

        for (let start = 0; start < validRunnable.length; start += MICRO_BATCH_SIZE) {
          if (batchCtrl.signal.aborted) break

          const slice = validRunnable.slice(start, start + MICRO_BATCH_SIZE)
          const activeSlice = slice.filter((t) => {
            const cur = get().tasks.find((x) => x.id === t.id)
            return cur && cur.status === 'queued'
          })
          if (activeSlice.length === 0) continue

          const existingHashes = new Set<string>()
          if (activeSlice.length > 1 || validRunnable.length > 1) {
            const hashStartPatches = new Map<string, Partial<UploadTask>>()
            for (const t of activeSlice) {
              hashStartPatches.set(t.id, { status: 'hashing', progress: 3 })
            }
            updateTasksBatch(hashStartPatches)

            const batchHashes: string[] = []
            const digestPatches = new Map<string, Partial<UploadTask>>()

            await Promise.all(
              activeSlice.map((t) =>
                hashLimit(async () => {
                  if (batchCtrl.signal.aborted) return
                  const cur = get().tasks.find((x) => x.id === t.id)
                  if (!cur || cur.status === 'paused') return

                  const { controller: taskCtrl, cleanup } = createLinkedController(batchCtrl.signal)
                  controllers.set(t.id, taskCtrl)
                  try {
                    const digest = await computeFileSHA256(
                      t.file,
                      (pct) => {
                        updateTaskProgressThrottled(t.id, Math.max(3, Math.round(pct * 0.14)))
                      },
                      taskCtrl.signal,
                    )
                    digestPatches.set(t.id, { sha256: digest })
                    batchHashes.push(digest)
                  } catch (err) {
                    if (isAbortError(err)) return
                  } finally {
                    cleanup()
                    controllers.delete(t.id)
                    lastProgressAt.delete(t.id)
                  }
                }),
              ),
            )

            updateTasksBatch(digestPatches)
            if (batchCtrl.signal.aborted) break

            if (batchHashes.length > 0) {
              try {
                const check = await checkBlobs(batchHashes, batchCtrl.signal)
                for (const h of Object.keys(check.existing ?? {})) {
                  existingHashes.add(h)
                }
              } catch (err) {
                if (isAbortError(err) || batchCtrl.signal.aborted) break
              }
            }
          }

          if (batchCtrl.signal.aborted) break

          for (const t of activeSlice) {
            const cur = get().tasks.find((x) => x.id === t.id)
            if (!cur || cur.status === 'paused') continue
            uploadPromises.push(
              uploadLimit(() => runSingleTask(t.id, existingHashes, batchCtrl.signal)),
            )
          }
        }

        await Promise.all(uploadPromises)
      } finally {
        activeBatchControllers.delete(batchCtrl)
      }
    },

    pauseTask: (id) => {
      updateTask(id, { status: 'paused' })
      controllers.get(id)?.abort()
    },

    resumeTask: (id) => {
      const task = get().tasks.find((t) => t.id === id)
      if (!task) return
      updateTask(id, { status: 'queued', error: undefined })
      void resolveTaskDirIfNeeded(task).then((ok) => {
        if (ok) void runSingleTask(id)
      })
    },

    cancelTask: (id) => {
      const task = get().tasks.find((t) => t.id === id)
      controllers.get(id)?.abort()
      controllers.delete(id)
      lastProgressAt.delete(id)
      if (task?.uploadId) {
        void abortUploadSession(task.uploadId).catch(() => {})
      }
      set((s) => {
        const nextTasks = s.tasks.filter((t) => t.id !== id)
        return { tasks: nextTasks, open: nextTasks.length > 0 ? s.open : false }
      })
    },

    retryTask: (id) => {
      const task = get().tasks.find((t) => t.id === id)
      if (!task) return
      const nameErr = validateWindowsFilename(task.filename)
      if (nameErr) {
        updateTask(id, {
          status: 'failed',
          error: i18next.t(`tree.filenameError.${nameErr}`, { ns: 'kanri' }),
        })
        return
      }
      updateTask(id, { status: 'queued', error: undefined, progress: 0, uploadId: undefined })
      void resolveTaskDirIfNeeded(task).then((ok) => {
        if (ok) void runSingleTask(id)
      })
    },

    pauseAll: () => {
      const patches = new Map<string, Partial<UploadTask>>()
      const idsToAbort: string[] = []
      for (const task of get().tasks) {
        if (isRunningStatus(task.status)) {
          patches.set(task.id, { status: 'paused' })
          idsToAbort.push(task.id)
        }
      }
      updateTasksBatch(patches)
      for (const id of idsToAbort) {
        controllers.get(id)?.abort()
      }
    },

    resumeAll: () => {
      const pausedTasks = get().tasks.filter((t) => t.status === 'paused')
      if (pausedTasks.length === 0) return
      const patches = new Map<string, Partial<UploadTask>>()
      for (const t of pausedTasks) {
        patches.set(t.id, { status: 'queued', error: undefined })
      }
      updateTasksBatch(patches)
      const limit = pLimit(Math.max(1, Math.min(4, activeRuntimeConfig.uploadConcurrency || 3)))
      const batchCtrl = new AbortController()
      activeBatchControllers.add(batchCtrl)
      void Promise.all(
        pausedTasks.map((t) =>
          limit(async () => {
            if (batchCtrl.signal.aborted) return
            const ok = await resolveTaskDirIfNeeded(t, batchCtrl.signal)
            if (ok && !batchCtrl.signal.aborted) {
              await runSingleTask(t.id, undefined, batchCtrl.signal)
            }
          }),
        ),
      ).finally(() => {
        activeBatchControllers.delete(batchCtrl)
      })
    },

    retryAllFailed: () => {
      const retryable = get().tasks.filter(
        (t) => t.status === 'failed' && validateWindowsFilename(t.filename) === null,
      )
      if (retryable.length === 0) return
      const patches = new Map<string, Partial<UploadTask>>()
      for (const t of retryable) {
        patches.set(t.id, { status: 'queued', error: undefined, progress: 0, uploadId: undefined })
      }
      updateTasksBatch(patches)
      const limit = pLimit(Math.max(1, Math.min(4, activeRuntimeConfig.uploadConcurrency || 3)))
      const batchCtrl = new AbortController()
      activeBatchControllers.add(batchCtrl)
      void Promise.all(
        retryable.map((t) =>
          limit(async () => {
            if (batchCtrl.signal.aborted) return
            const ok = await resolveTaskDirIfNeeded(t, batchCtrl.signal)
            if (ok && !batchCtrl.signal.aborted) {
              await runSingleTask(t.id, undefined, batchCtrl.signal)
            }
          }),
        ),
      ).finally(() => {
        activeBatchControllers.delete(batchCtrl)
      })
    },

    cancelAll: () => {
      for (const batchCtrl of activeBatchControllers) batchCtrl.abort()
      activeBatchControllers.clear()
      for (const ctrl of controllers.values()) ctrl.abort()
      controllers.clear()
      lastProgressAt.clear()

      const currentTasks = get().tasks
      for (const task of currentTasks) {
        if (task.status !== 'done' && task.status !== 'dedup' && task.uploadId) {
          void abortUploadSession(task.uploadId).catch(() => {})
        }
      }
      const remaining = currentTasks.filter((t) => t.status === 'done' || t.status === 'dedup')
      set({ tasks: remaining, open: remaining.length > 0 })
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
        if (!existing) throw new Error('Target file no longer exists')
        await nodesAPI.updateFileContent(task.spaceId, existing.nodeId, {
          baseVersionNo: getNodeVersionNo(existing),
          blobHash: task.sha256,
          mimeType: task.mimeType,
          changeNote: `Uploaded new version of ${task.filename}`,
        })
        notifySpaceMutated(task.spaceId, task.targetParentId)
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
        await nodesAPI.createFile(task.spaceId, {
          parentId: task.targetParentId,
          name: clean,
          blobHash: task.sha256,
          mimeType: task.mimeType,
          changeNote: `Uploaded ${clean}`,
        })
        notifySpaceMutated(task.spaceId, task.targetParentId)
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
      set((s) => {
        const nextTasks = s.tasks.filter((t) => t.status !== 'done' && t.status !== 'dedup')
        return { tasks: nextTasks, open: nextTasks.length > 0 ? s.open : false }
      }),

    clearAll: () => {
      for (const batchCtrl of activeBatchControllers) batchCtrl.abort()
      activeBatchControllers.clear()
      for (const ctrl of controllers.values()) ctrl.abort()
      controllers.clear()
      lastProgressAt.clear()
      for (const task of get().tasks) {
        if (task.status !== 'done' && task.status !== 'dedup' && task.uploadId) {
          void abortUploadSession(task.uploadId).catch(() => {})
        }
      }
      set({ tasks: [], open: false })
    },
  }
})
