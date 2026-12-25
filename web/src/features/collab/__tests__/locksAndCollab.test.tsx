import { LockBadgeBar } from '@/features/collab/LockBadgeBar'
import { KanriYjsProvider } from '@/features/collab/yjsProvider'
import * as locksAPI from '@/lib/api/locks'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { CollabSessionPayload, NodeLock } from '@/lib/api/types'
import i18n from '@/lib/i18n'
import { useLocksStore } from '@/stores/locks'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import * as encoding from 'lib0/encoding'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import * as syncProtocol from 'y-protocols/sync'
import * as Y from 'yjs'

vi.mock('@/lib/api/locks', () => ({
  listSpaceLocks: vi.fn(),
  getNodeLock: vi.fn(),
  acquireNodeLock: vi.fn(),
  renewNodeLock: vi.fn(),
  releaseNodeLock: vi.fn(),
}))

class FakeWebSocket {
  static OPEN = 1
  static CLOSED = 3
  readyState = 0
  binaryType: BinaryType = 'arraybuffer'
  sent: Array<string | Uint8Array> = []
  onopen: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null
  readonly url: string

  constructor(url: string) {
    this.url = url
  }

  send(data: string | Uint8Array) {
    this.sent.push(data)
  }

  close() {
    this.readyState = FakeWebSocket.CLOSED
  }

  triggerOpen() {
    this.readyState = FakeWebSocket.OPEN
    this.onopen?.(new Event('open'))
  }

  triggerMessage(data: string | ArrayBuffer | Uint8Array) {
    const payload =
      data instanceof Uint8Array
        ? data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength)
        : data
    this.onmessage?.({ data: payload } as MessageEvent)
  }

  triggerClose() {
    this.readyState = FakeWebSocket.CLOSED
    this.onclose?.({ code: 1006 } as CloseEvent)
  }
}

