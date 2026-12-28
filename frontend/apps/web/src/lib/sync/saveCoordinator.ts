import pLimit from 'p-limit'
import type { QueryClient } from '@tanstack/react-query'
import { KanriApiError } from '@/lib/api/client'
import { extractVersionConflictInfo, isVersionConflictError } from '@/lib/api/errors'
import type { SpaceNode } from '@/lib/api/types'
import type { Merge3WayResult } from './suiteMergers'

export type EditorConflictPolicy = 'auto_merge_clean' | 'prompt_always' | 'auto_branch_copy'

export interface SaveCommitContext<T> {
  snapshot: T
  baseVersionNo?: number
  idempotencyKey: string
}

export interface SaveCommitResult<T> {
  versionNo: number
  updatedAt?: string
  sizeBytes?: number
  blobHash?: string
  content?: T
}

export interface SaveConflictPayload<T> {
  baseSnapshot: T
  localSnapshot: T
  remoteSnapshot: T
  remoteVersionNo?: number
  updatedBy?: string
  updatedAt?: string
  sameActor?: boolean
  mergeResult?: Merge3WayResult<T>
  error: KanriApiError
}

export interface SaveFlightOptions<T> {
  snapshot: T
  baseVersionNo?: number
  baseSnapshot?: T
  conflictPolicy?: EditorConflictPolicy
  maxTransientRetries?: number
  retryBaseDelayMs?: number
  commit: (ctx: SaveCommitContext<T>) => Promise<SaveCommitResult<T>>
  readLatestContent?: () => Promise<{ content: T; versionNo?: number }>
  merger?: (base: T, local: T, remote: T) => Merge3WayResult<T>
  onSaved?: (result: SaveCommitResult<T>, savedSnapshot: T) => void
  onAutoMerged?: (mergedSnapshot: T, newVersionNo: number, autoMergedCount: number) => void
  onConflict?: (payload: SaveConflictPayload<T>) => void
  onError?: (err: unknown) => void
}

export interface SaveCoordinatorOutcome<T> {
  status: 'saved' | 'auto_merged' | 'conflict' | 'coalesced' | 'error'
  versionNo?: number
  snapshot?: T
  autoMergedCount?: number
  error?: unknown
}

export interface CanonicalNodeCachePatch {
  currentVersionNo?: number
  versionNo?: number
  updatedAt?: string
  sizeBytes?: number
  blobHash?: string
  content?: string
}

export interface ExternalNodeVersionEvent {
  spaceId: string
  nodeId: string
  versionNo: number
  updatedAt?: string
  updatedBy?: string
}

type ExternalVersionListener = (event: ExternalNodeVersionEvent) => void

const MAX_REBASE_LOOPS = 2
const DEFAULT_MAX_TRANSIENT_RETRIES = 2
const DEFAULT_RETRY_BASE_DELAY_MS = 120

const clientInstanceId = `cli_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`

function sleep(ms: number): Promise<void> {
  if (ms <= 0) return Promise.resolve()
  return new Promise((resolve) => setTimeout(resolve, ms))
}

function isTransientSaveError(err: unknown): boolean {
  if (err instanceof KanriApiError) {
    return err.status === 502 || err.status === 503 || err.status === 504 || err.status === 408
  }
  if (err instanceof Error) {
    const name = err.name.toLowerCase()
    const msg = err.message.toLowerCase()
    if (name === 'typeerror' || msg.includes('network') || msg.includes('timeout') || msg.includes('fetch')) {
      return true
    }
  }
  return false
}

interface PendingFlight<T> {
  options: SaveFlightOptions<T>
  resolvers: Array<(outcome: SaveCoordinatorOutcome<T>) => void>
}

export class NodeSaveCoordinator<T = unknown> {
  readonly key: string
  readonly spaceId: string
  readonly nodeId: string

  private readonly limit = pLimit(1)
  private seq = 0
  private inFlight = false
  private pending: PendingFlight<T> | null = null
  private knownVersionNo: number | undefined
  private knownBaseSnapshot: T | undefined

