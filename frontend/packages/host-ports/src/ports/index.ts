export type ClientPlatform = 'web' | 'desktop' | 'android'
export type TokenDeliveryMode = 'cookie' | 'bearer'

export interface BearerTokenSnapshot {
  readonly accessToken: string
  readonly refreshToken: string
  readonly expiresAt: string
  readonly refreshExpiresAt?: string
  readonly generation?: number
}

export interface AuthSessionPort {
  readonly platform: ClientPlatform
  readonly tokenDelivery: TokenDeliveryMode
  getPlatformHeader(): string | undefined
  readBearerSnapshot(): Promise<BearerTokenSnapshot | null>
  writeBearerSnapshot(snapshot: BearerTokenSnapshot | null): Promise<void>
  withExclusiveRefreshLock<T>(task: () => Promise<T>, options?: { timeoutMs?: number }): Promise<T>
}

export interface NavigationPort {
  openExternal(url: string): void
  shouldBypassViewTransition(): boolean
  markPopStateNavigation(windowMs?: number): void
  markNativeBackGestureHandled(windowMs?: number): void
  installHistoryPopObserver(): () => void
  /** Returns current host connectivity status (`true` when online or running in SSR). */
  isOnline(): boolean
  /** Subscribes to live host connectivity transitions (`online` / `offline`). */
  subscribeConnectivity(listener: (online: boolean) => void): () => void
  /**
   * Attempts a single deduplicated reload (30s cooldown guard) when a post-deploy dynamic
   * chunk mismatch occurs while online. Returns `true` if a reload was initiated, or `false`
   * when offline or when the reload loop breaker tripped so UI can present a manual fallback.
   */
  attemptVersionSkewReload(targetHref?: string): boolean
  /** Clears the version-skew reload cooldown guard (e.g. before a manual user retry). */
  clearVersionSkewReloadGuard(): void
  /**
   * Listens for bundler dynamic preload errors (e.g. `vite:preloadError`), delegating to
   * `attemptVersionSkewReload` and invoking `onExhausted` if offline or loop-guarded.
   */
  installPreloadErrorObserver(onExhausted?: (error: unknown) => void): () => void
}

const CHUNK_ERROR_PATTERNS: readonly RegExp[] = [
  /failed to fetch dynamically imported module/i,
  /importing a module script failed/i,
  /error loading dynamically imported module/i,
  /loading css chunk .* failed/i,
  /loading chunk .* failed/i,
  /unable to preload css/i,
  /chunkloaderror/i,
]

/**
 * Pure cross-engine classifier for post-deploy version-skew chunk load failures across
 * Vite (`vite:preloadError`), Chromium, WebKit/Safari, and Firefox.
 */
export function isDynamicImportChunkError(error: unknown): boolean {
  if (!error) return false
  if (typeof error === 'string') {
    return CHUNK_ERROR_PATTERNS.some(pattern => pattern.test(error))
  }
  if (typeof error === 'object') {
    const candidate = error as { readonly name?: unknown; readonly message?: unknown; readonly payload?: unknown }
    if (typeof candidate.name === 'string' && /chunkloaderror/i.test(candidate.name)) {
      return true
    }
    if (typeof candidate.message === 'string' && CHUNK_ERROR_PATTERNS.some(p => p.test(candidate.message as string))) {
      return true
    }
    if (candidate.payload && candidate.payload !== error) {
      return isDynamicImportChunkError(candidate.payload)
    }
  }
  return false
}

/**
 * Hard ceiling (64 KiB UTF-8 JSON) enforced by ResilientStoragePort to prevent
 * multi-gigabyte video File/Blob payloads from ever bloating IndexedDB or OPFS.
 */
export const MAX_RESILIENT_JSON_BYTES = 65_536

export class StoragePayloadTooLargeError extends Error {
  readonly key: string
  readonly byteLength: number
  readonly maxBytes: number

  constructor(key: string, byteLength: number, maxBytes = MAX_RESILIENT_JSON_BYTES) {
    super(
      `ResilientStoragePort key "${key}" payload (${byteLength} bytes) exceeds ${maxBytes}-byte JSON cap. Store lightweight metadata stubs instead of large binaries.`,
    )
    this.name = 'StoragePayloadTooLargeError'
    this.key = key
    this.byteLength = byteLength
    this.maxBytes = maxBytes
  }
}

export class StorageBinaryForbiddenError extends Error {
  readonly key: string

  constructor(key: string) {
    super(
      `ResilientStoragePort key "${key}" forbids raw Blob, File, ArrayBuffer, or TypedArray values. Keep File references in memory during SPA sessions and persist only < 4 KiB UploadResumeStub fingerprints.`,
    )
    this.name = 'StorageBinaryForbiddenError'
    this.key = key
  }
}

