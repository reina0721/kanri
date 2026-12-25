import {
  MAX_RESILIENT_JSON_BYTES,
  StorageBinaryForbiddenError,
  StoragePayloadTooLargeError,
  type AuthSessionPort,
  type BearerTokenSnapshot,
  type HostPorts,
  type MediaBridgePort,
  type MediaSessionSnapshot,
  type NavigationPort,
  type PushSharePort,
  type ResilientStoragePort,
  type SharePayload,
  type TokenDeliveryMode,
  type ViewportPort,
} from '../ports/index.ts'

const utf8Encoder = new TextEncoder()

function containsForbiddenBinary(value: unknown, seen = new WeakSet<object>()): boolean {
  if (value === null || typeof value !== 'object') return false
  if (typeof Blob !== 'undefined' && value instanceof Blob) return true
  if (typeof File !== 'undefined' && value instanceof File) return true
  if (value instanceof ArrayBuffer || ArrayBuffer.isView(value)) return true
  if (seen.has(value)) return false
  seen.add(value)
  if (Array.isArray(value)) {
    return value.some(item => containsForbiddenBinary(item, seen))
  }
  return Object.values(value as Record<string, unknown>).some(item => containsForbiddenBinary(item, seen))
}

export function assertResilientJsonPayload(
  key: string,
  value: unknown,
  maxBytes = MAX_RESILIENT_JSON_BYTES,
): string {
  if (containsForbiddenBinary(value)) {
    throw new StorageBinaryForbiddenError(key)
  }
  const serialized = JSON.stringify(value)
  const byteLength = utf8Encoder.encode(serialized).byteLength
  if (byteLength > maxBytes) {
    throw new StoragePayloadTooLargeError(key, byteLength, maxBytes)
  }
  return serialized
}

interface WebLockFallbackRecord {
  owner: string
  expiresAt: number
}

function getStorageBackend(): Storage | null {
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      return window.localStorage
    }
  } catch {
    // Private browsing or restricted WebView storage
  }
  return null
}

function sleep(ms: number): Promise<void> {
  return new Promise(resolve => setTimeout(resolve, ms))
}

export function createWebStoragePort(namespace = 'kanri:web:'): ResilientStoragePort {
  const memoryFallback = new Map<string, string>()
  const localBus = new Map<string, Set<(payload: unknown) => void>>()

  return {
    maxPayloadBytes: MAX_RESILIENT_JSON_BYTES,
    peekJSON<T>(key: string): T | null {
      const fullKey = `${namespace}${key}`
      const backend = getStorageBackend()
      const raw = backend ? backend.getItem(fullKey) : (memoryFallback.get(fullKey) ?? null)
      if (!raw) return null
      try {
        return JSON.parse(raw) as T
      } catch {
        return null
      }
    },
    async getJSON<T>(key: string): Promise<T | null> {
      const fullKey = `${namespace}${key}`
      const backend = getStorageBackend()
      const raw = backend ? backend.getItem(fullKey) : (memoryFallback.get(fullKey) ?? null)
      if (!raw) return null
      try {
        return JSON.parse(raw) as T
      } catch {
        return null
      }
    },
    async setJSON(key: string, value: unknown): Promise<void> {
      const serialized = assertResilientJsonPayload(key, value, MAX_RESILIENT_JSON_BYTES)
      const fullKey = `${namespace}${key}`
      const backend = getStorageBackend()
      if (backend) {
        backend.setItem(fullKey, serialized)
      } else {
        memoryFallback.set(fullKey, serialized)
      }
    },
    async remove(key: string): Promise<void> {
      const fullKey = `${namespace}${key}`
      const backend = getStorageBackend()
      if (backend) {
        backend.removeItem(fullKey)
      } else {
        memoryFallback.delete(fullKey)
      }
    },
    publishChannel<T>(channel: string, payload: T): void {
      const listeners = localBus.get(channel)
      if (listeners) {
        for (const fn of listeners) fn(payload)
      }
      if (typeof BroadcastChannel !== 'undefined') {
        try {
          const bc = new BroadcastChannel(`dokidoki:${channel}`)
          bc.postMessage(payload)
          bc.close()
        } catch {
          // Ignore environments blocking BroadcastChannel
        }
      }
    },
    subscribeChannel<T>(channel: string, listener: (payload: T) => void): () => void {
      let set = localBus.get(channel)
      if (!set) {
        set = new Set()
        localBus.set(channel, set)
      }
      const wrapped = listener as (payload: unknown) => void
      set.add(wrapped)

      let bc: BroadcastChannel | null = null
      if (typeof BroadcastChannel !== 'undefined') {
        try {
          bc = new BroadcastChannel(`dokidoki:${channel}`)
          bc.onmessage = (event: MessageEvent<T>) => listener(event.data)
        } catch {
          bc = null
        }
      }

      return () => {
        set?.delete(wrapped)
        bc?.close()
      }
    },
  }
}

