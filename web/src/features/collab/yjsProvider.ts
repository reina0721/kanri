import * as collabAPI from '@/lib/api/collab'
import type { CollabDocMode } from '@/lib/api/collab'
import { isForbiddenError, isUnauthorizedError } from '@/lib/api/errors'
import type { CollabSessionPayload } from '@/lib/api/types'
import { useSiteConfigStore } from '@/stores/siteConfig'
import * as decoding from 'lib0/decoding'
import * as encoding from 'lib0/encoding'
import { IndexeddbPersistence } from 'y-indexeddb'
import * as awarenessProtocol from 'y-protocols/awareness'
import * as syncProtocol from 'y-protocols/sync'
import * as Y from 'yjs'

const MSG_SYNC = 0
const MSG_AWARENESS = 1
const REMOTE_ORIGIN = 'kanri-yjs-remote'
const BROADCAST_ORIGIN = 'kanri-yjs-broadcast'
const COLLAB_YTEXT_FIELD = 'codemirror'
const COLLAB_BLOCKS_FIELD = 'blocks'
const COLLAB_PAGE_META_FIELD = 'pageMeta'
const COLLAB_ANNOTATIONS_FIELD = 'annotations'
const COLLAB_CANVAS_FIELD = 'canvas'
const COLLAB_SHEETS_FIELD = 'sheets'

const activeOfflineDbNames = new Set<string>()

/**
 * Purges all local IndexedDB offline Yjs caches created during this session.
 * Must be invoked on logout, session revocation, or DLP sensitivity escalation.
 */
export async function clearAllCollabOfflineCaches(): Promise<void> {
  if (typeof indexedDB === 'undefined') return
  const names = Array.from(activeOfflineDbNames)
  activeOfflineDbNames.clear()
  await Promise.all(
    names.map(
      (name) =>
        new Promise<void>((resolve) => {
          try {
            const req = indexedDB.deleteDatabase(name)
            req.onsuccess = () => resolve()
            req.onerror = () => resolve()
            req.onblocked = () => resolve()
          } catch {
            resolve()
          }
        }),
    ),
  )
}

export type CollabConnectionStatus =
  | 'connecting'
  | 'connected'
  | 'reconnecting'
  | 'disconnected'

export interface CollabViewportHint {
  scrollTopRatio?: number
  headingId?: string
  blockIndex?: number
}

export interface CollabPeerState {
  clientId: number
  accountId?: string
  name: string
  color: string
  colorLight?: string
  avatar?: string
  viewport?: CollabViewportHint
}

export interface CollabStatusSnapshot {
  status: CollabConnectionStatus
  synced: boolean
  readOnly: boolean
  revoked: boolean
  mode: CollabDocMode
  error: string | null
  followingClientId: number | null
}

const PEER_COLORS = [
  { color: '#2563eb', light: 'rgba(37, 99, 235, 0.22)' },
  { color: '#059669', light: 'rgba(5, 150, 105, 0.22)' },
  { color: '#7c3aed', light: 'rgba(124, 58, 237, 0.22)' },
  { color: '#db2777', light: 'rgba(219, 39, 119, 0.22)' },
  { color: '#d97706', light: 'rgba(217, 119, 6, 0.22)' },
  { color: '#0891b2', light: 'rgba(8, 145, 178, 0.22)' },
  { color: '#dc2626', light: 'rgba(220, 38, 38, 0.22)' },
  { color: '#4f46e5', light: 'rgba(79, 70, 229, 0.22)' },
] as const

export function pickCollabUserColor(seed: string): { color: string; light: string } {
  let hash = 0
  for (let i = 0; i < seed.length; i += 1) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0
  }
  return PEER_COLORS[hash % PEER_COLORS.length]!
}

export interface KanriYjsProviderOptions {
  spaceId: string
  nodeId: string
  mode?: CollabDocMode
  allowOfflineCache?: boolean
  user: {
    accountId?: string
    name: string
    avatar?: string
    color?: string
  }
  initialBackoffMs?: number
  maxBackoffMs?: number
  createSession?: (
    spaceId: string,
    nodeId: string,
    options?: { mode?: CollabDocMode },
  ) => Promise<CollabSessionPayload>
  wsFactory?: (url: string) => WebSocket
  onViewportFollow?: (viewport: CollabViewportHint, peer: CollabPeerState) => void
  onExternalVersion?: (versionNo: number) => void
}

