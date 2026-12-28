import fs from 'node:fs'
import http from 'node:http'
import https from 'node:https'
import path from 'node:path'
import type { Duplex } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { getRequestListener } from '@hono/node-server'
import { serveStatic } from '@hono/node-server/serve-static'
import { Hono } from 'hono'
import httpProxy from 'http-proxy-3'

export interface OgMeta {
  title?: string
  description?: string
  url?: string
}

export interface RuntimeEnvConfig {
  consoleUrl: string
  publicUrl: string
}

export interface WebBffOptions {
  publicDir?: string
  apiTarget?: string
  runtimeEnv?: () => RuntimeEnvConfig
  fetchImpl?: typeof fetch
}

const OG_META_PLACEHOLDER = '<!--KANRI_OG_META-->'
const OG_FETCH_TIMEOUT_MS = 800

export function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

export function injectOgMeta(html: string, meta: OgMeta): string {
  const tags: string[] = []
  const cleanTitle = meta.title?.trim()
  const cleanDesc = meta.description?.trim()
  const cleanUrl = meta.url?.trim()

  if (cleanTitle) {
    const escaped = escapeHtml(cleanTitle)
    tags.push(`<meta property="og:title" content="${escaped}" />`)
    tags.push(`<meta name="twitter:title" content="${escaped}" />`)
  }
  if (cleanDesc) {
    const escaped = escapeHtml(cleanDesc)
    tags.push(`<meta property="og:description" content="${escaped}" />`)
    tags.push(`<meta name="twitter:description" content="${escaped}" />`)
  }
  if (cleanUrl) {
    const escaped = escapeHtml(cleanUrl)
    tags.push(`<meta property="og:url" content="${escaped}" />`)
  }
  if (tags.length > 0) {
    tags.push('<meta property="og:type" content="website" />')
    tags.push('<meta name="twitter:card" content="summary" />')
  }

  let output = html
  if (cleanTitle) {
    output = output.replace(
      /<title>[^<]*<\/title>/i,
      `<title>${escapeHtml(cleanTitle)} - Kanri</title>`,
    )
  }

  const block = tags.join('\n    ')
  if (output.includes(OG_META_PLACEHOLDER)) {
    return output.replace(OG_META_PLACEHOLDER, block)
  }
  if (block && output.includes('</head>')) {
    return output.replace('</head>', `    ${block}\n  </head>`)
  }
  return output
}

async function fetchJsonWithTimeout(
  url: string,
  fetchImpl: typeof fetch,
  timeoutMs: number,
): Promise<Record<string, unknown> | null> {
  try {
    const res = await fetchImpl(url, {
      method: 'GET',
      headers: { accept: 'application/json' },
      signal: AbortSignal.timeout(timeoutMs),
    })
    if (!res.ok) return null
    const body: unknown = await res.json()
    if (!body || typeof body !== 'object') return null
    const record = body as Record<string, unknown>
    if (record.data && typeof record.data === 'object') {
      return record.data as Record<string, unknown>
    }
    return record
  } catch {
    return null
  }
}

function pickString(record: Record<string, unknown>, keys: string[]): string | undefined {
  for (const key of keys) {
    const val = record[key]
    if (typeof val === 'string' && val.trim()) {
      return val.trim()
    }
  }
  return undefined
}