export interface CreateWebAuthPortOptions {
  readonly tokenDelivery?: TokenDeliveryMode
  readonly storage?: ResilientStoragePort
  readonly bearerKey?: string
}

export function createWebAuthPort(options: CreateWebAuthPortOptions = {}): AuthSessionPort {
  const tokenDelivery: TokenDeliveryMode = options.tokenDelivery ?? 'cookie'
  const storage = options.storage ?? createWebStoragePort()
  const bearerKey = options.bearerKey ?? 'auth:bearer:v1'
  const lockStorageKey = 'dokidoki:web:lock:auth-refresh'
  let localMutex: Promise<unknown> = Promise.resolve()

  async function withFallbackLeaseLock<T>(task: () => Promise<T>, timeoutMs: number): Promise<T> {
    const owner = `${Date.now()}-${Math.random().toString(36).slice(2)}`
    const deadline = Date.now() + timeoutMs
    const backend = getStorageBackend()

    if (!backend) {
      const run = localMutex.then(task, task)
      localMutex = run.then(() => undefined, () => undefined)
      return run
    }

    while (Date.now() < deadline) {
      const now = Date.now()
      const raw = backend.getItem(lockStorageKey)
      let current: WebLockFallbackRecord | null = null
      if (raw) {
        try {
          current = JSON.parse(raw) as WebLockFallbackRecord
        } catch {
          current = null
        }
      }
      if (!current || current.expiresAt <= now) {
        const lease: WebLockFallbackRecord = { owner, expiresAt: now + Math.max(timeoutMs, 5_000) }
        backend.setItem(lockStorageKey, JSON.stringify(lease))
        const verified = backend.getItem(lockStorageKey)
        if (verified && verified.includes(owner)) {
          try {
            return await task()
          } finally {
            const after = backend.getItem(lockStorageKey)
            if (after && after.includes(owner)) {
              backend.removeItem(lockStorageKey)
            }
          }
        }
      }
      await sleep(25 + Math.floor(Math.random() * 25))
    }

    return task()
  }

  return {
    platform: 'web',
    tokenDelivery,
    getPlatformHeader() {
      return undefined
    },
    async readBearerSnapshot(): Promise<BearerTokenSnapshot | null> {
      if (tokenDelivery !== 'bearer') return null
      return storage.getJSON<BearerTokenSnapshot>(bearerKey)
    },
    async writeBearerSnapshot(snapshot: BearerTokenSnapshot | null): Promise<void> {
      if (tokenDelivery !== 'bearer') return
      if (!snapshot) {
        await storage.remove(bearerKey)
        return
      }
      await storage.setJSON(bearerKey, snapshot)
    },
    async withExclusiveRefreshLock<T>(task: () => Promise<T>, lockOptions?: { timeoutMs?: number }): Promise<T> {
      const timeoutMs = lockOptions?.timeoutMs ?? 10_000
      if (typeof navigator !== 'undefined' && navigator.locks && typeof navigator.locks.request === 'function') {
        const controller = new AbortController()
        const timer = setTimeout(() => controller.abort(), timeoutMs)
        try {
          return await navigator.locks.request(
            'dokidoki:auth:refresh',
            { mode: 'exclusive', signal: controller.signal },
            async () => task(),
          )
        } catch (err) {
          if ((err as { name?: string })?.name === 'AbortError') {
            return withFallbackLeaseLock(task, timeoutMs)
          }
          throw err
        } finally {
          clearTimeout(timer)
        }
      }
      return withFallbackLeaseLock(task, timeoutMs)
    },
  }
}

