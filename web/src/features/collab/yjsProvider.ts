import * as collabAPI from '@/lib/api/collab'
import type { CollabDocMode } from '@/lib/api/collab'
import { isForbiddenError, isUnauthorizedError } from '@/lib/api/errors'
import type { CollabSessionPayload } from '@kanri/contracts-sdk'
import { useSiteConfigStore } from '@/stores/siteConfig'
import * as decoding from 'lib0/decoding'
import * as encoding from 'lib0/encoding'
import { IndexeddbPersistence } from 'y-indexeddb'
import * as awarenessProtocol from 'y-protocols/awareness'
import * as syncProtocol from 'y-protocols/sync'
import * as Y from 'yjs'
import {
  COLLAB_FIELD_ANNOTATIONS,
  COLLAB_FIELD_BLOCKS,
  COLLAB_FIELD_CANVAS,
  COLLAB_FIELD_CODEMIRROR,
  COLLAB_FIELD_PAGE_META,
  COLLAB_FIELD_SHEETS,
  isCollabDocMode,
  primaryFieldForCollabMode,
  readPageFrontmatter,
  serializePageDocToMarkdown,
  serializeYMapToJson,
  type CollabPrimaryField,
} from './docSerializer'

export {
  COLLAB_FIELD_ANNOTATIONS,
  COLLAB_FIELD_BLOCKS,
  COLLAB_FIELD_CANVAS,
  COLLAB_FIELD_CODEMIRROR,
  COLLAB_FIELD_PAGE_META,
  COLLAB_FIELD_SHEETS,
  primaryFieldForCollabMode,
  type CollabPrimaryField,
}

const MSG_SYNC = 0
const MSG_AWARENESS = 1
// SpaceACLEpoch-fenced Yjs sync frame: [varUint(2), varUint(aclEpoch), syncType, payload...].
const MSG_EPOCH_SYNC = 2

const REMOTE_ORIGIN = 'kanri-yjs-remote'
const BROADCAST_ORIGIN = 'kanri-yjs-broadcast'

const activeOfflineDbNames = new Set<string>()

function deleteOfflineDb(name: string): Promise<void> {
  activeOfflineDbNames.delete(name)
  if (typeof indexedDB === 'undefined') return Promise.resolve()
  return new Promise<void>((resolve) => {
    try {
      const req = indexedDB.deleteDatabase(name)
      req.onsuccess = () => resolve()
      req.onerror = () => resolve()
      req.onblocked = () => resolve()
    } catch {
      resolve()
    }
  })
}

/**
 * Purges all local IndexedDB offline Yjs caches created during this session.
 * Must be invoked on logout, session revocation, or DLP sensitivity escalation.
 */
export async function clearAllCollabOfflineCaches(): Promise<void> {
  if (typeof indexedDB === 'undefined') return
  const names = Array.from(activeOfflineDbNames)
  activeOfflineDbNames.clear()
  await Promise.all(names.map((name) => deleteOfflineDb(name)))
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
  docField: CollabPrimaryField
  aclEpoch: number
  error: string | null
  followingClientId: number | null
}

/**
 * Extended session payload carrying optional server-authoritative fields from
 * domains/collab/engine while staying structurally compatible with CollabSessionPayload.
 */
export type CollabSessionResponse = CollabSessionPayload & {
  modality?: CollabDocMode
  docField?: string
  offlineCacheAllow?: boolean
  baseVersionNo?: number
  aclEpoch?: number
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
    options?: { modality?: CollabDocMode; mode?: CollabDocMode },
  ) => Promise<CollabSessionResponse>
  wsFactory?: (url: string) => WebSocket
  onViewportFollow?: (viewport: CollabViewportHint, peer: CollabPeerState) => void
  onExternalVersion?: (versionNo: number) => void
  onCheckpointed?: (versionNo: number, revisionNo?: number) => void
}

export class KanriYjsProvider {
  readonly spaceId: string
  readonly nodeId: string
  readonly doc: Y.Doc
  readonly awareness: awarenessProtocol.Awareness
  readonly user: {
    accountId?: string
    name: string
    avatar?: string
    color: string
    colorLight: string
  }

  private _mode: CollabDocMode
  private _docField: CollabPrimaryField
  private _blocks: Y.XmlFragment | null = null
  private _pageMeta: Y.Map<unknown> | null = null
  private _annotations: Y.Map<unknown> | null = null
  private _canvas: Y.Map<unknown> | null = null
  private _sheets: Y.Map<unknown> | null = null
  private _ytext: Y.Text | null = null
  private _undoManager: Y.UndoManager