export async function fetchPublicOgMeta(
  pathname: string,
  apiTarget: string,
  origin: string,
  fetchImpl: typeof fetch = fetch,
): Promise<OgMeta | null> {
  const baseApi = apiTarget.replace(/\/+$/, '')
  const pageUrl = `${origin.replace(/\/+$/, '')}${pathname}`

  const shareMatch = /^\/share\/([^/?#]+)\/?$/.exec(pathname)
  if (shareMatch?.[1]) {
    const token = encodeURIComponent(decodeURIComponent(shareMatch[1]))
    const data = await fetchJsonWithTimeout(
      `${baseApi}/api/v1/shares/${token}`,
      fetchImpl,
      OG_FETCH_TIMEOUT_MS,
    )
    if (!data) return null
    const title = pickString(data, ['title', 'name', 'node_title', 'nodeTitle'])
    const description = pickString(data, ['description', 'summary', 'excerpt'])
    if (!title && !description) return null
    return { title, description, url: pageUrl }
  }

  const formMatch = /^\/form\/([^/?#]+)\/?$/.exec(pathname)
  if (formMatch?.[1]) {
    const token = encodeURIComponent(decodeURIComponent(formMatch[1]))
    let data = await fetchJsonWithTimeout(
      `${baseApi}/api/v1/forms/public/${token}`,
      fetchImpl,
      OG_FETCH_TIMEOUT_MS,
    )
    if (!data) {
      data = await fetchJsonWithTimeout(
        `${baseApi}/api/v1/bitable/forms/${token}`,
        fetchImpl,
        OG_FETCH_TIMEOUT_MS,
      )
    }
    if (!data) return null
    const title = pickString(data, ['title', 'name', 'form_title', 'formTitle'])
    const headerConfig = data.headerConfig as { intro?: string } | undefined
    const description =
      pickString(data, ['description', 'summary', 'subtitle']) ??
      (typeof headerConfig?.intro === 'string' && headerConfig.intro.trim()
        ? headerConfig.intro.trim()
        : undefined)
    if (!title && !description) return null
    return { title, description, url: pageUrl }
  }

  return null
}

export function resolveRuntimeEnv(): RuntimeEnvConfig {
  const consoleUrl = (
    process.env.KANRI_CONSOLE_URL ||
    process.env.CONSOLE_URL ||
    ''
  )
    .replace(/\/+$/, '')
    .replace(/\/setup\/?$/, '')

  const publicUrl = (
    process.env.PUBLIC_URL ||
    process.env.WEB_URL ||
    ''
  ).replace(/\/+$/, '')

  return { consoleUrl, publicUrl }
}

export function shouldProxyHttpToBackend(rawUrl: string | undefined): boolean {
  const pathname = (rawUrl || '/').split('?')[0] || '/'
  if (pathname === '/api/runtime-env' || pathname.startsWith('/api/runtime-env/')) {
    return false
  }
  return pathname.startsWith('/api/') || pathname === '/healthz' || pathname === '/readyz'
}

export function shouldProxyWsToBackend(rawUrl: string | undefined): boolean {
  const pathname = (rawUrl || '/').split('?')[0] || '/'
  return pathname.startsWith('/api/') || pathname.startsWith('/collab/')
}

export function createWebBffApp(options: WebBffOptions = {}): Hono {
  const __dirname = path.dirname(fileURLToPath(import.meta.url))
  const publicDir = options.publicDir ?? path.resolve(__dirname, '../public')
  const apiTarget = (
    options.apiTarget ??
    process.env.KANRI_API_TARGET ??
    process.env.KANRI_BACKEND_ORIGIN ??
    process.env.API_TARGET ??
    'http://127.0.0.1:30000'
  ).replace(/\/+$/, '')
  const getRuntimeEnv = options.runtimeEnv ?? resolveRuntimeEnv
  const fetchImpl = options.fetchImpl ?? fetch

  const indexHtmlPath = path.join(publicDir, 'index.html')
  let cachedIndexHtml: string | null = null
  const readIndexHtml = (): string => {
    if (cachedIndexHtml !== null) return cachedIndexHtml
    try {
      cachedIndexHtml = fs.readFileSync(indexHtmlPath, 'utf8')
      return cachedIndexHtml
    } catch {
      return '<!doctype html><html><head><title>Kanri</title><!--KANRI_OG_META--></head><body><div id="root"></div></body></html>'
    }
  }

  const app = new Hono()

  app.get('/_web/healthz', (c) => {
    c.header('Cache-Control', 'no-store')
    return c.json({ status: 'ok' }, 200)
  })

  app.get('/api/runtime-env', (c) => {
    c.header('Cache-Control', 'no-store')
    return c.json(getRuntimeEnv(), 200)
  })

  app.use('/assets/*', async (c, next) => {
    await next()
    if (c.res.status === 200) {
      c.res.headers.set('Cache-Control', 'public, max-age=31536000, immutable')
    }
  })

  app.use(
    '*',
    serveStatic({
      root: publicDir,
      rewriteRequestPath: (reqPath) => (reqPath === '/' ? '/index.html' : reqPath),
    }),
  )

  app.get('*', async (c) => {
    const pathname = new URL(c.req.url).pathname
    let html = readIndexHtml()

    if (pathname.startsWith('/share/') || pathname.startsWith('/form/')) {
      const forwardedProto = c.req.header('x-forwarded-proto') || 'http'
      const host = c.req.header('x-forwarded-host') || c.req.header('host') || 'localhost'
      const origin = `${forwardedProto}://${host}`
      const meta = await fetchPublicOgMeta(pathname, apiTarget, origin, fetchImpl)
      if (meta) {
        html = injectOgMeta(html, meta)
      }
    }

    c.header('Cache-Control', 'no-cache')
    return c.html(html, 200)
  })

  return app
}

function createBackendProxy(apiTarget: string) {
  const proxy = httpProxy.createProxyServer({
    target: apiTarget,
    changeOrigin: false,
    secure: false,
    ws: true,
    xfwd: true,
  })

  proxy.on('proxyReq', (proxyReq, req) => {
    if (req.headers.host) {
      proxyReq.setHeader('host', req.headers.host)
    }
  })

  proxy.on('proxyRes', (proxyRes, req, res) => {
    const contentType = String(proxyRes.headers['content-type'] || '')
    if (contentType.includes('text/event-stream')) {
      req.socket?.setNoDelay(true)
      res.setHeader('X-Accel-Buffering', 'no')
    }
  })

  proxy.on('error', (err, _req, res) => {
    if (res && 'writeHead' in res && typeof res.writeHead === 'function') {
      const serverRes = res as http.ServerResponse
      if (!serverRes.headersSent) {
        serverRes.writeHead(502, {
          'content-type': 'application/json',
          'cache-control': 'no-store',
        })
        serverRes.end(
          JSON.stringify({
            error: {
              code: 'http.upstream_unavailable',
              message: err instanceof Error ? err.message : 'Backend upstream unavailable',
            },
          }),
        )
      } else {
        serverRes.end()
      }
    } else if (res && 'destroy' in res && typeof res.destroy === 'function') {
      ;(res as Duplex).destroy()
    }
  })

  return proxy
}

export function startServer(): http.Server | https.Server {
  const hostname = process.env.HOST || process.env.LISTEN_HOST || '0.0.0.0'
  const port = Number(process.env.PORT || process.env.LISTEN_PORT || 3000)
  const tlsMode = (process.env.TLS_MODE || 'proxy').toLowerCase()
  const apiTarget = (
    process.env.KANRI_API_TARGET ||
    process.env.KANRI_BACKEND_ORIGIN ||
    process.env.API_TARGET ||
    'http://127.0.0.1:30000'
  ).replace(/\/+$/, '')

  const app = createWebBffApp({ apiTarget })
  const honoListener = getRequestListener(app.fetch)
  const proxy = createBackendProxy(apiTarget)

  const onRequest: http.RequestListener = (req, res) => {
    if (shouldProxyHttpToBackend(req.url)) {
      proxy.web(req, res)
      return
    }
    void honoListener(req, res)
  }

  let server: http.Server | https.Server
  if (tlsMode === 'direct') {
    const certPath = process.env.SSL_CERT_FILE || '/run/kanri-secrets/SSL_CERT'
    const keyPath = process.env.SSL_KEY_FILE || '/run/kanri-secrets/SSL_KEY'
    server = https.createServer(
      {
        cert: fs.readFileSync(certPath),
        key: fs.readFileSync(keyPath),
      },
      onRequest,
    )
  } else {
    server = http.createServer(onRequest)
  }

  server.on('upgrade', (req, socket, head) => {
    if (shouldProxyWsToBackend(req.url)) {
      proxy.ws(req, socket, head)
      return
    }
    socket.destroy()
  })

  const shutdown = (signal: string) => {
    console.log(`[kanri-web] Received ${signal}, shutting down gracefully...`)
    proxy.close()
    server.close(() => {
      process.exit(0)
    })
    setTimeout(() => process.exit(1), 15_000).unref()
  }

  process.on('SIGTERM', () => shutdown('SIGTERM'))
  process.on('SIGINT', () => shutdown('SIGINT'))

  server.listen(port, hostname, () => {
    const proto = tlsMode === 'direct' ? 'https' : 'http'
    console.log(
      `[kanri-web] Hono BFF server listening on ${proto}://${hostname}:${port} (API -> ${apiTarget})`,
    )
  })

  return server
}

const isEntrypoint =
  typeof process !== 'undefined' &&
  typeof process.argv[1] === 'string' &&
  path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)

if (isEntrypoint) {
  startServer()
}