const VERSION_SKEW_RELOAD_STORAGE_KEY = 'dokidoki:web:version-skew-reload:v1'
const VERSION_SKEW_COOLDOWN_MS = 30_000

export interface CreateWebNavigationPortOptions {
  /** Override reload transport for deterministic unit testing. */
  readonly onReload?: (targetHref?: string) => void
  /** Override clock source for deterministic cooldown testing. */
  readonly now?: () => number
  /** Override online probe for deterministic offline testing. */
  readonly isOnlineProbe?: () => boolean
}

function getSessionStorageBackend(): Storage | null {
  try {
    if (typeof window !== 'undefined' && window.sessionStorage) {
      return window.sessionStorage
    }
  } catch {
    // Restricted WebView or private browsing mode
  }
  return null
}

export function createWebNavigationPort(options: CreateWebNavigationPortOptions = {}): NavigationPort {
  let bypassUntil = 0
  let memoryLastReloadAt = 0
  const getNow = options.now ?? (() => Date.now())

  const readLastReloadAt = (): number => {
    const store = getSessionStorageBackend()
    if (store) {
      const raw = store.getItem(VERSION_SKEW_RELOAD_STORAGE_KEY)
      const parsed = raw ? Number(raw) : 0
      if (Number.isFinite(parsed) && parsed > 0) return parsed
    }
    return memoryLastReloadAt
  }

  const writeLastReloadAt = (ts: number): void => {
    memoryLastReloadAt = ts
    const store = getSessionStorageBackend()
    if (store) {
      try {
        if (ts <= 0) {
          store.removeItem(VERSION_SKEW_RELOAD_STORAGE_KEY)
        } else {
          store.setItem(VERSION_SKEW_RELOAD_STORAGE_KEY, String(ts))
        }
      } catch {
        // Ignore quota / privacy errors; memory fallback remains active
      }
    }
  }

  const isOnline = (): boolean => {
    if (options.isOnlineProbe) return options.isOnlineProbe()
    if (typeof navigator === 'undefined') return true
    return navigator.onLine !== false
  }

  const attemptVersionSkewReload = (targetHref?: string): boolean => {
    if (typeof window === 'undefined') return false
    // Never destroy a live SPA session by forcing a full-page reload while offline
    if (!isOnline()) return false

    const now = getNow()
    const lastReloadAt = readLastReloadAt()
    if (lastReloadAt > 0 && now - lastReloadAt < VERSION_SKEW_COOLDOWN_MS) {
      return false
    }

    writeLastReloadAt(now)
    if (options.onReload) {
      options.onReload(targetHref)
      return true
    }

    try {
      if (targetHref && targetHref !== window.location.href) {
        window.location.assign(targetHref)
      } else {
        window.location.reload()
      }
    } catch {
      return false
    }
    return true
  }

  return {
    openExternal(url: string): void {
      if (typeof window === 'undefined') return
      const opened = window.open(url, '_blank', 'noopener,noreferrer')
      if (opened) opened.opener = null
    },
    shouldBypassViewTransition(): boolean {
      return getNow() <= bypassUntil
    },
    markPopStateNavigation(windowMs = 350): void {
      bypassUntil = Math.max(bypassUntil, getNow() + windowMs)
    },
    markNativeBackGestureHandled(windowMs = 450): void {
      bypassUntil = Math.max(bypassUntil, getNow() + windowMs)
    },
    installHistoryPopObserver(): () => void {
      if (typeof window === 'undefined') return () => {}
      const onPopState = () => {
        bypassUntil = Math.max(bypassUntil, getNow() + 350)
      }
      window.addEventListener('popstate', onPopState)
      return () => {
        window.removeEventListener('popstate', onPopState)
      }
    },
    isOnline,
    subscribeConnectivity(listener: (online: boolean) => void): () => void {
      if (typeof window === 'undefined') return () => {}
      const onOnline = () => listener(true)
      const onOffline = () => listener(false)
      window.addEventListener('online', onOnline)
      window.addEventListener('offline', onOffline)
      return () => {
        window.removeEventListener('online', onOnline)
        window.removeEventListener('offline', onOffline)
      }
    },
    attemptVersionSkewReload,
    clearVersionSkewReloadGuard(): void {
      writeLastReloadAt(0)
    },
    installPreloadErrorObserver(onExhausted?: (error: unknown) => void): () => void {
      if (typeof window === 'undefined') return () => {}
      const onPreloadError = (event: Event) => {
        event.preventDefault()
        const payload = (event as CustomEvent & { readonly payload?: unknown }).payload ?? event
        const reloaded = attemptVersionSkewReload(window.location.href)
        if (!reloaded) {
          onExhausted?.(payload)
        }
      }
      window.addEventListener('vite:preloadError', onPreloadError)
      return () => {
        window.removeEventListener('vite:preloadError', onPreloadError)
      }
    },
  }
}