  private ws: WebSocket | null = null
  private idbPersistence: IndexeddbPersistence | null = null
  private offlineDbName: string | null = null
  private offlineCacheForbidden = false
  private readonly allowOfflineCacheOption: boolean
  private bc: BroadcastChannel | null = null
  private destroyed = false
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null
  private backoffMs: number
  private readonly initialBackoffMs: number
  private readonly maxBackoffMs: number
  private readonly createSessionFn: (
    spaceId: string,
    nodeId: string,
    options?: { modality?: CollabDocMode; mode?: CollabDocMode },
  ) => Promise<CollabSessionResponse>
  private readonly wsFactory: (url: string) => WebSocket
  private readonly onViewportFollow?: (viewport: CollabViewportHint, peer: CollabPeerState) => void
  private readonly onExternalVersion?: (versionNo: number) => void
  private readonly onCheckpointed?: (versionNo: number, revisionNo?: number) => void

  private statusState: CollabStatusSnapshot

  private readonly statusListeners = new Set<(snap: CollabStatusSnapshot) => void>()
  private readonly peerListeners = new Set<(peers: CollabPeerState[]) => void>()
  private lastPeersSignature = ''

  constructor(options: KanriYjsProviderOptions) {
    this.spaceId = options.spaceId
    this.nodeId = options.nodeId
    this._mode = options.mode ?? 'page'
    this._docField = primaryFieldForCollabMode(this._mode)
    this.allowOfflineCacheOption = options.allowOfflineCache !== false
    this.initialBackoffMs = options.initialBackoffMs ?? 1000
    this.maxBackoffMs = options.maxBackoffMs ?? 30_000
    this.backoffMs = this.initialBackoffMs
    this.createSessionFn = options.createSession ?? collabAPI.createCollabSession
    this.wsFactory = options.wsFactory ?? ((url) => new WebSocket(url))
    this.onViewportFollow = options.onViewportFollow
    this.onExternalVersion = options.onExternalVersion
    this.onCheckpointed = options.onCheckpointed

    this.statusState = {
      status: 'connecting',
      synced: false,
      readOnly: false,
      revoked: false,
      mode: this._mode,
      docField: this._docField,
      aclEpoch: 0,
      error: null,
      followingClientId: null,
    }

    this.doc = new Y.Doc()
    this.awareness = new awarenessProtocol.Awareness(this.doc)
    this._undoManager = this.initModeRoots(this._mode)

    const palette = pickCollabUserColor(options.user.accountId || options.user.name || 'user')
    this.user = {
      accountId: options.user.accountId,
      name: options.user.name,
      avatar: options.user.avatar,
      color: options.user.color || palette.color,
      colorLight: palette.light,
    }
    this.awareness.setLocalStateField('user', this.user)

    this.openBroadcastChannel()

    this.doc.on('update', this.handleDocUpdate)
    this.awareness.on('update', this.handleAwarenessUpdate)

    void this.connect()
  }

  get mode(): CollabDocMode {
    return this._mode
  }

  get docField(): CollabPrimaryField {
    return this._docField
  }

  get undoManager(): Y.UndoManager {
    return this._undoManager
  }

  get blocks(): Y.XmlFragment {
    if (!this._blocks) {
      this._blocks = this.doc.getXmlFragment(COLLAB_FIELD_BLOCKS)
    }
    return this._blocks
  }

  get pageMeta(): Y.Map<unknown> {
    if (!this._pageMeta) {
      this._pageMeta = this.doc.getMap(COLLAB_FIELD_PAGE_META)
    }
    return this._pageMeta
  }

  get annotations(): Y.Map<unknown> {
    if (!this._annotations) {
      this._annotations = this.doc.getMap(COLLAB_FIELD_ANNOTATIONS)
    }
    return this._annotations
  }

  get canvas(): Y.Map<unknown> {
    if (!this._canvas) {
      this._canvas = this.doc.getMap(COLLAB_FIELD_CANVAS)
    }
    return this._canvas
  }

  get sheets(): Y.Map<unknown> {
    if (!this._sheets) {
      this._sheets = this.doc.getMap(COLLAB_FIELD_SHEETS)
    }
    return this._sheets
  }

  /**
   * Returns the explicit Y.Text("codemirror") root in "code" mode.
   * Throws in non-code modalities ("page", "canvas", "sheet") so Cloud Docs
   * and structured editors cannot silently bind to bare Y.Text("codemirror").
   */
  get ytext(): Y.Text {
    if (this._mode !== 'code') {
      throw new Error(
        `KanriYjsProvider.ytext ("${COLLAB_FIELD_CODEMIRROR}") is only available in "code" mode; current mode is "${this._mode}" (primary field: "${this._docField}").`,
      )
    }
    if (!this._ytext) {
      this._ytext = this.doc.getText(COLLAB_FIELD_CODEMIRROR)
    }
    return this._ytext
  }

  /**
   * Safe nullable accessor for Y.Text("codemirror") that returns null outside "code" mode
   * without mutating Y.Doc shared roots.
   */
  getCodeText(): Y.Text | null {
    return this._mode === 'code' ? this.ytext : null
  }