export class KanriYjsProvider {
  readonly spaceId: string
  readonly nodeId: string
  readonly mode: CollabDocMode
  readonly doc: Y.Doc
  readonly blocks: Y.XmlFragment
  readonly pageMeta: Y.Map<unknown>
  readonly annotations: Y.Map<unknown>
  readonly canvas: Y.Map<unknown>
  readonly sheets: Y.Map<unknown>
  readonly ytext: Y.Text
  readonly awareness: awarenessProtocol.Awareness
  readonly undoManager: Y.UndoManager
  readonly user: {
    accountId?: string
    name: string
    avatar?: string
    color: string
    colorLight: string
  }

  private ws: WebSocket | null = null
  private idbPersistence: IndexeddbPersistence | null = null
  private bc: BroadcastChannel | null = null
  private destroyed = false
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null
  private backoffMs: number
  private readonly initialBackoffMs: number
  private readonly maxBackoffMs: number
  private readonly createSessionFn: (
    spaceId: string,
    nodeId: string,
    options?: { mode?: CollabDocMode },
  ) => Promise<CollabSessionPayload>
  private readonly wsFactory: (url: string) => WebSocket
  private readonly onViewportFollow?: (viewport: CollabViewportHint, peer: CollabPeerState) => void
  private readonly onExternalVersion?: (versionNo: number) => void

  private statusState: CollabStatusSnapshot

  private readonly statusListeners = new Set<(snap: CollabStatusSnapshot) => void>()
  private readonly peerListeners = new Set<(peers: CollabPeerState[]) => void>()
  private lastPeersSignature = ''

  constructor(options: KanriYjsProviderOptions) {
    this.spaceId = options.spaceId
    this.nodeId = options.nodeId
    this.mode = options.mode ?? 'page'
    this.initialBackoffMs = options.initialBackoffMs ?? 1000
    this.maxBackoffMs = options.maxBackoffMs ?? 30_000
    this.backoffMs = this.initialBackoffMs
    this.createSessionFn = options.createSession ?? collabAPI.createCollabSession
    this.wsFactory = options.wsFactory ?? ((url) => new WebSocket(url))
    this.onViewportFollow = options.onViewportFollow
    this.onExternalVersion = options.onExternalVersion

    this.statusState = {
      status: 'connecting',
      synced: false,
      readOnly: false,
      revoked: false,
      mode: this.mode,
      error: null,
      followingClientId: null,
    }

    this.doc = new Y.Doc()
    this.blocks = this.doc.getXmlFragment(COLLAB_BLOCKS_FIELD)
    this.pageMeta = this.doc.getMap(COLLAB_PAGE_META_FIELD)
    this.annotations = this.doc.getMap(COLLAB_ANNOTATIONS_FIELD)
    this.canvas = this.doc.getMap(COLLAB_CANVAS_FIELD)
    this.sheets = this.doc.getMap(COLLAB_SHEETS_FIELD)
    this.ytext = this.doc.getText(COLLAB_YTEXT_FIELD)
    this.awareness = new awarenessProtocol.Awareness(this.doc)

    const undoRoot =
      this.mode === 'code'
        ? this.ytext
        : this.mode === 'canvas'
          ? this.canvas
          : this.mode === 'sheet'
            ? this.sheets
            : this.blocks
    this.undoManager = new Y.UndoManager(undoRoot)

    const palette = pickCollabUserColor(options.user.accountId || options.user.name || 'user')
    this.user = {
      accountId: options.user.accountId,
      name: options.user.name,
      avatar: options.user.avatar,
      color: options.user.color || palette.color,
      colorLight: palette.light,
    }
    this.awareness.setLocalStateField('user', this.user)

    // DLP-gated offline persistence: only cache to IndexedDB when permitted by space/document policy.
    if (options.allowOfflineCache !== false && typeof indexedDB !== 'undefined') {
      const dbName = `kanri-collab:${this.spaceId}:${this.nodeId}:${this.mode}`
      try {
        this.idbPersistence = new IndexeddbPersistence(dbName, this.doc)
        activeOfflineDbNames.add(dbName)
      } catch {
        this.idbPersistence = null
      }
    }

    // Same-browser multi-tab instant CRDT fanout via BroadcastChannel.
    if (typeof BroadcastChannel !== 'undefined') {
      try {
        const ch = new BroadcastChannel(`kanri-collab:${this.spaceId}:${this.nodeId}`)
        ch.onmessage = (ev: MessageEvent) => {
          if (this.destroyed) return
          const msg = ev.data as { kind?: string; payload?: Uint8Array } | null
          if (!msg || !(msg.payload instanceof Uint8Array)) return
          if (msg.kind === 'update') {
            Y.applyUpdate(this.doc, msg.payload, BROADCAST_ORIGIN)
          } else if (msg.kind === 'awareness') {
            awarenessProtocol.applyAwarenessUpdate(this.awareness, msg.payload, BROADCAST_ORIGIN)
          }
        }
        this.bc = ch
      } catch {
        this.bc = null
      }
    }

    this.doc.on('update', this.handleDocUpdate)
    this.awareness.on('update', this.handleAwarenessUpdate)

    void this.connect()
  }

