import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest'
import {
  createWebBffApp,
  escapeHtml,
  fetchPublicOgMeta,
  injectOgMeta,
  shouldProxyHttpToBackend,
  shouldProxyWsToBackend,
} from '../index'

const BASE_HTML = `<!doctype html>
<html lang="zh-Hans">
  <head>
    <meta charset="UTF-8" />
    <title>Kanri</title>
    <!--KANRI_OG_META-->
  </head>
  <body>
    <div id="root"></div>
  </body>
</html>`

describe('Web Hono BFF server', () => {
  let tmpPublicDir: string

  beforeAll(() => {
    tmpPublicDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kanri-web-bff-test-'))
    fs.writeFileSync(path.join(tmpPublicDir, 'index.html'), BASE_HTML, 'utf8')
  })

  afterAll(() => {
    fs.rmSync(tmpPublicDir, { recursive: true, force: true })
  })

  it('responds to GET /_web/healthz with 200 no-store {"status":"ok"}', async () => {
    const app = createWebBffApp({ publicDir: tmpPublicDir })
    const res = await app.request('/_web/healthz')

    expect(res.status).toBe(200)
    expect(res.headers.get('cache-control')).toBe('no-store')
    expect(await res.json()).toEqual({ status: 'ok' })
  })

  it('responds to GET /api/runtime-env with 200 no-store and configured URLs', async () => {
    const app = createWebBffApp({
      publicDir: tmpPublicDir,
      runtimeEnv: () => ({
        consoleUrl: 'https://console.kanri.example',
        publicUrl: 'https://app.kanri.example',
      }),
    })
    const res = await app.request('/api/runtime-env')

    expect(res.status).toBe(200)
    expect(res.headers.get('cache-control')).toBe('no-store')
    expect(await res.json()).toEqual({
      consoleUrl: 'https://console.kanri.example',
      publicUrl: 'https://app.kanri.example',
    })
  })

  it('properly escapes XSS payloads in injectOgMeta', () => {
    const payload = '"><script>alert(1)</script>'
    const descPayload = `' onmouseover="alert('xss')" & <b>bold</b>`
    const urlPayload = 'https://kanri.example/share/abc?x="><script>'

    const result = injectOgMeta(BASE_HTML, {
      title: payload,
      description: descPayload,
      url: urlPayload,
    })

    expect(result).not.toContain('<script>alert(1)</script>')
    expect(result).not.toContain('<b>bold</b>')
    expect(result).toContain(`content="${escapeHtml(payload)}"`)
    expect(result).toContain(`<title>${escapeHtml(payload)} - Kanri</title>`)
    expect(result).toContain(`content="${escapeHtml(descPayload)}"`)
    expect(result).toContain(`content="${escapeHtml(urlPayload)}"`)
    expect(result).toContain('<meta property="og:type" content="website" />')
    expect(result).toContain('<meta name="twitter:card" content="summary" />')
  })

  it('fetchPublicOgMeta resolves share and form metadata from upstream', async () => {
    const mockFetch = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          data: {
            title: 'Q4 Architecture Plan',
            description: 'Shared spec for review',
          },
        }),
        { status: 200, headers: { 'content-type': 'application/json' } },
      ),
    )

    const meta = await fetchPublicOgMeta(
      '/share/tok-123',
      'http://127.0.0.1:30000',
      'https://kanri.example',
      mockFetch,
    )

    expect(meta).toEqual({
      title: 'Q4 Architecture Plan',
      description: 'Shared spec for review',
      url: 'https://kanri.example/share/tok-123',
    })
    expect(mockFetch).toHaveBeenCalledWith(
      'http://127.0.0.1:30000/api/v1/shares/tok-123',
      expect.objectContaining({ method: 'GET' }),
    )
  })

  it('fetchPublicOgMeta fails open cleanly on unreachable upstream or timeout', async () => {
    const unreachableFetch = vi
      .fn<typeof fetch>()
      .mockRejectedValue(new TypeError('fetch failed: ECONNREFUSED'))

    const unreachableResult = await fetchPublicOgMeta(
      '/share/offline-token',
      'http://127.0.0.1:39999',
      'http://localhost:3000',
      unreachableFetch,
    )
    expect(unreachableResult).toBeNull()

    const timeoutError = new DOMException('The operation was aborted due to timeout', 'TimeoutError')
    const timeoutFetch = vi.fn<typeof fetch>().mockRejectedValue(timeoutError)

    const timeoutResult = await fetchPublicOgMeta(
      '/form/slow-token',
      'http://127.0.0.1:39999',
      'http://localhost:3000',
      timeoutFetch,
    )
    expect(timeoutResult).toBeNull()

    // End-to-end route still returns 200 SPA fallback HTML when upstream fails
    const app = createWebBffApp({
      publicDir: tmpPublicDir,
      apiTarget: 'http://127.0.0.1:39999',
      fetchImpl: timeoutFetch,
    })
    const res = await app.request('/share/slow-token')
    expect(res.status).toBe(200)
    const html = await res.text()
    expect(html).toContain('<div id="root"></div>')
  })

  it('enforces HTTP and WebSocket proxy path boundaries', () => {
    expect(shouldProxyHttpToBackend('/api/v1/spaces')).toBe(true)
    expect(shouldProxyHttpToBackend('/healthz')).toBe(true)
    expect(shouldProxyHttpToBackend('/readyz')).toBe(true)
    expect(shouldProxyHttpToBackend('/api/runtime-env')).toBe(false)
    expect(shouldProxyHttpToBackend('/_web/healthz')).toBe(false)
    expect(shouldProxyHttpToBackend('/s/space-1')).toBe(false)

    expect(shouldProxyWsToBackend('/api/v1/realtime/ws')).toBe(true)
    expect(shouldProxyWsToBackend('/collab/doc-1')).toBe(true)
    expect(shouldProxyWsToBackend('/_web/healthz')).toBe(false)
  })
})