  constructor(spaceId: string, nodeId: string) {
    this.spaceId = spaceId
    this.nodeId = nodeId
    this.key = `${spaceId}:${nodeId}`
  }

  getVersionNo(): number | undefined {
    return this.knownVersionNo
  }

  getBaseSnapshot(): T | undefined {
    return this.knownBaseSnapshot
  }

  seedState(versionNo: number | undefined, baseSnapshot: T): void {
    if (typeof versionNo === 'number' && Number.isFinite(versionNo)) {
      this.knownVersionNo = versionNo
    }
    this.knownBaseSnapshot = baseSnapshot
  }

  private nextIdempotencyKey(): string {
    this.seq += 1
    return `${clientInstanceId}:${this.nodeId}:${this.seq}`
  }

  requestSave(options: SaveFlightOptions<T>): Promise<SaveCoordinatorOutcome<T>> {
    return new Promise<SaveCoordinatorOutcome<T>>((resolve) => {
      if (this.inFlight) {
        // Capacity-1 coalescing mailbox: replace stale pending payload, preserve waiters
        if (this.pending) {
          for (const prevResolve of this.pending.resolvers) {
            prevResolve({ status: 'coalesced' })
          }
          this.pending = { options, resolvers: [resolve] }
        } else {
          this.pending = { options, resolvers: [resolve] }
        }
        return
      }

      this.inFlight = true
      void this.scheduleExecution({ options, resolvers: [resolve] })
    })
  }

  private async scheduleExecution(flight: PendingFlight<T>): Promise<void> {
    let current: PendingFlight<T> | null = flight

    while (current) {
      const activeFlight = current
      let outcome: SaveCoordinatorOutcome<T>
      try {
        outcome = await this.limit(() => this.executeSingleFlight(activeFlight.options))
      } catch (err) {
        activeFlight.options.onError?.(err)
        outcome = { status: 'error', error: err }
      }

      for (const resolve of activeFlight.resolvers) {
        resolve(outcome)
      }

      // Preserve and drain capacity-1 mailbox even if previous flight errored transiently
      if (this.pending) {
        current = this.pending
        this.pending = null
      } else {
        current = null
        this.inFlight = false
      }
    }
  }

  private async commitWithTransientRetries(
    options: SaveFlightOptions<T>,
    snapshot: T,
    baseVersionNo: number | undefined,
    idempotencyKey: string,
  ): Promise<SaveCommitResult<T>> {
    const maxRetries = options.maxTransientRetries ?? DEFAULT_MAX_TRANSIENT_RETRIES
    const baseDelayMs = options.retryBaseDelayMs ?? DEFAULT_RETRY_BASE_DELAY_MS

    let attempt = 0
    for (;;) {
      try {
        return await options.commit({
          snapshot,
          baseVersionNo,
          idempotencyKey,
        })
      } catch (err) {
        if (isTransientSaveError(err) && attempt < maxRetries) {
          attempt += 1
          await sleep(baseDelayMs * attempt)
          continue
        }
        throw err
      }
    }
  }