  getStatus(): CollabStatusSnapshot {
    return { ...this.statusState }
  }

  getText(): string {
    return this.ytext.toString()
  }

  setViewport(viewport: CollabViewportHint): void {
    if (this.destroyed) return
    this.awareness.setLocalStateField('viewport', viewport)
  }

  followPeer(clientId: number | null): void {
    if (this.destroyed) return
    const next = clientId === this.doc.clientID ? null : clientId
    this.updateStatus({ followingClientId: next })
    if (next !== null) {
      const peer = this.getPeers().find((p) => p.clientId === next)
      if (peer?.viewport) {
        this.onViewportFollow?.(peer.viewport, peer)
      }
    }
  }

  getPeers(): CollabPeerState[] {
    const states = this.awareness.getStates()
    const peers: CollabPeerState[] = []
    states.forEach((state, clientId) => {
      const u = state?.user as
        | { accountId?: string; name?: string; color?: string; colorLight?: string; avatar?: string }
        | undefined
      if (!u || !u.name) return
      const viewport = state?.viewport as CollabViewportHint | undefined
      peers.push({
        clientId,
        accountId: u.accountId,
        name: u.name,
        color: u.color || '#2563eb',
        colorLight: u.colorLight,
        avatar: u.avatar,
        viewport,
      })
    })
    return peers
  }

  subscribeStatus(listener: (snap: CollabStatusSnapshot) => void): () => void {
    this.statusListeners.add(listener)
    listener(this.getStatus())
    return () => {
      this.statusListeners.delete(listener)
    }
  }

  subscribePeers(listener: (peers: CollabPeerState[]) => void): () => void {
    this.peerListeners.add(listener)
    listener(this.getPeers())
    return () => {
      this.peerListeners.delete(listener)
    }
  }

  /**
   * Retained for interface compatibility; the backend Y.Doc is authoritative
   * and client-authored raw snapshot frames are intentionally never emitted.
   */
  sendSnapshotNow(): void {
    // No-op: server materializes authoritative Y.Doc state directly.
  }

