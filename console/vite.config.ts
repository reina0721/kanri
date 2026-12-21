import path from 'path'
import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { tanstackRouter } from '@tanstack/router-plugin/vite'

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
    parsePositivePort(process.env.KANRI_DEV_PORT ?? env.KANRI_DEV_PORT) ?? 5174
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
      }),
      react(),
      tailwindcss(),
    ],
    server: {
      host: devHost,
      port: devPort,
      strictPort: true,
      ...(hmrPort ? { hmr: { clientPort: hmrPort } } : {}),
      ...(allowedHosts !== undefined ? { allowedHosts } : {}),
      ...(usePolling ? { watch: { usePolling: true } } : {}),
      proxy: {
        '^/(?:api|healthz|readyz)(?:[/?]|$)': {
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
      rollupOptions: {
        output: {
          manualChunks(id) {
            if (!id.includes('node_modules')) return undefined
            if (id.includes('recharts') || id.includes('d3-')) return 'vendor-charts'
            if (id.includes('@radix-ui')) return 'vendor-radix'
            if (id.includes('@tanstack')) return 'vendor-tanstack'
            if (id.includes('@dnd-kit')) return 'vendor-dnd'
            if (id.includes('lucide-react')) return 'vendor-icons'
            if (id.includes('i18next') || id.includes('react-i18next')) return 'vendor-i18n'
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
