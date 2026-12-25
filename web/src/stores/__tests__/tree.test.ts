import * as nodesAPI from '@/lib/api/nodes'
import type { SpaceNode } from '@kanri/contracts-sdk'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ROOT_KEY, useTreeStore } from '../tree'

type ListTreeResult = Awaited<ReturnType<typeof nodesAPI.listTree>>

function makeNode(spaceId: string, nodeId: string, name: string, parentId = ''): SpaceNode {
  return {
    nodeId,
    spaceId,
    parentId,
    ancestorIds: parentId ? [parentId] : [],
    name,
    kind: 'file',
    currentVersionNo: 1,
    sizeBytes: 10,
    tags: [],
    traverseOnly: false,
    createdBy: 'u1',
    createdAt: '2026-01-01T00:00:00Z',
    updatedBy: 'u1',
    updatedAt: '2026-01-01T00:00:00Z',
    effectiveCapabilities: ['browse', 'preview'],
  }
}

function deferred<T>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

describe('useTreeStore concurrency and space-switch guards (P1-7)', () => {
  beforeEach(() => {
    useTreeStore.getState().reset()
    vi.restoreAllMocks()
  })
  afterEach(() => {
    useTreeStore.getState().reset()
    vi.restoreAllMocks()
  })

  it('does not leak an error from space A into space B after switching spaces', async () => {
    const reqA = deferred<ListTreeResult>()
    const reqB = deferred<ListTreeResult>()
    vi.spyOn(nodesAPI, 'listTree').mockImplementation((spaceId) =>
      spaceId === 'space-a' ? reqA.promise : reqB.promise,
    )

    useTreeStore.getState().setSpace('space-a')
    const loadA = useTreeStore.getState().loadChildren('space-a')
    useTreeStore.getState().setSpace('space-b')
    const loadB = useTreeStore.getState().loadChildren('space-b')

    reqB.resolve({ items: [makeNode('space-b', 'n-b', 'B.md')] })
    await loadB
    reqA.reject(new Error('space A failed'))
    await loadA

    const state = useTreeStore.getState()
    expect(state.spaceId).toBe('space-b')
    expect(state.error).toBeNull()
    expect(state.childrenByParent[ROOT_KEY]?.map((n) => n.nodeId)).toEqual(['n-b'])
    expect(state.loadingParents[ROOT_KEY]).toBe(false)
  })

  it('handles A -> B -> A space bounce without stale response overwriting or leaving spinner stuck', async () => {
    const firstA = deferred<ListTreeResult>()
    const secondA = deferred<ListTreeResult>()
    let aCalls = 0
    vi.spyOn(nodesAPI, 'listTree').mockImplementation((spaceId) => {
      if (spaceId === 'space-a') {
        aCalls += 1
        return aCalls === 1 ? firstA.promise : secondA.promise
      }
      return Promise.resolve({ items: [] })
    })

    useTreeStore.getState().setSpace('space-a')
    const p1 = useTreeStore.getState().loadChildren('space-a')
    useTreeStore.getState().setSpace('space-b')
    useTreeStore.getState().setSpace('space-a')
    const p2 = useTreeStore.getState().loadChildren('space-a')

    expect(aCalls).toBe(2)
    secondA.resolve({ items: [makeNode('space-a', 'fresh', 'Fresh.md')] })
    await p2
    firstA.resolve({ items: [makeNode('space-a', 'stale', 'Stale.md')] })
    await p1

    const state = useTreeStore.getState()
    expect(state.childrenByParent[ROOT_KEY]?.map((n) => n.nodeId)).toEqual(['fresh'])
    expect(state.loadingParents[ROOT_KEY]).toBe(false)
  })

  it('reloadAllLoaded forces a fresh request that supersedes an older in-flight loadChildren', async () => {
    const oldReq = deferred<ListTreeResult>()
    const forcedReq = deferred<ListTreeResult>()
    let calls = 0
    vi.spyOn(nodesAPI, 'listTree').mockImplementation(() => {
      calls += 1
      return calls === 1 ? oldReq.promise : forcedReq.promise
    })

    useTreeStore.getState().setSpace('space-a')
    const pOld = useTreeStore.getState().loadChildren('space-a')
    const pReload = useTreeStore.getState().reloadAllLoaded('space-a')

    expect(calls).toBe(2)
    forcedReq.resolve({ items: [makeNode('space-a', 'new-node', 'New.md')] })
    await pReload
    oldReq.resolve({ items: [makeNode('space-a', 'old-node', 'Old.md')] })
    await pOld

    expect(useTreeStore.getState().childrenByParent[ROOT_KEY]?.map((n) => n.nodeId)).toEqual([
      'new-node',
    ])
  })
})