/**
 * Lightweight (< 4 KiB) upload resume stub stored across page reloads.
 * Used to verify the user re-selected the exact same original video file before
 * querying the TUS server HEAD offset for zero-copy resumption.
 */
export interface UploadResumeStub {
  readonly uploadId: string
  readonly uploadUrl: string
  readonly expiresAt: string
  readonly fileName: string
  readonly fileSize: number
  readonly lastModified: number
  readonly head64kSha256: string
  readonly tail64kSha256: string
  readonly lastKnownOffset: number
}

export interface ResilientStoragePort {
  readonly maxPayloadBytes: number
  /**
   * Optional synchronous cache peek (Web `localStorage` / memory mirror) used during
   * post-hydration layout commit to converge visual preferences before first browser paint.
   */
  peekJSON?<T>(key: string): T | null
  getJSON<T>(key: string): Promise<T | null>
  setJSON(key: string, value: unknown): Promise<void>
  remove(key: string): Promise<void>
  publishChannel<T>(channel: string, payload: T): void
  subscribeChannel<T>(channel: string, listener: (payload: T) => void): () => void
}

export interface SafeAreaInsets {
  readonly top: number
  readonly right: number
  readonly bottom: number
  readonly left: number
}

export interface WindowChromeMetrics {
  readonly isFrameless: boolean
  readonly titleBarHeight: number
  readonly leadingControlsInset: number
  readonly trailingControlsInset: number
}

export interface ViewportPort {
  getSafeAreaInsets(): SafeAreaInsets
  getWindowChromeMetrics(): WindowChromeMetrics
  prefersNativeBackTransition(): boolean
}

export interface MediaSessionSnapshot {
  readonly title: string
  readonly artist?: string
  readonly album?: string
  readonly artworkUrl?: string
  readonly playbackState?: 'none' | 'paused' | 'playing'
}

export interface MediaBridgePort {
  updateMediaSession(snapshot: MediaSessionSnapshot | null): void
  disposeMediaElement(el: HTMLMediaElement | null | undefined): void
}

export interface SharePayload {
  readonly title: string
  readonly text?: string
  readonly url: string
}

export interface PushSharePort {
  canNativeShare(): boolean
  share(payload: SharePayload): Promise<'shared' | 'copied' | 'cancelled'>
  requestPushPermission(): Promise<'granted' | 'denied' | 'default' | 'unsupported'>
}

export interface FileHandlePort {
  readonly supportsPersistentFileHandle: boolean
}

export interface ClipboardPort {
  writeText(text: string): Promise<boolean>
  readText(): Promise<string>
}

export interface DeepLinkEvent {
  readonly spaceId: string
  readonly nodeId: string
  readonly blockId?: string
  readonly recordId?: string
  readonly openInSplit?: boolean
}

export interface WindowChromePort {
  readonly isDesktopHost: boolean
  readonly windowRole: 'web' | 'workspace' | 'tray'
  minimize(): Promise<void>
  toggleMaximize(): Promise<void>
  closeToTray(): Promise<void>
  openWorkspaceWindow(target?: DeepLinkEvent): Promise<void>
  revealInExplorer(spaceId: string, nodeId?: string): Promise<void>
  subscribeDeepLinks(listener: (event: DeepLinkEvent) => void): () => void
}

export interface OfflineNodeDraft {
  readonly clientNodeId: string
  readonly spaceId: string
  readonly parentId?: string
  readonly kind: 'folder' | 'file'
  readonly name: string
  readonly suiteKind?: 'doc' | 'form' | 'bitable' | 'sheet' | 'whiteboard' | 'mindnote'
  readonly inlineText?: string
  readonly mimeType?: string
  readonly createdAt: number
  readonly updatedAt: number
}

export interface LocalFirstVaultPort {
  readonly supportsOfflineCreate: boolean
  isSpaceOfflineAllowed(spaceId: string): Promise<boolean>
  setSpaceOfflinePolicy(spaceId: string, disableOfflineCache: boolean): Promise<void>
  generateUUIDv7(): string
  enqueueOfflineNode(draft: OfflineNodeDraft): Promise<void>
  listPendingOfflineNodes(spaceId?: string): Promise<OfflineNodeDraft[]>
  markOfflineNodesReconciled(clientNodeIds: string[]): Promise<void>
  readDocWAL(roomKey: string): Promise<string | null>
  writeDocWAL(roomKey: string, encodedState: string): Promise<void>
  wipeAllLocalVaultData(): Promise<void>
}

export interface HostPorts {
  readonly auth: AuthSessionPort
  readonly navigation: NavigationPort
  readonly storage: ResilientStoragePort
  readonly viewport: ViewportPort
  readonly media: MediaBridgePort
  readonly pushShare: PushSharePort
  readonly fileHandle: FileHandlePort
  readonly clipboard: ClipboardPort
  readonly windowChrome: WindowChromePort
  readonly localVault: LocalFirstVaultPort
}
