import react from '@vitejs/plugin-react'
import path from 'path'
import { defineConfig, loadEnv } from 'vite'
import { VitePWA } from 'vite-plugin-pwa'

function manualChunks(id: string): string | undefined {
  const normalizedId = id.replaceAll('\\', '/')

  if (
    normalizedId.includes('/node_modules/@codemirror/') ||
    normalizedId.includes('/node_modules/@lezer/') ||
    normalizedId.includes('/node_modules/@fsegurai/')
  ) {
    return 'codemirror'
  }

  if (
    normalizedId.includes('/node_modules/@tiptap/') ||
    normalizedId.includes('/node_modules/prosemirror-')
  ) {
    return 'tiptap'
  }

  if (
    normalizedId.includes('/node_modules/yjs/') ||
    normalizedId.includes('/node_modules/y-protocols/') ||
    normalizedId.includes('/node_modules/y-prosemirror/') ||
    normalizedId.includes('/node_modules/y-indexeddb/') ||
    normalizedId.includes('/node_modules/lib0/')
  ) {
    return 'yjs-collab'
  }

  if (normalizedId.includes('/node_modules/pdfjs-dist/')) {
    return 'pdfjs'
  }

  if (normalizedId.includes('/node_modules/mermaid/')) {
    return 'mermaid'
  }

  if (
    normalizedId.includes('/node_modules/@silurus/ooxml') ||
    normalizedId.includes('/node_modules/docx-preview/') ||
    normalizedId.includes('/node_modules/epubjs/') ||
    normalizedId.includes('/node_modules/rtf.js/') ||
    normalizedId.includes('/node_modules/mammoth/') ||
    normalizedId.includes('/node_modules/docx/')
  ) {
    return 'office-preview'
  }

  if (
    normalizedId.includes('/node_modules/@glideapps/glide-data-grid') ||
    normalizedId.includes('/node_modules/@tanstack/react-table') ||
    normalizedId.includes('/node_modules/@dnd-kit/')
  ) {
    return 'bitable-grid'
  }

  if (normalizedId.includes('/node_modules/@univerjs/')) {
    return 'univer-sheets'
  }

  if (
    normalizedId.includes('/node_modules/@excalidraw/') ||
    normalizedId.includes('/node_modules/@xyflow/') ||
    normalizedId.includes('/node_modules/markmap-')
  ) {
    return 'canvas-whiteboard'
  }

  if (normalizedId.includes('/node_modules/recharts/')) {
    return 'charts'
  }

  return undefined
}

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

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, import.meta.dirname, 'KANRI_')
  const apiTarget =
    process.env.KANRI_API_TARGET?.trim() ||
    env.KANRI_API_TARGET?.trim() ||
    'http://127.0.0.1:30000'
  const devHost =
    process.env.KANRI_DEV_HOST?.trim() ||
    env.KANRI_DEV_HOST?.trim() ||
    'localhost'
  const devPort =
    parsePositivePort(process.env.KANRI_DEV_PORT ?? env.KANRI_DEV_PORT) ?? 5173
  const hmrPort = parsePositivePort(
    process.env.KANRI_HMR_PORT ?? env.KANRI_HMR_PORT,
  )
  const allowedHosts = parseAllowedHosts(
    process.env.KANRI_DEV_ALLOWED_HOSTS ?? env.KANRI_DEV_ALLOWED_HOSTS,
  )
  const usePolling =
    (process.env.KANRI_VITE_POLL ?? env.KANRI_VITE_POLL)?.trim() === '1'

  return {
    define: {
      __APP_VERSION__: JSON.stringify(
        process.env.APP_VERSION?.trim() || 'v0.1.0',
      ),
    },
    plugins: [
      react(),
      VitePWA({
        strategies: 'injectManifest',
        srcDir: 'src',
        filename: 'sw.ts',
        registerType: 'autoUpdate',
        injectRegister: 'auto',
        manifest: {
          name: 'Kanri Knowledge Workspace',
          short_name: 'Kanri',
          description: 'Enterprise document management and collaborative knowledge workspace',
          theme_color: '#18181b',
          background_color: '#ffffff',
          display: 'standalone',
          start_url: '/',
          icons: [
            {
              src: '/favicon.svg',
              sizes: 'any',
              type: 'image/svg+xml',
              purpose: 'any maskable',
            },
          ],
        },
        injectManifest: {
          globPatterns: ['**/*.{js,mjs,css,html,svg,png,woff2}'],
          globIgnores: [
            '**/render-worker-*.js',
            '**/mathjax-stix2*.js',
            '**/silurus-*.js',
            '**/office-preview-*.js',
            '**/mermaid-*.js',
            '**/univer-sheets-*.js',
            '**/canvas-whiteboard-*.js',
            '**/bitable-grid-*.js',
          ],
          maximumFileSizeToCacheInBytes: 6 * 1024 * 1024,
        },
        devOptions: {
          enabled: false,
        },
      }),
    ],
    server: {
      host: devHost,
      port: devPort,
      strictPort: true,
      ...(hmrPort ? { hmr: { clientPort: hmrPort } } : {}),
      ...(allowedHosts !== undefined ? { allowedHosts } : {}),
      ...(usePolling ? { watch: { usePolling: true } } : {}),
      proxy: {
        '^/api/v1/(?:realtime/(?:ws|sse)|collab/|spaces/[^/]+/nodes/[^/]+/collab/ws)': {
          target: apiTarget,
          changeOrigin: false,
          secure: false,
          ws: true,
        },
        '^/(?:api|healthz|readyz)(?:[/?]|$)': {
          target: apiTarget,
          changeOrigin: false,
          secure: false,
          ws: false,
          proxyTimeout: 30_000,
          timeout: 30_000,
        },
      },
    },
    optimizeDeps: {
      include: ['mermaid'],
      exclude: [
        '@silurus/ooxml',
        '@silurus/ooxml-legacy-office',
        '@silurus/ooxml-opendocument',
      ],
    },
    build: {
      assetsDir: 'static',
      rollupOptions: {
        output: {
          manualChunks,
        },
      },
    },
    resolve: {
      alias: {
        '@': path.resolve(import.meta.dirname, './src'),
      },
    },
  }
})