  destroy(): void {
    if (this.destroyed) return
    this.destroyed = true

    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer)
      this.reconnectTimer = null
    }

    try {
      awarenessProtocol.removeAwarenessStates(this.awareness, [this.doc.clientID], 'local')
    } catch {
      // ignore
    }

    this.doc.off('update', this.handleDocUpdate)
    this.awareness.off('update', this.handleAwarenessUpdate)

    if (this.bc) {
      try {
        this.bc.close()
      } catch {
        // ignore
      }
      this.bc = null
    }

    if (this.idbPersistence) {
      try {
        void this.idbPersistence.destroy()
      } catch {
        // ignore
      }
      this.idbPersistence = null
    }

    this.cleanupWs()
    this.updateStatus({ status: 'disconnected', synced: false, followingClientId: null })

    this.statusListeners.clear()
    this.peerListeners.clear()
    this.undoManager.destroy()
    this.awareness.destroy()
    this.doc.destroy()
  }

  private updateStatus(patch: Partial<CollabStatusSnapshot>) {
    this.statusState = { ...this.statusState, ...patch }
    const snapshot = this.getStatus()
    for (const listener of Array.from(this.statusListeners)) {
      try {
        listener(snapshot)
      } catch {
        // isolate listener error
      }
    }
  }

  private emitPeers() {
    const peers = this.getPeers()
    if (this.statusState.followingClientId !== null) {
      const followed = peers.find((p) => p.clientId === this.statusState.followingClientId)
      if (!followed) {
        this.updateStatus({ followingClientId: null })
      } else if (followed.viewport) {
        this.onViewportFollow?.(followed.viewport, followed)
      }
    }
    const signature = peers
      .map(
        (p) =>
          `${p.clientId}:${p.accountId ?? ''}:${p.name}:${p.color}:${p.avatar ?? ''}:${p.viewport?.headingId ?? ''}:${p.viewport?.scrollTopRatio ?? ''}`,
      )
      .sort()
      .join('|')
    if (signature === this.lastPeersSignature) return
    this.lastPeersSignature = signature
    for (const listener of Array.from(this.peerListeners)) {
      try {
        listener(peers)
      } catch {
        // isolate listener error
      }
    }
  }

  private cleanupWs() {
    if (!this.ws) return
    try {
      this.ws.onopen = null
      this.ws.onmessage = null
      this.ws.onerror = null
      this.ws.onclose = null
      this.ws.close()
    } catch {
      // ignore
    }
    this.ws = null
  }

  private scheduleReconnect() {
    if (this.destroyed || this.statusState.revoked) return
    if (this.reconnectTimer !== null) return
    this.updateStatus({ status: 'reconnecting', synced: false })
    const jitter = Math.round(Math.random() * 400)
    const delay = Math.min(this.maxBackoffMs, this.backoffMs) + jitter
    this.backoffMs = Math.min(this.maxBackoffMs, this.backoffMs * 2)
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null
      void this.connect()
    }, delay)
  }

  private handleDocUpdate = (update: Uint8Array, origin: unknown) => {
    if (this.destroyed || origin === REMOTE_ORIGIN) return
    if (origin !== BROADCAST_ORIGIN && this.bc) {
      try {
        this.bc.postMessage({ kind: 'update', payload: update })
      } catch {
        // ignore cross-tab broadcast failure
      }
    }
    if (!this.ws || this.ws.readyState !== 1 || this.statusState.readOnly) return
    const encoder = encoding.createEncoder()
    encoding.writeVarUint(encoder, MSG_SYNC)
    syncProtocol.writeUpdate(encoder, update)
    try {
      this.ws.send(encoding.toUint8Array(encoder))
    } catch {
      // ignore send errors on closing socket
    }
  }

  private handleAwarenessUpdate = (
    changes: { added: number[]; updated: number[]; removed: number[] },
    origin: unknown,
  ) => {
    this.emitPeers()
    if (this.destroyed || origin === REMOTE_ORIGIN) return
    const changedClients = [...changes.added, ...changes.updated, ...changes.removed]
    if (changedClients.length === 0) return
    const encodedAwareness = awarenessProtocol.encodeAwarenessUpdate(this.awareness, changedClients)
    if (origin !== BROADCAST_ORIGIN && this.bc) {
      try {
        this.bc.postMessage({ kind: 'awareness', payload: encodedAwareness })
      } catch {
        // ignore
      }
    }
    if (!this.ws || this.ws.readyState !== 1) return
    const encoder = encoding.createEncoder()
    encoding.writeVarUint(encoder, MSG_AWARENESS)
    encoding.writeVarUint8Array(encoder, encodedAwareness)
    try {
      this.ws.send(encoding.toUint8Array(encoder))
    } catch {
      // ignore
    }
  }

  private handleBinaryFrame(bytes: Uint8Array) {
    if (this.destroyed || bytes.byteLength === 0) return
    try {
      const decoder = decoding.createDecoder(bytes)
      const msgType = decoding.readVarUint(decoder)
      if (msgType === MSG_SYNC) {
        const reply = encoding.createEncoder()
        encoding.writeVarUint(reply, MSG_SYNC)
        syncProtocol.readSyncMessage(decoder, reply, this.doc, REMOTE_ORIGIN)
        if (encoding.length(reply) > 1 && this.ws && this.ws.readyState === 1 && !this.statusState.readOnly) {
          this.ws.send(encoding.toUint8Array(reply))
        }
      } else if (msgType === MSG_AWARENESS) {
        const update = decoding.readVarUint8Array(decoder)
        awarenessProtocol.applyAwarenessUpdate(this.awareness, update, REMOTE_ORIGIN)
      }
    } catch {
      // Ignore malformed frame so one bad message never crashes the editor
    }
  }

  private handleTextFrame(text: string) {
    if (this.destroyed || !text) return
    try {
      const parsed = JSON.parse(text) as {
        type?: string
        readOnly?: boolean
        reason?: string
        versionNo?: number
      }
      if (parsed?.type === 'synced') {
        this.updateStatus({ synced: true, error: null })
      } else if (parsed?.type === 'acl_updated') {
        this.updateStatus({ readOnly: Boolean(parsed.readOnly) })
      } else if (parsed?.type === 'acl_revoked') {
        this.updateStatus({
          status: 'disconnected',
          synced: false,
          readOnly: true,
          revoked: true,
          error: parsed.reason || 'Access revoked',
        })
        this.cleanupWs()
      } else if (parsed?.type === 'external_update' && typeof parsed.versionNo === 'number') {
        this.onExternalVersion?.(parsed.versionNo)
      }
    } catch {
      // ignore non-JSON control frames
    }
  }

  private async connect() {
    if (this.destroyed || this.statusState.revoked) return
    this.cleanupWs()
    this.updateStatus({
      status: this.statusState.status === 'reconnecting' ? 'reconnecting' : 'connecting',
      error: null,
    })

    let session: CollabSessionPayload
    try {
      session = await this.createSessionFn(this.spaceId, this.nodeId, { mode: this.mode })
    } catch (err) {
      if (this.destroyed) return
      const msg = err instanceof Error ? err.message : 'Failed to start collaboration session'
      if (isForbiddenError(err) || isUnauthorizedError(err)) {
        this.updateStatus({
          status: 'disconnected',
          synced: false,
          readOnly: true,
          revoked: true,
          error: msg,
        })
        return
      }
      this.updateStatus({ error: msg })
      this.scheduleReconnect()
      return
    }
    if (this.destroyed) return

    this.updateStatus({ readOnly: Boolean(session.readOnly) })
    const baseOverride = useSiteConfigStore.getState().config.portal.realtimeBaseUrl
    const wsPath =
      session.wsPath ||
      `/api/v1/spaces/${encodeURIComponent(this.spaceId)}/nodes/${encodeURIComponent(this.nodeId)}/collab/ws?ticket=${encodeURIComponent(session.ticket)}`
    const url = collabAPI.buildCollabWsUrl(wsPath, baseOverride)

    let ws: WebSocket
    try {
      ws = this.wsFactory(url)
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'WebSocket connection failed'
      this.updateStatus({ error: msg })
      this.scheduleReconnect()
      return
    }

    this.ws = ws
    ws.binaryType = 'arraybuffer'

    ws.onopen = () => {
      if (this.destroyed || this.ws !== ws) return
      this.backoffMs = this.initialBackoffMs
      this.updateStatus({ status: 'connected', error: null })

      const syncEnc = encoding.createEncoder()
      encoding.writeVarUint(syncEnc, MSG_SYNC)
      syncProtocol.writeSyncStep1(syncEnc, this.doc)
      try {
        ws.send(encoding.toUint8Array(syncEnc))
      } catch {
        // ignore
      }

      if (this.awareness.getLocalState() !== null) {
        const awareEnc = encoding.createEncoder()
        encoding.writeVarUint(awareEnc, MSG_AWARENESS)
        encoding.writeVarUint8Array(
          awareEnc,
          awarenessProtocol.encodeAwarenessUpdate(this.awareness, [this.doc.clientID]),
        )
        try {
          ws.send(encoding.toUint8Array(awareEnc))
        } catch {
          // ignore
        }
      }
    }

    ws.onmessage = (event) => {
      if (this.destroyed || this.ws !== ws) return
      const payload = event.data
      if (typeof payload === 'string') {
        this.handleTextFrame(payload)
      } else if (payload instanceof ArrayBuffer) {
        this.handleBinaryFrame(new Uint8Array(payload))
      } else if (ArrayBuffer.isView(payload)) {
        this.handleBinaryFrame(
          new Uint8Array(payload.buffer, payload.byteOffset, payload.byteLength),
        )
      } else if (typeof Blob !== 'undefined' && payload instanceof Blob) {
        void payload.arrayBuffer().then((buf) => {
          if (!this.destroyed && this.ws === ws) {
            this.handleBinaryFrame(new Uint8Array(buf))
          }
        })
      }
    }

    ws.onerror = () => {
      // onclose will trigger backoff reconnect unless revoked
    }

    ws.onclose = (ev?: CloseEvent) => {
      if (this.destroyed || this.ws !== ws) return
      this.ws = null
      if (ev?.code === 4403 || this.statusState.revoked) {
        this.updateStatus({
          status: 'disconnected',
          synced: false,
          readOnly: true,
          revoked: true,
          error: ev?.reason || this.statusState.error || 'Access revoked',
        })
        return
      }
      this.scheduleReconnect()
    }
  }
}

export { KanriYjsProvider as KanriCollabSession }