  private async executeSingleFlight(
    options: SaveFlightOptions<T>,
  ): Promise<SaveCoordinatorOutcome<T>> {
    let workingSnapshot = options.snapshot
    let workingBaseSnapshot =
      options.baseSnapshot !== undefined ? options.baseSnapshot : this.knownBaseSnapshot
    let workingVersionNo =
      this.knownVersionNo !== undefined ? this.knownVersionNo : options.baseVersionNo

    const policy: EditorConflictPolicy = options.conflictPolicy ?? 'auto_merge_clean'
    let rebaseAttempt = 0
    let autoMergedTotal = 0

    for (;;) {
      const idempotencyKey = this.nextIdempotencyKey()
      try {
        const res = await this.commitWithTransientRetries(
          options,
          workingSnapshot,
          workingVersionNo,
          idempotencyKey,
        )
        this.knownVersionNo = res.versionNo
        this.knownBaseSnapshot = workingSnapshot

        if (autoMergedTotal > 0) {
          options.onAutoMerged?.(workingSnapshot, res.versionNo, autoMergedTotal)
          return {
            status: 'auto_merged',
            versionNo: res.versionNo,
            snapshot: workingSnapshot,
            autoMergedCount: autoMergedTotal,
          }
        }

        options.onSaved?.(res, workingSnapshot)
        return {
          status: 'saved',
          versionNo: res.versionNo,
          snapshot: workingSnapshot,
        }
      } catch (err) {
        if (!isVersionConflictError(err)) {
          options.onError?.(err)
          return { status: 'error', error: err }
        }

        const conflictInfo = extractVersionConflictInfo(err)
        let remoteVersionNo = conflictInfo?.currentVersionNo
        let remoteSnapshot: T | undefined =
          conflictInfo?.currentContent !== undefined
            ? (conflictInfo.currentContent as T)
            : undefined

        if (remoteSnapshot === undefined && options.readLatestContent) {
          const latest = await options.readLatestContent()
          remoteSnapshot = latest.content
          if (latest.versionNo !== undefined) {
            remoteVersionNo = latest.versionNo
          }
        }

        // Attempt clean 3-way auto-merge when allowed and within rebase loop budget
        if (
          policy === 'auto_merge_clean' &&
          options.merger &&
          workingBaseSnapshot !== undefined &&
          remoteSnapshot !== undefined &&
          rebaseAttempt < MAX_REBASE_LOOPS
        ) {
          const mergeResult = options.merger(
            workingBaseSnapshot,
            workingSnapshot,
            remoteSnapshot,
          )
          if (!mergeResult.hasConflicts) {
            rebaseAttempt += 1
            autoMergedTotal += Math.max(1, mergeResult.autoMergedCount)
            workingSnapshot = mergeResult.merged
            workingBaseSnapshot = remoteSnapshot
            workingVersionNo = remoteVersionNo
            continue
          }

          // Overlapping conflict: do NOT clobber knownVersionNo!
          options.onConflict?.({
            baseSnapshot: workingBaseSnapshot,
            localSnapshot: workingSnapshot,
            remoteSnapshot,
            remoteVersionNo,
            updatedBy: conflictInfo?.currentUpdatedBy,
            updatedAt: conflictInfo?.currentUpdatedAt,
            sameActor: conflictInfo?.sameActor,
            mergeResult,
            error: err,
          })
          return { status: 'conflict', error: err }
        }

        // Prompt-always, auto-branch-copy, or no merger available: do NOT clobber knownVersionNo!
        options.onConflict?.({
          baseSnapshot: (workingBaseSnapshot ?? workingSnapshot) as T,
          localSnapshot: workingSnapshot,
          remoteSnapshot: (remoteSnapshot ?? workingSnapshot) as T,
          remoteVersionNo,
          updatedBy: conflictInfo?.currentUpdatedBy,
          updatedAt: conflictInfo?.currentUpdatedAt,
          sameActor: conflictInfo?.sameActor,
          error: err,
        })
        return { status: 'conflict', error: err }
      }
    }
  }
}

// ============================================================================
// Process-Global Coordinator Registry & Canonical Cache / Realtime Sync
// ============================================================================

const coordinatorRegistry = new Map<string, NodeSaveCoordinator<unknown>>()

export function getNodeSaveCoordinator<T = unknown>(
  spaceId: string,
  nodeId: string,
): NodeSaveCoordinator<T> {
  const key = `${spaceId}:${nodeId}`
  let existing = coordinatorRegistry.get(key)
  if (!existing) {
    existing = new NodeSaveCoordinator<unknown>(spaceId, nodeId)
    coordinatorRegistry.set(key, existing)
  }
  return existing as NodeSaveCoordinator<T>
}

export function clearNodeSaveCoordinators(): void {
  coordinatorRegistry.clear()
}

