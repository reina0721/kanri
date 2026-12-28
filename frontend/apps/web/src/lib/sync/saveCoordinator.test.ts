import { beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient } from '@tanstack/react-query'
import { KanriApiError } from '@/lib/api/client'
import {
  clearNodeSaveCoordinators,
  getNodeSaveCoordinator,
  notifyExternalNodeVersion,
  subscribeExternalNodeVersion,
  syncCanonicalNodeCaches,
} from './saveCoordinator'
import { mergeMarkdown3Way } from './suiteMergers'

describe('NodeSaveCoordinator', () => {
  beforeEach(() => {
    clearNodeSaveCoordinators()
  })

  it('executes 5 simultaneous requestSave() calls serially (maxInFlight === 1) and coalesces into at most 2 commits with zero self-409', async () => {
    const coord = getNodeSaveCoordinator<string>('sp-1', 'nd-1')
    coord.seedState(1, 'v0')

    let inFlight = 0
    let maxInFlight = 0
    let serverVersion = 1
    const committedSnapshots: string[] = []
    const receivedBaseVersions: Array<number | undefined> = []

    const commit = vi.fn(async (ctx: { snapshot: string; baseVersionNo?: number }) => {
      inFlight += 1
      maxInFlight = Math.max(maxInFlight, inFlight)
      receivedBaseVersions.push(ctx.baseVersionNo)
      // Simulate network latency
      await new Promise((r) => setTimeout(r, 20))
      if (ctx.baseVersionNo !== serverVersion) {
        inFlight -= 1
        throw new KanriApiError(409, 'spaces.version_conflict', 'Version mismatch', {
          currentVersionNo: serverVersion,
        })
      }
      serverVersion += 1
      committedSnapshots.push(ctx.snapshot)
      inFlight -= 1
      return { versionNo: serverVersion }
    })

    const results = await Promise.all([
      coord.requestSave({ snapshot: 'draft-1', baseVersionNo: 1, commit }),
      coord.requestSave({ snapshot: 'draft-2', baseVersionNo: 1, commit }),
      coord.requestSave({ snapshot: 'draft-3', baseVersionNo: 1, commit }),
      coord.requestSave({ snapshot: 'draft-4', baseVersionNo: 1, commit }),
      coord.requestSave({ snapshot: 'draft-5', baseVersionNo: 1, commit }),
    ])

    expect(maxInFlight).toBe(1)
    expect(commit.mock.calls.length).toBeLessThanOrEqual(2)
    expect(committedSnapshots).toEqual(['draft-1', 'draft-5'])
    expect(receivedBaseVersions).toEqual([1, 2])
    expect(results.filter((r) => r.status === 'saved')).toHaveLength(2)
    expect(results.filter((r) => r.status === 'coalesced')).toHaveLength(3)
    expect(coord.getVersionNo()).toBe(3)
  })

  it('reuses the EXACT same Idempotency-Key across transient 503 retries', async () => {
    const coord = getNodeSaveCoordinator<string>('sp-1', 'nd-retry')
    coord.seedState(4, 'base')

    const seenKeys: string[] = []
    let attempt = 0

    const commit = vi.fn(async (ctx: { snapshot: string; idempotencyKey: string }) => {
      seenKeys.push(ctx.idempotencyKey)
      attempt += 1
      if (attempt < 3) {
        throw new KanriApiError(503, 'http.503', 'Service Unavailable')
      }
      return { versionNo: 5 }
    })

    const outcome = await coord.requestSave({
      snapshot: 'updated',
      baseVersionNo: 4,
      maxTransientRetries: 3,
      retryBaseDelayMs: 1,
      commit,
    })

    expect(outcome.status).toBe('saved')
    expect(outcome.versionNo).toBe(5)
    expect(seenKeys).toHaveLength(3)
    expect(new Set(seenKeys).size).toBe(1)
  })

  it('auto-rebases cleanly in 1 retry on 409 with disjoint remote edit and fires onAutoMerged', async () => {
    const coord = getNodeSaveCoordinator<string>('sp-1', 'nd-merge')
    const base = 'Line 1\nLine 2\nLine 3'
    const local = 'Line 1 local\nLine 2\nLine 3'
    const remote = 'Line 1\nLine 2\nLine 3 remote'
    coord.seedState(10, base)

    const onAutoMerged = vi.fn()
    const onConflict = vi.fn()
    let calls = 0

    const commit = vi.fn(async (ctx: { snapshot: string; baseVersionNo?: number }) => {
      calls += 1
      if (calls === 1) {
        expect(ctx.baseVersionNo).toBe(10)
        throw new KanriApiError(409, 'spaces.version_conflict', 'Version conflict', {
          currentVersionNo: 11,
          currentContent: remote,
          currentUpdatedBy: 'bob',
        })
      }
      expect(ctx.baseVersionNo).toBe(11)
      expect(ctx.snapshot).toBe('Line 1 local\nLine 2\nLine 3 remote')
      return { versionNo: 12 }
    })

    const outcome = await coord.requestSave({
      snapshot: local,
      baseVersionNo: 10,
      baseSnapshot: base,
      conflictPolicy: 'auto_merge_clean',
      merger: (b, l, r) => mergeMarkdown3Way(b, l, r, 'en'),
      commit,
      onAutoMerged,
      onConflict,
    })

    expect(outcome.status).toBe('auto_merged')
    expect(outcome.versionNo).toBe(12)
    expect(calls).toBe(2)
    expect(onConflict).not.toHaveBeenCalled()
    expect(onAutoMerged).toHaveBeenCalledTimes(1)
    expect(onAutoMerged).toHaveBeenCalledWith(
      'Line 1 local\nLine 2\nLine 3 remote',
      12,
      expect.any(Number),
    )
    expect(coord.getVersionNo()).toBe(12)
  })

  it('fires onConflict and does NOT overwrite versionNo on 409 with overlapping conflict', async () => {
    const coord = getNodeSaveCoordinator<string>('sp-1', 'nd-conflict')
    const base = 'Title: Alpha'
    const local = 'Title: Beta'
    const remote = 'Title: Gamma'
    coord.seedState(7, base)

    const onConflict = vi.fn()
    const onAutoMerged = vi.fn()

    const commit = vi.fn(async () => {
      throw new KanriApiError(409, 'spaces.version_conflict', 'Version conflict', {
        currentVersionNo: 9,
        currentContent: remote,
        currentUpdatedBy: 'carol',
        currentUpdatedAt: '2026-12-28T20:00:00Z',
        sameActor: false,
      })
    })

    const outcome = await coord.requestSave({
      snapshot: local,
      baseVersionNo: 7,
      baseSnapshot: base,
      conflictPolicy: 'auto_merge_clean',
      merger: (b, l, r) => mergeMarkdown3Way(b, l, r, 'en'),
      commit,
      onAutoMerged,
      onConflict,
    })

    expect(outcome.status).toBe('conflict')
    expect(onAutoMerged).not.toHaveBeenCalled()
    expect(onConflict).toHaveBeenCalledTimes(1)
    const payload = onConflict.mock.calls[0]?.[0]
    expect(payload.remoteVersionNo).toBe(9)
    expect(payload.remoteSnapshot).toBe(remote)
    expect(payload.updatedBy).toBe('carol')
    expect(payload.sameActor).toBe(false)
    expect(payload.mergeResult?.hasConflicts).toBe(true)
    // Must NOT clobber coordinator's known versionNo
    expect(coord.getVersionNo()).toBe(7)
  })

  it('syncs canonical node, tree, and content caches and broadcasts external version events', () => {
    const qc = new QueryClient()
    qc.setQueryData(['node', 'sp-1', 'nd-1'], {
      nodeId: 'nd-1',
      spaceId: 'sp-1',
      kind: 'file',
      name: 'doc.md',
      versionNo: 1,
    })
    qc.setQueryData(['tree', 'sp-1', 'root'], {
      items: [
        { nodeId: 'nd-1', spaceId: 'sp-1', kind: 'file', name: 'doc.md', versionNo: 1 },
        { nodeId: 'nd-2', spaceId: 'sp-1', kind: 'file', name: 'other.md', versionNo: 3 },
      ],
    })

    syncCanonicalNodeCaches(qc, 'sp-1', 'nd-1', {
      currentVersionNo: 5,
      versionNo: 5,
      updatedAt: '2026-12-28T20:10:00Z',
      content: '# Updated',
    })

    const cachedNode = qc.getQueryData<{ versionNo?: number; currentVersionNo?: number; updatedAt?: string }>([
      'node',
      'sp-1',
      'nd-1',
    ])
    expect(cachedNode?.versionNo).toBe(5)
    expect(cachedNode?.currentVersionNo).toBe(5)
    expect(cachedNode?.updatedAt).toBe('2026-12-28T20:10:00Z')

    const cachedTree = qc.getQueryData<{ items: Array<{ nodeId: string; versionNo?: number; currentVersionNo?: number }> }>([
      'tree',
      'sp-1',
      'root',
    ])
    expect(cachedTree?.items[0]?.versionNo).toBe(5)
    expect(cachedTree?.items[0]?.currentVersionNo).toBe(5)
    expect(cachedTree?.items[1]?.versionNo).toBe(3)

    const cachedContent = qc.getQueryData<{ content: string; versionNo?: number }>([
      'node',
      'sp-1',
      'nd-1',
      'content',
    ])
    expect(cachedContent?.content).toBe('# Updated')
    expect(cachedContent?.versionNo).toBe(5)

    const listener = vi.fn()
    const unsub = subscribeExternalNodeVersion('sp-1', 'nd-1', listener)
    notifyExternalNodeVersion('sp-1', 'nd-1', { versionNo: 6, updatedBy: 'dave' })
    expect(listener).toHaveBeenCalledWith({
      spaceId: 'sp-1',
      nodeId: 'nd-1',
      versionNo: 6,
      updatedBy: 'dave',
    })
    unsub()
  })
})