export function createWebViewportPort(): ViewportPort {
  return {
    getSafeAreaInsets() {
      return { top: 0, right: 0, bottom: 0, left: 0 }
    },
    getWindowChromeMetrics() {
      return {
        isFrameless: false,
        titleBarHeight: 0,
        leadingControlsInset: 0,
        trailingControlsInset: 0,
      }
    },
    prefersNativeBackTransition() {
      if (typeof navigator === 'undefined') return false
      const ua = navigator.userAgent
      return /iPhone|iPad|Android/i.test(ua)
    },
  }
}

export function createWebMediaBridgePort(): MediaBridgePort {
  return {
    updateMediaSession(snapshot: MediaSessionSnapshot | null): void {
      if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return
      const session = navigator.mediaSession
      if (!snapshot) {
        session.metadata = null
        session.playbackState = 'none'
        return
      }
      if (typeof MediaMetadata !== 'undefined') {
        session.metadata = new MediaMetadata({
          title: snapshot.title,
          artist: snapshot.artist ?? '',
          album: snapshot.album ?? '',
          artwork: snapshot.artworkUrl ? [{ src: snapshot.artworkUrl }] : [],
        })
      }
      if (snapshot.playbackState) {
        session.playbackState = snapshot.playbackState
      }
    },
    disposeMediaElement(el: HTMLMediaElement | null | undefined): void {
      if (!el) return
      try {
        el.pause()
        el.removeAttribute('src')
        while (el.firstChild) {
          el.removeChild(el.firstChild)
        }
        el.load()
      } catch {
        // Ignore detached DOM errors
      }
    },
  }
}

export function createWebPushSharePort(): PushSharePort {
  return {
    canNativeShare() {
      return typeof navigator !== 'undefined' && typeof navigator.share === 'function'
    },
    async share(payload: SharePayload): Promise<'shared' | 'copied' | 'cancelled'> {
      if (typeof navigator !== 'undefined' && typeof navigator.share === 'function') {
        try {
          await navigator.share(payload)
          return 'shared'
        } catch (err) {
          if ((err as { name?: string })?.name === 'AbortError') return 'cancelled'
        }
      }
      if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(payload.url)
        return 'copied'
      }
      return 'cancelled'
    },
    async requestPushPermission() {
      if (typeof Notification === 'undefined') return 'unsupported'
      return Notification.requestPermission()
    },
  }
}

export function createWebHostPorts(options: CreateWebAuthPortOptions = {}): HostPorts {
  const storage = options.storage ?? createWebStoragePort()
  return {
    auth: createWebAuthPort({ ...options, storage }),
    navigation: createWebNavigationPort(),
    storage,
    viewport: createWebViewportPort(),
    media: createWebMediaBridgePort(),
    pushShare: createWebPushSharePort(),
    fileHandle: {
      supportsPersistentFileHandle:
        typeof window !== 'undefined' && 'showOpenFilePicker' in window,
    },
  }
}