function patchSpaceNodeInPlace(
  node: SpaceNode,
  nodeId: string,
  patch: CanonicalNodeCachePatch,
): SpaceNode {
  if (node.nodeId !== nodeId) return node
  const ver = patch.currentVersionNo ?? patch.versionNo
  const next: SpaceNode & { currentVersionNo?: number } = { ...node }
  if (ver !== undefined) {
    next.versionNo = ver
    next.currentVersionNo = ver
  }
  if (patch.updatedAt !== undefined) next.updatedAt = patch.updatedAt
  if (patch.sizeBytes !== undefined) next.sizeBytes = patch.sizeBytes
  if (patch.blobHash !== undefined) next.blobHash = patch.blobHash
  return next
}

/**
 * Atomically updates canonical TanStack Query caches for a node:
 * - `['node', spaceId, nodeId]`
 * - ALL matching `['tree', spaceId, ...]` queries (patching `currentVersionNo` & `versionNo` & `updatedAt` in-place)
 * - `['node', spaceId, nodeId, 'content']` (when `content` provided)
 */
export function syncCanonicalNodeCaches(
  queryClient: QueryClient,
  spaceId: string,
  nodeId: string,
  patch: CanonicalNodeCachePatch,
): void {
  const ver = patch.currentVersionNo ?? patch.versionNo

  queryClient.setQueryData<SpaceNode | undefined>(['node', spaceId, nodeId], (prev) => {
    if (!prev) return prev
    return patchSpaceNodeInPlace(prev, nodeId, patch)
  })

  queryClient.setQueriesData<unknown>(
    { queryKey: ['tree', spaceId] },
    (prev: unknown) => {
      if (!prev) return prev
      if (Array.isArray(prev)) {
        let changed = false
        const next = prev.map((item) => {
          if (item && typeof item === 'object' && (item as SpaceNode).nodeId === nodeId) {
            changed = true
            return patchSpaceNodeInPlace(item as SpaceNode, nodeId, patch)
          }
          return item
        })
        return changed ? next : prev
      }
      if (typeof prev === 'object' && 'items' in (prev as Record<string, unknown>)) {
        const obj = prev as { items?: SpaceNode[]; [key: string]: unknown }
        if (!Array.isArray(obj.items)) return prev
        let changed = false
        const nextItems = obj.items.map((item) => {
          if (item && item.nodeId === nodeId) {
            changed = true
            return patchSpaceNodeInPlace(item, nodeId, patch)
          }
          return item
        })
        return changed ? { ...obj, items: nextItems } : prev
      }
      return prev
    },
  )

  if (patch.content !== undefined) {
    queryClient.setQueryData<
      { content: string; versionNo?: number; currentVersionNo?: number; mimeType?: string } | undefined
    >(['node', spaceId, nodeId, 'content'], (prev) => ({
      ...(prev ?? {}),
      content: patch.content!,
      ...(ver !== undefined ? { versionNo: ver, currentVersionNo: ver } : {}),
    }))
  }
}

const externalVersionListeners = new Map<string, Set<ExternalVersionListener>>()

export function subscribeExternalNodeVersion(
  spaceId: string,
  nodeId: string,
  listener: ExternalVersionListener,
): () => void {
  const key = `${spaceId}:${nodeId}`
  let set = externalVersionListeners.get(key)
  if (!set) {
    set = new Set()
    externalVersionListeners.set(key, set)
  }
  set.add(listener)
  return () => {
    const current = externalVersionListeners.get(key)
    if (!current) return
    current.delete(listener)
    if (current.size === 0) {
      externalVersionListeners.delete(key)
    }
  }
}

export function notifyExternalNodeVersion(
  spaceId: string,
  nodeId: string,
  event: Omit<ExternalNodeVersionEvent, 'spaceId' | 'nodeId'>,
): void {
  const key = `${spaceId}:${nodeId}`
  const set = externalVersionListeners.get(key)
  if (!set || set.size === 0) return
  const fullEvent: ExternalNodeVersionEvent = {
    spaceId,
    nodeId,
    ...event,
  }
  for (const listener of set) {
    try {
      listener(fullEvent)
    } catch {
      // ignore listener errors
    }
  }
}