  /**
   * Reads optional YAML frontmatter from Y.Map("pageMeta") in Cloud Docs ("page") mode.
   */
  getPageFrontmatter(): string {
    if (this._mode !== 'page') return ''
    return readPageFrontmatter(this.pageMeta)
  }

  getStatus(): CollabStatusSnapshot {
    return { ...this.statusState }
  }

  /**
   * Returns a deterministic textual projection of the active modality's CRDT root:
   * - "code": Y.Text("codemirror")
   * - "page": YAML frontmatter from Y.Map("pageMeta") + Markdown from Y.XmlFragment("blocks")
   * - "canvas": JSON projection of Y.Map("canvas")
   * - "sheet": JSON projection of Y.Map("sheets")
   */
  getText(): string {
    switch (this._mode) {
      case 'code':
        return this.ytext.toString()
      case 'page':
        return serializePageDocToMarkdown(this.blocks, this.pageMeta)
      case 'canvas':
        return serializeYMapToJson(this.canvas)
      case 'sheet':
        return serializeYMapToJson(this.sheets)
    }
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

    this.closeBroadcastChannel()
    this.destroyOfflinePersistence()
    this.cleanupWs()
    this.updateStatus({ status: 'disconnected', synced: false, followingClientId: null })

    this.statusListeners.clear()
    this.peerListeners.clear()
    this._undoManager.destroy()
    this.awareness.destroy()
    this.doc.destroy()
  }

  private initModeRoots(mode: CollabDocMode): Y.UndoManager {
    switch (mode) {
      case 'code': {
        this._ytext = this.doc.getText(COLLAB_FIELD_CODEMIRROR)
        return new Y.UndoManager(this._ytext)
      }
      case 'canvas': {
        this._canvas = this.doc.getMap(COLLAB_FIELD_CANVAS)
        return new Y.UndoManager(this._canvas)
      }
      case 'sheet': {
        this._sheets = this.doc.getMap(COLLAB_FIELD_SHEETS)
        return new Y.UndoManager(this._sheets)
      }
      case 'page': {
        this._blocks = this.doc.getXmlFragment(COLLAB_FIELD_BLOCKS)
        this._pageMeta = this.doc.getMap(COLLAB_FIELD_PAGE_META)
        this._annotations = this.doc.getMap(COLLAB_FIELD_ANNOTATIONS)
        return new Y.UndoManager(this._blocks)
      }
    }
  }

  private adoptServerMode(nextMode: CollabDocMode) {
    if (this.destroyed || nextMode === this._mode) return
    this._mode = nextMode
    this._docField = primaryFieldForCollabMode(nextMode)
    this._undoManager.destroy()
    this._undoManager = this.initModeRoots(nextMode)
    this.openBroadcastChannel()
    this.updateStatus({ mode: this._mode, docField: this._docField })
  }