describe('LockBadgeBar & KanriYjsProvider', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.features.locksEnabled = true
    cfg.features.collabEnabled = true
    useSiteConfigStore.setState({ config: cfg, loaded: true })
    useLocksStore.getState().reset()
    useSessionStore.setState({
      profile: { accountId: 'acc-me', uid: 1, username: 'me', nickname: 'Me' },
    })
    useUserDirectoryStore.setState({
      usersById: {
        'acc-me': { accountId: 'acc-me', uid: 1, username: 'me', nickname: 'Me' },
        'acc-bob': { accountId: 'acc-bob', uid: 2, username: 'bob', nickname: 'Bob Lin' },
      },
      pendingIds: {},
    })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('acquires, renews, and releases a checkout lock from LockBadgeBar', async () => {
    const user = userEvent.setup()
    const futureExpiry = new Date(Date.now() + 30 * 60_000).toISOString()
    const acquiredLock: NodeLock = {
      spaceId: 'sp-1',
      nodeId: 'nd-1',
      holderId: 'acc-me',
      kind: 'exclusive',
      reason: 'Updating release notes',
      acquiredAt: new Date().toISOString(),
      renewedAt: new Date().toISOString(),
      expiresAt: futureExpiry,
    }

    vi.mocked(locksAPI.getNodeLock).mockResolvedValue({ locked: false, lock: null })
    vi.mocked(locksAPI.acquireNodeLock).mockResolvedValue(acquiredLock)
    vi.mocked(locksAPI.renewNodeLock).mockResolvedValue({
      ...acquiredLock,
      expiresAt: new Date(Date.now() + 60 * 60_000).toISOString(),
    })
    vi.mocked(locksAPI.releaseNodeLock).mockResolvedValue()

    render(
      <LockBadgeBar spaceId="sp-1" nodeId="nd-1" canEdit canManageAcl={false} />,
    )

    await user.click(screen.getByTestId('doc-checkout-btn'))
    expect(await screen.findByTestId('checkout-lock-dialog')).toBeVisible()
    await user.type(screen.getByTestId('lock-reason-input'), 'Updating release notes')
    await user.click(screen.getByTestId('checkout-lock-submit'))

    await waitFor(() => {
      expect(locksAPI.acquireNodeLock).toHaveBeenCalledWith('sp-1', 'nd-1', {
        kind: 'exclusive',
        ttlMinutes: 30,
        reason: 'Updating release notes',
      })
    })
    expect(await screen.findByTestId('lock-badge-bar')).toBeVisible()

    // Renew
    await user.click(screen.getByTestId('lock-renew-btn'))
    await waitFor(() => {
      expect(locksAPI.renewNodeLock).toHaveBeenCalledWith('sp-1', 'nd-1', 30)
    })

    // Release
    await user.click(screen.getByTestId('lock-release-btn'))
    await waitFor(() => {
      expect(locksAPI.releaseNodeLock).toHaveBeenCalledWith('sp-1', 'nd-1', false)
    })
  })

  it('allows manage_acl admin to force-unlock another user lock via AlertDialog', async () => {
    const user = userEvent.setup()
    const otherLock: NodeLock = {
      spaceId: 'sp-1',
      nodeId: 'nd-2',
      holderId: 'acc-bob',
      kind: 'exclusive',
      reason: 'Drafting',
      acquiredAt: new Date().toISOString(),
      renewedAt: new Date().toISOString(),
      expiresAt: new Date(Date.now() + 20 * 60_000).toISOString(),
    }
    useLocksStore.getState().setNodeLock(otherLock)
    vi.mocked(locksAPI.getNodeLock).mockResolvedValue({ locked: true, lock: otherLock })
    vi.mocked(locksAPI.releaseNodeLock).mockResolvedValue()

    render(<LockBadgeBar spaceId="sp-1" nodeId="nd-2" canEdit canManageAcl />)

    expect(await screen.findByTestId('lock-holder-name')).toHaveTextContent('Bob Lin')
    await user.click(screen.getByTestId('lock-force-unlock-btn'))
    const confirm = await screen.findByTestId('lock-force-unlock-confirm-btn')
    await user.click(confirm)

    await waitFor(() => {
      expect(locksAPI.releaseNodeLock).toHaveBeenCalledWith('sp-1', 'nd-2', true)
    })
  })

  it('syncs authoritative Yjs frames without client snapshots, handles live ACL downgrade/4403 kick, and mints fresh tickets on reconnect', async () => {
    vi.useFakeTimers()
    let ticketCounter = 0
    const sockets: FakeWebSocket[] = []

    const createSession = vi.fn(async (): Promise<CollabSessionPayload> => {
      ticketCounter += 1
      return {
        spaceId: 'sp-1',
        nodeId: 'nd-9',
        ticket: `tkt-${ticketCounter}`,
        expiresAt: new Date(Date.now() + 60_000).toISOString(),
        participants: 1,
        readOnly: false,
        wsPath: `/api/v1/spaces/sp-1/nodes/nd-9/collab/ws?ticket=tkt-${ticketCounter}`,
      }
    })

    const provider = new KanriYjsProvider({
      spaceId: 'sp-1',
      nodeId: 'nd-9',
      mode: 'code',
      allowOfflineCache: false,
      user: { accountId: 'acc-me', name: 'Me' },
      initialBackoffMs: 500,
      createSession,
      wsFactory: (url) => {
        const ws = new FakeWebSocket(url)
        sockets.push(ws)
        return ws as unknown as WebSocket
      },
    })

    // Wait for async session creation microtask
    await vi.advanceTimersByTimeAsync(10)
    expect(createSession).toHaveBeenCalledTimes(1)
    expect(sockets).toHaveLength(1)
    expect(sockets[0]!.url).toContain('ticket=tkt-1')

    sockets[0]!.triggerOpen()
    expect(provider.getStatus().status).toBe('connected')

    // Simulate backend replaying an initial Yjs V1 update into Y.Text("codemirror")
    const seedDoc = new Y.Doc()
    seedDoc.getText('codemirror').insert(0, '# Seeded Title')
    const seedUpdate = Y.encodeStateAsUpdate(seedDoc)
    const enc = encoding.createEncoder()
    encoding.writeVarUint(enc, 0) // MSG_SYNC
    syncProtocol.writeUpdate(enc, seedUpdate)
    sockets[0]!.triggerMessage(encoding.toUint8Array(enc))
    sockets[0]!.triggerMessage(JSON.stringify({ type: 'synced' }))

    expect(provider.getStatus().synced).toBe(true)
    expect(provider.getText()).toBe('# Seeded Title')

    // Local edit transmits binary Yjs sync update and NEVER transmits unverified client snapshot frames
    const beforeCount = sockets[0]!.sent.length
    provider.ytext.insert(provider.getText().length, '\nHello Yjs!')
    await vi.advanceTimersByTimeAsync(250)

    expect(sockets[0]!.sent.length).toBeGreaterThan(beforeCount)
    const snapshotFrame = sockets[0]!.sent.find(
      (msg) => typeof msg === 'string' && msg.includes('"type":"snapshot"'),
    )
    expect(snapshotFrame).toBeUndefined()

    // Live ACL downgrade flips readOnly immediately without dropping connection
    sockets[0]!.triggerMessage(JSON.stringify({ type: 'acl_updated', readOnly: true }))
    expect(provider.getStatus().readOnly).toBe(true)

    // Unexpected close triggers reconnect with a fresh single-use ticket
    sockets[0]!.triggerClose()
    expect(provider.getStatus().status).toBe('reconnecting')

    await vi.advanceTimersByTimeAsync(1200)
    expect(createSession).toHaveBeenCalledTimes(2)
    expect(sockets).toHaveLength(2)
    expect(sockets[1]!.url).toContain('ticket=tkt-2')

    // Live 4403 / acl_revoked permanently stops reconnection
    sockets[1]!.triggerOpen()
    sockets[1]!.triggerMessage(JSON.stringify({ type: 'acl_revoked', reason: 'ACL revoked' }))
    expect(provider.getStatus().revoked).toBe(true)
    expect(provider.getStatus().status).toBe('disconnected')

    await vi.advanceTimersByTimeAsync(5000)
    expect(createSession).toHaveBeenCalledTimes(2)
    provider.destroy()
  })
})
