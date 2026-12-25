import { LockBadgeBar } from '@/features/collab/LockBadgeBar'
import { serializePageDocToMarkdown } from '@/features/collab/docSerializer'
import {
  KanriYjsProvider,
  primaryFieldForCollabMode,
  type CollabSessionResponse,
} from '@/features/collab/yjsProvider'
import * as locksAPI from '@/lib/api/locks'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import type { CollabSessionPayload, NodeLock } from '@kanri/contracts-sdk'
import i18n from '@/lib/i18n'
import { useLocksStore } from '@/stores/locks'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import * as decoding from 'lib0/decoding'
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
    expect(provider.mode).toBe('code')
    expect(provider.docField).toBe('codemirror')
    expect(provider.getCodeText()).toBe(provider.ytext)
    expect(provider.doc.share.has('codemirror')).toBe(true)
    expect(provider.doc.share.has('blocks')).toBe(false)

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

    // Live ACL downgrade flips readOnly immediately without dropping connection and suppresses outbound writes
    sockets[0]!.triggerMessage(JSON.stringify({ type: 'acl_updated', readOnly: true, aclEpoch: 2 }))
    expect(provider.getStatus().readOnly).toBe(true)
    expect(provider.getStatus().aclEpoch).toBe(2)
    const countWhileReadOnly = sockets[0]!.sent.length
    provider.ytext.insert(provider.getText().length, '\nBlocked')
    expect(sockets[0]!.sent.length).toBe(countWhileReadOnly)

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

  it('binds Cloud Docs page mode to Y.XmlFragment("blocks") + Y.Map("pageMeta") via SyncStep1 -> SyncStep2 without bare Y.Text("codemirror")', async () => {
    vi.useFakeTimers()
    const sockets: FakeWebSocket[] = []

    const createSession = vi.fn(async (): Promise<CollabSessionPayload> => ({
      spaceId: 'sp-1',
      nodeId: 'nd-doc',
      ticket: 'tkt-page-1',
      expiresAt: new Date(Date.now() + 60_000).toISOString(),
      participants: 1,
      readOnly: false,
      wsPath: '/api/v1/spaces/sp-1/nodes/nd-doc/collab/ws?ticket=tkt-page-1',
    }))

    const provider = new KanriYjsProvider({
      spaceId: 'sp-1',
      nodeId: 'nd-doc',
      mode: 'page',
      allowOfflineCache: false,
      user: { accountId: 'acc-me', name: 'Me' },
      createSession,
      wsFactory: (url) => {
        const ws = new FakeWebSocket(url)
        sockets.push(ws)
        return ws as unknown as WebSocket
      },
    })

    // Cloud Docs mode must NOT eagerly register Y.Text("codemirror") and must reject .ytext access
    expect(primaryFieldForCollabMode('page')).toBe('blocks')
    expect(primaryFieldForCollabMode('canvas')).toBe('canvas')
    expect(primaryFieldForCollabMode('sheet')).toBe('sheets')
    expect(primaryFieldForCollabMode('code')).toBe('codemirror')
    expect(provider.mode).toBe('page')
    expect(provider.docField).toBe('blocks')
    expect(provider.getStatus().docField).toBe('blocks')
    expect(provider.getCodeText()).toBeNull()
    expect(provider.doc.share.has('blocks')).toBe(true)
    expect(provider.doc.share.has('pageMeta')).toBe(true)
    expect(provider.doc.share.has('codemirror')).toBe(false)
    expect(() => provider.ytext).toThrow(/codemirror|code/i)

    await vi.advanceTimersByTimeAsync(10)
    expect(createSession).toHaveBeenCalledWith('sp-1', 'nd-doc', { modality: 'page' })
    expect(sockets).toHaveLength(1)

    // Client initiates SyncStep1 on open
    sockets[0]!.triggerOpen()
    const syncStep1Frame = sockets[0]!.sent.find((frame): frame is Uint8Array => {
      if (!(frame instanceof Uint8Array)) return false
      const dec = decoding.createDecoder(frame)
      return decoding.readVarUint(dec) === 0 && decoding.readVarUint(dec) === syncProtocol.messageYjsSyncStep1
    })
    expect(syncStep1Frame).toBeDefined()

    // Authoritative server processes client SyncStep1 and replies with SyncStep2
    const serverDoc = new Y.Doc()
    serverDoc.transact(() => {
      serverDoc.getMap('pageMeta').set('frontmatter', '---\ntitle: Cloud Spec\n---\n')
      const frag = serverDoc.getXmlFragment('blocks')
      const h1 = new Y.XmlElement('heading')
      h1.setAttribute('level', '1')
      const h1Txt = new Y.XmlText()
      h1Txt.insert(0, 'Cloud Spec')
      h1.insert(0, [h1Txt])

      const p = new Y.XmlElement('paragraph')
      const pTxt = new Y.XmlText()
      pTxt.insert(0, 'Hello ')
      pTxt.insert(6, 'Kanri', { bold: {} })
      p.insert(0, [pTxt])

      const taskList = new Y.XmlElement('taskList')
      const taskItem = new Y.XmlElement('taskItem')
      taskItem.setAttribute('checked', 'true')
      const taskP = new Y.XmlElement('paragraph')
      const taskTxt = new Y.XmlText()
      taskTxt.insert(0, 'Ship multi-modal CRDT')
      taskP.insert(0, [taskTxt])
      taskItem.insert(0, [taskP])
      taskList.insert(0, [taskItem])

      frag.insert(0, [h1, p, taskList])
    })

    const reqDec = decoding.createDecoder(syncStep1Frame!)
    expect(decoding.readVarUint(reqDec)).toBe(0)
    const replyEnc = encoding.createEncoder()
    encoding.writeVarUint(replyEnc, 0)
    syncProtocol.readSyncMessage(reqDec, replyEnc, serverDoc, 'server-test')
    sockets[0]!.triggerMessage(encoding.toUint8Array(replyEnc))

    // SyncStep2 alone completes the server-authoritative sync handshake
    expect(provider.getStatus().synced).toBe(true)
    expect(provider.getPageFrontmatter()).toBe('---\ntitle: Cloud Spec\n---\n')
    const md = provider.getText()
    expect(md).toContain('title: Cloud Spec')
    expect(md).toContain('# Cloud Spec')
    expect(md).toContain('Hello **Kanri**')
    expect(md).toContain('- [x] Ship multi-modal CRDT')
    expect(provider.doc.share.has('codemirror')).toBe(false)

    // Server advertises SpaceACLEpoch via synced control frame; subsequent edits use MSG_EPOCH_SYNC (2)
    sockets[0]!.triggerMessage(
      JSON.stringify({ type: 'synced', readOnly: false, aclEpoch: 3, modality: 'page' }),
    )
    expect(provider.getStatus().aclEpoch).toBe(3)
    const beforeEditLen = sockets[0]!.sent.length
    provider.doc.transact(() => {
      const p2 = new Y.XmlElement('paragraph')
      const p2Txt = new Y.XmlText()
      p2Txt.insert(0, 'Second paragraph')
      p2.insert(0, [p2Txt])
      provider.blocks.insert(provider.blocks.length, [p2])
    })
    const editFrames = sockets[0]!.sent.slice(beforeEditLen).filter((f): f is Uint8Array => f instanceof Uint8Array)
    expect(editFrames.length).toBeGreaterThan(0)
    const editDec = decoding.createDecoder(editFrames[0]!)
    expect(decoding.readVarUint(editDec)).toBe(2) // MSG_EPOCH_SYNC
    expect(decoding.readVarUint(editDec)).toBe(3) // aclEpoch
    expect(decoding.readVarUint(editDec)).toBe(syncProtocol.messageYjsUpdate)

    // Server write_rejected advances aclEpoch and triggers SyncStep1 reconciliation
    const beforeRejectLen = sockets[0]!.sent.length
    sockets[0]!.triggerMessage(
      JSON.stringify({ type: 'write_rejected', aclEpoch: 4, reason: 'stale_acl_epoch' }),
    )
    expect(provider.getStatus().aclEpoch).toBe(4)
    const resyncFrame = sockets[0]!.sent.slice(beforeRejectLen).find((frame): frame is Uint8Array => {
      if (!(frame instanceof Uint8Array)) return false
      const dec = decoding.createDecoder(frame)
      return decoding.readVarUint(dec) === 0 && decoding.readVarUint(dec) === syncProtocol.messageYjsSyncStep1
    })
    expect(resyncFrame).toBeDefined()

    provider.destroy()
  })

  it('adopts server-authoritative modality and invokes checkpoint callbacks', async () => {
    vi.useFakeTimers()
    const sockets: FakeWebSocket[] = []
    const onCheckpointed = vi.fn()

    const createSession = vi.fn(async (): Promise<CollabSessionResponse> => ({
      spaceId: 'sp-1',
      nodeId: 'nd-auto',
      modality: 'page',
      docField: 'blocks',
      offlineCacheAllow: false,
      aclEpoch: 7,
      ticket: 'tkt-auto-1',
      expiresAt: new Date(Date.now() + 60_000).toISOString(),
      participants: 1,
      readOnly: false,
      wsPath: '/api/v1/spaces/sp-1/nodes/nd-auto/collab/ws?ticket=tkt-auto-1',
    }))

    // Caller requested "code", but backend room contract enforces "page" ("blocks")
    const provider = new KanriYjsProvider({
      spaceId: 'sp-1',
      nodeId: 'nd-auto',
      mode: 'code',
      allowOfflineCache: true,
      user: { accountId: 'acc-me', name: 'Me' },
      createSession,
      wsFactory: (url) => {
        const ws = new FakeWebSocket(url)
        sockets.push(ws)
        return ws as unknown as WebSocket
      },
      onCheckpointed,
    })

    await vi.advanceTimersByTimeAsync(10)
    expect(provider.mode).toBe('page')
    expect(provider.docField).toBe('blocks')
    expect(provider.getStatus().mode).toBe('page')
    expect(provider.getStatus().docField).toBe('blocks')
    expect(provider.getStatus().aclEpoch).toBe(7)
    expect(() => provider.ytext).toThrow(/codemirror|code/i)

    sockets[0]!.triggerOpen()
    sockets[0]!.triggerMessage(
      JSON.stringify({ type: 'checkpointed', versionNo: 5, revisionNo: 42, modality: 'page' }),
    )
    expect(onCheckpointed).toHaveBeenCalledWith(5, 42)
    provider.destroy()
  })

  it('isolates canvas and sheet modalities from Y.Text("codemirror")', async () => {
    vi.useFakeTimers()
    const makeSession = (nodeId: string, modality: 'canvas' | 'sheet') =>
      vi.fn(async (): Promise<CollabSessionPayload> => ({
        spaceId: 'sp-1',
        nodeId,
        ticket: `tkt-${modality}`,
        expiresAt: new Date(Date.now() + 60_000).toISOString(),
        participants: 1,
        readOnly: false,
        wsPath: `/api/v1/spaces/sp-1/nodes/${nodeId}/collab/ws?ticket=tkt-${modality}`,
      }))

    const canvasProvider = new KanriYjsProvider({
      spaceId: 'sp-1',
      nodeId: 'nd-board',
      mode: 'canvas',
      allowOfflineCache: false,
      user: { accountId: 'acc-me', name: 'Me' },
      createSession: makeSession('nd-board', 'canvas'),
      wsFactory: (url) => new FakeWebSocket(url) as unknown as WebSocket,
    })
    expect(canvasProvider.doc.share.has('canvas')).toBe(true)
    expect(canvasProvider.doc.share.has('codemirror')).toBe(false)
    expect(() => canvasProvider.ytext).toThrow(/codemirror|code/i)
    canvasProvider.canvas.set('elementsJson', JSON.stringify([{ id: 'rect-1' }]))
    expect(JSON.parse(canvasProvider.getText())).toEqual({ elementsJson: [{ id: 'rect-1' }] })
    expect(canvasProvider.doc.share.has('codemirror')).toBe(false)
    canvasProvider.destroy()

    const sheetProvider = new KanriYjsProvider({
      spaceId: 'sp-1',
      nodeId: 'nd-sheet',
      mode: 'sheet',
      allowOfflineCache: false,
      user: { accountId: 'acc-me', name: 'Me' },
      createSession: makeSession('nd-sheet', 'sheet'),
      wsFactory: (url) => new FakeWebSocket(url) as unknown as WebSocket,
    })
    expect(sheetProvider.doc.share.has('sheets')).toBe(true)
    expect(sheetProvider.doc.share.has('codemirror')).toBe(false)
    expect(() => sheetProvider.ytext).toThrow(/codemirror|code/i)
    sheetProvider.sheets.set('workbookJson', JSON.stringify({ id: 'wb-1' }))
    expect(JSON.parse(sheetProvider.getText())).toEqual({ workbookJson: { id: 'wb-1' } })
    expect(sheetProvider.doc.share.has('codemirror')).toBe(false)
    sheetProvider.destroy()
  })

  it('serializes Cloud Docs blocks, cleared ygo marks, tables, code blocks, wiki links, and pageMeta frontmatter deterministically', () => {
    const doc = new Y.Doc()
    const blocks = doc.getXmlFragment('blocks')
    const pageMeta = doc.getMap('pageMeta')

    doc.transact(() => {
      pageMeta.set('frontmatterRaw', '---\nowner: ops\n---')

      const p = new Y.XmlElement('paragraph')
      const txt = new Y.XmlText()
      txt.insert(0, 'Bold', { bold: {} })
      txt.insert(4, ' plain ', { bold: null, italic: null })
      txt.insert(11, 'link', { link: { href: 'https://kanri.local' } })
      const wiki = new Y.XmlElement('wikiLink')
      wiki.setAttribute('target', 'Runbook')
      wiki.setAttribute('alias', 'Ops Runbook')
      p.insert(0, [txt, wiki])

      const code = new Y.XmlElement('codeBlock')
      code.setAttribute('language', 'ts')
      const codeTxt = new Y.XmlText()
      codeTxt.insert(0, 'const ok = true')
      code.insert(0, [codeTxt])

      const table = new Y.XmlElement('table')
      const row1 = new Y.XmlElement('tableRow')
      const th = new Y.XmlElement('tableHeader')
      const thP = new Y.XmlElement('paragraph')
      const thT = new Y.XmlText()
      thT.insert(0, 'Key')
      thP.insert(0, [thT])
      th.insert(0, [thP])
      row1.insert(0, [th])
      const row2 = new Y.XmlElement('tableRow')
      const td = new Y.XmlElement('tableCell')
      const tdP = new Y.XmlElement('paragraph')
      const tdT = new Y.XmlText()
      tdT.insert(0, 'Val')
      tdP.insert(0, [tdT])
      td.insert(0, [tdP])
      row2.insert(0, [td])
      table.insert(0, [row1, row2])

      blocks.insert(0, [p, code, table])
    })

    const out = serializePageDocToMarkdown(blocks, pageMeta)
    expect(out).toContain('---\nowner: ops\n---\n')
    expect(out).toContain('**Bold** plain [link](https://kanri.local)[[Runbook|Ops Runbook]]')
    expect(out).toContain('```ts\nconst ok = true\n```')
    expect(out).toContain('| Key |\n| --- |\n| Val |')
    expect(doc.share.has('codemirror')).toBe(false)
    doc.destroy()
  })
})
