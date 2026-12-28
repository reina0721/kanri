import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import * as Y from 'yjs'
import { KanriApiError } from '@/lib/api'
import { isApprovalRequiredError } from '../api'
import { KanriYjsProvider } from './yjsProvider'

const createCollabSessionMock = vi.fn()

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    createCollabSession: (...args: unknown[]) => createCollabSessionMock(...args),
  }
})

class MockWebSocket {
  static instances: MockWebSocket[] = []

  url: string
  binaryType = 'blob'
  readyState = 0
  onopen: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null
  sent: unknown[] = []

  constructor(url: string) {
    this.url = url
    MockWebSocket.instances.push(this)
  }

  send(data: unknown) {
    this.sent.push(data)
  }

  close() {
    this.readyState = 3
  }

  emitOpen() {
    this.readyState = 1
    this.onopen?.(new Event('open'))
  }

  emitText(payload: Record<string, unknown>) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(payload) }))
  }

  emitClose(code: number, reason = '') {
    this.readyState = 3
    this.onclose?.({ code, reason } as CloseEvent)
  }
}

async function flushMicrotasks(rounds = 4): Promise<void> {
  for (let i = 0; i < rounds; i += 1) {
    await Promise.resolve()
  }
}

describe('KanriYjsProvider', () => {
  const originalWebSocket = globalThis.WebSocket

  beforeEach(() => {
    vi.useFakeTimers()
    MockWebSocket.instances = []
    createCollabSessionMock.mockReset()
    globalThis.WebSocket = MockWebSocket as unknown as typeof WebSocket
  })

  afterEach(() => {
    vi.useRealTimers()
    globalThis.WebSocket = originalWebSocket
  })

  it('assigns monotonic unique sessionId and avoids duplicate Y.UndoManager in page mode', async () => {
    createCollabSessionMock.mockResolvedValue({
      spaceId: 'spc_1',
      nodeId: 'nod_1',
      modality: 'page',
      ticket: 'tkt_1',
      expiresAt: new Date(Date.now() + 60_000).toISOString(),
      readOnly: false,
      offlineCacheAllow: false,
      wsPath: '/api/v1/spaces/spc_1/nodes/nod_1/collab/ws?ticket=tkt_1',
    })

    const pageProvider = new KanriYjsProvider({
      spaceId: 'spc_1',
      nodeId: 'nod_1',
      mode: 'page',
      allowOfflineCache: false,
      user: { name: 'Alice' },
    })
    const codeProvider = new KanriYjsProvider({
      spaceId: 'spc_1',
      nodeId: 'nod_1',
      mode: 'code',
      allowOfflineCache: false,
      user: { name: 'Alice' },
    })

    expect(pageProvider.sessionId).toBeTruthy()
    expect(codeProvider.sessionId).toBeTruthy()
    expect(pageProvider.sessionId).not.toBe(codeProvider.sessionId)

    expect(pageProvider.undoManager).toBe(false)
    expect(codeProvider.undoManager).toBeInstanceOf(Y.UndoManager)

    pageProvider.destroy()
    codeProvider.destroy()
  })

  it('supports .on("synced") / .off("synced") including late subscribers via queueMicrotask', async () => {
    createCollabSessionMock.mockResolvedValue({
      spaceId: 'spc_1',
      nodeId: 'nod_1',
      modality: 'page',
      ticket: 'tkt_sync',
      expiresAt: new Date(Date.now() + 60_000).toISOString(),
      readOnly: false,
      offlineCacheAllow: false,
      wsPath: '/api/v1/spaces/spc_1/nodes/nod_1/collab/ws?ticket=tkt_sync',
    })

    const provider = new KanriYjsProvider({
      spaceId: 'spc_1',
      nodeId: 'nod_1',
      mode: 'page',
      allowOfflineCache: false,
      user: { name: 'Alice' },
    })

    const earlyListener = vi.fn()
    const removedListener = vi.fn()
    provider.on('synced', earlyListener)
    provider.on('synced', removedListener)
    provider.off('synced', removedListener)

    await flushMicrotasks()
    expect(MockWebSocket.instances).toHaveLength(1)

    const ws = MockWebSocket.instances[0]!
    ws.emitOpen()
    ws.emitText({ type: 'synced', readOnly: false, aclEpoch: 1 })

    expect(earlyListener).toHaveBeenCalledTimes(1)
    expect(removedListener).not.toHaveBeenCalled()

    // Registering after synced is already true should fire asynchronously via queueMicrotask
    const lateListener = vi.fn()
    provider.on('synced', lateListener)
    expect(lateListener).not.toHaveBeenCalled()
    await flushMicrotasks(2)
    expect(lateListener).toHaveBeenCalledTimes(1)

    provider.destroy()
  })

  it.each([
    { status: 403, code: 'collab.forbidden', expectRevoked: true },
    { status: 404, code: 'nodes.not_found', expectRevoked: false },
    { status: 409, code: 'collab.approval_required', expectRevoked: false },
  ])(
    'trips zero-retry circuit breaker on deterministic HTTP $status ($code)',
    async ({ status, code, expectRevoked }) => {
      const apiErr = new KanriApiError(status, code, `HTTP ${status}`)
      if (status === 409 && code === 'collab.approval_required') {
        expect(isApprovalRequiredError(apiErr)).toBe(true)
      }
      createCollabSessionMock.mockRejectedValue(apiErr)

      const provider = new KanriYjsProvider({
        spaceId: 'spc_1',
        nodeId: 'nod_1',
        mode: 'page',
        allowOfflineCache: false,
        user: { name: 'Viewer' },
      })

      await flushMicrotasks()
      await vi.advanceTimersByTimeAsync(60_000)

      expect(createCollabSessionMock).toHaveBeenCalledTimes(1)
      const snap = provider.getStatus()
      expect(snap.status).toBe('disconnected')
      expect(snap.circuitOpen).toBe(true)
      expect(snap.fatal).toBe(true)
      expect(snap.reasonCode).toBe(code)
      expect(snap.revoked).toBe(expectRevoked)
      if (expectRevoked) {
        expect(snap.readOnly).toBe(true)
      }

      provider.destroy()
    },
  )

  it('trips circuit breaker after 3 consecutive pre-open CloseEvent(1006) failures', async () => {
    let seq = 0
    createCollabSessionMock.mockImplementation(async () => {
      seq += 1
      return {
        spaceId: 'spc_1',
        nodeId: 'nod_1',
        modality: 'page',
        ticket: `tkt_${seq}`,
        expiresAt: new Date(Date.now() + 60_000).toISOString(),
        readOnly: false,
        offlineCacheAllow: false,
        wsPath: `/api/v1/spaces/spc_1/nodes/nod_1/collab/ws?ticket=tkt_${seq}`,
      }
    })

    const provider = new KanriYjsProvider({
      spaceId: 'spc_1',
      nodeId: 'nod_1',
      mode: 'page',
      allowOfflineCache: false,
      user: { name: 'Alice' },
    })

    // Attempt 1 fails pre-open with 1006 -> should schedule reconnect
    await flushMicrotasks()
    expect(MockWebSocket.instances).toHaveLength(1)
    MockWebSocket.instances[0]!.emitClose(1006)
    expect(provider.getStatus().circuitOpen).toBe(false)
    expect(provider.getStatus().status).toBe('reconnecting')

    // Attempt 2 fails pre-open with 1006 -> should schedule reconnect
    await vi.advanceTimersByTimeAsync(31_000)
    await flushMicrotasks()
    expect(MockWebSocket.instances).toHaveLength(2)
    MockWebSocket.instances[1]!.emitClose(1006)
    expect(provider.getStatus().circuitOpen).toBe(false)
    expect(provider.getStatus().status).toBe('reconnecting')

    // Attempt 3 fails pre-open with 1006 -> trips circuit breaker, 0 further retries
    await vi.advanceTimersByTimeAsync(31_000)
    await flushMicrotasks()
    expect(MockWebSocket.instances).toHaveLength(3)
    MockWebSocket.instances[2]!.emitClose(1006)

    const snap = provider.getStatus()
    expect(snap.circuitOpen).toBe(true)
    expect(snap.fatal).toBe(true)
    expect(snap.status).toBe('disconnected')
    expect(snap.reasonCode).toBe('ws_upgrade_failed')

    // Advancing timers well beyond max backoff must not spawn a 4th attempt
    await vi.advanceTimersByTimeAsync(120_000)
    await flushMicrotasks()
    expect(MockWebSocket.instances).toHaveLength(3)
    expect(createCollabSessionMock).toHaveBeenCalledTimes(3)

    provider.destroy()
  })
})