  private openBroadcastChannel() {
    this.closeBroadcastChannel()
    if (this.destroyed || typeof BroadcastChannel === 'undefined') return
    try {
      const ch = new BroadcastChannel(`kanri-collab:${this.spaceId}:${this.nodeId}:${this._mode}`)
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

  private closeBroadcastChannel() {
    if (!this.bc) return
    try {
      this.bc.close()
    } catch {
      // ignore
    }
    this.bc = null
  }

  private ensureOfflinePersistence() {
    if (
      this.destroyed ||
      !this.allowOfflineCacheOption ||
      this.offlineCacheForbidden ||
      this.idbPersistence ||
      typeof indexedDB === 'undefined'
    ) {
      return
    }
    const dbName = `kanri-collab:${this.spaceId}:${this.nodeId}:${this._mode}`
    try {
      this.idbPersistence = new IndexeddbPersistence(dbName, this.doc)
      this.offlineDbName = dbName
      activeOfflineDbNames.add(dbName)
    } catch {
      this.idbPersistence = null
      this.offlineDbName = null
    }
  }

  private destroyOfflinePersistence() {
    if (!this.idbPersistence) return
    try {
      void this.idbPersistence.destroy()
    } catch {
      // ignore
    }
    this.idbPersistence = null
  }

  private async disableAndPurgeOfflineCache(): Promise<void> {
    this.offlineCacheForbidden = true
    const dbName =
      this.offlineDbName ?? `kanri-collab:${this.spaceId}:${this.nodeId}:${this._mode}`
    this.offlineDbName = null
    this.destroyOfflinePersistence()
    await deleteOfflineDb(dbName)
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

  private sendSyncStep1(ws: WebSocket | null) {
    if (!ws || ws.readyState !== 1) return
    const syncEnc = encoding.createEncoder()
    encoding.writeVarUint(syncEnc, MSG_SYNC)
    syncProtocol.writeSyncStep1(syncEnc, this.doc)
    try {
      ws.send(encoding.toUint8Array(syncEnc))
    } catch {
      // ignore send errors on closing socket
    }
  }

  private encodeWritePrefix(encoder: encoding.Encoder) {
    if (this.statusState.aclEpoch > 0) {
      encoding.writeVarUint(encoder, MSG_EPOCH_SYNC)
      encoding.writeVarUint(encoder, this.statusState.aclEpoch)
    } else {
      encoding.writeVarUint(encoder, MSG_SYNC)
    }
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
    this.encodeWritePrefix(encoder)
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
      if (msgType === MSG_SYNC || msgType === MSG_EPOCH_SYNC) {
        if (msgType === MSG_EPOCH_SYNC) {
          const frameEpoch = decoding.readVarUint(decoder)
          if (frameEpoch > this.statusState.aclEpoch) {
            this.updateStatus({ aclEpoch: frameEpoch })
          }
        }
        const reply = encoding.createEncoder()
        this.encodeWritePrefix(reply)
        const headerLen = encoding.length(reply)
        const syncMessageType = syncProtocol.readSyncMessage(
          decoder,
          reply,
          this.doc,
          REMOTE_ORIGIN,
        )
        if (
          syncMessageType === syncProtocol.messageYjsSyncStep2 &&
          !this.statusState.synced
        ) {
          this.updateStatus({ synced: true, error: null })
        }
        if (
          encoding.length(reply) > headerLen &&
          this.ws &&
          this.ws.readyState === 1 &&
          !this.statusState.readOnly
        ) {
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
        revisionNo?: number
        aclEpoch?: number
        modality?: string
        offlineCacheAllow?: boolean
      }
      const nextEpoch =
        typeof parsed.aclEpoch === 'number' && parsed.aclEpoch > this.statusState.aclEpoch
          ? parsed.aclEpoch
          : undefined

      if (parsed?.type === 'synced') {
        if (isCollabDocMode(parsed.modality)) {
          this.adoptServerMode(parsed.modality)
        }
        if (parsed.offlineCacheAllow === false) {
          void this.disableAndPurgeOfflineCache()
        }
        this.updateStatus({
          synced: true,
          error: null,
          ...(typeof parsed.readOnly === 'boolean' ? { readOnly: parsed.readOnly } : {}),
          ...(nextEpoch !== undefined ? { aclEpoch: nextEpoch } : {}),
        })
      } else if (parsed?.type === 'acl_updated') {
        this.updateStatus({
          readOnly: Boolean(parsed.readOnly),
          ...(nextEpoch !== undefined ? { aclEpoch: nextEpoch } : {}),
        })
      } else if (parsed?.type === 'acl_revoked') {
        void this.disableAndPurgeOfflineCache()
        this.updateStatus({
          status: 'disconnected',
          synced: false,
          readOnly: true,
          revoked: true,
          ...(nextEpoch !== undefined ? { aclEpoch: nextEpoch } : {}),
          error: parsed.reason || 'Access revoked',
        })
        this.cleanupWs()
      } else if (parsed?.type === 'write_rejected') {
        this.updateStatus({
          ...(nextEpoch !== undefined ? { aclEpoch: nextEpoch } : {}),
          ...(parsed.reason === 'read_only_or_fenced' ? { readOnly: true } : {}),
        })
        this.sendSyncStep1(this.ws)
      } else if (parsed?.type === 'external_update' && typeof parsed.versionNo === 'number') {
        this.onExternalVersion?.(parsed.versionNo)
      } else if (parsed?.type === 'checkpointed' && typeof parsed.versionNo === 'number') {
        this.onCheckpointed?.(parsed.versionNo, parsed.revisionNo)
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

    let session: CollabSessionResponse
    try {
      session = await this.createSessionFn(this.spaceId, this.nodeId, { modality: this._mode })
    } catch (err) {
      if (this.destroyed) return
      const msg = err instanceof Error ? err.message : 'Failed to start collaboration session'
      if (isForbiddenError(err) || isUnauthorizedError(err)) {
        void this.disableAndPurgeOfflineCache()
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

    if (isCollabDocMode(session.modality)) {
      this.adoptServerMode(session.modality)
    }

    if (session.offlineCacheAllow === false) {
      void this.disableAndPurgeOfflineCache()
    } else {
      this.ensureOfflinePersistence()
    }

    const sessionEpoch =
      typeof session.aclEpoch === 'number' && session.aclEpoch > this.statusState.aclEpoch
        ? session.aclEpoch
        : undefined
    this.updateStatus({
      readOnly: Boolean(session.readOnly),
      ...(sessionEpoch !== undefined ? { aclEpoch: sessionEpoch } : {}),
    })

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

      this.sendSyncStep1(ws)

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
        void this.disableAndPurgeOfflineCache()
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
