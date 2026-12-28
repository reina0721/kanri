import path from 'node:path'
import { defineConfig, loadEnv, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { tanstackRouter } from '@tanstack/router-plugin/vite'
import { ZERO_FOUC_INIT_SCRIPT } from './src/lib/theme-storage.ts'

function parsePositivePort(raw: string | undefined): number | undefined {
  if (!raw?.trim()) return undefined
  const port = Number(raw.trim())
  return Number.isInteger(port) && port > 0 && port <= 65535 ? port : undefined
}

function parseAllowedHosts(raw: string | undefined): string[] | true | undefined {
  const value = raw?.trim()
  if (!value) return undefined
  if (value === 'all' || value === 'true') return true
  const hosts = value
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)
  return hosts.length > 0 ? hosts : undefined
}

function resolveRuntimeEnv(): { consoleUrl: string; publicUrl: string } {
  const consoleUrl = (
    process.env.KANRI_CONSOLE_URL ||
    process.env.CONSOLE_URL ||
    'http://localhost:5174'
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

function kanriDevMiddlewarePlugin(): Plugin {
  return {
    name: 'kanri-web-dev-middleware',
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const pathname = (req.url || '/').split('?')[0] || '/'
        if (req.method === 'GET' && pathname === '/_web/healthz') {
          res.statusCode = 200
          res.setHeader('Content-Type', 'application/json')
          res.setHeader('Cache-Control', 'no-store')
          res.end('{"status":"ok"}')
          return
        }
        if (req.method === 'GET' && pathname === '/api/runtime-env') {
          res.statusCode = 200
          res.setHeader('Content-Type', 'application/json')
          res.setHeader('Cache-Control', 'no-store')
          res.end(JSON.stringify(resolveRuntimeEnv()))
          return
        }
        next()
      })
    },
    transformIndexHtml(html) {
      return html.replace(
        '<!--KANRI_ZERO_FOUC_SCRIPT-->',
        `<script>${ZERO_FOUC_INIT_SCRIPT}</script>`,
      )
    },
  }
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, import.meta.dirname, 'KANRI_')
  const apiTarget = (
    process.env.KANRI_API_TARGET?.trim() ||
    process.env.KANRI_BACKEND_ORIGIN?.trim() ||
    process.env.API_TARGET?.trim() ||
    env.KANRI_API_TARGET?.trim() ||
    'http://127.0.0.1:30000'
  ).replace(/\/+$/, '')

  const devHost =
    process.env.KANRI_DEV_HOST?.trim() ||
    process.env.HOST?.trim() ||
    env.KANRI_DEV_HOST?.trim() ||
    '0.0.0.0'

  const devPort =
    parsePositivePort(
      process.env.KANRI_DEV_PORT ?? process.env.PORT ?? env.KANRI_DEV_PORT,
    ) ?? 5173

  const hmrPort = parsePositivePort(
    process.env.KANRI_HMR_PORT ?? env.KANRI_HMR_PORT,
  )

  const allowedHosts = parseAllowedHosts(
    process.env.KANRI_DEV_ALLOWED_HOSTS ?? env.KANRI_DEV_ALLOWED_HOSTS,
  )

  const usePolling =
    (process.env.KANRI_VITE_POLL ?? env.KANRI_VITE_POLL)?.trim() === '1'

  return {
    plugins: [
      tanstackRouter({
        target: 'react',
        autoCodeSplitting: true,
        routesDirectory: './src/routes',
        generatedRouteTree: './src/routeTree.gen.ts',
      }),
      react(),
      tailwindcss(),
      kanriDevMiddlewarePlugin(),
    ],
    server: {
      host: devHost,
      port: devPort,
      strictPort: true,
      ...(hmrPort ? { hmr: { clientPort: hmrPort } } : {}),
      ...(allowedHosts !== undefined ? { allowedHosts } : {}),
      ...(usePolling ? { watch: { usePolling: true } } : {}),
      proxy: {
        '^/(?:api(?!/runtime-env(?:/|$))|collab|healthz|readyz)(?:[/?]|$)': {
          target: apiTarget,
          changeOrigin: false,
          secure: false,
          ws: true,
        },
      },
    },
    resolve: {
      alias: {
        '@': path.resolve(import.meta.dirname, './src'),
      },
    },
    build: {
      outDir: '.output/public',
      emptyOutDir: true,
      rolldownOptions: {
        output: {
          manualChunks(id) {
            if (!id.includes('node_modules')) return undefined
            if (id.includes('@univerjs')) return 'vendor-univer'
            if (id.includes('@excalidraw')) return 'vendor-excalidraw'
            if (id.includes('@xyflow') || id.includes('@dagrejs')) return 'vendor-xyflow'
            if (id.includes('pdfjs-dist')) return 'vendor-pdf'
            if (id.includes('@codemirror') || id.includes('@lezer')) return 'vendor-codemirror'
            if (id.includes('@tiptap') || id.includes('prosemirror') || id.includes('y-prosemirror')) {
              return 'vendor-tiptap'
            }
            if (id.includes('mermaid') || id.includes('cytoscape') || id.includes('elkjs')) {
              return 'vendor-mermaid'
            }
            if (id.includes('recharts') || id.includes('d3-')) return 'vendor-charts'
            if (id.includes('@radix-ui') || id.includes('@floating-ui')) return 'vendor-radix'
            if (id.includes('@tanstack')) return 'vendor-tanstack'
            if (id.includes('i18next') || id.includes('react-i18next')) return 'vendor-i18n'
            if (id.includes('lucide-react')) return 'vendor-icons'
            if (
              id.includes('/react/') ||
              id.includes('/react-dom/') ||
              id.includes('\\react\\') ||
              id.includes('\\react-dom\\')
            ) {
              return 'vendor-react'
            }
            return undefined
          },
        },
      },
    },
  }
})
