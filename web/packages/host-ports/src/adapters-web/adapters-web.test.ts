import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  MAX_RESILIENT_JSON_BYTES,
  StorageBinaryForbiddenError,
  StoragePayloadTooLargeError,
  createWebHostPorts,
  createWebNavigationPort,
  createWebStoragePort,
  isDynamicImportChunkError,
  type UploadResumeStub,
} from '../index.ts'

afterEach(() => {
  window.sessionStorage.clear()
  window.localStorage.clear()
})

describe('host-ports web adapters', () => {
  it('enforces the 64 KiB JSON cap and physically blocks Blob/File/ArrayBuffer values', async () => {
    const storage = createWebStoragePort('dokidoki:test:')

    const validStub: UploadResumeStub = {
      uploadId: 'up_01',
      uploadUrl: 'https://example.invalid/tus/up_01',
      expiresAt: '2026-12-22T00:00:00Z',
      fileName: 'anime-ep01-4k.mp4',
      fileSize: 4_294_967_296,
      lastModified: 1796644800000,
      head64kSha256: 'a'.repeat(64),
      tail64kSha256: 'b'.repeat(64),
      lastKnownOffset: 1_048_576,
    }
    await storage.setJSON('upload:stub:01', validStub)
    expect(await storage.getJSON<UploadResumeStub>('upload:stub:01')).toEqual(validStub)

    // Oversized JSON (> 64 KiB) rejected
    await expect(
      storage.setJSON('draft:huge', { text: 'x'.repeat(MAX_RESILIENT_JSON_BYTES + 128) }),
    ).rejects.toBeInstanceOf(StoragePayloadTooLargeError)

    // Raw binary objects rejected even when tiny
    await expect(
      storage.setJSON('upload:raw-blob', { file: new Blob(['hello']) }),
    ).rejects.toBeInstanceOf(StorageBinaryForbiddenError)
    await expect(
      storage.setJSON('upload:raw-buffer', { bytes: new Uint8Array([1, 2, 3]) }),
    ).rejects.toBeInstanceOf(StorageBinaryForbiddenError)
  })

  it('tracks popstate & native back gesture bypass windows for ViewTransition safety', () => {
    const nav = createWebNavigationPort()
    expect(nav.shouldBypassViewTransition()).toBe(false)

    nav.markPopStateNavigation(500)
    expect(nav.shouldBypassViewTransition()).toBe(true)

    const cleanup = nav.installHistoryPopObserver()
    window.dispatchEvent(new PopStateEvent('popstate'))
    expect(nav.shouldBypassViewTransition()).toBe(true)
    cleanup()
  })

  it('provides web default cookie delivery and exclusive refresh lock serialization', async () => {
    const ports = createWebHostPorts({ tokenDelivery: 'cookie' })
    expect(ports.auth.platform).toBe('web')
    expect(ports.auth.tokenDelivery).toBe('cookie')
    expect(ports.auth.getPlatformHeader()).toBeUndefined()

    const order: string[] = []
    await Promise.all([
      ports.auth.withExclusiveRefreshLock(async () => {
        order.push('a-start')
        await new Promise(resolve => setTimeout(resolve, 25))
        order.push('a-end')
      }),
      ports.auth.withExclusiveRefreshLock(async () => {
        order.push('b-start')
        order.push('b-end')
      }),
    ])
    expect(order).toEqual(['a-start', 'a-end', 'b-start', 'b-end'])
  })

  it('supports synchronous peekJSON, connectivity subscriptions, and online-gated 30s deduplicated version-skew reload', async () => {
    const storage = createWebStoragePort('dokidoki:peek:')
    expect(storage.peekJSON?.('missing')).toBeNull()
    await storage.setJSON('visual', { themeType: 'dark', paletteId: 'blue' })
    expect(storage.peekJSON?.<{ themeType: string; paletteId: string }>('visual')).toEqual({
      themeType: 'dark',
      paletteId: 'blue',
    })

    // Cross-engine chunk error detection
    expect(isDynamicImportChunkError(new TypeError('Failed to fetch dynamically imported module: /x.js'))).toBe(true)
    expect(isDynamicImportChunkError(new Error('Importing a module script failed.'))).toBe(true)
    expect(isDynamicImportChunkError(new Error('error loading dynamically imported module'))).toBe(true)
    expect(isDynamicImportChunkError(new Error('Regular validation failure'))).toBe(false)

    let currentMs = 100_000
    let online = false
    const reloadedTargets: Array<string | undefined> = []
    const nav = createWebNavigationPort({
      now: () => currentMs,
      isOnlineProbe: () => online,
      onReload: href => reloadedTargets.push(href),
    })

    // Never reload while offline
    expect(nav.isOnline()).toBe(false)
    expect(nav.attemptVersionSkewReload('/dev/components')).toBe(false)
    expect(reloadedTargets).toEqual([])

    // First reload while online succeeds; second within 30s is blocked by loop breaker
    online = true
    expect(nav.attemptVersionSkewReload('/dev/components')).toBe(true)
    expect(reloadedTargets).toEqual(['/dev/components'])

    currentMs += 10_000
    expect(nav.attemptVersionSkewReload('/dev/components')).toBe(false)
    expect(reloadedTargets).toHaveLength(1)

    // Manual retry guard reset or cooldown expiry allows reload again
    nav.clearVersionSkewReloadGuard()
    expect(nav.attemptVersionSkewReload('/dev')).toBe(true)
    expect(reloadedTargets).toEqual(['/dev/components', '/dev'])

    // vite:preloadError observer triggers onExhausted when loop guard blocks a second reload
    const exhausted = vi.fn()
    const stopPreload = nav.installPreloadErrorObserver(exhausted)
    const ev = new Event('vite:preloadError', { cancelable: true })
    window.dispatchEvent(ev)
    expect(ev.defaultPrevented).toBe(true)
    expect(exhausted).toHaveBeenCalledTimes(1)
    stopPreload()

    // Connectivity listener forwards online / offline events cleanly
    const states: boolean[] = []
    const unsub = nav.subscribeConnectivity(s => states.push(s))
    window.dispatchEvent(new Event('offline'))
    window.dispatchEvent(new Event('online'))
    unsub()
    expect(states).toEqual([false, true])
  })
})
